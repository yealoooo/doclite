package imageedit

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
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
func bentPage(seed int64, bend func(x, y float64) float64) *raster.Raster {
	r := testkit.Plain(1000, 1400, 245)
	rng := rand.New(rand.NewSource(seed))
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 34; cell++ {
			x, y := 40+cell*26, 100+line*44
			if cell > 0 && cell%9 == 4 {
				testkit.Rect(r, x+1, y+17+int(math.Round(bend(float64(x+3), float64(y+19)))), x+6,
					y+22+int(math.Round(bend(float64(x+3), float64(y+19)))), 20)
				continue
			}
			testkit.Hanzi(r, x, y+int(math.Round(bend(float64(x+11), float64(y+11)))), rng)
		}
	}
	return r
}

// 生成：已知网格把按它弯过的横线拉直；位移全是 0 的网格同不矫正；挪出图的地方是白的。
func TestDewarpRender(t *testing.T) {
	d := &Dewarp{Cols: 5, Rows: 3, DY: []int{0, 100, 250, 100, 0, 0, 50, 120, 50, 0, 0, -80, -200, -80, 0}}
	const w, h = 400, 300
	src := testkit.Plain(w, h, 250)
	for _, y0 := range []float64{40, 150, 260} {
		for x := 0; x < w; x++ {
			// 生成的图上 (x, y0) 取原图 (x, y0 + D)：把线画在 y0 + D 处，拉直后就在 y0。
			y := int(math.Round(y0 + gridShift(d, w, h, float64(x), y0)))
			testkit.Rect(src, x, y, x+1, y+2, 0)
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
	down := dewarp(testkit.Plain(w, h, 0), &Dewarp{Cols: 2, Rows: 2, DY: []int{-300, -300, -300, -300}})
	if px(down, w/2, 3, 0) != 255 || px(down, w/2, 12, 0) != 0 {
		t.Fatalf("挪出图的地方是 %d，图里是 %d", px(down, w/2, 3, 0), px(down, w/2, 12, 0))
	}
	// 同一个网格在缩小一半的图上按比例挪：线也在 y0/2。
	half := dewarp(raster.Downscale(src, w/2, h/2), d)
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

// 检测：画的书页在书脊（左边）旁弯了，测出的网格和画的位移差不到 2 像素，按它生成后行是直的；没弯的、弯得很少的、
// 歪了一点没弯的、竖排、空白、每行各弯各的页测不出（看是哪一条挡的）。弯页歪着、没纠斜：不超过 0.3° 的倾斜
// 一起拉平，更歪的只拉弯、不错切。
func TestDetectDewarp(t *testing.T) {
	bend := func(x, y float64) float64 { return 22 * math.Exp(-x/150) * (y - 650) / 650 }
	page := bentPage(1, bend)
	g := detectDewarp(page)
	if g == nil {
		t.Fatal("弯的页没测出")
	}
	if g.Cols*g.Rows > maxDewarpPoints || len(g.DY) != g.Cols*g.Rows {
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
		img  *raster.Raster
		why  []string
	}{
		{"没弯的", bentPage(2, func(x, y float64) float64 { return 0 }), []string{dewarpStraight}},
		{"弯得很少（不到 0.25 个字高）", bentPage(7, func(x, y float64) float64 { return 8 * math.Exp(-x/150) * (y - 650) / 650 }),
			[]string{dewarpStraight}},
		{"歪 0.25°", deskew(bentPage(3, func(x, y float64) float64 { return 0 }), 0.25), []string{dewarpStraight}},
		{"竖排", testkit.DocPage(true, 4), []string{dewarpBadPitch, dewarpFewLines}},
		{"空白", testkit.Plain(1000, 1400, 240), []string{dewarpNoText, dewarpFewBlobs}},
		{"每行各弯各的", bentPage(6, func(x, y float64) float64 { return 10 * math.Sin(x/90+phase[int(y-100)/44]) }),
			[]string{dewarpUneven, dewarpPoorFit, dewarpOutliers}},
	} {
		g, why := dewarpDetail(tc.img)
		if g != nil || !slices.Contains(tc.why, why) {
			t.Errorf("%s的页：网格 %v，原因 %q，应为 %q", tc.name, g, why, tc.why)
		}
	}
	// 弯页歪着、没纠斜：网格里整页的错切 = 加回去的倾斜，只有不超过 0.3° 时才有。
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

// 页边不外推：字只在右边七成，弯在字的左头；网格在字左边（页边）拉平，不顺着弯往外延；有字的地方照样拉直。
func TestDewarpNoExtrapolation(t *testing.T) {
	bend := func(x, y float64) float64 { return 22 * math.Exp(-(x-250)/150) * (y - 650) / 650 }
	r := testkit.Plain(1000, 1400, 245)
	rng := rand.New(rand.NewSource(8))
	for line := 0; line < 26; line++ {
		for cell := 0; cell < 26; cell++ {
			x, y := 250+cell*26, 100+line*44
			testkit.Hanzi(r, x, y+int(math.Round(bend(float64(x+11), float64(y+11)))), rng)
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

// 内存估算：弯曲矫正、书脊阴影不多算一份（Render 每一步只同时留两张图）。
func TestEstimateDewarp(t *testing.T) {
	s, err := plainEnv.Open(testkit.SamplesDir + "/jpeg-rgb.jpg")
	if err != nil {
		t.Fatal(err)
	}
	base := Settings{Rotate: 90, Deskew: &Deskew{Angle: 2}}
	full := base
	full.Dewarp, full.Spine = &Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, 0, 10}}, true
	out := OutputFor(s.Info, base)
	if a, b := s.estimate(out, base), s.estimate(out, full); a != b {
		t.Fatalf("开了弯曲矫正、书脊阴影估 %d 字节，没开 %d", b, a)
	}
}
