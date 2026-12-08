package imgencode

import (
	"bytes"
	"encoding/binary"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 彩色 JPEG 就地换成 YCbCr 再编：和原来先复制成 RGBA 再编的逐字节一样（宽高是不是 16 的倍数、奇偶都试）。
func TestEncodeJPEGInPlace(t *testing.T) {
	meta := imgdecode.Meta{ICC: bytes.Repeat([]byte{7}, 100)}
	for _, sz := range [][2]int{{1, 1}, {2, 2}, {17, 2}, {32, 16}, {33, 17}, {48, 31}, {101, 64}, {250, 133}} {
		r := raster.New(sz[0], sz[1], 3)
		for i := range r.Pix {
			r.Pix[i] = byte(i*37 + i/(3*sz[0])*11)
		}
		want, err := encodeJPEG(r.Image(), jpegQuality, 300, metaFor(meta, Output{Format: imagehdr.JPEG}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Encode(r.Clone(), Output{Format: imagehdr.JPEG}, 300, meta)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%d×%d：就地换成 YCbCr 编出来的和从 RGBA 编的不一样", sz[0], sz[1])
		}
	}
}

// 写 ICC 和 EXIF：颜色和结果一样时带上 ICC（JPEG 超过一段时分段），彩色的 ICC 不写进灰度的结果、黑白的都不写；EXIF 只写要带的
// 8 项（方向、GPS、Software、MakerNote、缩略图都不带）；写出来的文件头方向是 1，读得回来。
func TestEncodeWritesMeta(t *testing.T) {
	icc := testkit.FakeICC(140000, "RGB ") // JPEG 里 3 段
	meta := imgdecode.Meta{ICC: icc, ICCSpace: "RGB ", Exif: testkit.ExifFields()}
	rgb, gray := raster.New(64, 48, 3), raster.New(64, 48, 1)
	for _, tc := range []struct {
		name    string
		r       *raster.Raster
		out     Output
		wantICC bool
	}{
		{"jpeg", rgb, Output{Format: imagehdr.JPEG}, true},
		{"png", rgb, Output{Format: imagehdr.PNG}, true},
		{"tiff", rgb, Output{Format: imagehdr.TIFF}, true},
		{"灰度 jpeg", gray, Output{Format: imagehdr.JPEG, Gray: true}, false},
		{"灰度 tiff", gray, Output{Format: imagehdr.TIFF, Gray: true}, false},
		{"黑白", gray, Output{Format: imagehdr.TIFF, Gray: true, Bilevel: true}, false},
	} {
		data, err := Encode(tc.r.Clone(), tc.out, 300, meta)
		if err != nil {
			t.Fatalf("%s：%v", tc.name, err)
		}
		info, err := imagehdr.Parse(bytes.NewReader(data), int64(len(data)), 0)
		if err != nil || info.Orientation != 1 {
			t.Fatalf("%s：文件头 %+v %v", tc.name, info, err)
		}
		got := imgdecode.ReadMeta(testkit.WriteTemp(t, data), tc.out.Format)
		if tc.wantICC != bytes.Equal(got.ICC, icc) || (!tc.wantICC && got.ICC != nil) || len(got.Exif) != 8 {
			t.Errorf("%s：读回 ICC %d 字节、EXIF %d 项", tc.name, len(got.ICC), len(got.Exif))
		}
		var blob []byte
		switch tc.out.Format {
		case imagehdr.JPEG:
			n := 0
			for _, s := range testkit.JPEGSegments(data) {
				if s.Marker == 0xE1 {
					blob = s.Body[6:]
				}
				if s.Marker == 0xE2 {
					n++
				}
			}
			if tc.wantICC && n != 3 {
				t.Errorf("%s：ICC 写成 %d 段，应为 3 段", tc.name, n)
			}
		case imagehdr.PNG:
			if k := bytes.Index(data, []byte("eXIf")); k > 0 {
				blob = data[k+4 : k+4+int(binary.BigEndian.Uint32(data[k-4:]))]
			}
		case imagehdr.TIFF:
			blob = data
		}
		testkit.CheckExif(t, tc.name, blob)
	}
	// 灰度的结果带灰度的 ICC。
	m := imgdecode.Meta{ICC: testkit.FakeICC(600, "GRAY"), ICCSpace: "GRAY"}
	data, err := Encode(gray.Clone(), Output{Format: imagehdr.JPEG, Gray: true}, 0, m)
	if err != nil {
		t.Fatal(err)
	}
	if got := imgdecode.ReadMeta(testkit.WriteTemp(t, data), imagehdr.JPEG); !bytes.Equal(got.ICC, m.ICC) || got.Exif != nil {
		t.Errorf("灰度：ICC %d 字节，EXIF %v", len(got.ICC), got.Exif)
	}
	// encodeIFDs 在副本上排序，不改调用方的切片。
	sub := []tiffEntry{{36867, 2, 2, []byte("x\x00")}, {36864, 7, 4, []byte("0230")}}
	encodeIFDs(nil, sub, 8)
	if sub[0].tag != 36867 {
		t.Error("encodeIFDs 改了调用方的 sub")
	}
}
