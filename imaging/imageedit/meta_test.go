package imageedit

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"doclite/imaging/imagehdr"
)

// tiffTags 读一段 TIFF 结构（文件或 EXIF）：IFD0 每个标签的第一个值（ASCII、UNDEFINED 是个数），Exif 子 IFD 有哪些标签，
// IFD0 后面还有没有 IFD。测试里核对写出来的标签用（不依赖 meta.go 的读取）。
func tiffTags(t *testing.T, b []byte) (ifd0 map[uint16]uint32, sub map[uint16]bool, next uint32) {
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

func readTIFFTags(t *testing.T, b []byte) map[uint16]uint32 {
	t.Helper()
	ifd0, _, next := tiffTags(t, b)
	if next != 0 {
		t.Fatalf("IFD0 后面还有 IFD（%d）", next)
	}
	return ifd0
}

// fakeICC 是一个 n 字节的"配置文件"（只有头像样：长度、设备类、颜色空间、acsp）。
func fakeICC(n int, space string) []byte {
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

// srcFields 是原图 EXIF 里要带的 8 项。
func srcFields() map[uint16][]byte {
	return map[uint16][]byte{
		tagMake: []byte("Fujitsu"), tagModel: []byte("fi-7160"), tagDateTime: []byte("2025:03:18 09:30:00"),
		tagArtist: []byte("张三"), tagCopyright: []byte("某某档案馆"), tagImageDescription: []byte("会议纪要"),
		tagDateTimeOriginal: []byte("2025:03:18 09:29:58"), tagDateTimeDigitized: []byte("2025:03:18 09:29:59"),
	}
}

// srcExif 是原图的 EXIF：要带的 8 项，加上不带的方向（6）、GPS 指针、Software、MakerNote。
func srcExif(bigEndian bool) []byte {
	ifd0, sub := Meta{Exif: srcFields()}.exifEntries()
	ifd0 = append(ifd0, tiffEntry{274, tiffShort, 1, shorts(6)}, tiffEntry{305, tiffASCII, 6, []byte("Scan\x00\x00")},
		tiffEntry{34853, tiffLong, 1, longs(8)})
	sub = append(sub, tiffEntry{37500, tiffUndefined, 8, []byte("NIKON\x00\x01\x02")})
	b := append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0}, encodeIFDs(ifd0, sub, 8)...)
	if bigEndian {
		b = toBigEndianTIFF(b)
	}
	return b
}

// toBigEndianTIFF 把 srcExif 那样的小端 TIFF 结构改成大端（只处理 IFD0、Exif 子 IFD 两层，值是 ASCII / UNDEFINED /
// SHORT / LONG）。
func toBigEndianTIFF(b []byte) []byte {
	out := bytes.Clone(b)
	le, be := binary.LittleEndian, binary.BigEndian
	copy(out, "MM\x00*")
	be.PutUint32(out[4:], le.Uint32(b[4:]))
	var conv func(off uint32)
	conv = func(off uint32) {
		n := uint32(le.Uint16(b[off:]))
		be.PutUint16(out[off:], uint16(n))
		for i := uint32(0); i < n; i++ {
			e := off + 2 + 12*i
			tag, typ, count := le.Uint16(b[e:]), le.Uint16(b[e+2:]), le.Uint32(b[e+4:])
			be.PutUint16(out[e:], tag)
			be.PutUint16(out[e+2:], typ)
			be.PutUint32(out[e+4:], count)
			switch {
			case typ == tiffShort:
				be.PutUint16(out[e+8:], le.Uint16(b[e+8:]))
			case typ == tiffLong || count > 4:
				be.PutUint32(out[e+8:], le.Uint32(b[e+8:]))
			}
			if tag == tagExifIFD {
				conv(le.Uint32(b[e+8:]))
			}
		}
		be.PutUint32(out[off+2+12*n:], le.Uint32(b[off+2+12*n:]))
	}
	conv(le.Uint32(b[4:]))
	return out
}

func testRGB(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 13)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	return img
}

// jpegWith 编一张 JPEG，SOI 后面插上 APP1 Exif 和若干段 APP2（segs 是每段的内容，已带 ICC_PROFILE 头）。
func jpegWith(t *testing.T, img image.Image, exif []byte, segs [][]byte) []byte {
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

func iccSegments(icc []byte, size int) [][]byte {
	n := (len(icc) + size - 1) / size
	var out [][]byte
	for k := range n {
		s := append([]byte("ICC_PROFILE\x00"), byte(k+1), byte(n))
		out = append(out, append(s, icc[k*size:min(len(icc), (k+1)*size)]...))
	}
	return out
}

// pngWith 编一张 PNG，IHDR 后面插上 iCCP 和 eXIf。
func pngWith(t *testing.T, img image.Image, icc, exif []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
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
	return append(append(append([]byte{}, data[:pngIHDREnd]...), ins...), data[pngIHDREnd:]...)
}

// wantExif：带的 8 项都在，方向、GPS、Software、MakerNote 不在，没有 IFD1（缩略图）。
func checkExif(t *testing.T, name string, blob []byte) {
	t.Helper()
	if blob == nil {
		t.Fatalf("%s：结果里没有 EXIF", name)
	}
	ifd0, sub, next := tiffTags(t, blob)
	for _, tag := range exifIFD0Tags {
		if _, ok := ifd0[tag]; !ok {
			t.Errorf("%s：EXIF 里没有 %d", name, tag)
		}
	}
	for _, tag := range []uint16{274, 305, 34853} {
		if _, ok := ifd0[tag]; ok {
			t.Errorf("%s：EXIF 里不该有 %d", name, tag)
		}
	}
	if !sub[tagDateTimeOriginal] || !sub[tagDateTimeDigitized] || sub[37500] || next != 0 {
		t.Errorf("%s：Exif 子 IFD %v，下一个 IFD %d", name, sub, next)
	}
	m := readMeta(bytes.NewReader(blob), int64(len(blob)), imagehdr.TIFF)
	if string(m.Exif[tagArtist]) != "张三" || string(m.Exif[tagDateTimeOriginal]) != "2025:03:18 09:29:58" {
		t.Errorf("%s：EXIF 的值 %q %q", name, m.Exif[tagArtist], m.Exif[tagDateTimeOriginal])
	}
}

// jpegSegments 列出 JPEG 在 SOS 之前的 APPn 段（标记、内容）。
func jpegSegments(data []byte) (out []struct {
	marker byte
	body   []byte
}) {
	pos := 2
	for pos+4 <= len(data) && data[pos] == 0xFF && data[pos+1] != 0xDA {
		n := int(binary.BigEndian.Uint16(data[pos+2:]))
		out = append(out, struct {
			marker byte
			body   []byte
		}{data[pos+1], data[pos+4 : pos+2+n]})
		pos += 2 + n
	}
	return out
}

// 原图的 ICC（JPEG 分段、PNG 的 iCCP、TIFF 的 34675）、EXIF（大端、小端）读得出，写进结果：颜色一样时 ICC 原样带上
// （JPEG 超过一段时分段），彩色开了灰度、黑白的结果不带；EXIF 只带 8 项，方向、GPS、缩略图、厂商的不带；文件头读出
// 方向 1。
func TestMetaRoundTrip(t *testing.T) {
	icc := fakeICC(140000, "RGB ") // 3 段
	img := testRGB(64, 48)
	ctx := context.Background()
	type tc struct {
		name   string
		data   []byte
		format imagehdr.Format
	}
	// TIFF 原图用自己的写法写（ICC 在 34675，EXIF 的几项在 IFD0 和 Exif 子 IFD）。
	tiffSrc, err := encodeTIFF(&Raster{W: 64, H: 48, Ch: 3, Pix: make([]byte, 64*48*3)}, 300,
		Meta{ICC: icc, ICCSpace: "RGB ", Exif: srcFields()})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []tc{
		{"jpeg", jpegWith(t, img, srcExif(true), iccSegments(icc, 60000)), imagehdr.JPEG},
		{"png", pngWith(t, img, icc, srcExif(false)), imagehdr.PNG},
		{"tiff", tiffSrc, imagehdr.TIFF},
	} {
		m := readMeta(bytes.NewReader(c.data), int64(len(c.data)), c.format)
		if !bytes.Equal(m.ICC, icc) || m.ICCSpace != "RGB " || len(m.Exif) != 8 {
			t.Fatalf("%s：读出 ICC %d 字节（%q）、EXIF %d 项", c.name, len(m.ICC), m.ICCSpace, len(m.Exif))
		}
		path := writeTemp(t, c.data)
		for _, st := range []Settings{{}, {Grayscale: true}, {Binarize: &Binarize{}}} {
			p, err := plainEnv.Generate(ctx, path, st, GenerateOptions{})
			if err != nil {
				t.Fatalf("%s：%v", c.name, err)
			}
			info, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
			if err != nil || info.Orientation != 1 {
				t.Fatalf("%s：结果的文件头 %+v %v", c.name, info, err)
			}
			got := readMeta(bytes.NewReader(p.Data), int64(len(p.Data)), p.Output.Format)
			wantICC := !st.Grayscale && st.Binarize == nil
			if wantICC != bytes.Equal(got.ICC, icc) || (!wantICC && got.ICC != nil) {
				t.Errorf("%s %+v：结果的 ICC %d 字节", c.name, st, len(got.ICC))
			}
			var blob []byte
			switch p.Output.Format {
			case imagehdr.JPEG:
				n := 0
				for _, s := range jpegSegments(p.Data) {
					if s.marker == 0xE1 {
						blob = s.body[6:]
					}
					if s.marker == 0xE2 {
						n++
					}
				}
				if wantICC && n != 3 {
					t.Errorf("%s：ICC 写成 %d 段，应为 3 段", c.name, n)
				}
			case imagehdr.PNG:
				k := bytes.Index(p.Data, []byte("eXIf"))
				if k > 0 {
					blob = p.Data[k+4 : k+4+int(binary.BigEndian.Uint32(p.Data[k-4:]))]
				}
			case imagehdr.TIFF:
				blob = p.Data
				readTIFFTags(t, p.Data)
			}
			checkExif(t, c.name, blob)
		}
	}

	// 灰度原图带 GRAY 的 ICC：结果是灰度，带上；CMYK 原图的配置文件（颜色空间 CMYK）不认。
	gray := image.NewGray(image.Rect(0, 0, 40, 30))
	grayICC := fakeICC(600, "GRAY")
	p, err := plainEnv.Generate(ctx, writeTemp(t, jpegWith(t, gray, nil, iccSegments(grayICC, iccSegment))), Settings{}, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := readMeta(bytes.NewReader(p.Data), int64(len(p.Data)), imagehdr.JPEG); !bytes.Equal(got.ICC, grayICC) || got.Exif != nil {
		t.Errorf("灰度原图：ICC %d 字节，EXIF %v", len(got.ICC), got.Exif)
	}
	if m := readMeta(bytes.NewReader(jpegWith(t, img, nil, iccSegments(fakeICC(600, "CMYK"), iccSegment))), 1<<20, imagehdr.JPEG); m.ICC != nil {
		t.Error("CMYK 的配置文件不该认")
	}
}

// 坏数据：读不出就当没有，不报错、不崩。
func TestMetaCorrupt(t *testing.T) {
	img := testRGB(16, 16)
	icc := fakeICC(3000, "RGB ")
	segs := iccSegments(icc, 1000)
	exif := srcExif(false)
	badExif := bytes.Clone(exif)
	binary.LittleEndian.PutUint32(badExif[4:], 0xFFFFFF00) // IFD0 的偏移出界
	cut := bytes.Clone(exif[:30])                          // 条目被截断
	huge := bytes.Clone(exif)
	binary.LittleEndian.PutUint16(huge[8:], 60000) // 条目数太多
	badPNG := pngWith(t, img, icc, exif)
	badPNG[bytes.Index(badPNG, []byte("iCCP"))+10] ^= 0xFF // CRC 不对
	for name, data := range map[string][]byte{
		"缺一段":        jpegWith(t, img, nil, [][]byte{segs[0], segs[2]}),
		"段数不一致":      jpegWith(t, img, nil, [][]byte{segs[0], append(segs[1][:12:12], 2, 4, 0), segs[2]}),
		"重复的段":       jpegWith(t, img, nil, [][]byte{segs[0], segs[0], segs[1], segs[2]}),
		"IFD 出界":     jpegWith(t, img, badExif, nil),
		"EXIF 截断":    jpegWith(t, img, cut, nil),
		"条目太多":       jpegWith(t, img, huge, nil),
		"PNG CRC 不对": badPNG,
		"不是 TIFF":    jpegWith(t, img, []byte("garbage!garbage!"), nil),
	} {
		m := readMeta(bytes.NewReader(data), int64(len(data)), imagehdr.JPEG)
		if name == "PNG CRC 不对" {
			m = readMeta(bytes.NewReader(data), int64(len(data)), imagehdr.PNG)
			if m.ICC != nil || len(m.Exif) != 8 {
				t.Errorf("%s：ICC %d 字节、EXIF %d 项", name, len(m.ICC), len(m.Exif))
			}
			continue
		}
		if m.ICC != nil || m.Exif != nil {
			t.Errorf("%s：读出了 ICC %d 字节、EXIF %v", name, len(m.ICC), m.Exif)
		}
		if _, err := plainEnv.Generate(context.Background(), writeTemp(t, data), Settings{}, GenerateOptions{}); err != nil {
			t.Errorf("%s：生成失败 %v", name, err)
		}
	}
	// 随机截断、乱改的字节：只要不崩。
	src := pngWith(t, img, icc, exif)
	for i := 0; i < len(src); i += 7 {
		b := bytes.Clone(src)
		b[i] ^= 0x5A
		readMeta(bytes.NewReader(b), int64(len(b)), imagehdr.PNG)
		readMeta(bytes.NewReader(b[:i]), int64(i), imagehdr.PNG)
	}
}

// WebP 的 ICCP、EXIF 块（EXIF 前面多写了 `Exif\0\0` 的也认，奇数长度的块后面补一个字节）；大端的 TIFF 带 ICC；JPEG 的
// ICC 段乱序（按序号拼）。
func TestMetaFormats(t *testing.T) {
	icc := fakeICC(1001, "RGB ") // 奇数长度
	exif := srcExif(false)
	chunk := func(typ string, data []byte) []byte {
		out := binary.LittleEndian.AppendUint32([]byte(typ), uint32(len(data)))
		out = append(out, data...)
		if len(data)&1 == 1 {
			out = append(out, 0)
		}
		return out
	}
	for name, exifData := range map[string][]byte{"EXIF": exif, "带 Exif 头的 EXIF": append([]byte("Exif\x00\x00"), exif...)} {
		body := append([]byte("WEBP"), chunk("VP8X", make([]byte, 10))...)
		body = append(body, chunk("ICCP", icc)...)
		body = append(body, chunk("EXIF", exifData)...)
		body = append(body, chunk("VP8L", []byte{0x2F, 0, 0, 0, 0})...)
		data := append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
		m := readMeta(bytes.NewReader(data), int64(len(data)), imagehdr.WebP)
		if !bytes.Equal(m.ICC, icc) || len(m.Exif) != 8 || string(m.Exif[tagModel]) != "fi-7160" {
			t.Errorf("WebP（%s）：ICC %d 字节、EXIF %d 项", name, len(m.ICC), len(m.Exif))
		}
	}

	ifd0, sub := Meta{Exif: srcFields()}.exifEntries()
	ifd0 = append(ifd0, tiffEntry{tagICC, tiffUndefined, uint32(len(icc)), icc})
	be := toBigEndianTIFF(append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0}, encodeIFDs(ifd0, sub, 8)...))
	if m := readMeta(bytes.NewReader(be), int64(len(be)), imagehdr.TIFF); !bytes.Equal(m.ICC, icc) || len(m.Exif) != 8 ||
		string(m.Exif[tagDateTimeDigitized]) != "2025:03:18 09:29:59" {
		t.Errorf("大端 TIFF：ICC %d 字节、EXIF %d 项", len(m.ICC), len(m.Exif))
	}

	// encodeIFDs 在副本上排序，不改调用方的切片。
	unsorted := []tiffEntry{{tagDateTimeOriginal, tiffASCII, 2, []byte("x\x00")}, {tagExifVersion, tiffUndefined, 4, []byte("0230")}}
	encodeIFDs(nil, unsorted, 8)
	if unsorted[0].tag != tagDateTimeOriginal {
		t.Error("encodeIFDs 改了调用方的 sub")
	}

	big := fakeICC(3000, "GRAY")
	segs := iccSegments(big, 1000)
	data := jpegWith(t, testRGB(16, 16), nil, [][]byte{segs[2], segs[0], segs[1]})
	if m := readMeta(bytes.NewReader(data), int64(len(data)), imagehdr.JPEG); !bytes.Equal(m.ICC, big) || m.ICCSpace != "GRAY" {
		t.Errorf("ICC 段乱序：读出 %d 字节（%q）", len(m.ICC), m.ICCSpace)
	}
}
