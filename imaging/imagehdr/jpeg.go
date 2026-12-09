package imagehdr

import "encoding/binary"

// maxJPEGMarkers：SOF 之前最多读多少个标记（FF 填充也算）。正常的 JPEG 在 SOF 之前只有十几个段。
const maxJPEGMarkers = 1024

// isSOF：C0–CF 里除去 C4（DHT）、C8（JPG）、CC（DAC）。
func isSOF(m byte) bool {
	return m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC
}

// readJPEG 从 SOI 起逐个读标记段的段头，读到第一个 SOF 就停（JFIF、EXIF 按规范在 SOF 之前）；3 个分量的另往后看到第一个
// SOS，判断存的是不是 RGB（[jpegRGBUntilSOS]，只影响估内存）。段的内容只读用得到的那几个字节，其余按段长跳过。
func readJPEG(s *source) (header, error) {
	be := binary.BigEndian
	pos := int64(2) // SOI 之后
	j := &jpegScan{s: s}
	for range maxJPEGMarkers {
		if pos+2 > s.size {
			return header{}, invalidf("没读到宽高（SOF）就到了文件末尾")
		}
		b, err := s.bytes(pos, 2)
		if err != nil {
			return header{}, err
		}
		if b[0] != 0xFF {
			return header{}, invalidf("第 %d 字节处应该是标记（FF），文件可能已损坏", pos)
		}
		marker := b[1]
		switch {
		case marker == 0xFF: // 标记前的 FF 填充
			pos++
			continue
		case marker == 0x00:
			return header{}, invalidf("第 %d 字节处应该是标记，却是 FF 00", pos)
		case marker == 0xD8:
			return header{}, invalidf("SOI 出现了两次")
		case marker == 0xD9:
			return header{}, invalidf("没读到 SOF 就到了 EOI")
		case marker == 0xDA:
			return header{}, invalidf("没读到 SOF 就开始了图像数据（SOS）")
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // 没有长度的标记：TEM、RST0–RST7
			pos += 2
			continue
		}
		lb, err := s.bytes(pos+2, 2)
		if err != nil {
			return header{}, err
		}
		length := int64(be.Uint16(lb))
		if length < 2 {
			return header{}, invalidf("标记段 FF %02X 的长度是 %d，不对", marker, length)
		}
		payload, plen := pos+4, length-2
		j.color.segment(s, marker, payload, plen)
		if isSOF(marker) {
			return j.sof(marker, payload, plen)
		}
		if err := j.app(marker, payload, plen); err != nil {
			return header{}, err
		}
		pos = payload + plen
	}
	return header{}, invalidf("SOF 之前的标记超过 %d 个", maxJPEGMarkers)
}

// jpegScan 是 readJPEG 在 SOF 之前从段里收集的信息。
type jpegScan struct {
	s        *source
	jfifSeen bool
	jfifDPI  int
	color    jpegColor
	exif     *exifInfo
}

// app 读 APP0（第一个 JFIF 的密度）和 APP1（第一个 EXIF），别的段不看。
func (j *jpegScan) app(marker byte, payload, plen int64) error {
	be := binary.BigEndian
	s := j.s
	switch {
	case marker == 0xE0 && !j.jfifSeen && plen >= 12:
		// "JFIF\0"、版本（2 字节）、单位、X 密度、Y 密度……
		p, err := s.bytes(payload, 12)
		if err != nil {
			return err
		}
		if string(p[:5]) == "JFIF\x00" {
			j.jfifSeen = true
			j.jfifDPI = jfifDensity(p[7], be.Uint16(p[8:10]))
		}
	case marker == 0xE1 && j.exif == nil && plen > 6:
		p, err := s.bytes(payload, 6)
		if err != nil {
			return err
		}
		if string(p) == "Exif\x00\x00" {
			// 段声明的长度超出文件末尾时只在文件范围内读。
			end := min(payload+plen, s.size)
			info, ok, err := readEXIF(s, payload+6, end)
			if err != nil {
				return err
			}
			if ok {
				j.exif = &info
			}
		}
	}
	return nil
}

// sof 从 SOF 段读宽高、位数、分量，合上之前收集的 DPI、方向。
func (j *jpegScan) sof(marker byte, payload, plen int64) (header, error) {
	be := binary.BigEndian
	s := j.s
	if plen < 6 {
		return header{}, invalidf("SOF 段只有 %d 字节，读不出宽高", plen)
	}
	p, err := s.bytes(payload, 6)
	if err != nil {
		return header{}, err
	}
	h := header{
		bits:      int(p[0]),
		height:    uint32(be.Uint16(p[1:3])),
		width:     uint32(be.Uint16(p[3:5])),
		dpi:       j.jfifDPI,
		sof:       marker,
		comps:     int(p[5]),
		subsample: 1,
	}
	if h.comps == 3 && plen >= 6+9 {
		c, err := s.bytes(payload+6, 9)
		if err != nil {
			return header{}, err
		}
		h.subsample = jpegSubsample(c)
		h.jpegRGB = jpegRGBUntilSOS(s, payload+plen, j.color, string([]byte{c[0], c[3], c[6]}) == "RGB")
	}
	// 分量数：1 灰度，3 YCbCr / RGB，4 CMYK / YCCK；其他少见的值颜色模式留空。
	if c := int(p[5]); c == 1 || c == 3 || c == 4 {
		h.channels = c
	}
	if j.exif != nil {
		h.orientation = j.exif.orientation
		if h.dpi == 0 {
			h.dpi = j.exif.dpi
		}
	}
	return h, nil
}

// jfifDensity：单位是英寸（1）或厘米（2）时换算成 DPI；单位是 0（只表示长宽比）或密度为 0 时未知。
func jfifDensity(units byte, density uint16) int {
	switch units {
	case 1:
		return roundDPI(float64(density))
	case 2:
		return roundDPI(float64(density) * cmPerInch)
	}
	return 0
}

// jpegSubsample 是 3 个分量的 SOF 里每个色度样本对应几个亮度样本（4:4:4 是 1，4:2:2、4:4:0 是 2，4:2:0 是 4）：c 是三个分量
// 各 3 字节（编号、横竖抽样因子、量化表）。Go 的解码器要求 Cb、Cr 一样、亮度的因子是色度的整数倍，不是这样（解不了）或因子是 0
// 的按 1 算（估内存时按最多的算）。
func jpegSubsample(c []byte) int {
	h0, v0 := int(c[1]>>4), int(c[1]&15)
	h1, v1 := int(c[4]>>4), int(c[4]&15)
	if h1 == 0 || v1 == 0 || c[7] != c[4] || h0%h1 != 0 || v0%v1 != 0 {
		return 1
	}
	return max(1, (h0/h1)*(v0/v1))
}

// jpegColor 是 Go 的解码器判断 3 个分量的 JPEG 存的是不是 RGB（它的 isRGB；是的话另转一份 RGBA）要看的段：最后一个不短于
// 5 字节的 APP0 是不是 JFIF，最后一个 Adobe 段（APP14，不短于 12 字节）的颜色变换是不是 0。unsure：有这样的段读不出来。
type jpegColor struct{ jfif, adobeRGB, unsure bool }

// segment 看一个标记段（marker，内容从 payload 起 plen 字节）。
func (c *jpegColor) segment(s *source, marker byte, payload, plen int64) {
	switch {
	case marker == 0xE0 && plen >= 5:
		p, err := s.bytes(payload, 5)
		if err != nil {
			c.unsure = true
			return
		}
		c.jfif = string(p) == "JFIF\x00"
	case marker == 0xEE && plen >= 12:
		// "Adobe"、版本、两个标志（各 2 字节）、颜色变换（0 是 RGB 或 CMYK，1 YCbCr，2 YCCK）。
		p, err := s.bytes(payload, 12)
		if err != nil {
			c.unsure = true
			return
		}
		if string(p[:5]) == "Adobe" {
			c.adobeRGB = p[11] == 0
		}
	}
}

// rgb：没有 JFIF，并且 Adobe 段的颜色变换是 0 或分量编号是 R、G、B（ids）；有段读不出来的按是。
func (c jpegColor) rgb(ids bool) bool { return c.unsure || (!c.jfif && (c.adobeRGB || ids)) }

// jpegRGBUntilSOS 判断 3 个分量的 JPEG 存的是不是 RGB（[jpegColor]）：APP0、Adobe 段也可以在 SOF 之后（Go 的解码器读到
// 最后），所以从 SOF 之后（pos）接着读段头到第一个 SOS；c 是 SOF 之前读到的，ids：分量编号是 R、G、B。读不下去（段坏了、没有
// SOS）按是 RGB 算（估内存按多的算；这样的图本来也解不了）。第一个 SOS 之后（几个扫描之间、扫描数据之后）的段不看：要找得
// 读完整个文件，正常的文件不会把这些段放在那里。
func jpegRGBUntilSOS(s *source, pos int64, c jpegColor, ids bool) bool {
	for range maxJPEGMarkers {
		b, err := s.bytes(pos, 4)
		if err != nil || b[0] != 0xFF {
			return true
		}
		switch m := b[1]; {
		case m == 0xFF: // 标记前的 FF 填充
			pos++
			continue
		case m == 0xDA:
			return c.rgb(ids)
		case m == 0x01 || (m >= 0xD0 && m <= 0xD7):
			pos += 2
			continue
		case m == 0x00 || m == 0xD8 || m == 0xD9:
			return true
		}
		plen := int64(binary.BigEndian.Uint16(b[2:])) - 2
		if plen < 0 {
			return true
		}
		c.segment(s, b[1], pos+4, plen)
		pos += 4 + plen
	}
	return true
}
