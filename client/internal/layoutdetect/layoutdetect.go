// Package layoutdetect 问服务端的图像能力（GET /api/imaging/capabilities）：能不能找印章（imageops_seals）、修图模型能不能用
// （imageops_models）。M31 起图像处理（包括找印章、照片）都在服务端，客户端只问能力、给界面看原因。
//
//   - 服务器地址和会话会变：每次问时取会话代理当前的服务器和 Cookie 罐（请求头同页面，响应的 Set-Cookie 照样记）。
//   - 确定的回答（能、不能、旧服务端）留 [capsTTL]；登录、退出、换服务器时 [Remote.Forget]。界面问的时候总是现问。
//   - 不能时返回给人看的原因（不带路径、令牌）。
package layoutdetect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"doclite/client/internal/serverapi"
)

const (
	// dialTimeout：连上服务器最多等多久（内网）。
	dialTimeout = 5 * time.Second
	// capsTTL：能力查询的结果留多久（只留确定的回答：能、不能、旧服务端）。
	capsTTL = 5 * time.Minute
	// maxResponse：能力查询的响应最多读多少（很小的 JSON）。
	maxResponse = 1 << 20
	// askTimeout：问一次最多等多久（服务端后台还在加载时最多等 30 秒才回答）。
	askTimeout = 35 * time.Second
)

// why 是不能的原因，里面的 "{what}" 按问的东西换成"印章""文字"（[why.of]）。
type why string

func (w why) of(what string) string { return strings.ReplaceAll(string(w), "{what}", what) }

const (
	whyNoServer    why = "还没有配置服务器，不能找{what}"
	whyNoLogin     why = "没有登录（或登录已过期），不能找{what}"
	whyOldServer   why = "服务器的版本太旧，不能找{what}"
	whyForbidden   why = "这个账号没有权限找{what}"
	whyBusy        why = "服务器正忙，这次没找{what}（稍后再试）"
	whyTimeout     why = "找{what}超时，这次没找"
	whyChanged     why = "服务器地址换了，这次没找{what}"
	whyBadCaps     why = "服务器的回答格式不对，不能找{what}"
	whyUnreachable why = "连不上服务器，不能找{what}"
)

// 给人看的原因（imageops_seals、imageops_models 的回答）。
var (
	ReasonNoServer  = whyNoServer.of("印章")
	reasonNoLogin   = whyNoLogin.of("印章")
	reasonOldServer = whyOldServer.of("印章")
)

const (
	reasonNoFeature = "服务器没有找印章的功能"
	// reasonNoModels：服务端没报修图模型（旧服务端）。
	reasonNoModels = "服务器没有修图模型"
	// ReasonNoDetector：客户端没装它（imageops_seals、imageops_models 的回答；正常的壳、devshell 都装着）。
	ReasonNoDetector = "这个客户端不能问服务器的图像能力"
)

// Remote 带会话问服务端的图像能力。可以并发用。
type Remote struct {
	api *serverapi.Client
	log *slog.Logger

	mu   sync.Mutex
	caps *capsEntry
}

// capsEntry 是最近一次确定的能力查询结果。
type capsEntry struct {
	server string
	at     time.Time
	seals  availability
	// models：服务端的修图模型（方向、文字检测；文字增强要它）。
	models availability
}

type availability struct {
	ok     bool
	reason string
}

// transport 是能力查询的传输：内网，连上最多等 dialTimeout。
var transport = serverapi.TransportOptions{DialTimeout: dialTimeout, MaxIdleConnsPerHost: 4}

// New 建它：sess 是和页面共用的会话（internal/proxy）。
func New(sess serverapi.Session, log *slog.Logger) *Remote {
	return &Remote{api: serverapi.NewWithTransport(sess, transport), log: log}
}

// Forget 丢掉记下的能力（登录、退出、换服务器时）。
func (d *Remote) Forget() {
	d.mu.Lock()
	d.caps = nil
	d.mu.Unlock()
}

// Status 是 imageops_seals：现问服务端现在能不能找印章（不能时 reason 是给人看的原因）。
func (d *Remote) Status(ctx context.Context) (ok bool, reason string) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	caps, w := d.queryCaps(ctx)
	if caps == nil {
		return false, w.of("印章")
	}
	return caps.seals.ok, caps.seals.reason
}

// Models 是 imageops_models：现问服务端它的修图模型能不能用（M31：处理都在服务端）。不能时 reason 是给人看的原因。
func (d *Remote) Models(ctx context.Context) (ok bool, reason string) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	caps, w := d.queryCaps(ctx)
	if caps == nil {
		return false, w.of("文字")
	}
	return caps.models.ok, caps.models.reason
}

func (d *Remote) rememberCaps(c capsEntry) {
	c.at = time.Now()
	d.mu.Lock()
	d.caps = &c
	d.mu.Unlock()
}

// queryCaps 带会话问 GET /api/imaging/capabilities。确定的回答（能、不能、旧服务端）记下来、返回；连不上、没登录、服务端出错时
// 不记，返回 nil 和原因。
func (d *Remote) queryCaps(ctx context.Context) (*capsEntry, why) {
	server := d.api.Server()
	switch {
	case server == "":
		return nil, whyNoServer
	case !d.api.HasSession():
		return nil, whyNoLogin
	}
	status, body, err := d.api.Send(ctx, serverapi.Request{Method: http.MethodGet, Path: "/api/imaging/capabilities", Expect: server,
		MaxResponse: maxResponse})
	if err != nil {
		return nil, netWhy(ctx, err)
	}
	c := capsEntry{server: server}
	switch status {
	case http.StatusOK:
	case http.StatusNotFound:
		c.seals, c.models = availability{reason: reasonOldServer}, availability{reason: reasonNoModels}
		d.rememberCaps(c)
		return &c, ""
	default:
		return nil, statusWhy(status)
	}
	var caps struct {
		EditModels *struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"edit_models"`
		Detectors []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"detectors"`
	}
	if err := json.Unmarshal(body, &caps); err != nil {
		return nil, whyBadCaps
	}
	c.seals, c.models = availability{reason: reasonNoFeature}, availability{reason: reasonNoModels}
	if m := caps.EditModels; m != nil {
		c.models = availability{ok: m.Available}
		if !m.Available {
			c.models.reason = "服务器的修图模型用不了：" + m.Reason
		}
	}
	for _, k := range caps.Detectors {
		if k.Name == "seals" {
			c.seals = availability{ok: k.Available}
			if !k.Available {
				c.seals.reason = serverSide("印章", k.Reason)
			}
		}
	}
	d.rememberCaps(c)
	return &c, ""
}

// netWhy 是请求没有回答时的原因：超时、服务器换了、连不上。
func netWhy(ctx context.Context, err error) why {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return whyTimeout
	case errors.Is(err, serverapi.ErrServerChanged):
		return whyChanged
	case errors.Is(err, serverapi.ErrNoServer):
		return whyNoServer
	case errors.Is(err, context.Canceled):
		return whyUnreachable
	}
	return why(string(whyUnreachable) + "：" + serverapi.DescribeNetError(err))
}

// statusWhy 是服务端回了别的状态时的原因：401 没登录，403 没权限，503 忙，其余写 HTTP 状态。
func statusWhy(status int) why {
	switch status {
	case http.StatusUnauthorized:
		return whyNoLogin
	case http.StatusForbidden:
		return whyForbidden
	case http.StatusServiceUnavailable:
		return whyBusy
	}
	return why(fmt.Sprintf("服务器没能回答能不能找{what}（HTTP %d）", status))
}

// serverSide 是服务端说找 what 用不了时给人看的原因（带服务端的原因）。
func serverSide(what, reason string) string {
	if reason = strings.TrimSpace(reason); reason == "" {
		return "服务器上找" + what + "用不了"
	}
	return "服务器上找" + what + "用不了：" + reason
}
