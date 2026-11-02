package imageedit

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"runtime"
	"sync"

	"doclite/client/internal/imagehdr"
)

// 输出格式（requirements 5.12"输出格式"，用户 2026-11-01）：
//   - 结果是黑白（开了二值化，或原图本来就是 1 位黑白）→ 1 位灰度 PNG；
//   - 其余：原图 JPEG → JPEG 质量 95（灰度的仍是灰度）；TIFF → TIFF（Deflate，无损）；PNG、BMP、GIF、WebP → PNG；
//   - 都是每通道 8 位（16 位的降到 8 位）；方向写进像素，不带 EXIF；不带透明（铺白）；
//   - DPI 照抄原图（原图没写就不写）：JPEG 写 JFIF 的 APP0、PNG 写 pHYs、TIFF 写 XResolution / YResolution /
//     ResolutionUnit。server 照常从文件头读（internal/imagehdr 是同一套规则）。
//
// Go 的编码器都不写 DPI：JPEG 的不写 APP0（在 SOI 后面插一段），PNG 的不写 pHYs（插在 IHDR 后面）；
// golang.org/x/image/tiff 的编码器总写 72 DPI，而且彩色图总带 alpha 通道（4 个样本），所以 TIFF 自己写（tiff.go）。
// 1 位 PNG 也自己写：Go 的 png 把 2 色调色板图写成 1 位的调色板 PNG，imagehdr 按"调色板 → 彩色"算，要写成 1 位灰度。

// JPEGQuality 是保存时 JPEG 的质量；PreviewQuality 是预览图的。
const (
	JPEGQuality    = 95
	PreviewQuality = 85
)

// Output 是生成的图的格式。
type Output struct {
	// Format 是 imagehdr.JPEG、PNG 或 TIFF。
	Format imagehdr.Format
	// Gray：单通道（灰度；黑白也是）。
	Gray bool
	// Bilevel：1 位黑白（PNG）。
	Bilevel bool
}

// OutputFor 是原图（文件头）按参数 st 生成时的输出格式：开了二值化（M12-5）是 1 位 PNG；开了灰度（M13）的彩色原图存成
// 灰度（格式照原图的规则）。
func OutputFor(info imagehdr.Info, st Settings) Output {
	if st.Binarize != nil || info.ColorMode == imagehdr.ColorBW {
		return Output{Format: imagehdr.PNG, Gray: true, Bilevel: true}
	}
	gray := info.ColorMode == imagehdr.ColorGray || st.Grayscale
	switch info.Format {
	case imagehdr.JPEG, imagehdr.TIFF:
		return Output{Format: info.Format, Gray: gray}
	}
	return Output{Format: imagehdr.PNG, Gray: gray}
}

// IsColor：原图解成彩色（3 个通道）处理。灰度、1 位黑白的原图开不开灰度一样（批量"灰度"不写进这种页）。
func IsColor(info imagehdr.Info) bool { return workChannels(info, Settings{}) == 3 }

// workChannels 是解码、处理时每像素的字节数：开了二值化的、灰度和黑白的原图 1；其余 3（开了灰度的彩色原图也按彩色
// 处理，到"灰度"这一步才转：背景白化、亮度对比度在彩色上做，和预览一样）。
func workChannels(info imagehdr.Info, st Settings) int {
	return OutputFor(info, Settings{Binarize: st.Binarize}).Channels()
}

// Channels 是生成时每像素的字节数：灰度、黑白 1，彩色 3。
func (o Output) Channels() int {
	if o.Gray {
		return 1
	}
	return 3
}

// ColorMode 是 server 从生成的图读出的颜色（file_snapshots.color_mode）。
func (o Output) ColorMode() imagehdr.ColorMode {
	switch {
	case o.Bilevel:
		return imagehdr.ColorBW
	case o.Gray:
		return imagehdr.ColorGray
	}
	return imagehdr.ColorColor
}

// Encode 按输出格式编码 r（r.Ch 要等于 out.Channels()）。img 是 r.Image()（彩色的 JPEG、PNG 要用；
// 调用方已经有了时传进来，免得再复制一份），可以为 nil。dpi 为 0 表示不写。
func Encode(r *Raster, img image.Image, out Output, dpi int) ([]byte, error) {
	if r.Ch != out.Channels() {
		return nil, fmt.Errorf("图是 %d 个通道，输出要 %d 个", r.Ch, out.Channels())
	}
	if out.Bilevel {
		return encodePNG1(r, dpi)
	}
	if out.Format == imagehdr.TIFF {
		return encodeTIFF(r, dpi)
	}
	if img == nil {
		img = r.Image()
	}
	if out.Format == imagehdr.JPEG {
		return encodeJPEG(img, JPEGQuality, dpi)
	}
	return encodePNG(img, dpi)
}

// EncodePreview 把预览图编成 JPEG（质量 85；黑白的原图也是灰度 JPEG）。
func EncodePreview(r *Raster) ([]byte, error) {
	return encodeJPEG(r.Image(), PreviewQuality, 0)
}

// encodeJPEG：Go 的编码器先写 SOI（FF D8），在它后面插 JFIF 的 APP0（单位英寸，横竖密度都是 dpi，没有缩略图）。
// DPI 超过 65535 写不进 JFIF，不写。
func encodeJPEG(img image.Image, quality, dpi int) ([]byte, error) {
	var buf bytes.Buffer
	b := img.Bounds()
	buf.Grow(b.Dx() * b.Dy() / 2)
	var w io.Writer = &buf
	if dpi > 0 && dpi <= math.MaxUint16 {
		app0 := []byte{0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 1, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(app0[12:], uint16(dpi))
		binary.BigEndian.PutUint16(app0[14:], uint16(dpi))
		w = &insertWriter{w: &buf, at: 2, ins: app0}
	}
	if err := jpeg.Encode(w, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("编码 JPEG 失败：%w", err)
	}
	return buf.Bytes(), nil
}

var pngEncoder = &png.Encoder{CompressionLevel: png.DefaultCompression}

// pngIHDREnd：签名（8）+ IHDR 块（长度 4、类型 4、内容 13、CRC 4）。Go 的编码器总是先写这 33 个字节。
const pngIHDREnd = 8 + 4 + 4 + 13 + 4

// encodePNG：灰度写 8 位灰度、彩色（不透明的 RGBA）写 8 位 RGB；pHYs 插在 IHDR 后面。
func encodePNG(img image.Image, dpi int) ([]byte, error) {
	var buf bytes.Buffer
	var w io.Writer = &buf
	if dpi > 0 {
		w = &insertWriter{w: &buf, at: pngIHDREnd, ins: pngChunk("pHYs", physData(dpi))}
	}
	if err := pngEncoder.Encode(w, img); err != nil {
		return nil, fmt.Errorf("编码 PNG 失败：%w", err)
	}
	data := buf.Bytes()
	if len(data) < pngIHDREnd || string(data[12:16]) != "IHDR" {
		return nil, errors.New("PNG 编码器写出的开头不是 IHDR")
	}
	return data, nil
}

// encodePNG1 写 1 位灰度 PNG（颜色类型 0，位深 1；0 黑、1 白）：灰度 < 128 算黑。每行不用滤波（黑白图滤波没有用）。
func encodePNG1(r *Raster, dpi int) ([]byte, error) {
	if r.Ch != 1 {
		return nil, errors.New("1 位 PNG 只能从灰度图写")
	}
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(r.W))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(r.H))
	ihdr[8], ihdr[9] = 1, 0 // 位深 1，灰度；压缩、滤波、隔行都是 0
	buf.Write(pngChunk("IHDR", ihdr))
	if dpi > 0 {
		buf.Write(pngChunk("pHYs", physData(dpi)))
	}
	var z bytes.Buffer
	zw, err := zlib.NewWriterLevel(&z, zlib.DefaultCompression)
	if err != nil {
		return nil, err
	}
	row := make([]byte, 1+(r.W+7)/8)
	for y := 0; y < r.H; y++ {
		clear(row)
		src := r.Pix[y*r.W : (y+1)*r.W]
		for x, v := range src {
			if v >= 128 {
				row[1+x>>3] |= 0x80 >> (x & 7)
			}
		}
		if _, err := zw.Write(row); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	buf.Write(pngChunk("IDAT", z.Bytes()))
	buf.Write(pngChunk("IEND", nil))
	return buf.Bytes(), nil
}

// physData 是 pHYs 的内容：横竖都是 dpi 换算成的每米像素数（四舍五入），单位 1（米）。
func physData(dpi int) []byte {
	ppm := uint32(math.Round(float64(dpi) * 100 / 2.54))
	p := make([]byte, 9)
	binary.BigEndian.PutUint32(p[0:], ppm)
	binary.BigEndian.PutUint32(p[4:], ppm)
	p[8] = 1
	return p
}

// pngChunk 是一个完整的块：长度、类型、内容、CRC（类型和内容的）。
func pngChunk(typ string, data []byte) []byte {
	out := make([]byte, 0, 12+len(data))
	out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
	out = append(out, typ...)
	out = append(out, data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

// insertWriter 原样转写，在第 at 个字节处插进 ins（编码器分几次写也一样）。
type insertWriter struct {
	w   io.Writer
	at  int64
	n   int64
	ins []byte
}

func (iw *insertWriter) Write(p []byte) (int, error) {
	total := len(p)
	if iw.ins != nil && iw.n+int64(len(p)) >= iw.at {
		k := iw.at - iw.n
		if _, err := iw.w.Write(p[:k]); err != nil {
			return 0, err
		}
		if _, err := iw.w.Write(iw.ins); err != nil {
			return 0, err
		}
		iw.ins = nil
		iw.n += k
		p = p[k:]
	}
	if _, err := iw.w.Write(p); err != nil {
		return 0, err
	}
	iw.n += int64(len(p))
	return total, nil
}

// TIFF（经典，小端）：文件头、各条带（Deflate，水平差分预测器）、IFD、IFD 放不下的值。条带约 256 KiB（未压缩），
// 并行压缩（各条带独立，结果和顺序压缩一样）。只写 8 位灰度（BlackIsZero）和 8 位 RGB，一个平面。

const (
	tiffStripBytes = 256 << 10

	tiffShort    = 3
	tiffLong     = 4
	tiffRational = 5
)

type tiffEntry struct {
	tag, typ uint16
	count    uint32
	data     []byte // 小端的值
}

func shorts(v ...int) []byte {
	b := make([]byte, 0, 2*len(v))
	for _, x := range v {
		b = binary.LittleEndian.AppendUint16(b, uint16(x))
	}
	return b
}

func longs(v ...int) []byte {
	b := make([]byte, 0, 4*len(v))
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, uint32(x))
	}
	return b
}

func encodeTIFF(r *Raster, dpi int) ([]byte, error) {
	w, h, ch := r.W, r.H, r.Ch
	rowBytes := w * ch
	rps := max(1, min(h, tiffStripBytes/rowBytes))
	n := (h + rps - 1) / rps
	strips := make([][]byte, n)
	errs := make([]error, n)
	var next sync.Mutex
	i := 0
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 8, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			row := make([]byte, rowBytes)
			for {
				next.Lock()
				k := i
				i++
				next.Unlock()
				if k >= n {
					return
				}
				strips[k], errs[k] = tiffStrip(r, k*rps, min(h, (k+1)*rps), row)
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("压缩 TIFF 失败：%w", err)
	}

	offsets, counts := make([]int, n), make([]int, n)
	off := 8
	for k, s := range strips {
		offsets[k], counts[k] = off, len(s)
		off += len(s)
	}
	off += off & 1 // IFD 从偶数偏移开始
	photometric := 1
	if ch == 3 {
		photometric = 2
	}
	bits := make([]int, ch)
	for k := range bits {
		bits[k] = 8
	}
	entries := []tiffEntry{
		{256, tiffLong, 1, longs(w)},
		{257, tiffLong, 1, longs(h)},
		{258, tiffShort, uint32(ch), shorts(bits...)},
		{259, tiffShort, 1, shorts(8)}, // Deflate（Adobe）
		{262, tiffShort, 1, shorts(photometric)},
		{273, tiffLong, uint32(n), longs(offsets...)},
		{277, tiffShort, 1, shorts(ch)},
		{278, tiffLong, 1, longs(rps)},
		{279, tiffLong, uint32(n), longs(counts...)},
	}
	if dpi > 0 {
		entries = append(entries,
			tiffEntry{282, tiffRational, 1, longs(dpi, 1)},
			tiffEntry{283, tiffRational, 1, longs(dpi, 1)})
	}
	entries = append(entries, tiffEntry{284, tiffShort, 1, shorts(1)}) // 一个平面
	if dpi > 0 {
		entries = append(entries, tiffEntry{296, tiffShort, 1, shorts(2)}) // 英寸
	}
	entries = append(entries, tiffEntry{317, tiffShort, 1, shorts(2)}) // 水平差分

	ifdLen := 2 + 12*len(entries) + 4
	extra := off + ifdLen
	ifd := make([]byte, 0, ifdLen)
	var tail []byte
	ifd = binary.LittleEndian.AppendUint16(ifd, uint16(len(entries)))
	for _, e := range entries {
		ifd = binary.LittleEndian.AppendUint16(ifd, e.tag)
		ifd = binary.LittleEndian.AppendUint16(ifd, e.typ)
		ifd = binary.LittleEndian.AppendUint32(ifd, e.count)
		if len(e.data) <= 4 {
			var v [4]byte
			copy(v[:], e.data)
			ifd = append(ifd, v[:]...)
			continue
		}
		if len(tail)&1 == 1 {
			tail = append(tail, 0)
		}
		ifd = binary.LittleEndian.AppendUint32(ifd, uint32(extra+len(tail)))
		tail = append(tail, e.data...)
	}
	ifd = binary.LittleEndian.AppendUint32(ifd, 0) // 没有下一个 IFD
	size := int64(extra) + int64(len(tail))
	if size > math.MaxUint32 {
		return nil, errors.New("TIFF 超过 4 GB，写不了")
	}

	out := make([]byte, 0, size)
	out = append(out, 'I', 'I', 42, 0)
	out = binary.LittleEndian.AppendUint32(out, uint32(off))
	for _, s := range strips {
		out = append(out, s...)
	}
	if len(out) < off {
		out = append(out, 0)
	}
	out = append(out, ifd...)
	return append(out, tail...), nil
}

// tiffStrip 压缩第 [y0, y1) 行：每行先做水平差分（每个样本减去左边同一通道的样本），再 zlib（Deflate）。
func tiffStrip(r *Raster, y0, y1 int, row []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.DefaultCompression)
	if err != nil {
		return nil, err
	}
	ch, n := r.Ch, len(row)
	for y := y0; y < y1; y++ {
		copy(row, r.Pix[y*n:(y+1)*n])
		for x := n - 1; x >= ch; x-- {
			row[x] -= row[x-ch]
		}
		if _, err := zw.Write(row); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
