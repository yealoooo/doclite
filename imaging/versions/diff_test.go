package versions

import (
	"math/rand"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// diffPage 是合成的一页（灰度）：发黄、左暗右亮、带一点颗粒的纸，一行行像字的笔画（深 35）；faint 不为 0 时右下角另有一段
// 这么深的淡字。
func diffPage(w, h int, faint byte, seed int64) *raster.Raster {
	rng := rand.New(rand.NewSource(seed))
	r := raster.New(w, h, 1)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r.Pix[y*w+x] = byte(218 + 12*x/w + rng.Intn(5))
		}
	}
	box := func(x0, y0, x1, y1 int, v byte) {
		for y := max(0, y0); y < min(h, y1); y++ {
			for x := max(0, x0); x < min(w, x1); x++ {
				r.Pix[y*w+x] = v
			}
		}
	}
	glyphs := func(x0, y0, x1, y1 int, v byte) {
		cell, pitch := h/60, h/30
		for y := y0; y+cell <= y1; y += pitch {
			for x := x0; x+cell <= x1; x += cell + cell/8 { // 字距约 0.5 mm、行距约 3 mm（同真实的正文）
				for k := 0; k < 2+rng.Intn(2); k++ {
					yy := y + rng.Intn(cell-3)
					box(x+rng.Intn(3), yy, x+cell-rng.Intn(3), yy+3, v)
				}
				for k := 0; k < 2; k++ {
					xx := x + 2 + rng.Intn(cell-5)
					box(xx, y+rng.Intn(3), xx+3, y+cell-rng.Intn(3), v)
				}
			}
		}
	}
	glyphs(w/10, h/12, w*9/10, h*2/3, 35)
	if faint != 0 {
		glyphs(w/2, h*3/4, w*9/10, h*9/10, faint)
	}
	return r
}

// diffRun 从 page（info 是它的文件头）按 ls、rs 生成两版，按 [DiffScale] 缩小后比。
func diffRun(t *testing.T, page *raster.Raster, info imagehdr.Info, ls, rs imageedit.Settings) Changes {
	t.Helper()
	env := imageedit.NewEnv(imageedit.EnvConfig{Memory: membudget.New(1 << 30)})
	render := func(st imageedit.Settings) (*raster.Raster, *imageedit.Geometry) {
		out, _, err := env.Render(page, st, info, false)
		if err != nil {
			t.Fatal(err)
		}
		if out.Ch == 3 { // 比差异用灰度（同客户端按灰度读）
			g := raster.New(out.W, out.H, 1)
			for i := range g.Pix {
				g.Pix[i] = raster.Luma(out.Pix[3*i], out.Pix[3*i+1], out.Pix[3*i+2])
			}
			out = g
		}
		return out, imageedit.NewGeometry(st, info.Width, info.Height)
	}
	lr, lg := render(ls)
	rr, rg := render(rs)
	scale := DiffScale(lr.W, lr.H, rr.W, rr.H)
	side := func(r *raster.Raster, g *imageedit.Geometry) DiffSide {
		tw, th := DiffSize(r.W, r.H, scale)
		return DiffSide{DiffImage: ScaleForDiff(r, tw, th), Geo: g}
	}
	return Diff(side(lr, lg), side(rr, rg), info.DPI)
}

func pageInfo(w, h, dpi int) imagehdr.Info {
	return imagehdr.Info{Width: w, Height: h, DPI: dpi, ColorMode: imagehdr.ColorGray}
}

// 一样的两版没有差异；整页去底色不会整页都是差异；纠斜加裁剪、展平过的两版也对得上（不出差异）。
func TestDiffAligned(t *testing.T) {
	const w, h, dpi = 1240, 1754, 150
	page, info := diffPage(w, h, 0, 1), pageInfo(w, h, dpi)
	grid := &imageedit.Dewarp{Cols: 4, Rows: 3, DY: []int{60, 0, -40, 30, 90, 20, -30, 0, 40, -50, 0, 35}}
	cases := []struct {
		name   string
		ls, rs imageedit.Settings
	}{
		{"一样", imageedit.Settings{}, imageedit.Settings{}},
		{"去底色", imageedit.Settings{}, imageedit.Settings{Whiten: testkit.Ptr("medium")}},
		{"纠斜加裁剪", imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 2.5}, Crop: &imageedit.Crop{X: 60, Y: 80, W: 1100, H: 1500, Mode: imageedit.CropCut}},
			imageedit.Settings{Rotate: 90, Deskew: &imageedit.Deskew{Angle: -1.3}, Crop: &imageedit.Crop{X: 100, Y: 40, W: 1500, H: 1100, Mode: imageedit.CropCut},
				Whiten: testkit.Ptr("small")}},
		{"展平", imageedit.Settings{}, imageedit.Settings{Dewarp: grid}},
		{"展平加纠斜", imageedit.Settings{Rotate: 180, Deskew: &imageedit.Deskew{Angle: 1.5}}, imageedit.Settings{Deskew: &imageedit.Deskew{Angle: -2}, Dewarp: grid,
			Crop: &imageedit.Crop{X: 30, Y: 30, W: 1150, H: 1650, Mode: imageedit.CropFill}}},
	}
	for _, c := range cases {
		res := diffRun(t, page, info, c.ls, c.rs)
		if len(res.Regions) > 0 {
			t.Errorf("%s：应当没有差异，有 %d 处，第一处 %+v", c.name, len(res.Regions), res.Regions[0])
		}
	}
}

// 擦掉一块 → 那里"少了"（右边那版的坐标，每行字一处），不是淡字迹；淡字被拉白 → "少了"、faint。
func TestDiffChanges(t *testing.T) {
	const w, h, dpi = 1240, 1754, 150
	info := pageInfo(w, h, dpi)
	page := diffPage(w, h, 0, 2)
	erase := imageedit.EraseBox{X: 300, Y: 400, W: 260, H: 180}
	rs := imageedit.Settings{Rotate: 90, Erase: []imageedit.EraseBox{{X: h - erase.Y - erase.H, Y: erase.X, W: erase.H, H: erase.W}}}
	res := diffRun(t, page, info, imageedit.Settings{}, rs)
	// 字距在 1 mm 以内的并成一处，行距大于 1 mm：框里每行一处。
	e := rs.Erase[0]
	x0, y0, x1, y1 := w, h, 0, 0
	for _, r := range res.Regions {
		if r.Kind != DiffLess || r.Faint || r.X < e.X-3 || r.Y < e.Y-3 || r.X+r.W > e.X+e.W+3 || r.Y+r.H > e.Y+e.H+3 {
			t.Fatalf("擦除：%+v 不在擦除框 %+v 里", r, e)
		}
		x0, y0, x1, y1 = min(x0, r.X), min(y0, r.Y), max(x1, r.X+r.W), max(y1, r.Y+r.H)
	}
	if n := len(res.Regions); n < 2 || n > 8 || x1-x0 < e.W*2/3 || y1-y0 < e.H*2/3 {
		t.Fatalf("擦除：%d 处，合起来 (%d, %d)–(%d, %d)，擦除框 %+v", n, x0, y0, x1, y1, e)
	}

	// 淡字（纸色的约 74%）开背景白化大档后没了：右下角少了几处，都是淡字迹；上面的深字没有差异。按自动黑白比，比纸色的约 75%
	// 还淡的笔画两边都不算墨（被拉白了也比不出来），约 70%～75% 的大档背景白化会拉白、比得出来。
	page = diffPage(w, h, 166, 3)
	res = diffRun(t, page, info, imageedit.Settings{}, imageedit.Settings{Whiten: testkit.Ptr("large")})
	if len(res.Regions) == 0 {
		t.Fatal("淡字被拉白：应当有少了的")
	}
	for _, r := range res.Regions {
		if r.Kind != DiffLess || !r.Faint || r.Y < h*3/4-10 {
			t.Fatalf("淡字被拉白：%+v", r)
		}
	}
}

// 左边就看得见、自动黑白不算墨的淡字（纸色的约 80%）被加深（亮度调低、手动阈值的黑白，同锐化、文字增强把浅灰的细线变黑）不是多出来的
// 东西：没有"多了"（不要求左边是白纸时这两种各报 6 处）。
func TestDiffDarkened(t *testing.T) {
	const w, h, dpi = 1240, 1754, 150
	page := diffPage(w, h, 182, 5)
	for _, st := range []imageedit.Settings{{Adjust: &imageedit.Adjust{Brightness: -60}}, {Binarize: &imageedit.Binarize{Threshold: 200}}} {
		res := diffRun(t, page, pageInfo(w, h, dpi), imageedit.Settings{}, st)
		for _, r := range res.Regions {
			if r.Kind == DiffMore {
				t.Fatalf("淡字加深了不算多了：%+v（共 %d 处）", r, len(res.Regions))
			}
		}
	}
}

// A4 300 dpi 彩色（缩到约 400 万像素再比）：左边纠斜、裁掉，右边转 270°、另一个角度、去底色、裁掉、擦掉一块——只有擦掉的那块。
func TestDiffLarge(t *testing.T) {
	const w, h, dpi = 2480, 3508, 300
	gray := diffPage(w, h, 0, 4)
	page := raster.New(w, h, 3)
	for i, v := range gray.Pix { // 发黄的纸
		page.Pix[3*i], page.Pix[3*i+1], page.Pix[3*i+2] = v, byte(max(0, int(v)-6)), byte(max(0, int(v)-24))
	}
	info := imagehdr.Info{Width: w, Height: h, DPI: dpi, ColorMode: imagehdr.ColorColor}
	ls := imageedit.Settings{Deskew: &imageedit.Deskew{Angle: 1.8}, Crop: &imageedit.Crop{X: 80, Y: 120, W: 2300, H: 3250, Mode: imageedit.CropCut}}
	// 右边转 270°（3508×2480），擦除框在转过之后的坐标上：原图的 (600, 800) 起 500×300 的一块。
	rs := imageedit.Settings{Rotate: 270, Deskew: &imageedit.Deskew{Angle: -0.7}, Whiten: testkit.Ptr("medium"),
		Erase: []imageedit.EraseBox{{X: 800, Y: w - 600 - 500, W: 300, H: 500}}, Crop: &imageedit.Crop{X: 60, Y: 50, W: 3350, H: 2350, Mode: imageedit.CropCut}}
	start := time.Now()
	res := diffRun(t, page, info, ls, rs)
	t.Logf("生成两版、缩小、比：%v，%d 处", time.Since(start), len(res.Regions))
	e := rs.Erase[0]
	ex, ey := e.X-rs.Crop.X, e.Y-rs.Crop.Y // 裁掉之后的坐标
	if len(res.Regions) == 0 {
		t.Fatal("应当有擦掉的那块")
	}
	for _, r := range res.Regions {
		if r.Kind != DiffLess || r.Faint || r.X < ex-6 || r.Y < ey-6 || r.X+r.W > ex+e.W+6 || r.Y+r.H > ey+e.H+6 {
			t.Fatalf("%+v 不在擦除框（裁掉之后 %d, %d, %d×%d）里", r, ex, ey, e.W, e.H)
		}
	}
}
