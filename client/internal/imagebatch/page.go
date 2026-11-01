package imagebatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"time"

	"doclite/client/internal/imagecache"
	"doclite/client/internal/imageedit"
	"doclite/client/internal/upload"
)

const (
	// requestTimeout：snapshots、restore 的时限。
	requestTimeout = 2 * time.Minute
	// generateTimeout：解码、自动测、生成、编码的时限（同修图窗口的保存）。
	generateTimeout = 3 * time.Minute
)

// Snapshot 是 `GET /api/files/{fid}/snapshots` 里一个版本用到的字段。
type Snapshot struct {
	SnapshotID       string          `json:"snapshot_id"`
	VersionNo        int64           `json:"version_no"`
	SnapshotType     string          `json:"snapshot_type"`
	BaseSnapshotID   *string         `json:"base_snapshot_id"`
	ParentSnapshotID *string         `json:"parent_snapshot_id"`
	EditOps          json.RawMessage `json:"edit_ops"`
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

// Base 是这个版本的原图：base_snapshot_id，为空时就是它自己。
func (s *Snapshot) Base() string {
	if s.BaseSnapshotID != nil && *s.BaseSnapshotID != "" {
		return *s.BaseSnapshotID
	}
	return s.SnapshotID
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

// Settings 是这个版本的修图参数（edit_ops.settings；original、rescan、copy 没有，是空的）。
func (s *Snapshot) Settings() (imageedit.Settings, error) {
	raw := s.ops().Settings
	if len(raw) == 0 || string(raw) == "null" {
		return imageedit.Settings{}, nil
	}
	return imageedit.ParseSettings(raw)
}

// Snapshots 带会话取一页的全部版本（GET /api/files/{fid}/snapshots，发到 server；罐已经换了服务器时不发），同时把响应
// 交给图片缓存记来源（原图才取得到）。批量预览（壳的 imageedit_batch_preview）也用它。
func (e *Executor) Snapshots(ctx context.Context, server, fileID string) (*Snapshots, error) {
	path := "/api/files/" + fileID + "/snapshots"
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	body, err := e.cfg.API.GetJSON(ctx, server, path)
	if err != nil {
		return nil, err
	}
	e.cfg.Images.Observe(server, http.MethodGet, path, http.StatusOK, body)
	var s Snapshots
	if err := json.Unmarshal(body, &s); err != nil {
		return nil, fmt.Errorf("服务器的响应格式不对：%w", err)
	}
	return &s, nil
}

// pageJob 是交给工作协程的一页（记录里的值的副本）。
type pageJob struct {
	batchID, projectID, server, fileID string
	ops                                imageedit.Ops
	before, after                      *Version
}

// outcome 是一页的结果。pause 不为空时这一批暂停（页回到 pending / 还没撤销），其余字段不用。
type outcome struct {
	state    string
	reason   string
	err      *PageError
	before   *Version
	after    *Version
	settings *imageedit.Settings
	undo     string
	pause    string
}

func failed(code, msg string) outcome {
	return outcome{state: PageFailed, undo: UndoFailed, err: &PageError{Code: code, Message: msg}}
}

func skipped(reason string) outcome { return outcome{state: PageSkipped, reason: reason} }

// errUnchanged：合并、自动测之后参数和原来一样（跳过）。
var errUnchanged = errors.New("参数没有变化")

// requestFailed 把 snapshots、restore 的错误换成结果：服务器换了、401 → 暂停；404 → 跳过（deleted）；其余失败。
func (e *Executor) requestFailed(err error) outcome {
	var ae *upload.APIError
	var ne *upload.NetError
	switch {
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case upload.ServerChanged(err):
		return outcome{pause: PauseServerChanged}
	case errors.As(err, &ae) && ae.Status == http.StatusUnauthorized:
		return outcome{pause: PauseAuthRequired}
	case errors.As(err, &ae) && ae.Status == http.StatusNotFound:
		return skipped(ReasonDeleted)
	case errors.As(err, &ae):
		return failed(ae.Code, ae.Message)
	case errors.As(err, &ne):
		return failed(upload.ErrCodeNetwork, ne.Msg)
	}
	return failed("shell_internal", err.Error())
}

// processPage 处理一页：取当前版本 → 合并参数、自动测 → 生成 → 上传。
func (e *Executor) processPage(j pageJob) outcome {
	snaps, err := e.Snapshots(e.ctx, j.server, j.fileID)
	if err != nil {
		return e.requestFailed(err)
	}
	cur := snaps.Current()
	if cur == nil {
		return failed("invalid_response", "这一页没有版本")
	}
	// 上次处理到这一页时客户端退出了（edit 已经传上去，记录没来得及写）：当前版本就是这一批生成的，直接算做完。
	if o := cur.ops(); cur.SnapshotType == "edit" && o.BatchID == j.batchID {
		st, _ := cur.Settings()
		out := outcome{state: PageDone, before: j.before, after: &Version{cur.SnapshotID, cur.VersionNo}, settings: &st}
		if cur.ParentSnapshotID != nil {
			if p := snaps.byID(*cur.ParentSnapshotID); p != nil {
				out.before = &Version{p.SnapshotID, p.VersionNo}
			}
		}
		return out
	}
	if snaps.ProjectID != j.projectID {
		return failed("project_mismatch", "这一页不在这一批的项目里")
	}
	before := &Version{cur.SnapshotID, cur.VersionNo}
	cur0, err := cur.Settings()
	if err != nil {
		out := failed(imageedit.CodeInvalidSettings, "这一页现在的修图参数这个客户端认不了："+err.Error())
		out.before = before
		return out
	}
	out := e.generateAndUpload(j, cur, cur0)
	out.before = before
	return out
}

func (e *Executor) generateAndUpload(j pageJob, cur *Snapshot, cur0 imageedit.Settings) outcome {
	orig, ok, err := e.cfg.Images.FetchOriginal(e.ctx, j.fileID, cur.Base())
	if !ok {
		return skipped(ReasonSourceUnavailable)
	}
	if err != nil {
		var oe *imagecache.OriginalError
		switch {
		case e.ctx.Err() != nil:
			return outcome{pause: PauseClosed}
		case errors.As(err, &oe) && oe.Code == "too_large":
			return skipped(ReasonTooLarge)
		case errors.As(err, &oe) && (oe.Status == http.StatusBadGateway || oe.Status == http.StatusServiceUnavailable):
			return skipped(ReasonSourceUnavailable)
		}
		return failed("io", "取原图时本机读写出错")
	}
	var cover []byte
	ctx, cancel := context.WithTimeout(e.ctx, generateTimeout)
	p, err := imageedit.Generate(ctx, orig.Path, cur0, imageedit.GenerateOptions{
		Prepare: func(pv *imageedit.Preview) (imageedit.Settings, error) {
			st := imageedit.Merge(cur0, j.ops, pv.Info.Width, pv.Info.Height, pv)
			if imageedit.Same(st, cur0) {
				return st, errUnchanged
			}
			return st, nil
		},
		Cover: func(img image.Image) { cover, _ = upload.EncodeCover(img, 1) },
	})
	cancel()
	orig.Release()
	if err != nil {
		var ie *imageedit.Error
		switch {
		case errors.Is(err, errUnchanged):
			return skipped(ReasonUnchanged)
		case e.ctx.Err() != nil:
			return outcome{pause: PauseClosed}
		case !errors.As(err, &ie):
			return failed("shell_internal", err.Error())
		case ie.Code == imageedit.CodeTooLarge:
			return skipped(ReasonTooLarge)
		case ie.Code == "unsupported_format" || ie.Code == "unsupported" || ie.Code == "corrupt":
			return skipped(ReasonUnsupported)
		case ie.Code == imageedit.CodeCanceled:
			return failed("canceled", "处理超时")
		}
		return failed(ie.Code, ie.Msg)
	}
	ops, err := imageedit.EditOps(p.Settings, j.batchID)
	if err != nil {
		return failed("shell_internal", err.Error())
	}
	sum := sha256.Sum256(p.Data)
	up, err := e.cfg.API.Edit(e.ctx, j.server, j.fileID, upload.EditInput{
		ExpectedVersionNo: cur.VersionNo, EditOps: ops, SHA256: hex.EncodeToString(sum[:]), Cover: cover,
		FileName: "v." + p.Output.Format.Ext(), Data: p.Data,
	}, func(int64, int64) {})
	switch {
	case e.ctx.Err() != nil:
		return outcome{pause: PauseClosed}
	case err != nil:
		var ue *upload.UserError
		if errors.As(err, &ue) {
			return outcome{pause: PauseServerChanged}
		}
		return failed("shell_internal", err.Error())
	case up.Error != nil:
		f := up.Error
		switch {
		case f.Status == http.StatusUnauthorized:
			return outcome{pause: PauseAuthRequired}
		case f.Status == http.StatusConflict && f.Code == "conflict":
			return skipped(ReasonChanged)
		case f.Status == http.StatusNotFound:
			return skipped(ReasonDeleted)
		}
		return failed(f.Code, f.Message)
	}
	var res struct {
		SnapshotID string `json:"snapshot_id"`
		VersionNo  int64  `json:"version_no"`
	}
	if json.Unmarshal(up.Result, &res) != nil || res.SnapshotID == "" {
		return failed("invalid_response", "服务器的响应里没有新版本")
	}
	st := p.Settings
	return outcome{state: PageDone, after: &Version{res.SnapshotID, res.VersionNo}, settings: &st}
}

// undoPage 撤销一页：恢复到处理前的版本（expected_version_no 是这一批生成的版本号）。
func (e *Executor) undoPage(j pageJob) outcome {
	if j.before == nil || j.after == nil {
		return failed("invalid_state", "这一页没有处理前后的版本记录")
	}
	ctx, cancel := context.WithTimeout(e.ctx, requestTimeout)
	defer cancel()
	_, err := e.cfg.API.PostJSON(ctx, j.server, "/api/files/"+j.fileID+"/restore",
		map[string]any{"snapshot_id": j.before.SnapshotID, "expected_version_no": j.after.VersionNo})
	if err == nil {
		return outcome{undo: UndoDone}
	}
	var ae *upload.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "conflict" {
		// 上次撤销到这一页时客户端退出了（restore 已经做了，记录没来得及写）：当前版本是紧接着这一批的版本、恢复到处理前
		// 那一版的 restore，算撤销成功。否则是之后又被人改过，不动。
		if snaps, err := e.Snapshots(e.ctx, j.server, j.fileID); err == nil {
			if cur := snaps.Current(); cur != nil && cur.SnapshotType == "restore" && cur.VersionNo == j.after.VersionNo+1 &&
				cur.ParentSnapshotID != nil && *cur.ParentSnapshotID == j.before.SnapshotID {
				return outcome{undo: UndoDone}
			}
		}
		return outcome{undo: UndoSkipped}
	}
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return outcome{undo: UndoSkipped}
	}
	return e.requestFailed(err)
}
