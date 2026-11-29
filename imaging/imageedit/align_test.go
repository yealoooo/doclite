package imageedit

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// alignCases 是对齐测试用的几种参数（原图 900×1300）：转角 0/90/180/270、纠斜、展平、裁掉（cut、fill）的组合。
func alignCases() []Settings {
	grid := &Dewarp{Cols: 4, Rows: 3, DY: []int{120, 0, -90, 60, 200, 40, -60, 0, 90, -120, 0, 75}}
	var out []Settings
	for _, rot := range []int{0, 90, 180, 270} {
		for _, angle := range []float64{0, 3.7, -11.2} {
			for _, dw := range []*Dewarp{nil, grid} {
				for _, crop := range []*Crop{nil, {X: 40, Y: 70, W: 700, H: 800, Mode: CropCut}, {X: 10, Y: 30, W: 600, H: 500, Mode: CropFill}} {
					st := Settings{Rotate: rot, Dewarp: dw.clone(), Crop: crop}
					if angle != 0 {
						st.Deskew = &Deskew{Angle: angle}
					}
					out = append(out, st)
				}
			}
		}
	}
	return out
}

// 换算往返：左边那版的点换到原图、再到右边那版、再换回来，误差 ≤ 1 像素（实际是浮点误差）；没展平时 Align 和逐点换算一致。
func TestAlignRoundTrip(t *testing.T) {
	const w, h = 900, 1300
	cases := alignCases()
	rng := rand.New(rand.NewSource(7))
	pairs := 0
	for i, ls := range cases {
		rs := cases[(i*7+3)%len(cases)]
		L, R := NewGeometry(ls, w, h), NewGeometry(rs, w, h)
		lw, lh := L.Size()
		tr := Align(L, R)
		n := 0
		for k := 0; k < 400; k++ {
			o := Point{rng.Float64() * float64(lw), rng.Float64() * float64(lh)}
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
					t.Fatalf("%d：Align 给 %+v，逐点换算是 %+v", i, a, q)
				}
			}
		}
		if n > 0 {
			pairs++ // 两版的 fill 框可能框的是原图上不重叠的两块
		}
		want := float64(rs.Rotate-ls.Rotate) + deskewAngle(rs.Deskew) - deskewAngle(ls.Deskew)
		want = math.Mod(want+540, 360) - 180
		if got := tr.Rotation(); math.Abs(got-want) > 1e-6 && math.Abs(math.Abs(got-want)-360) > 1e-6 {
			t.Fatalf("%d：转角 %v，应为 %v", i, got, want)
		}
	}
	if pairs < len(cases)*3/4 {
		t.Fatalf("有重叠的只有 %d 对（共 %d 对）", pairs, len(cases))
	}
}

// 和引擎生成的图对得上：原图上一个小黑点，按参数生成后找它的位置，和 FromOriginal 算的差不到 1 像素。
func TestAlignMatchesRender(t *testing.T) {
	const w, h = 300, 420
	env := NewEnv(EnvConfig{Memory: membudget.New(1 << 30)})
	info := imagehdr.Info{Width: w, Height: h, ColorMode: imagehdr.ColorGray}
	dots := []Point{{60.5, 80.5}, {230.5, 150.5}, {150.5, 330.5}, {40.5, 380.5}}
	grid := &Dewarp{Cols: 3, Rows: 3, DY: []int{150, 0, -150, 300, 100, 0, 0, -200, 150}}
	cases := []Settings{
		{Rotate: 90},
		{Rotate: 270, Deskew: &Deskew{Angle: 6}},
		{Rotate: 180, Deskew: &Deskew{Angle: -9.5}, Crop: &Crop{X: 20, Y: 15, W: 250, H: 380, Mode: CropCut}},
		{Dewarp: grid},
		{Rotate: 90, Deskew: &Deskew{Angle: 4}, Dewarp: grid, Crop: &Crop{X: 30, Y: 10, W: 350, H: 260, Mode: CropCut}},
	}
	for ci, st := range cases {
		g := NewGeometry(st, w, h)
		for _, dot := range dots {
			src := newRaster(w, h, 1)
			for i := range src.Pix {
				src.Pix[i] = 255
			}
			for y := int(dot.Y) - 1; y <= int(dot.Y)+1; y++ {
				for x := int(dot.X) - 1; x <= int(dot.X)+1; x++ {
					src.Pix[y*w+x] = 0
				}
			}
			out, _, err := env.Render(src, st, info, false)
			if err != nil {
				t.Fatal(err)
			}
			if ow, oh := g.Size(); out.W != ow || out.H != oh {
				t.Fatalf("%d：尺寸 %d×%d，Geometry 说 %d×%d", ci, out.W, out.H, ow, oh)
			}
			var sx, sy, sw float64
			for y := 0; y < out.H; y++ {
				for x := 0; x < out.W; x++ {
					if a := 255 - float64(out.Pix[y*out.W+x]); a > 0 {
						sx, sy, sw = sx+a*(float64(x)+0.5), sy+a*(float64(y)+0.5), sw+a
					}
				}
			}
			want, ok := g.FromOriginal(dot)
			if !ok || sw == 0 {
				t.Fatalf("%d：点 %+v 不在生成的图里（ok %v）", ci, dot, ok)
			}
			got := Point{sx / sw, sy / sw}
			if d := math.Hypot(got.X-want.X, got.Y-want.Y); d > 1 {
				t.Errorf("%d：点 %+v 生成后在 %s，FromOriginal 算的是 %s（差 %.2f）", ci, dot, fmtPt(got), fmtPt(want), d)
			}
		}
	}
}

func fmtPt(p Point) string { return fmt.Sprintf("(%.2f, %.2f)", p.X, p.Y) }
