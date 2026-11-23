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

	"doclite/imaging/imageedit"
	"doclite/imaging/imgdecode"
	"doclite/imaging/layout"
	"doclite/server/internal/auth"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/httpx"
)

// Handler 是图像接口（requirements 5.14、第 8 节；M19-4）。都要登录，菜单 image、files、scan、review 任一（同修图）；不分项目、
// 不写库、不存图、不记审计。
//
//	GET  /api/imaging/capabilities  → 200 capabilitiesResponse（后台还在加载时最多等 capabilitiesWait）
//	POST /api/imaging/detect        multipart（what、image）→ 200 detectResponse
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
	// 检测：同上传，最外层是 UploadBody（出错时先读完请求体、请求体空闲超时），鉴权的错误也会先读完再返回。
	r.Handle("POST /api/imaging/detect", httpx.Chain(h.files.UploadBody(), editors), h.detect)
}

// capabilitiesWait 是能力查询最多等后台加载多久（启动后马上来的查询）。
const capabilitiesWait = 30 * time.Second

// RetryAfterSeconds 是 503 busy 的 Retry-After（秒）：找印章一页约 0.6～2 秒、版面模型一次跑一个。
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

type sealItem struct {
	X     int     `json:"x"`
	Y     int     `json:"y"`
	W     int     `json:"w"`
	H     int     `json:"h"`
	Score float64 `json:"score"`
}

type sealsResult struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Model 是找出这些框的模型（status 是 ok 时才有）。
	Model string     `json:"model,omitempty"`
	Items []sealItem `json:"items"`
}

type detectResults struct {
	Seals *sealsResult `json:"seals,omitempty"`
}

type detectResponse struct {
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	Results detectResults `json:"results"`
}

func (h *Handler) detect(w http.ResponseWriter, r *http.Request) error {
	what, u, err := h.receive(r)
	if err != nil {
		return err
	}
	defer u.Close()
	d, err := h.svc.Detect(r.Context(), u.Path(), what)
	u.Close() // 图用完了：回响应之前就删掉临时文件
	if err != nil {
		return detectError(w, r, err)
	}
	res := detectResponse{Width: d.Width, Height: d.Height}
	if s := d.Seals; s != nil {
		out := &sealsResult{Status: statusUnavailable, Reason: s.Reason, Items: []sealItem{}}
		switch s.Status {
		case imageedit.SealsDetected:
			out.Status, out.Model = statusOK, layout.ModelName
			for _, b := range s.Seals {
				out.Items = append(out.Items, sealItem{X: b.X, Y: b.Y, W: b.W, H: b.H, Score: math.Round(b.Score*1000) / 1000})
			}
		case imageedit.SealsNoDetector: // 服务端的 Env 总装着检测器，不会走到这里
			out.Reason = "没有印章检测器"
		}
		res.Results.Seals = out
	}
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}

// detectFields 是检测请求的字段，按这个顺序各一次（图在最后）。
var detectFields = []string{"what", "image"}

const detectHint = "字段应依次为 what、image，各一次"

// fieldError 是 400 invalid_input，details.field 写是哪个字段。
func fieldError(field, format string, args ...any) error {
	return httpx.Invalid(format, args...).WithDetails(map[string]any{"field": field})
}

// receive 读检测请求：what（逗号隔开的检测名）、image（图，写进上传的临时目录）。出错（包括 panic）时临时文件已删；成功时
// 调用方用完 u.Close()。
func (h *Handler) receive(r *http.Request) (what []string, u *file.Upload, err error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, httpx.Invalid("检测要用 multipart/form-data（%s）", detectHint)
	}
	ok := false
	defer func() {
		if !ok {
			u.Close()
			u = nil
		}
	}()
	next := 0 // detectFields 里下一个允许的位置
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, u, file.BodyError(err)
		}
		name := part.FormName()
		idx := slices.Index(detectFields, name)
		switch {
		case name == "":
			return nil, u, httpx.Invalid("multipart 里有一段没有字段名（Content-Disposition 要写 form-data; name=…）：%s", detectHint)
		case idx < 0:
			return nil, u, fieldError(name, "不认识的字段 %q：%s", name, detectHint)
		case idx < next:
			return nil, u, fieldError(name, "字段 %s 重复或顺序不对：%s", name, detectHint)
		case idx > next:
			return nil, u, fieldError(detectFields[next], "缺少字段 %s：%s", detectFields[next], detectHint)
		}
		next = idx + 1
		switch name {
		case "what":
			v, err := file.ReadText(part, name)
			if err != nil {
				return nil, u, err
			}
			if what, err = parseWhat(v); err != nil {
				return nil, u, err
			}
		case "image":
			if u, err = h.files.ReceiveImage(part); err != nil {
				return nil, nil, err
			}
			if _, err := mr.NextPart(); err != io.EOF {
				if err != nil {
					return nil, u, file.BodyError(err)
				}
				return nil, u, fieldError("image", "image 后面不能再有字段：%s", detectHint)
			}
			ok = true
			return what, u, nil
		}
	}
	return nil, u, fieldError(detectFields[next], "缺少字段 %s：%s", detectFields[next], detectHint)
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

// detectError 把检测的错误换成接口的错误：排不上 503 busy（带 Retry-After）；要的内存超过整个预算 413；读图、解码的错同上传
// 的分类（格式不支持 415，坏图、像素超限 400 invalid_image）；客户端断开不算错误；其余 500。
func detectError(w http.ResponseWriter, r *http.Request, err error) error {
	var tl *TooLargeError
	var ee *imageedit.Error
	switch {
	case errors.Is(err, ErrBusy):
		w.Header().Set("Retry-After", strconv.Itoa(RetryAfterSeconds))
		return httpx.NewError(http.StatusServiceUnavailable, httpx.CodeBusy, "图像接口正忙（同时处理的图满了或内存不够），请稍后重试")
	case errors.As(err, &tl):
		return httpx.NewError(http.StatusRequestEntityTooLarge, httpx.CodePayloadTooLarge, tl.Error())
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
		}
	}
	return err
}
