package imageedit

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"doclite/imaging/imagehdr"
)

// 擦除（M13）：框里填成周围的纸色（发黄、渐变的纸上按位置过渡，不是白块），框外不动、原图不动；1 位黑白填白；
// 框跟着旋转；框要在图内。
func TestErase(t *testing.T) {
	// 300×200 的纸：R 240，G、B 随位置渐变（发黄、光照不匀）；中间一块黑的（污渍）。
	paperAt := func(x, y int) [3]int { return [3]int{240, 230 - x/10, 200 - y/10} }
	src := newRaster(300, 200, 3)
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			p, c := src.Pix[(y*300+x)*3:], paperAt(x, y)
			if x >= 100 && x < 140 && y >= 60 && y < 100 {
				c = [3]int{20, 20, 20}
			}
			p[0], p[1], p[2] = byte(c[0]), byte(c[1]), byte(c[2])
		}
	}
	orig := append([]byte(nil), src.Pix...)
	info := imagehdr.Info{Width: 300, Height: 200, DPI: 300, ColorMode: imagehdr.ColorColor}
	st := Settings{Erase: []EraseBox{{X: 95, Y: 55, W: 50, H: 50}}}
	out, _, _ := plainEnv.Render(src, st, info, false)
	if !bytes.Equal(src.Pix, orig) {
		t.Fatal("擦除改了原图")
	}
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			p, want := out.Pix[(y*300+x)*3:], paperAt(x, y)
			in := x >= 95 && x < 145 && y >= 55 && y < 105
			for c := 0; c < 3; c++ {
				got := int(p[c])
				if !in && got != int(orig[(y*300+x)*3+c]) {
					t.Fatalf("框外 (%d,%d) 变了", x, y)
				}
				if in && (got < want[c]-3 || got > want[c]+3) {
					t.Fatalf("框里 (%d,%d) 通道 %d 是 %d，周围的纸色约 %d", x, y, c, got, want[c])
				}
			}
		}
	}
	if b, _, _ := plainEnv.Render(src, st, info, true); !bytes.Equal(b.Pix, orig) {
		t.Fatal("beforeCrop 应停在擦除之前")
	}
	// 贴着图边的框（左边没有环）、和文字挨着的框：仍是纸色。
	st = Settings{Erase: []EraseBox{{X: 0, Y: 50, W: 30, H: 40}}}
	out, _, _ = plainEnv.Render(src, st, info, false)
	if p := out.Pix[(70*300+5)*3:]; p[0] < 235 || p[1] < 224 || p[2] < 188 {
		t.Fatalf("贴边的框填成了 %v", p[:3])
	}
	// 1 位黑白的原图填白。
	bw := plain(60, 40, 255)
	rect(bw, 10, 10, 30, 30, 0)
	out, _, _ = plainEnv.Render(bw, Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 30, H: 30}}},
		imagehdr.Info{Width: 60, Height: 40, ColorMode: imagehdr.ColorBW}, false)
	if darkest(out, 0, 0, 60, 40) != 255 {
		t.Fatal("1 位黑白的原图应填白")
	}
	// 框跟着转（同裁剪框），转四次回到原样；框要在图内。
	cur := Settings{Rotate: 90, Erase: []EraseBox{{X: 10, Y: 20, W: 100, H: 200, Auto: true}, {X: 0, Y: 0, W: 5, H: 5}}}
	got := RotateSettings(cur, 90, 1000, 600)
	if got.Erase[0] != (EraseBox{X: 1000 - 220, Y: 10, W: 200, H: 100, Auto: true}) || cur.Erase[0].X != 10 {
		t.Fatalf("擦除框跟着转：%+v", got.Erase)
	}
	if err := got.Check(1000, 600); err != nil {
		t.Fatal(err)
	}
	back := cur
	for range 4 {
		back = RotateSettings(back, 90, 1000, 600)
	}
	if !Same(back, cur) {
		t.Fatalf("转四次应回到原样：%+v", back.Erase)
	}
	if err := (Settings{Erase: []EraseBox{{X: 590, Y: 0, W: 20, H: 5}}}).Check(600, 1000); err == nil {
		t.Fatal("出界的擦除框应报错")
	}
}

// 亮度对比度（M13）的查表；灰度在亮度对比度之后转；彩色开了灰度存成灰度图（JPEG、TIFF、PNG），预览也是灰度；
// 同一组参数生成两次结果一样。
func TestAdjustGray(t *testing.T) {
	id := adjustLUT(0, 0)
	for v := range id {
		if int(id[v]) != v {
			t.Fatalf("0、0 应不变：%d → %d", v, id[v])
		}
	}
	for _, tc := range []struct{ b, c, v, want int }{
		{0, 100, 128, 128}, {0, 100, 200, 255}, {0, 100, 100, 44}, // 对比度 ×3，以 128 为中心
		{0, -100, 228, 148}, {0, -100, 28, 108}, // ×0.2
		{50, 0, 100, 164}, {-100, 0, 100, 0}, {100, 0, 200, 255}, // 亮度 ±1.28 × b
		{10, 20, 240, 128 + 157 + 13}, // (240−128)×1.4 = 156.8 → 157，+13，到顶 255
	} {
		want := min(255, tc.want)
		if got := adjustLUT(tc.b, tc.c)[tc.v]; int(got) != want {
			t.Errorf("亮度 %d 对比度 %d：%d → %d，应为 %d", tc.b, tc.c, tc.v, got, want)
		}
	}
	src := plain(40, 30, 200, 60, 40)
	info := imagehdr.Info{Width: 40, Height: 30, ColorMode: imagehdr.ColorColor}
	out, _, _ := plainEnv.Render(src, Settings{Adjust: &Adjust{Brightness: 10, Contrast: 30}, Grayscale: true}, info, false)
	lut := adjustLUT(10, 30)
	if want := lumaOf(lut[200], lut[60], lut[40]); out.Ch != 1 || int(out.Pix[0]) != want {
		t.Fatalf("先调再转灰度：%d 通道、%d，应为 1 通道、%d", out.Ch, out.Pix[0], want)
	}

	gray := Settings{Grayscale: true, Adjust: &Adjust{Contrast: 20}, Erase: []EraseBox{{X: 2, Y: 3, W: 20, H: 20}}}
	for _, tc := range []struct {
		file   string
		format imagehdr.Format
		color  imagehdr.ColorMode
	}{
		{"jpeg-exif6.jpg", imagehdr.JPEG, imagehdr.ColorGray},
		{"tiff-lzw-rgb.tif", imagehdr.TIFF, imagehdr.ColorGray},
		{"png-alpha.png", imagehdr.PNG, imagehdr.ColorGray},
		{"jpeg-gray.jpg", imagehdr.JPEG, imagehdr.ColorGray},
		{"bmp-1bit.bmp", imagehdr.TIFF, imagehdr.ColorBW},
	} {
		path := filepath.Join(samplesDir, tc.file)
		p, err := plainEnv.Generate(context.Background(), path, gray, GenerateOptions{})
		if err != nil {
			t.Fatalf("%s：%v", tc.file, err)
		}
		hdr, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
		if err != nil || hdr.Format != tc.format || hdr.ColorMode != tc.color || p.Output.ColorMode() != tc.color {
			t.Errorf("%s：生成 %+v（%v），应为 %s %s", tc.file, hdr, err, tc.format, tc.color)
		}
		again, _ := plainEnv.Generate(context.Background(), path, gray, GenerateOptions{})
		if !bytes.Equal(p.Data, again.Data) {
			t.Errorf("%s：两次生成的结果不一样", tc.file)
		}
	}
	pv, err := plainEnv.LoadPreview(context.Background(), filepath.Join(samplesDir, "jpeg-exif6.jpg"), 800)
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _ := pv.Render(gray, false); r.Ch != 1 || pv.Img.Ch != 3 {
		t.Fatalf("开了灰度的预览应是灰度：%d 通道", r.Ch)
	}
	if OutputFor(pv.Info, gray).ColorMode() != imagehdr.ColorGray || pv.Info.ColorMode != imagehdr.ColorColor {
		t.Fatal("彩色原图开了灰度应存成灰度")
	}
}

// Same：擦除框不看先后、不看 auto；亮度对比度都是 0 同不调；灰度算。
func TestSameEraseAndAdjust(t *testing.T) {
	a := Settings{Erase: []EraseBox{{X: 1, Y: 1, W: 2, H: 2, Auto: true}, {X: 5, Y: 5, W: 1, H: 1}}, Adjust: &Adjust{}}
	b := Settings{Erase: []EraseBox{{X: 5, Y: 5, W: 1, H: 1}, {X: 1, Y: 1, W: 2, H: 2}}}
	if !Same(a, b) || Same(a, Settings{Erase: b.Erase[:1]}) || Same(b, Settings{Erase: b.Erase, Grayscale: true}) {
		t.Fatal("Same 不对")
	}
}
