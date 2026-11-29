package imageops

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
)

// 框选、改照片框和章框的操作（M22-3）：解析（boxes 的个数和框、框选的亮度对比度、add / remove 至少一个框、不能是 null）、都是【手动】、
// 写出去再读回来一样。
func TestParseAreas(t *testing.T) {
	ops := parse(t, `[{"type":"despeckle","level":"small","boxes":[{"x":0,"y":0,"w":5,"h":5}]},
		{"type":"text_enhance","level":"large","boxes":[{"x":1,"y":2,"w":3,"h":4}]},
		{"type":"sharpen","level":"medium","boxes":[{"x":1,"y":2,"w":3,"h":4},{"x":9,"y":9,"w":9,"h":9}]},
		{"type":"adjust","brightness":-100,"contrast":0,"boxes":[{"x":1,"y":2,"w":3,"h":4}]},
		{"type":"photo_boxes","add":[{"x":1,"y":2,"w":3,"h":4}]},{"type":"seal_boxes","remove":[{"x":1,"y":2,"w":3,"h":4}]},
		{"type":"sharpen","level":"medium"},{"type":"adjust","brightness":150,"contrast":0}]`)
	for i, op := range ops {
		if want := i < 6; op.Manual() != want {
			t.Errorf("第 %d 个（%s）：Manual %v", i+1, op.Type, op.Manual())
		}
	}
	raw, _ := json.Marshal(ops)
	if again := parse(t, string(raw)); !reflect.DeepEqual(again, ops) {
		t.Fatalf("写出去再读回来不一样：%s", raw)
	}
	thirty := strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, imageedit.MaxAreas)
	for _, bad := range []string{
		`[{"type":"sharpen","level":"small","boxes":[]}]`,
		`[{"type":"sharpen","level":"small","boxes":null}]`,
		`[{"type":"sharpen","level":"small","boxes":[` + thirty + `{"x":1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"sharpen","level":"small","boxes":[{"x":-1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"whiten","level":"small","boxes":[{"x":1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"adjust","brightness":0,"contrast":0,"boxes":[{"x":1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"adjust","brightness":101,"contrast":0,"boxes":[{"x":1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"photo_boxes"}]`, `[{"type":"photo_boxes","add":[],"remove":[]}]`, `[{"type":"seal_boxes","add":null}]`,
		`[{"type":"photo_boxes","add":[{"x":1,"y":1,"w":0,"h":1}]}]`, `[{"type":"seal_boxes","level":"small","add":[{"x":1,"y":1,"w":1,"h":1}]}]`,
		`[{"type":"photo_boxes","add":[` + strings.Repeat(`{"x":1,"y":1,"w":1,"h":1},`, imageedit.MaxPhotos) + `{"x":1,"y":1,"w":1,"h":1}]}]`,
	} {
		var oe *Error
		if _, err := Parse(json.RawMessage(bad)); !errors.As(err, &oe) {
			t.Errorf("%.70s 应当是 invalid_ops，得到 %v", bad, err)
		}
	}
}

// settingsJSON 是 st 规整后的写法（edit_ops 里的 settings）。
func settingsJSON(t *testing.T, st imageedit.Settings) string {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 框选的合成（M22-3）：右转之后画的框换回原图转正后的坐标（同 server 处理接口的 API 测试）；纠斜过的取四个角的外接矩形、往外取整；
// 整页那一项不变；框出了看到的图、四种合起来超过 30 个是 invalid_ops；文字增强、锐化对 1 位黑白的原图 not_applicable、不写；批量里
// 不是 current 的页跳过；Prelim 按框占位；处理记录里带框的和整页的合成一项。
func TestComposeAreas(t *testing.T) {
	d := &fakeDetector{seals: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.Box{}}}
	ops := parse(t, `[{"type":"rotate","by":90},{"type":"sharpen","level":"large","boxes":[{"x":100,"y":200,"w":500,"h":300}]},`+
		`{"type":"text_enhance","level":"medium","boxes":[{"x":300,"y":100,"w":600,"h":400}]}]`)
	cur := imageedit.Settings{Areas: &imageedit.Areas{Adjust: []imageedit.AreaAdjust{{X: 200, Y: 300, W: 600, H: 400,
		Brightness: -20, Contrast: 15}}}}
	st, res, err := Compose(cur, ops, true, 1240, 1754, imagehdr.ColorColor, d)
	if err != nil || res[1].Status != StatusApplied || res[2].Status != StatusApplied || res[1].Value != nil {
		t.Fatalf("%v %+v", err, res)
	}
	if got := settingsJSON(t, st); !strings.Contains(got, `"areas":{"text_enhance":[{"x":100,"y":854,"w":400,"h":600,"level":"medium"}],`+
		`"sharpen":[{"x":200,"y":1154,"w":300,"h":500,"level":"large"}],`+
		`"adjust":[{"x":200,"y":300,"w":600,"h":400,"brightness":-20,"contrast":15}]}`) || st.Sharpen != nil || st.TextEnhance != nil {
		t.Errorf("换回原图的框：%s", got)
	}
	if len(cur.Areas.Adjust) != 1 || cur.Areas.TextEnhance != nil {
		t.Error("不能改 cur")
	}
	if d.calls["seals"] != 1 {
		t.Error("框选的文字增强也要找章框")
	}

	// 纠斜 5°：取四个角的外接矩形，往外取整，比画的稍大；整页的锐化不变。
	skew := imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 5}, Sharpen: str("small")}
	st, _ = compose(t, skew, `[{"type":"sharpen","level":"large","boxes":[{"x":300,"y":400,"w":200,"h":100}]}]`, true,
		imagehdr.ColorColor, &fakeDetector{})
	g := imageedit.NewGeometry(skew, w, h)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [][2]float64{{300, 400}, {500, 400}, {500, 500}, {300, 500}} {
		p, _ := g.SettingsToOriginal(imageedit.Point{X: c[0], Y: c[1]})
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	b := st.Areas.Sharpen[0]
	if want := (imageedit.AreaLevel{X: int(math.Floor(x0)), Y: int(math.Floor(y0)), W: int(math.Ceil(x1)) - int(math.Floor(x0)),
		H: int(math.Ceil(y1)) - int(math.Floor(y0)), Level: "large"}); b != want {
		t.Errorf("四个角的外接矩形：%+v，应是 %+v", b, want)
	}
	if b.W*b.H <= 200*100 || *st.Sharpen != "small" {
		t.Errorf("纠斜过的框应稍大，整页的不变：%+v %s", b, *st.Sharpen)
	}

	crop := imageedit.Settings{Crop: &imageedit.Crop{X: 100, Y: 100, W: 500, H: 500, Mode: imageedit.CropCut}}
	full := imageedit.Settings{Areas: &imageedit.Areas{}}
	for range imageedit.MaxAreas - 1 {
		full.Areas.Adjust = append(full.Areas.Adjust, imageedit.AreaAdjust{X: 1, Y: 1, W: 1, H: 1, Brightness: 5})
	}
	for _, c := range []struct {
		cur imageedit.Settings
		ops string
	}{
		{crop, `[{"type":"despeckle","level":"small","boxes":[{"x":450,"y":0,"w":100,"h":10}]}]`},
		{full, `[{"type":"adjust","brightness":5,"contrast":0,"boxes":[{"x":1,"y":1,"w":1,"h":1},{"x":2,"y":2,"w":1,"h":1}]}]`},
	} {
		var oe *Error
		if _, _, err := Compose(c.cur, parse(t, c.ops), true, w, h, imagehdr.ColorColor, &fakeDetector{}); !errors.As(err, &oe) {
			t.Errorf("%s 应当是 invalid_ops：%v", c.ops, err)
		}
	}
	// 1 位黑白：文字增强、锐化的框选不适用，去噪点、亮度对比度照写；批量里不是 current 的页都跳过。
	boxed := `[{"type":"text_enhance","level":"small","boxes":[{"x":1,"y":1,"w":9,"h":9}]},` +
		`{"type":"sharpen","level":"small","boxes":[{"x":1,"y":1,"w":9,"h":9}]},` +
		`{"type":"despeckle","level":"small","boxes":[{"x":1,"y":1,"w":9,"h":9}]},` +
		`{"type":"adjust","brightness":5,"contrast":0,"boxes":[{"x":1,"y":1,"w":9,"h":9}]}]`
	st, res = compose(t, imageedit.Settings{}, boxed, true, imagehdr.ColorBW, &fakeDetector{})
	if res[0].Status != StatusNotApplicable || res[1].Status != StatusNotApplicable || res[2].Status != StatusApplied ||
		st.Areas.Count() != 2 || len(st.Areas.Despeckle) != 1 || len(st.Areas.Adjust) != 1 {
		t.Errorf("1 位黑白：%+v %+v", res, st.Areas)
	}
	st, res = compose(t, imageedit.Settings{}, boxed, false, imagehdr.ColorColor, &fakeDetector{})
	if st.Areas != nil || res[3].Status != StatusNotApplicable {
		t.Errorf("不是 current 的页：%+v %+v", res, st.Areas)
	}
	if steps := Steps(parse(t, boxed), res); steps != nil {
		t.Errorf("跳过的【手动】操作不记：%+v", steps)
	}

	// Prelim：框原样占位（整页那一项不开），生成时的检查（areas 的组不能多出来）过得去；处理记录里同一种合成一项。
	two := parse(t, `[{"type":"sharpen","level":"small"},{"type":"sharpen","level":"large","boxes":[{"x":5,"y":6,"w":7,"h":8}]}]`)
	if p := Prelim(imageedit.Settings{}, two[1:]); p.Sharpen != nil || p.Areas == nil || len(p.Areas.Sharpen) != 1 {
		t.Errorf("Prelim：%+v", p)
	}
	st, res, _ = Compose(imageedit.Settings{}, two, true, w, h, imagehdr.ColorColor, &fakeDetector{})
	if steps := Steps(two, res); len(steps) != 1 || steps[0].Type != TypeSharpen || *st.Sharpen != "small" {
		t.Errorf("处理记录：%+v", steps)
	}
}

// 手画、删照片框和章框（M22-3）：参数里还没有框时先照常找一次（照片、章一个请求），再按先后改（先删后加）；找不了当作没有框；删光写
// `[]`；超过上限是 invalid_ops；seal_boxes 对灰度图、photo_boxes 对 1 位黑白不适用；起点已经有框时不再找；add 的框按做这一步时的
// 参数换回原图。
func TestComposeBoxEdits(t *testing.T) {
	p1, p2 := imageedit.Box{X: 10, Y: 10, W: 50, H: 50}, imageedit.Box{X: 300, Y: 300, W: 80, H: 60}
	s1 := imageedit.Box{X: 700, Y: 900, W: 100, H: 100}
	found := func() *fakeDetector {
		return &fakeDetector{photos: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.Box{p1, p2}},
			seals: &imageedit.FindResult{Status: imageedit.FindDetected, Boxes: []imageedit.Box{s1}}}
	}
	d := found()
	st, res := compose(t, imageedit.Settings{}, `[{"type":"photo_boxes","add":[{"x":100,"y":100,"w":20,"h":30}],`+
		`"remove":[{"x":10,"y":10,"w":50,"h":50}]},{"type":"rotate","by":90},{"type":"seal_boxes","add":[{"x":100,"y":200,"w":40,"h":50}]}]`,
		true, imagehdr.ColorColor, d)
	// 右转之后画的章框：看到的图上 (100, 200)–(140, 250) 是原图的 (200, 1260)–(250, 1300)。
	wantP := []imageedit.Box{p2, {X: 100, Y: 100, W: 20, H: 30}}
	wantS := []imageedit.Box{s1, {X: 200, Y: 1260, W: 50, H: 40}}
	if res[0].Status != StatusApplied || res[2].Status != StatusApplied || !reflect.DeepEqual(st.Photos, wantP) ||
		!reflect.DeepEqual(st.Seals, wantS) || d.calls["layout"] != 1 || d.calls["seals"] != 1 || d.calls["photos"] != 1 {
		t.Fatalf("%+v %+v %+v %v", res, st.Photos, st.Seals, d.calls)
	}
	// 找不了（没有检测器）：当作没有框；只删的结果是空的，写 []。
	st, _ = compose(t, imageedit.Settings{}, `[{"type":"photo_boxes","remove":[{"x":1,"y":1,"w":1,"h":1}]},`+
		`{"type":"seal_boxes","add":[{"x":5,"y":5,"w":5,"h":5}]}]`, true, imagehdr.ColorColor, &fakeDetector{})
	if got := settingsJSON(t, st); !strings.Contains(got, `"seals":[{"x":5,"y":5,"w":5,"h":5}],"photos":[]`) {
		t.Errorf("找不了：%s", got)
	}
	// 起点已经有框：不再找；删光写 []；拖角（删旧的、加新的）。
	d = found()
	cur := imageedit.Settings{Photos: []imageedit.Box{p1}, Seals: []imageedit.Box{s1}}
	st, _ = compose(t, cur, `[{"type":"photo_boxes","remove":[{"x":10,"y":10,"w":50,"h":50}]},`+
		`{"type":"seal_boxes","remove":[{"x":700,"y":900,"w":100,"h":100}],"add":[{"x":700,"y":900,"w":100,"h":100}]}]`,
		true, imagehdr.ColorColor, d)
	if st.Photos == nil || len(st.Photos) != 0 || !reflect.DeepEqual(st.Seals, []imageedit.Box{s1}) || d.calls["layout"] != 0 {
		t.Errorf("起点有框：%+v %+v %v", st.Photos, st.Seals, d.calls)
	}
	// 画了章框后印章增强按改完的章框判：起点 seals: []，[seal_boxes 加 1 个, seal] → applied、写进参数；找章测不了但画了框的同样
	// applied（不带原因）；删光了是 nothing、不写进参数。
	unavailable := &fakeDetector{seals: &imageedit.FindResult{Status: imageedit.FindUnavailable, Reason: "连不上"}}
	for _, c := range []struct {
		name string
		cur  imageedit.Settings
		d    *fakeDetector
		ops  string
		i    int // seal 是第几个操作
		want string
		n    int
	}{
		{"起点 seals: []", imageedit.Settings{Seals: []imageedit.Box{}}, found(),
			`[{"type":"seal_boxes","add":[{"x":5,"y":5,"w":50,"h":50}]},{"type":"seal","level":"medium"}]`, 1, StatusApplied, 1},
		{"找章测不了、画了框", imageedit.Settings{}, unavailable,
			`[{"type":"seal","level":"medium"},{"type":"seal_boxes","add":[{"x":5,"y":5,"w":50,"h":50}]}]`, 0, StatusApplied, 1},
		{"删光了", imageedit.Settings{Seals: []imageedit.Box{s1}}, found(),
			`[{"type":"seal","level":"large"},{"type":"seal_boxes","remove":[{"x":700,"y":900,"w":100,"h":100}]}]`, 0, StatusNothing, 0},
	} {
		st, res := compose(t, c.cur, c.ops, true, imagehdr.ColorColor, c.d)
		i := c.i
		if res[i].Status != c.want || res[i].Reason != "" || len(st.Seals) != c.n || st.Seals == nil ||
			(c.want == StatusApplied) != (st.Seal != nil) {
			t.Errorf("%s：%+v，seal %v，seals %+v", c.name, res, st.Seal, st.Seals)
		}
	}
	// 不适用、超过上限。
	_, res = compose(t, imageedit.Settings{}, `[{"type":"seal_boxes","add":[{"x":5,"y":5,"w":5,"h":5}]}]`, true, imagehdr.ColorGray, found())
	st2, res2 := compose(t, imageedit.Settings{}, `[{"type":"photo_boxes","add":[{"x":5,"y":5,"w":5,"h":5}]}]`, true, imagehdr.ColorBW, found())
	if res[0].Status != StatusNotApplicable || res2[0].Status != StatusNotApplicable || st2.Photos != nil {
		t.Errorf("不适用：%+v %+v", res, res2)
	}
	ten := imageedit.Settings{Photos: make([]imageedit.Box, imageedit.MaxPhotos)}
	for i := range ten.Photos {
		ten.Photos[i] = imageedit.Box{X: i, Y: i, W: 5, H: 5}
	}
	var oe *Error
	if _, _, err := Compose(ten, parse(t, `[{"type":"photo_boxes","add":[{"x":500,"y":5,"w":5,"h":5}]}]`), true, w, h,
		imagehdr.ColorColor, found()); !errors.As(err, &oe) {
		t.Errorf("照片框超过 %d 个应当是 invalid_ops：%v", imageedit.MaxPhotos, err)
	}
	if _, _, err := Compose(imageedit.Settings{}, parse(t, `[{"type":"seal_boxes","add":[{"x":995,"y":5,"w":10,"h":5}]}]`), true, w, h,
		imagehdr.ColorColor, found()); !errors.As(err, &oe) {
		t.Errorf("画的框出了图应当是 invalid_ops：%v", err)
	}
}

// 处理记录、位置、差异的原因（M22-3）：areas 那一组的变化（只改了它的 page 为 false、加的和去掉的框数、位置是这些框）；整页那一项变了
// page 为 true、没有位置；改照片框记在 photo_boxes 上（加的、去掉的），背景白化只看自己的键（照片框删了不补 extra）；差异按框重叠找到
// 这一步。
func TestHistoryAreas(t *testing.T) {
	a := map[string]any{"x": 100, "y": 200, "w": 300, "h": 100, "level": "large"}
	p := map[string]any{"x": 500, "y": 600, "w": 100, "h": 100}
	edit := func(id, parent string, no int64, settings map[string]any, steps ...string) Version {
		var list []any
		for _, s := range steps {
			list = append(list, map[string]any{"type": s, "status": "applied"})
		}
		return Version{SnapshotID: id, VersionNo: no, Type: SnapshotEdit, Base: "s1", Parent: parent, Width: 1000, Height: 1400,
			EditOps: mustJSON(map[string]any{"engine": imageedit.Engine, "settings": settings, "steps": list})}
	}
	versions := []Version{
		{SnapshotID: "s1", VersionNo: 1, Type: SnapshotOriginal, Width: 1000, Height: 1400},
		edit("s2", "s1", 2, map[string]any{"areas": map[string]any{"sharpen": []any{a}}}, "sharpen"),
		edit("s3", "s2", 3, map[string]any{"sharpen": "small", "areas": map[string]any{"sharpen": []any{a}}}, "sharpen"),
		edit("s4", "s3", 4, map[string]any{"sharpen": "small", "areas": map[string]any{"sharpen": []any{a}}, "whiten": "medium",
			"photos": []any{p}}, "whiten", "photo_boxes"),
		edit("s5", "s4", 5, map[string]any{"sharpen": "small", "areas": map[string]any{"sharpen": []any{a}}, "whiten": "medium",
			"photos": []any{}}, "photo_boxes"),
	}
	hist, err := History(versions)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{}, {"sharpen/applied/added"}, {"sharpen/applied/changed*"}, {"whiten/applied/added*", "photo_boxes/applied/added"},
		{"photo_boxes/applied/removed"}}
	for i, v := range hist.Versions {
		if got := stepLines(v.Steps); !sameLines(got, want[i]) {
			t.Errorf("v%d：%v，应是 %v", v.VersionNo, got, want[i])
		}
	}
	if d := hist.Versions[1].Steps[0].Detail; d.Added == nil || *d.Added != 1 || *d.Removed != 0 || d.Level != nil {
		t.Errorf("v2 的 detail：%+v", d)
	}
	if d := hist.Versions[2].Steps[0].Detail; d.Added != nil || *d.Level != "small" {
		t.Errorf("v3 的 detail：%+v", d)
	}
	if d := hist.Versions[4].Steps[0].Detail; *d.Added != 0 || *d.Removed != 1 {
		t.Errorf("v5 的 detail：%+v", d)
	}
	c, err := Compare(versions, "s1", "s5")
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]int{}
	for _, v := range c.Versions {
		for _, s := range v.Steps {
			marks[s.Type+"@"+string(rune('0'+v.VersionNo))] = len(s.Marks.Right)
		}
	}
	if marks["sharpen@2"] != 1 || marks["sharpen@3"] != 0 || marks["photo_boxes@4"] != 1 || marks["photo_boxes@5"] != 1 {
		t.Errorf("位置：%v", marks)
	}
	if m := c.Versions[0].Steps[0].Marks.Right[0]; m.Shape != ShapeBox || m.Points[0] != [2]float64{100, 200} ||
		m.Points[1] != [2]float64{400, 300} || m.Removed {
		t.Errorf("框选的框：%+v", m)
	}
	d := Explain(c, imageedit.DiffResult{Regions: []imageedit.DiffRegion{{X: 150, Y: 250, W: 10, H: 10, Kind: imageedit.DiffMore},
		{X: 550, Y: 650, W: 10, H: 10, Kind: imageedit.DiffLess}}})
	if r := d.Regions[0]; r.Cause == nil || *r.Cause != (StepRef{2, TypeSharpen}) || r.CausePage {
		t.Errorf("框选的框里的差异：%+v", r)
	}
	if r := d.Regions[1]; r.Cause == nil || *r.Cause != (StepRef{5, TypePhotoBoxes}) {
		t.Errorf("删掉的照片框里的差异：%+v", r)
	}
}

// 预览结果的 boxes（M22-3）：照片框、章框一一对应，局部处理的框按文字增强、去噪点、锐化、亮度对比度的顺序；右转、裁掉之后的图上是
// box，纠斜过的是 polygon，裁掉了的为 null。
func TestBoxesOn(t *testing.T) {
	st := imageedit.Settings{Rotate: 90, Crop: &imageedit.Crop{X: 400, Y: 0, W: 1000, H: 900, Mode: imageedit.CropCut},
		Photos: []imageedit.Box{{X: 100, Y: 100, W: 50, H: 40}, {X: 900, Y: 1300, W: 50, H: 50}},
		Seals:  []imageedit.Box{},
		Areas: &imageedit.Areas{Adjust: []imageedit.AreaAdjust{{X: 1, Y: 2, W: 3, H: 4, Brightness: 5}},
			Sharpen: []imageedit.AreaLevel{{X: 10, Y: 20, W: 30, H: 40, Level: "small"}}}}
	b := BoxesOn(st, w, h)
	raw, _ := json.Marshal(b)
	// 右转：原图 (x, y) → (1400 − y, x)，再减去裁掉的 400；第二个照片框转过去在 x < 100，裁掉了（null）。
	if want := `{"photos":[{"box":{"x":100,"y":100,"w":50,"h":40},"mark":{"shape":"box","removed":false,` +
		`"points":[[860,100],[900,150]]}},{"box":{"x":900,"y":1300,"w":50,"h":50},"mark":null}],"seals":[],` +
		`"areas":[{"box":{"x":10,"y":20,"w":30,"h":40},"mark":{"shape":"box","removed":false,"points":[[940,10],[980,40]]},` +
		`"type":"sharpen","level":"small"},{"box":{"x":1,"y":2,"w":3,"h":4},"mark":{"shape":"box","removed":false,` +
		`"points":[[994,1],[998,4]]},"type":"adjust","brightness":5,"contrast":0}]}`; string(raw) != want {
		t.Errorf("boxes：%s", raw)
	}
	st = imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 3}, Crop: &imageedit.Crop{X: 0, Y: 0, W: 500, H: 500, Mode: imageedit.CropCut},
		Photos: []imageedit.Box{{X: 100, Y: 100, W: 50, H: 40}, {X: 800, Y: 1200, W: 50, H: 50}}}
	b = BoxesOn(st, w, h)
	if m := b.Photos[0].Mark; m == nil || m.Shape != ShapePolygon || len(m.Points) != 4 || b.Photos[1].Mark != nil {
		t.Errorf("纠斜、裁掉：%+v %+v", b.Photos[0].Mark, b.Photos[1].Mark)
	}
	if empty, _ := json.Marshal(BoxesOn(imageedit.Settings{}, w, h)); string(empty) != `{"photos":[],"seals":[],"areas":[]}` {
		t.Errorf("没有框：%s", empty)
	}
}
