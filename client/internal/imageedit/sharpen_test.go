package imageedit

import (
	"bytes"
	"context"
	"math/rand"
	"path/filepath"
	"runtime"
	"testing"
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
// 不出彩边）；1 位黑白的原图没开二值化时开不开一样；多线程和单线程的结果一样。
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
	mm := pxPerMM(300, 1)
	for _, lv := range []string{"small", "medium", "large"} {
		s := &Raster{W: g.W, H: g.H, Ch: 1, Pix: bytes.Clone(g.Pix)}
		sharpen(s, lv, mm)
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
	s := &Raster{W: c.W, H: c.H, Ch: 3, Pix: bytes.Clone(c.Pix)}
	sharpen(s, "large", mm)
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
	a := &Raster{W: g.W, H: g.H, Ch: 1, Pix: bytes.Clone(g.Pix)}
	sharpen(a, "medium", mm)
	old := runtime.GOMAXPROCS(1)
	b := &Raster{W: g.W, H: g.H, Ch: 1, Pix: bytes.Clone(g.Pix)}
	sharpen(b, "medium", mm)
	runtime.GOMAXPROCS(old)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("多线程和单线程的结果不一样")
	}

	// 1 位黑白的原图：没开二值化时开不开锐化一样。
	path := filepath.Join(samplesDir, "bmp-1bit.bmp")
	st := Settings{Deskew: &Deskew{Angle: 3}}
	p0, err := Generate(context.Background(), path, st, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	st.Sharpen = level("large")
	p1, err := Generate(context.Background(), path, st, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p0.Data, p1.Data) {
		t.Fatal("1 位黑白的原图开了锐化，结果变了")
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
	merged := WithCleanup(Settings{}, ops, true)
	if merged.Sharpen == nil || *merged.Sharpen != "small" || Same(merged, Settings{}) || !Same(merged, merged.clone()) {
		t.Fatalf("合并后 %+v", merged)
	}
	ops2, _ := EditOps(merged, "")
	if !bytes.Contains(ops2, []byte(`"sharpen":"small"`)) {
		t.Fatalf("edit_ops 里没有 sharpen：%s", ops2)
	}
}
