package imageedit

import (
	"bytes"
	"math"
	"math/rand"
	"testing"
)

// textPage 是一页 900×1200（300 dpi）发黄的纸上排满的"字"，m(x, y) 是每个像素乘的系数（阴影，1 是不暗）。
func shadedPage(m func(x, y int) float64) *Raster {
	g := plain(900, 1200, 232)
	rng := rand.New(rand.NewSource(7))
	for line := 0; line < 24; line++ {
		for cell := 0; cell < 30; cell++ {
			hanzi(g, 60+cell*26, 80+line*44, rng)
		}
	}
	r := newRaster(g.W, g.H, 3)
	for i, v := range g.Pix {
		x, y := i%g.W, i/g.W
		k := m(x, y)
		r.Pix[i*3] = byte(math.Round(float64(v) * k))
		r.Pix[i*3+1] = byte(math.Round(float64(v) * 228 / 232 * k))
		r.Pix[i*3+2] = byte(math.Round(float64(v) * 210 / 232 * k))
	}
	return r
}

// 书脊阴影在真实件上的几种情况：贴着纸的短边（竖版页的上下页边）的暗带不当书脊；贴边、比纸面暗到一半以下的黑边不提亮
// （阴影从黑边后面开始）；两页摊开、只在下面一段的折缝找得到、提亮到旁边纸面，上面没有阴影的地方一个像素都不动；只在中间一段、
// 不连着上下边的暗块不算；深的阴影提亮后纸面的颗粒不放大，红的笔画还是红的。
func TestSpineOnRealScanCases(t *testing.T) {
	const mm = 300 / 25.4
	shade := func(d, depth, width float64) float64 { return 1 - depth*math.Exp(-d/width) }

	// 竖版页上边的暗带：沿短边，不是书脊（真实件 0001/0044）。
	top := shadedPage(func(x, y int) float64 { return shade(float64(y), 0.45, 110) })
	if band, _, _, ok := spineFind(top, mm); ok {
		t.Errorf("竖版页上边的暗带被当成书脊：%+v", band)
	}
	keep := bytes.Clone(top.Pix)
	if out := spineShadow(top, true, mm); out != top || !bytes.Equal(top.Pix, keep) {
		t.Error("竖版页上边的暗带被提亮了")
	}
	// 同样的暗带在横版页的上边是沿长边的，照样找。
	if band, _, _, ok := spineFind(rotate(shadedPage(func(x, y int) float64 { return shade(float64(x), 0.45, 110) }), 90), mm); !ok ||
		band.axis != 1 || band.side != 0 {
		t.Errorf("横版页上边的阴影没找到：%+v %v", band, ok)
	}

	// 左边 0～110 像素（约 9 mm）是纸面四成的黑条（原来 35% 的门槛下会当成阴影提亮成花条），后面是一条渐暗的阴影。
	border := shadedPage(func(x, y int) float64 {
		if x < 110 {
			return 0.4
		}
		return shade(float64(x-110), 0.4, 60)
	})
	band, pr, cell, ok := spineFind(border, mm)
	if !ok || band.axis != 0 || band.side != 0 || (pr.lo+band.sides[0].b)*cell < 100 {
		t.Fatalf("黑边后面的阴影：%+v %v", band, ok)
	}
	out := spineShadow(border, false, mm)
	for y := 0; y < border.H; y++ {
		for x := 0; x < 110-cell; x++ {
			if i := (y*border.W + x) * 3; out.Pix[i] != border.Pix[i] {
				t.Fatalf("黑边 (%d, %d) 被提亮了：%d → %d", x, y, border.Pix[i], out.Pix[i])
			}
		}
	}
	if a, b := lumaAt(border, 130, 600), lumaAt(out, 130, 600); b <= a+20 {
		t.Errorf("黑边后面的阴影没提亮：%d → %d", a, b)
	}

	// 两页摊开，中间的折缝只在下面 3/8、往上逐渐变浅（真实件 0002/0149 的样子），旁边的纸上有颗粒。
	rng := rand.New(rand.NewSource(3))
	noise := make([]float64, 1800*1200)
	for i := range noise {
		noise[i] = 1 + 0.03*rng.NormFloat64()
	}
	fold := func(x, y int) float64 {
		k := noise[y*1800+x]
		if f := (float64(y) - 750) / 450; f > 0 {
			k *= shade(math.Abs(float64(x)-900), 0.55*f, 70)
		}
		return k
	}
	left, right := shadedPage(func(x, y int) float64 { return fold(899-x, y) }), shadedPage(func(x, y int) float64 { return fold(900+x, y) })
	spread := sideBySide(flipX(left), right)
	band, pr, _, ok = spineFind(spread, mm)
	if !ok || band.side != 2 || !pr.partial() || pr.r1 != pr.k {
		t.Fatalf("只在下半段的折缝没找到：%+v %v", band, ok)
	}
	out = spineShadow(spread, false, mm)
	paper := func(r *Raster, x0, x1, y0, y1 int) (float64, float64) { // 没有字的一块纸：G 通道的中位数、标准差
		var v []int
		var s, s2 float64
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				g := float64(r.Pix[(y*r.W+x)*3+1])
				v, s, s2 = append(v, int(g)), s+g, s2+g*g
			}
		}
		n := float64(len(v))
		return float64(median(v)), math.Sqrt(s2/n - s*s/n/n)
	}
	ref, _ := paper(spread, 1750, 1790, 1120, 1160)
	before, sdBefore := paper(spread, 890, 910, 1120, 1160)
	after, sdAfter := paper(out, 890, 910, 1120, 1160)
	if before > 0.6*ref || math.Abs(after-ref) > 0.06*ref {
		t.Errorf("折缝最深处：纸面 %.0f → %.0f，旁边 %.0f", before, after, ref)
	}
	// 只按系数乘的话颗粒跟着放大 after/before 倍；离纸面差得不多的按 1 倍算，至少少放大四分之一。
	if sdAfter > 0.85*sdBefore*after/before {
		t.Errorf("折缝里纸面的颗粒放大了：标准差 %.1f → %.1f（亮度 %.0f → %.0f）", sdBefore, sdAfter, before, after)
	}
	for y := 0; y < 600; y++ {
		if !bytes.Equal(out.Pix[y*spread.W*3:(y+1)*spread.W*3], spread.Pix[y*spread.W*3:(y+1)*spread.W*3]) {
			t.Fatalf("没有阴影的上半页第 %d 行被改了", y)
		}
	}

	// 两页摊开，中间一块暗只在高度的中间一段（不连着上下边）：不算。
	blob := func(x, y int) float64 {
		if y > 450 && y < 750 {
			return shade(math.Abs(float64(x)-900), 0.5, 70)
		}
		return 1
	}
	mid := sideBySide(flipX(shadedPage(func(x, y int) float64 { return blob(899-x, y) })), shadedPage(func(x, y int) float64 { return blob(900+x, y) }))
	if band, _, _, ok := spineFind(mid, mm); ok {
		t.Errorf("只在中间一段的暗块被当成折缝：%+v", band)
	}

	// 深的阴影里的红笔画：提亮后还是红的（各通道离纸面的差按同一个比例缩）。
	red := shadedPage(func(x, y int) float64 { return shade(float64(x), 0.55, 90) })
	rect(red, 20, 300, 60, 340, 110, 20, 20)
	out = spineShadow(red, false, mm)
	share := func(p []byte) float64 { return float64(p[0]) / float64(int(p[0])+int(p[1])+int(p[2])) }
	if p0, p1 := red.Pix[(320*red.W+40)*3:], out.Pix[(320*red.W+40)*3:]; p1[0] <= p0[0] || math.Abs(share(p1)-share(p0)) > 0.02 {
		t.Errorf("阴影里的红笔画 %v → %v", p0[:3], p1[:3])
	}
}
