package imageedit

import (
	"bytes"
	"math"
	"math/rand"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// textPage 是一页 900×1200（300 dpi）发黄的纸上排满的"字"，m(x, y) 是每个像素乘的系数（阴影，1 是不暗）。
func shadedPage(m func(x, y int) float64) *raster.Raster {
	g := testkit.Plain(900, 1200, 232)
	rng := rand.New(rand.NewSource(7))
	for line := 0; line < 24; line++ {
		for cell := 0; cell < 30; cell++ {
			testkit.Hanzi(g, 60+cell*26, 80+line*44, rng)
		}
	}
	r := raster.New(g.W, g.H, 3)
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
	if band, _, _, ok := spineFind(raster.Rotate(shadedPage(func(x, y int) float64 { return shade(float64(x), 0.45, 110) }), 90), mm); !ok ||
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
	paper := func(r *raster.Raster, x0, x1, y0, y1 int) (float64, float64) { // 没有字的一块纸：G 通道的中位数、标准差
		var v []int
		var s, s2 float64
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				g := float64(r.Pix[(y*r.W+x)*3+1])
				v, s, s2 = append(v, int(g)), s+g, s2+g*g
			}
		}
		n := float64(len(v))
		return float64(raster.Median(v)), math.Sqrt(s2/n - s*s/n/n)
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
	testkit.Rect(red, 20, 300, 60, 340, 110, 20, 20)
	out = spineShadow(red, false, mm)
	share := func(p []byte) float64 { return float64(p[0]) / float64(int(p[0])+int(p[1])+int(p[2])) }
	if p0, p1 := red.Pix[(320*red.W+40)*3:], out.Pix[(320*red.W+40)*3:]; p1[0] <= p0[0] || math.Abs(share(p1)-share(p0)) > 0.02 {
		t.Errorf("阴影里的红笔画 %v → %v", p0[:3], p1[:3])
	}
}

// 书脊阴影：贴着左、右、上、下边，和两页摊开时在中间（竖着、横着）逐渐变暗的一条提亮到旁边纸面的亮度，字按同一比例，
// 颜色不变；同一条阴影放在两页摊开的中间和贴边一样找得到；缩小图（预览）上找到的带和全尺寸的一样。没阴影、
// 陡的黑边、贴边的深色块、整页从一边渐暗的页一个像素都不动。
func TestSpineShadow(t *testing.T) {
	const mm = 300 / 25.4
	page := shadowPage(0.45, 110) // 900×1200，阴影在左边
	spread := sideBySide(flipX(page), page)
	// at(u, v)：shadowPage 上的 (u, v)（u 是离书脊的距离，v 沿书脊）在这张图上的位置。两页摊开的看右边那页。
	for _, tc := range []struct {
		name       string
		img        *raster.Raster
		axis, side int
		at         func(u, v int) (int, int)
	}{
		{"左边", page, 0, 0, func(u, v int) (int, int) { return u, v }},
		{"上边", raster.Rotate(page, 90), 1, 0, func(u, v int) (int, int) { return 1199 - v, u }},
		{"右边", raster.Rotate(page, 180), 0, 1, func(u, v int) (int, int) { return 899 - u, 1199 - v }},
		{"下边", raster.Rotate(page, 270), 1, 1, func(u, v int) (int, int) { return v, 899 - u }},
		{"两页摊开（竖着）", spread, 0, 2, func(u, v int) (int, int) { return 900 + u, v }},
		{"两页摊开（横着）", raster.Rotate(spread, 90), 1, 2, func(u, v int) (int, int) { return 1199 - v, 900 + u }},
	} {
		in := tc.img
		band, _, _, ok := spineFind(in, mm)
		if !ok || band.axis != tc.axis || band.side != tc.side {
			t.Fatalf("%s：没找到阴影（%+v，%v）", tc.name, band, ok)
		}
		out := spineShadow(in, false, mm)
		paper := func(r *raster.Raster, u0, u1 int) float64 { // 离书脊 [u0, u1) 的纸面亮度（G 通道的 90% 分位）
			var v []int
			for k := 300; k < 900; k++ {
				for u := u0; u < u1; u++ {
					x, y := tc.at(u, k)
					v = append(v, int(r.Pix[(y*r.W+x)*3+1]))
				}
			}
			return float64(raster.Quantile(v, 0.90))
		}
		ref := paper(in, 600, 700)
		before, after := paper(in, 4, 20), paper(out, 4, 20)
		if before > 0.7*ref || math.Abs(after-ref) > 0.05*ref {
			t.Fatalf("%s：阴影里纸面 %.0f → %.0f，旁边 %.0f", tc.name, before, after, ref)
		}
		// 字（最暗的像素）按同一比例提亮：和纸面的比例不变（差不到 0.08）。
		ink := func(r *raster.Raster) float64 {
			lo := 255
			for k := 300; k < 900; k++ {
				for u := 60; u < 90; u++ {
					x, y := tc.at(u, k)
					lo = min(lo, int(r.Pix[(y*r.W+x)*3+1]))
				}
			}
			return float64(lo)
		}
		if rb, ra := ink(in)/paper(in, 60, 90), ink(out)/paper(out, 60, 90); math.Abs(rb-ra) > 0.08 {
			t.Fatalf("%s：字和纸的比例 %.2f → %.2f", tc.name, rb, ra)
		}
		// 红的还是红的：同一个像素三个通道乘同一个系数。
		x, y := tc.at(10, 10)
		r0, r1 := in.Pix[(y*in.W+x)*3:], out.Pix[(y*out.W+x)*3:]
		share := func(p []byte) float64 { return float64(p[0]) / float64(int(p[0])+int(p[1])+int(p[2])) }
		if r1[0] <= r0[0] || math.Abs(share(r1)-share(r0)) > 0.01 {
			t.Fatalf("%s：颜色变了 %v → %v", tc.name, r0[:3], r1[:3])
		}
		// 预览（缩小一半）上找到的带和全尺寸的一样：每一段的起止差不到一格（毫米一样，格子对得上）。
		small, sp, scell, ok := spineFind(raster.Downscale(in, in.W/2, in.H/2), mm/2)
		_, fp, fcell, _ := spineFind(in, mm)
		if !ok || small.axis != band.axis || small.side != band.side || len(small.sides) != len(band.sides) {
			t.Fatalf("%s：预览上找到的 %+v，全尺寸 %+v", tc.name, small, band)
		}
		for i, sd := range band.sides {
			ps := small.sides[i]
			for _, e := range [][2]int{{(fp.lo + sd.b) * fcell, (sp.lo + ps.b) * scell * 2}, {(fp.lo + sd.e) * fcell, (sp.lo + ps.e) * scell * 2}} {
				if max(e[0]-e[1], e[1]-e[0]) > fcell {
					t.Errorf("%s：预览上的带 %+v（格子 %d），全尺寸 %+v（格子 %d）", tc.name, ps, scell, sd, fcell)
				}
			}
		}
	}
	plainPage := shadowPage(0, 1)
	border := shadowPage(0, 1)
	testkit.Rect(border, 0, 0, 40, border.H, 15, 15, 15)
	block := shadowPage(0, 1)
	testkit.Rect(block, 0, 400, 300, 800, 60, 55, 50)
	gradient := shadowPage(0, 1)
	for y := 0; y < gradient.H; y++ {
		for x := 0; x < gradient.W; x++ {
			for c := 0; c < 3; c++ {
				i := (y*gradient.W+x)*3 + c
				gradient.Pix[i] = byte(float64(gradient.Pix[i]) * (0.75 + 0.25*float64(x)/float64(gradient.W)))
			}
		}
	}
	for name, img := range map[string]*raster.Raster{"没阴影的": plainPage, "黑边": border, "贴边的深色块": block, "从左往右渐亮": gradient,
		"两页摊开、没阴影": sideBySide(flipX(plainPage), plainPage)} {
		keep := append([]byte(nil), img.Pix...)
		if out := spineShadow(img, true, mm); out != img || !bytes.Equal(img.Pix, keep) {
			t.Errorf("%s页被改了", name)
		}
	}
}

// shadowPage 画一页字（纸 232、偏黄，左上角一块红），左边按 1 − depth·exp(−x/width) 变暗（每个通道乘同一个系数）。
func shadowPage(depth, width float64) *raster.Raster {
	g := testkit.Plain(900, 1200, 232)
	rng := rand.New(rand.NewSource(9))
	for line := 0; line < 24; line++ {
		for cell := 0; cell < 30; cell++ {
			testkit.Hanzi(g, 60+cell*26, 80+line*44, rng)
		}
	}
	r := raster.New(g.W, g.H, 3)
	for i, v := range g.Pix {
		r.Pix[i*3], r.Pix[i*3+1], r.Pix[i*3+2] = v, byte(int(v)*228/232), byte(int(v)*210/232)
	}
	testkit.Rect(r, 5, 5, 30, 30, 200, 40, 40)
	if depth > 0 {
		for y := 0; y < r.H; y++ {
			for x := 0; x < r.W; x++ {
				m := 1 - depth*math.Exp(-float64(x)/width)
				for c := 0; c < 3; c++ {
					i := (y*r.W+x)*3 + c
					r.Pix[i] = byte(math.Round(float64(r.Pix[i]) * m))
				}
			}
		}
	}
	return r
}

// flipX 左右翻过来。
func flipX(r *raster.Raster) *raster.Raster {
	out := raster.New(r.W, r.H, r.Ch)
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			copy(out.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], r.Pix[(y*r.W+r.W-1-x)*r.Ch:])
		}
	}
	return out
}

// sideBySide 把 a、b（一样高）左右拼起来。
func sideBySide(a, b *raster.Raster) *raster.Raster {
	out := raster.New(a.W+b.W, a.H, a.Ch)
	for y := 0; y < a.H; y++ {
		copy(out.Pix[y*out.W*a.Ch:], a.Pix[y*a.W*a.Ch:(y+1)*a.W*a.Ch])
		copy(out.Pix[(y*out.W+a.W)*a.Ch:], b.Pix[y*b.W*b.Ch:(y+1)*b.W*b.Ch])
	}
	return out
}

// 合成时找书脊阴影：在书脊阴影这一步的输入（转、纠斜、擦除、裁剪之后）上找；左边有阴影的页找得到、和生成时提亮一致，
// 裁掉阴影那一段的、均匀的页、1 位黑白的原图找不到。
func TestDetectSpine(t *testing.T) {
	const W, H = 900, 1200
	info := imagehdr.Info{Width: W, Height: H, DPI: 300, ColorMode: imagehdr.ColorColor}
	shadow := shadedPage(func(x, y int) float64 { return 1 - 0.45*float64(max(0, 110-x))/110 })
	flat := shadedPage(func(int, int) float64 { return 1 })
	for _, tc := range []struct {
		name string
		img  *raster.Raster
		info imagehdr.Info
		st   Settings
		want bool
	}{
		{"左边的阴影", shadow, info, Settings{}, true},
		{"转 180°", shadow, info, Settings{Rotate: 180}, true},
		{"裁掉阴影", shadow, info, Settings{Crop: &Crop{X: 200, Y: 0, W: 700, H: 1200, Mode: CropCut}}, false},
		{"均匀的页", flat, info, Settings{}, false},
		{"1 位黑白", shadow, imagehdr.Info{Width: W, Height: H, DPI: 300, ColorMode: imagehdr.ColorBW}, Settings{}, false},
	} {
		pv := &Preview{env: plainEnv, Img: tc.img, Info: tc.info}
		if got := pv.Detector().DetectSpine(tc.st); got != tc.want {
			t.Errorf("%s：%v，应为 %v", tc.name, got, tc.want)
		}
		if tc.info.ColorMode == imagehdr.ColorBW {
			continue
		}
		on := tc.st
		on.Spine = true
		off, _, err1 := pv.Render(tc.st, false)
		lit, _, err2 := pv.Render(on, false)
		if err1 != nil || err2 != nil {
			t.Fatal(err1, err2)
		}
		if changed := !bytes.Equal(off.Pix, lit.Pix); changed != tc.want {
			t.Errorf("%s：生成时提亮了 %v，合成时找到 %v", tc.name, changed, tc.want)
		}
	}
}
