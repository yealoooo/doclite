package imageflow

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"doclite/server/internal/platform/httpx"
)

// invalidField 取 400 invalid_input 的 details.field；不是这种错误时返回 ""。
func invalidField(err error) string {
	var he *httpx.Error
	if !errors.As(err, &he) || he.Code != httpx.CodeInvalidInput {
		return ""
	}
	d, _ := he.Details.(map[string]any)
	f, _ := d["field"].(string)
	return f
}

func TestNormalizeNameRejectsBlankLongAndControl(t *testing.T) {
	for _, v := range []string{"  ", strings.Repeat("流", 31), "a\nb"} {
		if _, err := normalizeName(v); invalidField(err) != "flow_name" {
			t.Errorf("%q：err = %v，期望 flow_name 的 invalid_input", v, err)
		}
	}
	got, err := normalizeName("  " + strings.Repeat("流", 30) + " ")
	if err != nil || got != strings.Repeat("流", 30) {
		t.Fatalf("30 个字：%q, %v", got, err)
	}
}

func TestValidateStepsRejects(t *testing.T) {
	box := `{"x":0,"y":0,"w":10,"h":10}`
	cases := []struct {
		name, steps string
	}{
		{"缺步骤", ``},
		{"空步骤", `[]`},
		{"不认识的操作", `[{"type":"magic"}]`},
		{"超过 20 步", "[" + strings.TrimSuffix(strings.Repeat(`{"type":"orient"},`, 21), ",") + "]"},
		{"同种两步", `[{"type":"orient"},{"type":"deskew"},{"type":"orient"}]`},
		{"手画裁剪", `[{"type":"crop","x":0,"y":0,"w":10,"h":10,"mode":"cut"}]`},
		{"擦除", `[{"type":"erase","boxes":[` + box + `]}]`},
		{"手拖角度", `[{"type":"deskew_by","angle":1.5}]`},
		{"照片框", `[{"type":"photo_boxes","add":[` + box + `]}]`},
		{"章框", `[{"type":"seal_boxes","remove":[` + box + `]}]`},
		{"框选去噪点", `[{"type":"despeckle","level":"small","boxes":[` + box + `]}]`},
	}
	for _, c := range cases {
		var raw json.RawMessage
		if c.steps != "" {
			raw = json.RawMessage(c.steps)
		}
		if _, err := validateSteps(raw); invalidField(err) != "steps" {
			t.Errorf("%s：err = %v，期望 steps 的 invalid_input", c.name, err)
		}
	}
}

func TestValidateStepsAcceptsEveryFlowOp(t *testing.T) {
	// 能进流程的 15 种各一步（含会改变原貌的），去掉首尾空白原样返回。
	steps := `[{"type":"rotate","by":270},{"type":"orient"},{"type":"deskew"},{"type":"dewarp"},{"type":"crop_auto","mode":"fill"},` +
		`{"type":"holes"},{"type":"spine"},{"type":"despeckle","level":"large"},{"type":"whiten","level":"small"},{"type":"seal","level":"medium"},` +
		`{"type":"text_enhance","level":"medium"},{"type":"sharpen","level":"medium"},{"type":"grayscale"},{"type":"binarize","threshold":128},` +
		`{"type":"adjust","brightness":10,"contrast":-5}]`
	got, err := validateSteps(json.RawMessage(" " + steps + "\n"))
	if err != nil || string(got) != steps {
		t.Fatalf("validateSteps = %s, %v", got, err)
	}
}
