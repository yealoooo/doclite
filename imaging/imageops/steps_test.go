package imageops

import (
	"encoding/json"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 处理记录：按先后、同一种合成一项（位置按第一次、结果按最后一次）、批量里跳过的手动操作不记、四种结果原样记。
func TestSteps(t *testing.T) {
	ops := []Op{
		{Type: TypeOrient}, {Type: TypeRotate, By: testkit.Ptr(270)}, {Type: TypeDeskew}, {Type: TypeErase, Boxes: []raster.Box{{X: 1, Y: 1, W: 2, H: 2}}},
		{Type: TypeSeal, Level: "medium"}, {Type: TypeRotate, By: testkit.Ptr(270)}, {Type: TypeTextEnhance, Level: "small"},
		{Type: TypeGrayscale}, {Type: TypeTextEnhance, Level: "large"}, {Type: TypeCrop, Mode: "cut"},
	}
	res := []Result{
		valued(StatusNothing, 0), applied(), applied(), {Status: StatusNotApplicable}, {Status: StatusUnavailable, Reason: "连不上"},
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
	raw, _ := imageedit.EditOps(imageedit.Settings{Rotate: 90}, Steps(ops[:1], res[:1]), "b-1")
	if string(raw) != `{"engine":"doclite-client/3","settings":{"rotate":90},"steps":[{"type":"orient","status":"nothing"}],"batch_id":"b-1"}` {
		t.Fatalf("edit_ops：%s", raw)
	}
	if raw, _ = imageedit.EditOps(imageedit.Settings{}, nil, ""); string(raw) != `{"engine":"doclite-client/3","settings":{"rotate":0}}` {
		t.Fatalf("没有 steps 的 edit_ops：%s", raw)
	}
}

// 测不出：自动摆正、自动纠斜 nothing 且没有测出值记 undetected；测出了（已经是正的）、别的种类不写；同一种按最后一次。
func TestStepsUndetected(t *testing.T) {
	ops := []Op{{Type: TypeOrient}, {Type: TypeDeskew}, {Type: TypeCropAuto}, {Type: TypeHoles}, {Type: TypeOrient}}
	cases := []struct {
		res  []Result
		want string
	}{
		{[]Result{nothing(), nothing(), nothing(), nothing(), nothing()},
			`[{"type":"orient","status":"nothing","undetected":true},{"type":"deskew","status":"nothing","undetected":true},` +
				`{"type":"crop_auto","status":"nothing"},{"type":"holes","status":"nothing"}]`},
		{[]Result{nothing(), valued(StatusNothing, 0.1), nothing(), nothing(), valued(StatusNothing, 0)},
			`[{"type":"orient","status":"nothing"},{"type":"deskew","status":"nothing"},` +
				`{"type":"crop_auto","status":"nothing"},{"type":"holes","status":"nothing"}]`},
		{[]Result{valued(StatusApplied, 90), valued(StatusApplied, 1.5), applied(), applied(), nothing()},
			`[{"type":"orient","status":"nothing","undetected":true},{"type":"deskew","status":"applied"},` +
				`{"type":"crop_auto","status":"applied"},{"type":"holes","status":"applied"}]`},
	}
	for i, c := range cases {
		if b, _ := json.Marshal(Steps(ops, c.res)); string(b) != c.want {
			t.Errorf("%d：%s", i, b)
		}
	}
}
