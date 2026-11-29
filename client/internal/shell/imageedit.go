package shell

// M12-2：修图（requirements 5.12、第 6 节"修图引擎"；算法在 imaging/imageedit，约定见 client/BRIDGE.md 的
// "修图（能力 imageedit）"）：
//   - imageedit_preview：从原图快照（只认来源记录，原图走本机图片缓存）解码一次，缩到长边约 2400 留在内存里（最近
//     两张），每次在缩小图上按同一套算法算，编成 JPEG，经取图协议给页面（/shell/img/edit/<n>.jpg）。连续请求时只保证
//     最后一个：新请求来了，旧的不再等（superseded）；解码不跟着取消，做完照样留下。
//   - imageedit_save：从原图全尺寸生成、编码、算 sha、生成封面，带会话上传 POST /api/files/{fid}/edit（同重扫件，
//     server 的拒绝原样交回）。同时只做一个；期间发 imageedit:progress。
//   - 解码和封面、切块同一套（imgdecode），共用进程的内存预算（s.memory，引擎环境 s.engine 里也是它）：超了 too_large。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"doclite/client/internal/detectcache"
	"doclite/client/internal/editenv"
	"doclite/client/internal/imagebatch"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/layoutdetect"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
)

const (
	// editPreviewPrefix 是预览图的地址（在取图地址下面，assets.go 先分给 servePreview）。
	editPreviewPrefix = imagecache.Prefix + "edit/"
	// keepWorks：内存里留几张缩小图；keepPreviews：留几张生成好的预览图（页面可能还在取上一张）。
	keepWorks    = 2
	keepPreviews = 4
	// editTimeout：解码、生成、编码（不含下载、上传）的时限。
	editTimeout = 3 * time.Minute
)

// errSuperseded：有更新的预览请求，这一次的不要了。
var errSuperseded = errors.New("有更新的预览请求")

// editState 是修图的状态。
type editState struct {
	// saving：正在保存（同时只做一个）。
	saving atomic.Bool

	// batch 是批量处理的执行器（M12-4，imagebatch.go）；记录目录建不了时为 nil，batchErr 是原因。
	batch    *imagebatch.Executor
	batchErr error

	mu sync.Mutex
	// preview、batchPreview、opsPreview 是最新的预览、批量预览、操作列表的预览请求（各自只保证最后一个）。
	preview, batchPreview, opsPreview latestSlot
	// works 是最近解码的缩小图（新的在前），flights 是正在解码的。
	works   []editWork
	flights map[string]*editFlight
	// previews 是最近生成的预览图（新的在后）。
	previews []editPreviewImage
	seq      uint64
}

// editWork 是一张原图的缩小图。key 是来源：项目里的页是"文件 id/原图快照 id"，本机图片（M17）是"local/编号"。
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
	// 起点；M21-4 起实际按局部定，见 imaging/imageedit/binarize.go）。没开为 null。
	BinarizeThreshold *int `json:"binarize_threshold"`
	// Cached：缩小图已在内存里（没有重新取原图、解码）。
	Cached    bool  `json:"cached"`
	LoadMS    int64 `json:"load_ms"`
	RenderMS  int64 `json:"render_ms"`
	EncodeMS  int64 `json:"encode_ms"`
	ElapsedMS int64 `json:"elapsed_ms"`
}

// EditTimings 是保存的各阶段耗时（毫秒）。
type EditTimings struct {
	DownloadMS int64 `json:"download_ms"`
	DecodeMS   int64 `json:"decode_ms"`
	RenderMS   int64 `json:"render_ms"`
	EncodeMS   int64 `json:"encode_ms"`
	CoverMS    int64 `json:"cover_ms"`
	UploadMS   int64 `json:"upload_ms"`
}

// EditSaveOutcome 是 imageedit_save 的结果（client/BRIDGE.md），照 pick_and_rescan 的写法：server 收下时 result 是它的
// 响应（原样），拒绝时 error 是它的错误（原样，连不上 status 0、code network）。
type EditSaveOutcome struct {
	Result    json.RawMessage       `json:"result"`
	Error     *upload.RescanFailure `json:"error"`
	Format    string                `json:"format"`
	MimeType  string                `json:"mime_type"`
	ColorMode string                `json:"color_mode"`
	Width     int                   `json:"width"`
	Height    int                   `json:"height"`
	DPI       *int                  `json:"dpi"`
	Size      int64                 `json:"size"`
	SHA256    string                `json:"sha256"`
	Cover     upload.RescanCover    `json:"cover"`
	Attempts  int                   `json:"attempts"`
	EditOps   json.RawMessage       `json:"edit_ops"`
	Timings   EditTimings           `json:"timings"`
	ElapsedMS int64                 `json:"elapsed_ms"`
}

func editErr(kind, code, msg string) *proxy.Error {
	return &proxy.Error{Kind: kind, Code: code, Message: msg}
}

var errEditNotFound = editErr(proxy.KindInvalidRequest, "not_found",
	"这张图不在客户端的来源记录里（图片信息要先经 batch 或 snapshots 接口取得）")

// editError 把修图过程中的错误换成给页面的错误（kind 加 code，见 BRIDGE.md）。
func editError(err error) error {
	var pe *proxy.Error
	var ie *imageedit.Error
	var oe *imagecache.OriginalError
	switch {
	case errors.As(err, &pe):
		return pe
	case errors.Is(err, errSuperseded):
		return editErr(proxy.KindInvalidRequest, "superseded", "有更新的预览请求，这一次的不要了")
	case errors.As(err, &ie):
		switch ie.Code {
		case "io":
			return proxy.InternalDetail("修图时读写本机文件出错", err)
		case imageedit.CodeCanceled:
			return editErr(proxy.KindInvalidRequest, "canceled", "已取消或超时")
		}
		return editErr(proxy.KindInvalidRequest, ie.Code, editenv.Message(ie))
	case errors.As(err, &oe):
		switch {
		case oe.Code == "too_large":
			return editErr(proxy.KindInvalidRequest, imageedit.CodeTooLarge, oe.Message)
		case oe.Status == http.StatusBadGateway || oe.Status == http.StatusServiceUnavailable:
			return editErr(proxy.KindNetwork, "download_failed", "原图取不到："+oe.Message)
		}
		return proxy.InternalDetail("取原图时本机读写出错", err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return editErr(proxy.KindInvalidRequest, "canceled", "已取消或超时")
	}
	return proxy.InternalDetail("修图出错", err)
}

func checkIDs(fileID, snapshotID string) error {
	if _, err := uuid.Parse(fileID); err != nil {
		return proxy.InvalidRequest("文件 id 不对")
	}
	if _, err := uuid.Parse(snapshotID); err != nil {
		return proxy.InvalidRequest("快照 id 不对")
	}
	return nil
}

func dpiPtr(dpi int) *int {
	if dpi <= 0 {
		return nil
	}
	return &dpi
}

func (s *Shell) registerImageEditCommands() {
	s.edit = &editState{flights: map[string]*editFlight{}}
	s.ops = &opsState{detect: detectcache.NewCache(detectSources), local: map[string]*localImage{}, dirs: map[string]string{}}
	if s.layout != nil {
		s.ops.detect.SetLocal(layoutdetect.ReasonLocal, layoutdetect.ReasonLocalPhotos) // 本机图片不连服务端找印章、照片（M19-6、M21-3）
	}
	s.registerImageBatchCommands()
	// M17-2：操作列表、本机图片、存成新文件、写到本机（imageops.go）。
	s.registerImageOpsCommands()

	handle(s, "imageedit_preview", func(ctx context.Context, a struct {
		FileID     string          `json:"fileId"`
		SnapshotID string          `json:"snapshotId"`
		Settings   json.RawMessage `json:"settings"`
		BeforeCrop bool            `json:"beforeCrop"`
	}) (any, error) {
		res, err := s.editPreview(ctx, strings.ToLower(a.FileID), strings.ToLower(a.SnapshotID), a.Settings, a.BeforeCrop)
		if err != nil {
			return nil, editError(err)
		}
		return res, nil
	})

	handle(s, "imageedit_save", func(_ context.Context, a struct {
		FileID            string          `json:"fileId"`
		SnapshotID        string          `json:"snapshotId"`
		ExpectedVersionNo int64           `json:"expectedVersionNo"`
		Settings          json.RawMessage `json:"settings"`
		BatchID           *string         `json:"batchId"`
	}) (any, error) {
		fid, sid := strings.ToLower(a.FileID), strings.ToLower(a.SnapshotID)
		server := s.proxy.Server()
		if server == "" {
			return nil, proxy.NotConfigured()
		}
		if err := checkIDs(fid, sid); err != nil {
			return nil, err
		}
		if a.ExpectedVersionNo < 1 {
			return nil, proxy.InvalidRequest("expectedVersionNo 要是打开时的当前版本号")
		}
		batch := ""
		if a.BatchID != nil {
			if _, err := uuid.Parse(*a.BatchID); err != nil {
				return nil, proxy.InvalidRequest("batchId 不对")
			}
			batch = strings.ToLower(*a.BatchID)
		}
		st, err := imageedit.ParseSettings(a.Settings)
		if err != nil {
			return nil, editError(err)
		}
		if !s.edit.saving.CompareAndSwap(false, true) {
			return nil, editErr(proxy.KindInvalidRequest, "busy", "正在保存另一页，请等它保存完")
		}
		defer s.edit.saving.Store(false)
		// 不跟页面的调用一起取消（同重扫件）：生成、上传都做完，页面重载了也不丢。
		out, err := s.editSave(server, fid, sid, a.ExpectedVersionNo, st, nil, batch)
		if err != nil {
			s.log.Info("修图没有保存", "file_id", fid, "reason", err)
			return nil, editError(err)
		}
		if out.Error != nil {
			s.log.Info("修图上传失败", "file_id", fid, "status", out.Error.Status, "code", out.Error.Code)
		} else {
			s.log.Info("修图已保存", "file_id", fid, "format", out.Format, "bytes", out.Size, "ms", out.ElapsedMS,
				"timings", out.Timings)
		}
		return out, nil
	})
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

func (s *Shell) editPreview(ctx context.Context, fid, sid string, raw json.RawMessage, beforeCrop bool) (*EditPreview, error) {
	started := time.Now()
	if s.proxy.Server() == "" {
		return nil, proxy.NotConfigured()
	}
	if err := checkIDs(fid, sid); err != nil {
		return nil, err
	}
	st, err := imageedit.ParseSettings(raw)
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
	res, err := e.renderPreview(pv, st, beforeCrop, cached, func() bool { return e.latest(&e.preview, gen) })
	if err != nil {
		return nil, err
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	return res, nil
}

// renderPreview 在缩小图上按参数算、编成 JPEG、留下（stillLatest 为 false 时不留，superseded）。
func (e *editState) renderPreview(pv *imageedit.Preview, st imageedit.Settings, beforeCrop, cached bool,
	stillLatest func() bool) (*EditPreview, error) {
	t := time.Now()
	r, threshold, err := pv.Render(st, beforeCrop)
	if err != nil {
		return nil, err
	}
	renderMS := time.Since(t).Milliseconds()
	t = time.Now()
	data, err := imageedit.EncodePreview(r)
	if err != nil {
		return nil, err
	}
	encodeMS := time.Since(t).Milliseconds()
	if !stillLatest() {
		return nil, errSuperseded
	}
	info := pv.Info
	out := imageedit.OutputFor(info, st)
	res := &EditPreview{URL: e.publish(data), Width: r.W, Height: r.H, Format: string(out.Format),
		ColorMode: string(out.ColorMode()), DPI: dpiPtr(info.DPI), Cached: cached, RenderMS: renderMS, EncodeMS: encodeMS}
	if threshold > 0 {
		res.BinarizeThreshold = &threshold
	}
	res.FullWidth, res.FullHeight = imageedit.GeometrySize(info.Width, info.Height, st.Rotate)
	res.OutputWidth, res.OutputHeight = st.OutputSize(info.Width, info.Height)
	if !cached {
		res.LoadMS = pv.LoadMS
	}
	return res, nil
}

// editWork 取一张原图（来源记录里的快照）的缩小图：内存里有就用，没有就取原图、解码（同一张同时只解一次）。ctx 先取消时
// 返回它的原因，解码照常做完、留在内存里。
func (s *Shell) editWork(ctx context.Context, fid, sid string) (*imageedit.Preview, bool, error) {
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
func (s *Shell) editWorkFrom(ctx context.Context, key string, open func() (string, func(), error)) (*imageedit.Preview, bool, error) {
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

func (s *Shell) loadEditWork(key string, open func() (string, func(), error), f *editFlight) {
	e := s.edit
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("修图解码时出错", "source", key, "panic", r)
			f.pv, f.err = nil, proxy.Internal("修图解码时出错（详情见客户端日志）")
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
	f.pv, f.err = s.engine.LoadPreview(ctx, path, imageedit.PreviewLongEdge)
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
	return editPreviewPrefix + name
}

// servePreview 给出预览图（GET /shell/img/edit/<n>.jpg）。和取图地址一样不缓存、失败时是 JSON {code, message}。
func (s *Shell) servePreview(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	fail := func(status int, code, msg string) {
		data, _ := json.Marshal(map[string]string{"code": code, "message": msg})
		h.Set("Content-Type", "application/json")
		h.Set("X-Doclite-Error", code)
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}
	if r.Method != http.MethodGet {
		fail(http.StatusMethodNotAllowed, "method_not_allowed", "只支持 GET")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, editPreviewPrefix)
	var data []byte
	if s.edit != nil {
		s.edit.mu.Lock()
		for _, p := range s.edit.previews {
			if p.name == name {
				data = p.data
			}
		}
		s.edit.mu.Unlock()
	}
	if data == nil {
		fail(http.StatusNotFound, "not_found", "没有这张预览图（只留最近几张）")
		return
	}
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// editSave 是保存：取原图 → 生成、编码、封面 → sha256 → 上传。steps 是处理记录（M22-1，imageops_save 才有；旧界面的
// imageedit_save 是 nil）。返回的 error 是本机这一侧做不了（给页面的错误）；server 的回答在结果里。
func (s *Shell) editSave(server, fid, sid string, expected int64, st imageedit.Settings, steps []imageedit.Step,
	batch string) (*EditSaveOutcome, error) {
	started := time.Now()
	progress := func(phase string, sent, size int64) {
		s.emitEdit("imageedit:progress", map[string]any{"file_id": fid, "phase": phase, "sent": sent, "size": size})
	}
	ops, err := imageedit.EditOpsSteps(st, steps, batch)
	if err != nil {
		return nil, err
	}
	out := &EditSaveOutcome{EditOps: ops}

	progress("downloading", 0, 0)
	t := time.Now()
	orig, ok, err := s.images.FetchOriginal(context.Background(), fid, sid)
	if !ok {
		return nil, errEditNotFound
	}
	if err != nil {
		return nil, err
	}
	out.Timings.DownloadMS = time.Since(t).Milliseconds()

	ctx, cancel := context.WithTimeout(context.Background(), editTimeout)
	defer cancel()
	var cover []byte
	out.Cover = upload.RescanCover{Status: upload.CoverNotGenerated}
	p, err := s.engine.Generate(ctx, orig.Path, st, imageedit.GenerateOptions{
		Progress: func(phase string) { progress(phase, 0, 0) },
		Cover: func(img image.Image) {
			t := time.Now()
			data, err := upload.EncodeCover(img, 1)
			ms := time.Since(t).Milliseconds()
			out.Timings.CoverMS = ms
			if err != nil {
				reason := err.Error()
				out.Cover.Reason = &reason
				return
			}
			cover = data
			out.Cover = upload.RescanCover{Status: upload.CoverIncluded, MS: &ms}
		},
	})
	orig.Release()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(p.Data)
	out.SHA256 = hex.EncodeToString(sum[:])
	out.Format, out.MimeType = string(p.Output.Format), p.Output.Format.MIME()
	out.ColorMode = string(p.Output.ColorMode())
	out.Width, out.Height, out.DPI, out.Size = p.Width, p.Height, dpiPtr(p.DPI), int64(len(p.Data))
	out.Timings.DecodeMS, out.Timings.RenderMS, out.Timings.EncodeMS = p.DecodeMS, p.RenderMS, p.EncodeMS

	t = time.Now()
	up, err := s.uploads.api.Edit(context.Background(), server, fid, upload.EditInput{
		ExpectedVersionNo: expected, EditOps: ops, SHA256: out.SHA256, Cover: cover,
		FileName: "v." + p.Output.Format.Ext(), Data: p.Data,
	}, func(sent, size int64) { progress("uploading", sent, size) })
	if err != nil {
		var ue *upload.UserError
		if errors.As(err, &ue) {
			return nil, proxy.InvalidRequest(ue.Msg)
		}
		return nil, err
	}
	s.ops.forgetCurrent(fid) // 这一页的当前版本变了（或 409：已经被别人改了）
	out.Timings.UploadMS = time.Since(t).Milliseconds()
	out.Result, out.Error, out.Attempts = up.Result, up.Error, up.Attempts
	if up.CoverRejected != nil {
		ms := out.Cover.MS
		out.Cover = upload.RescanCover{Status: upload.CoverRejected, Reason: up.CoverRejected, MS: ms}
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	return out, nil
}
