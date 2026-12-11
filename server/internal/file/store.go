package file

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"doclite/server/internal/platform/db"
)

// file 的 SQL：files、file_snapshots、file_logs。
//
// 跨模块的读（只读）：folder_files、folders（文件在哪、是否已删除、查重的范围）、projects（项目编码、是否已删除）、
// users（操作人、创建人、审核人的显示名）、storage_profiles（存储名称）、file_reviews（snapshots 里审过这一版的结果）。
// folder_files 的写经 [Folders]。

// currentVersion 是"s 是这个文件的当前快照"的条件。
const currentVersion = `s.version_no = (SELECT max(x.version_no) FROM file_snapshots x WHERE x.file_id = s.file_id)`

// projectCodes 缓存项目编码（项目 id → project_code）。项目编码建了就不改，缓存不用失效。
var projectCodes sync.Map

// ProjectCode 是项目编码（进 S3 key）。
func ProjectCode(ctx context.Context, q db.Querier, projectID uuid.UUID) (string, error) {
	if v, ok := projectCodes.Load(projectID); ok {
		return v.(string), nil
	}
	var code string
	if err := q.QueryRow(ctx, `SELECT project_code FROM projects WHERE id = $1`, projectID).Scan(&code); err != nil {
		return "", err
	}
	projectCodes.Store(projectID, code)
	return code, nil
}

// currentOrOriginal 是查重的范围（requirements 5.6、5.12）："快照 s 是它那个文件的当前版本，或当前版本的原图"
// （修过的页，原扫描件也算）。exceptSelf 不为空时是一个参数（重扫的 file_id，可以为 NULL）：这个文件只看当前版本，
// 和自己更早的版本（含当前版本的原图）相同放行。
func currentOrOriginal(exceptSelf string) string {
	orig := `s.id = cur.base_snapshot_id`
	if exceptSelf != "" {
		orig = `(` + orig + ` AND s.file_id IS DISTINCT FROM ` + exceptSelf + `)`
	}
	return `EXISTS (SELECT 1 FROM (SELECT x.id, x.base_snapshot_id FROM file_snapshots x WHERE x.file_id = s.file_id
    ORDER BY x.version_no DESC LIMIT 1) cur WHERE s.id = cur.id OR ` + orig + `)`
}

// retryCond 是"同一文件夹里未删除的文件，当前版本或当前版本的原图的 upload_name 和 sha 都相同（断网重试）"（s、ff
// 分别是快照和 folder_files；参数 $1 sha、$2 upload_name、$3 文件夹）。上传之后被修过图、恢复过（edit、restore 的
// upload_name 为空），再传同一个文件照样是"已入库"。
var retryCond = `s.content_sha256 = $1 AND s.upload_name = $2 AND ff.folder_id = $3 AND ff.deleted_at IS NULL AND ` +
	currentOrOriginal("")

// findRetry：断网重试命中的文件（见 retryCond）→ folder_files 的 id。
func findRetry(ctx context.Context, q db.Querier, folderID uuid.UUID, uploadName string, sha []byte) (*uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `SELECT ff.id FROM file_snapshots s JOIN folder_files ff ON ff.file_id = s.file_id
WHERE `+retryCond+`
ORDER BY ff.sort_no, ff.id LIMIT 1`, sha, uploadName, folderID).Scan(&id)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// findRetryOrSame 一条语句做上传的两步查重：断网重试命中的文件（folder_files 的 id，见 findRetry）和项目里内容相同的
// 文件（见 findSameContent，不带 self）。都没有时都为 nil。
func findRetryOrSame(ctx context.Context, q db.Querier, projectID, folderID uuid.UUID, uploadName string, sha []byte) (
	*uuid.UUID, *sameContent, error) {
	var retry, fileID, folder *uuid.UUID
	var name *string
	var original *bool
	err := q.QueryRow(ctx, `SELECT r.id, c.file_id, c.folder_id, c.file_name, c.original
FROM (SELECT 1) one
LEFT JOIN LATERAL (SELECT ff.id FROM file_snapshots s JOIN folder_files ff ON ff.file_id = s.file_id
  WHERE `+retryCond+` ORDER BY ff.sort_no, ff.id LIMIT 1) r ON true
LEFT JOIN LATERAL (SELECT ff.file_id, ff.folder_id, ff.file_name, NOT (`+currentVersion+`) AS original FROM file_snapshots s
  JOIN folder_files ff ON ff.file_id = s.file_id JOIN folders f ON f.id = ff.folder_id
  WHERE s.content_sha256 = $1 AND ff.project_id = $4 AND ff.deleted_at IS NULL AND f.deleted_at IS NULL AND `+currentOrOriginal("")+`
  ORDER BY f.path_code, ff.sort_no, ff.id, s.version_no DESC LIMIT 1) c ON true`, sha, uploadName, folderID, projectID).
		Scan(&retry, &fileID, &folder, &name, &original)
	if err != nil || fileID == nil {
		return retry, nil, err
	}
	return retry, &sameContent{FileID: *fileID, FolderID: *folder, FileName: *name, Original: *original}, nil
}

// sameContent 是项目里内容相同的文件（查重的结果）。
type sameContent struct {
	FileID   uuid.UUID
	FolderID uuid.UUID
	FileName string
	// Original：相同的是它修图之前的原图（当前版本是修过的）。
	Original bool
}

// findSameContent：项目里未删除的文件（所在文件夹也未删除）当前版本或当前版本的原图的 sha 相同。self 不为 nil 时
// （重扫）优先返回它自己，它只看当前版本。
func findSameContent(ctx context.Context, q db.Querier, projectID uuid.UUID, sha []byte, self *uuid.UUID) (*sameContent, error) {
	var c sameContent
	err := q.QueryRow(ctx, `SELECT ff.file_id, ff.folder_id, ff.file_name, NOT (`+currentVersion+`) FROM file_snapshots s
JOIN folder_files ff ON ff.file_id = s.file_id JOIN folders f ON f.id = ff.folder_id
WHERE s.content_sha256 = $1 AND ff.project_id = $2 AND ff.deleted_at IS NULL AND f.deleted_at IS NULL AND `+currentOrOriginal("$3")+`
ORDER BY (ff.file_id = $3) IS TRUE DESC, f.path_code, ff.sort_no, ff.id, s.version_no DESC
LIMIT 1`, sha, projectID, self).Scan(&c.FileID, &c.FolderID, &c.FileName, &c.Original)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// InsertSnapshot 在调用方的事务里插入快照（只追加，硬性规则 2）；v1 是新文件，同一条语句先插入 files 行。created_at 用
// clock_timestamp()（插入的这一刻）：事务可能等了锁，用事务开始的 now() 会早于别的事务里刚发生的事（例如条目锁定），
// "锁定后有新版本"会漏标。
func InsertSnapshot(ctx context.Context, q db.Querier, s *Snapshot) error {
	newFile := ""
	if s.VersionNo == 1 {
		newFile = `WITH f AS (INSERT INTO files (id) VALUES ($2)) `
	}
	_, err := q.Exec(ctx, newFile+`INSERT INTO file_snapshots (id, file_id, version_no, snapshot_type, base_snapshot_id,
  parent_snapshot_id, edit_ops, storage_profile_id, storage_key, cover_key, content_sha256, file_size, mime_type, upload_name,
  width_px, height_px, dpi, color_mode, created_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, clock_timestamp())`,
		s.ID, s.FileID, s.VersionNo, s.SnapshotType, s.BaseSnapshotID, s.ParentSnapshotID, s.EditOps, s.StorageProfileID,
		s.StorageKey, s.CoverKey, s.ContentSHA256, s.FileSize, s.MimeType, s.UploadName, s.WidthPx, s.HeightPx, s.DPI,
		s.ColorMode, s.CreatedBy)
	return err
}

// ingested 是一个文件现在的信息（上传的响应、断网重试的 200）。
func ingested(ctx context.Context, q db.Querier, folderFileID uuid.UUID) (*IngestResponse, error) {
	var r IngestResponse
	err := q.QueryRow(ctx, `SELECT ff.file_id, s.id, ff.id, ff.file_name, ff.sort_no, s.version_no, s.width_px, s.height_px,
  s.dpi, s.color_mode, s.file_size, s.cover_key IS NOT NULL
FROM folder_files ff
CROSS JOIN LATERAL (SELECT * FROM file_snapshots x WHERE x.file_id = ff.file_id ORDER BY x.version_no DESC LIMIT 1) s
WHERE ff.id = $1`, folderFileID).Scan(&r.FileID, &r.SnapshotID, &r.FolderFileID, &r.FileName, &r.SortNo, &r.VersionNo,
		&r.WidthPx, &r.HeightPx, &r.DPI, &r.ColorMode, &r.FileSize, &r.HasCover)
	if err != nil {
		return nil, err
	}
	r.Warnings = warnings(derefInt(r.DPI))
	return &r, nil
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// LiveFile 是文件现在所在的位置和名字（未删除，所在文件夹、项目也未删除；[Service.LiveFile]）。
type LiveFile struct {
	FolderFileID uuid.UUID
	ProjectID    uuid.UUID
	FolderID     uuid.UUID
	FileName     string
}

// getLiveFile：file_id 对应的未删除文件（所在文件夹、项目也未删除）；没有时为 nil。
func getLiveFile(ctx context.Context, q db.Querier, fileID uuid.UUID) (*LiveFile, error) {
	var f LiveFile
	err := q.QueryRow(ctx, `SELECT ff.id, ff.project_id, ff.folder_id, ff.file_name
FROM folder_files ff JOIN folders f ON f.id = ff.folder_id JOIN projects p ON p.id = ff.project_id
WHERE ff.file_id = $1 AND ff.deleted_at IS NULL AND f.deleted_at IS NULL AND p.deleted_at IS NULL`, fileID).
		Scan(&f.FolderFileID, &f.ProjectID, &f.FolderID, &f.FileName)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// batchRow 是 batch 的一行：文件和它的当前快照。
type batchRow struct {
	ProjectID uuid.UUID
	Snapshot  *Snapshot
	// Edited：当前快照的内容和它的原图不一样（见 ImageItem.Edited）。
	Edited bool
}

// batchRows：这些 file_id 里未删除的文件（所在文件夹、项目也未删除）和当前快照；顺带连上当前快照的原图那一行
// （base_snapshot_id），比较 sha 得出 Edited。
func batchRows(ctx context.Context, q db.Querier, fileIDs []uuid.UUID) (map[uuid.UUID]batchRow, error) {
	rows, err := q.Query(ctx, `SELECT `+snapshotColumns+`, ff.project_id,
  s.base_snapshot_id IS NOT NULL AND s.content_sha256 IS DISTINCT FROM b.content_sha256
FROM folder_files ff
JOIN folders f ON f.id = ff.folder_id AND f.deleted_at IS NULL
JOIN projects p ON p.id = ff.project_id AND p.deleted_at IS NULL
CROSS JOIN LATERAL (SELECT * FROM file_snapshots x WHERE x.file_id = ff.file_id ORDER BY x.version_no DESC LIMIT 1) s
LEFT JOIN file_snapshots b ON b.id = s.base_snapshot_id
WHERE ff.file_id = ANY($1) AND ff.deleted_at IS NULL`, fileIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]batchRow{}
	for rows.Next() {
		var r batchRow
		var err error
		if r.Snapshot, err = scanSnapshot(rows, &r.ProjectID, &r.Edited); err != nil {
			return nil, err
		}
		out[r.Snapshot.FileID] = r
	}
	return out, rows.Err()
}

// snapshotRow 是 snapshots 接口的一行。
type snapshotRow struct {
	Snapshot      *Snapshot
	CreatedByName *string
	ProfileName   string
	// Review 是审过这一版的最近一次结果；没审过为 nil。
	Review *SnapshotReview
}

// listSnapshots 是文件的全部版本，各带审过它的最近一次结果（file_reviews 里 done、snapshot_id 是这一版，按 id 倒序取一行）。
func listSnapshots(ctx context.Context, q db.Querier, fileID uuid.UUID) ([]snapshotRow, error) {
	rows, err := q.Query(ctx, `SELECT `+snapshotColumns+`, u.display_name, sp.profile_name,
  rv.result, rv.reject_reasons, rv.comment, rv.reviewer_id, ru.display_name, rv.reviewed_at
FROM file_snapshots s
LEFT JOIN users u ON u.id = s.created_by
JOIN storage_profiles sp ON sp.id = s.storage_profile_id
LEFT JOIN LATERAL (SELECT r.result, r.reject_reasons, r.comment, r.reviewer_id, r.reviewed_at FROM file_reviews r
  WHERE r.file_id = s.file_id AND r.snapshot_id = s.id AND r.status = 'done' ORDER BY r.id DESC LIMIT 1) rv ON true
LEFT JOIN users ru ON ru.id = rv.reviewer_id
WHERE s.file_id = $1 ORDER BY s.version_no`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []snapshotRow
	for rows.Next() {
		var r snapshotRow
		var result, comment, reviewerName *string
		var reasons []string
		var reviewer *uuid.UUID
		var reviewedAt *time.Time
		var err error
		if r.Snapshot, err = scanSnapshot(rows, &r.CreatedByName, &r.ProfileName, &result, &reasons, &comment, &reviewer,
			&reviewerName, &reviewedAt); err != nil {
			return nil, err
		}
		if result != nil {
			if reasons == nil {
				reasons = []string{}
			}
			r.Review = &SnapshotReview{Result: *result, RejectReasons: reasons, Comment: comment, ReviewerID: *reviewer,
				ReviewerName: *reviewerName, ReviewedAt: *reviewedAt}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LogItem 是 `GET /api/files/{fid}/logs` 的一条。
type LogItem struct {
	ID         int64     `json:"id"`
	Action     string    `json:"action"`
	OperatorID uuid.UUID `json:"operator_id"`
	// OperatorName 是操作人现在的显示名。
	OperatorName string          `json:"operator_name"`
	Detail       json.RawMessage `json:"detail"`
	CreatedAt    time.Time       `json:"created_at"`
}

func listLogs(ctx context.Context, q db.Querier, fileID uuid.UUID) ([]LogItem, error) {
	rows, err := q.Query(ctx, `SELECT l.id, l.action, l.operator_id, u.display_name, l.detail, l.created_at
FROM file_logs l JOIN users u ON u.id = l.operator_id
WHERE l.file_id = $1 ORDER BY l.id DESC`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogItem{}
	for rows.Next() {
		var l LogItem
		var detail []byte
		if err := rows.Scan(&l.ID, &l.Action, &l.OperatorID, &l.OperatorName, &detail, &l.CreatedAt); err != nil {
			return nil, err
		}
		l.Detail = detail
		out = append(out, l)
	}
	return out, rows.Err()
}
