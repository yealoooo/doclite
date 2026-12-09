package imgdecode

// 保留 ICC 和 EXIF（requirements 5.12"输出格式"）：从原图的字节里读 ICC 颜色配置文件和 EXIF 里的设备、时间几项，
// 写进结果（写法见 imgencode）。
//
//   - 读：JPEG 的 APP2 `ICC_PROFILE`（可以分段，按序号拼起来，缺段、序号不对就不要）和第一个 APP1 `Exif`；PNG 的 iCCP
//     （zlib）和 eXIf；TIFF 第一个 IFD 的 34675（ICC）和几个文字标签、Exif 子 IFD 里的两个时间；WebP 的 ICCP、EXIF 块。
//     BMP、GIF 不读。
//   - 只取 Make、Model、DateTime、DateTimeOriginal、DateTimeDigitized、Artist、Copyright、ImageDescription（ASCII，到第一个
//     NUL 为止，全是空白的不要，超过 maxExifString 的不要）；方向、缩略图、GPS、厂商私有的和其余的都不带。
//   - ICC 要像个配置文件（≥ 132 字节、头里的长度不超过实际、`acsp`、设备类是 mntr / scnr / prtr / spac），颜色空间记下来
//     （RGB 或 GRAY，其余不要），写的时候只在和结果的颜色一样时写（彩色开了灰度、黑白的结果、CMYK 的原图都不写）。
//   - 文件里的偏移、长度、个数都不可信：读之前查范围，个数、大小有上限；读不出、写法不认识的就当没有，不报错。TIFF 结构
//     （TIFF 文件，JPEG、PNG、WebP 里的 EXIF）用 imgdecode 的 IFD 读取（[readTIFFAt]，和解码同一套防坏数据的检查）。

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/tifftag"
)

const (
	// maxICC：ICC 配置文件最大 8 MiB（常见的几百 KB 以内）。
	maxICC = 8 << 20
	// maxExifString：一项文字最长 4 KiB（几项加起来也放得进 JPEG 的一个 APP1 段）。
	maxExifString = 4096
	// maxMetaSegments：JPEG 的段、PNG 和 WebP 的块最多看这么多个。
	maxMetaSegments = 1 << 16
)

// Meta 是从原图读出、要带到结果里的东西。
type Meta struct {
	// ICC 是 ICC 配置文件（原样）；ICCSpace 是它的颜色空间：'RGB ' 或 'GRAY'。没有时都为空。
	ICC      []byte
	ICCSpace string
	// Exif 是带的几项文字（不含结尾的 NUL），键是标签号（IFD0 的和 Exif 子 IFD 的两个时间）。
	Exif map[uint16][]byte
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
		m.tiff(ra, 0, size, true)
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
				m.tiff(m.ra, payload+6, min(payload+plen, m.size)-payload-6, false)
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
				m.tiff(bytes.NewReader(data), 0, n, false)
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
				data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
				m.tiff(bytes.NewReader(data), 0, int64(len(data)), false)
			}
		}
		pos += 8 + n + n&1
	}
}

// tiff 读 ra 里从 base 起、长 size 字节的 TIFF 结构：第一个 IFD 的几个文字标签、Exif 子 IFD 的两个时间，withICC 时还有
// 34675 的 ICC（TIFF 文件；JPEG 里的 EXIF 不看）。读不出的部分当没有。
func (m *metaReader) tiff(ra io.ReaderAt, base, size int64, withICC bool) {
	ifd0, err := readTIFFAt(ra, base, size)
	if err != nil {
		return
	}
	m.exifText(ifd0, tifftag.ExifIFD0Tags)
	if sub, err := ifd0.subDir(tifftag.ExifIFD); err == nil && sub != nil {
		m.exifText(sub, tifftag.ExifSubTags)
	}
	if withICC {
		if icc, err := ifd0.bytes(tifftag.ICC, maxICC, false); err == nil && icc != nil {
			m.setICC(icc)
		}
	}
}

// exifText 记下 d 里 tags 这几项文字：ASCII，到第一个 NUL 为止；全是空白、超过 maxExifString 的不要。
func (m *metaReader) exifText(d *ifd, tags []uint16) {
	for _, tag := range tags {
		v, err := d.bytes(tag, maxExifString, true)
		if err != nil || v == nil {
			continue
		}
		if k := bytes.IndexByte(v, 0); k >= 0 {
			v = v[:k]
		}
		if len(bytes.TrimSpace(v)) == 0 {
			continue
		}
		if m.meta.Exif == nil {
			m.meta.Exif = map[uint16][]byte{}
		}
		m.meta.Exif[tag] = v
	}
}
