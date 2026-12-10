package editsvc

// 图像处理的操作（能力 imageops；约定见 client/BRIDGE.md 的"图像处理的操作"）：界面给一串操作，叠到这一页当前的参数上
// （imaging/imageops，单页预览、单页保存、批量同一份），自动的自己测。来源除了项目里的页，还可以是这一组本机图片（local.go）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"doclite/client/internal/bridge"
	"doclite/client/internal/detectcache"
	"doclite/client/internal/editbatch"
	"doclite/client/internal/serverapi"
	"doclite/client/internal/upload"
	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/versions"
)

const (
	// currentTTL：预览时读到的一页的当前版本留多久（拖滑块时不每次都发 GET snapshots）；keepCurrent：最多留几页的。
	currentTTL  = 10 * time.Second
	keepCurrent = 64
)

// opsState 是 imageops 的状态：这一组本机图片、选过的输出文件夹、读到的当前版本、自动检测结果和版本差异的缓存。
type opsState struct {
	detect *detectcache.Cache

	mu         sync.Mutex
	local      map[string]*localImage
	thumbBytes int64
	// dropped 是拖进图像处理页、页面还没取走的路径。
	dropped []string
	// dirs 是选过的输出文件夹（编号 → 路径），dirOrder 是先后。
	dirs     map[string]string
	dirOrder []string
	// current 是预览时读到的各页的当前版本（文件 id → 读到的），留 currentTTL。
	current map[string]currentEntry
	// userID 是上次登录成功的用户（换了用户时丢掉不存盘的批）。
	userID string
	// diffs 是算过的版本差异（versions.go）。
	diffs diffCache
}

type currentEntry struct {
	server string
	snaps  *editbatch.Snapshots
	at     time.Time
}

// forgetCurrent 作废读到的一页的当前版本（保存了、批量处理了这一页、409 conflict）；fid 为空时全部作废。
func (o *opsState) forgetCurrent(fid string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if fid == "" {
		o.current = nil
		return
	}
	delete(o.current, fid)
}

// Source 是 imageops_preview 的 source、imageops_batch_start 的 sources 的一项（BRIDGE.md 的 Source / BatchSource）：
// 项目里的页（fileId），或这一组本机图片里的一张（localId）。
type Source struct {
	FileID  bridge.ID `json:"fileId"`
	LocalID string    `json:"localId"`
	Name    string    `json:"name"`
}

// oneOf：fileId、localId 正好给了一个。
func (src Source) oneOf() bool { return src.FileID.Empty() != (src.LocalID == "") }

// OpsPreview 是 imageops_preview 的结果（BRIDGE.md）。
type OpsPreview struct {
	VersionNo      *int64             `json:"version_no"`
	SnapshotID     *string            `json:"snapshot_id"`
	Changed        bool               `json:"changed"`
	SettingsBefore json.RawMessage    `json:"settings_before"`
	SettingsAfter  imageedit.Settings `json:"settings_after"`
	Results        []imageops.Result  `json:"results"`
	Preview        *EditPreview       `json:"preview"`
	// Boxes 是 settings_after 里的照片框、章框、局部处理的框在这张预览对应的全尺寸输出上的位置。
	Boxes     versions.PreviewBoxes `json:"boxes"`
	ElapsedMS int64                 `json:"elapsed_ms"`
}

// OpsSaveOutcome 是 imageops_save 的结果：保存的结果（EditSaveOutcome），另带 changed（false 时什么都没传，result、error 都是 null）。
type OpsSaveOutcome struct {
	EditSaveOutcome
	Changed bool `json:"changed"`
}

// opsPage 是合成一页要用的：现在的参数、原图的缩小图、检测器。
type opsPage struct {
	versionNo  *int64
	snapshotID *string
	// base 是原图的快照（项目里的页）；local：来源是本机图片。
	base     string
	local    bool
	before   imageedit.Settings
	hasPrior bool // 当前版本有参数（settings_before 不是 {}）
	pv       *imageedit.Preview
	cached   bool
	key      string
}

// loadPage 取一页的当前状态：项目里的页读当前版本（同批量：壳自己发 snapshots、带会话，同时记来源），原图是它的 base；本机
// 图片就是那个文件、参数是空的。fresh：不用缓存的当前版本，重读并更新缓存（保存前；预览带 fresh 时）。
func (s *Service) loadPage(ctx context.Context, src Source, fresh bool) (*opsPage, error) {
	if !src.oneOf() {
		return nil, bridge.InvalidRequest("source 要么是 fileId，要么是 localId")
	}
	if src.LocalID != "" {
		img := s.ops.localImage(src.LocalID)
		if img == nil {
			return nil, errNoLocalImage
		}
		pg := &opsPage{key: detectcache.LocalKey(img.id), local: true}
		var err error
		pg.pv, pg.cached, err = s.editWorkFrom(ctx, pg.key, func() (string, func(), error) { return img.path, nil, nil })
		return pg, err
	}
	if !src.FileID.Valid() {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	fid := src.FileID.String()
	server := s.api.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	snaps, err := s.currentVersions(ctx, server, fid, fresh)
	if err != nil {
		return nil, snapshotsError(ctx, err)
	}
	cur := snaps.Current()
	if cur == nil {
		return nil, bridge.Invalid("not_found", "这一页没有版本")
	}
	pg := &opsPage{versionNo: &cur.VersionNo, snapshotID: &cur.SnapshotID, base: cur.Base(), hasPrior: cur.HasSettings(),
		key: detectcache.PageKey(fid, cur.Base())}
	if pg.before, err = cur.Settings(); err != nil {
		return nil, err
	}
	pg.pv, pg.cached, err = s.editWork(ctx, fid, pg.base)
	return pg, err
}

// currentVersions 读一页的全部版本（GET snapshots，同时记来源）。预览时同一页 currentTTL 内读到的直接用（原图还在来源记录里
// 才用：登录、退出时来源记录清空）；fresh 时总是重读。
func (s *Service) currentVersions(ctx context.Context, server, fid string, fresh bool) (*editbatch.Snapshots, error) {
	o := s.ops
	if !fresh {
		o.mu.Lock()
		ent, ok := o.current[fid]
		o.mu.Unlock()
		if ok && ent.server == server && time.Since(ent.at) < currentTTL {
			if cur := ent.snaps.Current(); cur != nil && s.images.Known(fid, cur.Base()) {
				return ent.snaps, nil
			}
		}
	}
	snaps, err := editbatch.FetchSnapshots(ctx, s.api, s.images, server, fid)
	if err != nil {
		o.forgetCurrent(fid)
		return nil, err
	}
	o.mu.Lock()
	if o.current == nil || len(o.current) >= keepCurrent {
		o.current = map[string]currentEntry{}
	}
	o.current[fid] = currentEntry{server: server, snaps: snaps, at: time.Now()}
	o.mu.Unlock()
	return snaps, nil
}

// compose 在这一页上合成（单页：带【手动】的操作都生效）。本机图片找印章不连服务端。
func (s *Service) compose(pg *opsPage, ops []imageops.Op) (imageedit.Settings, []imageops.Result, error) {
	info := pg.pv.Info
	detector := s.ops.detect.Detector
	if pg.local {
		detector = s.ops.detect.LocalDetector
	}
	return imageops.Compose(pg.before, ops, true, info.Width, info.Height, info.ColorMode, detector(pg.key, pg.pv.Detector()))
}

// OpsPreviewRequest 是 imageops_preview 的参数。
type OpsPreviewRequest struct {
	Source Source `json:"source"`
	// Ops 是操作列表（JSON，imaging/imageops）。
	Ops json.RawMessage `json:"ops"`
	// Fresh：重读这一页的当前版本（界面自己调接口出了新版本之后的第一次预览）。
	Fresh bool `json:"fresh"`
	// BeforeCrop：画停在擦除、裁剪之前的整张（调整裁边时看的图，同 imageedit_preview 的 beforeCrop；M29-2）。
	BeforeCrop bool `json:"beforeCrop"`
}

// OpsPreview 是 imageops_preview：合成 + 画预览（连续请求只保证最后一个）。
func (s *Service) OpsPreview(ctx context.Context, r OpsPreviewRequest) (*OpsPreview, error) {
	res, err := s.opsPreview(ctx, r)
	if err != nil {
		return nil, opsError(err)
	}
	return res, nil
}

func (s *Service) opsPreview(ctx context.Context, r OpsPreviewRequest) (*OpsPreview, error) {
	started := time.Now()
	ops, err := imageops.Parse(r.Ops)
	if err != nil {
		return nil, err
	}
	e := s.edit
	ctx, gen, done := e.begin(ctx, &e.opsPreview)
	defer done()
	stillLatest := func() bool { return e.latest(&e.opsPreview, gen) }
	pg, err := s.loadPage(ctx, r.Source, r.Fresh)
	if err != nil {
		return nil, err
	}
	if !stillLatest() {
		return nil, errSuperseded
	}
	after, results, err := s.compose(pg, ops)
	if err != nil {
		return nil, err
	}
	res := &OpsPreview{VersionNo: pg.versionNo, SnapshotID: pg.snapshotID, Changed: !imageedit.Same(pg.before, after),
		SettingsBefore: json.RawMessage("{}"), SettingsAfter: after, Results: results}
	if pg.hasPrior {
		res.SettingsBefore, _ = json.Marshal(pg.before)
	}
	if res.Preview, err = e.renderPreview(pg.pv, after, renderOptions{beforeCrop: r.BeforeCrop, cached: pg.cached, stillLatest: stillLatest}); err != nil {
		return nil, err
	}
	res.Boxes = versions.BoxesOn(after, pg.pv.Info.Width, pg.pv.Info.Height)
	// binarize 的 value 是这次预览的阈值（自动时是整页一个阈值的等价值）。
	if t := res.Preview.BinarizeThreshold; t != nil {
		for i, op := range ops {
			if op.Type == imageops.TypeBinarize {
				v := float64(*t)
				res.Results[i].Value = &v
			}
		}
	}
	res.ElapsedMS = time.Since(started).Milliseconds()
	res.Preview.ElapsedMS = res.ElapsedMS
	return res, nil
}

// OpsSaveRequest 是 imageops_save 的参数。
type OpsSaveRequest struct {
	FileID bridge.ID `json:"fileId"`
	// ExpectedVersionNo 是打开时的当前版本号。
	ExpectedVersionNo int64           `json:"expectedVersionNo"`
	Ops               json.RawMessage `json:"ops"`
}

// OpsSave 是 imageops_save：重读当前版本 → 合成 → 保存。版本号不是 expected 时不合成，结果里的 error 是 409 conflict 的样子
// （同 server 的）；参数没有变化时什么都不传。同时只保存一页。不跟页面的调用一起取消（同重扫件）：生成、上传都做完，页面重载了
// 也不丢。
func (s *Service) OpsSave(r OpsSaveRequest) (*OpsSaveOutcome, error) {
	if !r.FileID.Valid() {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	if r.ExpectedVersionNo < 1 {
		return nil, bridge.InvalidRequest("expectedVersionNo 要是打开时的当前版本号")
	}
	ops, err := imageops.Parse(r.Ops)
	if err != nil {
		return nil, opsError(err)
	}
	if !s.edit.saving.CompareAndSwap(false, true) {
		return nil, bridge.Invalid("busy", "正在保存另一页，请等它保存完")
	}
	defer s.edit.saving.Store(false)
	fid := r.FileID.String()
	_ = ops // 先在本机校验一遍（不对的不发），正式合成、生成在服务端
	out, err := s.opsSave(r.FileID, r.ExpectedVersionNo, r.Ops)
	if err != nil {
		s.log.Info("修图没有保存", "file_id", fid, "reason", err)
		return nil, opsError(err)
	}
	return out, nil
}

// serverEditTimeout：服务端生成一页修图最长等多久（服务端自己 5 分钟，含排队）。
const serverEditTimeout = 6 * time.Minute

// serverEdit 是 POST /api/files/{fid}/edit-ops 的响应（server 的 imageflow.EditOutcome）。
type serverEdit struct {
	Changed bool            `json:"changed"`
	Version json.RawMessage `json:"version"`
	Image   *struct {
		Format    string `json:"format"`
		MimeType  string `json:"mime_type"`
		ColorMode string `json:"color_mode"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		DPI       *int   `json:"dpi"`
		Size      int64  `json:"size"`
		SHA256    string `json:"sha256"`
	} `json:"image"`
	Cover   string          `json:"cover"`
	EditOps json.RawMessage `json:"edit_ops"`
}

// opsSave 是项目里的页的保存（M30-1 起正式生成在服务端）：把打开时的版本号和操作列表发给 server（POST /api/files/{fid}/edit-ops），
// 服务端读当前版本和原图、合成、生成全尺寸的新版本和封面、存好。版本不对、参数不对这些 server 的拒绝原样放进结果的 error（同原来
// 上传被拒）；连不上是错误。期间发一次 imageedit:progress（phase processing）。
func (s *Service) opsSave(fileID bridge.ID, expected int64, raw json.RawMessage) (*OpsSaveOutcome, error) {
	started := time.Now()
	fid := fileID.String()
	server := s.api.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	s.emit("imageedit:progress", map[string]any{"file_id": fid, "phase": "processing", "sent": 0, "size": 0})
	ctx, cancel := context.WithTimeout(context.Background(), serverEditTimeout)
	defer cancel()
	body := map[string]any{"expected_version_no": expected, "ops": raw}
	resp, err := s.api.PostJSON(ctx, server, "/api/files/"+fid+"/edit-ops", body)
	s.ops.forgetCurrent(fid) // 这一页的当前版本变了（或 409：已经被别人改了）
	out := &OpsSaveOutcome{}
	out.Cover = upload.CoverOutcome{Status: upload.CoverNotGenerated}
	out.EditOps = json.RawMessage("{}")
	var apiErr *serverapi.APIError
	switch {
	case serverapi.ServerChanged(err):
		return nil, bridge.InvalidRequest("服务器地址换了，没有保存")
	case errors.As(err, &apiErr):
		out.Error, out.Attempts = apiErr.Failure(), 1
		out.ElapsedMS = time.Since(started).Milliseconds()
		s.log.Info("修图没有保存（服务端拒绝）", "file_id", fid, "status", out.Error.Status, "code", out.Error.Code)
		return out, nil
	case err != nil:
		return nil, err
	}
	var r serverEdit
	if err := json.Unmarshal(resp, &r); err != nil {
		return nil, fmt.Errorf("服务器的响应格式不对：%w", err)
	}
	if len(r.EditOps) > 0 {
		out.EditOps = r.EditOps
	}
	out.Changed, out.Attempts = r.Changed, 1
	if r.Changed {
		out.Result = r.Version
		if im := r.Image; im != nil {
			out.Format, out.MimeType, out.ColorMode = im.Format, im.MimeType, im.ColorMode
			out.Width, out.Height, out.DPI, out.Size, out.SHA256 = im.Width, im.Height, im.DPI, im.Size, im.SHA256
		}
		if r.Cover == "generated" {
			out.Cover = upload.CoverOutcome{Status: upload.CoverIncluded}
		}
	}
	out.ElapsedMS = time.Since(started).Milliseconds()
	s.log.Info("修图已保存（服务端生成）", "file_id", fid, "changed", r.Changed, "bytes", out.Size, "ms", out.ElapsedMS)
	return out, nil
}
