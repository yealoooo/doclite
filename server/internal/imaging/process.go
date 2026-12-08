package imaging

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/server/internal/platform/httpx"
)

// 处理接口 POST /api/imaging/process（requirements 5.14，docs/design-models-ocr.md 5.5；M19-5）：传原图、它现在的参数、要做的
// 操作，拿回处理好的图和新的参数。按操作列表生成在共用模块 imaging（imageops.Job），这里只管字段、准入（Service.Process）、
// 临时文件和响应。
//
// 请求 multipart/form-data，字段按顺序各最多一次：
//
//	settings  可选，JSON 对象（同 edit_ops.settings，≤ 32 KiB，M22-1 起；原来 4 KiB）：原图现在的参数，不带就是从原图开始
//	ops       必填，JSON 数组（client/BRIDGE.md 的"操作 Op"，最多 50 个，≤ 16 KiB）：要做的操作，可以是 []
//	image     必填，最后：原图（格式、大小、像素上限同上传）
//
// 响应 200 multipart/mixed 两段：先 application/json 的 processResponse，后是生成的图（Content-Type 是它的 mime）。

// processForm 是处理请求的字段。
var processForm = form{what: "处理", fields: []textField{
	{name: "settings", optional: true, max: 32 << 10},
	{name: "ops", max: 16 << 10},
}, hint: "字段应依次为 settings（可选）、ops、image，各最多一次"}

type processOutput struct {
	MIME   string `json:"mime"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type processResponse struct {
	// EditOps 是 {engine, settings}：engine 总是现在的修图引擎，settings 是合成后的参数（可以直接当 edit_ops 存）。
	EditOps json.RawMessage `json:"edit_ops"`
	// Results 和请求的 ops 一一对应：{status, value, reason?}（同客户端 OpsPreview 的 results）。
	Results []imageops.Result `json:"results"`
	Output  processOutput     `json:"output"`
}

func (h *Handler) process(w http.ResponseWriter, r *http.Request) error {
	var cur imageedit.Settings
	var ops []imageops.Op
	u, err := h.receive(r, processForm, func(name, v string) error {
		if name == "settings" {
			return parseSettings(v, &cur)
		}
		list, err := imageops.Parse(json.RawMessage(v))
		if err != nil {
			return fieldError("ops", "%s", err.Error())
		}
		ops = list
		return nil
	})
	if err != nil {
		return err
	}
	defer u.Close()
	err = h.svc.Process(r.Context(), u.Path(), cur, ops, ProcessOptions{}, func(p *imageops.Processed) error {
		u.Close() // 图用完了：写响应之前就删掉临时文件
		return writeProcessed(w, r, p, h.svc.opts.WriteIdle)
	})
	if err != nil {
		return imagingError(w, r, err)
	}
	return nil
}

// parseSettings 解析 settings 字段（同 edit_ops.settings；传进来的 engine 不看——settings 里本来就没有它，总按现在的引擎算）：
// 不认识的键（比如更新的修图引擎写的）在 details.unknown 里列出来，其余的错写原因，都是 400 invalid_input、details.field 是
// settings。
func parseSettings(v string, st *imageedit.Settings) error {
	raw := json.RawMessage(v)
	if unknown := imageedit.UnknownSettingsKeys(raw); len(unknown) > 0 {
		return httpx.Invalid("settings 里有不认识的参数 %s（可能是更新的修图引擎写的，服务端现在是 %s）", strings.Join(unknown, "、"),
			imageedit.Engine).WithDetails(map[string]any{"field": "settings", "unknown": unknown})
	}
	parsed, err := imageedit.ParseSettings(raw)
	if err != nil {
		return fieldError("settings", "%s", err.Error())
	}
	*st = parsed
	return nil
}

// writeProcessed 写 200 multipart/mixed：先 JSON（processResponse），后是生成的图。带 Content-Length（整个响应体先算好：分隔线、
// 两段的头和 JSON 在内存里拼好，图原样接在中间）。写有空闲超时（M19-5 审查：客户端连着不读时 Write 会一直阻塞，名额和内存预约
// 一直占着）：每写一块（writeChunk）之前把连接的写截止时间推到 idle 之后，idle 内一块都写不出去就放弃（net/http 随后关掉连接）；
// 写完清掉截止时间（同一个连接上的下一个请求不受影响）。开始写之后的错误只记日志：状态码已经发出去了。
func writeProcessed(w http.ResponseWriter, r *http.Request, p *imageops.Processed, idle time.Duration) error {
	editOps, err := imageedit.EditOps(p.Settings, nil, "")
	if err != nil {
		return err
	}
	head, err := json.Marshal(processResponse{EditOps: editOps, Results: p.Results,
		Output: processOutput{MIME: p.Output.Format.MIME(), Width: p.Width, Height: p.Height}})
	if err != nil {
		return err
	}
	// 图之前、之后的部分：multipart.Writer 写进缓冲（图那一段的数据不经过它，原样接在中间）。
	var frame bytes.Buffer
	mw := multipart.NewWriter(&frame)
	pw, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=utf-8"}})
	if err == nil {
		_, err = pw.Write(head)
	}
	if err == nil {
		_, err = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {p.Output.Format.MIME()}})
	}
	if err != nil {
		return err
	}
	before := bytes.Clone(frame.Bytes())
	frame.Reset()
	if err := mw.Close(); err != nil {
		return err
	}
	after := frame.Bytes()

	rc := http.NewResponseController(w)
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	w.Header().Set("Content-Type", "multipart/mixed; boundary="+mw.Boundary())
	w.Header().Set("Content-Length", strconv.Itoa(len(before)+len(p.Data)+len(after)))
	dw := &deadlineWriter{w: w, rc: rc, idle: idle}
	_ = rc.SetWriteDeadline(time.Now().Add(idle))
	w.WriteHeader(http.StatusOK)
	for _, b := range [][]byte{before, p.Data, after} {
		if _, err = dw.Write(b); err != nil {
			break
		}
	}
	if err == nil {
		_ = rc.SetWriteDeadline(time.Now().Add(idle))
		err = rc.Flush() // 全写到连接上（之后 net/http 不用再写什么），再清截止时间
	}
	if err != nil {
		httpx.LoggerFrom(r.Context()).Info("写处理结果时出错（客户端断开，或者超过空闲时间没有读）", "error", err)
	}
	return nil
}

// writeChunk 是写响应时一块的大小（每块之前推一次写截止时间）。
const writeChunk = 256 << 10

// deadlineWriter 一块一块地写，每块之前把连接的写截止时间推到 idle 之后。
type deadlineWriter struct {
	w    io.Writer
	rc   *http.ResponseController
	idle time.Duration
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		k := min(len(p), writeChunk)
		if err := d.rc.SetWriteDeadline(time.Now().Add(d.idle)); err != nil {
			return n, err
		}
		m, err := d.w.Write(p[:k])
		n += m
		if err != nil {
			return n, err
		}
		p = p[k:]
	}
	return n, nil
}
