package imageedit

import (
	"fmt"
	"math"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// 和引擎生成的图对得上：原图上一个小黑点，按参数生成后找它的位置，和 FromOriginal 算的差不到 1 像素。
func TestGeometryMatchesRender(t *testing.T) {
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
			src := raster.New(w, h, 1)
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
