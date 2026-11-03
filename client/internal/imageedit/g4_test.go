package imageedit

import (
	"bytes"
	"context"
	"image"
	"math/rand"
	"testing"

	"golang.org/x/image/ccitt"

	"doclite/client/internal/imagehdr"
	"doclite/client/internal/imgdecode"
	"doclite/client/internal/tiles"
)

// G4 往返：自己的编码器编、x/image/ccitt 的解码器解，逐像素一样。随机图（各种游程，含超过 2560 的）、全白、全黑、细线、
// 棋盘、宽 1、奇数宽度。
func TestG4RoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	gen := map[string]func(x, y int) bool{
		"white": func(x, y int) bool { return false },
		"black": func(x, y int) bool { return true },
		"noise": func(x, y int) bool { return rng.Intn(2) == 0 },
		"check": func(x, y int) bool { return (x+y)&1 == 0 },
		"lines": func(x, y int) bool { return x%7 == 3 || y%5 == 1 || x == y },
	}
	type size struct{ w, h int }
	sizes := []size{{1, 1}, {1, 9}, {7, 3}, {33, 17}, {255, 40}, {6000, 5}}
	for name, f := range gen {
		for _, s := range sizes {
			r := newRaster(s.w, s.h, 1)
			for y := 0; y < s.h; y++ {
				for x := 0; x < s.w; x++ {
					if !f(x, y) {
						r.Pix[y*s.w+x] = 255
					}
				}
			}
			checkG4(t, name, r)
		}
	}
	// 游程长度 0–5200 的黑、白各一遍（覆盖每个结尾码、组合码和扩展组合码），上下两行错开（通过、垂直、水平模式都有）。
	r := newRaster(5300, 3, 1)
	for i := range r.Pix {
		r.Pix[i] = 255
	}
	for y := 0; y < 3; y++ {
		x, n, black := y*2, 1, true
		for x < r.W {
			for k := 0; k < n && x < r.W; k++ {
				if black {
					r.Pix[y*r.W+x] = 0
				}
				x++
			}
			black = !black
			if !black {
				n = n*3/2 + 1
			}
		}
	}
	checkG4(t, "runs", r)
	for n := 0; n < 2700; n += 37 {
		row := newRaster(5300, 1, 1)
		for i := range row.Pix {
			row.Pix[i] = 255
		}
		for x := 100; x < 100+n; x++ {
			row.Pix[x] = 0
		}
		checkG4(t, "run", row)
	}
}

func checkG4(t *testing.T, name string, r *Raster) {
	t.Helper()
	data := encodeG4(r)
	got := image.NewGray(image.Rect(0, 0, r.W, r.H))
	if err := ccitt.DecodeIntoGray(got, bytes.NewReader(data), ccitt.MSB, ccitt.Group4, nil); err != nil {
		t.Fatalf("%s %d×%d：解不了：%v", name, r.W, r.H, err)
	}
	for i, v := range got.Pix {
		if (v < 128) != (r.Pix[i] < 128) {
			t.Fatalf("%s %d×%d：(%d, %d) 不一样", name, r.W, r.H, i%r.W, i/r.W)
		}
	}
	// 结尾是 EOFB：x/image 按已知的高度解完后要求有两个 EOL（读到末尾不算错）。
	rd := ccitt.NewReader(bytes.NewReader(data), ccitt.MSB, ccitt.Group4, r.W, ccitt.AutoDetectHeight, nil)
	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(rd); err != nil {
		t.Fatalf("%s %d×%d：按 EOFB 定高度解不了：%v", name, r.W, r.H, err)
	}
	if want := (r.W + 7) / 8 * r.H; buf.Len() != want {
		t.Fatalf("%s %d×%d：按 EOFB 解出 %d 字节，应为 %d", name, r.W, r.H, buf.Len(), want)
	}
}

// 黑白的结果存成 1 位 TIFF G4：文件头读出 bw、1 位，imgdecode、切块都能解，像素和生成的一样；参数照 BRIDGE（一个条带、
// T6Options 0、WhiteIsZero、FillOrder 1、DPI）。
func TestG4TIFF(t *testing.T) {
	r := newRaster(301, 207, 1)
	for i := range r.Pix {
		r.Pix[i] = 255
	}
	textPage(r, 10, 10, 280, 180, 3)
	threshold(r)
	data, err := Encode(r, nil, Output{Format: imagehdr.TIFF, Gray: true, Bilevel: true}, 300, Meta{})
	if err != nil {
		t.Fatal(err)
	}
	info, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if info.Format != imagehdr.TIFF || info.ColorMode != imagehdr.ColorBW || info.Width != 301 || info.Height != 207 ||
		info.DPI != 300 || info.Orientation != 1 {
		t.Fatalf("文件头 %+v", info)
	}
	d := readTIFFTags(t, data)
	for tag, want := range map[uint16]uint32{259: 4, 262: 0, 266: 1, 258: 1, 277: 1, 278: 207, 293: 0, 296: 2} {
		if d[tag] != want {
			t.Errorf("标签 %d = %d，应为 %d", tag, d[tag], want)
		}
	}
	path := writeTemp(t, data)
	src, err := imgdecode.Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	img, err := src.Decode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	g := img.(*image.Gray)
	for i, v := range g.Pix {
		if v != r.Pix[i] {
			t.Fatalf("imgdecode 解出的 (%d, %d) 是 %d，应为 %d", i%r.W, i/r.W, v, r.Pix[i])
		}
	}
	plan, err := tiles.NewPlan(path)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Mode != tiles.ModeBilevel {
		t.Fatalf("切块的颜色 %s", plan.Mode)
	}
	if _, err := plan.Generate(context.Background(), t.TempDir(), tiles.Options{}); err != nil {
		t.Fatal(err)
	}
}
