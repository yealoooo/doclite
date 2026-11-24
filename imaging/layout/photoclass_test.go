package layout

import (
	"math"
	"math/rand/v2"
	"testing"

	"doclite/imaging/imageedit"
)

// 合成的页（长边 2400，同服务端的预览）：白纸上的连续调照片、带网点的灰底证件照、整张图纸（白边里的黄纸上画细线）、斜线
// 填充的方块、带网点的柱状图、灰底的折线图。照片要认出来、框盖住整张照片；别的都不算照片。

type synRGB [3]byte

func synPage(w, h int, c synRGB) *imageedit.Raster {
	r := &imageedit.Raster{W: w, H: h, Ch: 3, Pix: make([]byte, w*h*3)}
	for i := 0; i < len(r.Pix); i += 3 {
		copy(r.Pix[i:i+3], c[:])
	}
	return r
}

func synSet(r *imageedit.Raster, x, y int, c synRGB) {
	if x >= 0 && y >= 0 && x < r.W && y < r.H {
		copy(r.Pix[(y*r.W+x)*3:], c[:])
	}
}

func synFill(r *imageedit.Raster, x0, y0, x1, y1 int, c func(x, y int) synRGB) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			synSet(r, x, y, c(x, y))
		}
	}
}

func synSolid(c synRGB) func(x, y int) synRGB { return func(int, int) synRGB { return c } }

func synLerp(a, b synRGB, t float64) synRGB {
	var c synRGB
	for k := range c {
		c[k] = byte(math.Round(float64(a[k]) + (float64(b[k])-float64(a[k]))*t))
	}
	return c
}

// synInEllipse：(x, y) 在中心 (cx, cy)、半轴 rx、ry 的椭圆里。
func synInEllipse(x, y, cx, cy, rx, ry int) bool {
	dx, dy := float64(x-cx)/float64(rx), float64(y-cy)/float64(ry)
	return dx*dx+dy*dy <= 1
}

// synLine 画一条 w 像素粗的直线。
func synLine(r *imageedit.Raster, x0, y0, x1, y1, w int, c synRGB) {
	n := max(synAbs(x1-x0), synAbs(y1-y0))
	for k := 0; k <= n; k++ {
		x, y := x0+(x1-x0)*k/max(n, 1), y0+(y1-y0)*k/max(n, 1)
		synFill(r, x, y, x+w, y+w, synSolid(c))
	}
}

func synAbs(v int) int { return max(v, -v) }

// synText 在框的上下画几行"字"（短的深色横竖笔画），像成绩单上照片四周的字和表格线。
func synText(r *imageedit.Raster, x0, y0, x1, y1 int) {
	ink := synRGB{40, 40, 40}
	for _, y := range []int{y0 - 60, y0 - 30, y1 + 30, y1 + 60} {
		for x := x0 - 200; x < x1+100; x += 24 {
			synLine(r, x, y, x+14, y, 2, ink)
			synLine(r, x+6, y-8, x+6, y+8, 2, ink)
		}
	}
	synLine(r, x0-220, y1+12, x1+120, y1+12, 2, ink) // 表格线
}

// synPhotoPage：白纸上一张 300×400 的彩色照片（天空到地面的渐变、几个深浅不一的圆、噪点）。
func synPhotoPage() (*imageedit.Raster, [4]int) {
	r := synPage(1700, 2400, synRGB{250, 249, 245})
	rnd := rand.New(rand.NewPCG(1, 2))
	px0, py0, px1, py1 := 1150, 300, 1450, 700
	synFill(r, px0, py0, px1, py1, func(x, y int) synRGB {
		c := synLerp(synRGB{120, 160, 210}, synRGB{110, 85, 60}, float64(y-py0)/float64(py1-py0))
		switch {
		case synInEllipse(x, y, 1220, 380, 30, 30):
			c = synRGB{235, 225, 180}
		case synInEllipse(x, y, 1330, 560, 80, 60):
			c = synRGB{50, 55, 45}
		case synInEllipse(x, y, 1250, 620, 60, 40):
			c = synRGB{150, 130, 100}
		}
		d := rnd.IntN(17) - 8
		for k := range c {
			c[k] = byte(min(max(int(c[k])+d, 0), 255))
		}
		return c
	})
	synText(r, px0, py0, px1, py1)
	return r, [4]int{px0, py0, px1, py1}
}

// synIDPhotoPage：成绩单式的白纸上一张 240×320 的灰底证件照：网点（隔一个像素深浅交替）印的灰底（上浅下深）、深色头发、
// 中间亮四周暗的脸、深色衣服。
func synIDPhotoPage() (*imageedit.Raster, [4]int) {
	r := synPage(1700, 2400, synRGB{253, 253, 253})
	px0, py0, px1, py1 := 1250, 250, 1490, 570
	synFill(r, px0, py0, px1, py1, func(x, y int) synRGB {
		v := 170 + 30*(y-py0)/(py1-py0)
		switch {
		case synInEllipse(x, y, 1370, 360, 70, 85):
			d := math.Hypot(float64(x-1370)/70, float64(y-360)/85)
			v = 215 - int(70*d) // 脸
		case synInEllipse(x, y, 1370, 320, 80, 70):
			v = 50 + (y-250)/8 // 头发
		case y > 480 && synAbs(x-1370) < 100+(y-480):
			v = 75 // 衣服
		}
		if (x+y)%2 == 0 {
			v += 25
		} else {
			v -= 25
		}
		b := byte(min(max(v, 0), 255))
		return synRGB{b, b, b}
	})
	synText(r, px0, py0, px1, py1)
	return r, [4]int{px0, py0, px1, py1}
}

// synDrawingPage：扫描仪的白底上一整张发黄的图纸（A3 横放），上面是 1 像素的网格线、斜线、圆和图框。
func synDrawingPage() (*imageedit.Raster, [4]int) {
	r := synPage(2400, 1700, synRGB{254, 254, 254})
	sx0, sy0, sx1, sy1 := 50, 60, 2340, 1640
	ink := synRGB{70, 65, 60}
	synFill(r, sx0, sy0, sx1, sy1, func(x, y int) synRGB {
		if (x-sx0)%60 == 0 || (y-sy0)%60 == 0 || synInEllipse(x, y, 1200, 800, 300, 300) && !synInEllipse(x, y, 1200, 800, 298, 298) {
			return ink
		}
		return synRGB{222, 212, 182}
	})
	for k := 0; k < 12; k++ {
		synLine(r, sx0+k*180, sy0, sx0+k*180+400, sy1-1, 2, ink)
	}
	synLine(r, sx0+20, sy0+20, sx1-20, sy0+20, 3, ink)
	synLine(r, sx0+20, sy1-20, sx1-20, sy1-20, 3, ink)
	return r, [4]int{sx0, sy0, sx1, sy1}
}

// synHatchPage：白纸上一个粗黑边框、里面 45° 斜线填充的方块（图纸里的材料图例）。
func synHatchPage() (*imageedit.Raster, [4]int) {
	r := synPage(2400, 1700, synRGB{221, 212, 186})
	bx0, by0, bx1, by1 := 1000, 500, 1300, 800
	ink := synRGB{50, 45, 40}
	synFill(r, bx0, by0, bx1, by1, func(x, y int) synRGB {
		if x-bx0 < 4 || bx1-x <= 4 || y-by0 < 4 || by1-y <= 4 || (x+y)%9 < 2 {
			return ink
		}
		return synRGB{221, 212, 186}
	})
	return r, [4]int{bx0, by0, bx1, by1}
}

// synBarChartPage：白纸上带网点的柱状图：坐标轴、刻度字、两根网点填充（4 像素一格的方点，深 60%）的高柱子。
func synBarChartPage() (*imageedit.Raster, [4]int) {
	r := synPage(1700, 2400, synRGB{252, 252, 252})
	cx0, cy0, cx1, cy1 := 600, 900, 900, 1300
	ink := synRGB{45, 45, 45}
	dots := func(x, y int) synRGB {
		if x%4 < 3 && y%4 < 3 {
			return ink
		}
		return synRGB{252, 252, 252}
	}
	synLine(r, cx0+40, cy0+10, cx0+40, cy1-40, 2, ink)
	synLine(r, cx0+40, cy1-40, cx1-10, cy1-40, 2, ink)
	for y := cy0 + 30; y < cy1-40; y += 40 {
		synLine(r, cx0+5, y, cx0+25, y, 2, ink)
		synLine(r, cx0+35, y, cx0+40, y, 2, ink)
	}
	synFill(r, cx0+70, cy0+120, cx0+150, cy1-40, dots)
	synFill(r, cx0+190, cy0+40, cx0+270, cy1-40, dots)
	synLine(r, cx0+90, cy1-25, cx0+130, cy1-25, 2, ink)
	synLine(r, cx0+210, cy1-25, cx0+250, cy1-25, 2, ink)
	return r, [4]int{cx0, cy0, cx1, cy1}
}

// synPlotPage：白纸上一个复印成灰的作图区（平的灰底）里一条折线、四周坐标字（真实件上复印成灰的折线图一类）。
func synPlotPage() (*imageedit.Raster, [4]int) {
	r := synPage(2400, 1700, synRGB{250, 250, 250})
	px0, py0, px1, py1 := 400, 300, 1900, 1200
	rnd := rand.New(rand.NewPCG(3, 4))
	synFill(r, px0, py0, px1, py1, func(x, y int) synRGB {
		v := byte(210 + rnd.IntN(9) - 4)
		return synRGB{v, v, v}
	})
	ink := synRGB{40, 40, 40}
	synLine(r, px0+50, py1-100, px0+500, py0+250, 2, ink)
	synLine(r, px0+500, py0+250, px1-50, py0+180, 2, ink)
	for x := px0; x < px1; x += 150 {
		synLine(r, x, py1+20, x+30, py1+20, 2, ink)
	}
	return r, [4]int{px0 - 60, py0 - 40, px1 + 40, py1 + 50}
}

func synGray(r *imageedit.Raster) *imageedit.Raster {
	g := &imageedit.Raster{W: r.W, H: r.H, Ch: 1, Pix: make([]byte, r.W*r.H)}
	for i := range g.Pix {
		p := r.Pix[3*i:]
		g.Pix[i] = byte((299*int(p[0]) + 587*int(p[1]) + 114*int(p[2]) + 500) / 1000)
	}
	return g
}

func synRegion(b [4]int, dx0, dy0, dx1, dy1 int) Region {
	return Region{Label: "image", Score: 0.9, X0: float64(b[0] + dx0), Y0: float64(b[1] + dy0), X1: float64(b[2] + dx1), Y1: float64(b[3] + dy1)}
}

func TestPhotoBox(t *testing.T) {
	photo, pb := synPhotoPage()
	id, ib := synIDPhotoPage()
	drawing, db := synDrawingPage()
	hatch, hb := synHatchPage()
	chart, cb := synBarChartPage()
	plot, plb := synPlotPage()
	cases := []struct {
		name  string
		img   *imageedit.Raster
		r     Region
		photo [4]int // 是照片时照片的范围（框要盖住它）；不是照片时为空
	}{
		// 模型的框左边、上边少框了一截，照片框要放出去。
		{"连续调照片", photo, synRegion(pb, 12, 10, 0, 0), pb},
		{"连续调照片（灰度）", synGray(photo), synRegion(pb, 12, 10, 0, 0), pb},
		{"灰底证件照", id, synRegion(ib, -3, 2, 3, -2), ib},
		{"灰底证件照（灰度）", synGray(id), synRegion(ib, -3, 2, 3, -2), ib},
		{"整张图纸", drawing, synRegion(db, 0, 0, 0, 0), [4]int{}},
		{"斜线填充的方块", hatch, synRegion(hb, -2, -2, 2, 2), [4]int{}},
		{"网点柱状图", chart, synRegion(cb, 0, 0, 0, 0), [4]int{}},
		{"灰底折线图", plot, synRegion(plb, 0, 0, 0, 0), [4]int{}},
	}
	for _, c := range cases {
		x0, y0, x1, y1, ok := photoBox(c.img, c.r)
		want := c.photo != [4]int{}
		if ok != want {
			t.Errorf("%s：是照片 = %v，应为 %v", c.name, ok, want)
			continue
		}
		if !ok {
			continue
		}
		p := c.photo
		if x0 > float64(p[0]) || y0 > float64(p[1]) || x1 < float64(p[2]) || y1 < float64(p[3]) {
			t.Errorf("%s：照片框 (%g,%g)-(%g,%g) 没盖住照片 %v", c.name, x0, y0, x1, y1, p)
		}
		// 不放得太宽：每边最多多出 3 格（24 像素）。
		if x0 < float64(p[0]-24) || y0 < float64(p[1]-24) || x1 > float64(p[2]+24) || y1 > float64(p[3]+24) {
			t.Errorf("%s：照片框 (%g,%g)-(%g,%g) 比照片 %v 大得多", c.name, x0, y0, x1, y1, p)
		}
		if x0 < 0 || y0 < 0 || x1 > float64(c.img.W) || y1 > float64(c.img.H) {
			t.Errorf("%s：照片框出了图", c.name)
		}
	}
}

// 不是 image 类、分数不够、框太小、贴着图边的照片（框外几乎没有纸）、空图：不当照片，不出错；同样的输入结果一样。
func TestPhotoBoxEdges(t *testing.T) {
	photo, pb := synPhotoPage()
	r := synRegion(pb, 0, 0, 0, 0)
	for _, label := range []string{"chart", "header_image", "text", "seal"} {
		rr := r
		rr.Label = label
		if _, _, _, _, ok := photoBox(photo, rr); ok {
			t.Errorf("%s 类当成了照片", label)
		}
	}
	low := r
	low.Score = PhotoMinScore / 2
	if _, _, _, _, ok := photoBox(photo, low); ok {
		t.Error("分数不够的当成了照片")
	}
	small := Region{Label: "image", Score: 0.9, X0: 1200, Y0: 400, X1: 1250, Y1: 450}
	if _, _, _, _, ok := photoBox(photo, small); ok {
		t.Error("太小的框当成了照片")
	}
	for _, img := range []*imageedit.Raster{nil, {W: 2, H: 2, Ch: 3, Pix: make([]byte, 12)}, {W: 4, H: 4, Ch: 2, Pix: make([]byte, 32)}} {
		if _, _, _, _, ok := photoBox(img, r); ok {
			t.Error("空图、不对的图当成了照片")
		}
	}
	// 整页照片：框比图还大（模型的框夹到图里之前），框外只有一圈白边。
	full := synPage(1000, 1400, synRGB{254, 254, 254})
	synFill(full, 20, 20, 980, 1380, func(x, y int) synRGB {
		return synLerp(synRGB{30, 40, 60}, synRGB{170, 160, 140}, float64(x+y)/2400)
	})
	synFill(full, 300, 400, 700, 900, synSolid(synRGB{220, 220, 200}))
	synFill(full, 100, 1000, 400, 1300, synSolid(synRGB{20, 20, 20}))
	x0, y0, x1, y1, ok := photoBox(full, Region{Label: "image", Score: 0.9, X0: -5, Y0: 10, X1: 1005, Y1: 1390})
	if !ok || x0 > 20 || y0 > 20 || x1 < 980 || y1 < 1380 || x0 < 0 || y0 < 0 || x1 > 1000 || y1 > 1400 {
		t.Errorf("整页照片：%v，框 (%g,%g)-(%g,%g)", ok, x0, y0, x1, y1)
	}
	a0, b0, a1, b1, ok2 := photoBox(full, Region{Label: "image", Score: 0.9, X0: -5, Y0: 10, X1: 1005, Y1: 1390})
	if ok2 != ok || a0 != x0 || b0 != y0 || a1 != x1 || b1 != y1 {
		t.Error("同样的输入结果不一样")
	}
}
