package imageedit

import (
	"bytes"
	"context"
	"math"
	"math/rand"
	"path/filepath"
	"runtime"
	"testing"

	"doclite/imaging/imagehdr"
)

// blurBox 是测试用的模糊（3×3 平均做两遍，约 σ 1.15 像素），模拟扫描的模糊。
func blurBox(r *Raster) *Raster {
	for range 2 {
		out := newRaster(r.W, r.H, r.Ch)
		for y := 0; y < r.H; y++ {
			for x := 0; x < r.W; x++ {
				for c := 0; c < r.Ch; c++ {
					s, n := 0, 0
					for dy := -1; dy <= 1; dy++ {
						for dx := -1; dx <= 1; dx++ {
							xx, yy := min(max(x+dx, 0), r.W-1), min(max(y+dy, 0), r.H-1)
							s += int(r.Pix[(yy*r.W+xx)*r.Ch+c])
							n++
						}
					}
					out.Pix[(y*r.W+x)*r.Ch+c] = byte((s + n/2) / n)
				}
			}
		}
		r = out
	}
	return r
}

// 锐化：字边变陡、细笔画变实；纸面的颗粒（小于阈值）不动；不比纸更白（不出白边）；彩色只加亮度（R−G、G−B 不变，
// 不出彩边）；1 位黑白的原图开不开一样；多线程和单线程的结果一样。
func TestSharpen(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	// 灰度：纸 235 加 ±3 的颗粒，左边一条粗竖笔（宽 10）、右边一条细横笔（高 2），都是 30，模糊过。
	g := newRaster(120, 600, 1)
	for i := range g.Pix {
		g.Pix[i] = byte(235 + rng.Intn(7) - 3)
	}
	rect(g, 30, 20, 40, 580, 30)
	rect(g, 60, 300, 110, 302, 30)
	g = blurBox(g)
	paperMax := 0
	for _, v := range g.Pix {
		paperMax = max(paperMax, int(v))
	}
	grad := func(r *Raster) int { // 粗笔左边的最大台阶
		best := 0
		for x := 20; x < 35; x++ {
			best = max(best, int(px(r, x, 200, 0))-int(px(r, x+1, 200, 0)))
		}
		return best
	}
	for _, lv := range []string{"small", "medium", "large"} {
		s := sharpen(g, false, lv, 300, 1)
		if grad(s) <= grad(g)+5 {
			t.Errorf("%s：字边的台阶 %d → %d，没变陡", lv, grad(g), grad(s))
		}
		if px(s, 85, 301, 0) >= px(g, 85, 301, 0) {
			t.Errorf("%s：细笔画 %d → %d，没变实", lv, px(g, 85, 301, 0), px(s, 85, 301, 0))
		}
		for y := 0; y < g.H; y++ {
			for x := 0; x < g.W; x++ {
				if v := px(s, x, y, 0); int(v) > paperMax || (x >= 75 && x <= 115 && (y < 280 || y > 322) && v != px(g, x, y, 0)) {
					t.Fatalf("%s：(%d, %d) %d → %d（纸面不该变，不该比纸白）", lv, x, y, px(g, x, y, 0), v)
				}
			}
		}
	}

	// 彩色：黄纸上的红章（模糊过），锐化后每个像素 R−G、G−B 不变（没碰到 0、255 时）。
	c := plain(80, 80, 240, 228, 190)
	rect(c, 20, 20, 60, 60, 205, 40, 50)
	c = blurBox(c)
	s := sharpen(c, false, "large", 300, 1)
	changed := 0
	for i := 0; i < len(s.Pix); i += 3 {
		p, q := s.Pix[i:i+3], c.Pix[i:i+3]
		if p[0] != q[0] {
			changed++
		}
		if p[0] == 255 || p[0] == 0 || p[2] == 0 || p[2] == 255 {
			continue
		}
		if int(p[0])-int(p[1]) != int(q[0])-int(q[1]) || int(p[1])-int(p[2]) != int(q[1])-int(q[2]) {
			t.Fatalf("彩色：%v → %v，颜色变了", q, p)
		}
	}
	if changed == 0 {
		t.Fatal("彩色：一个像素都没变")
	}

	// 多线程和单线程一样（高 600，分成几段）。
	a := sharpen(g, false, "medium", 300, 1)
	old := runtime.GOMAXPROCS(1)
	b := sharpen(g, false, "medium", 300, 1)
	runtime.GOMAXPROCS(old)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("多线程和单线程的结果不一样")
	}

	// 1 位黑白的原图不锐化：纠斜后边上有灰色，开不开二值化，开了锐化结果都一样。
	path := filepath.Join(samplesDir, "bmp-1bit.bmp")
	for _, st := range []Settings{{Deskew: &Deskew{Angle: 3}}, {Deskew: &Deskew{Angle: 3}, Binarize: &Binarize{Threshold: 100}}} {
		p0, err := plainEnv.Generate(context.Background(), path, st, GenerateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		st.Sharpen = level("large")
		p1, err := plainEnv.Generate(context.Background(), path, st, GenerateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(p0.Data, p1.Data) {
			t.Fatalf("1 位黑白的原图开了锐化，结果变了（%+v）", st)
		}
	}
}

// 纸挨着涂白（255）的地方：纸那一侧不起暗线（纸比白的暗不到四分之一时不过冲，只剩颗粒被拉到 3×3 最暗的那一级）；
// 同一张图上的字照样锐化。
func TestSharpenWhiteEdge(t *testing.T) {
	for _, noise := range []int{0, 3} {
		for _, paper := range []int{235, 220, 200} {
			rng := rand.New(rand.NewSource(1))
			g := newRaster(400, 200, 1)
			for i := range g.Pix {
				g.Pix[i] = byte(paper + rng.Intn(2*noise+1) - noise)
			}
			rect(g, 60, 40, 64, 160, 30) // 一条竖笔
			g = blurBox(g)
			rect(g, 200, 0, 400, 200, 255) // 右半涂白（在扫描的模糊之后，框边是硬的）
			s := sharpen(g, false, "large", 600, 1)
			for x := 197; x <= 199; x++ {
				d := 0
				for y := 0; y < g.H; y++ {
					d += int(px(s, x, y, 0)) - int(px(g, x, y, 0))
				}
				// 颗粒 ±3 时最多约 −2.5（改之前是 −6.4、−14.7、−22.5）；没有颗粒时一点都不变。
				if mean := float64(d) / float64(g.H); mean < -3 || (noise == 0 && d != 0) {
					t.Errorf("颗粒 %d、纸 %d：涂白左边第 %d 列平均变了 %.1f", noise, paper, 200-x, mean)
				}
			}
			if px(s, 61, 100, 0) >= px(g, 61, 100, 0) {
				t.Errorf("颗粒 %d、纸 %d：竖笔没加深（%d → %d）", noise, paper, px(g, 61, 100, 0), px(s, 61, 100, 0))
			}
		}
	}
}

// σ 按 DPI 换算：200 dpi 及以上（含没写的）不变，低于 200 的按 200（标成 72、96 dpi 的图也起作用）；缩得很小的预览上
// σ 不到 0.25 像素时不锐化（原样返回）。
func TestSharpenSigma(t *testing.T) {
	for name, lv := range sharpenLevels {
		for _, dpi := range []int{0, 200, 300, 600} {
			want := int(math.Round(lv.sigmaMM * pxPerMM(dpi, 0.5) * 16))
			if got := sharpenSigma16(lv, dpi, 0.5); got != want {
				t.Errorf("%s %d dpi：σ×16 = %d，应为 %d", name, dpi, got, want)
			}
		}
		for _, dpi := range []int{72, 96, 150} {
			if got, want := sharpenSigma16(lv, dpi, 1), sharpenSigma16(lv, 200, 1); got != want {
				t.Errorf("%s %d dpi：σ×16 = %d，应同 200 dpi 的 %d", name, dpi, got, want)
			}
		}
	}
	rng := rand.New(rand.NewSource(2))
	g := newRaster(200, 200, 1)
	for i := range g.Pix {
		g.Pix[i] = byte(235 + rng.Intn(5) - 2)
	}
	rect(g, 50, 50, 54, 150, 30)
	g = blurBox(g)
	for _, lv := range []string{"small", "medium", "large"} {
		if s := sharpen(g, false, lv, 72, 1); bytes.Equal(s.Pix, g.Pix) {
			t.Errorf("%s：72 dpi 的图锐化没起作用", lv)
		}
	}
	if s := sharpen(g, false, "large", 300, 0.1); s != g {
		t.Error("σ 太小（缩得很小的预览）应原样返回")
	}
}

// 窄图（宽不到核的直径，横向模糊全走靠边的算法）和把左右两边的列重复 rad 遍、加宽后的图上同一位置的结果一样（靠边的
// 和中间的两种算法一致）；彩色的就地改（owned）和写新图一样。
func TestSharpenNarrow(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	const pad = 12 // ≥ 600 dpi 时 large 的半径 10
	for w := 3; w <= 24; w++ {
		for _, ch := range []int{1, 3} {
			g := newRaster(w, 150, ch)
			for i := range g.Pix {
				g.Pix[i] = byte(200 + rng.Intn(40))
			}
			rect(g, w/3, 20, w/3+1, 130, 40)
			wide := newRaster(w+2*pad, g.H, ch)
			for y := 0; y < g.H; y++ {
				for x := 0; x < wide.W; x++ {
					sx := min(max(x-pad, 0), w-1)
					copy(wide.Pix[(y*wide.W+x)*ch:][:ch], g.Pix[(y*w+sx)*ch:])
				}
			}
			for _, lv := range []string{"small", "large"} {
				s, sw := sharpen(g, false, lv, 600, 1), sharpen(wide, false, lv, 600, 1)
				for y := 0; y < g.H; y++ {
					if !bytes.Equal(s.Pix[y*w*ch:(y+1)*w*ch], sw.Pix[(y*wide.W+pad)*ch:][:w*ch]) {
						t.Fatalf("宽 %d、%d 通道、%s：第 %d 行和加宽的图不一样", w, ch, lv, y)
					}
				}
				if ch == 3 {
					in := &Raster{W: g.W, H: g.H, Ch: 3, Pix: bytes.Clone(g.Pix)}
					if o := sharpen(in, true, lv, 600, 1); o != in || !bytes.Equal(o.Pix, s.Pix) {
						t.Fatalf("宽 %d、%s：彩色就地改和写新图不一样", w, lv)
					}
				}
			}
		}
	}
}

// sharpen 参数：settings、批量 ops 接受三档，Same 比较它，WithCleanup 写进去。
func TestSharpenSettings(t *testing.T) {
	st, err := ParseSettings([]byte(`{"rotate":0,"sharpen":"medium"}`))
	if err != nil || st.Sharpen == nil || *st.Sharpen != "medium" {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := ParseSettings([]byte(`{"sharpen":"huge"}`)); err == nil {
		t.Fatal("不认识的档应该报错")
	}
	ops, err := ParseOps([]byte(`{"sharpen":"small"}`))
	if err != nil || ops.Sharpen == nil || *ops.Sharpen != "small" {
		t.Fatalf("%+v %v", ops, err)
	}
	merged := WithCleanup(Settings{}, ops, imagehdr.ColorColor)
	if merged.Sharpen == nil || *merged.Sharpen != "small" || Same(merged, Settings{}) || !Same(merged, merged.clone()) {
		t.Fatalf("合并后 %+v", merged)
	}
	ops2, _ := EditOps(merged, "")
	if !bytes.Contains(ops2, []byte(`"sharpen":"small"`)) {
		t.Fatalf("edit_ops 里没有 sharpen：%s", ops2)
	}

	// 1 位黑白的原图：锐化、背景白化、书脊阴影（和灰度）对它没有效果，批量不写，参数没变化（跳过）；去噪点、亮度对比度、
	// 二值化照写。原来就有的不动。
	all := Ops{Spine: true, Whiten: level("large"), Sharpen: level("large"), Grayscale: true}
	cur := Settings{Rotate: 90, Whiten: level("small")}
	if got := Merge(cur, all, 1000, 600, imagehdr.ColorBW, &fakeDetector{}); !Same(got, cur) || *got.Whiten != "small" ||
		got.Sharpen != nil || got.Spine || got.Grayscale {
		t.Fatalf("1 位黑白的原图合并后 %+v", got)
	}
	if got := Merge(cur, all, 1000, 600, imagehdr.ColorGray, &fakeDetector{}); *got.Whiten != "large" ||
		*got.Sharpen != "large" || !got.Spine || got.Grayscale {
		t.Fatalf("灰度原图合并后 %+v", got)
	}
	eff := Ops{Despeckle: level("small"), Adjust: &Adjust{Contrast: 20}, Binarize: &Binarize{}, Sharpen: level("small")}
	if got := Merge(Settings{}, eff, 1000, 600, imagehdr.ColorBW, &fakeDetector{}); got.Despeckle == nil || got.Adjust == nil ||
		got.Binarize == nil || got.Sharpen != nil {
		t.Fatalf("1 位黑白的原图：有效果的几项要写 %+v", got)
	}
}
