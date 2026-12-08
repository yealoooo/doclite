package imageedit

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// shadedTextPage 是 600×800 的灰度页（300 dpi）：纸 230，左边 240 像素慢慢暗下去（书脊、折缝的阴影，最左边 100）；几行"字"
// （3 像素宽的横竖笔画，深浅是当地纸色的 1/4，阴影里也有），一条 1 像素宽的细线，一个孤立的 1 像素黑点 (400, 400)，
// 一块 200×200 的实心深色块（比 2 mm 的窗口大得多）。
func shadedTextPage() *raster.Raster {
	r := raster.New(600, 800, 1)
	paper := func(x int) int {
		if x >= 240 {
			return 230
		}
		d := 240 - x
		return 230 - 130*d*d/(240*240)
	}
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			r.Pix[y*r.W+x] = byte(paper(x))
		}
	}
	ink := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				r.Pix[y*r.W+x] = byte(paper(x) / 4)
			}
		}
	}
	for _, y := range []int{60, 140, 220} {
		for i := 0; i < 14; i++ {
			x := 20 + i*40
			ink(x, y, x+24, y+3)     // 横
			ink(x+10, y, x+13, y+30) // 竖
			ink(x, y+27, x+24, y+30) // 横
		}
	}
	ink(300, 300, 301, 450) // 细线
	r.Pix[400*r.W+400] = 60
	testkit.Rect(r, 300, 500, 500, 700, 40)
	return r
}

// 自动二值化：阴影变白（整页一个阈值时阴影是黑的，这一步要修的就是它），阴影里、亮处的字都是黑的、笔画完整，1 像素的
// 细线不断；孤立的 1 像素黑点不要；比窗口大的实心深色块不被掏空；结果只有黑白；同一输入两次、单线程和多线程结果逐字节一样；
// 返回的阈值是整页一个阈值的等价值（手动用它就是整页一个阈值的结果）。
func TestBinarizeLocal(t *testing.T) {
	src := shadedTextPage()
	keep := bytes.Clone(src.Pix)
	info := imagehdr.Info{Width: src.W, Height: src.H, DPI: 300, ColorMode: imagehdr.ColorGray}
	st := Settings{Binarize: &Binarize{}}
	out, thr, err := plainEnv.Render(src, st, info, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(src.Pix, keep) {
		t.Fatal("输入被改了")
	}
	for _, v := range out.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("有灰色 %d", v)
		}
	}
	if darkest(out, 0, 300, 240, 450) != 255 {
		t.Error("阴影里没有字的地方应当全白")
	}
	for _, y := range []int{60, 140, 220} {
		for i := 0; i < 14; i++ {
			x := 20 + i*40
			if lightest(out, x, y, x+24, y+3) != 0 || lightest(out, x+10, y, x+13, y+30) != 0 || lightest(out, x, y+27, x+24, y+30) != 0 {
				t.Fatalf("(%d, %d) 的字应当整个是黑的", x, y)
			}
		}
	}
	if lightest(out, 300, 300, 301, 450) != 0 {
		t.Error("1 像素的细线断了")
	}
	if out.Pix[400*out.W+400] != 255 {
		t.Error("孤立的 1 像素黑点应当不要")
	}
	if lightest(out, 300, 500, 500, 700) != 0 {
		t.Error("实心深色块被掏空了")
	}
	again, thr2, _ := plainEnv.Render(src, st, info, false)
	old := runtime.GOMAXPROCS(1)
	one, _, _ := plainEnv.Render(src, st, info, false)
	runtime.GOMAXPROCS(old)
	if !bytes.Equal(again.Pix, out.Pix) || !bytes.Equal(one.Pix, out.Pix) || thr2 != thr {
		t.Fatal("同一输入两次、单线程和多线程的结果应当逐字节一样")
	}
	// 返回的阈值：手动用它是整页一个阈值，阴影的深处是黑的。
	if thr < 150 || thr > 230 {
		t.Fatalf("自动返回的阈值 %d", thr)
	}
	global, _, _ := plainEnv.Render(src, Settings{Binarize: &Binarize{Threshold: thr}}, info, false)
	if global.Pix[350*global.W+10] != 0 {
		t.Error("整页一个阈值时阴影的深处应当是黑的（测试页没有阴影）")
	}

	for _, d := range []int64{0, 1, 2, 3, 4, 15, 16, 17, 99, 1 << 31, 1<<40 + 12345, 21_134_000_000_000_000} {
		if s := isqrt(d); s*s > d || (s+1)*(s+1) <= d {
			t.Errorf("isqrt(%d) = %d", d, s)
		}
	}
}

// 手动阈值：没有照片框时就是整页一个阈值（亮度 < 阈值的黑），和整页一个阈值逐字节一样。
func TestBinarizeManual(t *testing.T) {
	src := shadedTextPage()
	info := imagehdr.Info{Width: src.W, Height: src.H, DPI: 300, ColorMode: imagehdr.ColorGray}
	for _, thr := range []int{1, 120, 200, 255} {
		out, got, err := plainEnv.Render(src, Settings{Binarize: &Binarize{Threshold: thr}}, info, false)
		if err != nil || got != thr {
			t.Fatalf("阈值 %d：返回 %d，%v", thr, got, err)
		}
		for i, v := range src.Pix {
			want := byte(255)
			if int(v) < thr {
				want = 0
			}
			if out.Pix[i] != want {
				t.Fatalf("阈值 %d：第 %d 个像素 %d → %d", thr, i, v, out.Pix[i])
			}
		}
	}
}

// 1 位黑白的原图开二值化（自动、手动）：结果和原图一样（自动也是整页一个阈值；按局部定会去掉孤立的点）。
func TestBinarizeBilevelSource(t *testing.T) {
	path := filepath.Join(testkit.SamplesDir, "tiff-g4-1bit.tif")
	ref, err := plainEnv.Generate(context.Background(), path, Settings{}, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []Settings{
		{Binarize: &Binarize{}},
		{Binarize: &Binarize{Threshold: 128}},
		{Binarize: &Binarize{}, Photos: []PhotoBox{{X: 100, Y: 100, W: 2000, H: 2000}}},
	} {
		p, err := plainEnv.Generate(context.Background(), path, st, GenerateOptions{})
		if err != nil || !bytes.Equal(p.Data, ref.Data) {
			t.Errorf("%+v：结果应当和原图一样（%v）", st.Binarize, err)
		}
	}
	// 同样的点当成灰度图按局部定时，孤立的 1 像素点不要了（所以 1 位黑白的原图不这样做）。
	r := testkit.Plain(200, 200, 255)
	r.Pix[100*200+100] = 0
	info := imagehdr.Info{Width: 200, Height: 200, DPI: 300, ColorMode: imagehdr.ColorBW}
	bw, _, _ := plainEnv.Render(r, Settings{Binarize: &Binarize{}}, info, false)
	info.ColorMode = imagehdr.ColorGray
	gray, _, _ := plainEnv.Render(r, Settings{Binarize: &Binarize{}}, info, false)
	if !bytes.Equal(bw.Pix, r.Pix) || gray.Pix[100*200+100] != 255 {
		t.Error("1 位黑白的原图应当原样；灰度图上孤立的点应当不要")
	}
}

// photoGrayPage 是 w×h 的灰度页（300 dpi，纸 225，隔一个像素 215 的纹理），[x0, x1)×[y0, y1) 是一张"照片"：从左到右 40 → 210 的
// 渐变；照片上方一行字。
func photoGrayPage(w, h, x0, y0, x1, y1 int) *raster.Raster {
	r := testkit.Plain(w, h, 225)
	for i := range r.Pix {
		if (i%w+i/w)%2 == 0 {
			r.Pix[i] = 215
		}
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			r.Pix[y*w+x] = byte(40 + 170*(x-x0)/(x1-x0))
		}
	}
	for i := 0; i < 8; i++ {
		testkit.Rect(r, 40+i*40, 40, 40+i*40+24, 43, 30)
	}
	return r
}

// meanOf 是 [x0, x1)×[y0, y1) 的平均灰度。
func meanOf(r *raster.Raster, x0, y0, x1, y1 int) float64 {
	s := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			s += int(r.Pix[y*r.W+x])
		}
	}
	return float64(s) / float64((x1-x0)*(y1-y0))
}

// 照片框里用误差扩散的点（自动、手动都是）：框里黑白都有、各处的平均深浅接近按纸色归一后的原图（渐变留着），框里夹着的纸
// 是白的，点是 1 像素的（小照片）；框里自动、手动一样；框外和没有照片框时逐字节一样。
func TestBinarizePhotos(t *testing.T) {
	src := photoGrayPage(600, 800, 150, 200, 450, 500)
	info := imagehdr.Info{Width: 600, Height: 800, DPI: 300, ColorMode: imagehdr.ColorGray}
	box := []PhotoBox{{X: 140, Y: 190, W: 320, H: 320}}
	render := func(st Settings) *raster.Raster {
		t.Helper()
		out, _, err := plainEnv.Render(src, st, info, false)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	inBox := func(x, y int) bool { return x >= 140 && x < 460 && y >= 190 && y < 510 }
	var inside [2][]byte
	for k, thr := range []int{0, 128} {
		plainOut := render(Settings{Binarize: &Binarize{Threshold: thr}})
		out := render(Settings{Binarize: &Binarize{Threshold: thr}, Photos: box})
		for y := 0; y < out.H; y++ {
			for x := 0; x < out.W; x++ {
				if !inBox(x, y) && out.Pix[y*out.W+x] != plainOut.Pix[y*out.W+x] {
					t.Fatalf("阈值 %d：框外 (%d, %d) 和没有照片框时不一样", thr, x, y)
				}
			}
		}
		if darkest(out, 140, 190, 460, 200) != 255 || darkest(out, 140, 500, 460, 510) != 255 {
			t.Errorf("阈值 %d：框里夹着的纸应当是白的", thr)
		}
		// 每 60 列一段，平均深浅接近原图按纸色（225）归一后的。
		for x0 := 150; x0 < 450; x0 += 60 {
			want := meanOf(src, x0, 200, x0+60, 500) * 255 / 225
			if got := meanOf(out, x0, 200, x0+60, 500); got < want-8 || got > want+8 {
				t.Errorf("阈值 %d：[%d, %d) 的平均 %.1f，应接近 %.1f", thr, x0, x0+60, got, want)
			}
		}
		uneven := false // 有不是整块 2×2 的地方：点是 1 像素
		for y := 200; y < 500 && !uneven; y += 2 {
			for x := 150; x < 450; x += 2 {
				p := out.Pix[y*out.W+x]
				if out.Pix[y*out.W+x+1] != p || out.Pix[(y+1)*out.W+x] != p {
					uneven = true
					break
				}
			}
		}
		if !uneven {
			t.Errorf("阈值 %d：小照片的点应当是 1 像素", thr)
		}
		for y := 190; y < 510; y++ {
			inside[k] = append(inside[k], out.Pix[y*out.W+140:y*out.W+460]...)
		}
	}
	if !bytes.Equal(inside[0], inside[1]) {
		t.Error("照片框里自动、手动应当一样")
	}
}

// 大照片（框大于约 150 cm²）用 1/150 英寸见方的点：300 dpi 时是 2×2 像素，从框的左上角起整块同一个值；黑白都有。
func TestBinarizeBigPhoto(t *testing.T) {
	src := photoGrayPage(1600, 1700, 60, 100, 1540, 1640)
	info := imagehdr.Info{Width: 1600, Height: 1700, DPI: 300, ColorMode: imagehdr.ColorGray}
	box := PhotoBox{X: 50, Y: 90, W: 1500, H: 1560} // 127 mm × 132 mm
	out, _, err := plainEnv.Render(src, Settings{Binarize: &Binarize{Threshold: 128}, Photos: []PhotoBox{box}}, info, false)
	if err != nil {
		t.Fatal(err)
	}
	var black, white int
	for y := box.Y; y < box.Y+box.H; y += 2 {
		for x := box.X; x < box.X+box.W; x += 2 {
			p := out.Pix[y*out.W+x]
			if out.Pix[y*out.W+x+1] != p || out.Pix[(y+1)*out.W+x] != p || out.Pix[(y+1)*out.W+x+1] != p {
				t.Fatalf("(%d, %d) 的 2×2 不是同一个值", x, y)
			}
			if p == 0 {
				black++
			} else {
				white++
			}
		}
	}
	if black == 0 || white == 0 {
		t.Errorf("黑 %d 个点、白 %d 个点", black, white)
	}
}

// 二值化：自动（按局部定，返回整页一个阈值的等价值：Otsu，不低于纸面的 3/4）和手动阈值；黑字、浅色字黑，纸面白；结果
// 只有黑白；彩色原图开了二值化存成 1 位 TIFF G4，预览给出阈值。局部阈值、照片框里的点见 binarize_test.go。
func TestBinarize(t *testing.T) {
	src := testkit.Plain(300, 200, 230)
	testkit.Rect(src, 20, 20, 280, 40, 30)    // 黑字
	testkit.Rect(src, 20, 100, 280, 104, 160) // 浅色字（约纸面的 70%）
	info := imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorGray}
	out, thr, _ := plainEnv.Render(src, Settings{Binarize: &Binarize{}}, info, false)
	if thr < 161 || thr > 230 {
		t.Fatalf("自动返回的阈值 %d，应在浅色字和纸面之间", thr)
	}
	for _, v := range out.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("有灰色 %d", v)
		}
	}
	if out.Pix[30*300+50] != 0 || out.Pix[102*300+50] != 0 || out.Pix[150*300+50] != 255 {
		t.Fatal("自动：黑字、浅色字应黑，纸面白")
	}
	out, thr, _ = plainEnv.Render(src, Settings{Binarize: &Binarize{Threshold: 100}}, info, false)
	if thr != 100 || out.Pix[30*300+50] != 0 || out.Pix[102*300+50] != 255 {
		t.Fatal("手动阈值 100：浅色字（160）应白")
	}

	// 彩色 JPEG 原图开二值化：1 位 TIFF G4，server 读出 bw；预览是单通道黑白、带阈值。
	path := filepath.Join(testkit.SamplesDir, "jpeg-exif6.jpg")
	st := Settings{Despeckle: testkit.Ptr("small"), Whiten: testkit.Ptr("medium"), Binarize: &Binarize{}}
	p, err := plainEnv.Generate(context.Background(), path, st, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hdr, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
	if err != nil || hdr.Format != imagehdr.TIFF || hdr.ColorMode != imagehdr.ColorBW || p.Threshold == 0 ||
		p.Output.ColorMode() != imagehdr.ColorBW {
		t.Fatalf("彩色原图二值化后：%+v %v，阈值 %d", hdr, err, p.Threshold)
	}
	pv, err := plainEnv.LoadPreview(context.Background(), path, 800)
	if err != nil {
		t.Fatal(err)
	}
	r, thr, err := pv.Render(st, false)
	if err != nil || r.Ch != 1 || thr == 0 {
		t.Fatalf("预览：%d 通道，阈值 %d，%v", r.Ch, thr, err)
	}
	// 同一组参数两次结果一样
	q, _ := plainEnv.Generate(context.Background(), path, st, GenerateOptions{})
	if !bytes.Equal(p.Data, q.Data) {
		t.Fatal("清理两次结果不一样")
	}
}
