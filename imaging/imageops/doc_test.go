package imageops

import (
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
)

// 一键处理：合成时一次做完摆正、纠斜、去装订孔、去书脊阴影、去黑边和纸边；结果是一条，有一步做了就是 applied；记录里是一步。
func TestComposeDoc(t *testing.T) {
	d := &fakeDetector{orient: 90, orientOK: true, skew: 1.5, skewOK: true,
		holes: []imageedit.EraseBox{{X: 10, Y: 10, W: 20, H: 20, Auto: true}},
		crop: func(int, float64) *imageedit.Crop {
			return &imageedit.Crop{X: 5, Y: 5, W: 1300, H: 900, Mode: imageedit.CropCut, Auto: true}
		}}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"doc"},{"type":"despeckle","level":"small"}]`, true, imagehdr.ColorColor, d)
	if st.Rotate != 90 || st.Deskew.Degrees() != 1.5 || len(st.Erase) != 1 || st.Crop == nil || !st.Spine || !st.Edge || st.Despeckle == nil {
		t.Fatalf("参数：%+v", st)
	}
	if len(res) != 2 || res[0].Status != StatusApplied || res[1].Status != StatusApplied {
		t.Fatalf("结果：%+v", res)
	}
	if steps := Steps(parse(t, `[{"type":"doc"},{"type":"despeckle","level":"small"}]`), res); len(steps) != 2 || steps[0].Type != TypeDoc {
		t.Fatalf("记录：%+v", steps)
	}
	if p := Prelim(imageedit.Settings{}, parse(t, `[{"type":"doc"}]`)); !p.Spine || !p.Edge {
		t.Fatalf("Prelim 要按展开后的估：%+v", p)
	}
	// 纸边总是做（没有要测的），所以照样是 applied；书脊阴影找不到时不写。
	st, res = compose(t, imageedit.Settings{}, `[{"type":"doc"}]`, true, imagehdr.ColorColor, &fakeDetector{noSpine: true})
	if res[0].Status != StatusApplied || st.Spine || !st.Edge {
		t.Fatalf("什么都测不出：%+v %+v", st, res)
	}
	if _, err := Parse([]byte(`[{"type":"edge"}]`)); err == nil {
		t.Fatal("纸边不能直接给")
	}
}
