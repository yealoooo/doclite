package imageedit

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"runtime"
	"slices"
	"sync"

	"doclite/imaging/imagehdr"
)

// 输出格式（requirements 5.12"输出格式"，用户 2026-11-01、11-03）：
//   - 结果是黑白（开了二值化，或原图本来就是 1 位黑白）→ 1 位 TIFF，CCITT G4（M14，g4.go；之前是 1 位灰度 PNG）；
//   - 其余：原图 JPEG → JPEG 质量 95（灰度的仍是灰度）；TIFF → TIFF（Deflate，无损）；PNG、BMP、GIF、WebP → PNG；
//   - 都是每通道 8 位（16 位的降到 8 位）；方向写进像素，不带 EXIF 方向；不带透明（铺白）；
//   - DPI 照抄原图（原图没写就不写）：JPEG 写 JFIF 的 APP0、PNG 写 pHYs、TIFF 写 XResolution / YResolution /
//     ResolutionUnit。server 照常从文件头读（imaging/imagehdr 是同一套规则）；
//   - ICC 和 EXIF（M14，meta.go）：ICC 在颜色和原图一样时写（JPEG 的 APP2，太大分段；PNG 的 iCCP；TIFF 的 34675），
//     EXIF 的几项写成新的一段（JPEG 的 APP1、PNG 的 eXIf、TIFF 的 IFD0 和 Exif 子 IFD）。
//
// Go 的编码器都不写 DPI、ICC、EXIF：JPEG 的在 SOI 后面插 APP0、APP1、APP2，PNG 的在 IHDR 后面插 iCCP、pHYs、eXIf；
// golang.org/x/image/tiff 的编码器总写 72 DPI，而且彩色图总带 alpha 通道（4 个样本），所以 TIFF 自己写。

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
	// Bilevel：1 位黑白（TIFF G4）。
	Bilevel bool
}

// OutputFor 是原图（文件头）按参数 st 生成时的输出格式：开了二值化（M12-5）、原图是 1 位黑白是 1 位 TIFF G4（M14）；
// 开了灰度（M13）的彩色原图存成灰度（格式照原图的规则）。
func OutputFor(info imagehdr.Info, st Settings) Output {
	if st.Binarize != nil || info.ColorMode == imagehdr.ColorBW {
		return Output{Format: imagehdr.TIFF, Gray: true, Bilevel: true}
	}
	gray := info.ColorMode == imagehdr.ColorGray || st.Grayscale
	switch info.Format {
	case imagehdr.JPEG, imagehdr.TIFF:
		return Output{Format: info.Format, Gray: gray}
	}
	return Output{Format: imagehdr.PNG, Gray: gray}
}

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

// Encode 按输出格式编码 r（r.Ch 要等于 out.Channels()）。彩色的 JPEG 就地把 r 换成 YCbCr（[yCbCrInPlace]，不另占整张的内存），
// 之后 r 不能再用；别的不改 r。dpi 为 0 表示不写。meta 是原图的 ICC 和 EXIF（[ReadMeta]；ICC 和结果的颜色不一样时不写）。
func Encode(r *Raster, out Output, dpi int, meta Meta) ([]byte, error) {
	if r.Ch != out.Channels() {
		return nil, fmt.Errorf("图是 %d 个通道，输出要 %d 个", r.Ch, out.Channels())
	}
	meta = meta.forOutput(out)
	switch {
	case out.Bilevel:
		return encodeG4TIFF(r, dpi, meta)
	case out.Format == imagehdr.TIFF:
		return encodeTIFF(r, dpi, meta)
	case out.Format == imagehdr.JPEG && r.Ch == 3:
		return encodeJPEG(yCbCrInPlace(r), JPEGQuality, dpi, meta)
	case out.Format == imagehdr.JPEG:
		return encodeJPEG(r.Image(), JPEGQuality, dpi, meta)
	}
	return encodePNG(r.Image(), dpi, meta)
}

// yCbCrInPlace 把 RGB 的 r 就地换成 JPEG 编码器的快速路径认的 *image.YCbCr（4:4:4）：每行原地改成一行 Y、一行 Cb、一行 Cr
// （三个平面共用 r.Pix，行距都是 3W），只用每段一行的临时缓冲（M21：原来先复制成整张 RGBA，每像素多 4 字节）。每个像素用
// color.RGBToYCbCr 换算，和编码器从 *image.RGBA 换算的一样；4:2:0 的抽样（2×2 取平均、边上重复最后一个像素）编码器两条路径
// 都按像素做，所以编出来的字节和从 RGBA 编的一样。
func yCbCrInPlace(r *Raster) *image.YCbCr {
	w := r.W
	parallelRows(r.H, func(y0, y1 int) {
		tmp := make([]byte, 3*w)
		for y := y0; y < y1; y++ {
			row := r.Pix[y*3*w : (y+1)*3*w]
			copy(tmp, row)
			for x := range w {
				row[x], row[w+x], row[2*w+x] = color.RGBToYCbCr(tmp[3*x], tmp[3*x+1], tmp[3*x+2])
			}
		}
	})
	return &image.YCbCr{Y: r.Pix, Cb: r.Pix[w:], Cr: r.Pix[2*w:], YStride: 3 * w, CStride: 3 * w,
		SubsampleRatio: image.YCbCrSubsampleRatio444, Rect: image.Rect(0, 0, w, r.H)}
}

// EncodePreview 把预览图编成 JPEG（质量 85；黑白的原图也是灰度 JPEG）。
func EncodePreview(r *Raster) ([]byte, error) {
	return encodeJPEG(r.Image(), PreviewQuality, 0, Meta{})
}

// iccSegment：JPEG 一个 APP2 段最多放 65535 − 2（长度）− 14（`ICC_PROFILE\0`、序号、段数）字节的 ICC，最多 255 段。
const iccSegment = 65519

// encodeJPEG：Go 的编码器先写 SOI（FF D8），在它后面插：JFIF 的 APP0（单位英寸，横竖密度都是 dpi，没有缩略图；DPI 超过
// 65535 写不进 JFIF，不写）、EXIF 的 APP1、ICC 的 APP2（分段）。EXIF 超过一个段放不下时不写，ICC 超过 255 段时不写。
func encodeJPEG(img image.Image, quality, dpi int, meta Meta) ([]byte, error) {
	var buf bytes.Buffer
	b := img.Bounds()
	buf.Grow(b.Dx() * b.Dy() / 2)
	var ins []byte
	if dpi > 0 && dpi <= math.MaxUint16 {
		app0 := []byte{0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 1, 1, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(app0[12:], uint16(dpi))
		binary.BigEndian.PutUint16(app0[14:], uint16(dpi))
		ins = append(ins, app0...)
	}
	if exif := meta.exifTIFF(); exif != nil && len(exif)+8 <= math.MaxUint16 {
		ins = append(ins, 0xFF, 0xE1)
		ins = binary.BigEndian.AppendUint16(ins, uint16(len(exif)+8))
		ins = append(ins, "Exif\x00\x00"...)
		ins = append(ins, exif...)
	}
	if n := (len(meta.ICC) + iccSegment - 1) / iccSegment; n > 0 && n <= 255 {
		for k := range n {
			part := meta.ICC[k*iccSegment : min(len(meta.ICC), (k+1)*iccSegment)]
			ins = append(ins, 0xFF, 0xE2)
			ins = binary.BigEndian.AppendUint16(ins, uint16(len(part)+16))
			ins = append(ins, "ICC_PROFILE\x00"...)
			ins = append(ins, byte(k+1), byte(n))
			ins = append(ins, part...)
		}
	}
	var w io.Writer = &buf
	if len(ins) > 0 {
		w = &insertWriter{w: &buf, at: 2, ins: ins}
	}
	if err := jpeg.Encode(w, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("编码 JPEG 失败：%w", err)
	}
	return buf.Bytes(), nil
}

var pngEncoder = &png.Encoder{CompressionLevel: png.DefaultCompression}

// pngIHDREnd：签名（8）+ IHDR 块（长度 4、类型 4、内容 13、CRC 4）。Go 的编码器总是先写这 33 个字节。
const pngIHDREnd = 8 + 4 + 4 + 13 + 4

// encodePNG：灰度写 8 位灰度、彩色（不透明的 RGBA）写 8 位 RGB；iCCP、pHYs、eXIf 插在 IHDR 后面。
func encodePNG(img image.Image, dpi int, meta Meta) ([]byte, error) {
	var buf bytes.Buffer
	var ins []byte
	if meta.ICC != nil {
		var z bytes.Buffer
		zw, _ := zlib.NewWriterLevel(&z, zlib.DefaultCompression)
		_, _ = zw.Write(meta.ICC)
		if err := zw.Close(); err != nil {
			return nil, err
		}
		ins = append(ins, pngChunk("iCCP", append([]byte("ICC Profile\x00\x00"), z.Bytes()...))...)
	}
	if dpi > 0 {
		ins = append(ins, pngChunk("pHYs", physData(dpi))...)
	}
	if exif := meta.exifTIFF(); exif != nil {
		ins = append(ins, pngChunk("eXIf", exif)...)
	}
	var w io.Writer = &buf
	if len(ins) > 0 {
		w = &insertWriter{w: &buf, at: pngIHDREnd, ins: ins}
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

// TIFF（经典，小端）：文件头、各条带、IFD0、IFD0 放不下的值、Exif 子 IFD（有拍摄时间时）和它放不下的值。
//   - 灰度、彩色：Deflate，水平差分预测器；条带约 256 KiB（未压缩），并行压缩（各条带独立，结果和顺序压缩一样）。只写 8 位
//     灰度（BlackIsZero）和 8 位 RGB，一个平面；
//   - 黑白（M14）：CCITT G4（g4.go），一个条带（RowsPerStrip = 高），不分块，T6Options 0（不用非压缩模式），
//     PhotometricInterpretation 0（WhiteIsZero：G4 的黑游程就是黑；x/image/tiff、libtiff、server 导出 PDF 时的 CCITTFaxDecode
//     （不写 BlackIs1）都这样理解），FillOrder 1（高位在前）；
//   - DPI 写 XResolution / YResolution（RATIONAL dpi/1）和 ResolutionUnit 2（英寸）；ICC 写 34675（UNDEFINED）；EXIF 的几项
//     写在 IFD0（文字标签）和 Exif 子 IFD（两个拍摄时间）里。

const (
	tiffStripBytes = 256 << 10

	// 条目的类型。
	tiffASCII     = 2
	tiffShort     = 3
	tiffLong      = 4
	tiffRational  = 5
	tiffUndefined = 7

	// 图像本身的标签（EXIF、ICC 的在 meta.go）。
	tagImageWidth      = 256
	tagImageLength     = 257
	tagBitsPerSample   = 258
	tagCompression     = 259
	tagPhotometric     = 262
	tagFillOrder       = 266
	tagStripOffsets    = 273
	tagSamplesPerPixel = 277
	tagRowsPerStrip    = 278
	tagStripByteCounts = 279
	tagXResolution     = 282
	tagYResolution     = 283
	tagPlanarConfig    = 284
	tagT6Options       = 293
	tagResolutionUnit  = 296
	tagPredictor       = 317

	compressionG4      = 4 // CCITT G4（T.6）
	compressionDeflate = 8 // Deflate（Adobe）

	photometricWhiteIsZero = 0
	photometricBlackIsZero = 1
	photometricRGB         = 2

	fillOrderMSB       = 1 // 高位在前
	planarContig       = 1 // 一个平面（RGBRGB…）
	predictorHorizon   = 2 // 水平差分
	resolutionUnitInch = 2
)

// tiffEntry 是要写进 IFD 的一个条目（读 TIFF 用 imgdecode 的）。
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

// encodeIFD 写一个 IFD（entries 已按标签号排好，没有下一个 IFD），从文件里的偏移 at 开始：条目数、条目、0、放不下的值
// （各自从偶数偏移开始）。
func encodeIFD(entries []tiffEntry, at int) []byte {
	ifdLen := 2 + 12*len(entries) + 4
	out := make([]byte, 0, ifdLen)
	var tail []byte
	out = binary.LittleEndian.AppendUint16(out, uint16(len(entries)))
	for _, e := range entries {
		out = binary.LittleEndian.AppendUint16(out, e.tag)
		out = binary.LittleEndian.AppendUint16(out, e.typ)
		out = binary.LittleEndian.AppendUint32(out, e.count)
		if len(e.data) <= 4 {
			var v [4]byte
			copy(v[:], e.data)
			out = append(out, v[:]...)
			continue
		}
		if len(tail)&1 == 1 {
			tail = append(tail, 0)
		}
		out = binary.LittleEndian.AppendUint32(out, uint32(at+ifdLen+len(tail)))
		tail = append(tail, e.data...)
	}
	out = binary.LittleEndian.AppendUint32(out, 0)
	return append(out, tail...)
}

// encodeIFDs 写 IFD0（entries）和 Exif 子 IFD（sub 不空时；IFD0 里加 34665 指向它），从文件里的偏移 at（偶数）开始。
// 两个 IFD 的条目按标签号排好（在副本上排，不改调用方的切片）。
func encodeIFDs(entries, sub []tiffEntry, at int) []byte {
	entries, sub = slices.Clone(entries), slices.Clone(sub)
	if len(sub) > 0 {
		entries = append(entries, tiffEntry{tagExifIFD, tiffLong, 1, longs(0)})
	}
	byTag := func(a, b tiffEntry) int { return int(a.tag) - int(b.tag) }
	slices.SortFunc(entries, byTag)
	out := encodeIFD(entries, at)
	if len(sub) == 0 {
		return out
	}
	subAt := at + len(out) + len(out)&1
	for i := range entries {
		if entries[i].tag == tagExifIFD {
			entries[i].data = longs(subAt)
		}
	}
	out = encodeIFD(entries, at) // 长度不变
	if len(out)&1 == 1 {
		out = append(out, 0)
	}
	slices.SortFunc(sub, byTag)
	return append(out, encodeIFD(sub, subAt)...)
}

// tiffFile 拼文件：文件头、各条带（从偏移 8 起依次放）、IFD。entries 是图像本身的标签（不含条带的位置、DPI），这里加上
// StripOffsets、StripByteCounts、DPI、ICC 和 EXIF。
func tiffFile(strips [][]byte, entries []tiffEntry, dpi int, meta Meta) ([]byte, error) {
	n := len(strips)
	offsets, counts := make([]int, n), make([]int, n)
	off := 8
	for k, s := range strips {
		offsets[k], counts[k] = off, len(s)
		off += len(s)
	}
	off += off & 1 // IFD 从偶数偏移开始
	entries = append(slices.Clone(entries),
		tiffEntry{tagStripOffsets, tiffLong, uint32(n), longs(offsets...)},
		tiffEntry{tagStripByteCounts, tiffLong, uint32(n), longs(counts...)})
	if dpi > 0 {
		entries = append(entries,
			tiffEntry{tagXResolution, tiffRational, 1, longs(dpi, 1)},
			tiffEntry{tagYResolution, tiffRational, 1, longs(dpi, 1)},
			tiffEntry{tagResolutionUnit, tiffShort, 1, shorts(resolutionUnitInch)})
	}
	if meta.ICC != nil {
		entries = append(entries, tiffEntry{tagICC, tiffUndefined, uint32(len(meta.ICC)), meta.ICC})
	}
	exif0, sub := meta.exifEntries()
	entries = append(entries, exif0...)
	ifd := encodeIFDs(entries, sub, off)
	size := int64(off) + int64(len(ifd))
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
	return append(out, ifd...), nil
}

func encodeTIFF(r *Raster, dpi int, meta Meta) ([]byte, error) {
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
	photometric := photometricBlackIsZero
	if ch == 3 {
		photometric = photometricRGB
	}
	bits := make([]int, ch)
	for k := range bits {
		bits[k] = 8
	}
	return tiffFile(strips, []tiffEntry{
		{tagImageWidth, tiffLong, 1, longs(w)},
		{tagImageLength, tiffLong, 1, longs(h)},
		{tagBitsPerSample, tiffShort, uint32(ch), shorts(bits...)},
		{tagCompression, tiffShort, 1, shorts(compressionDeflate)},
		{tagPhotometric, tiffShort, 1, shorts(photometric)},
		{tagSamplesPerPixel, tiffShort, 1, shorts(ch)},
		{tagRowsPerStrip, tiffLong, 1, longs(rps)},
		{tagPlanarConfig, tiffShort, 1, shorts(planarContig)},
		{tagPredictor, tiffShort, 1, shorts(predictorHorizon)},
	}, dpi, meta)
}

// encodeG4TIFF 写 1 位 TIFF，CCITT G4（r 是灰度，< 128 算黑）。
func encodeG4TIFF(r *Raster, dpi int, meta Meta) ([]byte, error) {
	if r.Ch != 1 {
		return nil, errors.New("1 位 TIFF 只能从灰度图写")
	}
	return tiffFile([][]byte{encodeG4(r)}, []tiffEntry{
		{tagImageWidth, tiffLong, 1, longs(r.W)},
		{tagImageLength, tiffLong, 1, longs(r.H)},
		{tagBitsPerSample, tiffShort, 1, shorts(1)},
		{tagCompression, tiffShort, 1, shorts(compressionG4)},
		{tagPhotometric, tiffShort, 1, shorts(photometricWhiteIsZero)},
		{tagFillOrder, tiffShort, 1, shorts(fillOrderMSB)},
		{tagSamplesPerPixel, tiffShort, 1, shorts(1)},
		{tagRowsPerStrip, tiffLong, 1, longs(r.H)}, // 一个条带
		{tagT6Options, tiffLong, 1, longs(0)},      // 不用非压缩模式
	}, dpi, meta)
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
