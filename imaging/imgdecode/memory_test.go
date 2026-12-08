package imgdecode

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/image/tiff"

	"doclite/imaging/internal/testkit"
)

// TIFF 解压炸弹、几类图的内存估算偏小。

// stripTIFF 写一张单通道（每个样本 bits 位）的 TIFF：w×h、每个条带 rps 行、压缩方式 comp，条带的数据原样用 strips。
func stripTIFF(t *testing.T, path string, w, h, bits, rps, comp int, strips [][]byte) {
	t.Helper()
	le := binary.LittleEndian
	const entries = 9
	n := len(strips)
	arrays := 8 + 2 + entries*12 + 4 // 条带偏移、长度两个数组放在 IFD 后面
	dataAt := arrays + 8*n
	b := le.AppendUint32([]byte("II*\x00"), 8)
	b = le.AppendUint16(b, entries)
	entry := func(tag, typ uint16, count, v uint32) {
		b = le.AppendUint32(le.AppendUint16(le.AppendUint16(b, tag), typ), count)
		b = le.AppendUint32(b, v)
	}
	entry(256, 4, 1, uint32(w))
	entry(257, 4, 1, uint32(h))
	entry(258, 3, 1, uint32(bits))
	entry(259, 3, 1, uint32(comp))
	entry(262, 3, 1, 1) // BlackIsZero
	offsets, counts := uint32(arrays), uint32(arrays+4*n)
	if n == 1 { // 只有一个值时直接放在条目里
		offsets, counts = uint32(dataAt), uint32(len(strips[0]))
	}
	entry(273, 4, uint32(n), offsets)
	entry(277, 3, 1, 1)
	entry(278, 4, 1, uint32(rps))
	entry(279, 4, uint32(n), counts)
	b = le.AppendUint32(b, 0)
	off := dataAt
	for _, s := range strips {
		b = le.AppendUint32(b, uint32(off))
		off += len(s)
	}
	for _, s := range strips {
		b = le.AppendUint32(b, uint32(len(s)))
	}
	for _, s := range strips {
		b = append(b, s...)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func deflate(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// packBits 编 PackBits：全是字面量段（每段最多 128 个字节）；zeros 个 0 用重复段（每段 128 个）。
func packBits(data []byte, zeros int) []byte {
	var out []byte
	for len(data) > 0 {
		k := min(len(data), 128)
		out = append(append(out, byte(k-1)), data[:k]...)
		data = data[k:]
	}
	for ; zeros > 0; zeros -= 128 {
		k := min(zeros, 128)
		out = append(out, byte(int8(1-k)), 0)
	}
	return out
}

// 解压炸弹：1 位黑白图的一个条带解出"每像素 8 字节"（x/image/tiff 的上限，应有大小的 64 倍）——Deflate、PackBits 都按文件坏了
// 拒收，不交给 x/image/tiff 去解（不然一个几 KB 的文件要几十倍于估算的内存）。
func TestTIFFInflateBomb(t *testing.T) {
	dir := t.TempDir()
	const w, h = 1000, 1000
	for name, strip := range map[string]struct {
		comp int
		data []byte
	}{
		"deflate":  {compDeflate, deflate(t, make([]byte, w*h*8))},
		"packbits": {compPackBits, packBits(nil, w*h*8)},
	} {
		path := filepath.Join(dir, name+".tif")
		stripTIFF(t, path, w, h, 1, h, strip.comp, [][]byte{strip.data})
		src, err := Open(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, err = src.Decode(context.Background())
		var de *Error
		if !errors.As(err, &de) || de.Kind != KindCorrupt || !strings.Contains(de.Msg, "解压出来超过应有的") {
			t.Errorf("%s 炸弹（%d 字节）：%v，应为 corrupt", name, len(strip.data), err)
		}
		// 不查的话 x/image/tiff 自己是收的（多解出来的不用，只是白占内存）。
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tiff.Decode(bytes.NewReader(data)); err != nil {
			t.Errorf("%s：x/image/tiff 直接解：%v", name, err)
		}
	}
}

// 正常的压缩条带照常解，结果和原来一样：8 位灰度 30×20、每条带 7 行（3 个条带），最后一个条带按满 7 行写（多出图高一行，合法），
// Deflate、PackBits 各一张；另有一行一个条带、没写 RowsPerStrip 时整张一个条带的。
func TestTIFFInflateLegit(t *testing.T) {
	dir := t.TempDir()
	const w, h, rps = 30, 20, 7
	pix := func(x, y int) byte { return byte(x*7 + y*13) }
	rows := func(y0, y1 int) []byte {
		var b []byte
		for y := y0; y < y1; y++ {
			for x := range w {
				b = append(b, pix(x, y))
			}
		}
		return b
	}
	for _, c := range []struct {
		name string
		comp int
		rps  int
	}{{"deflate", compDeflate, rps}, {"packbits", compPackBits, rps}, {"deflate-1", compDeflate, 1}, {"packbits-all", compPackBits, h}} {
		var strips [][]byte
		for y := 0; y < h; y += c.rps {
			raw := rows(y, y+c.rps) // 最后一个条带按满行写
			if c.comp == compDeflate {
				strips = append(strips, deflate(t, raw))
			} else {
				strips = append(strips, packBits(raw, 0))
			}
		}
		path := filepath.Join(dir, c.name+".tif")
		stripTIFF(t, path, w, h, 8, c.rps, c.comp, strips)
		src, err := Open(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		img, err := src.Decode(context.Background())
		if err != nil {
			t.Fatalf("%s：%v", c.name, err)
		}
		g, ok := img.(*image.Gray)
		if !ok {
			t.Fatalf("%s：%T", c.name, img)
		}
		for y := range h {
			for x := range w {
				if g.GrayAt(x, y).Y != pix(x, y) {
					t.Fatalf("%s：(%d,%d) 是 %d，应为 %d", c.name, x, y, g.GrayAt(x, y).Y, pix(x, y))
				}
			}
		}
	}
}

// allocated 是 fn 分配的字节数（runtime 的累计分配；这个包的测试不并行）。
func allocated(fn func()) int64 {
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	fn()
	runtime.ReadMemStats(&m1)
	return int64(m1.TotalAlloc - m0.TotalAlloc)
}

// decodeAlloc 解 path，返回解码分配的字节数（含读文件的缓冲等零碎）。
func decodeAlloc(t *testing.T, path string) (*Source, image.Image, int64) {
	t.Helper()
	src, err := Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	var img image.Image
	n := allocated(func() { img, err = src.Decode(context.Background()) })
	if err != nil {
		t.Fatal(err)
	}
	return src, img, n
}

// decodeOverhead 是解码时和图的大小无关的零碎分配（读文件的 256 KiB 缓冲、哈夫曼表、zlib 的窗口……）的上限。
const decodeOverhead = 1 << 20

// 渐进式 JPEG（4:4:4 实测是估算的 1.34 倍）：Go 的解码器把整张的系数（每个样本一个 int32）留到最后，估算的
// decoded + raw 要盖住解码实际分配的。
func TestEstimateProgressiveJPEG(t *testing.T) {
	src, _, got := decodeAlloc(t, filepath.Join(testkit.SamplesDir, "jpeg-progressive.jpg"))
	decoded, raw := src.DecodeSizes()
	if ppx := int64(608 * 864); decoded != ppx+2*(ppx/4) || raw != 4*decoded { // 宽高按 32 补齐
		t.Errorf("渐进式彩色（4:2:0）：decoded %d、raw %d，应为每像素 1.5、6 字节", decoded, raw)
	}
	if got > decoded+raw+decodeOverhead {
		t.Errorf("解码分配了 %d 字节，估算的 decoded + raw 只有 %d", got, decoded+raw)
	}
	// 4 个分量（CMYK）的渐进式：只有文件头（SOF2，4 个分量都不抽样）也按它估；Go 的解码器会有系数（每样本 4 字节 × 4）、
	// YCbCr 加 K（4）、最后拼出的 CMYK（4），一共每像素 24 字节。
	path := filepath.Join(t.TempDir(), "cmyk.jpg")
	sof := []byte{0xFF, 0xC2, 0, 8 + 3*4, 8, 0x17, 0x70, 0x0F, 0xA0, 4} // 8 位，6000×4000，4 个分量
	for i := range 4 {
		sof = append(sof, byte(i+1), 0x11, 0)
	}
	if err := os.WriteFile(path, append(append([]byte{0xFF, 0xD8}, sof...), 0xFF, 0xD9), 0o644); err != nil {
		t.Fatal(err)
	}
	cmyk, err := Open(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if decoded, raw := cmyk.DecodeSizes(); decoded+raw < 24*6000*4000 {
		t.Errorf("渐进式 CMYK：decoded + raw = %d，应至少每像素 24 字节", decoded+raw)
	}
}

// pngFile 拼一张 PNG：IHDR（w×h、位深、颜色类型）、可选的 tRNS、IDAT（rows 是不带过滤字节的每一行，全用过滤 0）、IEND。
func pngFile(w, h, depth, colorType int, trns []byte, row []byte) []byte {
	be := binary.BigEndian
	chunk := func(b []byte, typ string, data []byte) []byte {
		b = be.AppendUint32(b, uint32(len(data)))
		start := len(b)
		b = append(append(b, typ...), data...)
		return be.AppendUint32(b, crc32.ChecksumIEEE(b[start:]))
	}
	ihdr := be.AppendUint32(be.AppendUint32(nil, uint32(w)), uint32(h))
	ihdr = append(ihdr, byte(depth), byte(colorType), 0, 0, 0)
	b := chunk([]byte("\x89PNG\r\n\x1a\n"), "IHDR", ihdr)
	if trns != nil {
		b = chunk(b, "tRNS", trns)
	}
	var raw bytes.Buffer
	zw := zlib.NewWriter(&raw)
	for range h {
		zw.Write([]byte{0})
		zw.Write(row)
	}
	zw.Close()
	b = chunk(b, "IDAT", raw.Bytes())
	return chunk(b, "IEND", nil)
}

// 带 tRNS 的灰度 PNG（16 位实测是估算的 2.14 倍）Go 解成 NRGBA、16 位的 NRGBA64；不带的照旧。估算的 decoded 要
// 盖住解出来的图，decoded + 两行（lines）要盖住解码实际分配的。
func TestEstimatePNGTransparency(t *testing.T) {
	dir := t.TempDir()
	const w, h = 600, 400
	for _, c := range []struct {
		name         string
		depth        int
		trns         []byte
		perPixel     int64
		wantDecodedB int64 // 估算的每像素字节
	}{
		{"gray8", 8, nil, 1, 1},
		{"gray8-trns", 8, []byte{0, 0}, 4, 4},
		{"gray1-trns", 1, []byte{0, 0}, 4, 4},
		{"gray16", 16, nil, 2, 2},
		{"gray16-trns", 16, []byte{0, 0}, 8, 8},
	} {
		path := filepath.Join(dir, c.name+".png")
		row := make([]byte, (w*c.depth+7)/8)
		if err := os.WriteFile(path, pngFile(w, h, c.depth, 0, c.trns, row), 0o644); err != nil {
			t.Fatal(err)
		}
		src, img, got := decodeAlloc(t, path)
		decoded, raw, lines := src.decodeParts()
		if decoded != c.wantDecodedB*w*h || raw != 0 {
			t.Errorf("%s：decoded %d、raw %d，应为每像素 %d 字节", c.name, decoded, raw, c.wantDecodedB)
		}
		if pix := pixBytes(img); pix != c.perPixel*w*h || pix > decoded {
			t.Errorf("%s：解出来 %T 有 %d 字节，估算 %d", c.name, img, pix, decoded)
		}
		if got > decoded+lines+decodeOverhead {
			t.Errorf("%s：解码分配了 %d 字节，估算的 decoded + lines 只有 %d", c.name, got, decoded+lines)
		}
	}
}

// pixBytes 是解出来的图的像素数据有多少字节。
func pixBytes(img image.Image) int64 {
	switch m := img.(type) {
	case *image.Gray:
		return int64(len(m.Pix))
	case *image.Gray16:
		return int64(len(m.Pix))
	case *image.NRGBA:
		return int64(len(m.Pix))
	case *image.NRGBA64:
		return int64(len(m.Pix))
	}
	return -1
}

// 极宽的 PNG（3000 万×1 的灰度实测是估算的 2.46 倍）：解码的两行缓冲和宽度成正比，超过固定余量的另加。
// 200 万×2 的灰度：两行约 4 MB（还在余量里，估算不变），按比例放大到 3000 万宽时超出余量的部分另加。
func TestEstimateWidePNG(t *testing.T) {
	const w, h = 2_000_000, 2
	path := filepath.Join(t.TempDir(), "wide.png")
	if err := os.WriteFile(path, pngFile(w, h, 8, 0, nil, make([]byte, w)), 0o644); err != nil {
		t.Fatal(err)
	}
	src, _, got := decodeAlloc(t, path)
	decoded, _, lines := src.decodeParts()
	if lines != 2*(1+w) {
		t.Errorf("两行：%d，应为 %d", lines, 2*(1+w))
	}
	if got > decoded+lines+decodeOverhead {
		t.Errorf("解码分配了 %d 字节，估算的 decoded + lines 只有 %d", got, decoded+lines)
	}
	if est := src.DecodeMemory(); est != 2*decoded+Slack {
		t.Errorf("两行还在余量里时估算不变：%d", est)
	}
	src.Info.Width = 30_000_000 // 同样的写法放大到 3000 万宽（只算估算，不解）
	decoded, _, lines = src.decodeParts()
	if est := src.DecodeMemory(); est != 2*decoded+Slack+2*lines-Slack || est < 2*(decoded+lines) {
		t.Errorf("3000 万宽：估算 %d，应盖住 2×（图 %d + 两行 %d）", est, decoded, lines)
	}
}

// 彩色 JPEG 按色度抽样估（大扫描件多是 4:2:0，原来按每像素 3 字节估多了一倍）：Go 的编码器写的是 4:2:0，decoded 是每像素
// 1.5 字节，要盖住解码实际分配的；把分量编号改成 R、G、B，解码器另转一份 RGBA，decoded 加每像素 4 字节，也要盖住。
func TestEstimateJPEGSubsampling(t *testing.T) {
	const w, h = 1000, 700
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i*7 + i/3000)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	ycc := buf.Bytes()
	rgb := bytes.Clone(ycc)
	sof, sos := bytes.Index(rgb, []byte{0xFF, 0xC0}), bytes.Index(rgb, []byte{0xFF, 0xDA})
	for i := range 3 {
		rgb[sof+10+3*i], rgb[sos+5+2*i] = "RGB"[i], "RGB"[i]
	}
	px, ppx := int64(w*h), int64(1024*704) // 宽高按 32 补齐
	for _, c := range []struct {
		name string
		data []byte
		want int64
	}{
		{"4:2:0", ycc, ppx + 2*(ppx/4)},
		{"RGB", rgb, ppx + 2*(ppx/4) + 4*px},
	} {
		path := filepath.Join(t.TempDir(), "a.jpg")
		if err := os.WriteFile(path, c.data, 0o644); err != nil {
			t.Fatal(err)
		}
		src, img, got := decodeAlloc(t, path)
		decoded, raw := src.DecodeSizes()
		if decoded != c.want || raw != 0 {
			t.Errorf("%s：decoded %d、raw %d，应为 %d、0", c.name, decoded, raw, c.want)
		}
		if got > decoded+decodeOverhead {
			t.Errorf("%s：解码分配了 %d 字节，估算的 decoded 只有 %d", c.name, got, decoded)
		}
		if _, isRGBA := img.(*image.RGBA); isRGBA != (c.name == "RGB") {
			t.Errorf("%s：解出来是 %T", c.name, img)
		}
	}
}

// 基线的 CMYK JPEG（原来按每像素 3 字节估，实际约 8）：YCbCr 加 K、拼出来的 CMYK 都算上，盖住解码实际分配的。
func TestEstimateBaselineCMYK(t *testing.T) {
	src, _, got := decodeAlloc(t, filepath.Join(testkit.SamplesDir, "jpeg-cmyk.jpg"))
	decoded, raw := src.DecodeSizes()
	if got > decoded+raw+decodeOverhead {
		t.Errorf("解码分配了 %d 字节，估算的 decoded + raw 只有 %d", got, decoded+raw)
	}
}
