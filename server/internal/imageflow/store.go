package imageflow

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/platform/db"
)

// imageflow 的 SQL：image_flows。

// Flow 是一个处理流程（`/api/image-flows` 的一项）。
type Flow struct {
	ID       uuid.UUID `json:"id"`
	FlowName string    `json:"flow_name"`
	// Steps 是操作列表（存的时候校验过的原样）。
	Steps      json.RawMessage `json:"steps"`
	ShowButton bool            `json:"show_button"`
	IsPreset   bool            `json:"is_preset"`
	CreatedAt  time.Time       `json:"created_at"`
	// UpdatedAt 是版本：PATCH 的 expected_updated_at 原样传回它（微秒精度）。
	UpdatedAt time.Time `json:"updated_at"`
	// FolderCount 是在用它自动处理的文件夹数（未删除的文件夹）：只有列表里有。
	FolderCount *int `json:"folder_count,omitempty"`
}

// nameIndex 是未删除的流程不重名的部分唯一索引（0001_init）。
const nameIndex = "ux_image_flows_name"

const flowColumns = `id, flow_name, steps, show_button, is_preset, created_at, updated_at`

func scanFlow(row pgx.Row) (*Flow, error) {
	var f Flow
	if err := row.Scan(&f.ID, &f.FlowName, &f.Steps, &f.ShowButton, &f.IsPreset, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return nil, err
	}
	return &f, nil
}

// scanOne 读一行；没有时返回 nil, nil。
func scanOne(row pgx.Row) (*Flow, error) {
	f, err := scanFlow(row)
	if db.IsNoRows(err) {
		return nil, nil
	}
	return f, err
}

// listFlows：未删除的，按先后（sort_no；相同时按建的先后）。
//
// 在用的文件夹数是跨模块的只读查询（folders、projects：未删除的）。
func listFlows(ctx context.Context, q db.Querier) ([]Flow, error) {
	rows, err := q.Query(ctx, `SELECT `+flowColumns+`,
  (SELECT count(*) FROM folder_image_flows fif `+liveFolder+` WHERE fif.image_flow_id = image_flows.id)
FROM image_flows WHERE deleted_at IS NULL
ORDER BY sort_no, created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Flow{}
	for rows.Next() {
		var f Flow
		var n int
		if err := rows.Scan(&f.ID, &f.FlowName, &f.Steps, &f.ShowButton, &f.IsPreset, &f.CreatedAt, &f.UpdatedAt, &n); err != nil {
			return nil, err
		}
		f.FolderCount = &n
		out = append(out, f)
	}
	return out, rows.Err()
}

// lockFlow 锁住一个未删除的流程（FOR NO KEY UPDATE：不挡上传、重扫插处理记录时外键检查拿的 KEY SHARE；和设文件夹时的 FOR SHARE
// 互斥，删流程查在用的文件夹靠它）；不存在或已删除时返回 nil。
func lockFlow(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*Flow, error) {
	return scanOne(tx.QueryRow(ctx, `SELECT `+flowColumns+` FROM image_flows WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, id))
}

// insertFlow 新建流程，排在最后（比已有的都大，含已删除的）。
func insertFlow(ctx context.Context, tx pgx.Tx, id uuid.UUID, name string, steps json.RawMessage, showButton bool, by uuid.UUID) (*Flow, error) {
	return scanFlow(tx.QueryRow(ctx, `INSERT INTO image_flows (id, flow_name, steps, show_button, created_by, sort_no)
VALUES ($1, $2, $3, $4, $5, (SELECT coalesce(max(sort_no), 0) + 1 FROM image_flows)) RETURNING `+flowColumns,
		id, name, string(steps), showButton, by))
}

// lockLiveFlows 锁住未删除的全部流程（按 id 的先后上锁，免得两个排序互相等；锁的强度同 lockFlow）。
func lockLiveFlows(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT id FROM image_flows WHERE deleted_at IS NULL ORDER BY id FOR NO KEY UPDATE`)
	return err
}

// setOrder 把 ids 依次改成 sort_no 1..n（不改 updated_at：先后不是流程内容的版本，不挡别人改名字、步骤）。
func setOrder(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE image_flows f SET sort_no = o.n
FROM unnest($1::uuid[]) WITH ORDINALITY AS o(id, n) WHERE f.id = o.id`, ids)
	return err
}

// updateFlow 改名字、步骤、显示为按钮；版本（updated_at）严格递增。
func updateFlow(ctx context.Context, tx pgx.Tx, f *Flow, by uuid.UUID) (*Flow, error) {
	return scanFlow(tx.QueryRow(ctx, `UPDATE image_flows
SET flow_name = $2, steps = $3, show_button = $4, updated_by = $5,
    updated_at = GREATEST(now(), updated_at + interval '1 microsecond')
WHERE id = $1 RETURNING `+flowColumns, f.ID, f.FlowName, string(f.Steps), f.ShowButton, by))
}

func softDeleteFlow(ctx context.Context, tx pgx.Tx, id, by uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE image_flows
SET deleted_at = now(), updated_by = $2, updated_at = GREATEST(now(), updated_at + interval '1 microsecond')
WHERE id = $1`, id, by)
	return err
}
