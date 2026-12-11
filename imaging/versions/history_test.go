package versions

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
)

// historyPage 是一页的几版（原图 1000×1400）：
//
//	v1 原始上传；
//	v2 修图（有 steps）：自动摆正测不出（undetected）、右转、自动纠斜、手画擦除框、去底色；参数里另有记下的几步里没有的自动装订孔框（批量换的）；
//	v3 修图（以前存的，没有 steps）：去掉装订孔框、裁掉、去底色改大档；
//	v4 恢复成 v2；
//	v5 修图（有 steps）：右转、手拖角度、自动摆正——同一种参数两步，变化算在最后一步；
//	v6 重扫；
//	v7 修图（有 steps）：v1 上展平。
func historyPage(t *testing.T) []Version {
	t.Helper()
	const v1, v2, v3, v4, v5, v6, v7 = "s1", "s2", "s3", "s4", "s5", "s6", "s7"
	ops := func(o any) json.RawMessage {
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	s2 := map[string]any{"rotate": 90, "deskew": map[string]any{"angle": 2, "auto": true}, "whiten": "medium",
		"erase": []any{map[string]any{"x": 100, "y": 200, "w": 50, "h": 40}, map[string]any{"x": 20, "y": 30, "w": 10, "h": 10, "auto": true}}}
	steps2 := []any{map[string]any{"type": "orient", "status": "nothing", "undetected": true}, map[string]any{"type": "rotate", "status": "applied"},
		map[string]any{"type": "deskew", "status": "applied"}, map[string]any{"type": "erase", "status": "applied"},
		map[string]any{"type": "whiten", "status": "applied"}}
	s3 := map[string]any{"rotate": 90, "deskew": map[string]any{"angle": 2, "auto": true}, "whiten": "large",
		"erase": []any{map[string]any{"x": 100, "y": 200, "w": 50, "h": 40}},
		"crop":  map[string]any{"x": 50, "y": 60, "w": 1200, "h": 800, "mode": "cut"}}
	s5 := map[string]any{"rotate": 180, "deskew": map[string]any{"angle": 1.5}, "whiten": "medium",
		"erase": []any{map[string]any{"x": 700, "y": 1000, "w": 40, "h": 50}, map[string]any{"x": 970, "y": 1360, "w": 10, "h": 10, "auto": true}}}
	s7 := map[string]any{"dewarp": map[string]any{"cols": 3, "rows": 2, "dy": []int{100, 0, -100, 0, 200, 0}}}
	return []Version{
		{SnapshotID: v1, VersionNo: 1, Type: SnapshotOriginal, Width: 1000, Height: 1400},
		{SnapshotID: v2, VersionNo: 2, Type: SnapshotEdit, Base: v1, Parent: v1, Width: 1400, Height: 1000,
			EditOps: ops(map[string]any{"engine": "doclite-client/3", "settings": s2, "steps": steps2})},
		{SnapshotID: v3, VersionNo: 3, Type: SnapshotEdit, Base: v1, Parent: v2, Width: 1200, Height: 800,
			EditOps: ops(map[string]any{"engine": "doclite-client/2", "settings": s3})},
		{SnapshotID: v4, VersionNo: 4, Type: SnapshotRestore, Base: v1, Parent: v2, Width: 1400, Height: 1000,
			EditOps: ops(map[string]any{"source_snapshot_id": v2, "source_version_no": 2, "settings": s2})},
		{SnapshotID: v5, VersionNo: 5, Type: SnapshotEdit, Base: v1, Parent: v4, Width: 1000, Height: 1400,
			EditOps: ops(map[string]any{"engine": "doclite-client/3", "settings": s5, "steps": []any{
				map[string]any{"type": "rotate", "status": "applied"}, map[string]any{"type": "deskew_by", "status": "applied"},
				map[string]any{"type": "orient", "status": "applied"}}})},
		{SnapshotID: v6, VersionNo: 6, Type: SnapshotRescan, Width: 1010, Height: 1390},
		{SnapshotID: v7, VersionNo: 7, Type: SnapshotEdit, Base: v1, Parent: v1, Width: 1000, Height: 1400,
			EditOps: ops(map[string]any{"engine": "doclite-client/3", "settings": s7,
				"steps": []any{map[string]any{"type": "dewarp", "status": "applied"}}})},
	}
}

// stepLine 是一步的简写：类型/结果/变化，extra 的加 "+"，page 的加 "*"，undetected 的加 "?"。
func stepLine(s StepInfo) string {
	out := s.Type + "/"
	if s.Status != nil {
		out += *s.Status
	}
	out += "/" + s.Change
	if s.Extra {
		out += "+"
	}
	if s.Page {
		out += "*"
	}
	if s.Undetected {
		out += "?"
	}
	return out
}

func stepLines(steps []StepInfo) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, stepLine(s))
	}
	return out
}

// 几步：有 steps 的按记下的（extra 补上记下的没有的），没有 steps 的按固定顺序推出，restore 用被恢复那一版的，同一种两步时变化算在
// 最后一步，去掉的框记 removed。
func TestHistory(t *testing.T) {
	h, err := History(historyPage(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Versions) != 7 {
		t.Fatalf("%d 版", len(h.Versions))
	}
	want := map[int64][]string{
		1: {},
		2: {"orient/nothing/none?", "rotate/applied/added", "deskew/applied/added", "erase/applied/added",
			"whiten/applied/added*", "holes//added+"},
		3: {"holes//removed", "crop//added", "whiten//changed*"},
		4: {"orient/nothing/none?", "rotate/applied/added", "deskew/applied/added", "erase/applied/added",
			"whiten/applied/added*", "holes//added+"},
		5: {"rotate/applied/none", "deskew_by/applied/changed", "orient/applied/changed", "holes//changed+", "erase//changed+"},
		6: {},
		7: {"dewarp/applied/added"},
	}
	for _, v := range h.Versions {
		if got := stepLines(v.Steps); !slices.Equal(got, want[v.VersionNo]) {
			t.Errorf("v%d：%v，应为 %v", v.VersionNo, got, want[v.VersionNo])
		}
		if v.Steps == nil {
			t.Errorf("v%d：steps 不能是 null", v.VersionNo)
		}
		for _, s := range v.Steps {
			if s.Marks != nil {
				t.Errorf("v%d：历史里不带位置", v.VersionNo)
			}
		}
	}
	v2, v3, v4, v5 := h.Versions[1], h.Versions[2], h.Versions[3], h.Versions[4]
	if v2.Inferred || !v3.Inferred || v4.Inferred || v2.ParentVersionNo == nil || *v2.ParentVersionNo != 1 ||
		v4.RestoredFrom == nil || *v4.RestoredFrom != 2 || v2.RestoredFrom != nil || h.Versions[0].ParentVersionNo != nil ||
		v3.BaseSnapshotID != "s1" || h.Versions[0].BaseSnapshotID != "s1" || h.Versions[5].BaseSnapshotID != "s6" {
		t.Fatalf("版本的字段：%+v %+v %+v", v2, v3, v4)
	}
	d := func(v VersionSteps, i int) string { b, _ := json.Marshal(v.Steps[i].Detail); return string(b) }
	checks := []struct {
		v    VersionSteps
		i    int
		want string
	}{
		{v2, 0, `{}`}, {v2, 1, `{"rotate":90}`}, {v2, 2, `{"angle":2}`}, {v2, 3, `{"added":1,"removed":0}`},
		{v2, 4, `{"level":"medium"}`}, {v3, 0, `{"added":0,"removed":1}`}, {v3, 1, `{"mode":"cut"}`},
		{v3, 2, `{"level":"large"}`}, {v5, 0, `{}`}, {v5, 1, `{"angle":1.5}`}, {v5, 2, `{"rotate":90}`},
	}
	for _, c := range checks {
		if got := d(c.v, c.i); got != c.want {
			t.Errorf("v%d 第 %d 步的 detail：%s，应为 %s", c.v.VersionNo, c.i+1, got, c.want)
		}
	}
	// v5 转了方向，擦除框换到 rotate 0 的坐标系比：不是原来那个（一个加、一个去掉）。只转方向、框跟着转的不算变。
	turned := historyPage(t)[:2]
	var eo map[string]any
	_ = json.Unmarshal(turned[1].EditOps, &eo)
	eo["settings"] = map[string]any{"rotate": 270, "erase": []any{map[string]any{"x": 200, "y": 100, "w": 40, "h": 50}}}
	eo["steps"] = []any{map[string]any{"type": "rotate", "status": "applied"}}
	turned[1].EditOps, _ = json.Marshal(eo)
	base := map[string]any{"erase": []any{map[string]any{"x": 850, "y": 200, "w": 50, "h": 40}}} // 转 270° 之前
	turned = append(turned[:1], Version{SnapshotID: "s0", VersionNo: 0, Type: SnapshotEdit, Base: "s1", Parent: "s1",
		EditOps: mustJSON(map[string]any{"settings": base})}, turned[1])
	turned[2].Parent = "s0"
	h, err = History(turned)
	if err != nil {
		t.Fatal(err)
	}
	if got := stepLines(h.Versions[2].Steps); !slices.Equal(got, []string{"rotate/applied/added"}) {
		t.Fatalf("只转方向、框跟着转：%v", got)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// 对比：对齐的换算、中间几版、位置画到两边（框、斜的框、裁剪留下的、网格；去掉的；不是同一张原图的一边是空的）。
func TestCompare(t *testing.T) {
	page := historyPage(t)
	if _, err := Compare(page, "s1", "nope"); !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("不是这一页的版本：%v", err)
	}
	c, err := Compare(page, "s1", "s2")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Aligned || c.Transform == nil || c.Approximate || math.Abs(*c.Rotation-92) > 1e-9 || len(c.Versions) != 1 ||
		c.Left.Width != 1000 || c.Right.Width != 1400 {
		t.Fatalf("v1 → v2：%+v，转角 %v", c, *c.Rotation)
	}
	erase := c.Versions[0].Steps[3]
	if erase.Marks == nil || len(erase.Marks.Right) != 1 || len(erase.Marks.Left) != 1 {
		t.Fatalf("擦除框：%+v", erase.Marks)
	}
	if r := erase.Marks.Right[0]; r.Shape != ShapeBox || r.Removed || r.Points[0] != [2]float64{100, 200} ||
		r.Points[1] != [2]float64{150, 240} {
		t.Fatalf("擦除框画在 v2 上：%+v", r)
	}
	if l := erase.Marks.Left[0]; l.Shape != ShapePolygon || len(l.Points) != 4 {
		t.Fatalf("擦除框画在 v1 上（转过、纠斜过，是斜的）：%+v", l)
	}
	// 斜的框按两版的换算：v2 上的角换到 v1 上 = align(v2 → v1)。
	lg, rg := c.Geometries()
	back := align(rg, lg).Apply(imageedit.Point{X: 100, Y: 200})
	if p := c.Versions[0].Steps[3].Marks.Left[0].Points[0]; math.Abs(p[0]-back.X) > 0.01 || math.Abs(p[1]-back.Y) > 0.01 {
		t.Fatalf("斜的框的角：%v，换算给 %+v", p, back)
	}
	for _, s := range c.Versions[0].Steps {
		if s.Type != imageops.TypeErase && s.Type != imageops.TypeHoles && (len(s.Marks.Left) > 0 || len(s.Marks.Right) > 0) {
			t.Fatalf("%s 不应有位置：%+v", s.Type, s.Marks)
		}
	}

	// v2 → v3：裁掉（左边画留下的部分，右边整张都留下的不给），去掉的装订孔框两边都画（removed）。
	c, err = Compare(page, "s2", "s3")
	if err != nil {
		t.Fatal(err)
	}
	holes, crop := c.Versions[0].Steps[0], c.Versions[0].Steps[1]
	if len(holes.Marks.Left) != 1 || !holes.Marks.Left[0].Removed || holes.Marks.Left[0].Points[0] != [2]float64{20, 30} ||
		len(holes.Marks.Right) != 0 {
		// v3 裁掉了 (50, 60) 以外：框 (20, 30) 在右边的图外
		t.Fatalf("去掉的装订孔框：%+v", holes.Marks)
	}
	if len(crop.Marks.Left) != 1 || crop.Marks.Left[0].Shape != ShapeKeep || len(crop.Marks.Left[0].Points) != 4 ||
		crop.Marks.Left[0].Points[0] != [2]float64{50, 60} || len(crop.Marks.Right) != 0 {
		t.Fatalf("裁剪留下的部分：%+v", crop.Marks)
	}

	// 左边比右边新：中间的版本照样按版本号；不是同一张原图（重扫）：不对齐，位置只画在能换过去的一边。
	c, err = Compare(page, "s6", "s2")
	if err != nil {
		t.Fatal(err)
	}
	if c.Aligned || c.Transform != nil || c.Rotation != nil || len(c.Versions) != 4 || c.Versions[0].VersionNo != 3 {
		t.Fatalf("v6 和 v2：%+v", c)
	}
	if m := c.Versions[0].Steps[1].Marks; len(m.Left) != 0 || len(m.Right) != 1 {
		t.Fatalf("重扫的一边是空的：%+v", m)
	}
	if c, _ = Compare(page, "s2", "s2"); len(c.Versions) != 0 || !c.Aligned {
		t.Fatalf("两个一样：%+v", c)
	}

	// 展平：网格在右边（展平过的）是均匀的，在左边是弯的（按网格挪回去）；approximate。
	c, err = Compare(page, "s1", "s7")
	if err != nil {
		t.Fatal(err)
	}
	g := c.Versions[len(c.Versions)-1].Steps[0].Marks // v7
	if !c.Approximate || len(g.Left) != 1 || len(g.Right) != 1 || g.Right[0].Shape != ShapeGrid || g.Right[0].Cols != 3 ||
		len(g.Right[0].Points) != 6 {
		t.Fatalf("网格：%+v", g)
	}
	// 右边第二行中间的点 (500, 1400) 在左边挪了 200/10000 × 1400 = 28 像素（从下面取的，左边在下面）。
	if r, l := g.Right[0].Points[4], g.Left[0].Points[4]; r != [2]float64{500, 1400} || l[0] != 500 || math.Abs(l[1]-1428) > 0.01 {
		t.Fatalf("网格的点：右 %v 左 %v", r, l)
	}
}

// 差异每处可能是哪一步：位置重叠的那一步 → 整页的那一步（cause_page）→ null；不在图上标的几步。
func TestExplain(t *testing.T) {
	page := historyPage(t)
	c, err := Compare(page, "s1", "s2")
	if err != nil {
		t.Fatal(err)
	}
	found := Changes{Regions: []Change{
		{X: 120, Y: 210, W: 20, H: 10, Kind: DiffLess},
		{X: 600, Y: 600, W: 30, H: 30, Kind: DiffLess, Faint: true},
		{X: 700, Y: 600, W: 30, H: 30, Kind: DiffMore},
	}}
	d := Explain(c, found)
	if d.More != 1 || d.Less != 2 || d.Truncated || len(d.Regions) != 3 {
		t.Fatalf("%+v", d)
	}
	if r := d.Regions[0]; r.Cause == nil || *r.Cause != (StepRef{2, imageops.TypeErase}) || r.CausePage {
		t.Fatalf("擦除框里的：%+v", r)
	}
	if r := d.Regions[1]; r.Cause == nil || *r.Cause != (StepRef{2, imageops.TypeWhiten}) || !r.CausePage || !r.Faint {
		t.Fatalf("没有位置重叠的：%+v", r)
	}
	quiet, _ := json.Marshal(d.Quiet)
	if string(quiet) != `[{"version_no":2,"type":"rotate"},{"version_no":2,"type":"deskew"},{"version_no":2,"type":"whiten"}]` {
		t.Fatalf("quiet：%s", quiet)
	}
	// 只有 v1 和展平的 v7：没有位置重叠的、也没有整页的，cause 为 null。
	c, _ = Compare([]Version{page[0], page[6]}, "s1", "s7")
	if d = Explain(c, found); d.Regions[0].Cause != nil || d.Regions[0].CausePage {
		t.Fatalf("没有记录的改动：%+v", d.Regions[0])
	}
}

// 处理记录、位置、差异的原因：areas 那一组的变化（只改了它的 page 为 false、加的和去掉的框数、位置是这些框）；整页那一项变了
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
		if got := stepLines(v.Steps); !slices.Equal(got, want[i]) {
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
	d := Explain(c, Changes{Regions: []Change{{X: 150, Y: 250, W: 10, H: 10, Kind: DiffMore},
		{X: 550, Y: 650, W: 10, H: 10, Kind: DiffLess}}})
	if r := d.Regions[0]; r.Cause == nil || *r.Cause != (StepRef{2, imageops.TypeSharpen}) || r.CausePage {
		t.Errorf("框选的框里的差异：%+v", r)
	}
	if r := d.Regions[1]; r.Cause == nil || *r.Cause != (StepRef{5, imageops.TypePhotoBoxes}) {
		t.Errorf("删掉的照片框里的差异：%+v", r)
	}
}

// 一键处理是一步：它改到的摆正、纠斜、去装订孔、去黑边、书脊阴影、纸边都算在它上面，不另推出几步；之后又记的同一种算在后面那一步。
func TestHistoryDocIsOneStep(t *testing.T) {
	st := json.RawMessage(`{"engine":"doclite-client/3","settings":{"rotate":90,"deskew":{"angle":1,"auto":true},` +
		`"erase":[{"x":10,"y":10,"w":20,"h":20,"auto":true}],"crop":{"x":5,"y":5,"w":1300,"h":900,"mode":"cut","auto":true},` +
		`"spine":true,"edge":true,"despeckle":"small"},"steps":[{"type":"doc","status":"applied"},{"type":"despeckle","status":"applied"}]}`)
	h, err := History([]Version{
		{SnapshotID: "a", VersionNo: 1, Type: SnapshotOriginal, Width: 1000, Height: 1400},
		{SnapshotID: "b", VersionNo: 2, Type: SnapshotEdit, Base: "a", Parent: "a", Width: 1300, Height: 900, EditOps: st},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range h.Versions[1].Steps {
		got = append(got, s.Type+":"+s.Change)
	}
	if !slices.Equal(got, []string{"doc:changed", "despeckle:added"}) {
		t.Fatalf("几步：%v", got)
	}
}

// 一键处理改到的几种参数从 imageops 的展开推出来，按固定的生效顺序（位置的先后照旧）。
func TestDocGroups(t *testing.T) {
	want := []string{groupRotate, groupDeskew, imageops.TypeHoles, groupCrop, imageops.TypeSpine, imageops.TypeEdge, imageops.TypeFlatten}
	if !slices.Equal(docGroups, want) {
		t.Fatalf("docGroups = %v，应为 %v", docGroups, want)
	}
}
