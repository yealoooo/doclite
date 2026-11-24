package imageedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"doclite/imaging/imagehdr"
)

// gridShift 是网格在 w×h 的图上 (x, y) 处的位移（像素；同生成的插值，浮点）。
func gridShift(d *Dewarp, w, h int, x, y float64) float64 {
	bx, wx := dewarpWeights(min(max((x+0.5)/float64(w)*float64(d.Cols-1), 0), float64(d.Cols-1)), d.Cols)
	by, wy := dewarpWeights(min(max((y+0.5)/float64(h)*float64(d.Rows-1), 0), float64(d.Rows-1)), d.Rows)
	s := 0.0
	for j := 0; j < 4; j++ {
		for i := 0; i < 4; i++ {
			yy, xx := min(max(by+j, 0), d.Rows-1), min(max(bx+i, 0), d.Cols-1)
			s += wy[j] * wx[i] * float64(d.DY[yy*d.Cols+xx])
		}
	}
	return s * float64(h) / 10000
}

// bow 是一行去掉直线趋势（最小二乘）之后的最大偏离。
func bow(xs, ys []float64) float64 {
	var sx, sy, sxx, sxy float64
	n := float64(len(xs))
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
	}
	den := n*sxx - sx*sx
	k := 0.0
	if den != 0 {
		k = (n*sxy - sx*sy) / den
	}
	c := (sy - k*sx) / n
	m := 0.0
	for i := range xs {
		m = max(m, math.Abs(ys[i]-(c+k*xs[i])))
	}
	return m
}

// bentPage 画一页横排的字（同 docPage：26 行、每行 34 个字），每个字往下挪 bend(x, y) 像素（x、y 是字的中心）。
func bentPage(seed int64, bend func(x, y float64) float64) *Raster {
	r := plain(1000, 1400, 245)
	rng := rand.New(rand.NewSource(seed))
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 34; cell++ {
			x, y := 40+cell*26, 100+line*44
			if cell > 0 && cell%9 == 4 {
				rect(r, x+1, y+17+int(math.Round(bend(float64(x+3), float64(y+19)))), x+6,
					y+22+int(math.Round(bend(float64(x+3), float64(y+19)))), 20)
				continue
			}
			hanzi(r, x, y+int(math.Round(bend(float64(x+11), float64(y+11)))), rng)
		}
	}
	return r
}

// 生成：已知网格把按它弯过的横线拉直；位移全是 0 的网格同不矫正；挪出图的地方是白的。
func TestDewarpRender(t *testing.T) {
	d := &Dewarp{Cols: 5, Rows: 3, DY: []int{0, 100, 250, 100, 0, 0, 50, 120, 50, 0, 0, -80, -200, -80, 0}}
	const w, h = 400, 300
	src := plain(w, h, 250)
	for _, y0 := range []float64{40, 150, 260} {
		for x := 0; x < w; x++ {
			// 生成的图上 (x, y0) 取原图 (x, y0 + D)：把线画在 y0 + D 处，拉直后就在 y0。
			y := int(math.Round(y0 + gridShift(d, w, h, float64(x), y0)))
			rect(src, x, y, x+1, y+2, 0)
		}
	}
	out := dewarp(src, d)
	for _, y0 := range []int{40, 150, 260} {
		for x := 0; x < w; x += 7 {
			best, bv := -1, 256
			for y := y0 - 12; y <= y0+12; y++ {
				if v := int(px(out, x, y, 0)); v < bv {
					best, bv = y, v
				}
			}
			if best < y0-1 || best > y0+2 || bv > 100 {
				t.Fatalf("第 %d 行的线在 x=%d 处拉直后在 y=%d（亮度 %d）", y0, x, best, bv)
			}
		}
	}
	// 整张往下挪 9 像素：最上面几行取的是图外，补白。
	down := dewarp(plain(w, h, 0), &Dewarp{Cols: 2, Rows: 2, DY: []int{-300, -300, -300, -300}})
	if px(down, w/2, 3, 0) != 255 || px(down, w/2, 12, 0) != 0 {
		t.Fatalf("挪出图的地方是 %d，图里是 %d", px(down, w/2, 3, 0), px(down, w/2, 12, 0))
	}
	// 同一个网格在缩小一半的图上按比例挪：线也在 y0/2。
	half := dewarp(downscale(src, w/2, h/2), d)
	for x := 0; x < w/2; x += 9 {
		best, bv := -1, 256
		for y := 70; y <= 80; y++ {
			if v := int(px(half, x, y, 0)); v < bv {
				best, bv = y, v
			}
		}
		if best < 74 || best > 76 {
			t.Fatalf("缩小一半：x=%d 处的线在 y=%d", x, best)
		}
	}
}

// gridShear 是网格 d（w×h 的图上）里整页的竖直错切：各列在 [y0, y1] 上的平均位移随 x（[x0, x1]）变化的斜率（最小二乘）。
func gridShear(d *Dewarp, w, h int, x0, x1, y0, y1 float64) float64 {
	var xs, ys []float64
	var idx []int
	for x := x0; x <= x1; x += 20 {
		m, n := 0.0, 0.0
		for y := y0; y <= y1; y += 20 {
			m += gridShift(d, w, h, x, y)
			n++
		}
		idx = append(idx, len(xs))
		xs, ys = append(xs, x), append(ys, m/n)
	}
	_, b := dewarpLineFit(xs, ys, idx, 0)
	return b
}

// 检测：画的书页在书脊（左边）旁弯了，测出的网格和画的位移差不到 2 像素，按它生成后行是直的；没弯的、弯得很少的
// （M21-2）、歪了一点没弯的、竖排、空白、每行各弯各的页测不出（看是哪一条挡的）。弯页歪着、没纠斜：不超过 0.3° 的倾斜
// 一起拉平，更歪的只拉弯、不错切。
func TestDetectDewarp(t *testing.T) {
	bend := func(x, y float64) float64 { return 22 * math.Exp(-x/150) * (y - 650) / 650 }
	page := bentPage(1, bend)
	g := detectDewarp(page)
	if g == nil {
		t.Fatal("弯的页没测出")
	}
	if g.Cols*g.Rows > MaxDewarpPoints || len(g.DY) != g.Cols*g.Rows {
		t.Fatalf("网格 %d×%d、%d 个", g.Cols, g.Rows, len(g.DY))
	}
	var worst float64
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 34; cell += 3 {
			x, y := float64(40+cell*26+11), float64(100+line*44+11)
			worst = max(worst, math.Abs(gridShift(g, page.W, page.H, x, y)-bend(x, y)))
		}
	}
	if worst > 2 {
		t.Fatalf("测出的位移和画的最多差 %.1f 像素", worst)
	}
	if lines, _, _ := dewarpLines(dewarp(page, g)); len(lines) < 20 {
		t.Fatalf("拉直后只连出 %d 行", len(lines))
	} else {
		for _, l := range lines {
			if b := bow(l.xs, l.ys); b > 2.5 {
				t.Fatalf("拉直后还有一行弯 %.1f 像素", b)
			}
		}
	}
	rng := rand.New(rand.NewSource(5))
	phase := make([]float64, 40)
	for i := range phase {
		phase[i] = rng.Float64() * 6.28
	}
	for _, tc := range []struct {
		name string
		img  *Raster
		why  []string
	}{
		{"没弯的", bentPage(2, func(x, y float64) float64 { return 0 }), []string{dewarpStraight}},
		{"弯得很少（不到 0.25 个字高）", bentPage(7, func(x, y float64) float64 { return 8 * math.Exp(-x/150) * (y - 650) / 650 }),
			[]string{dewarpStraight}},
		{"歪 0.25°", deskew(bentPage(3, func(x, y float64) float64 { return 0 }), 0.25), []string{dewarpStraight}},
		{"竖排", docPage(true, 4), []string{dewarpBadPitch, dewarpFewLines}},
		{"空白", plain(1000, 1400, 240), []string{dewarpNoText, dewarpFewBlobs}},
		{"每行各弯各的", bentPage(6, func(x, y float64) float64 { return 10 * math.Sin(x/90+phase[int(y-100)/44]) }),
			[]string{dewarpUneven, dewarpPoorFit, dewarpOutliers}},
	} {
		g, why := dewarpDetail(tc.img)
		if g != nil || !slices.Contains(tc.why, why) {
			t.Errorf("%s的页：网格 %v，原因 %q，应为 %q", tc.name, g, why, tc.why)
		}
	}
	// 弯页歪着、没纠斜（M14-4a）：网格里整页的错切 = 加回去的倾斜，只有不超过 0.3° 时才有。
	for _, a := range []float64{0.25, 1, 3, 6} {
		img := deskew(page, a)
		g := detectDewarp(img)
		if g == nil {
			t.Fatalf("歪 %.2f°：没测出", a)
		}
		shear, want := gridShear(g, img.W, img.H, 150, 850, 200, 1150), 0.0
		if a <= DeskewMin {
			want = math.Tan(a * math.Pi / 180)
		}
		if math.Abs(shear-want) > 0.0015 {
			t.Errorf("歪 %.2f°：网格的错切 %.5f（%.2f°），应为 %.5f", a, shear, math.Atan(shear)*180/math.Pi, want)
		}
		lines, _, _ := dewarpLines(dewarp(img, g))
		for _, l := range lines {
			if b := bow(l.xs, l.ys); b > 3 {
				t.Errorf("歪 %.2f°：拉直后还有一行弯 %.1f 像素", a, b)
				break
			}
		}
	}
}

// 页边不外推（M21-2）：字只在右边七成，弯在字的左头；网格在字左边（页边）拉平，不顺着弯往外延；有字的地方照样拉直。
func TestDewarpNoExtrapolation(t *testing.T) {
	bend := func(x, y float64) float64 { return 22 * math.Exp(-(x-250)/150) * (y - 650) / 650 }
	r := plain(1000, 1400, 245)
	rng := rand.New(rand.NewSource(8))
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 26; cell++ {
			x, y := 250+cell*26, 100+line*44
			hanzi(r, x, y+int(math.Round(bend(float64(x+11), float64(y+11)))), rng)
		}
	}
	g := detectDewarp(r)
	if g == nil {
		t.Fatal("没测出")
	}
	// 字从 x≈250 起（网格坐标约 6.2）：0～6 号网格点之间都在字外，值和 6 号的差不多（差不到图高的万分之五；原来顺着弯
	// 往外延，差到八十多）。
	for j := 0; j < g.Rows; j++ {
		for i := 0; i < 6; i++ {
			if d := g.DY[j*g.Cols+i] - g.DY[j*g.Cols+6]; d < -5 || d > 5 {
				t.Fatalf("第 %d 行第 %d 个网格点 %d，字边上的是 %d：页边外推了", j, i, g.DY[j*g.Cols+i], g.DY[j*g.Cols+6])
			}
		}
	}
	var worst float64
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 26; cell += 2 {
			x, y := float64(250+cell*26+11), float64(100+line*44+11)
			worst = max(worst, math.Abs(gridShift(g, r.W, r.H, x, y)-bend(x, y)))
		}
	}
	if worst > 3.5 {
		t.Fatalf("有字的地方测出的位移和画的最多差 %.1f 像素", worst)
	}
}

// shadowPage 画一页字（纸 232、偏黄，左上角一块红），左边按 1 − depth·exp(−x/width) 变暗（每个通道乘同一个系数）。
func shadowPage(depth, width float64) *Raster {
	g := plain(900, 1200, 232)
	rng := rand.New(rand.NewSource(9))
	for line := 0; line < 24; line++ {
		for cell := 0; cell < 30; cell++ {
			hanzi(g, 60+cell*26, 80+line*44, rng)
		}
	}
	r := newRaster(g.W, g.H, 3)
	for i, v := range g.Pix {
		r.Pix[i*3], r.Pix[i*3+1], r.Pix[i*3+2] = v, byte(int(v)*228/232), byte(int(v)*210/232)
	}
	rect(r, 5, 5, 30, 30, 200, 40, 40)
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
func flipX(r *Raster) *Raster {
	out := newRaster(r.W, r.H, r.Ch)
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			copy(out.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], r.Pix[(y*r.W+r.W-1-x)*r.Ch:])
		}
	}
	return out
}

// sideBySide 把 a、b（一样高）左右拼起来。
func sideBySide(a, b *Raster) *Raster {
	out := newRaster(a.W+b.W, a.H, a.Ch)
	for y := 0; y < a.H; y++ {
		copy(out.Pix[y*out.W*a.Ch:], a.Pix[y*a.W*a.Ch:(y+1)*a.W*a.Ch])
		copy(out.Pix[(y*out.W+a.W)*a.Ch:], b.Pix[y*b.W*b.Ch:(y+1)*b.W*b.Ch])
	}
	return out
}

// 书脊阴影：贴着左、右、上、下边，和两页摊开时在中间（竖着、横着）逐渐变暗的一条提亮到旁边纸面的亮度，字按同一比例，
// 颜色不变；同一条阴影放在两页摊开的中间和贴边一样找得到（M14-4a）；缩小图（预览）上找到的带和全尺寸的一样。没阴影、
// 陡的黑边、贴边的深色块、整页从一边渐暗的页一个像素都不动。
func TestSpineShadow(t *testing.T) {
	const mm = 300 / 25.4
	page := shadowPage(0.45, 110) // 900×1200，阴影在左边
	spread := sideBySide(flipX(page), page)
	// at(u, v)：shadowPage 上的 (u, v)（u 是离书脊的距离，v 沿书脊）在这张图上的位置。两页摊开的看右边那页。
	for _, tc := range []struct {
		name       string
		img        *Raster
		axis, side int
		at         func(u, v int) (int, int)
	}{
		{"左边", page, 0, 0, func(u, v int) (int, int) { return u, v }},
		{"上边", rotate(page, 90), 1, 0, func(u, v int) (int, int) { return 1199 - v, u }},
		{"右边", rotate(page, 180), 0, 1, func(u, v int) (int, int) { return 899 - u, 1199 - v }},
		{"下边", rotate(page, 270), 1, 1, func(u, v int) (int, int) { return v, 899 - u }},
		{"两页摊开（竖着）", spread, 0, 2, func(u, v int) (int, int) { return 900 + u, v }},
		{"两页摊开（横着）", rotate(spread, 90), 1, 2, func(u, v int) (int, int) { return 1199 - v, 900 + u }},
	} {
		in := tc.img
		band, _, _, ok := spineFind(in, mm)
		if !ok || band.axis != tc.axis || band.side != tc.side {
			t.Fatalf("%s：没找到阴影（%+v，%v）", tc.name, band, ok)
		}
		out := spineShadow(in, false, mm)
		paper := func(r *Raster, u0, u1 int) float64 { // 离书脊 [u0, u1) 的纸面亮度（G 通道的 90% 分位）
			var v []int
			for k := 300; k < 900; k++ {
				for u := u0; u < u1; u++ {
					x, y := tc.at(u, k)
					v = append(v, int(r.Pix[(y*r.W+x)*3+1]))
				}
			}
			return float64(quantile(v, 0.90))
		}
		ref := paper(in, 600, 700)
		before, after := paper(in, 4, 20), paper(out, 4, 20)
		if before > 0.7*ref || math.Abs(after-ref) > 0.05*ref {
			t.Fatalf("%s：阴影里纸面 %.0f → %.0f，旁边 %.0f", tc.name, before, after, ref)
		}
		// 字（最暗的像素）按同一比例提亮：和纸面的比例不变（差不到 0.08）。
		ink := func(r *Raster) float64 {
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
		small, sp, scell, ok := spineFind(downscale(in, in.W/2, in.H/2), mm/2)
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
	rect(border, 0, 0, 40, border.H, 15, 15, 15)
	block := shadowPage(0, 1)
	rect(block, 0, 400, 300, 800, 60, 55, 50)
	gradient := shadowPage(0, 1)
	for y := 0; y < gradient.H; y++ {
		for x := 0; x < gradient.W; x++ {
			for c := 0; c < 3; c++ {
				i := (y*gradient.W+x)*3 + c
				gradient.Pix[i] = byte(float64(gradient.Pix[i]) * (0.75 + 0.25*float64(x)/float64(gradient.W)))
			}
		}
	}
	for name, img := range map[string]*Raster{"没阴影的": plainPage, "黑边": border, "贴边的深色块": block, "从左往右渐亮": gradient,
		"两页摊开、没阴影": sideBySide(flipX(plainPage), plainPage)} {
		keep := append([]byte(nil), img.Pix...)
		if out := spineShadow(img, true, mm); out != img || !bytes.Equal(img.Pix, keep) {
			t.Errorf("%s页被改了", name)
		}
	}
}

// 参数（M14）：dewarp 的形状和范围，位移全是 0 的、spine: false 不写；edit_ops 最坏的情况（30 个擦除框 + 200 个点的网格 +
// 其他各项）不超过 4 KiB。
func TestSettingsM14(t *testing.T) {
	st, err := ParseSettings(json.RawMessage(`{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,` +
		`"dy":[40,0,-12,25,0,-30]},"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}`))
	if err != nil {
		t.Fatal(err)
	}
	ops, _ := EditOps(st, "")
	if string(ops) != `{"engine":"doclite-client/3","settings":{"rotate":90,"deskew":{"angle":-3.2},"dewarp":{"cols":3,"rows":2,`+
		`"dy":[40,0,-12,25,0,-30]},"crop":{"x":1,"y":2,"w":3,"h":4,"mode":"fill"},"spine":true}}` {
		t.Fatalf("edit_ops = %s", ops)
	}
	st, err = ParseSettings(json.RawMessage(`{"dewarp":{"cols":2,"rows":2,"dy":[0,0,0,0]},"spine":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if ops, _ = EditOps(st, ""); string(ops) != `{"engine":"doclite-client/3","settings":{"rotate":0}}` {
		t.Fatalf("规整后应不写：%s", ops)
	}
	if st, _ = ParseSettings(json.RawMessage(`{"dewarp":null,"spine":null}`)); st.Dewarp != nil || st.Spine {
		t.Fatalf("null：%+v", st)
	}
	grid := func(cols, rows, n int, v string) string {
		return `{"dewarp":{"cols":` + itoa(cols) + `,"rows":` + itoa(rows) + `,"dy":[` +
			strings.TrimSuffix(strings.Repeat(v+",", n), ",") + `]}}`
	}
	for _, raw := range []string{
		grid(1, 2, 2, "0"), grid(26, 2, 52, "1"), grid(2, 26, 52, "1"), grid(15, 14, 210, "1"), grid(3, 2, 5, "1"),
		grid(2, 2, 4, "1001"), grid(2, 2, 4, "-1001"), grid(2, 2, 4, "1.5"), `{"dewarp":{"cols":2,"rows":2}}`,
		`{"dewarp":{"cols":2,"rows":2,"dy":[1,2,3,4],"auto":true}}`, `{"spine":1}`, `{"spine":"true"}`,
	} {
		_, err := ParseSettings(json.RawMessage(raw))
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeInvalidSettings {
			t.Errorf("%.70s：%v，应为 invalid_settings", raw, err)
		}
	}
	// 最坏的情况：坐标都是 6 位数、网格 25×8 全是 −1000、每项都开、带 batch_id。
	worst := Settings{Rotate: 270, Deskew: &Deskew{Angle: -14.9, Auto: true}, Spine: true, Grayscale: true,
		Dewarp:    &Dewarp{Cols: 25, Rows: 8, DY: make([]int, 200)},
		Crop:      &Crop{X: 123456, Y: 123456, W: 123456, H: 123456, Mode: CropCut, Auto: true},
		Despeckle: level("medium"), Whiten: level("medium"), Adjust: &Adjust{Brightness: -100, Contrast: -100},
		Sharpen: level("medium"), Binarize: &Binarize{Threshold: 255}}
	for i := range worst.Dewarp.DY {
		worst.Dewarp.DY[i] = -1000
	}
	for i := 0; i < MaxErase; i++ {
		worst.Erase = append(worst.Erase, EraseBox{X: 123456, Y: 123456, W: 123456, H: 123456, Auto: true})
	}
	ops, _ = EditOps(worst, "0199c3aa-0000-7000-8000-000000000001")
	if len(ops) > 4096 {
		t.Fatalf("最坏的 edit_ops 有 %d 字节，超过 4 KiB", len(ops))
	}
}

func itoa(v int) string { b, _ := json.Marshal(v); return string(b) }

// 合并（M14）：开了弯曲矫正按转过、纠斜之后的图测（测不出写 null），去黑边、去装订孔在矫正之后的图上测；没开弯曲矫正时
// 原来的网格保留，但转了方向、纠斜的角度变了的要重测；纠斜角度、网格变了时自动的框重测；书脊阴影写上；比较时网格按值比。
func TestMergeM14(t *testing.T) {
	old := &Dewarp{Cols: 2, Rows: 2, DY: []int{1, 2, 3, 4}}
	fresh := &Dewarp{Cols: 25, Rows: 8, DY: make([]int, 200)}
	fresh.DY[7] = 30
	cur := Settings{Rotate: 90, Deskew: &Deskew{Angle: 1.5}, Dewarp: old}

	f := &fakeDetector{grid: fresh, box: &Crop{X: 1, Y: 1, W: 10, H: 10}}
	got := Merge(cur, Ops{Dewarp: true, Crop: &OpsCrop{Mode: CropCut}, Spine: true}, 1000, 600, imagehdr.ColorColor, f)
	if !got.Dewarp.same(fresh) || !got.Spine || f.dewarpDeg != 90 || !f.gridSeen.same(fresh) ||
		strings.Join(f.calls, ",") != "dewarp,crop,spine" {
		t.Fatalf("开了弯曲矫正：%+v，调用 %v", got, f.calls)
	}
	// 书脊阴影找不到（M21-3）：不写，保持原来的（原来开着的照旧开着）。
	for _, was := range []bool{false, true} {
		c := cur.clone()
		c.Spine = was
		if got := Merge(c, Ops{Spine: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{noSpine: true}); got.Spine != was {
			t.Errorf("找不到书脊阴影、原来 %v：%v", was, got.Spine)
		}
	}
	if got = Merge(cur, Ops{Dewarp: true}, 1000, 600, imagehdr.ColorColor, &fakeDetector{}); got.Dewarp != nil {
		t.Fatal("测不出时应不矫正")
	}
	// 没开弯曲矫正：只开清理时原来的网格不动；转了方向、改了纠斜的要重测。
	f = &fakeDetector{grid: fresh}
	if got = Merge(cur, Ops{Despeckle: level("small")}, 1000, 600, imagehdr.ColorColor, f); !got.Dewarp.same(old) || len(f.calls) != 0 {
		t.Fatalf("只开清理：网格 %+v，调用 %v", got.Dewarp, f.calls)
	}
	for name, ops := range map[string]Ops{"转 90°": {Rotate: 90}, "纠斜": {Deskew: true}} {
		f = &fakeDetector{grid: fresh, angle: -2.4, angleOK: true}
		got = Merge(cur, ops, 1000, 600, imagehdr.ColorColor, f)
		if !got.Dewarp.same(fresh) || !strings.Contains(strings.Join(f.calls, ","), "dewarp") {
			t.Errorf("%s 后应重测：网格 %+v，调用 %v", name, got.Dewarp, f.calls)
		}
	}
	// 纠斜测出的和原来一样：不重测。
	f = &fakeDetector{grid: fresh, angle: 1.5, angleOK: true}
	if got = Merge(cur, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, f); !got.Dewarp.same(old) || !Same(got, cur) {
		t.Fatalf("纠斜角度没变：%+v", got)
	}
	// 网格去留只在 Merge 里定：RotateSettings 原样留着，转了方向、改了纠斜角度的算对不上（DewarpStale）。
	if !RotateSettings(cur, 180, 1000, 600).Dewarp.same(old) || !DewarpStale(cur, 270, 1.5) || !DewarpStale(cur, 90, 0) ||
		DewarpStale(cur, 90, 1.5) || DewarpStale(Settings{Rotate: 90}, 0, 3) {
		t.Fatal("DewarpStale 不对")
	}
	// 比较：网格按值、书脊阴影。
	b := cur.clone()
	b.Dewarp.DY[0] = 9
	if Same(cur, b) || !Same(cur, cur.clone()) {
		t.Fatal("网格按值比")
	}
	b = cur.clone()
	b.Spine = true
	if Same(cur, b) {
		t.Fatal("书脊阴影不一样")
	}
	// 纠斜的角度、网格变了（M14-4a）：原来自动测出的裁剪框、擦除框按新的图重测（裁剪的方式不变；手画的擦除框留着），
	// 手画的裁剪框不动；几何没变时不测。
	auto := Settings{Rotate: 90, Deskew: &Deskew{Angle: 1.5, Auto: true}, Dewarp: old,
		Crop:  &Crop{X: 1, Y: 2, W: 300, H: 400, Mode: CropFill, Auto: true},
		Erase: []EraseBox{{X: 5, Y: 5, W: 9, H: 9, Auto: true}, {X: 50, Y: 50, W: 5, H: 5}}}
	hole := EraseBox{X: 20, Y: 30, W: 8, H: 8}
	f = &fakeDetector{angle: -2.4, angleOK: true, grid: fresh, box: &Crop{X: 3, Y: 4, W: 200, H: 300}, holes: []EraseBox{hole}}
	got = Merge(auto, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, f)
	hole.Auto = true
	if strings.Join(f.calls, ",") != "deskew,dewarp,crop,holes" || !f.gridSeen.same(fresh) || f.cropTilt != -2.4 ||
		*got.Crop != (Crop{X: 3, Y: 4, W: 200, H: 300, Mode: CropFill, Auto: true}) ||
		!slices.Equal(got.Erase, []EraseBox{{X: 50, Y: 50, W: 5, H: 5}, hole}) {
		t.Fatalf("纠斜变了：%+v，调用 %v", got, f.calls)
	}
	// 只有网格变了（开了弯曲矫正）也重测；找不到框时原来的留着。
	f = &fakeDetector{grid: fresh}
	if got = Merge(auto, Ops{Dewarp: true}, 1000, 600, imagehdr.ColorColor, f); strings.Join(f.calls, ",") != "dewarp,crop,holes" ||
		*got.Crop != *auto.Crop || !sameBoxes(got.Erase, auto.Erase) {
		t.Fatalf("网格变了、找不到框：%+v，调用 %v", got, f.calls)
	}
	// 几何没变：不测；手画的裁剪框、只有手画的擦除框：不测。
	f = &fakeDetector{grid: old.clone(), angle: 1.5, angleOK: true}
	if Merge(auto, Ops{Deskew: true, Dewarp: true}, 1000, 600, imagehdr.ColorColor, f); strings.Join(f.calls, ",") != "deskew,dewarp" {
		t.Fatalf("几何没变不该重测框：%v", f.calls)
	}
	manual := auto.clone()
	manual.Crop.Auto, manual.Erase = false, manual.Erase[1:]
	f = &fakeDetector{angle: -2.4, angleOK: true, grid: fresh, box: &Crop{X: 3, Y: 4, W: 200, H: 300}}
	if got = Merge(manual, Ops{Deskew: true}, 1000, 600, imagehdr.ColorColor, f); strings.Join(f.calls, ",") != "deskew,dewarp" ||
		*got.Crop != *manual.Crop {
		t.Fatalf("手画的框不该重测：%+v，调用 %v", got, f.calls)
	}

	ops, err := ParseOps(json.RawMessage(`{"dewarp":true,"spine":true}`))
	if err != nil || !ops.Dewarp || !ops.Spine {
		t.Fatalf("ParseOps：%+v %v", ops, err)
	}
	if _, err := ParseOps(json.RawMessage(`{"dewarp":false,"spine":null}`)); err == nil {
		t.Fatal("一项都没开")
	}
}

// 内存估算（M14-4a）：弯曲矫正、书脊阴影不多算一份（Render 每一步只同时留两张图）。
func TestEstimateDewarp(t *testing.T) {
	s, err := plainEnv.Open(samplesDir + "/jpeg-rgb.jpg")
	if err != nil {
		t.Fatal(err)
	}
	base := Settings{Rotate: 90, Deskew: &Deskew{Angle: 2}}
	full := base
	full.Dewarp, full.Spine = &Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, 0, 10}}, true
	out := OutputFor(s.Info, base)
	if a, b := s.Estimate(out, base), s.Estimate(out, full); a != b {
		t.Fatalf("开了弯曲矫正、书脊阴影估 %d 字节，没开 %d", b, a)
	}
}
