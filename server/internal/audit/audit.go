// Package audit 写 audit_logs：文件以外的变更记录（硬性规则 9，requirements 3.5）。各模块在自己的事务里调用。
//
// 格式：
//   - project_id：项目内的变更填所属项目；全局的变更（用户、角色、存储配置）为空；
//   - operator_id：当前用户；为空表示系统（例如初始管理员）；
//   - target_type、target_id：改的是什么（user、role、storage_profile、project、folder……）；
//   - action：create、update、delete，或具体的动作（disable、set_roles……）；
//   - detail：`{"before": {…}, "after": {…}}`，只放这次变了的字段。**不放密码、密码哈希、密钥和它的密文。**
//
// 空修改不写库、不审计；登录、退出不审计。
package audit

import (
	"context"

	"github.com/google/uuid"

	"doclite/server/internal/platform/db"
)

// target_type 的取值。
const (
	TargetUser           = "user"
	TargetRole           = "role"
	TargetProject        = "project"
	TargetStorageProfile = "storage_profile"
	// M4-1：归类节点、档案条目。
	TargetArchiveCategory = "archive_category"
	TargetArchiveItem     = "archive_item"
	TargetFolder          = "folder"
	// M5-2：导出任务（create、cancel、download）。
	TargetExportTask = "export_task"
	// M7-1：许可证（import、replace；target_id 是许可证的 license_id）。
	TargetLicense = "license"
	// M20-1a：处理流程（create、update、delete；全局的，project_id 为空）。
	TargetImageFlow = "image_flow"
)

// M7-2：存储迁移改了位置的快照记 target_type file_snapshot、action storage_migrate（每个快照一条，storage 里一条 SQL
// 批量写）；迁移的开始、取消、结束记在源存储上（target_type storage_profile，action migrate_start、migrate_cancel、
// migrate_end）。

// Entry 是一条审计记录。
type Entry struct {
	ProjectID  *uuid.UUID
	OperatorID *uuid.UUID
	TargetType string
	TargetID   uuid.UUID
	Action     string
	Detail     any
}

// Write 在调用方的事务里写审计记录（一条语句，按给的顺序，id 递增）。
func Write(ctx context.Context, q db.Querier, entries ...Entry) error {
	if len(entries) == 0 {
		return nil
	}
	projects := make([]*uuid.UUID, len(entries))
	operators := make([]*uuid.UUID, len(entries))
	types := make([]string, len(entries))
	ids := make([]uuid.UUID, len(entries))
	actions := make([]string, len(entries))
	details := make([]any, len(entries))
	for i, e := range entries {
		projects[i], operators[i], types[i], ids[i], actions[i], details[i] = e.ProjectID, e.OperatorID, e.TargetType, e.TargetID, e.Action, e.Detail
		if details[i] == nil {
			details[i] = map[string]any{}
		}
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_logs (project_id, operator_id, target_type, target_id, action, detail)
SELECT * FROM unnest($1::uuid[], $2::uuid[], $3::text[], $4::uuid[], $5::text[], $6::jsonb[])`,
		projects, operators, types, ids, actions, details)
	return err
}

// Operator 把操作人 id 转成 Entry.OperatorID 需要的指针。
func Operator(id uuid.UUID) *uuid.UUID { return &id }
