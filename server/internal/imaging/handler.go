package imaging

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/imgdecode"
	"doclite/imaging/layout"
	"doclite/server/internal/auth"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/httpx"
)

// Handler 是图像接口（requirements 5.14、第 8 节；M19-4、M19-5）。都要登录，菜单 image、files、scan、review 任一（同修图）；
// 不分项目、不写库、不存图、不记审计。
//
//	GET  /api/imaging/capabilities  → 200 capabilitiesResponse（后台还在加载时最多等 capabilitiesWait）
//	POST /api/imaging/detect        multipart（what、image）→ 200 detectResponse
//	POST /api/imaging/process       multipart（settings?、ops、image）→ 200 multipart/mixed：processResponse 和生成的图（process.go）
type Handler struct {
	svc *Service
	// files 收请求里的图：大小上限、临时文件、文件头校验和错误分类都同上传（file.Service.ReceiveImage、UploadBody）。
	files *file.Service
}

// NewHandler 建 Handler。
func NewHandler(svc *Service, files *file.Service) *Handler { return &Handler{svc: svc, files: files} }

// Routes 注册路由。
func (h *Handler) Routes(r *httpx.Router, g *auth.Gate) {
	editors := g.AnyMenu(auth.MenuImage, auth.MenuFiles, auth.MenuScan, auth.MenuReview)
	r.Handle("GET /api/imaging/capabilities", editors, h.capabilities)
	// 检测、处理：同上传，最外层是 UploadBody（出错时先读完请求体、请求体空闲超时），鉴权的错误也会先读完再返回。
	r.Handle("POST /api/imaging/detect", httpx.Chain(h.files.UploadBody(), editors), h.detect)
	r.Handle("POST /api/imaging/process", httpx.Chain(h.files.UploadBody(), editors), h.process)
}

// capabilitiesWait 是能力查询最多等后台加载多久（启动后马上来的查询）。
const capabilitiesWait = 30 * time.Second

// RetryAfterSeconds 是 503 busy 的 Retry-After（秒）：找印章、照片一页约 0.6～2 秒、版面模型一次跑一个。
const RetryAfterSeconds = 3

type availability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type detectorCapability struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Model     string `json:"model,omitempty"`
}

type capabilitiesResponse struct {
	// Engine 是修图引擎的版本（同 edit_ops.engine）。
	Engine string `json:"engine"`
	// EditModels 是和客户端同一组的修图模型（自动摆正、纠斜、去黑边、文字增强用；处理接口 M19-5 要）。
	EditModels availability `json:"edit_models"`
	// Detectors 是检测接口能做的检测（按 Detectors 的顺序）。
	Detectors []detectorCapability `json:"detectors"`
}

func (h *Handler) capabilities(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), capabilitiesWait)
	defer cancel()
	res := capabilitiesResponse{Engine: imageedit.Engine, Detectors: []detectorCapability{}}
	byName := map[string]Capability{}
	for _, c := range h.svc.Capabilities(ctx) {
		byName[c.Name] = c
	}
	e := byName[CapEditModels]
	res.EditModels = availability{Available: e.Available, Reason: e.Reason}
	for _, name := range Detectors {
		c := byName[name]
		res.Detectors = append(res.Detectors, detectorCapability{Name: name, Available: c.Available, Reason: c.Reason, Model: c.Model})
	}
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}

// 检测结果里一项的状态。
const (
	statusOK          = "ok"
	statusUnavailable = "unavailable"
)

// boxItem 是检测结果里的一个框（印章、照片）。
type boxItem struct {
	X     int     `json:"x"`
	Y     int     `json:"y"`
	W     int     `json:"w"`
	H     int     `json:"h"`
	Score float64 `json:"score"`
}

// boxesResult 是检测结果里的一项（seals、photos 同一个写法）。
type boxesResult struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Model 是找出这些框的模型（status 是 ok 时才有）。
	Model string    `json:"model,omitempty"`
	Items []boxItem `json:"items"`
}

type detectResults struct {
	Seals  *boxesResult `json:"seals,omitempty"`
	Photos *boxesResult `json:"photos,omitempty"`
}

type detectResponse struct {
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	Results detectResults `json:"results"`
}

func (h *Handler) detect(w http.ResponseWriter, r *http.Request) error {
	var what []string
	u, err := h.receive(r, detectForm, func(_, v string) (err error) {
		what, err = parseWhat(v)
		return err
	})
	if err != nil {
		return err
	}
	defer u.Close()
	d, err := h.svc.Detect(r.Context(), u.Path(), what)
	u.Close() // 图用完了：回响应之前就删掉临时文件
	if err != nil {
		return imagingError(w, r, err)
	}
	res := detectResponse{Width: d.Width, Height: d.Height,
		Results: detectResults{Seals: boxesResultOf(d.Seals), Photos: boxesResultOf(d.Photos)}}
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}

// boxesResultOf 是一项检测（印章、照片）的响应；没问的（nil）是 nil。分数保留三位小数。
func boxesResultOf(d *imageedit.BoxDetection) *boxesResult {
	if d == nil {
		return nil
	}
	out := &boxesResult{Status: statusUnavailable, Reason: d.Reason, Items: []boxItem{}}
	switch d.Status {
	case imageedit.SealsDetected:
		out.Status, out.Model = statusOK, layout.ModelName
		for _, b := range d.Items {
			out.Items = append(out.Items, boxItem{X: b.X, Y: b.Y, W: b.W, H: b.H, Score: math.Round(b.Score*1000) / 1000})
		}
	case imageedit.SealsNoDetector: // 服务端的 Env 总装着检测器，不会走到这里
		out.Reason = "没有版面检测器"
	}
	return out
}

// imageField 是请求里图的字段名（总在最后、必填）。
const imageField = "image"

// textField 是图像接口请求里图前面的一个文本字段。
type textField struct {
	name     string
	optional bool
	max      int // 字节上限
}

// form 是一种图像接口请求的字段：fields 按顺序各最多一次（optional 的可以不带），最后是图（image）。
type form struct {
	what   string // 接口的中文名（错误里用）
	fields []textField
	hint   string
}

// detectForm 是检测请求：what（逗号隔开的检测名）、image。
var detectForm = form{what: "检测", fields: []textField{{name: "what", max: 4 << 10}}, hint: "字段应依次为 what、image，各一次"}

// fieldError 是 400 invalid_input，details.field 写是哪个字段。
func fieldError(field, format string, args ...any) error {
	return httpx.Invalid(format, args...).WithDetails(map[string]any{"field": field})
}

// receive 读图像接口的请求（字段见 f）：文本字段按顺序读出来交给 parse（字段名、值；返回错误就不再往下收），图写进上传的临时
// 目录（file.Service.ReceiveImage）。不是 multipart、字段缺、顺序错、重复、多余、没有名字、文本太长或不是 UTF-8、请求体不完整
// 都是 400 invalid_input（字段的错 details.field 写是哪个）。出错（包括 panic）时临时文件已删；成功时调用方用完 u.Close()。
func (h *Handler) receive(r *http.Request, f form, parse func(name, value string) error) (u *file.Upload, err error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, httpx.Invalid("%s要用 multipart/form-data（%s）", f.what, f.hint)
	}
	ok := false
	defer func() {
		if !ok {
			u.Close()
			u = nil
		}
	}()
	names := make([]string, 0, len(f.fields)+1)
	for _, tf := range f.fields {
		names = append(names, tf.name)
	}
	names = append(names, imageField)
	// required 是 names[from:to] 里第一个必填的字段（没有是空的；图总是必填）。
	required := func(from, to int) string {
		for i := from; i < to; i++ {
			if i == len(f.fields) || !f.fields[i].optional {
				return names[i]
			}
		}
		return ""
	}
	next := 0 // names 里下一个允许的位置
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return u, file.BodyError(err)
		}
		name := part.FormName()
		idx := slices.Index(names, name)
		switch {
		case name == "":
			return u, httpx.Invalid("multipart 里有一段没有字段名（Content-Disposition 要写 form-data; name=…）：%s", f.hint)
		case idx < 0:
			return u, fieldError(name, "不认识的字段 %q：%s", name, f.hint)
		case idx < next:
			return u, fieldError(name, "字段 %s 重复或顺序不对：%s", name, f.hint)
		}
		if m := required(next, idx); m != "" {
			return u, fieldError(m, "缺少字段 %s：%s", m, f.hint)
		}
		next = idx + 1
		if name != imageField {
			v, err := readText(part, name, f.fields[idx].max)
			if err != nil {
				return u, err
			}
			if err := parse(name, v); err != nil {
				return u, err
			}
			continue
		}
		if u, err = h.files.ReceiveImage(part); err != nil {
			return nil, err
		}
		if _, err := mr.NextPart(); err != io.EOF {
			if err != nil {
				return u, file.BodyError(err)
			}
			return u, fieldError(imageField, "image 后面不能再有字段：%s", f.hint)
		}
		ok = true
		return u, nil
	}
	m := required(next, len(names))
	return u, fieldError(m, "缺少字段 %s：%s", m, f.hint)
}

// readText 读一个文本字段（≤ max 字节、UTF-8；太长、不是 UTF-8 时 details.field 写字段名）。
func readText(part io.Reader, name string, max int) (string, error) {
	data, err := io.ReadAll(io.LimitReader(part, int64(max)+1))
	if err != nil {
		return "", file.BodyError(err)
	}
	if len(data) > max {
		return "", fieldError(name, "字段 %s 太长（上限 %s）", name, file.HumanBytes(int64(max)))
	}
	if !utf8.Valid(data) {
		return "", fieldError(name, "字段 %s 不是 UTF-8 文本", name)
	}
	return string(data), nil
}

// parseWhat 解析 what：逗号隔开（两边的空白不算，重复的算一次），都要在 Detectors 里，至少一项。不认识的列在 details.unknown
// 里（重复的列一次）。
func parseWhat(v string) ([]string, error) {
	var what, unknown []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		switch {
		case s == "", slices.Contains(what, s), slices.Contains(unknown, s): // 空的、重复的不算
		case slices.Contains(Detectors, s):
			what = append(what, s)
		default:
			unknown = append(unknown, s)
		}
	}
	known := strings.Join(Detectors, "、")
	if len(unknown) > 0 {
		return nil, httpx.Invalid("what 里有不认识的检测 %s（现在只有 %s）", strings.Join(unknown, "、"), known).
			WithDetails(map[string]any{"field": "what", "unknown": unknown})
	}
	if len(what) == 0 {
		return nil, fieldError("what", "what 是空的：要写检测哪几项，逗号隔开（现在只有 %s）", known)
	}
	return what, nil
}

// CodeModelUnavailable 是处理接口的 503 model_unavailable：起点参数（settings）里有文字增强，服务端的文字检测模型又用不了，
// 生不成图（M19-5；ops 里的文字增强用不了时只是那一步 unavailable）。
const CodeModelUnavailable = "model_unavailable"

// imagingError 把检测、处理的错误换成接口的错误：排不上、处理超时 503 busy（带 Retry-After）；要的内存超过整个预算 413；读图、
// 解码的错同上传的分类（格式不支持 415，坏图、像素超限 400 invalid_image）；参数不对 400 invalid_input（details.field 是 settings，
// 合成出错是 ops）；起点参数要的模型用不了 503 model_unavailable；客户端断开不算错误；其余 500。
func imagingError(w http.ResponseWriter, r *http.Request, err error) error {
	var tl *TooLargeError
	var ee *imageedit.Error
	var oe *imageops.Error
	switch {
	case errors.Is(err, ErrBusy):
		w.Header().Set("Retry-After", strconv.Itoa(RetryAfterSeconds))
		return httpx.NewError(http.StatusServiceUnavailable, httpx.CodeBusy, "图像接口正忙（同时处理的图满了或内存不够），请稍后重试")
	case errors.Is(err, ErrTimeout):
		w.Header().Set("Retry-After", strconv.Itoa(RetryAfterSeconds))
		return httpx.NewError(http.StatusServiceUnavailable, httpx.CodeBusy,
			"处理超时（超过时限没做完），服务器可能正忙，请稍后重试")
	case errors.As(err, &tl):
		return httpx.NewError(http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge, tl.Error())
	case errors.As(err, &oe):
		return fieldError("ops", "%s", oe.Msg)
	case errors.As(err, &ee):
		switch ee.Code {
		case imageedit.CodeCanceled:
			if cerr := r.Context().Err(); cerr != nil {
				return cerr // 客户端断开（httpx 记 499）
			}
		case imageedit.CodeTooLarge:
			if ee.Need > 0 { // 超过内存预算（Acquire 先查过，一般到不了这里）
				return httpx.NewError(http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge, ee.Msg)
			}
			return httpx.NewError(http.StatusBadRequest, file.CodeInvalidImage, ee.Msg) // 像素超限
		case string(imgdecode.KindUnsupportedFormat):
			return httpx.NewError(http.StatusUnsupportedMediaType, httpx.CodeUnsupportedMedia, ee.Msg)
		case string(imgdecode.KindUnsupported), string(imgdecode.KindCorrupt):
			return httpx.NewError(http.StatusBadRequest, file.CodeInvalidImage, "图片解不了："+ee.Msg)
		case imageedit.CodeInvalidSettings:
			return fieldError("settings", "%s", ee.Msg)
		case imageedit.CodeModelUnavailable:
			return httpx.NewError(http.StatusServiceUnavailable, CodeModelUnavailable, "参数里有文字增强，但"+ee.Msg)
		}
	}
	return err
}
