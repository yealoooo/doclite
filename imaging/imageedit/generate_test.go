package imageedit

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"doclite/imaging/imagehdr"
	"doclite/imaging/imgdecode"
	"doclite/imaging/imgencode"
	"doclite/imaging/internal/testkit"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// 生成彩色 JPEG：封面拿到的是不复制的 RGB，就是编码前的图（按原来的路径编出来逐字节一样），整张生成实际分配的不超过估算
// （估算去掉了 RGBA 的那份）。
func TestGenerateColorJPEG(t *testing.T) {
	const w, h = 1200, 900
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(200+x%50), byte(190+y%60), byte(x*y), 255
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	env := NewEnv(EnvConfig{Memory: membudget.New(1 << 40)})
	src, err := env.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []Settings{{}, {Deskew: &Deskew{Angle: 0.7}, Whiten: testkit.Ptr("medium")}} {
		var cover []byte
		opt := GenerateOptions{Cover: func(img image.Image) {
			v, ok := img.(*imgdecode.RGB)
			if !ok {
				t.Fatalf("封面拿到的是 %T", img)
			}
			cover = bytes.Clone(v.Pix)
			read := imgdecode.RowReader(img, 3)
			row := make([]byte, 3*v.Rect.Dx())
			read(v.Rect.Dy()-1, row)
			if !bytes.Equal(row, v.Pix[(v.Rect.Dy()-1)*v.Stride:]) {
				t.Error("按行读封面用的图和像素不一样")
			}
		}}
		need := src.estimate(OutputFor(src.Info, st), st)
		var p *Product
		got := testkit.Allocated(func() { p, err = env.Generate(t.Context(), path, st, opt) })
		if err != nil {
			t.Fatal(err)
		}
		if got > need {
			t.Errorf("%+v：生成分配了 %d 字节，估算 %d", st, got, need)
		}
		// 封面拿到的就是编码前的图：拿它的副本再编一次，和生成的 JPEG 逐字节一样。
		r := &raster.Raster{W: p.Width, H: p.Height, Ch: 3, Pix: cover}
		want, err := imgencode.Encode(r, p.Output, p.DPI, imgdecode.ReadMeta(path, imagehdr.JPEG))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(p.Data, want) {
			t.Errorf("%+v：生成的 JPEG 和从封面拿到的图编出来的不一样", st)
		}
	}
}

// 生成的结果带上原图的 ICC 和 EXIF（颜色一样时带 ICC：彩色原图开了灰度的不带）。
func TestGenerateKeepsMeta(t *testing.T) {
	icc := testkit.FakeICC(2000, "RGB ")
	path := testkit.WriteTemp(t, testkit.JPEGWith(t, testkit.RGBImage(64, 48), testkit.ExifBlob(true, nil), testkit.ICCSegments(icc, 60000)))
	for _, tc := range []struct {
		st      Settings
		wantICC bool
	}{{Settings{}, true}, {Settings{Grayscale: true}, false}} {
		p, err := plainEnv.Generate(t.Context(), path, tc.st, GenerateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		got := imgdecode.ReadMeta(testkit.WriteTemp(t, p.Data), p.Output.Format)
		if bytes.Equal(got.ICC, icc) != tc.wantICC || len(got.Exif) != 8 {
			t.Errorf("%+v：结果的 ICC %d 字节、EXIF %d 项", tc.st, len(got.ICC), len(got.Exif))
		}
	}
}
