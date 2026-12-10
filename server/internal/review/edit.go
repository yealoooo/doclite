package review

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/httpx"
)

// 修图和恢复旧版本（requirements 5.12）。这里 server 不做图像处理（硬性规则 11：图像处理只在图像接口里）：修图由客户端
// 从原图按参数生成、作为新版本上传（处理流程的后台任务在服务端按流程生成后也调 [Service.Edit] 存）；恢复不传字节，
// 新快照复用被恢复那一版的对象。两样都走 [Service.addVersion]（和重扫
// 同一个按文件的互斥、同样分回审核人）：
//
//	POST /api/files/{fid}/edit     multipart：expected_version_no、edit_ops、content_sha256?、cover?、file → 201 VersionResponse
//	POST /api/files/{fid}/restore  {snapshot_id, expected_version_no} → 201 VersionResponse
//
// 检查顺序：菜单 403 → 项目 404 / 403 → 参数 400 → 文件已删除 404 →（恢复：那一版不是这个文件的 404 → 已是当前版本
// 409 invalid_state）→ 当前版本号不是 expected_version_no 409 conflict →（修图：内容 400，文件头、封面；恢复：那一版
// 所在的存储停用 409 storage_unavailable）。
//
// 新快照：修图 edit（新对象 v<no>，parent = 修图时的当前版本，base = 当前版本的原图，edit_ops 原样存，upload_name 为空，
// 不查重，事务里只拿存储配置行）；恢复 restore（存储、key、封面 key、sha、大小、规格照抄那一版，parent = 那一版，base =
// 那一版的原图，edit_ops = {source_snapshot_id, source_version_no, settings?}；事务里同复制拿那一版的存储配置行和内容锁、
// 锁内重读）。审核状态只有已驳回的会变（同重扫：轮次 +1、分回）；日志 edit / restore，批量时带 batch_id，恢复带
// from_version_no。

// EditForm 是修图请求里的两个文本字段。
type EditForm struct {
	ExpectedVersionNo int
	// EditOps 是 edit_ops 原文：JSON 对象，有 settings 对象（里面的内容 server 不解释）；≤ MaxEditOpsBytes 由 multipart
	// 文本字段的上限保证（file.Service.ReceiveForm，超过 400）。
	EditOps []byte
	// BatchID 是 edit_ops.batch_id（批量处理时有，日志里带上）；没有为 nil。
	BatchID any
	// 下面两项只给服务端自己存新版本用（处理流程的后台任务），接口不会填。
	// Detail 是日志 detail 里另加的项（处理流程：image_flow）；可为 nil。
	Detail map[string]any
	// OnInsert（可为 nil）在同一个事务里、插入新快照之后调用：reviewStatus 是锁住 files 行之后、这次修图改它之前的审核状态。
	// 返回错误时整个回滚（已经传上去的对象记成孤儿对象）。
	OnInsert func(ctx context.Context, tx pgx.Tx, reviewStatus string, snap *file.Snapshot) error
}

// MaxEditOpsBytes 是 edit_ops 的上限（处理流程在服务端拼的也按它；用户 2026-11-28 从 4 KiB 放到 32 KiB：客户端另记
// 处理记录 steps，参数里还有局部处理的框）。
const MaxEditOpsBytes = 32 << 10

// editFields 是修图请求在 content_sha256 之前的必填文本字段（按顺序）。
var editFields = []file.TextField{{Name: "expected_version_no"}, {Name: "edit_ops", Max: MaxEditOpsBytes}}

// parseEditForm 检查修图请求的两个文本字段（参数 400）。
func parseEditForm(v map[string]string) (EditForm, error) {
	var out EditForm
	n, err := strconv.Atoi(strings.TrimSpace(v["expected_version_no"]))
	if err != nil || n < 1 {
		return out, httpx.Invalid("expected_version_no 要是正整数（打开修图时的当前版本号）")
	}
	raw := []byte(v["edit_ops"])
	var ops map[string]json.RawMessage
	if err := json.Unmarshal(raw, &ops); err != nil || ops == nil {
		return out, httpx.Invalid("edit_ops 要是 JSON 对象")
	}
	if st := bytes.TrimSpace(ops["settings"]); len(st) == 0 || st[0] != '{' {
		return out, httpx.Invalid("edit_ops 里要有 settings 对象")
	}
	if badJSONBEscape(raw) {
		return out, httpx.Invalid("edit_ops 里不能有 \\u0000 或不成对的代理项转义（\\uD800–\\uDFFF）")
	}
	if b, ok := ops["batch_id"]; ok {
		_ = json.Unmarshal(b, &out.BatchID)
	}
	out.ExpectedVersionNo, out.EditOps = n, raw
	return out, nil
}

// badJSONBEscape：合法的 JSON raw 里有 jsonb 存不了的转义（\u0000、不成对的代理项）。合法的 JSON 里反斜杠只出现在字符串
// 里，\u 后面一定是 4 位十六进制。
func badJSONBEscape(raw []byte) bool {
	hex4 := func(i int) (uint64, bool) { // raw[i:] 是不是 \uXXXX，是的话返回 XXXX
		if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
			return 0, false
		}
		v, err := strconv.ParseUint(string(raw[i+2:i+6]), 16, 16)
		return v, err == nil
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		c, ok := hex4(i)
		if !ok {
			i++ // \" \\ 之类：跳过转义的那个字符
			continue
		}
		switch {
		case c == 0, c >= 0xDC00 && c <= 0xDFFF:
			return true
		case c >= 0xD800 && c <= 0xDBFF:
			lo, ok := hex4(i + 6)
			if !ok || lo < 0xDC00 || lo > 0xDFFF {
				return true
			}
			i += 6
		}
		i += 5
	}
	return false
}

// checkVersion：当前版本号不是 want 409 conflict。
func checkVersion(f *fileState, want int) error {
	if f.VersionNo != want {
		return httpx.Conflict("", "这一页已经有新版本（v"+strconv.Itoa(f.VersionNo)+"），请重新打开再修").Tagged(ErrVersionChanged)
	}
	return nil
}

// checkEditable 是修图收封面和原图之前的检查（不加锁，[Service.Edit] 里还会再查）：文件已删除 404、当前版本号不是
// want 409 conflict。
func (s *Service) checkEditable(ctx context.Context, projectID, fileID uuid.UUID, want int) error {
	f, err := rereadOne(ctx, s.pool, projectID, fileID)
	if err != nil {
		return err
	}
	return checkVersion(f, want)
}

// CheckEditable 是修图之前的检查（同 POST /api/files/{fid}/edit 收图之前的：文件在不在、当前版本是不是 want；404、409 conflict）。
// 服务端生成修图（M30-1，imageflow 的 EditByOps）在读原图、生成之前先查，不白做。
func (s *Service) CheckEditable(ctx context.Context, projectID, fileID uuid.UUID, want int) error {
	return s.checkEditable(ctx, projectID, fileID, want)
}

// Edit 把收好的修图结果追加为文件的新版本（edit 快照；项目授权已经查过）。ctx 要已经脱离请求的取消。
func (s *Service) Edit(ctx context.Context, userID, projectID, fileID uuid.UUID, in EditForm, u *file.Upload) (*VersionResponse, error) {
	detail := map[string]any{}
	maps.Copy(detail, in.Detail)
	if in.BatchID != nil {
		detail["batch_id"] = in.BatchID
	}
	var inserted func(ctx context.Context, tx pgx.Tx, f *fileState, snap *file.Snapshot) error
	if in.OnInsert != nil {
		inserted = func(ctx context.Context, tx pgx.Tx, f *fileState, snap *file.Snapshot) error {
			return in.OnInsert(ctx, tx, f.Status, snap)
		}
	}
	return s.addVersion(ctx, userID, projectID, fileID, newVersion{
		action:   file.ActionEdit,
		expected: in.ExpectedVersionNo,
		check: func(_ context.Context, _ db.Querier, f *fileState, want int) error {
			return checkVersion(f, want)
		},
		stage: func(ctx context.Context, version int) (*file.Staged, error) {
			return s.files.Stage(ctx, projectID, fileID, version, u)
		},
		insert: func(ctx context.Context, tx pgx.Tx, f *fileState, st *file.Staged) (*file.Snapshot, error) {
			if err := s.files.LockStorage(ctx, tx, st); err != nil {
				return nil, err
			}
			base := f.originalID()
			snap := st.Snapshot(file.SnapshotEdit, userID)
			snap.BaseSnapshotID, snap.ParentSnapshotID, snap.EditOps = &base, &f.SnapshotID, in.EditOps
			return snap, file.InsertSnapshot(ctx, tx, snap)
		},
		detail:   detail,
		inserted: inserted,
	})
}

// RestoreInput 是恢复旧版本的请求。
type RestoreInput struct {
	// SnapshotID 是要恢复的那一版。
	SnapshotID *uuid.UUID `json:"snapshot_id"`
	// ExpectedVersionNo 是打开时的当前版本号。
	ExpectedVersionNo *int `json:"expected_version_no"`
}

// Restore 把文件的一个旧版本恢复为当前版本（追加 restore 快照，复用那一版的对象；项目授权已经查过）。
func (s *Service) Restore(ctx context.Context, userID, projectID, fileID uuid.UUID, in RestoreInput) (*VersionResponse, error) {
	if in.SnapshotID == nil {
		return nil, httpx.Invalid("缺少 snapshot_id（要恢复的那一版）")
	}
	if in.ExpectedVersionNo == nil || *in.ExpectedVersionNo < 1 {
		return nil, httpx.Invalid("expected_version_no 要是正整数（打开时的当前版本号）")
	}
	var src *file.Snapshot
	detail := map[string]any{}
	return s.addVersion(ctx, userID, projectID, fileID, newVersion{
		action:   file.ActionRestore,
		expected: *in.ExpectedVersionNo,
		check: func(ctx context.Context, q db.Querier, f *fileState, want int) error {
			var err error
			if src, err = file.SnapshotOf(ctx, q, fileID, *in.SnapshotID); err != nil {
				return err
			}
			if src == nil {
				return httpx.NotFound("要恢复的版本")
			}
			if src.ID == f.SnapshotID {
				return httpx.InvalidState("这一版已经是当前版本，不用恢复")
			}
			return checkVersion(f, want)
		},
		insert: func(ctx context.Context, tx pgx.Tx, f *fileState, _ *file.Staged) (*file.Snapshot, error) {
			from, err := s.files.LockReuse(ctx, tx, projectID, src)
			if err != nil {
				return nil, err
			}
			snap, err := restoredSnapshot(from, f.VersionNo+1, userID)
			if err != nil {
				return nil, err
			}
			detail["from_version_no"] = from.VersionNo
			return snap, file.InsertSnapshot(ctx, tx, snap)
		},
		detail: detail,
	})
}

// restoredSnapshot 是恢复 from 得到的第 version 版：存储、对象 key、封面 key、sha、大小和规格照抄（不复制字节），
// parent = from，base = from 的原图，edit_ops = {source_snapshot_id, source_version_no, settings?}（settings 照抄 from 的，
// 没有就不写：恢复后再打开显示那一版的参数），upload_name 为空。
func restoredSnapshot(from *file.Snapshot, version int, userID uuid.UUID) (*file.Snapshot, error) {
	ops := map[string]any{"source_snapshot_id": from.ID, "source_version_no": from.VersionNo}
	var old map[string]json.RawMessage
	if json.Unmarshal(from.EditOps, &old) == nil {
		if st, ok := old["settings"]; ok && string(st) != "null" {
			ops["settings"] = st
		}
	}
	raw, err := json.Marshal(ops)
	if err != nil {
		return nil, err
	}
	snap := *from
	base := from.OriginalID()
	snap.ID, snap.VersionNo, snap.SnapshotType = db.NewID(), version, file.SnapshotRestore
	snap.BaseSnapshotID, snap.ParentSnapshotID, snap.EditOps, snap.UploadName, snap.CreatedBy = &base, &from.ID, raw, nil, &userID
	return &snap, nil
}
