package imageedit

import (
	"bytes"
	"math"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// stampRing 在 r（RGB）上按正片叠底盖一个圆环（中心 cx, cy，半径 r0～r1），墨色 ink、浓度 d（0～1）。
func stampRing(r *raster.Raster, cx, cy, r0, r1 float64, ink [3]float64, d float64) {
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			if q := math.Hypot(float64(x)-cx, float64(y)-cy); q < r0 || q > r1 {
				continue
			}
			p := r.Pix[(y*r.W+x)*3 : (y*r.W+x)*3+3]
			for k := range p {
				p[k] = byte(math.Round(float64(p[k]) * (1 - d*(1-ink[k]/255))))
			}
		}
	}
}

func lumaAt(r *raster.Raster, x, y int) int { return pixLuma(r, y*r.W+x) }

// 印章增强（150 dpi，发黄的纸）：红章、很淡的粉章更饱和、更暗，档越重变得越多；黑字、深灰、纸面、章压在字上的地方一个
// 字节都不变；同样的输入两次结果一样；灰度图不变。
func TestSeal(t *testing.T) {
	const w, h = 420, 320
	src := testkit.Plain(w, h, 236, 226, 196)
	testkit.Rect(src, 20, 40, 400, 48, 28, 28, 30)                  // 黑字的横笔画（穿过红章）
	testkit.Rect(src, 20, 280, 200, 288, 90, 90, 92)                // 深灰
	stampRing(src, 200, 150, 64, 72, [3]float64{205, 30, 40}, 0.95) // 红章，上边压在黑字上
	stampRing(src, 330, 230, 36, 42, [3]float64{205, 30, 40}, 0.25) // 很淡的粉章
	orig := bytes.Clone(src.Pix)
	info := imagehdr.Info{Width: w, Height: h, DPI: 150, ColorMode: imagehdr.ColorColor}
	same := func(out *raster.Raster, x0, y0, x1, y1 int) bool {
		for y := y0; y < y1; y++ {
			if !bytes.Equal(out.Pix[(y*w+x0)*3:(y*w+x1)*3], orig[(y*w+x0)*3:(y*w+x1)*3]) {
				return false
			}
		}
		return true
	}
	red, pale := [2]int{200 + 68, 150}, [2]int{330 + 39, 230} // 环上（右边）的点
	h0, s0 := hueSat(src, red[0], red[1])
	_, sp0 := hueSat(src, pale[0], pale[1])
	prevPale := lumaAt(src, pale[0], pale[1])
	for _, lv := range []string{"small", "medium", "large"} {
		out, _, _ := plainEnv.Render(src, Settings{Seal: testkit.Ptr(lv)}, info, false)
		if !bytes.Equal(src.Pix, orig) {
			t.Fatal("输入不能改")
		}
		for _, c := range []struct {
			name           string
			x0, y0, x1, y1 int
		}{
			{"纸面", 0, 0, w, 30},
			{"黑字（章外）", 20, 40, 120, 48},
			{"深灰", 20, 280, 200, 288},
			{"章压在黑字上", 190, 40, 210, 48},
		} {
			if !same(out, c.x0, c.y0, c.x1, c.y1) {
				t.Errorf("%s：%s 应一个字节都不变", lv, c.name)
			}
		}
		h1, s1 := hueSat(out, red[0], red[1])
		if s1 <= s0 || lumaAt(out, red[0], red[1]) >= lumaAt(src, red[0], red[1]) || math.Abs(h1-h0) > 6 {
			t.Errorf("%s：红章 饱和度 %.2f→%.2f 亮度 %d→%d 色相 %.0f→%.0f，应更饱和、更暗、色相不变", lv, s0, s1,
				lumaAt(src, red[0], red[1]), lumaAt(out, red[0], red[1]), h0, h1)
		}
		_, sp1 := hueSat(out, pale[0], pale[1])
		l := lumaAt(out, pale[0], pale[1])
		if sp1 < sp0+0.05 || l >= prevPale {
			t.Errorf("%s：淡章 饱和度 %.2f→%.2f 亮度 %d（上一档 %d），应明显更饱和、比上一档更暗", lv, sp0, sp1, l, prevPale)
		}
		prevPale = l
	}
	// 同样的输入两次结果一样（按行多线程）
	a, _, _ := plainEnv.Render(src, Settings{Seal: testkit.Ptr("medium"), Whiten: testkit.Ptr("medium")}, info, false)
	b, _, _ := plainEnv.Render(src, Settings{Seal: testkit.Ptr("medium"), Whiten: testkit.Ptr("medium")}, info, false)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("两次结果不一样")
	}
	// 同时去底色：淡章不被拉白，增强后仍看得出
	if _, s := hueSat(a, pale[0], pale[1]); s < 0.15 {
		t.Errorf("去底色 + 印章增强：淡章的饱和度 %.2f，被拉白了", s)
	}
	// 灰度图：不变
	g := testkit.Plain(200, 100, 200)
	testkit.Rect(g, 20, 20, 180, 26, 30)
	out, _, _ := plainEnv.Render(g, Settings{Seal: testkit.Ptr("large")}, imagehdr.Info{Width: 200, Height: 100, ColorMode: imagehdr.ColorGray}, false)
	if !bytes.Equal(out.Pix, g.Pix) {
		t.Error("灰度图不应变")
	}
}
