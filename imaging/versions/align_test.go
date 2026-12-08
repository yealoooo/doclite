package versions

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"doclite/imaging/imageedit"
)

// cloneDewarp 复制一份网格（nil 还是 nil）。
func cloneDewarp(d *imageedit.Dewarp) *imageedit.Dewarp {
	if d == nil {
		return nil
	}
	c := *d
	c.DY = slices.Clone(d.DY)
	return &c
}

// alignCases 是对齐测试用的几种参数（原图 900×1300）：转角 0/90/180/270、纠斜、展平、裁掉（cut、fill）的组合。
func alignCases() []imageedit.Settings {
	grid := &imageedit.Dewarp{Cols: 4, Rows: 3, DY: []int{120, 0, -90, 60, 200, 40, -60, 0, 90, -120, 0, 75}}
	var out []imageedit.Settings
	for _, rot := range []int{0, 90, 180, 270} {
		for _, angle := range []float64{0, 3.7, -11.2} {
			for _, dw := range []*imageedit.Dewarp{nil, grid} {
				for _, crop := range []*imageedit.Crop{nil, {X: 40, Y: 70, W: 700, H: 800, Mode: imageedit.CropCut}, {X: 10, Y: 30, W: 600, H: 500, Mode: imageedit.CropFill}} {
					st := imageedit.Settings{Rotate: rot, Dewarp: cloneDewarp(dw), Crop: crop}
					if angle != 0 {
						st.Deskew = &imageedit.Deskew{Angle: angle}
					}
					out = append(out, st)
				}
			}
		}
	}
	return out
}

// 换算往返：左边那版的点换到原图、再到右边那版、再换回来，误差 ≤ 1 像素（实际是浮点误差）；没展平时 align 和逐点换算一致。
func TestAlignMatchesPointMapping(t *testing.T) {
	const w, h = 900, 1300
	cases := alignCases()
	rng := rand.New(rand.NewSource(7))
	pairs := 0
	for i, ls := range cases {
		rs := cases[(i*7+3)%len(cases)]
		L, R := imageedit.NewGeometry(ls, w, h), imageedit.NewGeometry(rs, w, h)
		lw, lh := L.Size()
		tr := align(L, R)
		n := 0
		for k := 0; k < 400; k++ {
			o := imageedit.Point{X: rng.Float64() * float64(lw), Y: rng.Float64() * float64(lh)}
			p, ok := L.ToOriginal(o)
			if !ok {
				continue
			}
			q, ok := R.FromOriginal(p)
			if !ok {
				continue
			}
			n++
			p2, _ := R.ToOriginal(q)
			back, _ := L.FromOriginal(p2)
			if d := math.Hypot(back.X-o.X, back.Y-o.Y); d > 1 {
				t.Fatalf("%d：%+v → %+v 往返差 %.3f 像素（%+v → %+v）", i, o, q, d, ls, rs)
			}
			if !L.Dewarped() && !R.Dewarped() {
				if a := tr.Apply(o); math.Hypot(a.X-q.X, a.Y-q.Y) > 1e-6 {
					t.Fatalf("%d：align 给 %+v，逐点换算是 %+v", i, a, q)
				}
			}
		}
		if n > 0 {
			pairs++ // 两版的 fill 框可能框的是原图上不重叠的两块
		}
		want := float64(rs.Rotate-ls.Rotate) + rs.Deskew.Degrees() - ls.Deskew.Degrees()
		want = math.Mod(want+540, 360) - 180
		if got := tr.Rotation(); math.Abs(got-want) > 1e-6 && math.Abs(math.Abs(got-want)-360) > 1e-6 {
			t.Fatalf("%d：转角 %v，应为 %v", i, got, want)
		}
	}
	if pairs < len(cases)*3/4 {
		t.Fatalf("有重叠的只有 %d 对（共 %d 对）", pairs, len(cases))
	}
}
