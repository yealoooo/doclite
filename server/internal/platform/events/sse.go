package events

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// SSE 的默认间隔（requirements 第 7 节）。
const (
	DefaultKeepAlive = 15 * time.Second
	DefaultRecheck   = 60 * time.Second
	// recheckTimeout：一次复核超过这么久没有结果就断开（客户端会重连）。
	recheckTimeout = 10 * time.Second
)

// StreamOptions 是一条 SSE 连接的参数。
type StreamOptions struct {
	// KeepAlive 是保活注释的间隔，0 表示 DefaultKeepAlive。
	KeepAlive time.Duration
	// RecheckEvery 是复核会话和授权的间隔，0 表示 DefaultRecheck。
	RecheckEvery time.Duration
	// Recheck 复核会话和项目授权：返回错误时断开（会话失效、授权撤销、项目删除、查库出错）。必填。
	Recheck func(ctx context.Context) error
	// Until 是会话到期的时刻，到了就断开；零值表示不看。
	Until time.Time
	Log   *slog.Logger
}

// Serve 输出项目 projectID 的实时事件（`text/event-stream`），直到客户端断开、复核不通过、会话到期或总线关闭。
// 权限检查（登录、能进项目）由调用方在这之前做完。
//
// 格式：每条事件 `data: <JSON>\n\n`（没有 event 名称）；每 KeepAlive 一条注释 `: ping\n\n` 保活。
// 断开期间的事件不补发，客户端重连后整体刷新。
func Serve(w http.ResponseWriter, r *http.Request, bus *Bus, projectID uuid.UUID, opts StreamOptions) {
	if opts.KeepAlive <= 0 {
		opts.KeepAlive = DefaultKeepAlive
	}
	if opts.RecheckEvery <= 0 {
		opts.RecheckEvery = DefaultRecheck
	}
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	sub := bus.Subscribe(projectID)
	defer sub.Close()

	st := &stream{w: w, rc: http.NewResponseController(w), log: log, projectID: projectID}
	if !st.start(r) {
		return
	}
	st.pump(r.Context(), bus, sub, opts)
}

// stream 是一条 SSE 连接的写端。
type stream struct {
	w         http.ResponseWriter
	rc        *http.ResponseController
	log       *slog.Logger
	projectID uuid.UUID
}

// start 写响应头并刷出去；刷不出去（客户端已经断开等）返回 false。
func (st *stream) start(r *http.Request) bool {
	h := st.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	st.w.WriteHeader(http.StatusOK)
	if err := st.rc.Flush(); err != nil {
		if r.Context().Err() != nil {
			// 写连接失败时 net/http 会取消请求的 context：客户端已经断开，不是服务端的问题。
			st.log.Debug("SSE 连上就被客户端断开", "project_id", st.projectID, "error", err)
		} else {
			st.log.Warn("SSE 不能刷出响应", "error", err)
		}
		return false
	}
	return true
}

// write 写一段并刷出去，失败返回 false。
func (st *stream) write(data []byte) bool {
	if _, err := st.w.Write(data); err != nil {
		return false
	}
	return st.rc.Flush() == nil
}

// pump 把订阅到的事件写出去，按时保活、复核，直到客户端断开、复核不通过、会话到期或总线关闭。
func (st *stream) pump(ctx context.Context, bus *Bus, sub *Subscription, opts StreamOptions) {
	keep := time.NewTicker(opts.KeepAlive)
	defer keep.Stop()
	recheck := time.NewTicker(opts.RecheckEvery)
	defer recheck.Stop()
	var expire <-chan time.Time
	if !opts.Until.IsZero() {
		t := time.NewTimer(time.Until(opts.Until))
		defer t.Stop()
		expire = t.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-bus.Done():
			return
		case <-expire:
			return
		case ev := <-sub.C:
			data, err := json.Marshal(ev)
			if err != nil {
				st.log.Error("SSE 事件序列化失败", "error", err)
				return
			}
			buf := make([]byte, 0, len(data)+8)
			buf = append(buf, "data: "...)
			buf = append(buf, data...)
			buf = append(buf, "\n\n"...)
			if !st.write(buf) {
				return
			}
		case <-keep.C:
			if !st.write([]byte(": ping\n\n")) {
				return
			}
		case <-recheck.C:
			cctx, cancel := context.WithTimeout(ctx, recheckTimeout)
			err := opts.Recheck(cctx)
			cancel()
			if err != nil {
				st.log.Debug("SSE 复核不通过，断开", "project_id", st.projectID, "reason", err)
				return
			}
		}
	}
}
