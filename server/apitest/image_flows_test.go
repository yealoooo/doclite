package apitest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 处理流程（requirements 5.14"处理流程"）。

type imageFlow struct {
	ID         uuid.UUID       `json:"id"`
	FlowName   string          `json:"flow_name"`
	Steps      json.RawMessage `json:"steps"`
	ShowButton bool            `json:"show_button"`
	IsPreset   bool            `json:"is_preset"`
	CreatedAt  string          `json:"created_at"`
	UpdatedAt  string          `json:"updated_at"`
}

type imageFlowList struct {
	Items []imageFlow `json:"items"`
}

// presetSteps 是迁移写入的"清理背景"的步骤。
const presetSteps = `[{"type":"orient"},{"type":"deskew"},{"type":"crop_auto","mode":"cut"},{"type":"holes"},{"type":"spine"},` +
	`{"type":"despeckle","level":"medium"},{"type":"whiten","level":"medium"}]`

// TestImageFlows：预置的"清理背景"、新建、列表顺序、改（版本、重名）、删（软删除、预置的不能删）、审计。
func TestImageFlows(t *testing.T) {
	t.Parallel()
	env := NewEnv(t)
	admin := env.Admin()
	list := func() []imageFlow {
		t.Helper()
		return Decode[imageFlowList](env.As("scanner").Get("/api/image-flows").Expect(200)).Items
	}

	// 迁移写入了预置的"清理背景"。
	items := list()
	if len(items) != 1 || items[0].FlowName != "清理背景" || !items[0].IsPreset || !items[0].ShowButton ||
		!sameJSONText(items[0].Steps, presetSteps) {
		t.Fatalf("预置流程：%+v", items)
	}
	preset := items[0]

	// 新建：去首尾空白，show_button 默认 true；步骤原样存（预置的步骤能通过校验）。
	var a imageFlow
	admin.Post("/api/image-flows", map[string]any{"flow_name": "  整理扫描件 ", "steps": json.RawMessage(presetSteps)}).
		Expect(201).JSON(&a)
	if a.FlowName != "整理扫描件" || !a.ShowButton || a.IsPreset || !sameJSONText(a.Steps, presetSteps) {
		t.Fatalf("新建：%+v", a)
	}
	var b imageFlow
	admin.Post("/api/image-flows", map[string]any{
		"flow_name": "黑白文字", "steps": json.RawMessage(`[{"type":"rotate","by":90},{"type":"binarize","threshold":0},{"type":"sharpen","level":"small"}]`),
		"show_button": false,
	}).Expect(201).JSON(&b)
	// 重名 409（去空白后比）。
	admin.Post("/api/image-flows", map[string]any{"flow_name": "黑白文字 ", "steps": json.RawMessage(`[{"type":"orient"}]`)}).
		ExpectError(409, "conflict")

	// 校验失败 400，details.field 指出字段（各条规则见 internal/imageflow 的单元测试）。
	var e struct {
		Details struct {
			Field string `json:"field"`
		} `json:"details"`
	}
	admin.Post("/api/image-flows", map[string]any{"flow_name": "c", "steps": json.RawMessage(`[{"type":"magic"}]`)}).
		ExpectError(400, "invalid_input").JSON(&e)
	if e.Details.Field != "steps" {
		t.Fatalf("details.field = %q，期望 steps", e.Details.Field)
	}
	// 30 个字、能进流程的 15 种各一步（含会改变原貌的）都能存。
	allOps := `[{"type":"rotate","by":270},{"type":"orient"},{"type":"deskew"},{"type":"dewarp"},{"type":"crop_auto","mode":"fill"},` +
		`{"type":"holes"},{"type":"spine"},{"type":"despeckle","level":"large"},{"type":"whiten","level":"small"},{"type":"seal","level":"medium"},` +
		`{"type":"text_enhance","level":"medium"},{"type":"sharpen","level":"medium"},{"type":"grayscale"},{"type":"binarize","threshold":128},` +
		`{"type":"adjust","brightness":10,"contrast":-5}]`
	var c imageFlow
	admin.Post("/api/image-flows", map[string]any{"flow_name": strings.Repeat("流", 30), "steps": json.RawMessage(allOps)}).Expect(201).JSON(&c)

	// 列表：预置的在前，其余按建的先后。
	items = list()
	if len(items) != 4 || items[0].ID != preset.ID || items[1].ID != a.ID || items[2].ID != b.ID || items[3].ID != c.ID || items[2].ShowButton {
		t.Fatalf("列表：%+v", items)
	}

	// 改：要带 expected_updated_at；旧版本 409；改名撞别的 409；改成功版本递增。
	path := "/api/image-flows/" + b.ID.String()
	admin.Patch(path, map[string]any{"show_button": true}).ExpectError(400, "invalid_input")
	var b2 imageFlow
	admin.Patch(path, map[string]any{"flow_name": "黑白", "show_button": true, "expected_updated_at": b.UpdatedAt}).Expect(200).JSON(&b2)
	if b2.FlowName != "黑白" || !b2.ShowButton || b2.UpdatedAt == b.UpdatedAt || !sameJSONText(b2.Steps, string(b.Steps)) {
		t.Fatalf("改：%+v", b2)
	}
	admin.Patch(path, map[string]any{"flow_name": "又改", "expected_updated_at": b.UpdatedAt}).ExpectError(409, "conflict")
	admin.Patch(path, map[string]any{"flow_name": "整理扫描件", "expected_updated_at": b2.UpdatedAt}).ExpectError(409, "conflict")
	// 预置的能改步骤、能不显示。
	var p2 imageFlow
	admin.Patch("/api/image-flows/"+preset.ID.String(), map[string]any{
		"steps": json.RawMessage(`[{"type":"orient"},{"type":"whiten","level":"large"}]`), "show_button": false,
		"expected_updated_at": preset.UpdatedAt,
	}).Expect(200).JSON(&p2)
	if p2.ShowButton || !sameJSONText(p2.Steps, `[{"type":"orient"},{"type":"whiten","level":"large"}]`) {
		t.Fatalf("改预置的：%+v", p2)
	}
	// 没有实际变化：200，版本不变，不审计。
	var same imageFlow
	admin.Patch(path, map[string]any{"flow_name": "黑白", "expected_updated_at": b2.UpdatedAt}).Expect(200).JSON(&same)
	if same.UpdatedAt != b2.UpdatedAt {
		t.Fatalf("空修改换了版本：%s → %s", b2.UpdatedAt, same.UpdatedAt)
	}

	// 删：预置的 409 invalid_state；软删除后列表里没有、再删 404、名字可以再用。
	admin.Delete("/api/image-flows/"+preset.ID.String()).ExpectError(409, "invalid_state")
	admin.Delete(path).Expect(204)
	admin.Delete(path).ExpectError(404, "not_found")
	admin.Patch(path, map[string]any{"flow_name": "x", "expected_updated_at": b2.UpdatedAt}).ExpectError(404, "not_found")
	if items = list(); len(items) != 3 || QueryValue[int](env, "SELECT count(*) FROM image_flows WHERE id = $1 AND deleted_at IS NOT NULL", b.ID) != 1 {
		t.Fatalf("删除后：%+v", items)
	}
	admin.Post("/api/image-flows", map[string]any{"flow_name": "黑白", "steps": json.RawMessage(`[{"type":"grayscale"}]`)}).Expect(201)

	// 审计：target_type image_flow，project_id 为空。
	if got := auditActions(env, b.ID); strings.Join(got, ",") != "create,update,delete" {
		t.Fatalf("审计：%v", got)
	}
	logs := env.audits("image_flow", "")
	for _, l := range logs {
		if l.ProjectID != nil {
			t.Fatalf("image_flow 的审计带了项目：%+v", l)
		}
	}
	if len(logs) != 7 {
		t.Fatalf("image_flow 的审计 %d 条，期望 7", len(logs))
	}
}

// sameJSONText：两段 JSON 内容相同（jsonb 会重排键）。
func sameJSONText(got json.RawMessage, want string) bool {
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
		return false
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
