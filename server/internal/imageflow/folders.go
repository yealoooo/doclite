package imageflow

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"doclite/server/internal/audit"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/httpx"
)

// 文件夹自动处理的设置和结果（requirements 5.14"文件夹自动处理"）：
//   - 表 folder_image_flows：有行 = 自己设了（image_flow_id 为空 = 明确不自动处理）；没有行 = 跟上级；根文件夹没有行 = 不自动处理。
//     生效的 = 自己或最近的有行的上级（按 path_code 的前缀）。改设置只影响之后上传、重扫的页；写 audit_logs（target_type folder，
//     action image_flow），没有实际变化时不写库、不审计；
//   - 结果：文件夹里直接放着的页各自最近的一条处理记录（image_flow_runs）。

// 设置的三种方式（PUT folders/{id}/image-flow 的 mode）。
const (
	modeFlow    = "flow"
	modeInherit = "inherit"
	modeNone    = "none"
)

// FolderFlows 是项目里有设置行的文件夹（GET projects/{pid}/folder-image-flows；项目授权已经查过）。
func (s *Service) FolderFlows(ctx context.Context, projectID uuid.UUID) ([]FolderFlow, error) {
	return listFolderFlows(ctx, s.pool, projectID)
}

// SetFolderInput 是 PUT folders/{id}/image-flow 的请求。
type SetFolderInput struct {
	Mode   string     `json:"mode"`
	FlowID *uuid.UUID `json:"flow_id"`
}

// FolderSetting 是一个文件夹自己的设置（PUT 的响应）：mode flow 时 flow_id、flow_name 是那个流程，其余为空。
type FolderSetting struct {
	FolderID uuid.UUID  `json:"folder_id"`
	Mode     string     `json:"mode"`
	FlowID   *uuid.UUID `json:"flow_id"`
	FlowName *string    `json:"flow_name"`
}

func settingOf(folderID uuid.UUID, has bool, flowID *uuid.UUID, name *string) FolderSetting {
	switch {
	case !has:
		return FolderSetting{FolderID: folderID, Mode: modeInherit}
	case flowID == nil:
		return FolderSetting{FolderID: folderID, Mode: modeNone}
	}
	return FolderSetting{FolderID: folderID, Mode: modeFlow, FlowID: flowID, FlowName: name}
}

func (f FolderSetting) audit() map[string]any {
	m := map[string]any{"mode": f.Mode}
	if f.FlowID != nil {
		m["flow_id"], m["flow_name"] = *f.FlowID, *f.FlowName
	}
	return m
}

// checkFolderMode 校验 mode：flow 时要有 flow_id；inherit、none 时去掉 flow_id。
func checkFolderMode(in *SetFolderInput) error {
	switch in.Mode {
	case modeFlow:
		if in.FlowID == nil {
			return httpx.InvalidField("flow_id", "mode 是 flow 时要给 flow_id（用哪个流程）")
		}
	case modeInherit, modeNone:
		in.FlowID = nil
	default:
		return httpx.InvalidField("mode", "mode 只能是 flow（按流程）、inherit（跟上级）、none（不自动处理）")
	}
	return nil
}

// SetFolder 改文件夹的自动处理设置（项目授权已经查过，文件夹在这个项目里、未删除）。mode 不对、flow 时缺 flow_id 400；流程不存在
// 或已删除 400 `invalid_input`（details.field flow_id）。
func (s *Service) SetFolder(ctx context.Context, operatorID, projectID, folderID uuid.UUID, in SetFolderInput) (*FolderSetting, error) {
	if err := checkFolderMode(&in); err != nil {
		return nil, err
	}
	var out FolderSetting
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var name *string
		if in.FlowID != nil {
			n, err := shareFlow(ctx, tx, *in.FlowID)
			if err != nil {
				return err
			}
			if n == "" {
				return httpx.InvalidField("flow_id", "这个处理流程不存在或已删除，请刷新")
			}
			name = &n
		}
		has, curID, curName, err := lockFolderFlow(ctx, tx, folderID)
		if err != nil {
			return err
		}
		before := settingOf(folderID, has, curID, curName)
		out = settingOf(folderID, in.Mode != modeInherit, in.FlowID, name)
		if before.Mode == out.Mode && (out.FlowID == nil || before.FlowID != nil && *before.FlowID == *out.FlowID) {
			return nil // 没有变化
		}
		if in.Mode == modeInherit {
			err = deleteFolderFlow(ctx, tx, folderID)
		} else {
			err = upsertFolderFlow(ctx, tx, projectID, folderID, in.FlowID, operatorID)
		}
		if err != nil {
			return err
		}
		path, err := file.FolderPath(ctx, tx, folderID)
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Entry{
			ProjectID: &projectID, OperatorID: audit.Operator(operatorID), TargetType: audit.TargetFolder, TargetID: folderID,
			Action: "image_flow", Detail: map[string]any{"folder_path": path, "before": before.audit(), "after": out.audit()},
		})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RunCounts 是文件夹里直接放着的页各自最近一次处理的统计：queued、done、unchanged、skipped、failed 按状态分（不重叠），
// missing 是其中有没做的步骤的页数（done、unchanged 里的）。
type RunCounts struct {
	Queued    int `json:"queued"`
	Done      int `json:"done"`
	Unchanged int `json:"unchanged"`
	Missing   int `json:"missing"`
	Skipped   int `json:"skipped"`
	Failed    int `json:"failed"`
}

// FolderRuns 是 GET folders/{id}/image-flow-runs 的响应。
type FolderRuns struct {
	// Flow 是文件夹生效的流程；不自动处理时为 null。
	Flow   *EffectiveFlow `json:"flow"`
	Counts RunCounts      `json:"counts"`
	// Items 只列有没做的步骤、跳过、失败的页（按页序）。
	Items []RunItem `json:"items"`
}

// Runs 是文件夹自动处理的结果（项目授权已经查过）。
func (s *Service) Runs(ctx context.Context, folderID uuid.UUID) (*FolderRuns, error) {
	out := &FolderRuns{Items: []RunItem{}}
	err := db.ReadTx(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if out.Flow, err = effectiveFlow(ctx, tx, folderID); err != nil {
			return err
		}
		runs, err := latestRuns(ctx, tx, folderID)
		if err != nil {
			return err
		}
		c := &out.Counts
		for _, r := range runs {
			switch r.Status {
			case runQueued:
				c.Queued++
			case runDone:
				c.Done++
			case runUnchanged:
				c.Unchanged++
			case runSkipped:
				c.Skipped++
			case runFailed:
				c.Failed++
			}
			hasMissing := len(r.Missing) > 0 && (r.Status == runDone || r.Status == runUnchanged)
			if hasMissing {
				c.Missing++
			}
			if hasMissing || r.Status == runSkipped || r.Status == runFailed {
				out.Items = append(out.Items, r)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
