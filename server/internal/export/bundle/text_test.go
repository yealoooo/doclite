package bundle

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"testing"
)

func inflate(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// 每行按四个角换到页面上（像素 → 磅，y 翻过来）：原点在行的左下角、按字的边界去掉检测框两头放宽的部分，字号是行高，Tz 拉到字占的宽度；
// 竖排的行（沿阅读方向朝下）转 −90°；空的行、不是"有字"的页不写。
func TestTextContentPlacesLines(t *testing.T) {
	f := newTextFont(9)
	horizontal := &PageText{Status: TextOK, Width: 1000, Height: 2000, Lines: []TextLine{
		{Quad: [4][2]float64{{100, 200}, {500, 200}, {500, 240}, {100, 240}}, Text: "档案ab", Bounds: []int{100, 300, 500, 700, 900}},
		{Quad: [4][2]float64{{100, 300}, {500, 300}, {500, 340}, {100, 340}}, Text: "  "},
	}}
	got := string(textContent(horizontal, 500, 1000, f))
	want := "BT\n3 Tr\n/F0 20 Tf 200 Tz 1 0 0 1 70 884 Tm <6863684800610062> Tj\nET\n"
	if got != want {
		t.Fatalf("横排：\n%q\n期望\n%q", got, want)
	}

	vertical := &PageText{Status: TextOK, Width: 1000, Height: 1000, Lines: []TextLine{
		{Quad: [4][2]float64{{100, 100}, {100, 500}, {60, 500}, {60, 100}}, Text: "竖排", Bounds: []int{0}}, // 边界不对：按整行
	}}
	got = string(textContent(vertical, 1000, 1000, f))
	if !strings.Contains(got, "/F0 40 Tf 500 Tz 0 -1 1 0 68 900 Tm <7AD66392> Tj") {
		t.Fatalf("竖排：%q", got)
	}

	for _, pt := range []*PageText{nil, {Status: TextEmpty, Width: 10, Height: 10}, {Status: TextFailed},
		{Status: TextOK, Width: 10, Height: 10, Lines: []TextLine{{Text: "零面积"}}}} {
		if b := textContent(pt, 100, 100, f); b != nil {
			t.Errorf("%+v 不该有文字层：%q", pt, b)
		}
	}
}

// ToUnicode 只列用到的字，每段最多 100 个，不写 bfrange（macOS 预览读不出跨高字节的大段）；基本平面以外的字和私用区的字分到私用区的
// CID，映射回原来的字（代理对）。
func TestToUnicodeSegments(t *testing.T) {
	f := newTextFont(1)
	for r := rune(0x4E00); r < 0x4E00+150; r++ {
		if c := f.cid(r); c != uint16(r) {
			t.Fatalf("基本平面的字 %U 的 CID 是 %04X", r, c)
		}
	}
	if c := f.cid(0x20000); c != 0xE000 {
		t.Fatalf("扩展 B 的字的 CID 是 %04X", c)
	}
	if c, again := f.cid(0xE000), f.cid(0x20000); c != 0xE001 || again != 0xE000 {
		t.Fatalf("私用区的字 %04X，再用一次扩展 B %04X", c, again)
	}
	cmap := string(toUnicode(f.used))
	if strings.Count(cmap, "100 beginbfchar") != 1 || strings.Count(cmap, "52 beginbfchar") != 1 || strings.Contains(cmap, "bfrange") {
		t.Fatalf("分段不对：%s", cmap)
	}
	for _, want := range []string{"<4E00> <4E00>", "<E000> <D840DC00>", "<E001> <E000>"} {
		if !strings.Contains(cmap, want) {
			t.Errorf("没有 %s", want)
		}
	}
}

// 空字形的字体：表目录对、整个文件的校验和是 0xB1B0AFBA（head 的 checkSumAdjustment 算对了），有两个字形。
func TestGlyphlessTTF(t *testing.T) {
	ttf := glyphlessTTF()
	be := binary.BigEndian
	n := int(be.Uint16(ttf[4:]))
	tables := map[string][]byte{}
	for i := range n {
		e := ttf[12+16*i:]
		off, size := be.Uint32(e[8:]), be.Uint32(e[12:])
		tables[string(e[:4])] = ttf[off : off+size]
	}
	var sum uint32
	for i := 0; i < len(ttf); i += 4 {
		sum += be.Uint32(ttf[i:])
	}
	if n != 10 || len(ttf)%4 != 0 || sum != 0xB1B0AFBA || be.Uint16(tables["maxp"][4:]) != 2 || be.Uint16(tables["head"][18:]) != 1000 {
		t.Fatalf("%d 个表，%d 字节，校验和 %08X", n, len(ttf), sum)
	}
}

// fakeText 是假的识别结果：按页号给。
type fakeText map[int]PageText

func (f fakeText) Text(_ context.Context, p Page) (PageText, error) {
	if pt, ok := f[p.PageNo]; ok {
		return pt, nil
	}
	return PageText{}, errors.New("数据库断了")
}

// 双层 PDF：有字的页另带一个文字层的内容流和字体（Type0、Identity-H、ToUnicode、嵌入的空字形字体），没字、识别失败的页和普通 PDF 一样；
// 清单.csv 多一列"文字层"。取识别结果失败算读原图失败（可以重试）；没给文字层是调用方的错。
func TestPDFOCRBundle(t *testing.T) {
	src := newMemSource()
	item := testItem("A-2025-0001", src.addSample(t, 1, "jpeg-gray.jpg"), src.addSample(t, 2, "tiff-g4-1bit.tif"),
		src.addSample(t, 3, "png-alpha.png"))
	line := TextLine{Quad: [4][2]float64{{10, 10}, {90, 10}, {90, 20}, {10, 20}}, Text: "档案"}
	text := fakeText{1: {Status: TextOK, Width: 100, Height: 100, Lines: []TextLine{line}}, 2: {Status: TextEmpty}, 3: {Status: TextFailed}}
	job := &Job{Format: FormatPDFOCR, Items: []Item{item}}
	z, err := generate(t, job, src, Options{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	d := parsePDF(t, zipFile(t, z, "A-2025-0001.pdf"))
	pages := d.pages()
	if len(pages) != 3 || !strings.Contains(string(pages[0].text), "3 Tr") || pages[1].text != nil || pages[2].text != nil {
		t.Fatalf("文字层：%q %q %q", pages[0].text, pages[1].text, pages[2].text)
	}
	font := d.dict(pages[0].fonts["F0"])
	desc := d.dict(d.dict(font["DescendantFonts"].([]any)[0])["FontDescriptor"])
	file := d.resolve(desc["FontFile2"]).(*pdfStream)
	cmap := inflate(t, d.resolve(font["ToUnicode"]).(*pdfStream).data)
	if font["Encoding"] != pdfName("Identity-H") || int(file.dict["Length1"].(float64)) != len(glyphlessTTF()) ||
		!bytes.Contains(cmap, []byte("<6863> <6863>")) {
		t.Fatalf("字体：%v %v\n%s", font, file.dict, cmap)
	}
	rows, err := csv.NewReader(bytes.NewReader(zipFile(t, z, "清单.csv")[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0][9] != "文字层" || rows[1][9] != "有" || rows[2][9] != "没字" || rows[3][9] != "识别失败" || rows[1][2] != "A-2025-0001.pdf" {
		t.Fatalf("清单：%q", rows)
	}

	delete(text, 2)
	_, err = generate(t, job, src, Options{Text: text})
	var be *Error
	if !errors.As(err, &be) || be.Kind != KindSource || be.PageNo != 2 {
		t.Fatalf("取识别结果失败：%v", err)
	}
	if _, err := generate(t, job, src, Options{}); !errors.As(err, &be) || be.Kind != KindInvalidInput {
		t.Fatalf("没给文字层：%v", err)
	}
}
