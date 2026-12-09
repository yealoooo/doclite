package bundle

import (
	"io"
)

// JPEG 原样嵌入：整个文件作为 DCTDecode 的流（PDF 阅读器自己解）。只支持基线、扩展（8 位）、渐进的哈夫曼编码，
// 1、3、4 个分量；无损、分层、算术编码、12 位是 KindUnsupported（PDF 的 DCTDecode 不支持，Go 也解不了）。
//
// 读到第一个 SOS 为止：SOF 的宽高、精度、分量数；APP0 JFIF 的横纵密度；APP1 EXIF 的 XResolution、YResolution；
// APP14 Adobe（CMYK 带它时 PDF 要反相）。方向由 imagehdr 读（和上传时一致）。

const maxJPEGMarkers = 4096

// jpegHeader 是读到 SOS 之前从各标记段收集的信息。
type jpegHeader struct {
	sofSeen      bool
	comps        int
	adobe        bool
	jfifOK       bool
	jfifX, jfifY float64
	exifX, exifY float64
	exifSeen     bool
}

func analyzeJPEG(ra io.ReaderAt, size int64) (*pagePlan, error) {
	plan := &pagePlan{}
	var (
		h          jpegHeader
		pos        = int64(2)
		markerHead [4]byte
	)
	for range maxJPEGMarkers {
		if err := readFull(ra, markerHead[:2], pos); err != nil {
			return nil, corruptf("JPEG 没读到图像数据（SOS）就到了文件末尾")
		}
		if markerHead[0] != 0xFF {
			return nil, corruptf("JPEG 第 %d 字节处应该是标记", pos)
		}
		m := markerHead[1]
		switch {
		case m == 0xFF:
			pos++
			continue
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7):
			pos += 2
			continue
		case m == 0xD8 || m == 0xD9 || m == 0x00:
			return nil, corruptf("JPEG 在图像数据之前出现了标记 FF %02X", m)
		}
		if err := readFull(ra, markerHead[2:4], pos+2); err != nil {
			return nil, err
		}
		length := int64(be16(markerHead[2:4]))
		if length < 2 {
			return nil, corruptf("JPEG 标记段 FF %02X 的长度不对", m)
		}
		payload, plen := pos+4, length-2
		if m == 0xDA { // SOS
			if !h.sofSeen {
				return nil, corruptf("JPEG 没有 SOF 就开始了图像数据")
			}
			return h.finish(plan, size), nil
		}
		if err := h.readSegment(ra, plan, m, payload, plen, size); err != nil {
			return nil, err
		}
		pos = payload + plen
	}
	return nil, corruptf("JPEG 图像数据之前的标记超过 %d 个", maxJPEGMarkers)
}

// readSegment 读 SOS 之前的一个标记段 m（内容在 [payload, payload+plen)）：JFIF、EXIF、Adobe、SOF，别的跳过。
func (h *jpegHeader) readSegment(ra io.ReaderAt, plan *pagePlan, m byte, payload, plen, size int64) error {
	switch {
	case m == 0xE0 && plen >= 12 && !h.jfifOK:
		b := make([]byte, 12)
		if err := readFull(ra, b, payload); err != nil {
			return err
		}
		if string(b[:5]) == "JFIF\x00" {
			h.jfifX, h.jfifY, h.jfifOK = jfifDensity(b[7], be16(b[8:10]), be16(b[10:12]))
		}
	case m == 0xE1 && plen > 14 && !h.exifSeen:
		b := make([]byte, 6)
		if err := readFull(ra, b, payload); err != nil {
			return err
		}
		if string(b) == "Exif\x00\x00" {
			h.exifSeen = true
			h.exifX, h.exifY = exifDPI(ra, payload+6, min(payload+plen, size))
		}
	case m == 0xEE && plen >= 12:
		b := make([]byte, 5)
		if err := readFull(ra, b, payload); err != nil {
			return err
		}
		if string(b) == "Adobe" {
			h.adobe = true
		}
	case isSOF(m):
		return h.readSOF(ra, plan, m, payload, plen)
	}
	return nil
}

// readSOF 读 SOF 段：只认基线、扩展、渐进（SOF0–2）的 8 位、1、3、4 个分量，宽高写进 plan。
func (h *jpegHeader) readSOF(ra io.ReaderAt, plan *pagePlan, m byte, payload, plen int64) error {
	if h.sofSeen {
		return corruptf("JPEG 有两个 SOF")
	}
	if m != 0xC0 && m != 0xC1 && m != 0xC2 {
		return unsupportedf("不支持这种 JPEG 编码（SOF%d：无损、分层或算术编码）", m-0xC0)
	}
	b := make([]byte, 6)
	if plen < 6 {
		return corruptf("JPEG 的 SOF 段太短")
	}
	if err := readFull(ra, b, payload); err != nil {
		return err
	}
	if b[0] != 8 {
		return unsupportedf("不支持 %d 位的 JPEG", b[0])
	}
	plan.height, plan.width, h.comps = int(be16(b[1:3])), int(be16(b[3:5])), int(b[5])
	if h.comps != 1 && h.comps != 3 && h.comps != 4 {
		return unsupportedf("不支持 %d 个分量的 JPEG", h.comps)
	}
	h.sofSeen = true
	return nil
}

func isSOF(m byte) bool { return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC }

// finish 按收集到的信息定 DPI，整个文件作为一张 DCTDecode 的图。
func (h *jpegHeader) finish(plan *pagePlan, size int64) *pagePlan {
	// DPI：JFIF 写了（单位是英寸或厘米、密度不为 0）就用 JFIF，否则用 EXIF（和 imagehdr 一样的先后）。
	if h.jfifOK {
		plan.dpiX, plan.dpiY = h.jfifX, h.jfifY
	} else {
		plan.dpiX, plan.dpiY = h.exifX, h.exifY
	}
	img := imageObj{
		width:  plan.width,
		height: plan.height,
		bpc:    8,
		filter: "DCTDecode",
		ranges: []byteRange{{off: 0, n: size}},
	}
	switch h.comps {
	case 1:
		img.cs = csGray
	case 3:
		img.cs = csRGB
	case 4:
		img.cs = csCMYK
		if h.adobe {
			// Photoshop 写的 CMYK JPEG（带 Adobe APP14）存的是反相的值。
			img.decode = "1 0 1 0 1 0 1 0"
		}
	}
	plan.images = []imageObj{img}
	return plan
}

// jfifDensity：单位是英寸（1）或厘米（2）、X 密度不为 0 时有效。
func jfifDensity(units byte, x, y uint16) (dx, dy float64, ok bool) {
	var f float64
	switch units {
	case 1:
		f = 1
	case 2:
		f = 2.54
	default:
		return 0, 0, false
	}
	if x == 0 {
		return 0, 0, false
	}
	return float64(x) * f, float64(y) * f, true
}

// exifDPI 读 EXIF（[base, end) 是一段 TIFF 结构）IFD0 的 XResolution、YResolution。读不出来当作没写。
func exifDPI(ra io.ReaderAt, base, end int64) (x, y float64) {
	t, err := openTIFF(ra, base, end)
	if err != nil {
		return 0, 0
	}
	d, err := t.readIFD()
	if err != nil {
		return 0, 0
	}
	return t.resolution(d)
}
