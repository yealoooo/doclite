package editbatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"doclite/client/internal/imagecache"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
)

const (
	// requestTimeout：snapshots、restore 的时限。
	requestTimeout = 2 * time.Minute
)

// Snapshot 是 `GET /api/files/{fid}/snapshots` 里一个版本用到的字段。
type Snapshot struct {
	SnapshotID       string          `json:"snapshot_id"`
	VersionNo        int64           `json:"version_no"`
	SnapshotType     string          `json:"snapshot_type"`
	BaseSnapshotID   *string         `json:"base_snapshot_id"`
	ParentSnapshotID *string         `json:"parent_snapshot_id"`
	EditOps          json.RawMessage `json:"edit_ops"`
	// WidthPx、HeightPx、DPI 是这一版的图的规格（版本对比用；不知道为 null）。
	WidthPx  *int `json:"width_px"`
	HeightPx *int `json:"height_px"`
	DPI      *int `json:"dpi"`
}

// Snapshots 是一页的全部版本。
type Snapshots struct {
	FileID    string     `json:"file_id"`
	ProjectID string     `json:"project_id"`
	Snapshots []Snapshot `json:"snapshots"`
}

// Current 是当前版本（版本号最大的）；没有版本时为 nil。
func (s *Snapshots) Current() *Snapshot {
	var cur *Snapshot
	for i := range s.Snapshots {
		if cur == nil || s.Snapshots[i].VersionNo > cur.VersionNo {
			cur = &s.Snapshots[i]
		}
	}
	return cur
}

func (s *Snapshots) byID(id string) *Snapshot {
	for i := range s.Snapshots {
		if s.Snapshots[i].SnapshotID == id {
			return &s.Snapshots[i]
		}
	}
	return nil
}

// editOps 是 edit_ops 里用到的部分（edit、restore 有 settings；edit 批量时有 batch_id）。
type editOps struct {
	Settings json.RawMessage `json:"settings"`
	BatchID  string          `json:"batch_id"`
}

func (s *Snapshot) ops() editOps {
	var o editOps
	if len(s.EditOps) > 0 {
		_ = json.Unmarshal(s.EditOps, &o)
	}
	return o
}

// ownEdit 是这一页上 batchID 这一批生成的版本（最新的那个）和它的上一版；没有时 edit 为 nil。
func (s *Snapshots) ownEdit(batchID string) (edit, parent *Snapshot) {
	for i := range s.Snapshots {
		sn := &s.Snapshots[i]
		if sn.SnapshotType == "edit" && sn.ops().BatchID == batchID && (edit == nil || sn.VersionNo > edit.VersionNo) {
			edit = sn
		}
	}
	if edit != nil && edit.ParentSnapshotID != nil {
		parent = s.byID(*edit.ParentSnapshotID)
	}
	return edit, parent
}

// Settings 是这个版本的修图参数（edit_ops.settings；original、rescan、copy 没有，是空的）。
func (s *Snapshot) Settings() (imageedit.Settings, error) {
	raw := s.ops().Settings
	if len(raw) == 0 || string(raw) == "null" {
		return imageedit.Settings{}, nil
	}
	return imageedit.ParseSettings(raw)
}

// FetchSnapshots 带会话取一页的全部版本（GET /api/files/{fid}/snapshots，发到 server；罐已经换了服务器时不发），同时把
// 响应交给图片缓存记来源（原图才取得到）。批量处理和版本对比都用它（版本对比不依赖批量的执行器）。
func FetchSnapshots(ctx context.Context, api *serverapi.Client, images *imagecache.Service, server, fileID string) (*Snapshots, error) {
	path := "/api/files/" + fileID + "/snapshots"
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	body, err := api.GetJSON(ctx, server, path)
	if err != nil {
		return nil, err
	}
	images.Observe(server, http.MethodGet, path, http.StatusOK, body)
	var s Snapshots
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, fmt.Errorf("服务器的响应格式不对：%w", err)
	}
	return &s, nil
}

func (e *Executor) snapshots(ctx context.Context, server, fileID string) (*Snapshots, error) {
	return FetchSnapshots(ctx, e.cfg.API, e.cfg.Images, server, fileID)
}

// pageJob 是交给工作协程的一页（记录里的值的副本）。
type pageJob struct {
	batchID, projectID, server, fileID string
	before, after                      *Version
	// verify：撤销时这一页派出去过、记录却不是 done，先查 server 上有没有这一批的 edit。
	verify bool
	// opList 是这一批的操作列表（manual：带【手动】的操作对这一页生效）；dest 是去向；来源是本机图片时 fileID 为空，localID、
	// localPath 是它的编号和路径；name 是这一页的文件名。
	opList             []imageops.Op
	manual             bool
	dest               Dest
	localID, localPath string
	name               string
	// uploadTurn（去向是 folder；可为 nil）在预检、上传之前调用，等轮到这一页（按来源的顺序一页一页传）；返回 false 时
	// 这一页回到 pending（前面有页要先做）。
	uploadTurn func() bool
	// beforeUpload 在发 edit 之前调用：把"派出去过"写进记录（之后客户端被杀，撤销时也知道要查这一页）。
	beforeUpload func()
}

// outcome 是一页的结果。pause 不为空时这一批暂停（页回到 pending / 还没撤销），其余字段不用；requeue 时只是这一页回到
// pending（批不暂停）。处理的结果看 state，撤销的
// 看 undo；recovered（撤销时）是查到这一页其实已经有这一批的 edit，补成 done；notAttempted（撤销时）是查过了没有，不用撤销。
type outcome struct {
	// unavailable：这一页上测不了、跳过的操作（done、skipped 时）。
	unavailable  []OpNote
	state        string
	reason       string
	err          *PageError
	before       *Version
	after        *Version
	settings     *imageedit.Settings
	output       *Output
	undo         string
	pause        string
	recovered    *outcome
	notAttempted bool
	requeue      bool
}

func failed(code, msg string) outcome {
	return outcome{state: PageFailed, undo: UndoFailed, err: &PageError{Code: code, Message: msg}}
}

func skipped(reason string) outcome {
	return outcome{state: PageSkipped, undo: UndoSkipped, reason: reason}
}

// ownDone：server 上已经有这一批生成的版本 edit（parent 是它的上一版，before 在找不到上一版时用）——这一页算做完。
func ownDone(edit, parent *Snapshot, before *Version) outcome {
	st, _ := edit.Settings()
	out := outcome{state: PageDone, before: before, after: &Version{edit.SnapshotID, edit.VersionNo}, settings: &st}
	if parent != nil {
		out.before = &Version{parent.SnapshotID, parent.VersionNo}
	}
	return out
}

// requestFailed 把 snapshots、restore 的错误换成结果（处理、撤销都用）：服务器换了、401 → 暂停；404 → 跳过（deleted）；
// 其余失败（可以重试）。
func (e *Executor) requestFailed(err error) outcome {
	var ae *serverapi.APIError
	var ne *serverapi.NetError
	switch {
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case serverapi.ServerChanged(err):
		return outcome{pause: PauseServerChanged}
	case errors.As(err, &ae) && ae.Status == http.StatusUnauthorized:
		return outcome{pause: PauseAuthRequired}
	case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
		return skipped(ReasonDeleted)
	case errors.As(err, &ae):
		return failed(ae.Code, ae.Message)
	case errors.As(err, &ne):
		return failed(serverapi.CodeNetwork, ne.Msg)
	}
	return failed("shell_internal", err.Error())
}

// processPage 处理一页（都在服务端生成）：本机图片随请求传图（serverLocal）；项目里的页先取当前版本，再按去向发给服务端
// （原位置 serverEdit、存成新文件 serverToFolder）。
func (e *Executor) processPage(j pageJob) outcome {
	if j.localPath != "" {
		return e.serverLocal(j)
	}
	snaps, err := e.snapshots(e.ctx, j.server, j.fileID)
	if err != nil {
		return e.requestFailed(err)
	}
	cur := snaps.Current()
	if cur == nil {
		return failed("invalid_response", "这一页没有版本")
	}
	// 这一批的 edit 已经在 server 上了（上次传上去了、记录却没记成 done：客户端退出、响应丢了……）：直接算做完，不再处理。
	if edit, parent := snaps.ownEdit(j.batchID); edit != nil && j.dest.Type == DestInplace {
		return ownDone(edit, parent, j.before)
	}
	if snaps.ProjectID != j.projectID {
		return failed("project_mismatch", "这一页不在这一批的项目里")
	}
	// 项目里的页都由服务端生成（M30-2 原位置、M30-3 存成新文件；写到本机的去向只收本机图片）。
	if j.dest.Type == DestFolder {
		return e.serverToFolder(j)
	}
	out := e.serverEdit(j, cur)
	if out.before == nil {
		out.before = &Version{cur.SnapshotID, cur.VersionNo}
	}
	return out
}

// serverEdit 是存到原位置的一页（M30-2，用户 2026-12-11："实际处理在服务端"）：把操作列表（不是 current 的页去掉带【手动】的）、
// 当前版本号和这一批的 id 发给 server（POST /api/files/{fid}/edit-ops），服务端读原图、合成、生成、存成新版本（edit_ops.batch_id 是
// 这一批的 id，撤销、续做时认它）。参数没变 → skipped（unchanged）；409 先看是不是这一批自己上一次的（是就算做完）、不是 → skipped
// （changed）；413、415 见 [rejectedImage]；其余同 requestFailed（404 deleted，401、服务器换了暂停，别的失败、可以重试）。
func (e *Executor) serverEdit(j pageJob, cur *Snapshot) outcome {
	ops, raw, err := opsJSON(j)
	if err != nil {
		return failed("shell_internal", err.Error())
	}
	if e.cfg.Server() != j.server { // 取完 snapshots 换了服务器地址
		return outcome{pause: PauseServerChanged}
	}
	if j.beforeUpload != nil {
		j.beforeUpload()
	}
	body := map[string]any{"expected_version_no": cur.VersionNo, "ops": raw, "batch_id": j.batchID}
	ctx, cancel := context.WithTimeout(e.ctx, serverapi.ImagingTimeout)
	resp, err := e.cfg.API.PostJSON(ctx, j.server, "/api/files/"+j.fileID+"/edit-ops", body)
	cancel()
	var ae *serverapi.APIError
	switch {
	case err == nil:
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "conflict":
		again, err := e.snapshots(e.ctx, j.server, j.fileID)
		if err != nil {
			return e.requestFailed(err)
		}
		if edit, parent := again.ownEdit(j.batchID); edit != nil {
			return ownDone(edit, parent, nil)
		}
		return skipped(ReasonChanged)
	default:
		if out, ok := rejectedImage(err); ok {
			return out
		}
		return e.requestFailed(err)
	}
	var r struct {
		opsResponse
		Changed bool `json:"changed"`
		Version struct {
			SnapshotID string `json:"snapshot_id"`
			VersionNo  int64  `json:"version_no"`
		} `json:"version"`
	}
	if err := json.Unmarshal(resp, &r); err != nil {
		return failed("invalid_response", "服务器的响应格式不对："+err.Error())
	}
	unavailable := unavailableOps(ops, r.Results)
	if !r.Changed {
		out := skipped(ReasonUnchanged)
		out.unavailable = unavailable
		return out
	}
	if r.Version.SnapshotID == "" {
		return failed("invalid_response", "服务器的响应里没有新版本")
	}
	return outcome{state: PageDone, after: &Version{r.Version.SnapshotID, r.Version.VersionNo}, settings: e.settingsOf(r.opsResponse),
		unavailable: unavailable}
}

// opsFor 是发给 server 的操作列表：不是 current 的页去掉带【手动】的（同合成时跳过它们）。
func opsFor(j pageJob) []imageops.Op {
	if j.manual {
		return j.opList
	}
	return slices.DeleteFunc(slices.Clone(j.opList), func(o imageops.Op) bool { return o.Manual() })
}

// opsJSON 是发给 server 的操作列表（[opsFor]）和它的 JSON。
func opsJSON(j pageJob) ([]imageops.Op, json.RawMessage, error) {
	ops := opsFor(j)
	raw, err := json.Marshal(ops)
	return ops, raw, err
}

// opsResponse 是服务端按操作列表生成时响应里共用的部分（edit-ops、files:from-ops、处理接口）：合成后的参数、每个操作的结果。
type opsResponse struct {
	EditOps struct {
		Settings json.RawMessage `json:"settings"`
	} `json:"edit_ops"`
	Results []imageops.Result `json:"results"`
}

// settingsOf 是服务端合成后的参数（记进这一页的 settings，只给界面看）；读不了时记日志、为 nil（不让这一页失败：图已经生成了）。
func (e *Executor) settingsOf(r opsResponse) *imageedit.Settings {
	st, err := imageedit.ParseSettings(r.EditOps.Settings)
	if err != nil {
		e.cfg.Log.Warn("批量修图：服务端回的参数读不了", "err", err)
		return nil
	}
	return &st
}

// rejectedImage：server 不收这张图时这一页跳过（413 → too_large；415、原图解不了 → unsupported）。
func rejectedImage(err error) (outcome, bool) {
	var ae *serverapi.APIError
	switch {
	case !errors.As(err, &ae):
	case ae.Status == http.StatusRequestEntityTooLarge:
		return skipped(ReasonTooLarge), true
	case ae.Status == http.StatusUnsupportedMediaType || ae.Code == "invalid_image":
		return skipped(ReasonUnsupported), true
	}
	return outcome{}, false
}

// serverToFolder 是项目里的页存成新文件（M30-3）：按来源的顺序轮到这一页（uploadTurn）时把来源文件和操作列表发给 server
// （POST /api/folders/{id}/files:from-ops），服务端读原图、合成、生成（没有有效操作时原样用当前版本）、按来源的文件名经上传同一条路
// 放进文件夹。201、200（同名同内容已经在这个文件夹里）→ done；409 duplicate_content → skipped（duplicate）；413、415 见
// [rejectedImage]；其余同预检、上传（destFailed）。
func (e *Executor) serverToFolder(j pageJob) outcome {
	if j.uploadTurn != nil && !j.uploadTurn() {
		return outcome{requeue: true}
	}
	if e.cfg.Server() != j.server {
		return outcome{pause: PauseServerChanged}
	}
	ops, raw, err := opsJSON(j)
	if err != nil {
		return failed("shell_internal", err.Error())
	}
	body := map[string]any{"source_file_id": j.fileID, "ops": raw}
	ctx, cancel := context.WithTimeout(e.ctx, serverapi.ImagingTimeout)
	resp, err := e.cfg.API.PostJSON(ctx, j.server, "/api/folders/"+j.dest.FolderID+"/files:from-ops", body)
	cancel()
	var ae *serverapi.APIError
	switch {
	case err == nil:
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "duplicate_content":
		return skipped(ReasonDuplicate)
	default:
		if out, ok := rejectedImage(err); ok {
			return out
		}
		return e.destFailed(err)
	}
	var r struct {
		opsResponse
		File struct {
			FileID string `json:"file_id"`
		} `json:"file"`
	}
	if err := json.Unmarshal(resp, &r); err != nil || r.File.FileID == "" {
		return failed("invalid_response", "服务器的响应里没有新文件")
	}
	return outcome{state: PageDone, settings: e.settingsOf(r.opsResponse), output: &Output{FileID: &r.File.FileID},
		unavailable: unavailableOps(ops, r.Results)}
}

// unavailableOps 是合成结果里测不了（unavailable）的操作，每种操作记一次（第一个的原因）；没有为 nil。
func unavailableOps(ops []imageops.Op, results []imageops.Result) []OpNote {
	var out []OpNote
	for i, r := range results {
		if r.Status != imageops.StatusUnavailable || i >= len(ops) {
			continue
		}
		if !slices.ContainsFunc(out, func(n OpNote) bool { return n.Type == ops[i].Type }) {
			out = append(out, OpNote{Type: ops[i].Type, Reason: r.Reason})
		}
	}
	return out
}

// undoPage 撤销一页：恢复到处理前的版本（expected_version_no 是这一批生成的版本号）。verify 的页（派出去过、记录却不是
// done）先查 server 上有没有这一批的 edit：没有就不用撤销；有就补成 done，是当前版本时照常恢复，之后又被人改过时不动。
func (e *Executor) undoPage(j pageJob) outcome {
	if j.verify {
		snaps, err := e.snapshots(e.ctx, j.server, j.fileID)
		var ae *serverapi.APIError
		switch {
		case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
			return outcome{notAttempted: true} // 文件删了，没什么可撤销的
		case err != nil:
			return e.requestFailed(err)
		}
		edit, parent := snaps.ownEdit(j.batchID)
		if edit == nil {
			return outcome{notAttempted: true}
		}
		rec := ownDone(edit, parent, nil)
		if rec.before == nil {
			out := failed("invalid_state", "这一批生成的版本没有上一版")
			out.recovered = &rec
			return out
		}
		var out outcome
		if cur := snaps.Current(); cur == nil || cur.SnapshotID != edit.SnapshotID {
			out = outcome{undo: UndoSkipped}
		} else {
			j.before, j.after = rec.before, rec.after
			out = e.restore(j)
		}
		if out.pause == "" {
			out.recovered = &rec
		}
		return out
	}
	if j.before == nil || j.after == nil {
		return failed("invalid_state", "这一页没有处理前后的版本记录")
	}
	return e.restore(j)
}

// restore 发 POST restore：201 → 撤销了；409 conflict（之后又被人改过）、404 → 不动；其余同 requestFailed。
func (e *Executor) restore(j pageJob) outcome {
	ctx, cancel := context.WithTimeout(e.ctx, requestTimeout)
	defer cancel()
	_, err := e.cfg.API.PostJSON(ctx, j.server, "/api/files/"+j.fileID+"/restore",
		map[string]any{"snapshot_id": j.before.SnapshotID, "expected_version_no": j.after.VersionNo})
	if err == nil {
		return outcome{undo: UndoDone}
	}
	var ae *serverapi.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "conflict" {
		// 上次撤销到这一页时客户端退出了（restore 已经做了，记录没来得及写）：当前版本是紧接着这一批的版本、恢复到处理前
		// 那一版的 restore，算撤销成功。否则是之后又被人改过，不动。
		snaps, err := e.snapshots(e.ctx, j.server, j.fileID)
		if err != nil {
			return e.requestFailed(err)
		}
		if cur := snaps.Current(); cur != nil && cur.SnapshotType == "restore" && cur.VersionNo == j.after.VersionNo+1 &&
			cur.ParentSnapshotID != nil && *cur.ParentSnapshotID == j.before.SnapshotID {
			return outcome{undo: UndoDone}
		}
		return outcome{undo: UndoSkipped}
	}
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return outcome{undo: UndoSkipped}
	}
	return e.requestFailed(err)
}
