package imageflow

import (
	"testing"

	"github.com/google/uuid"
)

// 文件夹自动处理的 mode：flow 要带 flow_id，inherit、none 去掉 flow_id，别的值 400（details.field 指出是哪个字段）。
func TestCheckFolderMode(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name   string
		in     SetFolderInput
		field  string // 空：通过
		keepID bool
	}{
		{"按流程", SetFolderInput{Mode: modeFlow, FlowID: &id}, "", true},
		{"按流程缺 flow_id", SetFolderInput{Mode: modeFlow}, "flow_id", false},
		{"跟上级去掉 flow_id", SetFolderInput{Mode: modeInherit, FlowID: &id}, "", false},
		{"不处理去掉 flow_id", SetFolderInput{Mode: modeNone, FlowID: &id}, "", false},
		{"不认识的 mode", SetFolderInput{Mode: "auto"}, "mode", false},
		{"空 mode", SetFolderInput{}, "mode", false},
	}
	for _, tt := range tests {
		in := tt.in
		err := checkFolderMode(&in)
		if got := invalidField(err); got != tt.field || (tt.field == "" && err != nil) {
			t.Errorf("%s：%v", tt.name, err)
		}
		if tt.field == "" && (in.FlowID != nil) != tt.keepID {
			t.Errorf("%s：flow_id = %v", tt.name, in.FlowID)
		}
	}
}
