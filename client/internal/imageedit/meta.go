package imageedit

// 保留 ICC 和 EXIF（requirements 5.12"输出格式"，M14）：从原图的字节里读 ICC 颜色配置文件和 EXIF 里的设备、时间几项，
// 写进结果（写法见 encode.go）。
//
//   - 读：JPEG 的 APP2 `ICC_PROFILE`（可以分段，按序号拼起来，缺段、序号不对就不要）和第一个 APP1 `Exif`；PNG 的 iCCP
//     （zlib）和 eXIf；TIFF 第一个 IFD 的 34675（ICC）和几个文字标签、Exif 子 IFD 里的两个时间；WebP 的 ICCP、EXIF 块。
//     BMP、GIF 不读。
//   - 只取 Make、Model、DateTime、DateTimeOriginal、DateTimeDigitized、Artist、Copyright、ImageDescription（ASCII，到第一个
//     NUL 为止，全是空白的不要，超过 maxExifString 的不要）；方向、缩略图、GPS、厂商私有的和其余的都不带。
//   - ICC 要像个配置文件（≥ 132 字节、头里的长度不超过实际、`acsp`、设备类是 mntr / scnr / prtr / spac），颜色空间记下来
//     （RGB 或 GRAY，其余不要），写的时候只在和结果的颜色一样时写（彩色开了灰度、黑白的结果、CMYK 的原图都不写）。
//   - 文件里的偏移、长度、个数都不可信：读之前查范围，个数、大小有上限；读不出、写法不认识的就当没有，不报错。

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"

	"doclite/client/internal/imagehdr"
)

const (
	// maxICC：ICC 配置文件最大 8 MiB（常见的几百 KB 以内）。
	maxICC = 8 << 20
	// maxExifString：一项文字最长 4 KiB（几项加起来也放得进 JPEG 的一个 APP1 段）。
	maxExifString = 4096
	// maxMetaSegments：JPEG 的段、PNG 和 WebP 的块最多看这么多个。
	maxMetaSegments = 1 << 16
	// maxExifEntries：一个 IFD 最多这么多个条目。
	maxExifEntries = 1024
)

// EXIF 的标签（IFD0 和 Exif 子 IFD）。
const (
	tagImageDescription  = 270
	tagMake              = 271
	tagModel             = 272
	tagDateTime          = 306
	tagArtist            = 315
	tagCopyright         = 33432
	tagExifIFD           = 34665
	tagICC               = 34675
	tagExifVersion       = 36864
	tagDateTimeOriginal  = 36867
	tagDateTimeDigitized = 36868
)

// exifIFD0Tags、exifSubTags 是要带的几项（按标签号排好）。
var (
	exifIFD0Tags = []uint16{tagImageDescription, tagMake, tagModel, tagDateTime, tagArtist, tagCopyright}
	exifSubTags  = []uint16{tagDateTimeOriginal, tagDateTimeDigitized}
)

// Meta 是从原图读出、要带到结果里的东西。
type Meta struct {
	// ICC 是 ICC 配置文件（原样）；ICCSpace 是它的颜色空间：'RGB ' 或 'GRAY'。没有时都为空。
	ICC      []byte
	ICCSpace string
	// Exif 是带的几项文字（不含结尾的 NUL），键是标签号（IFD0 的和 Exif 子 IFD 的两个时间）。
	Exif map[uint16][]byte
}

// forOutput 是结果 out 要写的：ICC 只在颜色和结果一样时写（黑白不写）；EXIF 都写。
func (m Meta) forOutput(out Output) Meta {
	want := "RGB "
	if out.Gray {
		want = "GRAY"
	}
	if out.Bilevel || m.ICCSpace != want {
		m.ICC, m.ICCSpace = nil, ""
	}
	return m
}

// ReadMeta 读 path（格式是 format）里的 ICC 和 EXIF。读不出的部分当没有。
func ReadMeta(path string, format imagehdr.Format) Meta {
	f, err := os.Open(path)
	if err != nil {
		return Meta{}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Meta{}
	}
	return readMeta(f, st.Size(), format)
}

func readMeta(ra io.ReaderAt, size int64, format imagehdr.Format) Meta {
	m := &metaReader{ra: ra, size: size}
	switch format {
	case imagehdr.JPEG:
		m.jpeg()
	case imagehdr.PNG:
		m.png()
	case imagehdr.TIFF:
		m.tiff(0, size, true)
	case imagehdr.WebP:
		m.webp()
	}
	return m.meta
}

type metaReader struct {
	ra   io.ReaderAt
	size int64
	meta Meta
}

// read 读 [off, off+n)，超出文件、读不全时 ok 为 false。
func (m *metaReader) read(off, n int64) ([]byte, bool) {
	if off < 0 || n < 0 || off > m.size || n > m.size-off || n > maxICC+64 {
		return nil, false
	}
	b := make([]byte, n)
	k, _ := m.ra.ReadAt(b, off)
	return b, k == len(b)
}

// setICC 核对、记下 ICC。
func (m *metaReader) setICC(b []byte) {
	if m.meta.ICC != nil {
		return
	}
	if len(b) < 132 || string(b[36:40]) != "acsp" {
		return
	}
	n := binary.BigEndian.Uint32(b)
	if n < 132 || int64(n) > int64(len(b)) {
		return
	}
	switch string(b[12:16]) {
	case "mntr", "scnr", "prtr", "spac":
	default:
		return
	}
	space := string(b[16:20])
	if space != "RGB " && space != "GRAY" {
		return
	}
	m.meta.ICC, m.meta.ICCSpace = bytes.Clone(b[:n]), space
}

// jpeg：SOI 之后逐段读到 SOS（或 EOI），收 APP1 Exif（第一个）和 APP2 ICC_PROFILE（各段）。
func (m *metaReader) jpeg() {
	const iccSig = "ICC_PROFILE\x00"
	type part struct {
		total int
		data  []byte
	}
	parts := map[int]part{}
	total := -1
	badICC := false
	exifDone := false
	pos := int64(2)
	for range maxMetaSegments {
		h, ok := m.read(pos, 4)
		if !ok || h[0] != 0xFF {
			break
		}
		marker := h[1]
		if marker == 0xFF {
			pos++
			continue
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 || marker == 0xD8 || marker == 0x00 {
			break
		}
		length := int64(binary.BigEndian.Uint16(h[2:]))
		if length < 2 {
			break
		}
		payload, plen := pos+4, length-2
		switch {
		case marker == 0xE1 && !exifDone && plen > 6:
			if sig, ok := m.read(payload, 6); ok && string(sig) == "Exif\x00\x00" {
				exifDone = true
				m.tiff(payload+6, min(payload+plen, m.size), false)
			}
		case marker == 0xE2 && plen > int64(len(iccSig))+2:
			p, ok := m.read(payload, plen)
			if !ok || string(p[:len(iccSig)]) != iccSig {
				break
			}
			seq, n := int(p[len(iccSig)]), int(p[len(iccSig)+1])
			if _, dup := parts[seq]; dup || seq < 1 || seq > n || (total >= 0 && n != total) {
				badICC = true
				break
			}
			total = n
			parts[seq] = part{n, p[len(iccSig)+2:]}
		}
		pos = payload + plen
	}
	if badICC || total < 1 || len(parts) != total {
		return
	}
	var icc []byte
	for k := 1; k <= total; k++ {
		icc = append(icc, parts[k].data...)
		if len(icc) > maxICC {
			return
		}
	}
	m.setICC(icc)
}

// png：签名之后逐块读到 IEND，iCCP 只认 IDAT 之前的第一个，eXIf 认第一个。块的 CRC 要对。
func (m *metaReader) png() {
	pos := int64(8)
	seenIDAT := false
	for range maxMetaSegments {
		h, ok := m.read(pos, 8)
		if !ok {
			return
		}
		n := int64(binary.BigEndian.Uint32(h))
		typ := string(h[4:8])
		next := pos + 12 + n
		switch {
		case typ == "IEND":
			return
		case typ == "IDAT":
			seenIDAT = true
		case (typ == "iCCP" && !seenIDAT && m.meta.ICC == nil) || (typ == "eXIf" && m.meta.Exif == nil):
			body, ok := m.read(pos+4, n+8) // 类型、内容、CRC
			if !ok || crc32.ChecksumIEEE(body[:4+n]) != binary.BigEndian.Uint32(body[4+n:]) {
				break
			}
			data := body[4 : 4+n]
			if typ == "eXIf" {
				m.tiffBytes(data)
				break
			}
			// 名字（1–79 字节）、NUL、压缩方法 0、zlib 数据。
			k := bytes.IndexByte(data, 0)
			if k < 1 || k > 79 || k+2 > len(data) || data[k+1] != 0 {
				break
			}
			zr, err := zlib.NewReader(bytes.NewReader(data[k+2:]))
			if err != nil {
				break
			}
			icc, err := io.ReadAll(io.LimitReader(zr, maxICC+1))
			if err == nil && len(icc) <= maxICC {
				m.setICC(icc)
			}
		}
		if n > m.size || next > m.size {
			return
		}
		pos = next
	}
}

// webp：RIFF 里逐块读 ICCP、EXIF（EXIF 块前面多写了 `Exif\0\0` 的也认）。
func (m *metaReader) webp() {
	pos := int64(12)
	for range maxMetaSegments {
		h, ok := m.read(pos, 8)
		if !ok {
			return
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		typ := string(h[:4])
		if typ == "ICCP" || typ == "EXIF" {
			data, ok := m.read(pos+8, n)
			if !ok {
				return
			}
			if typ == "ICCP" {
				m.setICC(data)
			} else if m.meta.Exif == nil {
				m.tiffBytes(bytes.TrimPrefix(data, []byte("Exif\x00\x00")))
			}
		}
		pos += 8 + n + n&1
	}
}

// tiffBytes 读一段内存里的 TIFF 结构（PNG 的 eXIf、WebP 的 EXIF）。
func (m *metaReader) tiffBytes(b []byte) {
	sub := &metaReader{ra: bytes.NewReader(b), size: int64(len(b))}
	sub.tiff(0, int64(len(b)), false)
	if m.meta.Exif == nil {
		m.meta.Exif = sub.meta.Exif
	}
}

// tiffEntryRef 是 IFD 里的一个条目。
type tiffEntryRef struct {
	typ   uint16
	count uint32
	val   []byte // 4 字节的值或偏移
}

// tiff 读 [base, end) 里的 TIFF 结构（偏移相对 base）：第一个 IFD 的几个文字标签、Exif 子 IFD 的两个时间，withICC 时还有
// 34675（TIFF 文件；JPEG 里的 EXIF 不看）。
func (m *metaReader) tiff(base, end int64, withICC bool) {
	h, ok := m.read(base, 8)
	if !ok || end-base < 8 {
		return
	}
	var bo binary.ByteOrder
	switch string(h[:4]) {
	case "II*\x00":
		bo = binary.LittleEndian
	case "MM\x00*":
		bo = binary.BigEndian
	default:
		return
	}
	limit := end - base
	// at 读 IFD 里 off 处起的条目（off 相对 base）。
	at := func(off int64) map[uint16]tiffEntryRef {
		if off < 8 || off+2 > limit {
			return nil
		}
		b, ok := m.read(base+off, 2)
		if !ok {
			return nil
		}
		n := int64(bo.Uint16(b))
		if n > maxExifEntries || off+2+12*n > limit {
			return nil
		}
		raw, ok := m.read(base+off+2, 12*n)
		if !ok {
			return nil
		}
		out := map[uint16]tiffEntryRef{}
		for i := int64(0); i < n; i++ {
			e := raw[12*i : 12*i+12]
			tag := bo.Uint16(e)
			if _, dup := out[tag]; !dup {
				out[tag] = tiffEntryRef{bo.Uint16(e[2:]), bo.Uint32(e[4:]), e[8:12]}
			}
		}
		return out
	}
	// value 读一个条目的值（类型 typ 的每个元素 size 字节），最多 maxLen 字节。
	value := func(e tiffEntryRef, size, maxLen int64) ([]byte, bool) {
		n := int64(e.count) * size
		if e.count == 0 || n > maxLen {
			return nil, false
		}
		if n <= 4 {
			return bytes.Clone(e.val[:n]), true
		}
		off := int64(bo.Uint32(e.val))
		if off > limit || n > limit-off {
			return nil, false
		}
		return m.read(base+off, n)
	}
	text := func(ifd map[uint16]tiffEntryRef, tag uint16) {
		e, ok := ifd[tag]
		if !ok || e.typ != 2 {
			return
		}
		v, ok := value(e, 1, maxExifString)
		if !ok {
			return
		}
		if k := bytes.IndexByte(v, 0); k >= 0 {
			v = v[:k]
		}
		if len(bytes.TrimSpace(v)) == 0 {
			return
		}
		if m.meta.Exif == nil {
			m.meta.Exif = map[uint16][]byte{}
		}
		m.meta.Exif[tag] = v
	}
	ifd0 := at(int64(bo.Uint32(h[4:])))
	if ifd0 == nil {
		return
	}
	for _, tag := range exifIFD0Tags {
		text(ifd0, tag)
	}
	if e, ok := ifd0[tagExifIFD]; ok && (e.typ == 4 || e.typ == 13) && e.count == 1 {
		if sub := at(int64(bo.Uint32(e.val))); sub != nil {
			for _, tag := range exifSubTags {
				text(sub, tag)
			}
		}
	}
	if e, ok := ifd0[tagICC]; withICC && ok && (e.typ == 7 || e.typ == 1) {
		if v, ok := value(e, 1, maxICC); ok {
			m.setICC(v)
		}
	}
}

// exifTIFF 是要写的 EXIF（一段小端的 TIFF 结构：IFD0 的几项，有拍摄时间时加 Exif 子 IFD），JPEG 的 APP1、PNG 的 eXIf 用。
// 没有可写的项时为 nil。
func (m Meta) exifTIFF() []byte {
	ifd0, sub := m.exifEntries()
	if len(ifd0) == 0 && len(sub) == 0 {
		return nil
	}
	return append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0}, buildIFDs(ifd0, sub, 8)...)
}

// exifEntries 是 IFD0 的几项、Exif 子 IFD 的几项（有子 IFD 时加 ExifVersion 0230：子 IFD 必有的一项）。
func (m Meta) exifEntries() (ifd0, sub []tiffEntry) {
	ascii := func(tag uint16) (tiffEntry, bool) {
		v, ok := m.Exif[tag]
		if !ok {
			return tiffEntry{}, false
		}
		data := append(bytes.Clone(v), 0)
		return tiffEntry{tag, tiffASCII, uint32(len(data)), data}, true
	}
	for _, tag := range exifIFD0Tags {
		if e, ok := ascii(tag); ok {
			ifd0 = append(ifd0, e)
		}
	}
	for _, tag := range exifSubTags {
		if e, ok := ascii(tag); ok {
			sub = append(sub, e)
		}
	}
	if len(sub) > 0 {
		sub = append([]tiffEntry{{tagExifVersion, tiffUndefined, 4, []byte("0230")}}, sub...)
	}
	return ifd0, sub
}
