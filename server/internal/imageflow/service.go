// Package imageflow 是处理流程（requirements 5.14"处理流程"）和服务端按操作列表生成修图：
//   - 处理流程：把图像处理里的一串操作组合起来、起个名字，成为操作栏上的按钮。全局一份（不分项目），表 image_flows（0001_init；
//     先后 sort_no 是 0002）；增删改查、排序在这里和 order.go（[Service]、[Handler]）；
//   - 文件夹自动处理（表 folder_image_flows、image_flow_runs）：文件夹的设置和结果见 folders.go，上传、重扫时建任务和后台任务
//     image_flow 见 auto.go、run.go（[Auto]）；
//   - 服务端按操作生成（M30、M31，[Editor]、[EditHandler]，editor.go 是共用的读原图、收生成的图）：修图的正式生成 edit-ops、
//     项目里的页的"应用" preview-ops（edit.go），批量存成新文件 files:from-ops（tofolder.go）。
//
// 处理流程的规则：
//   - 读只要登录；存、改、删要菜单 image.flows；
//   - flow_name 去首尾空白后 1～30 个字符，不能有控制字符；未删除的不重名（409 `conflict`）；
//   - steps 用 imaging/imageops 的 Parse 校验，再挡掉要在图上画、只对那一页有意义的（[imageops.Op.Manual]：crop、erase、
//     photo_boxes、seal_boxes、deskew_by、带 boxes 的）；1～20 步，同一种只一步；存的是校验过的原样（不改写）；
//   - 改要带 expected_updated_at（读到的 updated_at 原样传回），和现在的不一样 409 `conflict`；
//   - 预置的（"清理背景"）能改、能不显示，不能删（409 `invalid_state`）；有文件夹在用的不能删（409 `invalid_state`，
//     details.folders 列出项目和文件夹路径）；删是软删除；
//   - 先后（sort_no，操作栏上按钮的先后）：新建的排最后；排序（[Service.Reorder]，见 order.go）一次传完整的先后；
//   - 增删改、排序都写 audit_logs（target_type image_flow，project_id 为空），和改动在同一个事务里；没有实际变化时不写库、
//     不审计；
//   - 增删改、排序提交后发全局的实时事件 image_flows.changed（发给所有项目的实时通道，打开着的界面重取流程）；没有实际变化不发。
package imageflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"doclite/imaging/imageops"
	"doclite/server/internal/audit"
	"doclite/server/internal/file"
	"doclite/server/internal/platform/db"
	"doclite/server/internal/platform/events"
	"doclite/server/internal/platform/httpx"
)

const (
	maxNameChars = 30
	maxSteps     = 20
)

// Service 是处理流程的业务规则（流程的增删改查、文件夹的自动处理设置和结果）。
type Service struct {
	pool   *pgxpool.Pool
	events *events.Bus
	files  *file.Service
}

// NewService 建 Service。
func NewService(pool *pgxpool.Pool, bus *events.Bus, files *file.Service) *Service {
	return &Service{pool: pool, events: bus, files: files}
}

var errNotFound = httpx.NotFound("处理流程")

// List 是未删除的全部流程，按先后（sort_no）；每项带在用的文件夹数（folder_count）。
func (s *Service) List(ctx context.Context) ([]Flow, error) {
	return listFlows(ctx, s.pool)
}

// CreateInput 是新建流程的输入。ShowButton 不给时为 true。
type CreateInput struct {
	FlowName   string          `json:"flow_name"`
	Steps      json.RawMessage `json:"steps"`
	ShowButton *bool           `json:"show_button"`
}

// Create 新建流程。名字、步骤不对 400 `invalid_input`；重名 409 `conflict`。
func (s *Service) Create(ctx context.Context, operatorID uuid.UUID, in CreateInput) (*Flow, error) {
	name, err := normalizeName(in.FlowName)
	if err != nil {
		return nil, err
	}
	steps, err := validateSteps(in.Steps)
	if err != nil {
		return nil, err
	}
	show := in.ShowButton == nil || *in.ShowButton
	var out *Flow
	err = s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		f, err := insertFlow(ctx, tx, db.NewID(), name, steps, show, operatorID)
		if err != nil {
			if db.UniqueViolation(err, nameIndex) {
				return duplicateName(name)
			}
			return err
		}
		out = f
		ev.Add(events.ImageFlowsChanged())
		return audit.Write(ctx, tx, audit.Entry{
			OperatorID: audit.Operator(operatorID), TargetType: audit.TargetImageFlow, TargetID: f.ID, Action: "create",
			Detail: map[string]any{"after": map[string]any{"flow_name": name, "steps": steps, "show_button": show}},
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateInput 是修改流程的输入；nil 表示不改。ExpectedUpdatedAt 必填（版本检查）。
type UpdateInput struct {
	FlowName          *string
	Steps             json.RawMessage
	ShowButton        *bool
	ExpectedUpdatedAt time.Time
}

// Update 改名字、步骤、显示为按钮。检查顺序：输入（400）→ 不存在或已删除（404）→ 版本（409 `conflict`）→ 重名（409 `conflict`）。
func (s *Service) Update(ctx context.Context, operatorID, id uuid.UUID, in UpdateInput) (*Flow, error) {
	var name string
	if in.FlowName != nil {
		n, err := normalizeName(*in.FlowName)
		if err != nil {
			return nil, err
		}
		name = n
	}
	var steps json.RawMessage
	if in.Steps != nil {
		st, err := validateSteps(in.Steps)
		if err != nil {
			return nil, err
		}
		steps = st
	}
	var out *Flow
	err := s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		before, err := lockFlow(ctx, tx, id)
		if err != nil {
			return err
		}
		if before == nil {
			return errNotFound
		}
		if !in.ExpectedUpdatedAt.Equal(before.UpdatedAt) {
			return httpx.Conflict("", "处理流程在你打开之后已被修改过，请重新载入后再保存")
		}
		after := *before
		b, a := map[string]any{}, map[string]any{}
		if in.FlowName != nil && name != before.FlowName {
			after.FlowName = name
			b["flow_name"], a["flow_name"] = before.FlowName, name
		}
		if steps != nil && !sameJSON(steps, before.Steps) {
			after.Steps = steps
			b["steps"], a["steps"] = before.Steps, steps
		}
		if in.ShowButton != nil && *in.ShowButton != before.ShowButton {
			after.ShowButton = *in.ShowButton
			b["show_button"], a["show_button"] = before.ShowButton, *in.ShowButton
		}
		if len(a) == 0 {
			out = before // 没有变化
			return nil
		}
		f, err := updateFlow(ctx, tx, &after, operatorID)
		if err != nil {
			if db.UniqueViolation(err, nameIndex) {
				return duplicateName(after.FlowName)
			}
			return err
		}
		out = f
		ev.Add(events.ImageFlowsChanged())
		return audit.Write(ctx, tx, audit.Entry{
			OperatorID: audit.Operator(operatorID), TargetType: audit.TargetImageFlow, TargetID: id, Action: "update",
			Detail: map[string]any{"before": b, "after": a},
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Delete 软删除流程。不存在或已删除 404；预置的、有文件夹在用的 409 `invalid_state`。
func (s *Service) Delete(ctx context.Context, operatorID, id uuid.UUID) error {
	return s.events.InTx(ctx, s.pool, func(tx pgx.Tx, ev *events.Pending) error {
		f, err := lockFlow(ctx, tx, id)
		if err != nil {
			return err
		}
		if f == nil {
			return errNotFound
		}
		if f.IsPreset {
			return httpx.InvalidState("预置的处理流程不能删除，可以改成不显示为按钮")
		}
		// 有文件夹在用：不能删，列出项目名和文件夹路径。设置文件夹时 FOR SHARE 锁着流程行，这里锁住之后再查。
		inUse, err := foldersUsing(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(inUse) > 0 {
			return httpx.InvalidState(fmt.Sprintf("有 %d 个文件夹在用这个流程自动处理，先把它们改成别的流程或不自动处理再删", len(inUse))).
				WithDetails(map[string]any{"folders": inUse})
		}
		if err := softDeleteFlow(ctx, tx, id, operatorID); err != nil {
			return err
		}
		ev.Add(events.ImageFlowsChanged())
		return audit.Write(ctx, tx, audit.Entry{
			OperatorID: audit.Operator(operatorID), TargetType: audit.TargetImageFlow, TargetID: id, Action: "delete",
			Detail: map[string]any{"before": map[string]any{"flow_name": f.FlowName, "steps": f.Steps, "show_button": f.ShowButton}},
		})
	})
}

// ---- 校验 ----

func duplicateName(name string) error {
	return httpx.Conflict("", fmt.Sprintf("已经有叫“%s”的处理流程了，换个名字", name)).WithDetails(map[string]any{"field": "flow_name"})
}

// normalizeName：去首尾空白后 1～30 个字符（按码点算），不能有控制字符。
func normalizeName(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || utf8.RuneCountInString(v) > maxNameChars {
		return "", httpx.InvalidField("flow_name", "流程名字不能为空，最长 %d 个字符", maxNameChars)
	}
	if strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return "", httpx.InvalidField("flow_name", "流程名字不能有换行、制表符之类的控制字符")
	}
	return v, nil
}

// validateSteps 校验步骤（requirements 5.14"能进流程的操作"），返回去掉首尾空白的原样。
func validateSteps(raw json.RawMessage) (json.RawMessage, error) {
	if raw == nil {
		return nil, httpx.InvalidField("steps", "缺少 steps（流程的步骤）")
	}
	ops, err := imageops.Parse(raw)
	if err != nil {
		return nil, httpx.InvalidField("steps", "%s", err.Error())
	}
	if len(ops) == 0 || len(ops) > maxSteps {
		return nil, httpx.InvalidField("steps", "一个流程要有 1～%d 步，现在是 %d 步", maxSteps, len(ops))
	}
	seen := map[string]bool{}
	for i, op := range ops {
		if op.Manual() {
			return nil, httpx.InvalidField("steps", "第 %d 步（%s）要在图上画或手拖，只对那一页有意义，不能存进流程", i+1, op.Type)
		}
		if seen[op.Type] {
			return nil, httpx.InvalidField("steps", "第 %d 步（%s）重复了：同一种操作在一个流程里只能有一步", i+1, op.Type)
		}
		seen[op.Type] = true
	}
	return json.RawMessage(strings.TrimSpace(string(raw))), nil
}

// sameJSON：两段 JSON 的内容相同（不管空白、键的顺序；jsonb 存进去会重排键）。
func sameJSON(x, y json.RawMessage) bool {
	return canonical(x) == canonical(y)
}

func canonical(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
