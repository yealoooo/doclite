package editsvc

// 预览（BRIDGE.md 的"修图"）：M31-3 起都在服务端算（POST /api/files/{fid}/preview-ops、/api/imaging/preview），壳只把服务端
// 返回的预览图留几张、经取图协议给页面（/shell/img/edit/<n>.jpg）。连续请求时只保证最后一个：新请求来了，旧的不再等（superseded）。

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"doclite/client/internal/bridge"
	"doclite/client/internal/imagecache"
	"doclite/imaging/imageedit"
)

const (
	// PreviewPrefix 是预览图的地址（在取图地址下面，壳的资产服务器先分给 [Service.ServePreview]）。
	PreviewPrefix = imagecache.Prefix + "edit/"
	// keepWorks：内存里留几张缩小图；keepPreviews：留几张生成好的预览图（页面可能还在取上一张）。
	keepWorks    = 2
	keepPreviews = 4
	// editTimeout：解码、生成、编码（不含下载、上传）的时限。
	editTimeout = 3 * time.Minute
)

// editState 是预览、保存的状态。
type editState struct {
	// saving：正在保存（同时只做一个）。
	saving atomic.Bool

	mu sync.Mutex
	// preview、opsPreview 是最新的预览、操作列表的预览请求（各自只保证最后一个）。
	preview, opsPreview latestSlot
	// previews 是最近生成的预览图（新的在后）。
	previews []editPreviewImage
	seq      uint64
}

type editPreviewImage struct {
	name string
	data []byte
}

// EditPreview 是 imageedit_preview 的结果（client/BRIDGE.md）。
type EditPreview struct {
	URL string `json:"url"`
	// Width、Height 是预览图的尺寸。
	Width  int `json:"width"`
	Height int `json:"height"`
	// FullWidth、FullHeight 是全尺寸原图旋转、纠斜之后的尺寸（裁剪框的坐标系）。
	FullWidth  int `json:"full_width"`
	FullHeight int `json:"full_height"`
	// OutputWidth、OutputHeight 是保存时生成的图的尺寸（裁掉之后）。
	OutputWidth  int `json:"output_width"`
	OutputHeight int `json:"output_height"`
	// Format、ColorMode、DPI 是保存时的输出：jpeg、png、tiff；bw、gray、color；DPI 原图没写时为 null。
	Format    string `json:"format"`
	ColorMode string `json:"color_mode"`
	DPI       *int   `json:"dpi"`
	// BinarizeThreshold 是开了二值化时这次预览的阈值：手动是设的；自动是在缩小图上算出来的整页一个阈值的等价值（切到手动时的
	// 起点；实际按局部定，见 imaging/imageedit/binarize.go）。没开为 null。
	BinarizeThreshold *int `json:"binarize_threshold"`
	// Cached：缩小图已在内存里（没有重新取原图、解码）。
	Cached    bool  `json:"cached"`
	LoadMS    int64 `json:"load_ms"`
	RenderMS  int64 `json:"render_ms"`
	EncodeMS  int64 `json:"encode_ms"`
	ElapsedMS int64 `json:"elapsed_ms"`
}

func dpiPtr(dpi int) *int {
	if dpi <= 0 {
		return nil
	}
	return &dpi
}

// latestSlot 是"连续请求时只保证最后一个"：gen 是最新的请求，cancel 让上一个请求不再等。
type latestSlot struct {
	gen    uint64
	cancel context.CancelCauseFunc
}

// begin 在 slot 上登记一个新的请求：上一个请求不再等（superseded）。返回的 done 在请求结束时调用。
func (e *editState) begin(ctx context.Context, slot *latestSlot) (context.Context, uint64, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	e.mu.Lock()
	if slot.cancel != nil {
		slot.cancel(errSuperseded)
	}
	slot.gen++
	gen := slot.gen
	slot.cancel = cancel
	e.mu.Unlock()
	return ctx, gen, func() {
		e.mu.Lock()
		if slot.gen == gen {
			slot.cancel = nil
		}
		e.mu.Unlock()
		cancel(nil)
	}
}

func (e *editState) latest(slot *latestSlot, gen uint64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slot.gen == gen
}

// PreviewRequest 是 imageedit_preview 的参数。
type PreviewRequest struct {
	FileID     bridge.ID `json:"fileId"`
	SnapshotID bridge.ID `json:"snapshotId"`
	// Settings 是修图参数（JSON，imaging/imageedit 的 Settings）。
	Settings json.RawMessage `json:"settings"`
	// BeforeCrop：画裁掉之前的整张（调裁剪框时）。
	BeforeCrop bool `json:"beforeCrop"`
}

// Preview 是 imageedit_preview：在原图快照的缩小图上按参数画预览（连续请求只保证最后一个）。
func (s *Service) Preview(ctx context.Context, r PreviewRequest) (*EditPreview, error) {
	res, err := s.preview(ctx, r)
	if err != nil {
		return nil, editError(err)
	}
	return res, nil
}

func (s *Service) preview(ctx context.Context, r PreviewRequest) (*EditPreview, error) {
	server := s.api.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	if !r.FileID.Valid() {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	if !r.SnapshotID.Valid() {
		return nil, bridge.InvalidRequest("快照 id 不对")
	}
	if st, err := imageedit.ParseSettings(r.Settings); err != nil {
		return nil, err
	} else if !imageedit.Same(st, imageedit.Settings{}) {
		return nil, bridge.InvalidRequest("只能看版本本来的样子（settings 要是 {}；改参数看效果用 imageops_preview）")
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.preview)
	defer done()
	body := map[string]any{"ops": json.RawMessage("[]"), "snapshot_id": r.SnapshotID.String()}
	head, data, err := s.api.PostJSONMixed(ctx, server, "/api/files/"+r.FileID.String()+"/preview-ops", body)
	if err != nil {
		return nil, previewError(ctx, err)
	}
	if !e.latest(&e.preview, gen) {
		return nil, errSuperseded
	}
	var res struct {
		Preview *EditPreview `json:"preview"`
	}
	if err := json.Unmarshal(head, &res); err != nil || res.Preview == nil {
		return nil, bridge.InternalDetail("服务器的响应格式不对", err)
	}
	res.Preview.URL = e.publish(data)
	return res.Preview, nil
}

// publish 留下一张预览图，返回它的地址。
func (e *editState) publish(data []byte) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seq++
	name := strconv.FormatUint(e.seq, 10) + ".jpg"
	e.previews = append(e.previews, editPreviewImage{name: name, data: data})
	if len(e.previews) > keepPreviews {
		e.previews = e.previews[len(e.previews)-keepPreviews:]
	}
	return PreviewPrefix + name
}

// ServePreview 给出预览图（GET /shell/img/edit/<n>.jpg）。和取图地址一样不缓存、失败时是 JSON {code, message}。
func (s *Service) ServePreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		serveFail(w, http.StatusMethodNotAllowed, "method_not_allowed", "只支持 GET")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, PreviewPrefix)
	var data []byte
	s.edit.mu.Lock()
	for _, p := range s.edit.previews {
		if p.name == name {
			data = p.data
		}
	}
	s.edit.mu.Unlock()
	if data == nil {
		serveFail(w, http.StatusNotFound, "not_found", "没有这张预览图（只留最近几张）")
		return
	}
	serveJPEG(w, data)
}

// serveFail 回取图地址的错误：不缓存，JSON {code, message}，X-Doclite-Error 是 code。
func serveFail(w http.ResponseWriter, status int, code, msg string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	data, _ := json.Marshal(map[string]string{"code": code, "message": msg})
	h.Set("Content-Type", "application/json")
	h.Set("X-Doclite-Error", code)
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// serveJPEG 回一张 JPEG（不缓存）。
func serveJPEG(w http.ResponseWriter, data []byte) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
