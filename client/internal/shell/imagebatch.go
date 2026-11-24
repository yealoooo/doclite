package shell

// M12-4：自动检测和批量处理（requirements 5.12"图像处理页"；约定见 client/BRIDGE.md 的"自动检测、批量处理"）：
//   - imageedit_detect：修图窗口的"自动""自动去黑边"（M13 加了自动转正、找装订孔，M14 加了弯曲矫正），在预览的缩小图上测（同一张原图在
//     窗口里和批量里是同一张缩小图，测出来一样）；
//   - imageedit_batch_preview：合并一页的参数、自动测，画处理前后两张预览，不保存；
//   - imageedit_batch_*：批量执行器在 internal/imagebatch（记录在数据目录的 imageedit/batches），事件 imageedit:batch。

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"doclite/client/internal/imagebatch"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
)

// EditDetect 是 imageedit_detect 的结果（BRIDGE.md）。Holes 没测时为 nil（null），没找到是空的（[]）。
type EditDetect struct {
	Orient     *DetectOrient `json:"orient"`
	Deskew     *DetectDeskew `json:"deskew"`
	Dewarp     *DetectDewarp `json:"dewarp"`
	Crop       *DetectBox    `json:"crop"`
	Holes      []DetectBox   `json:"holes"`
	FullWidth  int           `json:"full_width"`
	FullHeight int           `json:"full_height"`
	ElapsedMS  int64         `json:"elapsed_ms"`
}

// DetectOrient：rotate 为 nil 表示测不出（M13）。
type DetectOrient struct {
	Rotate *int `json:"rotate"`
}

// DetectDeskew：angle 为 nil 表示测不出。
type DetectDeskew struct {
	Angle *float64 `json:"angle"`
}

// DetectDewarp：grid 为 nil 表示测不出、行本来就直（M14）。
type DetectDewarp struct {
	Grid *imageedit.Dewarp `json:"grid"`
}

// DetectBox 是测出的纸面框、装订孔的框（全尺寸、旋转纠斜之后的坐标）。
type DetectBox struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// BatchPreview 是 imageedit_batch_preview 的结果（BRIDGE.md）。
type BatchPreview struct {
	FileID         string             `json:"file_id"`
	VersionNo      int64              `json:"version_no"`
	Changed        bool               `json:"changed"`
	SettingsBefore json.RawMessage    `json:"settings_before"`
	SettingsAfter  imageedit.Settings `json:"settings_after"`
	Before         *EditPreview       `json:"before"`
	After          *EditPreview       `json:"after"`
	ElapsedMS      int64              `json:"elapsed_ms"`
}

// batchesDir 是批次记录的目录。
func batchesDir(dataDir string) string { return filepath.Join(dataDir, "imageedit", "batches") }

func (s *Shell) registerImageBatchCommands() {
	e := s.edit
	e.batch, e.batchErr = imagebatch.New(imagebatch.Config{
		Dir: batchesDir(s.cfg.DataDir), Log: s.log, API: s.uploads.api, Images: s.images, Server: s.proxy.Server,
		Detect: s.ops.detect, Changed: s.ops.forgetCurrent, Engine: s.engine,
		Emit: func(ev imagebatch.Event) { s.emitEdit("imageedit:batch", ev) },
	})
	if e.batchErr != nil {
		s.log.Error("批量修图的记录目录用不了", "err", e.batchErr)
	}
	executor := func() (*imagebatch.Executor, error) {
		if e.batch == nil {
			return nil, proxy.InternalDetail("批量修图不可用", e.batchErr)
		}
		return e.batch, nil
	}

	handle(s, "imageedit_detect", func(ctx context.Context, a struct {
		FileID     string          `json:"fileId"`
		SnapshotID string          `json:"snapshotId"`
		Settings   json.RawMessage `json:"settings"`
		Detect     []string        `json:"detect"`
	}) (any, error) {
		res, err := s.editDetect(ctx, strings.ToLower(a.FileID), strings.ToLower(a.SnapshotID), a.Settings, a.Detect)
		if err != nil {
			return nil, editError(err)
		}
		return res, nil
	})

	handle(s, "imageedit_batch_preview", func(ctx context.Context, a struct {
		FileID string          `json:"fileId"`
		Ops    json.RawMessage `json:"ops"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		res, err := s.batchPreview(ctx, ex, strings.ToLower(a.FileID), a.Ops)
		if err != nil {
			return nil, editError(err)
		}
		return res, nil
	})

	handle(s, "imageedit_batch_start", func(_ context.Context, a struct {
		ProjectID string          `json:"projectId"`
		Label     string          `json:"label"`
		FileIDs   []string        `json:"fileIds"`
		Ops       json.RawMessage `json:"ops"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Start(a.ProjectID, a.Label, a.FileIDs, a.Ops)
	})

	handle(s, "imageedit_batch_status", func(_ context.Context, a struct {
		ProjectID string `json:"projectId"`
		Pages     bool   `json:"pages"`
		// InplaceOnly（M17-2）：只找去向是原位置的最近一批。
		InplaceOnly bool `json:"inplaceOnly"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		st, err := ex.StatusOf(a.ProjectID, a.Pages, a.InplaceOnly)
		if err != nil || st == nil {
			return nil, err // 没有为 null
		}
		return st, nil
	})

	handle(s, "imageedit_batch_pause", func(_ context.Context, a struct {
		BatchID string `json:"batchId"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Pause(a.BatchID)
	})

	handle(s, "imageedit_batch_resume", func(_ context.Context, a struct {
		BatchID     string `json:"batchId"`
		RetryFailed bool   `json:"retryFailed"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Resume(a.BatchID, a.RetryFailed)
	})

	handle(s, "imageedit_batch_undo", func(_ context.Context, a struct {
		BatchID string `json:"batchId"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Undo(a.BatchID)
	})
}

// stopImageBatch：壳退出时暂停正在跑的一批、写好记录。
func (s *Shell) stopImageBatch() {
	if s.edit != nil && s.edit.batch != nil {
		s.edit.batch.Shutdown()
	}
}

// editDetect 是 imageedit_detect：在预览的缩小图上自动测（BRIDGE.md）。
func (s *Shell) editDetect(ctx context.Context, fid, sid string, raw json.RawMessage, detect []string) (*EditDetect, error) {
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
	want := map[string]bool{}
	for _, d := range detect {
		switch {
		case (d == "orient" || d == "deskew" || d == "dewarp" || d == "crop" || d == "holes") && !want[d]:
			want[d] = true
		default:
			return nil, proxy.InvalidRequest("detect 只能是 orient、deskew、dewarp、crop、holes，不重复")
		}
	}
	if len(want) == 0 {
		return nil, proxy.InvalidRequest("detect 至少要有一项")
	}
	if !s.images.Known(fid, sid) {
		return nil, errEditNotFound
	}
	pv, _, err := s.editWork(ctx, fid, sid)
	if err != nil {
		return nil, err
	}
	// 按 orient → deskew → dewarp → crop、holes 的顺序测：orient 测出的方向、deskew 测出的角度、dewarp 测出的网格给后面几项用。
	det := pv.Detector()
	res := &EditDetect{}
	rot := st.Rotate
	if want["orient"] {
		res.Orient = &DetectOrient{}
		if r, ok := det.DetectOrient(); ok {
			res.Orient.Rotate, rot = &r, r
		}
	}
	res.FullWidth, res.FullHeight = imageedit.GeometrySize(pv.Info.Width, pv.Info.Height, rot)
	var angle float64
	if st.Deskew != nil {
		angle = st.Deskew.Angle
	}
	if want["deskew"] {
		res.Deskew = &DetectDeskew{}
		angle = 0
		if a, ok := det.DetectDeskew(rot); ok {
			res.Deskew.Angle = &a
			if math.Abs(a) >= imageedit.DeskewMin {
				angle = a
			}
		}
	}
	dw := st.Dewarp
	switch {
	case want["dewarp"]:
		dw = det.DetectDewarp(rot, angle)
		res.Dewarp = &DetectDewarp{Grid: dw}
	case (want["crop"] || want["holes"]) && imageedit.DewarpStale(st, rot, angle):
		// 这次测出了新的方向、角度，原来的网格对不上了：同合并，按新的图重测再给去黑边、找装订孔用（结果里 dewarp 仍是 null）。
		dw = det.DetectDewarp(rot, angle)
	}
	if want["crop"] {
		if c := det.DetectCrop(rot, angle, dw); c != nil {
			res.Crop = &DetectBox{X: c.X, Y: c.Y, W: c.W, H: c.H}
		}
	}
	if want["holes"] {
		res.Holes = []DetectBox{}
		for _, b := range det.DetectHoles(rot, angle, dw) {
			res.Holes = append(res.Holes, DetectBox{X: b.X, Y: b.Y, W: b.W, H: b.H})
		}
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	return res, nil
}

// batchPreview 是 imageedit_batch_preview：取一页的当前版本（同批量执行，也记来源）、合并、自动测，画处理前后两张预览。
func (s *Shell) batchPreview(ctx context.Context, ex *imagebatch.Executor, fid string, rawOps json.RawMessage) (*BatchPreview, error) {
	started := time.Now()
	server := s.proxy.Server()
	if server == "" {
		return nil, proxy.NotConfigured()
	}
	if _, err := uuid.Parse(fid); err != nil {
		return nil, proxy.InvalidRequest("文件 id 不对")
	}
	ops, err := imageedit.ParseOps(rawOps)
	if err != nil {
		return nil, err
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.batchPreview)
	defer done()
	stillLatest := func() bool { return e.latest(&e.batchPreview, gen) }

	snaps, err := ex.Snapshots(ctx, server, fid)
	if err != nil {
		return nil, snapshotsError(ctx, err)
	}
	cur := snaps.Current()
	if cur == nil {
		return nil, editErr(proxy.KindInvalidRequest, "not_found", "这一页没有版本")
	}
	before, err := cur.Settings()
	if err != nil {
		return nil, err
	}
	pv, cached, err := s.editWork(ctx, fid, cur.Base())
	if err != nil {
		return nil, err
	}
	if !stillLatest() {
		return nil, errSuperseded
	}
	// 检测经过共用的缓存（键同 opsLoad：文件 id + 原图快照），预览时测成的照片、书脊阴影执行批量时直接用（M21-3 审查）。
	after := imageedit.Merge(before, ops, pv.Info.Width, pv.Info.Height, pv.Info.ColorMode,
		s.ops.detect.Detector(fid+"/"+cur.Base(), pv.Detector()))
	res := &BatchPreview{FileID: fid, VersionNo: cur.VersionNo, Changed: !imageedit.Same(before, after),
		SettingsBefore: json.RawMessage("{}"), SettingsAfter: after}
	if cur.HasSettings() { // 当前版本没有参数（原始上传、重扫、复制、恢复成没修过的那一版）时是 {}
		res.SettingsBefore, _ = json.Marshal(before)
	}
	if res.Before, err = e.renderPreview(pv, before, false, cached, stillLatest); err != nil {
		return nil, err
	}
	if res.After, err = e.renderPreview(pv, after, false, true, stillLatest); err != nil {
		return nil, err
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	res.Before.ElapsedMS, res.After.ElapsedMS = res.ElapsedMS, res.ElapsedMS
	return res, nil
}

// snapshotsError 把批量预览取 snapshots 的错误换成给页面的错误：404 是 not_found，server 的其他拒绝带它的 code，
// 连不上是 network。
func snapshotsError(ctx context.Context, err error) error {
	var ae *upload.APIError
	var ne *upload.NetError
	switch {
	case ctx.Err() != nil:
		if errors.Is(context.Cause(ctx), errSuperseded) {
			return errSuperseded
		}
		return editErr(proxy.KindInvalidRequest, "canceled", "已取消")
	case upload.ServerChanged(err):
		return proxy.InvalidRequest("服务器地址换了")
	case errors.As(err, &ae) && ae.Status == 404:
		return editErr(proxy.KindInvalidRequest, "not_found", "这一页不存在或已删除")
	case errors.As(err, &ae):
		return editErr(proxy.KindInvalidRequest, ae.Code, ae.Message)
	case errors.As(err, &ne):
		return proxy.Network(ne.Msg)
	}
	return proxy.InternalDetail("取这一页的版本出错", err)
}
