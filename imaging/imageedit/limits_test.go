package imageedit

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// 资源的上界（M19-5 审查）：离谱的 DPI、极宽极高的图、密密麻麻的小点，内存要在估算以内、时间有界；正常的图结果不变。

// allocated 是 fn 分配的字节数（runtime 的累计分配）。
func allocated(fn func()) int64 {
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	fn()
	runtime.ReadMemStats(&m1)
	return int64(m1.TotalAlloc - m0.TotalAlloc)
}

// 算法用的 DPI 封顶（MaxAlgorithmDPI）：写着上千万 dpi 的图很快做完，结果和写 MaxAlgorithmDPI 的一样；不超过的（含没写的）
// 照旧。
func TestAlgorithmDPI(t *testing.T) {
	if pxPerMM(10_160_000, 1) != pxPerMM(MaxAlgorithmDPI, 1) || pxPerMM(0, 1) != pxPerMM(defaultDPI, 1) ||
		pxPerMM(600, 0.5) != 600/25.4*0.5 {
		t.Fatal("pxPerMM 的封顶不对")
	}
	src := plain(600, 600, 230)
	for i := range src.Pix {
		src.Pix[i] = byte(200 + (i*7919)%41) // 纸纹
	}
	for y := 0; y < 600; y += 12 {
		rect(src, 0, y, 600, y+2, 40)
		rect(src, (y*7)%590, (y*3)%590, (y*7)%590+2, (y*3)%590+2, 50) // 零星的小点
	}
	st := Settings{Despeckle: level("large"), Whiten: level("large"), Sharpen: level("large")}
	render := func(dpi int) []byte {
		info := imagehdr.Info{Width: 600, Height: 600, DPI: dpi, ColorMode: imagehdr.ColorGray}
		start := time.Now()
		out, _, err := plainEnv.Render(src, st, info, false)
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("DPI %d：用了 %v", dpi, d)
		}
		return out.Pix
	}
	if !bytes.Equal(render(10_160_000), render(MaxAlgorithmDPI)) {
		t.Error("DPI 1016 万和 MaxAlgorithmDPI 的结果应当一样")
	}
	if bytes.Equal(render(300), render(MaxAlgorithmDPI)) {
		t.Error("300 dpi 应当和封顶的不一样（尺寸按毫米换算）")
	}
}

// 锐化每段的缓冲（sharpenBuffers）：极宽很矮、极高很窄、封顶的 DPI，实际分配的（除了输出的图）不超过它；段的行数按这一段的行数
// （极宽、3 行高的图不再按 64 行分配）。正常的 A4、A3 在固定余量里（估算不变）。
func TestSharpenBuffers(t *testing.T) {
	for _, c := range []struct {
		w, h, dpi int
		level     string
	}{
		{2_000_000, 3, 0, "large"}, {3, 2_000_000, 0, "large"}, {200_000, 70, 300, "medium"}, {3000, 2000, MaxAlgorithmDPI, "large"},
		{2480, 3508, 300, "large"},
	} {
		r := newRaster(c.w, c.h, 1)
		var out *Raster
		got := allocated(func() { out = sharpen(r, false, c.level, c.dpi, 1) }) - int64(len(out.Pix))
		want := sharpenBuffers(c.w, c.h, c.level, c.dpi)
		if got > want+256<<10 { // 256 KiB：查找表、核、goroutine 之类的零碎（在估算的固定余量里）
			t.Errorf("%d×%d %d dpi：锐化分配了 %d 字节，估算 %d", c.w, c.h, c.dpi, got, want)
		}
	}
	if b := sharpenBuffers(3508, 4961, "large", 300); 2*b > 16<<20 {
		t.Errorf("A3 300 dpi：%d 字节，超出了固定余量", b)
	}
	if sharpenBuffers(2_000_000, 3, "large", 0) > 2_000_000*2*2*16 {
		t.Error("3 行高的图不该按 64 行算")
	}
}

// 弯曲矫正的缓冲（dewarpBuffers）：极宽、极高的图实际分配的（除了输出的图）不超过它；A3 在固定余量里。
func TestDewarpBuffers(t *testing.T) {
	d := &Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, 0, -10}}
	for _, c := range [][2]int{{2_000_000, 3}, {3, 2_000_000}, {3508, 4961}} {
		r := newRaster(c[0], c[1], 1)
		var out *Raster
		got := allocated(func() { out = dewarp(r, d) }) - int64(len(out.Pix))
		if want := dewarpBuffers(c[0], c[1], d.Cols); got > want+256<<10 {
			t.Errorf("%d×%d：弯曲矫正分配了 %d 字节，估算 %d", c[0], c[1], got, want)
		}
	}
	if b := dewarpBuffers(3508, 4961, 25); 2*b > 16<<20 {
		t.Errorf("A3：%d 字节，超出了固定余量", b)
	}
}

// 章框按段存（sealZones）：200 万行高的图、20 个一样的整图框，换过去只分配几 KB（以前每行一个切片、每行 append 20 次）；
// 每行的区间和按行算的一样。
func TestSealZonesBands(t *testing.T) {
	const w, h = 3, 2_000_000
	info := imagehdr.Info{Width: w, Height: h, ColorMode: imagehdr.ColorColor}
	same := make([]SealBox, MaxSeals)
	for i := range same {
		same[i] = SealBox{X: 0, Y: 0, W: w, H: h}
	}
	var z *sealZones
	if got := allocated(func() { z = (Settings{Seals: same}).sealZonesAt(info, w, h) }); got > 64<<10 {
		t.Errorf("换章框分配了 %d 字节", got)
	}
	if len(z.ys) != 1 || z.h != h || len(z.row(0)) != 1 || z.row(h - 1)[0] != [2]int{0, w} || z.row(h) != nil {
		t.Fatalf("段 %v，第 0 行 %v", z.ys, z.row(0))
	}
	// 几个交错的框：每行的区间同逐个框算。
	info = imagehdr.Info{Width: 100, Height: 80, ColorMode: imagehdr.ColorColor}
	boxes := []SealBox{{X: 10, Y: 5, W: 20, H: 30}, {X: 25, Y: 20, W: 30, H: 10}, {X: 70, Y: 30, W: 10, H: 40}, {X: 10, Y: 5, W: 20, H: 30}}
	z = (Settings{Seals: boxes}).sealZonesAt(info, 100, 80)
	for y := range 80 {
		var want [][2]int
		for _, b := range boxes {
			if b.Y <= y && y < b.Y+b.H {
				want = append(want, [2]int{b.X, b.X + b.W})
			}
		}
		want = mergeSpans(want)
		if got := z.row(y); len(got) != len(want) || (len(got) > 0 && !equalSpans(got, want)) {
			t.Errorf("第 %d 行：%v，应为 %v", y, got, want)
		}
	}
}

func equalSpans(a, b [][2]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// 去噪点的上限：撒盐一样密的点（每 4 个像素一块）不去噪点、图不变，很快做完、分配有界（块号的表之外只有临时块号的上限那么多
// 记录）；比上限稀的点照常去；检查的量超过上限时停下（只去了一部分）。
func TestDespeckleLimits(t *testing.T) {
	salt := plain(1200, 1200, 235)
	for y := 0; y < 1200; y += 2 {
		for x := 0; x < 1200; x += 2 {
			salt.Pix[y*1200+x] = 30
		}
	}
	orig := bytes.Clone(salt.Pix)
	bg := estimateBackground(salt, pxPerMM(300, 1))
	var why string
	start := time.Now()
	got := allocated(func() { why = despeckle(salt, bg, despeckleMM["large"]*pxPerMM(300, 1), pxPerMM(300, 1), nil) })
	labels := int64(4 * 1200 * 1200)
	if why == "" || !bytes.Equal(salt.Pix, orig) || time.Since(start) > 2*time.Second {
		t.Errorf("撒盐的图：%q，图变了 %v，用了 %v", why, !bytes.Equal(salt.Pix, orig), time.Since(start))
	}
	if limit := labels + 80*int64(1200*1200/despeckleBlobArea) + 1<<20; got > limit {
		t.Errorf("撒盐的图分配了 %d 字节，应不超过 %d", got, limit)
	}
	// 稀的点（每 12 像素一个 1 像素的点，孤立）：照常去掉。
	sparse := plain(600, 600, 235)
	for y := 6; y < 600; y += 40 {
		for x := 6; x < 600; x += 40 {
			sparse.Pix[y*600+x] = 30
		}
	}
	mm := pxPerMM(300, 1)
	if why := despeckle(sparse, estimateBackground(sparse, mm), despeckleMM["small"]*mm, mm, nil); why != "" || sparse.Pix[6*600+6] < 200 {
		t.Errorf("稀的点：%q，(6,6) = %d", why, sparse.Pix[6*600+6])
	}
	// 封顶的 DPI、每 12 像素一个点：每个候选要看周围约 190×190 的范围，检查的量超过上限，停下。
	dense := plain(600, 600, 235)
	for y := 6; y < 600; y += 12 {
		for x := 6; x < 600; x += 12 {
			dense.Pix[y*600+x] = 30
		}
	}
	mm = pxPerMM(MaxAlgorithmDPI, 1)
	if why := despeckle(dense, estimateBackground(dense, mm), despeckleMM["large"]*mm, mm, nil); why == "" {
		t.Error("检查的量超过上限时应当停下")
	}
}

// 估算（Source.Estimate）覆盖和边长成正比的缓冲：极宽、很矮的灰度 PNG 开锐化、弯曲矫正、二值化、背景白化时，整张生成实际分配的不超过估算；A4 的
// 估算不受影响（见 TestEstimate* 和 M19-1 的对照）。
func TestEstimateLines(t *testing.T) {
	dir := t.TempDir()
	const w, h = 1_000_000, 3
	img := image.NewGray(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(200 + i%40)
	}
	path := filepath.Join(dir, "wide.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	env := NewEnv(EnvConfig{Memory: membudget.New(1 << 40)})
	src, err := env.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []Settings{
		{Sharpen: level("large")},
		{Dewarp: &Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, 0, -10}}},
		{Dewarp: &Dewarp{Cols: 2, Rows: 2, DY: []int{10, 0, 0, -10}}, Sharpen: level("small"), Rotate: 180},
		{Binarize: &Binarize{}},
		{Whiten: level("medium")},
	} {
		need := src.Estimate(OutputFor(src.Info, st), st)
		var p *Product
		got := allocated(func() { p, err = env.Generate(t.Context(), path, st, GenerateOptions{}) })
		if err != nil {
			t.Fatal(err)
		}
		if got > need {
			t.Errorf("%+v：生成分配了 %d 字节，估算 %d", st, got, need)
		}
		_ = p
	}
}
