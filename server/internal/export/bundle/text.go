package bundle

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
)

// 双层 PDF 的文字层（requirements 5.11"双层 PDF"，docs/design-models-ocr.md 6.7）：每页图上叠一层看不见的文字（render mode 3），
// 能选中、复制、在阅读器里搜，位置和图上的字对齐。识别不在这个包里：调用方（导出任务）用 Options.Text 给每页认出的行。
//
//   - 每行按它的四个角定位：Tm 转到行的方向（原点在行的左下角往上 0.2 个行高的基线上，沿阅读方向），字号 = 行高，Tz 把整行拉到字占的宽度（字的边界
//     Bounds 的第一个到最后一个，不含检测框四周放宽的部分）；
//   - 字体是自己生成的只有一个空字形的 TrueType（GlyphLessFont，同 OCRmyPDF、Tesseract 的做法），Type0、Identity-H，CIDToGIDMap
//     全指向这个空字形；CID 就是字的 Unicode（基本平面的），基本平面以外的字（扩展 B 起的生僻字）和私用区的字按出现的先后分到
//     私用区 U+E000 起的 CID 上；
//   - ToUnicode 只列这个 PDF 里用到的字（bfchar，每段最多 100 个；**不能写一大段跨高字节的 bfrange**：macOS 预览会一个字都读不出，
//     设计 6.7 的坑）；
//   - 字体、ToUnicode 每个 PDF 写一份（最后写），文字层的内容流 Flate 压缩，和图的内容流分开（没有文字的页和普通 PDF 一样）。

// TextStatus 是一页的文字层（清单.csv 的"文字层"一列）。
type TextStatus string

const (
	TextOK     TextStatus = "text"   // 有字：带文字层
	TextEmpty  TextStatus = "empty"  // 没字：不带
	TextFailed TextStatus = "failed" // 识别失败：不带
)

// TextLabels 是清单.csv 里"文字层"的叫法。
var TextLabels = map[TextStatus]string{TextOK: "有", TextEmpty: "没字", TextFailed: "识别失败"}

// PageText 是一页认出的字。
type PageText struct {
	Status TextStatus
	// Width、Height 是坐标系：存着的图按 EXIF 转正后的全尺寸像素（就是 PDF 里这一页铺满的那张图）。
	Width, Height int
	// Lines 按阅读顺序。
	Lines []TextLine
}

// TextLine 是一行字。
type TextLine struct {
	// Quad 是四个角，沿阅读方向的左上、右上、右下、左下（像素，y 朝下）。
	Quad [4][2]float64
	Text string
	// Bounds 是每个字沿 Quad[0]→Quad[1] 的边界（千分位，字数 + 1 个）；不对时按整行算。
	Bounds []int
}

// TextLayers 给双层 PDF 每页认出的字（导出任务实现：没认过的先识别）。
type TextLayers interface {
	// Text 等这一页的结果。返回的错误算读原图失败（可以重试）；识别失败、没字不是错误（Status 说明）。
	Text(ctx context.Context, p Page) (PageText, error)
}

// fontName 是文字层字体的名字。
const fontName = "GlyphLessFont"

// fontDescent 是字体基线以下的部分（em；上 0.8、下 0.2，加起来 1 em = 行高）。下沿是 0 时 macOS（CoreGraphics）认不出字体的度量、
// 一个字都读不出（实测），所以不能是"上 1、下 0"。
const fontDescent = 0.2

// textFont 是一个 PDF 里文字层的字体：Type0 的对象编号（第一页有字时分配，最后写）和用到的字。
type textFont struct {
	obj  int
	used map[uint16]rune // CID → 字
	pua  map[rune]uint16 // 基本平面以外、私用区的字 → 分到的 CID
	next uint16          // 下一个能分的私用区 CID
}

const (
	puaFirst = 0xE000
	puaLast  = 0xF8FF
)

func newTextFont(obj int) *textFont {
	return &textFont{obj: obj, used: map[uint16]rune{}, pua: map[rune]uint16{}, next: puaFirst}
}

// cid 是字 r 的 CID（记下用到了）。控制字符当空格；私用区分完了的写成 U+FFFD。
func (f *textFont) cid(r rune) uint16 {
	switch {
	case r < 0x20:
		r = ' '
	case r >= 0xD800 && r <= 0xDFFF:
		r = 0xFFFD
	}
	if r < 0x10000 && (r < puaFirst || r > puaLast) {
		f.used[uint16(r)] = r
		return uint16(r)
	}
	if c, ok := f.pua[r]; ok {
		return c
	}
	if f.next > puaLast || r > 0x10FFFF {
		f.used[0xFFFD] = 0xFFFD
		return 0xFFFD
	}
	c := f.next
	f.next++
	f.pua[r], f.used[c] = c, r
	return c
}

type point = [2]float64

// textContent 是一页文字层的内容流（没压缩；没有能写的行时为 nil）：page 是这一页的大小（磅），坐标按 pt 的坐标系等比换到页面上
// （横纵各自换，DPI 不一样的也对）。
func textContent(pt *PageText, pageW, pageH float64, f *textFont) []byte {
	if pt == nil || pt.Status != TextOK || pt.Width <= 0 || pt.Height <= 0 {
		return nil
	}
	sx, sy := pageW/float64(pt.Width), pageH/float64(pt.Height)
	var b bytes.Buffer
	for _, l := range pt.Lines {
		runes := []rune(l.Text)
		if strings.TrimSpace(l.Text) == "" {
			continue
		}
		var p [4]point
		for i, q := range l.Quad {
			p[i] = point{q[0] * sx, pageH - q[1]*sy}
		}
		// 沿阅读方向：上下两条边的平均；行高：左右两条边的平均。
		u := point{(p[1][0] - p[0][0] + p[2][0] - p[3][0]) / 2, (p[1][1] - p[0][1] + p[2][1] - p[3][1]) / 2}
		length := math.Hypot(u[0], u[1])
		height := (math.Hypot(p[0][0]-p[3][0], p[0][1]-p[3][1]) + math.Hypot(p[1][0]-p[2][0], p[1][1]-p[2][1])) / 2
		if length < 0.01 || height < 0.01 {
			continue
		}
		cos, sin := u[0]/length, u[1]/length
		b0, b1 := 0.0, 1000.0
		if n := len(l.Bounds); n == len(runes)+1 && l.Bounds[0] >= 0 && l.Bounds[n-1] <= 1000 && l.Bounds[0] < l.Bounds[n-1] {
			b0, b1 = float64(l.Bounds[0]), float64(l.Bounds[n-1])
		}
		// 基线在行的下边往上 fontDescent 个行高（字体上 0.8 em、下 0.2 em，选中的框正好是行框）。
		x := p[3][0] + cos*length*b0/1000 - sin*fontDescent*height
		y := p[3][1] + sin*length*b0/1000 + cos*fontDescent*height
		width := length * (b1 - b0) / 1000
		scale := 100 * width / (float64(len(runes)) * height) // 字宽是 1 em（DW 1000）
		if b.Len() == 0 {
			b.WriteString("BT\n3 Tr\n")
		}
		fmt.Fprintf(&b, "/F0 %s Tf %s Tz %s %s %s %s %s %s Tm <", num(height), num(scale), num(cos), num(sin), num(-sin), num(cos),
			num(x), num(y))
		for _, r := range runes {
			fmt.Fprintf(&b, "%04X", f.cid(r))
		}
		b.WriteString("> Tj\n")
	}
	if b.Len() == 0 {
		return nil
	}
	b.WriteString("ET\n")
	return b.Bytes()
}

// flate 用 zlib 压缩。
func flate(data []byte) []byte {
	var b bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&b, zlib.BestCompression)
	zw.Write(data)
	zw.Close()
	return b.Bytes()
}

// writeStream 写一个流对象：dict 是字典里 /Length 之前的部分（可以为空），数据已经压缩好时 dict 里写 /Filter。
func (p *pdfWriter) writeStream(n int, dict string, data []byte) error {
	if err := p.startObj(n); err != nil {
		return err
	}
	if err := p.printf("<< %s /Length %d >>\nstream\n", dict, len(data)); err != nil {
		return err
	}
	if err := p.write(data); err != nil {
		return err
	}
	return p.write([]byte("\nendstream\nendobj\n"))
}

// writeFont 写文字层的字体（Type0 → CIDFontType2 → 字体描述、字体文件、CIDToGIDMap，ToUnicode）。
func (p *pdfWriter) writeFont(f *textFont) error {
	cidFont, desc, file, gidMap, toUni := p.alloc(), p.alloc(), p.alloc(), p.alloc(), p.alloc()
	if err := p.writeObj(f.obj, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H "+
		"/DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", fontName, cidFont, toUni)); err != nil {
		return err
	}
	if err := p.writeObj(cidFont, fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s "+
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 1000 "+
		"/CIDToGIDMap %d 0 R >>", fontName, desc, gidMap)); err != nil {
		return err
	}
	if err := p.writeObj(desc, fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 5 /FontBBox [0 -200 1000 800] "+
		"/ItalicAngle 0 /Ascent 800 /Descent -200 /CapHeight 800 /StemV 80 /FontFile2 %d 0 R >>", fontName, file)); err != nil {
		return err
	}
	ttf := glyphlessTTF()
	if err := p.writeStream(file, fmt.Sprintf("/Length1 %d", len(ttf)), ttf); err != nil {
		return err
	}
	if err := p.writeStream(gidMap, "/Filter /FlateDecode", cidToGIDMap()); err != nil {
		return err
	}
	return p.writeStream(toUni, "/Filter /FlateDecode", flate(toUnicode(f.used)))
}

// cidToGIDMap 是压缩好的 CIDToGIDMap：65536 个 CID 都指向字形 1（空字形）。
var cidToGIDMap = sync.OnceValue(func() []byte {
	m := make([]byte, 2*65536)
	for i := 1; i < len(m); i += 2 {
		m[i] = 1
	}
	return flate(m)
})

// toUnicode 是 ToUnicode CMap：只列用到的字（bfchar，按 CID 排，每段最多 100 个）。
func toUnicode(used map[uint16]rune) []byte {
	var b bytes.Buffer
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	cids := make([]uint16, 0, len(used))
	for c := range used {
		cids = append(cids, c)
	}
	slices.Sort(cids)
	for len(cids) > 0 {
		n := min(len(cids), 100)
		fmt.Fprintf(&b, "%d beginbfchar\n", n)
		for _, c := range cids[:n] {
			fmt.Fprintf(&b, "<%04X> <", c)
			for _, u := range utf16.Encode([]rune{used[c]}) {
				fmt.Fprintf(&b, "%04X", u)
			}
			b.WriteString(">\n")
		}
		b.WriteString("endbfchar\n")
		cids = cids[n:]
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return b.Bytes()
}

// glyphlessTTF 是只有两个空字形（.notdef 和字形 1，都宽 1000、没有轮廓）的 TrueType 字体，每 em 1000 单位、上 800 下 200
// （[fontDescent]）。
var glyphlessTTF = sync.OnceValue(func() []byte {
	be := binary.BigEndian
	u16 := func(vs ...int) []byte {
		out := make([]byte, 0, 2*len(vs))
		for _, v := range vs {
			out = be.AppendUint16(out, uint16(v))
		}
		return out
	}
	u32 := func(v uint32) []byte { return be.AppendUint32(nil, v) }
	cat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

	head := cat(u32(0x00010000), u32(0x00010000), u32(0), u32(0x5F0F3CF5),
		u16(3, 1000), make([]byte, 16), // flags、unitsPerEm、created、modified
		u16(0, 0xFF38, 1000, 800, 0, 8, 2, 0, 0)) // xMin、yMin、xMax、yMax、macStyle、lowestRecPPEM、fontDirectionHint、indexToLocFormat、glyphDataFormat
	hhea := cat(u32(0x00010000), u16(800, 0xFF38, 0, 1000, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 2))
	maxp := cat(u32(0x00010000), u16(2, 0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0))
	hmtx := u16(1000, 0, 1000, 0)
	loca := u16(0, 0, 0)
	cmap := cat(u16(0, 1, 3, 1), u32(12), // 一个子表：Windows Unicode BMP，格式 4，只有结尾的 0xFFFF 一段
		u16(4, 24, 0, 2, 2, 0, 0, 0xFFFF, 0, 0xFFFF, 1, 0))
	ps := utf16.Encode([]rune(fontName))
	name := cat(u16(0, 2, 6+2*12), // 两条 PostScript 名字（nameID 6）：Mac Roman、Windows Unicode
		u16(1, 0, 0, 6, len(fontName), 0), u16(3, 1, 0x409, 6, 2*len(ps), len(fontName)), []byte(fontName), u16(func() []int {
			out := make([]int, len(ps))
			for i, c := range ps {
				out[i] = int(c)
			}
			return out
		}()...))
	post := cat(u32(0x00030000), u32(0), u16(0xFF9C, 50), u32(0), make([]byte, 16)) // 3.0 版、下划线、不是等宽
	os2 := cat(u16(4, 1000, 400, 5, 0, 650, 600, 0, 75, 650, 600, 0, 350, 50, 300, 0), make([]byte, 10+16), []byte("    "),
		u16(0x40, 0x20, 0xFFFF, 800, 0xFF38, 0, 800, 200), u32(1), u32(0), u16(500, 800, 0, 0x20, 1)) // 版本 4：度量同 hhea

	tables := []struct {
		tag  string
		data []byte
	}{{"OS/2", os2}, {"cmap", cmap}, {"glyf", nil}, {"head", head}, {"hhea", hhea}, {"hmtx", hmtx}, {"loca", loca}, {"maxp", maxp},
		{"name", name}, {"post", post}}
	checksum := func(b []byte) uint32 {
		var s uint32
		for i := 0; i < len(b); i += 4 {
			var w [4]byte
			copy(w[:], b[i:])
			s += be.Uint32(w[:])
		}
		return s
	}
	n := len(tables)
	out := cat(u32(0x00010000), u16(n, 128, 3, n*16-128)) // 10 个表：searchRange 128、entrySelector 3
	off := len(out) + 16*n
	var body []byte
	headAt := 0
	for _, t := range tables {
		out = append(out, t.tag...)
		out = be.AppendUint32(out, checksum(t.data))
		out = be.AppendUint32(out, uint32(off+len(body)))
		out = be.AppendUint32(out, uint32(len(t.data)))
		if t.tag == "head" {
			headAt = off + len(body)
		}
		body = append(body, t.data...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out = append(out, body...)
	be.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out
})

// addText 写这一页文字层的内容流（有能写的行时），返回 Page 的 /Contents（图的内容流 imageContent，有文字时是两个流的数组）和
// /Resources 里另加的 /Font。
func (p *pdfWriter) addText(text *PageText, pageW, pageH float64, imageContent int) (contents, fonts string, err error) {
	contents = fmt.Sprintf("%d 0 R", imageContent)
	if text == nil {
		return contents, "", nil
	}
	if p.font == nil {
		p.font = newTextFont(0)
	}
	data := textContent(text, pageW, pageH, p.font)
	if data == nil {
		return contents, "", nil
	}
	if p.font.obj == 0 {
		p.font.obj = p.alloc()
	}
	n := p.alloc()
	if err := p.writeStream(n, "/Filter /FlateDecode", flate(data)); err != nil {
		return "", "", err
	}
	return fmt.Sprintf("[%d 0 R %d 0 R]", imageContent, n), fmt.Sprintf(" /Font << /F0 %d 0 R >>", p.font.obj), nil
}
