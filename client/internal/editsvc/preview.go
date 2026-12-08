package editsvc

// 单页预览（BRIDGE.md 的"修图（能力 imageedit）"）：从原图快照（只认来源记录，原图走本机图片缓存）解码一次，缩到长边约 2400
// 留在内存里（最近两张），每次在缩小图上按同一套算法算，编成 JPEG，经取图协议给页面（/shell/img/edit/<n>.jpg）。连续请求时
// 只保证最后一个：新请求来了，旧的不再等（superseded）；解码不跟着取消，做完照样留下。解码和封面、切块同一套（imgdecode），
// 共用进程的内存预算：超了 too_large。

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
	"doclite/imaging/imgencode"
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
	// works 是最近解码的缩小图（新的在前），flights 是正在解码的。
	works   []editWork
	flights map[string]*editFlight
	// previews 是最近生成的预览图（新的在后）。
	previews []editPreviewImage
	seq      uint64
}

// editWork 是一张原图的缩小图。key 是来源：项目里的页是"文件 id/原图快照 id"，本机图片是"local/编号"。
type editWork struct {
	key string
	pv  *imageedit.Preview
}

type editFlight struct {
	done chan struct{}
	pv   *imageedit.Preview
	err  error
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
	started := time.Now()
	if s.api.Server() == "" {
		return nil, bridge.NotConfigured()
	}
	if !r.FileID.Valid() {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	if !r.SnapshotID.Valid() {
		return nil, bridge.InvalidRequest("快照 id 不对")
	}
	fid, sid := r.FileID.String(), r.SnapshotID.String()
	st, err := imageedit.ParseSettings(r.Settings)
	if err != nil {
		return nil, err
	}
	// 只认来源记录：内存里的缩小图也要求快照还在记录里（登录、退出、换服务器时记录清空）。
	if !s.images.Known(fid, sid) {
		return nil, errEditNotFound
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.preview)
	defer done()
	pv, cached, err := s.editWork(ctx, fid, sid)
	if err != nil {
		return nil, err
	}
	if !e.latest(&e.preview, gen) {
		return nil, errSuperseded
	}
	res, err := e.renderPreview(pv, st, renderOptions{beforeCrop: r.BeforeCrop, cached: cached,
		stillLatest: func() bool { return e.latest(&e.preview, gen) }})
	if err != nil {
		return nil, err
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	return res, nil
}

// renderOptions 是 [editState.renderPreview] 的选项。
type renderOptions struct {
	// beforeCrop：画裁掉之前的整张；cached：缩小图本来就在内存里。
	beforeCrop, cached bool
	// stillLatest 为 false 时不留这张预览图（superseded）。
	stillLatest func() bool
}

// renderPreview 在缩小图上按参数算、编成 JPEG、留下。
func (e *editState) renderPreview(pv *imageedit.Preview, st imageedit.Settings, o renderOptions) (*EditPreview, error) {
	t := time.Now()
	r, threshold, err := pv.Render(st, o.beforeCrop)
	if err != nil {
		return nil, err
	}
	renderMS := time.Since(t).Milliseconds()
	t = time.Now()
	data, err := imgencode.EncodePreview(r)
	if err != nil {
		return nil, err
	}
	encodeMS := time.Since(t).Milliseconds()
	if !o.stillLatest() {
		return nil, errSuperseded
	}
	info := pv.Info
	out := imageedit.OutputFor(info, st)
	res := &EditPreview{URL: e.publish(data), Width: r.W, Height: r.H, Format: string(out.Format),
		ColorMode: string(out.ColorMode()), DPI: dpiPtr(info.DPI), Cached: o.cached, RenderMS: renderMS, EncodeMS: encodeMS}
	if threshold > 0 {
		res.BinarizeThreshold = &threshold
	}
	res.FullWidth, res.FullHeight = imageedit.GeometrySize(info.Width, info.Height, st.Rotate)
	res.OutputWidth, res.OutputHeight = st.OutputSize(info.Width, info.Height)
	if !o.cached {
		res.LoadMS = pv.LoadMS
	}
	return res, nil
}

// editWork 取一张原图（来源记录里的快照）的缩小图：内存里有就用，没有就取原图、解码（同一张同时只解一次）。ctx 先取消时
// 返回它的原因，解码照常做完、留在内存里。
func (s *Service) editWork(ctx context.Context, fid, sid string) (*imageedit.Preview, bool, error) {
	return s.editWorkFrom(ctx, fid+"/"+sid, func() (string, func(), error) {
		orig, ok, err := s.images.FetchOriginal(context.Background(), fid, sid)
		if !ok {
			return "", nil, errEditNotFound
		}
		if err != nil {
			return "", nil, err
		}
		return orig.Path, orig.Release, nil
	})
}

// editWorkFrom 是 editWork 的通用部分：open 给出原图的本机路径（和用完后的清理，可为 nil）。
func (s *Service) editWorkFrom(ctx context.Context, key string, open func() (string, func(), error)) (*imageedit.Preview, bool, error) {
	e := s.edit
	e.mu.Lock()
	for i, w := range e.works {
		if w.key == key {
			copy(e.works[1:i+1], e.works[:i])
			e.works[0] = w
			e.mu.Unlock()
			return w.pv, true, nil
		}
	}
	f := e.flights[key]
	if f == nil {
		f = &editFlight{done: make(chan struct{})}
		e.flights[key] = f
		go s.loadEditWork(key, open, f)
	}
	e.mu.Unlock()
	select {
	case <-f.done:
		return f.pv, false, f.err
	case <-ctx.Done():
		return nil, false, context.Cause(ctx)
	}
}

func (s *Service) loadEditWork(key string, open func() (string, func(), error), f *editFlight) {
	e := s.edit
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("修图解码时出错", "source", key, "panic", r)
			f.pv, f.err = nil, bridge.Internal("修图解码时出错（详情见客户端日志）")
		}
		e.mu.Lock()
		delete(e.flights, key)
		if f.err == nil {
			e.works = append([]editWork{{key: key, pv: f.pv}}, e.works...)
			if len(e.works) > keepWorks {
				e.works = e.works[:keepWorks]
			}
		}
		e.mu.Unlock()
		close(f.done)
	}()
	path, release, err := open()
	if err != nil {
		f.err = err
		return
	}
	if release != nil {
		defer release()
	}
	ctx, cancel := context.WithTimeout(context.Background(), editTimeout)
	defer cancel()
	f.pv, f.err = s.env.LoadPreview(ctx, path, imageedit.PreviewLongEdge)
	if f.err == nil {
		s.log.Debug("修图预览：解码原图", "source", key, "size", strconv.Itoa(f.pv.Img.W)+"×"+strconv.Itoa(f.pv.Img.H),
			"ms", f.pv.LoadMS)
	}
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
