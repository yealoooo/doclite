package testkit

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"testing"
)

// 造带 ICC、EXIF 的原图（读、写元数据的测试用），和核对写出来的 TIFF 结构。EXIF 是一段小端（或大端）的 TIFF 结构。

// EXIF 里要带的 8 项的标签（同 internal/tifftag；这里另写一份数字，核对时不依赖被测的代码）。
const (
	tagImageDescription  = 270
	tagMake              = 271
	tagModel             = 272
	tagDateTime          = 306
	TagArtist            = 315
	tagCopyright         = 33432
	tagExifIFD           = 34665
	tagICC               = 34675
	tagDateTimeOriginal  = 36867
	TagDateTimeDigitized = 36868
)

// ExifFields 是原图 EXIF 里要带的 8 项（IFD0 6 项、Exif 子 IFD 2 项）。
func ExifFields() map[uint16][]byte {
	return map[uint16][]byte{
		tagMake: []byte("Fujitsu"), tagModel: []byte("fi-7160"), tagDateTime: []byte("2025:03:18 09:30:00"),
		TagArtist: []byte("张三"), tagCopyright: []byte("某某档案馆"), tagImageDescription: []byte("会议纪要"),
		tagDateTimeOriginal: []byte("2025:03:18 09:29:58"), TagDateTimeDigitized: []byte("2025:03:18 09:29:59"),
	}
}

// entry 是 TIFF 结构里的一个条目（值按小端写好）。
type entry struct {
	Tag, Type uint16
	Count     uint32
	Data      []byte
}

// ascii 是 ASCII 类型的条目（带结尾的 NUL）。
func ascii(tag uint16, v []byte) entry {
	d := append(bytes.Clone(v), 0)
	return entry{tag, 2, uint32(len(d)), d}
}

// ExifBlob 是原图的 EXIF：要带的 8 项，加上不该带的方向（6）、Software、GPS 指针（IFD0）和 MakerNote（Exif 子 IFD）；icc 不为
// nil 时 IFD0 里另放 34675。bigEndian 时写成大端。
func ExifBlob(bigEndian bool, icc []byte) []byte {
	f := ExifFields()
	var ifd0, sub []entry
	for _, tag := range []uint16{tagImageDescription, tagMake, tagModel, tagDateTime, TagArtist, tagCopyright} {
		ifd0 = append(ifd0, ascii(tag, f[tag]))
	}
	ifd0 = append(ifd0, entry{274, 3, 1, []byte{6, 0}}, ascii(305, []byte("Scan")), entry{34853, 4, 1, []byte{8, 0, 0, 0}})
	if icc != nil {
		ifd0 = append(ifd0, entry{tagICC, 7, uint32(len(icc)), icc})
	}
	sub = []entry{ascii(tagDateTimeOriginal, f[tagDateTimeOriginal]), ascii(TagDateTimeDigitized, f[TagDateTimeDigitized]),
		{37500, 7, 8, []byte("NIKON\x00\x01\x02")}}
	return tiffStruct(bigEndian, ifd0, sub)
}

// tiffStruct 写一段 TIFF 结构：文件头、IFD0（entries）和 Exif 子 IFD（sub 不空时，IFD0 里加 34665 指向它）。条目按标签号排好，
// 放不下的值跟在各自的 IFD 后面。bigEndian 时整段是大端（值里的 SHORT、LONG 跟着换）。
func tiffStruct(bigEndian bool, entries, sub []entry) []byte {
	var bo interface {
		binary.ByteOrder
		binary.AppendByteOrder
	} = binary.LittleEndian
	head := []byte{'I', 'I', 42, 0, 8, 0, 0, 0}
	if bigEndian {
		bo = binary.BigEndian
		head = []byte{'M', 'M', 0, 42, 0, 0, 0, 8}
	}
	entries = slices.Clone(entries)
	if len(sub) > 0 {
		entries = append(entries, entry{tagExifIFD, 4, 1, make([]byte, 4)})
	}
	byTag := func(a, b entry) int { return int(a.Tag) - int(b.Tag) }
	slices.SortFunc(entries, byTag)
	sub = slices.Clone(sub)
	slices.SortFunc(sub, byTag)
	value := func(e entry) []byte { // 小端写的值按类型换成 bo
		d := bytes.Clone(e.Data)
		for i := 0; e.Type == 3 && i+1 < len(d); i += 2 {
			bo.PutUint16(d[i:], binary.LittleEndian.Uint16(e.Data[i:]))
		}
		for i := 0; e.Type == 4 && i+3 < len(d); i += 4 {
			bo.PutUint32(d[i:], binary.LittleEndian.Uint32(e.Data[i:]))
		}
		return d
	}
	ifd := func(list []entry, at int) []byte {
		n := 2 + 12*len(list) + 4
		out := bo.AppendUint16(nil, uint16(len(list)))
		var tail []byte
		for _, e := range list {
			out = bo.AppendUint16(out, e.Tag)
			out = bo.AppendUint16(out, e.Type)
			out = bo.AppendUint32(out, e.Count)
			d := value(e)
			if len(d) <= 4 {
				var v [4]byte
				copy(v[:], d)
				out = append(out, v[:]...)
				continue
			}
			out = bo.AppendUint32(out, uint32(at+n+len(tail)))
			tail = append(tail, d...)
		}
		out = bo.AppendUint32(out, 0)
		return append(out, tail...)
	}
	first := ifd(entries, 8)
	out := append(head, first...)
	if len(sub) == 0 {
		return out
	}
	subAt := len(out)
	for i, e := range entries {
		if e.Tag == tagExifIFD {
			bo.PutUint32(out[8+2+12*i+8:], uint32(subAt))
		}
	}
	return append(out, ifd(sub, subAt)...)
}

// TIFFTags 读一段 TIFF 结构（文件或 EXIF）：IFD0 每个标签的第一个值（SHORT、LONG、IFD 是值，其余是个数），Exif 子 IFD 有哪些
// 标签，IFD0 后面还有没有 IFD（下一个的偏移）。核对写出来的标签用（不依赖被测的读取）。
func TIFFTags(t testing.TB, b []byte) (ifd0 map[uint16]uint32, sub map[uint16]bool, next uint32) {
	t.Helper()
	var bo binary.ByteOrder = binary.LittleEndian
	if string(b[:2]) == "MM" {
		bo = binary.BigEndian
	}
	read := func(off uint32) (map[uint16]uint32, uint32) {
		n := uint32(bo.Uint16(b[off:]))
		out := map[uint16]uint32{}
		for i := uint32(0); i < n; i++ {
			e := b[off+2+12*i:]
			tag, typ, count := bo.Uint16(e), bo.Uint16(e[2:]), bo.Uint32(e[4:])
			switch typ {
			case 3:
				out[tag] = uint32(bo.Uint16(e[8:]))
			case 4, 13:
				out[tag] = bo.Uint32(e[8:])
			default:
				out[tag] = count
			}
		}
		return out, bo.Uint32(b[off+2+12*n:])
	}
	ifd0, next = read(bo.Uint32(b[4:]))
	if off, ok := ifd0[tagExifIFD]; ok {
		s, _ := read(off)
		sub = map[uint16]bool{}
		for tag := range s {
			sub[tag] = true
		}
	}
	return ifd0, sub, next
}

// CheckExif：blob（写出来的 EXIF 或 TIFF 文件）里要带的 8 项都在，方向、Software、GPS、MakerNote 不在，没有 IFD1（缩略图）。
func CheckExif(t testing.TB, name string, blob []byte) {
	t.Helper()
	if blob == nil {
		t.Fatalf("%s：结果里没有 EXIF", name)
	}
	ifd0, sub, next := TIFFTags(t, blob)
	for _, tag := range []uint16{tagImageDescription, tagMake, tagModel, tagDateTime, TagArtist, tagCopyright} {
		if _, ok := ifd0[tag]; !ok {
			t.Errorf("%s：EXIF 里没有 %d", name, tag)
		}
	}
	for _, tag := range []uint16{274, 305, 34853} {
		if _, ok := ifd0[tag]; ok {
			t.Errorf("%s：EXIF 里不该有 %d", name, tag)
		}
	}
	if !sub[tagDateTimeOriginal] || !sub[TagDateTimeDigitized] || sub[37500] || next != 0 {
		t.Errorf("%s：Exif 子 IFD %v，下一个 IFD %d", name, sub, next)
	}
}

// FakeICC 是一个 n 字节的"配置文件"（只有头像样：长度、设备类、颜色空间、acsp）。
func FakeICC(n int, space string) []byte {
	b := make([]byte, n)
	binary.BigEndian.PutUint32(b, uint32(n))
	copy(b[12:], "mntr")
	copy(b[16:], space)
	copy(b[36:], "acsp")
	for i := 128; i < n; i++ {
		b[i] = byte(i * 7)
	}
	return b
}

// ICCSegments 把 icc 按 size 字节一段切成 JPEG 的 APP2 内容（带 `ICC_PROFILE\0`、序号、段数）。
func ICCSegments(icc []byte, size int) [][]byte {
	n := (len(icc) + size - 1) / size
	var out [][]byte
	for k := range n {
		s := append([]byte("ICC_PROFILE\x00"), byte(k+1), byte(n))
		out = append(out, append(s, icc[k*size:min(len(icc), (k+1)*size)]...))
	}
	return out
}

// RGBImage 是一张 w×h 的彩色图（像素按下标算）。
func RGBImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 13)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	return img
}

// JPEGWith 编一张 JPEG，SOI 后面插上 APP1 Exif（exif 不为 nil 时）和若干段 APP2（segs 是每段的内容，已带 ICC_PROFILE 头）。
func JPEGWith(t testing.TB, img image.Image, exif []byte, segs [][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	var ins []byte
	if exif != nil {
		ins = append(ins, 0xFF, 0xE1)
		ins = binary.BigEndian.AppendUint16(ins, uint16(len(exif)+8))
		ins = append(append(ins, "Exif\x00\x00"...), exif...)
	}
	for _, s := range segs {
		ins = append(ins, 0xFF, 0xE2)
		ins = binary.BigEndian.AppendUint16(ins, uint16(len(s)+2))
		ins = append(ins, s...)
	}
	return append(append(append([]byte{}, data[:2]...), ins...), data[2:]...)
}

// PNGWith 编一张 PNG，IHDR 后面插上 iCCP（icc 不为 nil 时）和 eXIf（exif 不为 nil 时）。
func PNGWith(t testing.TB, img image.Image, icc, exif []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	const ihdrEnd = 8 + 4 + 4 + 13 + 4
	var ins []byte
	if icc != nil {
		var z bytes.Buffer
		zw := zlib.NewWriter(&z)
		_, _ = zw.Write(icc)
		_ = zw.Close()
		ins = append(ins, pngChunk("iCCP", append([]byte("sRGB\x00\x00"), z.Bytes()...))...)
	}
	if exif != nil {
		ins = append(ins, pngChunk("eXIf", exif)...)
	}
	return append(append(append([]byte{}, data[:ihdrEnd]...), ins...), data[ihdrEnd:]...)
}

// pngChunk 是一个完整的 PNG 块：长度、类型、内容、CRC。
func pngChunk(typ string, data []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	out = append(out, typ...)
	out = append(out, data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[4:]))
}

// JPEGSegment 是 JPEG 的一段：标记和内容（不含长度）。
type JPEGSegment struct {
	Marker byte
	Body   []byte
}

// JPEGSegments 列出 JPEG 在 SOS 之前的段。
func JPEGSegments(data []byte) (out []JPEGSegment) {
	pos := 2
	for pos+4 <= len(data) && data[pos] == 0xFF && data[pos+1] != 0xDA {
		n := int(binary.BigEndian.Uint16(data[pos+2:]))
		out = append(out, JPEGSegment{data[pos+1], data[pos+4 : pos+2+n]})
		pos += 2 + n
	}
	return out
}
