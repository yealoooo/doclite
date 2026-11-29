package imageops

import (
	"encoding/json"
	"testing"

	"doclite/imaging/imageedit"
)

// 处理记录（M22-1）：按先后、同一种合成一项（位置按第一次、结果按最后一次）、批量里跳过的手动操作不记、四种结果原样记。
func TestSteps(t *testing.T) {
	by := func(v int) *int { return &v }
	ops := []Op{
		{Type: TypeOrient}, {Type: TypeRotate, By: by(270)}, {Type: TypeDeskew}, {Type: TypeErase, Boxes: []Box{{1, 1, 2, 2}}},
		{Type: TypeSeal, Level: "medium"}, {Type: TypeRotate, By: by(270)}, {Type: TypeTextEnhance, Level: "small"},
		{Type: TypeGrayscale}, {Type: TypeTextEnhance, Level: "large"}, {Type: TypeCrop, Mode: "cut"},
	}
	res := []Result{
		nothing(), applied(), applied(), {Status: StatusNotApplicable}, {Status: StatusUnavailable, Reason: "连不上"},
		applied(), {Status: StatusUnavailable, Reason: "没有模型"}, {Status: StatusNotApplicable}, applied(),
		{Status: StatusNotApplicable},
	}
	b, _ := json.Marshal(Steps(ops, res))
	want := `[{"type":"orient","status":"nothing"},{"type":"rotate","status":"applied"},{"type":"deskew","status":"applied"},` +
		`{"type":"seal","status":"unavailable"},{"type":"text_enhance","status":"applied"},{"type":"grayscale","status":"not_applicable"}]`
	if string(b) != want {
		t.Fatalf("steps：%s", b)
	}
	if s := Steps(nil, nil); s != nil {
		t.Fatalf("没有操作：%v", s)
	}
	// edit_ops 里 steps 在 settings 后面；没有 steps 不写。
	raw, _ := imageedit.EditOpsSteps(imageedit.Settings{Rotate: 90}, Steps(ops[:1], res[:1]), "b-1")
	if string(raw) != `{"engine":"doclite-client/3","settings":{"rotate":90},"steps":[{"type":"orient","status":"nothing"}],"batch_id":"b-1"}` {
		t.Fatalf("edit_ops：%s", raw)
	}
	if raw, _ = imageedit.EditOpsSteps(imageedit.Settings{}, nil, ""); string(raw) != `{"engine":"doclite-client/3","settings":{"rotate":0}}` {
		t.Fatalf("没有 steps 的 edit_ops：%s", raw)
	}
}
