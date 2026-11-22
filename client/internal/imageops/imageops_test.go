package imageops

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"doclite/client/internal/imageedit"
	"doclite/client/internal/imagehdr"
)

// fakeDetector 是假的检测器：记下被问了几次，结果按测之前的几何参数给。
type fakeDetector struct {
	orient   int
	orientOK bool
	skew     float64
	skewOK   bool
	grid     *imageedit.Dewarp
	gridAt   func(deg int) *imageedit.Dewarp // 不为 nil 时网格按方向给
	crop     func(deg int, angle float64) *imageedit.Crop
	holes    []imageedit.EraseBox
	calls    map[string]int
}

func (f *fakeDetector) count(k string) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[k]++
}

func (f *fakeDetector) DetectOrient() (int, bool) { f.count("orient"); return f.orient, f.orientOK }
func (f *fakeDetector) DetectDeskew(int) (float64, bool) {
	f.count("deskew")
	return f.skew, f.skewOK
}
func (f *fakeDetector) DetectDewarp(deg int, _ float64) *imageedit.Dewarp {
	f.count("dewarp")
	if f.gridAt != nil {
		return f.gridAt(deg)
	}
	return f.grid
}
func (f *fakeDetector) DetectCrop(deg int, angle float64, _ *imageedit.Dewarp) *imageedit.Crop {
	f.count("crop")
	if f.crop == nil {
		return nil
	}
	return f.crop(deg, angle)
}
func (f *fakeDetector) DetectHoles(int, float64, *imageedit.Dewarp) []imageedit.EraseBox {
	f.count("holes")
	return f.holes
}

const w, h = 1000, 1400

func parse(t *testing.T, s string) []Op {
	t.Helper()
	ops, err := Parse(json.RawMessage(s))
	if err != nil {
		t.Fatalf("Parse(%s)：%v", s, err)
	}
	return ops
}

func compose(t *testing.T, cur imageedit.Settings, ops string, manual bool, mode imagehdr.ColorMode,
	d imageedit.Detector) (imageedit.Settings, []Result) {
	t.Helper()
	st, res, err := Compose(cur, parse(t, ops), manual, w, h, mode, d)
	if err != nil {
		t.Fatalf("Compose(%s)：%v", ops, err)
	}
	return st, res
}

func str(s string) *string { return &s }

func TestParse(t *testing.T) {
	good := `[{"type":"rotate","by":90},{"type":"orient"},{"type":"deskew"},{"type":"deskew_by","angle":-1.5},
		{"type":"crop_auto","mode":"cut"},{"type":"crop","x":0,"y":0,"w":10,"h":10,"mode":"fill"},{"type":"dewarp"},
		{"type":"spine"},{"type":"holes"},{"type":"erase","boxes":[{"x":1,"y":2,"w":3,"h":4}]},
		{"type":"despeckle","level":"small"},{"type":"whiten","level":"medium"},{"type":"sharpen","level":"large"},
		{"type":"grayscale"},{"type":"binarize","threshold":0},{"type":"adjust","brightness":10,"contrast":-5},
		{"type":"seal","level":"small"},{"type":"text_enhance","level":"medium"}]`
	ops := parse(t, good)
	if len(ops) != 18 || !ops[3].Manual() || !ops[5].Manual() || !ops[9].Manual() || ops[4].Manual() || ops[0].Manual() {
		t.Fatalf("解析的结果不对：%+v", ops)
	}
	// 规整后的写法能原样读回来（批次记录、BatchStatus.op_list）。
	raw, _ := json.Marshal(ops)
	if again := parse(t, string(raw)); !reflect.DeepEqual(again, ops) {
		t.Fatalf("写出去再读回来不一样：%s", raw)
	}
	if ops := parse(t, `[]`); len(ops) != 0 {
		t.Fatal("空的 ops 应当可以")
	}
	for _, bad := range []string{`{}`, `[{"type":"zoom"}]`, `[{"type":"rotate","by":180}]`, `[{"type":"rotate"}]`,
		`[{"type":"orient","by":90}]`, `[{"type":"crop","x":0,"y":0,"w":0,"h":5,"mode":"cut"}]`,
		`[{"type":"crop_auto","mode":"trim"}]`, `[{"type":"erase","boxes":[]}]`, `[{"type":"whiten","level":"max"}]`,
		`[{"type":"binarize","threshold":256}]`, `[{"type":"deskew_by","angle":31}]`, `[{"type":"adjust","brightness":1}]`,
		`[{"type":"spine","extra":1}]`, `[{"type":"seal","level":"max"}]`, `[{"type":"seal"}]`, `[{"type":"text_enhance","level":"huge"}]`,
		`[{"type":"text_enhance"}]`, `[1]`} {
		var oe *Error
		if _, err := Parse(json.RawMessage(bad)); !errors.As(err, &oe) {
			t.Errorf("%s 应当是 invalid_ops，得到 %v", bad, err)
		}
	}
	many := "["
	for i := 0; i <= MaxOps; i++ {
		if i > 0 {
			many += ","
		}
		many += `{"type":"spine"}`
	}
	if _, err := Parse(json.RawMessage(many + "]")); err == nil {
		t.Error("超过 50 个操作应当报错")
	}
}

// rotate 叠加，已有的裁剪框、擦除框跟着转；有网格时重测，网格变了原来自动的裁剪框重测。
func TestComposeRotate(t *testing.T) {
	cur := imageedit.Settings{Rotate: 90, Crop: &imageedit.Crop{X: 100, Y: 200, W: 300, H: 400, Mode: "cut"},
		Erase: []imageedit.EraseBox{{X: 10, Y: 20, W: 30, H: 40}}}
	d := &fakeDetector{}
	st, res := compose(t, cur, `[{"type":"rotate","by":90},{"type":"rotate","by":270},{"type":"rotate","by":90}]`, true,
		imagehdr.ColorColor, d)
	want := imageedit.RotateSettings(cur, 90, w, h)
	if st.Rotate != 180 || *st.Crop != *want.Crop || st.Erase[0] != want.Erase[0] || res[0].Status != StatusApplied {
		t.Fatalf("转 90 之后：%+v %+v，要 %+v", st.Crop, st.Erase, want.Crop)
	}
	if len(d.calls) != 0 {
		t.Fatalf("没有网格、没有自动的框时不该检测：%v", d.calls)
	}
	if cur.Rotate != 90 || cur.Crop.X != 100 {
		t.Fatal("Compose 改了 cur")
	}
	// 原来有网格：转了以后重测（测不出就去掉）；网格变了，自动的裁剪框按新的图重测。
	cur = imageedit.Settings{Dewarp: &imageedit.Dewarp{Cols: 2, Rows: 2, DY: []int{1, 2, 3, 4}},
		Crop: &imageedit.Crop{X: 1, Y: 1, W: 50, H: 50, Mode: "fill", Auto: true}}
	d = &fakeDetector{crop: func(deg int, _ float64) *imageedit.Crop {
		return &imageedit.Crop{X: deg, Y: 7, W: 500, H: 600}
	}}
	st, _ = compose(t, cur, `[{"type":"rotate","by":270}]`, true, imagehdr.ColorColor, d)
	if st.Dewarp != nil || d.calls["dewarp"] != 1 || st.Crop.X != 270 || st.Crop.Mode != "fill" || !st.Crop.Auto {
		t.Fatalf("有网格的页转了以后：%+v %+v %v", st.Dewarp, st.Crop, d.calls)
	}
}

// crop：坐标是用户看到的图上的（已有 cut 的框时加上它的左上角），再和已有的框取交集，mode 用这次的。
func TestComposeCrop(t *testing.T) {
	cur := imageedit.Settings{Crop: &imageedit.Crop{X: 100, Y: 100, W: 400, H: 400, Mode: "cut", Auto: true}}
	st, _ := compose(t, cur, `[{"type":"crop","x":50,"y":60,"w":200,"h":100,"mode":"fill"}]`, true, imagehdr.ColorColor,
		&fakeDetector{})
	if want := (imageedit.Crop{X: 150, Y: 160, W: 200, H: 100, Mode: "fill"}); *st.Crop != want {
		t.Fatalf("cut 之后再裁：%+v，要 %+v", *st.Crop, want)
	}
	// 两次裁掉：第二次的坐标在第一次裁出来的图上。
	st, _ = compose(t, imageedit.Settings{}, `[{"type":"crop","x":100,"y":100,"w":800,"h":1000,"mode":"cut"},
		{"type":"rotate","by":90},{"type":"crop","x":10,"y":20,"w":500,"h":300,"mode":"cut"}]`, true, imagehdr.ColorColor,
		&fakeDetector{})
	// 转 90 后第一个框是 (1400−1100, 100, 1000×800) = (300, 100)；第二个框加上它的左上角。
	if want := (imageedit.Crop{X: 310, Y: 120, W: 500, H: 300, Mode: "cut"}); st.Rotate != 90 || *st.Crop != want {
		t.Fatalf("转了以后再裁：%+v，要 %+v", *st.Crop, want)
	}
	// 已有 fill 的框：看到的是整张图，取交集。
	cur = imageedit.Settings{Crop: &imageedit.Crop{X: 100, Y: 100, W: 400, H: 400, Mode: "fill"}}
	st, _ = compose(t, cur, `[{"type":"crop","x":0,"y":300,"w":300,"h":900,"mode":"cut"}]`, true, imagehdr.ColorColor,
		&fakeDetector{})
	if want := (imageedit.Crop{X: 100, Y: 300, W: 200, H: 200, Mode: "cut"}); *st.Crop != want {
		t.Fatalf("和 fill 的框取交集：%+v，要 %+v", *st.Crop, want)
	}
	// 交集为空、框出了看到的图：invalid_ops。
	for _, bad := range []string{`[{"type":"crop","x":600,"y":600,"w":100,"h":100,"mode":"cut"}]`,
		`[{"type":"crop","x":0,"y":0,"w":1001,"h":10,"mode":"cut"}]`,
		`[{"type":"erase","boxes":[{"x":990,"y":0,"w":20,"h":10}]}]`} {
		var oe *Error
		if _, _, err := Compose(cur, parse(t, bad), true, w, h, imagehdr.ColorColor, &fakeDetector{}); !errors.As(err, &oe) {
			t.Errorf("%s 应当是 invalid_ops，得到 %v", bad, err)
		}
	}
	// crop_auto：测出的框（已经是 settings 的坐标）和已有的取交集；没测出 → nothing、不变。
	cur = imageedit.Settings{Crop: &imageedit.Crop{X: 100, Y: 100, W: 400, H: 400, Mode: "cut"}}
	d := &fakeDetector{crop: func(int, float64) *imageedit.Crop { return &imageedit.Crop{X: 50, Y: 150, W: 300, H: 1000} }}
	st, res := compose(t, cur, `[{"type":"crop_auto","mode":"fill"}]`, true, imagehdr.ColorColor, d)
	if want := (imageedit.Crop{X: 100, Y: 150, W: 250, H: 350, Mode: "fill"}); *st.Crop != want || res[0].Status != StatusApplied {
		t.Fatalf("crop_auto 取交集：%+v，要 %+v", *st.Crop, want)
	}
	st, res = compose(t, imageedit.Settings{}, `[{"type":"crop_auto","mode":"cut"}]`, true, imagehdr.ColorColor, d)
	if !st.Crop.Auto || st.Crop.X != 50 {
		t.Fatalf("没有框时 crop_auto 写成测出的、带 auto：%+v", st.Crop)
	}
	st, res = compose(t, cur, `[{"type":"crop_auto","mode":"fill"}]`, true, imagehdr.ColorColor, &fakeDetector{})
	if res[0].Status != StatusNothing || *st.Crop != *cur.Crop {
		t.Fatalf("没有黑边：%+v %+v", res[0], st.Crop)
	}
	// 自动测出的框和已有的框没有交集：不让这一页失败，记 nothing、裁剪不变。
	far := &fakeDetector{crop: func(int, float64) *imageedit.Crop { return &imageedit.Crop{X: 600, Y: 600, W: 100, H: 100} }}
	st, res = compose(t, cur, `[{"type":"crop_auto","mode":"fill"}]`, true, imagehdr.ColorColor, far)
	if res[0].Status != StatusNothing || *st.Crop != *cur.Crop {
		t.Fatalf("crop_auto 交集为空：%+v %+v", res[0], st.Crop)
	}
	// 已有 cut 的框时，擦除框的坐标也加上它的左上角。
	st, _ = compose(t, cur, `[{"type":"erase","boxes":[{"x":5,"y":6,"w":7,"h":8}]}]`, true, imagehdr.ColorColor, &fakeDetector{})
	if want := (imageedit.EraseBox{X: 105, Y: 106, W: 7, H: 8}); len(st.Erase) != 1 || st.Erase[0] != want {
		t.Fatalf("cut 之后的擦除框：%+v，要 %+v", st.Erase, want)
	}
}

// 纠斜：自动的写成测出的角度（< 0.3 不变），手拖的在原来的角度上加、限制在 ±15；角度变了，原来自动的裁剪框重测。
func TestComposeDeskew(t *testing.T) {
	d := &fakeDetector{skew: 2.4, skewOK: true, crop: func(_ int, a float64) *imageedit.Crop {
		return &imageedit.Crop{X: int(a * 10), Y: 0, W: 100, H: 100}
	}}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"crop_auto","mode":"cut"},{"type":"deskew"},
		{"type":"deskew_by","angle":-0.5},{"type":"deskew_by","angle":14}]`, true, imagehdr.ColorColor, d)
	if st.Deskew == nil || st.Deskew.Angle != 15 || st.Deskew.Auto || *res[1].Value != 2.4 || st.Crop.X != 150 || !st.Crop.Auto {
		t.Fatalf("纠斜：%+v，裁剪 %+v，结果 %+v", st.Deskew, st.Crop, res)
	}
	st, _ = compose(t, imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 1.5}}, `[{"type":"deskew_by","angle":-1.5}]`, true,
		imagehdr.ColorColor, d)
	if st.Deskew != nil {
		t.Fatalf("加到 0 应当是不纠斜：%+v", st.Deskew)
	}
	d.skew = 0.2
	st, res = compose(t, imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 1}}, `[{"type":"deskew"}]`, true,
		imagehdr.ColorColor, d)
	if st.Deskew != nil || res[0].Status != StatusApplied || *res[0].Value != 0.2 {
		t.Fatalf("|角度| < 0.3 写成不纠斜：%+v %+v", st.Deskew, res[0])
	}
	if st, res = compose(t, imageedit.Settings{}, `[{"type":"deskew"}]`, true, imagehdr.ColorColor, d); st.Deskew != nil ||
		res[0].Status != StatusNothing || *res[0].Value != 0.2 {
		t.Fatalf("原来就没纠斜、已经是正的：%+v %+v", st.Deskew, res[0])
	}
	// 手拖的角度越过 ±15 截在 ±15。
	for _, c := range [][2]float64{{12, 15}, {-30, -15}} {
		st, _ = compose(t, imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 5, Auto: true}},
			fmt.Sprintf(`[{"type":"deskew_by","angle":%v}]`, c[0]), true, imagehdr.ColorColor, d)
		if st.Deskew == nil || st.Deskew.Angle != c[1] || st.Deskew.Auto {
			t.Fatalf("5° 再加 %v°：%+v，要 %v", c[0], st.Deskew, c[1])
		}
	}
	d.skewOK = false
	if _, res = compose(t, imageedit.Settings{}, `[{"type":"deskew"}]`, true, imagehdr.ColorColor, d); res[0].Status != StatusNothing || res[0].Value != nil {
		t.Fatalf("测不出：%+v", res[0])
	}
	// 自动摆正：写成测出的方向，框跟着转；已经是正的 → nothing。
	d = &fakeDetector{orient: 180, orientOK: true}
	st, res = compose(t, imageedit.Settings{Rotate: 90, Erase: []imageedit.EraseBox{{X: 0, Y: 0, W: 10, H: 20}}},
		`[{"type":"orient"},{"type":"orient"}]`, true, imagehdr.ColorColor, d)
	if st.Rotate != 180 || st.Erase[0] != (imageedit.EraseBox{X: 1000 - 20, Y: 0, W: 20, H: 10}) ||
		res[0].Status != StatusApplied || *res[0].Value != 180 || res[1].Status != StatusNothing {
		t.Fatalf("自动摆正：%+v %+v", st, res)
	}
}

// 档位取大、亮度对比度相加限幅、二值化写成这次的；1 位黑白的原图不写背景白化、书脊阴影、锐化，不是彩色的不写灰度。
// 展平书页之后转成横向（测不出）再转回来：网格按最后的方向重测，不丢；停在测不出的方向时这个操作是 nothing。
func TestComposeDewarpAfterRotate(t *testing.T) {
	grid := &imageedit.Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, -10, 0}}
	d := &fakeDetector{gridAt: func(deg int) *imageedit.Dewarp {
		if deg%180 == 0 {
			return grid
		}
		return nil
	}}
	st, res := compose(t, imageedit.Settings{}, `[{"type":"dewarp"},{"type":"rotate","by":90},{"type":"rotate","by":270}]`,
		true, imagehdr.ColorColor, d)
	if !st.Dewarp.Equal(grid) || st.Rotate != 0 || res[0].Status != StatusApplied {
		t.Fatalf("转回来之后：%+v %+v", st, res)
	}
	st, res = compose(t, imageedit.Settings{}, `[{"type":"dewarp"},{"type":"rotate","by":90}]`, true, imagehdr.ColorColor, d)
	if st.Dewarp != nil || st.Rotate != 90 || res[0].Status != StatusNothing {
		t.Fatalf("停在横向：%+v %+v", st, res)
	}
	// 在测不出的方向上点的，转到测得出的方向后生效。
	st, res = compose(t, imageedit.Settings{Rotate: 90}, `[{"type":"dewarp"},{"type":"rotate","by":90}]`, true,
		imagehdr.ColorColor, d)
	if !st.Dewarp.Equal(grid) || res[0].Status != StatusApplied {
		t.Fatalf("先点后转：%+v %+v", st, res)
	}
}

func TestComposeTone(t *testing.T) {
	cur := imageedit.Settings{Whiten: str("medium"), Despeckle: str("large"), Adjust: &imageedit.Adjust{Brightness: 80, Contrast: -90}}
	ops := `[{"type":"whiten","level":"small"},{"type":"despeckle","level":"small"},{"type":"sharpen","level":"small"},
		{"type":"sharpen","level":"large"},{"type":"sharpen","level":"medium"},{"type":"adjust","brightness":50,"contrast":-50},
		{"type":"binarize","threshold":0},{"type":"binarize","threshold":140},{"type":"grayscale"},{"type":"spine"}]`
	st, res := compose(t, cur, ops, true, imagehdr.ColorColor, &fakeDetector{})
	if *st.Whiten != "medium" || *st.Despeckle != "large" || *st.Sharpen != "large" ||
		*st.Adjust != (imageedit.Adjust{Brightness: 100, Contrast: -100}) || st.Binarize.Threshold != 140 || !st.Grayscale || !st.Spine {
		t.Fatalf("彩色：%+v", st)
	}
	if !reflect.DeepEqual(Prelim(cur, parse(t, ops)), st) {
		t.Fatal("彩色的原图上 Prelim 应当和 Compose 一样")
	}
	st, res = compose(t, cur, ops, true, imagehdr.ColorBW, &fakeDetector{})
	if *st.Whiten != "medium" || st.Sharpen != nil || st.Spine || st.Grayscale || *st.Despeckle != "large" || st.Binarize == nil ||
		res[0].Status != StatusNotApplicable || res[2].Status != StatusNotApplicable || res[8].Status != StatusNotApplicable ||
		res[9].Status != StatusNotApplicable || res[1].Status != StatusApplied {
		t.Fatalf("1 位黑白：%+v %+v", st, res)
	}
	if st, _ = compose(t, imageedit.Settings{}, `[{"type":"grayscale"},{"type":"whiten","level":"small"}]`, true,
		imagehdr.ColorGray, &fakeDetector{}); st.Grayscale || st.Whiten == nil {
		t.Fatalf("灰度的原图：%+v", st)
	}
	// 印章增强（M18-4a）：原来的档和这次的取大的；只对彩色的原图，灰度、1 位黑白的是 not_applicable、不写；Prelim 按彩色写上。
	seal := `[{"type":"seal","level":"small"},{"type":"seal","level":"large"}]`
	if st, res = compose(t, imageedit.Settings{Seal: str("medium")}, `[{"type":"seal","level":"small"}]`, true,
		imagehdr.ColorColor, &fakeDetector{}); *st.Seal != "medium" || res[0].Status != StatusApplied {
		t.Fatalf("印章增强取大的：%+v %+v", st, res)
	}
	if st, _ = compose(t, imageedit.Settings{Seal: str("medium")}, seal, true, imagehdr.ColorColor, &fakeDetector{}); *st.Seal != "large" {
		t.Fatalf("印章增强取大的：%v", *st.Seal)
	}
	for _, mode := range []imagehdr.ColorMode{imagehdr.ColorGray, imagehdr.ColorBW} {
		if st, res = compose(t, imageedit.Settings{}, seal, true, mode, &fakeDetector{}); st.Seal != nil ||
			res[0].Status != StatusNotApplicable || res[1].Status != StatusNotApplicable {
			t.Fatalf("%s 的原图：%+v %+v", mode, st, res)
		}
	}
	if p := Prelim(imageedit.Settings{}, parse(t, seal)); p.Seal == nil || *p.Seal != "large" {
		t.Fatalf("Prelim：%+v", p)
	}
	// 文字增强（M18-4b）：取大的；彩色、灰度的原图写，1 位黑白的是 not_applicable、不写（模型用不了也照样写，生成时才报错）。
	text := `[{"type":"text_enhance","level":"small"}]`
	for _, mode := range []imagehdr.ColorMode{imagehdr.ColorColor, imagehdr.ColorGray} {
		if st, res = compose(t, imageedit.Settings{TextEnhance: str("medium")}, text, true, mode, &fakeDetector{}); st.TextEnhance == nil ||
			*st.TextEnhance != "medium" || res[0].Status != StatusApplied {
			t.Fatalf("%s 的原图文字增强取大的：%+v %+v", mode, st, res)
		}
	}
	if st, _ = compose(t, imageedit.Settings{TextEnhance: str("small")}, `[{"type":"text_enhance","level":"large"}]`, true,
		imagehdr.ColorGray, &fakeDetector{}); *st.TextEnhance != "large" {
		t.Fatalf("文字增强取大的：%v", *st.TextEnhance)
	}
	if st, res = compose(t, imageedit.Settings{}, text, true, imagehdr.ColorBW, &fakeDetector{}); st.TextEnhance != nil ||
		res[0].Status != StatusNotApplicable {
		t.Fatalf("1 位黑白的原图：%+v %+v", st, res)
	}
	if p := Prelim(imageedit.Settings{}, parse(t, text)); p.TextEnhance == nil || *p.TextEnhance != "small" {
		t.Fatalf("Prelim：%+v", p)
	}
	// 加回 0 就是不调。
	if st, _ = compose(t, imageedit.Settings{Adjust: &imageedit.Adjust{Brightness: 5}}, `[{"type":"adjust","brightness":-5,"contrast":0}]`,
		true, imagehdr.ColorColor, &fakeDetector{}); st.Adjust != nil {
		t.Fatalf("加回 0：%+v", st.Adjust)
	}
}

// 带【手动】的操作只对 current 那一页生效；去装订孔换掉原来 auto 的框，手动的留着；擦除框合起来最多 30 个。
func TestComposeManualAndErase(t *testing.T) {
	ops := `[{"type":"deskew_by","angle":3},{"type":"crop","x":0,"y":0,"w":10,"h":10,"mode":"cut"},
		{"type":"erase","boxes":[{"x":1,"y":1,"w":5,"h":5}]},{"type":"rotate","by":90},{"type":"whiten","level":"small"}]`
	st, res := compose(t, imageedit.Settings{}, ops, false, imagehdr.ColorColor, &fakeDetector{})
	if st.Deskew != nil || st.Crop != nil || st.Erase != nil || st.Rotate != 90 || st.Whiten == nil ||
		res[0].Status != StatusNotApplicable || res[3].Status != StatusApplied {
		t.Fatalf("不是 current 的页：%+v %+v", st, res)
	}
	if st, _ = compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, &fakeDetector{}); st.Deskew == nil || st.Crop == nil || len(st.Erase) != 1 {
		t.Fatalf("current 的页：%+v", st)
	}
	cur := imageedit.Settings{Erase: []imageedit.EraseBox{{X: 1, Y: 1, W: 2, H: 2}, {X: 5, Y: 5, W: 2, H: 2, Auto: true}}}
	d := &fakeDetector{holes: []imageedit.EraseBox{{X: 50, Y: 60, W: 7, H: 8}, {X: 50, Y: 160, W: 7, H: 8}}}
	st, _ = compose(t, cur, `[{"type":"holes"}]`, true, imagehdr.ColorColor, d)
	if len(st.Erase) != 3 || st.Erase[0].Auto || !st.Erase[1].Auto || st.Erase[1].X != 50 {
		t.Fatalf("去装订孔：%+v", st.Erase)
	}
	if _, res = compose(t, cur, `[{"type":"holes"}]`, true, imagehdr.ColorColor, &fakeDetector{}); res[0].Status != StatusNothing {
		t.Fatalf("没有装订孔：%+v", res)
	}
	many := make([]imageedit.EraseBox, imageedit.MaxErase)
	for i := range many {
		many[i] = imageedit.EraseBox{X: i, Y: 0, W: 1, H: 1}
	}
	// 去装订孔加上已有的超过 30 个：多出的 auto 框不要，不报错。
	st, res = compose(t, imageedit.Settings{Erase: many[:29]}, `[{"type":"holes"}]`, true, imagehdr.ColorColor, d)
	if len(st.Erase) != imageedit.MaxErase || !st.Erase[29].Auto || st.Erase[29].X != 50 || res[0].Status != StatusApplied {
		t.Fatalf("去装订孔超过 30 个：%d 个 %+v", len(st.Erase), res[0])
	}
	var oe *Error
	if _, _, err := Compose(imageedit.Settings{Erase: many}, parse(t, `[{"type":"erase","boxes":[{"x":1,"y":1,"w":5,"h":5}]}]`),
		true, w, h, imagehdr.ColorColor, &fakeDetector{}); !errors.As(err, &oe) {
		t.Fatalf("擦除框超过 30 个应当是 invalid_ops：%v", err)
	}
}

// 检测结果按来源 + 几何参数缓存：同样的前缀不重测，结果一样；换一个来源另算。
func TestCache(t *testing.T) {
	c := NewCache(2)
	d := &fakeDetector{skew: 1.2, skewOK: true, orient: 90, orientOK: true,
		crop: func(int, float64) *imageedit.Crop { return &imageedit.Crop{X: 3, Y: 4, W: 500, H: 600} }}
	ops := `[{"type":"orient"},{"type":"deskew"},{"type":"crop_auto","mode":"cut"}]`
	a, _ := compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, c.Detector("p1", d))
	b, _ := compose(t, imageedit.Settings{}, ops+``, true, imagehdr.ColorColor, c.Detector("p1", d))
	b.Crop.X = 999 // 改返回的结果不影响缓存
	b, _ = compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, c.Detector("p1", d))
	if !reflect.DeepEqual(a, b) || d.calls["orient"] != 1 || d.calls["deskew"] != 1 || d.calls["crop"] != 1 {
		t.Fatalf("同一个来源应当只测一次：%v", d.calls)
	}
	compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, c.Detector("p2", d))
	compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, c.Detector("p3", d)) // p1 被挤掉
	compose(t, imageedit.Settings{}, ops, true, imagehdr.ColorColor, c.Detector("p1", d))
	if d.calls["orient"] != 4 {
		t.Fatalf("换来源、被挤掉后要重测：%v", d.calls)
	}
	var none *Cache
	if none.Detector("x", d) != imageedit.Detector(d) {
		t.Fatal("没有缓存时就是原来的检测器")
	}
}

// 输出文件名：去掉扩展名加输出格式的；本机重名写成"名字 (1).ext"……，不覆盖已有的。
func TestNames(t *testing.T) {
	for _, c := range [][3]string{{"扫描 001.TIFF", "jpg", "扫描 001.jpg"}, {"a.b.png", "tif", "a.b.tif"}, {"noext", "png", "noext.png"},
		{".jpg", "jpg", ".jpg.jpg"}} {
		if got := OutputName(c[0], c[1]); got != c[2] {
			t.Errorf("OutputName(%q, %q) = %q，要 %q", c[0], c[1], got, c[2])
		}
	}
	taken := map[string]bool{"a.jpg": true, "a (1).jpg": true, "b": true}
	has := func(n string) bool { return taken[n] }
	for _, c := range [][2]string{{"a.jpg", "a (2).jpg"}, {"c.jpg", "c.jpg"}, {"b", "b (1)"}} {
		if got := FreeName(c[0], has); got != c[1] {
			t.Errorf("FreeName(%q) = %q，要 %q", c[0], got, c[1])
		}
	}
}
