package imgdecode

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"os"

	"golang.org/x/image/tiff"
)

// TIFF：先读第一个 IFD 看压缩方式，JPEG 压缩（7、旧式 6）自己解，其余交给 x/image/tiff。
// 只读 JPEG 压缩要用的几个标签（imaging/imagehdr 的 IFD 读取没有导出；server 的 export/bundle 有一份更全的，
// 共用模块不能用 server 的 internal 包）。文件头里的个数、偏移都不可信：读之前检查范围，数组有上限。
// 同一套 IFD 读取也给 imageedit 读原图的 ICC、EXIF（[ReadTIFFDir]：TIFF 文件，或嵌在 JPEG、PNG、WebP 里的 EXIF）。

const (
	tagImageWidth      = 256
	tagImageLength     = 257
	tagBitsPerSample   = 258
	tagCompression     = 259
	tagPhotometric     = 262
	tagStripOffsets    = 273
	tagSamplesPerPixel = 277
	tagRowsPerStrip    = 278
	tagStripByteCounts = 279
	tagPlanarConfig    = 284
	tagTileWidth       = 322
	tagTileLength      = 323
	tagTileOffsets     = 324
	tagTileByteCounts  = 325
	tagInkSet          = 332
	tagJPEGTables      = 347
	tagJPEGIF          = 513 // 旧式 JPEG：JPEGInterchangeFormat
	tagJPEGIFLength    = 514

	// 压缩方式。MH（2，CCITT 一维）x/image/tiff 不支持（解码报不支持），这里也不管它。
	compG3    = 3
	compG4    = 4
	compOJPEG = 6
	compJPEG  = 7

	// 条目的类型。
	typeByte      = 1
	typeASCII     = 2
	typeShort     = 3
	typeLong      = 4
	typeUndefined = 7
	typeIFD       = 13

	maxIFDEntries = 4096
	maxBlocks     = 1 << 18 // 条带、分块最多这么多个
	maxTables     = 1 << 20 // JPEGTables 最多 1 MiB
)

type ifdEntry struct {
	typ   uint16
	count uint32
	val   [4]byte
}

// ifd 是经典 TIFF 的一个 IFD。TIFF 结构可以嵌在别的文件里（JPEG 的 APP1、PNG 的 eXIf）：它在 ra 里从 base 起、长 size 字节，
// 里面的偏移都相对 base，读的范围不能超出这一段。TIFF 文件本身是 base 0、size 文件大小。
type ifd struct {
	ra         io.ReaderAt
	base, size int64
	bo         binary.ByteOrder
	entries    map[uint16]ifdEntry
}

func corruptf(format string, args ...any) *Error     { return errorf(KindCorrupt, format, args...) }
func unsupportedf(format string, args ...any) *Error { return errorf(KindUnsupported, format, args...) }

// read 读这一段里的 [off, off+n)（相对 base），不能超出这一段。
func (d *ifd) read(off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || off > d.size || n > d.size-off {
		return nil, corruptf("TIFF 里偏移 %d 处的 %d 个字节超出了文件范围", off, n)
	}
	b := make([]byte, n)
	return b, readFull(d.ra, b, d.base+off)
}

// readFull 读满 b；文件比说的短（读到末尾）算文件坏了，其余的读错误原样返回。
func readFull(ra io.ReaderAt, b []byte, off int64) error {
	m, err := ra.ReadAt(b, off)
	if m == len(b) {
		return nil
	}
	if err == nil || err == io.EOF {
		return corruptf("TIFF 文件不完整")
	}
	return err
}

// readIFD 读 TIFF 文件的第一个 IFD。
func readIFD(ra io.ReaderAt, size int64) (*ifd, error) { return readTIFFAt(ra, 0, size) }

// readTIFFAt 读 ra 里从 base 起、长 size 字节的 TIFF 结构：文件头和第一个 IFD。
func readTIFFAt(ra io.ReaderAt, base, size int64) (*ifd, error) {
	d := &ifd{ra: ra, base: base, size: size}
	h, err := d.read(0, 8)
	if err != nil {
		return nil, err
	}
	switch string(h[:4]) {
	case "II*\x00":
		d.bo = binary.LittleEndian
	case "MM\x00*":
		d.bo = binary.BigEndian
	default:
		return nil, corruptf("TIFF 文件头不对")
	}
	return d.ifdAt(int64(d.bo.Uint32(h[4:])))
}

// ifdAt 读同一段 TIFF 结构里偏移 off 处的 IFD（第一个 IFD、Exif 子 IFD）。同一个标签出现几次的取第一个。
func (d *ifd) ifdAt(off int64) (*ifd, error) {
	out := &ifd{ra: d.ra, base: d.base, size: d.size, bo: d.bo, entries: map[uint16]ifdEntry{}}
	b, err := out.read(off, 2)
	if err != nil {
		return nil, err
	}
	count := int64(out.bo.Uint16(b))
	if count > maxIFDEntries {
		return nil, corruptf("TIFF 的 IFD 有 %d 个条目，太多", count)
	}
	raw, err := out.read(off+2, count*12)
	if err != nil {
		return nil, err
	}
	for i := int64(0); i < count; i++ {
		e := raw[i*12 : i*12+12]
		tag := out.bo.Uint16(e)
		if _, dup := out.entries[tag]; dup {
			continue
		}
		ent := ifdEntry{typ: out.bo.Uint16(e[2:]), count: out.bo.Uint32(e[4:])}
		copy(ent.val[:], e[8:12])
		out.entries[tag] = ent
	}
	return out, nil
}

// uints 读整数数组（BYTE、SHORT、LONG），最多 maxCount 个；没有这个标签时 ok 为 false。
func (d *ifd) uints(tag uint16, maxCount int) (v []uint32, ok bool, err error) {
	e, ok := d.entries[tag]
	if !ok {
		return nil, false, nil
	}
	var size int64
	switch e.typ {
	case typeByte:
		size = 1
	case typeShort:
		size = 2
	case typeLong:
		size = 4
	default:
		return nil, true, corruptf("TIFF 标签 %d 的类型 %d 不是整数", tag, e.typ)
	}
	if e.count == 0 || int64(e.count) > int64(maxCount) {
		return nil, true, corruptf("TIFF 标签 %d 有 %d 个值，不对", tag, e.count)
	}
	total := int64(e.count) * size
	b := e.val[:min(total, 4)]
	if total > 4 {
		if b, err = d.read(int64(d.bo.Uint32(e.val[:])), total); err != nil {
			return nil, true, err
		}
	}
	v = make([]uint32, e.count)
	for i := range v {
		switch size {
		case 1:
			v[i] = uint32(b[i])
		case 2:
			v[i] = uint32(d.bo.Uint16(b[2*i:]))
		default:
			v[i] = d.bo.Uint32(b[4*i:])
		}
	}
	return v, true, nil
}

// uint 读整数标签的第一个值；没有时返回 def。
func (d *ifd) uint(tag uint16, def uint32) (uint32, error) {
	v, ok, err := d.uints(tag, 1<<16)
	if err != nil || !ok {
		return def, err
	}
	return v[0], nil
}

// bytes 读每个值 1 字节的标签（BYTE、UNDEFINED；ascii 时是 ASCII，原样带结尾的 NUL），1–maxCount 个；没有时返回 nil。
func (d *ifd) bytes(tag uint16, maxCount int, ascii bool) ([]byte, error) {
	e, ok := d.entries[tag]
	if !ok {
		return nil, nil
	}
	typeOK := e.typ == typeByte || e.typ == typeUndefined
	if ascii {
		typeOK = e.typ == typeASCII
	}
	if !typeOK || e.count == 0 || int64(e.count) > int64(maxCount) {
		return nil, corruptf("TIFF 标签 %d 的类型或长度不对", tag)
	}
	if e.count <= 4 {
		return bytes.Clone(e.val[:e.count]), nil
	}
	return d.read(int64(d.bo.Uint32(e.val[:])), int64(e.count))
}

// TIFFDir 是一段 TIFF 结构里的一个 IFD，给 imageedit 读原图的 ICC、EXIF 用（读法、防坏数据同解码：偏移、长度不超出
// 这一段，条目个数、值的长度有上限）。读不出的都返回错误，调用方当没有。
type TIFFDir struct{ d *ifd }

// ReadTIFFDir 读 ra 里从 base 起、长 size 字节的 TIFF 结构的第一个 IFD（偏移都相对 base：TIFF 文件是 0 和文件大小，
// JPEG 的 EXIF 是 APP1 里 `Exif\0\0` 之后的那段）。
func ReadTIFFDir(ra io.ReaderAt, base, size int64) (*TIFFDir, error) {
	d, err := readTIFFAt(ra, base, size)
	if err != nil {
		return nil, err
	}
	return &TIFFDir{d}, nil
}

// SubDir 读标签 tag（LONG 或 IFD 类型、一个值）指向的 IFD，例如 34665 的 Exif 子 IFD；没有这个标签时为 nil。
func (t *TIFFDir) SubDir(tag uint16) (*TIFFDir, error) {
	e, ok := t.d.entries[tag]
	if !ok {
		return nil, nil
	}
	if (e.typ != typeLong && e.typ != typeIFD) || e.count != 1 {
		return nil, corruptf("TIFF 标签 %d 不是指向 IFD 的偏移", tag)
	}
	d, err := t.d.ifdAt(int64(t.d.bo.Uint32(e.val[:])))
	if err != nil {
		return nil, err
	}
	return &TIFFDir{d}, nil
}

// Bytes 读 BYTE、UNDEFINED 类型的标签（1–maxLen 个）；没有这个标签时为 nil。
func (t *TIFFDir) Bytes(tag uint16, maxLen int) ([]byte, error) { return t.d.bytes(tag, maxLen, false) }

// ASCII 读 ASCII 类型的标签（原样，带结尾的 NUL；1–maxLen 个）；没有这个标签时为 nil。
func (t *TIFFDir) ASCII(tag uint16, maxLen int) ([]byte, error) { return t.d.bytes(tag, maxLen, true) }

// TIFFSamples 读 TIFF 第一个 IFD 的每个样本的位数（BitsPerSample 的第一个值，没写按 1）和每像素的样本数
// （SamplesPerPixel，没写按 1），估算整张解码要多少内存用（[Source.DecodeBytes]）。读不出来时 ok 为 false。
func (s *Source) TIFFSamples() (bits, samples int, ok bool) {
	f, err := os.Open(s.Path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	d, err := readIFD(f, s.Size)
	if err != nil {
		return 0, 0, false
	}
	b, err1 := d.uint(tagBitsPerSample, 1)
	n, err2 := d.uint(tagSamplesPerPixel, 1)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return int(min(b, 64)), int(min(n, 64)), true
}

// decodeTIFF：JPEG 压缩的自己解，其余交给 x/image/tiff（LZW、Deflate、PackBits 先查每块解压出来超没超应有的大小，见
// tiffinflate.go）。第一个 IFD 读不出来时也交给它（由它报错）。
//
// CCITT（G3、G4；MH 不支持）压缩：码里的白段解成 0 位、黑段解成 1 位，0 是白还是黑由 PhotometricInterpretation 定（libtiff、
// 系统的解码、server 导出 PDF 的 BlackIs1 都这样）；x/image/tiff 不管它，总把白段解成白，所以 BlackIsZero（1，Pillow 等
// 用 libtiff 写的）的解出来是反色，这里再反过来。
func decodeTIFF(ctx context.Context, r *ctxFile, size int64) (image.Image, error) {
	d, err := readIFD(r, size)
	ccittBlackIsZero := false
	if err == nil {
		var comp uint32
		comp, err = d.uint(tagCompression, 1)
		if err == nil && (comp == compJPEG || comp == compOJPEG) {
			l, err := d.jpegLayout(int(comp))
			if err != nil {
				return nil, err
			}
			return l.decode(ctx, r)
		}
		if err == nil && (comp == compG3 || comp == compG4) {
			pi, err := d.uint(tagPhotometric, 0)
			ccittBlackIsZero = err == nil && pi == 1
		}
		if err == nil {
			if err := d.checkInflate(r, comp); err != nil { // 解压炸弹（tiffinflate.go）
				return nil, err
			}
		}
	}
	img, err := tiff.Decode(r)
	if err == nil && ccittBlackIsZero {
		if g, ok := img.(*image.Gray); ok {
			for i := range g.Pix {
				g.Pix[i] = 255 - g.Pix[i]
			}
		}
	}
	return img, err
}
