package imgdecode

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

// 存的 3×2 灰度图（a b c / d e f），各方向转正后的样子。
func TestOrientation(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 3, 2))
	copy(src.Pix, []byte{'a', 'b', 'c', 'd', 'e', 'f'})
	want := map[int]struct {
		w, h int
		pix  string
	}{
		1: {3, 2, "abcdef"},
		2: {3, 2, "cbafed"},
		3: {3, 2, "fedcba"},
		4: {3, 2, "defabc"},
		5: {2, 3, "adbecf"},
		6: {2, 3, "daebfc"},
		7: {2, 3, "fcebda"},
		8: {2, 3, "cfbead"},
	}
	for o, wt := range want {
		w, h, pix, err := Pixels(context.Background(), src, 1, o)
		if err != nil {
			t.Fatal(err)
		}
		if w != wt.w || h != wt.h || string(pix) != wt.pix {
			t.Errorf("方向 %d：%d×%d %q，应为 %d×%d %q", o, w, h, pix, wt.w, wt.h, wt.pix)
		}
		if w, h := OrientedSize(o, 3, 2); w != wt.w || h != wt.h {
			t.Errorf("OrientedSize(%d) = %d×%d", o, w, h)
		}
	}
	// 彩色走同一套映射，透明合成到白底。
	rgba := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	rgba.Set(0, 0, color.NRGBA{R: 255, A: 255})
	rgba.Set(1, 0, color.NRGBA{A: 0})
	w, h, pix, err := Pixels(context.Background(), rgba, 3, 6)
	if err != nil {
		t.Fatal(err)
	}
	if w != 1 || h != 2 || !bytes.Equal(pix, []byte{255, 0, 0, 255, 255, 255}) {
		t.Errorf("彩色方向 6：%d×%d %v", w, h, pix)
	}
}

// writeTIFF 写一张 w×h、一个条带、不压缩的 RGB TIFF（每个样本 bits 位，像素全 0）。
func writeTIFF(t *testing.T, path string, w, h, bits int) {
	t.Helper()
	le := binary.LittleEndian
	const entries = 9
	bitsAt := 8 + 2 + entries*12 + 4 // BitsPerSample 的 3 个值放在 IFD 后面
	dataAt := bitsAt + 6
	size := w * h * 3 * bits / 8
	b := le.AppendUint32([]byte("II*\x00"), 8)
	b = le.AppendUint16(b, entries)
	short := func(tag uint16, v int) { // SHORT，一个值
		b = le.AppendUint16(le.AppendUint16(b, tag), 3)
		b = le.AppendUint16(le.AppendUint32(b, 1), uint16(v))
		b = le.AppendUint16(b, 0)
	}
	long := func(tag uint16, v int) { // LONG，一个值
		b = le.AppendUint16(le.AppendUint16(b, tag), 4)
		b = le.AppendUint32(le.AppendUint32(b, 1), uint32(v))
	}
	short(256, w)
	short(257, h)
	b = le.AppendUint16(le.AppendUint16(b, 258), 3)
	b = le.AppendUint32(le.AppendUint32(b, 3), uint32(bitsAt))
	short(259, 1) // 不压缩
	short(262, 2) // RGB
	long(273, dataAt)
	short(277, 3)
	short(278, h)
	long(279, size)
	b = le.AppendUint32(b, 0)
	for range 3 {
		b = le.AppendUint16(b, uint16(bits))
	}
	b = append(b, make([]byte, size)...)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 内存估算按 TIFF 的位深：16 位 RGB 解码出来是 RGBA64（每像素 8 字节）、条带缓冲每像素 6 字节，是 8 位的两倍。
func TestDecodeEstimateBitDepth(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ bits, perPixel int }{{8, 4 + 3}, {16, 8 + 6}} {
		path := filepath.Join(dir, "rgb.tif")
		writeTIFF(t, path, 100, 50, c.bits)
		src, err := Open(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := src.Decode(context.Background()); err != nil {
			t.Fatalf("%d 位的样本解不了：%v", c.bits, err)
		}
		if decoded, raw := src.DecodeBytes(); decoded+raw != int64(100*50*c.perPixel) {
			t.Errorf("%d 位 RGB 估算 %d + %d 字节，应为每像素 %d 字节", c.bits, decoded, raw, c.perPixel)
		}
	}
}

// RGB（M21：修图引擎交给封面的图）按行读出来和同样像素的不透明 RGBA 一样（三通道、灰度，左上角不在原点）。
func TestRowReaderRGB(t *testing.T) {
	rect := image.Rect(3, 5, 3+37, 5+11)
	rgba := image.NewRGBA(rect)
	m := &RGB{Pix: make([]byte, 3*37*11), Stride: 3 * 37, Rect: rect}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			c := color.RGBA{R: byte(x * 7), G: byte(y * 13), B: byte(x * y), A: 255}
			rgba.SetRGBA(x, y, c)
			i := m.PixOffset(x, y)
			m.Pix[i], m.Pix[i+1], m.Pix[i+2] = c.R, c.G, c.B
			if m.At(x, y) != c {
				t.Fatalf("At(%d,%d) = %v，应为 %v", x, y, m.At(x, y), c)
			}
		}
	}
	for _, ch := range []int{1, 3} {
		got, want := make([]byte, 37*ch), make([]byte, 37*ch)
		for y := range 11 {
			RowReader(m, ch)(y, got)
			RowReader(rgba, ch)(y, want)
			if !bytes.Equal(got, want) {
				t.Fatalf("%d 通道第 %d 行不一样", ch, y)
			}
		}
	}
}
