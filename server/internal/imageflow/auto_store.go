package imageflow

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
)

// 文件夹自动处理（M20-2）的 SQL：folder_image_flows、image_flow_runs，建 background_jobs 的行（job_type image_flow）。
//
// 跨模块的只读查询：folders（路径编码、是否已删除）、projects（名字、是否已删除）、folder_files（页在哪、审核状态、是否已删除）、
// file_snapshots（当前版本号、触发的那一版存在哪）。

// liveFolder 接在 `folder_image_flows fif` 后面：只要未删除的文件夹（项目也未删除）。
const liveFolder = `JOIN folders lf ON lf.id = fif.folder_id AND lf.deleted_at IS NULL
  JOIN projects lp ON lp.id = fif.project_id AND lp.deleted_at IS NULL`

// effectiveSQL 是文件夹 $1 生效的设置：自己或最近的有行的上级（按 path_code 的前缀；未删除的）→ 有行的那个文件夹、image_flow_id（NULL：
// 不自动处理）、流程名（流程已删除时为 NULL）。没有行时没有结果（不自动处理）。从这个项目的设置行出发（一般只有几行），不扫文件夹。
const effectiveSQL = `SELECT fif.folder_id, fif.image_flow_id, fl.flow_name
FROM folders me
JOIN folder_image_flows fif ON fif.project_id = me.project_id
JOIN folders anc ON anc.id = fif.folder_id AND anc.deleted_at IS NULL AND starts_with(me.path_code, anc.path_code)
LEFT JOIN image_flows fl ON fl.id = fif.image_flow_id AND fl.deleted_at IS NULL
WHERE me.id = $1
ORDER BY length(anc.path_code) DESC
LIMIT 1`

// EffectiveFlow 是文件夹生效的流程（`image-flow-runs` 的 flow）。
type EffectiveFlow struct {
	FlowID   uuid.UUID `json:"flow_id"`
	FlowName string    `json:"flow_name"`
	// FromFolderID 是设了这个流程的文件夹（自己或上级）。
	FromFolderID uuid.UUID `json:"from_folder_id"`
}

// effectiveFlow：文件夹生效的流程；不自动处理（没有行、明确不处理、流程已删除）时为 nil。
func effectiveFlow(ctx context.Context, q db.Querier, folderID uuid.UUID) (*EffectiveFlow, error) {
	var from uuid.UUID
	var flowID *uuid.UUID
	var name *string
	err := q.QueryRow(ctx, effectiveSQL, folderID).Scan(&from, &flowID, &name)
	if db.IsNoRows(err) || err == nil && (flowID == nil || name == nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &EffectiveFlow{FlowID: *flowID, FlowName: *name, FromFolderID: from}, nil
}

// enqueueRun 在入库的事务里：文件夹生效的流程不为空时记一行处理记录（queued）、建后台任务 image_flow（payload {run_id}），
// 一条语句。返回建了没有。
func enqueueRun(ctx context.Context, tx pgx.Tx, runID, jobID uuid.UUID, v file.NewVersion) (bool, error) {
	var n int
	err := tx.QueryRow(ctx, `WITH eff AS (`+effectiveSQL+`),
r AS (
  INSERT INTO image_flow_runs (id, project_id, folder_id, file_id, image_flow_id, flow_name, source_snapshot_id, source_version_no)
  SELECT $2::uuid, $3::uuid, $1, $4::uuid, image_flow_id, flow_name, $5::uuid, $6::int FROM eff WHERE flow_name IS NOT NULL
  RETURNING id
),
j AS (
  INSERT INTO background_jobs (id, project_id, job_type, payload, status, priority, max_attempts, created_by)
  SELECT $7::uuid, $3::uuid, $8::text, jsonb_build_object('run_id', r.id), 'queued', $9::smallint, $10::smallint, $11::uuid FROM r
)
SELECT count(*) FROM r`, v.FolderID, runID, v.ProjectID, v.FileID, v.SnapshotID, v.VersionNo, jobID, JobType,
		jobPriority, jobMaxAttempts, v.CreatedBy).Scan(&n)
	return n > 0, err
}

// ---- 文件夹的设置 ----

// FolderFlow 是有设置行的一个文件夹（`folder-image-flows` 的一项）：FlowID 为空表示不自动处理。
type FolderFlow struct {
	FolderID uuid.UUID  `json:"folder_id"`
	FlowID   *uuid.UUID `json:"flow_id"`
	FlowName *string    `json:"flow_name"`
}

// listFolderFlows：项目里有设置行的未删除文件夹，按路径编码排。
func listFolderFlows(ctx context.Context, q db.Querier, projectID uuid.UUID) ([]FolderFlow, error) {
	rows, err := q.Query(ctx, `SELECT fif.folder_id, fif.image_flow_id, fl.flow_name
FROM folder_image_flows fif `+liveFolder+`
LEFT JOIN image_flows fl ON fl.id = fif.image_flow_id
WHERE fif.project_id = $1
ORDER BY lf.path_code`, projectID)
	if err != nil {
		return nil, err
	}
	out := []FolderFlow{}
	for rows.Next() {
		var f FolderFlow
		if err := rows.Scan(&f.FolderID, &f.FlowID, &f.FlowName); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// lockFolderFlow 锁住文件夹的设置行，返回 (有没有行, image_flow_id, 流程名)。
func lockFolderFlow(ctx context.Context, tx pgx.Tx, folderID uuid.UUID) (bool, *uuid.UUID, *string, error) {
	var flowID *uuid.UUID
	var name *string
	err := tx.QueryRow(ctx, `SELECT fif.image_flow_id, fl.flow_name FROM folder_image_flows fif
LEFT JOIN image_flows fl ON fl.id = fif.image_flow_id
WHERE fif.folder_id = $1 FOR NO KEY UPDATE OF fif`, folderID).Scan(&flowID, &name)
	if db.IsNoRows(err) {
		return false, nil, nil, nil
	}
	return err == nil, flowID, name, err
}

// shareFlow 锁住（FOR SHARE）一个未删除的流程，返回名字；不存在或已删除时为空。删流程时 FOR UPDATE 锁着它查在用的。
func shareFlow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var name string
	err := tx.QueryRow(ctx, `SELECT flow_name FROM image_flows WHERE id = $1 AND deleted_at IS NULL FOR SHARE`, id).Scan(&name)
	if db.IsNoRows(err) {
		return "", nil
	}
	return name, err
}

func upsertFolderFlow(ctx context.Context, tx pgx.Tx, projectID, folderID uuid.UUID, flowID *uuid.UUID, by uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO folder_image_flows (folder_id, project_id, image_flow_id, updated_by) VALUES ($1, $2, $3, $4)
ON CONFLICT (folder_id) DO UPDATE SET image_flow_id = EXCLUDED.image_flow_id, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		folderID, projectID, flowID, by)
	return err
}

func deleteFolderFlow(ctx context.Context, tx pgx.Tx, folderID uuid.UUID) error {
	_, err := tx.Exec(ctx, `DELETE FROM folder_image_flows WHERE folder_id = $1`, folderID)
	return err
}

// FolderUsing 是在用一个流程的文件夹（删流程 409 的 details.folders 的一项）。
type FolderUsing struct {
	ProjectID   uuid.UUID `json:"project_id"`
	ProjectName string    `json:"project_name"`
	FolderID    uuid.UUID `json:"folder_id"`
	// FolderPath 从根文件夹起用 / 连接。
	FolderPath string `json:"folder_path"`
}

// foldersUsing：设了这个流程的未删除文件夹（项目也未删除），按项目、路径编码排。
func foldersUsing(ctx context.Context, q db.Querier, flowID uuid.UUID) ([]FolderUsing, error) {
	rows, err := q.Query(ctx, `SELECT fif.project_id, lp.project_name, fif.folder_id
FROM folder_image_flows fif `+liveFolder+`
WHERE fif.image_flow_id = $1
ORDER BY lp.project_name, lp.id, lf.path_code`, flowID)
	if err != nil {
		return nil, err
	}
	var out []FolderUsing
	var ids []uuid.UUID
	for rows.Next() {
		var f FolderUsing
		if err := rows.Scan(&f.ProjectID, &f.ProjectName, &f.FolderID); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, f)
		ids = append(ids, f.FolderID)
	}
	if err := rows.Err(); err != nil || len(out) == 0 {
		return nil, err
	}
	paths, err := file.FolderPaths(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].FolderPath = paths[out[i].FolderID]
	}
	return out, nil
}

// ---- 处理记录 ----

// 处理记录的状态（image_flow_runs.status）。
const (
	RunQueued    = "queued"
	RunDone      = "done"
	RunUnchanged = "unchanged"
	RunSkipped   = "skipped"
	RunFailed    = "failed"
)

// Missing 是要人看的没做的一步（见 missingSteps）：type 是操作的种类，status 是 nothing（摆正、纠斜测不出）或 unavailable，
// reason 是原因（有的话）。
type Missing struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// RunItem 是一页最近的一条处理记录（`image-flow-runs` 的 items）。
type RunItem struct {
	FileID     uuid.UUID  `json:"file_id"`
	RunID      uuid.UUID  `json:"run_id"`
	Status     string     `json:"status"`
	Missing    []Missing  `json:"missing"`
	Reason     *string    `json:"reason,omitempty"`
	FinishedAt *time.Time `json:"finished_at"`
	// Current：这条记录说的还是这一页现在的版本（done 看生成的版本，其余看触发的版本）；之后有人修过、恢复过、重扫过就是 false，
	// 界面不再在缩略图上标点。
	Current bool `json:"current"`
}

// latestRuns：文件夹里直接放着的未删除的页各自最近的一条处理记录（没有记录的页不在里面），按页序。
func latestRuns(ctx context.Context, q db.Querier, folderID uuid.UUID) ([]RunItem, error) {
	rows, err := q.Query(ctx, `SELECT r.file_id, r.id, r.status, r.missing, r.reason, r.finished_at,
  CASE WHEN r.status = 'done' THEN r.result_snapshot_id ELSE r.source_snapshot_id END =
    (SELECT s.id FROM file_snapshots s WHERE s.file_id = ff.file_id ORDER BY s.version_no DESC LIMIT 1)
FROM folder_files ff
CROSS JOIN LATERAL (SELECT * FROM image_flow_runs x WHERE x.file_id = ff.file_id ORDER BY x.id DESC LIMIT 1) r
WHERE ff.folder_id = $1 AND ff.deleted_at IS NULL
ORDER BY ff.sort_no, ff.id`, folderID)
	if err != nil {
		return nil, err
	}
	var out []RunItem
	for rows.Next() {
		var it RunItem
		if err := rows.Scan(&it.FileID, &it.RunID, &it.Status, &it.Missing, &it.Reason, &it.FinishedAt, &it.Current); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// runState 是后台任务开始时读到的：处理记录、流程、页现在的情况、触发的那一版。
type runState struct {
	ID              uuid.UUID
	Status          string
	ProjectID       uuid.UUID
	FolderID        uuid.UUID
	FileID          uuid.UUID
	FlowID          uuid.UUID
	FlowName        string
	SourceID        uuid.UUID
	SourceVersionNo int
	// Steps 是流程现在的步骤；FlowDeleted：流程已删除。
	Steps       json.RawMessage
	FlowDeleted bool
	// Gone：页已删除（或所在文件夹、项目已删除）；CurFolderID 是页现在所在的文件夹；ReviewStatus 是现在的审核状态；
	// CurVersionNo 是当前版本号。
	Gone         bool
	CurFolderID  uuid.UUID
	ReviewStatus string
	CurVersionNo int
	// 触发的那一版（上传、重扫的，没有参数）：存在哪、上传的人。
	StorageProfileID uuid.UUID
	StorageKey       string
	CreatedBy        *uuid.UUID
}

func loadRun(ctx context.Context, q db.Querier, id uuid.UUID) (*runState, error) {
	var r runState
	var gone *bool
	var curFolder *uuid.UUID
	var review *string
	err := q.QueryRow(ctx, `SELECT r.id, r.status, r.project_id, r.folder_id, r.file_id, r.image_flow_id, r.flow_name, r.source_snapshot_id,
  r.source_version_no, fl.steps, fl.deleted_at IS NOT NULL,
  ff.deleted_at IS NOT NULL OR fo.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL, ff.folder_id, ff.review_status,
  (SELECT max(x.version_no) FROM file_snapshots x WHERE x.file_id = r.file_id),
  s.storage_profile_id, s.storage_key, s.created_by
FROM image_flow_runs r
JOIN image_flows fl ON fl.id = r.image_flow_id
JOIN file_snapshots s ON s.id = r.source_snapshot_id
LEFT JOIN folder_files ff ON ff.file_id = r.file_id
LEFT JOIN folders fo ON fo.id = ff.folder_id
LEFT JOIN projects p ON p.id = ff.project_id
WHERE r.id = $1`, id).Scan(&r.ID, &r.Status, &r.ProjectID, &r.FolderID, &r.FileID, &r.FlowID, &r.FlowName, &r.SourceID,
		&r.SourceVersionNo, &r.Steps, &r.FlowDeleted, &gone, &curFolder, &review, &r.CurVersionNo,
		&r.StorageProfileID, &r.StorageKey, &r.CreatedBy)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Gone = gone == nil || *gone
	r.CurFolderID = r.FolderID
	if curFolder != nil {
		r.CurFolderID = *curFolder
	}
	if review != nil {
		r.ReviewStatus = *review
	}
	return &r, nil
}

// finishRun 把还在排队的处理记录改成 status（结果的版本、没做的步骤、原因）；已经不是 queued 的不动。
func finishRun(ctx context.Context, q db.Querier, id uuid.UUID, status string, result *uuid.UUID, missing []Missing, reason string) error {
	if missing == nil {
		missing = []Missing{}
	}
	raw, err := json.Marshal(missing)
	if err != nil {
		return err
	}
	var why *string
	if reason != "" {
		why = &reason
	}
	_, err = q.Exec(ctx, `UPDATE image_flow_runs SET status = $2, result_snapshot_id = $3, missing = $4, reason = $5,
  finished_at = clock_timestamp()
WHERE id = $1 AND status = 'queued'`, id, status, result, string(raw), why)
	return err
}

// failRun 在执行器把后台任务改成 failed 的事务里：处理记录改成失败，原因是任务的 error_message。
func failRun(ctx context.Context, q db.Querier, id, jobID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE image_flow_runs SET status = 'failed', finished_at = clock_timestamp(),
  reason = COALESCE((SELECT error_message FROM background_jobs WHERE id = $2), '处理失败')
WHERE id = $1 AND status = 'queued'`, id, jobID)
	return err
}
