package imgdecode

import (
	"bytes"
	"encoding/binary"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/testkit"
)

// 读原图的 ICC 和 EXIF：JPEG（ICC 分段、乱序也按序号拼）、PNG（iCCP、eXIf）、TIFF（34675、大端）、WebP（ICCP、EXIF 块，EXIF
// 前面多写了 `Exif\0\0` 的也认）；EXIF 只取要带的 8 项；不认的配置文件（CMYK）不要。
func TestReadMeta(t *testing.T) {
	icc := testkit.FakeICC(140000, "RGB ")
	gray := testkit.FakeICC(3000, "GRAY")
	img := testkit.RGBImage(16, 16)
	grayParts := testkit.ICCSegments(gray, 1000)
	webp := func(exif []byte) []byte {
		chunk := func(typ string, data []byte) []byte {
			out := binary.LittleEndian.AppendUint32([]byte(typ), uint32(len(data)))
			out = append(out, data...)
			if len(data)&1 == 1 {
				out = append(out, 0)
			}
			return out
		}
		odd := testkit.FakeICC(1001, "RGB ") // 奇数长度：后面补一个字节
		body := append([]byte("WEBP"), chunk("VP8X", make([]byte, 10))...)
		body = append(body, chunk("ICCP", odd)...)
		body = append(body, chunk("EXIF", exif)...)
		body = append(body, chunk("VP8L", []byte{0x2F, 0, 0, 0, 0})...)
		return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
	}
	for _, tc := range []struct {
		name     string
		data     []byte
		format   imagehdr.Format
		icc      []byte
		space    string
		exifKeys int
	}{
		{"JPEG：ICC 分 3 段、大端 EXIF", testkit.JPEGWith(t, img, testkit.ExifBlob(true, nil), testkit.ICCSegments(icc, 60000)), imagehdr.JPEG, icc, "RGB ", 8},
		{"JPEG：ICC 段乱序", testkit.JPEGWith(t, img, nil, [][]byte{grayParts[2], grayParts[0], grayParts[1]}), imagehdr.JPEG, gray, "GRAY", 0},
		{"JPEG：CMYK 的配置文件不认", testkit.JPEGWith(t, img, nil, testkit.ICCSegments(testkit.FakeICC(600, "CMYK"), 1000)), imagehdr.JPEG, nil, "", 0},
		{"PNG：iCCP、eXIf", testkit.PNGWith(t, img, icc, testkit.ExifBlob(false, nil)), imagehdr.PNG, icc, "RGB ", 8},
		{"TIFF：大端、ICC 在 34675", testkit.ExifBlob(true, gray), imagehdr.TIFF, gray, "GRAY", 8},
		{"WebP", webp(testkit.ExifBlob(false, nil)), imagehdr.WebP, testkit.FakeICC(1001, "RGB "), "RGB ", 8},
		{"WebP：带 Exif 头的 EXIF", webp(append([]byte("Exif\x00\x00"), testkit.ExifBlob(false, nil)...)), imagehdr.WebP, testkit.FakeICC(1001, "RGB "), "RGB ", 8},
	} {
		m := readMeta(bytes.NewReader(tc.data), int64(len(tc.data)), tc.format)
		if !bytes.Equal(m.ICC, tc.icc) || m.ICCSpace != tc.space || len(m.Exif) != tc.exifKeys {
			t.Errorf("%s：ICC %d 字节（%q）、EXIF %d 项", tc.name, len(m.ICC), m.ICCSpace, len(m.Exif))
			continue
		}
		if tc.exifKeys > 0 && (string(m.Exif[testkit.TagArtist]) != "张三" || string(m.Exif[testkit.TagDateTimeDigitized]) != "2025:03:18 09:29:59") {
			t.Errorf("%s：EXIF 的值 %q %q", tc.name, m.Exif[testkit.TagArtist], m.Exif[testkit.TagDateTimeDigitized])
		}
	}
}

// 坏数据：读不出的部分当没有，不报错、不崩。
func TestReadMetaCorrupt(t *testing.T) {
	img := testkit.RGBImage(16, 16)
	icc := testkit.FakeICC(3000, "RGB ")
	segs := testkit.ICCSegments(icc, 1000)
	exif := testkit.ExifBlob(false, nil)
	badExif := bytes.Clone(exif)
	binary.LittleEndian.PutUint32(badExif[4:], 0xFFFFFF00) // IFD0 的偏移出界
	cut := bytes.Clone(exif[:30])                          // 条目被截断
	huge := bytes.Clone(exif)
	binary.LittleEndian.PutUint16(huge[8:], 60000) // 条目数太多
	for name, data := range map[string][]byte{
		"缺一段":     testkit.JPEGWith(t, img, nil, [][]byte{segs[0], segs[2]}),
		"段数不一致":   testkit.JPEGWith(t, img, nil, [][]byte{segs[0], append(segs[1][:12:12], 2, 4, 0), segs[2]}),
		"重复的段":    testkit.JPEGWith(t, img, nil, [][]byte{segs[0], segs[0], segs[1], segs[2]}),
		"IFD 出界":  testkit.JPEGWith(t, img, badExif, nil),
		"EXIF 截断": testkit.JPEGWith(t, img, cut, nil),
		"条目太多":    testkit.JPEGWith(t, img, huge, nil),
		"不是 TIFF": testkit.JPEGWith(t, img, []byte("garbage!garbage!"), nil),
	} {
		if m := readMeta(bytes.NewReader(data), int64(len(data)), imagehdr.JPEG); m.ICC != nil || m.Exif != nil {
			t.Errorf("%s：读出了 ICC %d 字节、EXIF %v", name, len(m.ICC), m.Exif)
		}
	}
	badPNG := testkit.PNGWith(t, img, icc, exif)
	badPNG[bytes.Index(badPNG, []byte("iCCP"))+10] ^= 0xFF // CRC 不对：这一块不要，别的照读
	if m := readMeta(bytes.NewReader(badPNG), int64(len(badPNG)), imagehdr.PNG); m.ICC != nil || len(m.Exif) != 8 {
		t.Errorf("PNG CRC 不对：ICC %d 字节、EXIF %d 项", len(m.ICC), len(m.Exif))
	}
	// 随机截断、乱改的字节：只要不崩。
	src := testkit.PNGWith(t, img, icc, exif)
	for i := 0; i < len(src); i += 7 {
		b := bytes.Clone(src)
		b[i] ^= 0x5A
		readMeta(bytes.NewReader(b), int64(len(b)), imagehdr.PNG)
		readMeta(bytes.NewReader(b[:i]), int64(i), imagehdr.PNG)
	}
}
