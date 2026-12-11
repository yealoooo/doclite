package imageapi

// "应用"（M31-2，用户 2026-12-11：客户端只显示、调参数、框选，所有图像处理在服务端）：按操作列表在缩小图（长边 imageedit.PreviewLongEdge）
// 上合成、生成一张预览，不存——同客户端原来在本机算的预览（imageops_preview），结果的写法也一样（client/BRIDGE.md 的 OpsPreview，
// preview 不带 url：图在响应的第二段）。
//
//	POST /api/imaging/preview          multipart（settings?、ops、before_crop?、image）：本机图片，图随请求传（直接二进制，不存）
//	POST /api/files/{fid}/preview-ops  {ops, before_crop?}：项目里的页，服务端读当前版本（参数是起点）和原图（imageflow）
//
// 响应 200 multipart/mixed 两段：先 application/json 的 [PreviewResult]，后是预览图（image/jpeg）。名额、内存预算等着占（同处理接口，
// 等名额加处理最多 [RequestTimeout]）。错误同处理接口（[MapError]）。

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/imgencode"
	"doclite/imaging/versions"
	"doclite/server/internal/platform/httpx"
)

// PreviewImage 是预览图的说明（同客户端的 EditPreview，没有 url）。
type PreviewImage struct {
	Width             int    `json:"width"`
	Height            int    `json:"height"`
	FullWidth         int    `json:"full_width"`
	FullHeight        int    `json:"full_height"`
	OutputWidth       int    `json:"output_width"`
	OutputHeight      int    `json:"output_height"`
	Format            string `json:"format"`
	ColorMode         string `json:"color_mode"`
	DPI               *int   `json:"dpi"`
	BinarizeThreshold *int   `json:"binarize_threshold"`
	Cached            bool   `json:"cached"`
	LoadMS            int64  `json:"load_ms"`
	RenderMS          int64  `json:"render_ms"`
	EncodeMS          int64  `json:"encode_ms"`
	ElapsedMS         int64  `json:"elapsed_ms"`
}

// PreviewResult 是"应用"的结果（同客户端的 OpsPreview；version_no、snapshot_id 只有项目里的页有）。
type PreviewResult struct {
	VersionNo      *int                  `json:"version_no"`
	SnapshotID     *string               `json:"snapshot_id"`
	Changed        bool                  `json:"changed"`
	SettingsBefore json.RawMessage       `json:"settings_before"`
	SettingsAfter  imageedit.Settings    `json:"settings_after"`
	Results        []imageops.Result     `json:"results"`
	Preview        PreviewImage          `json:"preview"`
	Boxes          versions.PreviewBoxes `json:"boxes"`
	ElapsedMS      int64                 `json:"elapsed_ms"`
}

// Preview 在 path 这张原图的缩小图上按 ops 合成（起点是 cur，hasPrior：cur 是这一页现在的参数，settings_before 写它；没有时写 {}）、
// 生成预览（beforeCrop：停在擦除、裁剪之前，调整裁边、框选时看的整页），返回结果和 JPEG。读图按缩小图的内存等着占名额和预算
// （[Service.AcquireWait]，最多等到 ctx 结束），读完减到缩小图那么大。
func (s *Service) Preview(ctx context.Context, path string, cur imageedit.Settings, hasPrior bool, ops []imageops.Op, beforeCrop bool) (*PreviewResult, []byte, error) {
	started := time.Now()
	src, err := s.env.Open(path)
	if err != nil {
		return nil, nil, err
	}
	lease, err := s.AcquireWait(ctx, src.PreviewMemory())
	if err != nil {
		return nil, nil, err
	}
	defer lease.Release()
	pv, err := s.env.LoadPreview(ctx, path, imageedit.PreviewLongEdge)
	if err != nil {
		return nil, nil, err
	}
	lease.Shrink(int64(len(pv.Img.Pix)) + imageedit.PreviewWorkExtra)
	info := pv.Info
	st, results, err := imageops.Compose(cur, ops, true, info.Width, info.Height, info.ColorMode, pv.Detector())
	if err != nil {
		return nil, nil, err
	}
	t := time.Now()
	r, threshold, err := pv.Render(st, beforeCrop)
	if err != nil {
		return nil, nil, err
	}
	renderMS := time.Since(t).Milliseconds()
	t = time.Now()
	data, err := imgencode.EncodePreview(r)
	if err != nil {
		return nil, nil, err
	}
	out := imageedit.OutputFor(info, st)
	res := &PreviewResult{Changed: !imageedit.Same(cur, st), SettingsBefore: json.RawMessage("{}"), SettingsAfter: st, Results: results,
		Boxes: versions.BoxesOn(st, info.Width, info.Height)}
	if hasPrior {
		if res.SettingsBefore, err = json.Marshal(cur); err != nil {
			return nil, nil, err
		}
	}
	p := &res.Preview
	p.Width, p.Height, p.Format, p.ColorMode = r.W, r.H, string(out.Format), string(out.ColorMode())
	if info.DPI > 0 {
		dpi := info.DPI
		p.DPI = &dpi
	}
	if threshold > 0 {
		p.BinarizeThreshold = &threshold
		for i, op := range ops { // binarize 的 value 是这次预览的阈值（同客户端）
			if op.Type == imageops.TypeBinarize {
				v := float64(threshold)
				res.Results[i].Value = &v
			}
		}
	}
	p.FullWidth, p.FullHeight = imageedit.GeometrySize(info.Width, info.Height, st.Rotate)
	p.OutputWidth, p.OutputHeight = st.OutputSize(info.Width, info.Height)
	p.LoadMS, p.RenderMS, p.EncodeMS = pv.LoadMS, renderMS, time.Since(t).Milliseconds()
	res.ElapsedMS = time.Since(started).Milliseconds()
	p.ElapsedMS = res.ElapsedMS
	return res, data, nil
}

// WritePreview 写"应用"的响应（multipart/mixed：JSON、JPEG）。写的时候名额已经还了，写超时用默认的 [defaultWriteIdle]。
func WritePreview(w http.ResponseWriter, r *http.Request, res *PreviewResult, data []byte) error {
	head, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return writeMixed(w, r, head, "image/jpeg", data, defaultWriteIdle)
}

// previewForm 是本机图片"应用"的字段。
var previewForm = form{what: "预览", fields: []textField{
	{name: "settings", optional: true, max: 32 << 10},
	{name: "ops", max: 16 << 10},
	{name: "before_crop", optional: true, max: 8},
}, hint: "字段应依次为 settings（可选）、ops、before_crop（可选）、image，各最多一次"}

func (h *Handler) preview(w http.ResponseWriter, r *http.Request) error {
	var cur imageedit.Settings
	var ops []imageops.Op
	hasPrior, beforeCrop := false, false
	u, err := h.receive(r, previewForm, func(name, v string) error {
		switch name {
		case "settings":
			hasPrior = true
			return parseSettings(v, &cur)
		case "before_crop":
			b, err := strconv.ParseBool(v)
			if err != nil {
				return httpx.InvalidField("before_crop", "before_crop 要是 true 或 false")
			}
			beforeCrop = b
			return nil
		}
		list, err := imageops.Parse(json.RawMessage(v))
		if err != nil {
			return httpx.InvalidField("ops", "%s", err.Error())
		}
		ops = list
		return nil
	})
	if err != nil {
		return err
	}
	defer u.Close()
	ctx, cancel := context.WithTimeout(r.Context(), RequestTimeout)
	defer cancel()
	res, data, err := h.svc.Preview(ctx, u.Path(), cur, hasPrior, ops, beforeCrop)
	if err != nil {
		return MapError(w, r, err)
	}
	u.Close()
	return WritePreview(w, r, res, data)
}

// writeMixed 写 multipart/mixed 两段：head（application/json）和 data（mime）；data 不经过 multipart.Writer，原样接在中间。
// 写的时候每块推一次写截止时间（idle 内写不出去就断开）。
func writeMixed(w http.ResponseWriter, r *http.Request, head []byte, mime string, data []byte, idle time.Duration) error {
	var frame bytes.Buffer
	mw := multipart.NewWriter(&frame)
	pw, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=utf-8"}})
	if err == nil {
		_, err = pw.Write(head)
	}
	if err == nil {
		_, err = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {mime}})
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
	w.Header().Set("Content-Length", strconv.Itoa(len(before)+len(data)+len(after)))
	dw := &deadlineWriter{w: w, rc: rc, idle: idle}
	_ = rc.SetWriteDeadline(time.Now().Add(idle))
	w.WriteHeader(http.StatusOK)
	for _, b := range [][]byte{before, data, after} {
		if _, err = dw.Write(b); err != nil {
			break
		}
	}
	if err == nil {
		_ = rc.SetWriteDeadline(time.Now().Add(idle))
		err = rc.Flush()
	}
	if err != nil {
		httpx.LoggerFrom(r.Context()).Info("写结果时出错（客户端断开，或者超过空闲时间没有读）", "error", err)
	}
	return nil
}
