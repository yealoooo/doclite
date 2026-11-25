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
	"doclite/imaging/membudget"
)

// 彩色 JPEG 就地换成 YCbCr 再编（M21）：和原来先复制成 RGBA 再编的逐字节一样（宽高是不是 16 的倍数、奇偶都试）。
func TestEncodeJPEGInPlace(t *testing.T) {
	meta := Meta{ICC: bytes.Repeat([]byte{7}, 100)}
	for _, sz := range [][2]int{{1, 1}, {2, 2}, {17, 2}, {32, 16}, {33, 17}, {48, 31}, {101, 64}, {250, 133}} {
		r := newRaster(sz[0], sz[1], 3)
		for i := range r.Pix {
			r.Pix[i] = byte(i*37 + i/(3*sz[0])*11)
		}
		want, err := encodeJPEG(r.Image(), JPEGQuality, 300, meta.forOutput(Output{Format: imagehdr.JPEG}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Encode(r.clone(), Output{Format: imagehdr.JPEG}, 300, meta)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%d×%d：就地换成 YCbCr 编出来的和从 RGBA 编的不一样", sz[0], sz[1])
		}
	}
}

// 生成彩色 JPEG：封面拿到的是不复制的 RGB，就是编码前的图（按原来的路径编出来逐字节一样），整张生成实际分配的不超过估算
// （估算去掉了 RGBA 的那份，M21）。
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
	for _, st := range []Settings{{}, {Deskew: &Deskew{Angle: 0.7}, Whiten: level("medium")}} {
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
		need := src.Estimate(OutputFor(src.Info, st), st)
		var p *Product
		got := allocated(func() { p, err = env.Generate(t.Context(), path, st, opt) })
		if err != nil {
			t.Fatal(err)
		}
		if got > need {
			t.Errorf("%+v：生成分配了 %d 字节，估算 %d", st, got, need)
		}
		// 封面拿到的就是编码前的图：把它复制成 RGBA 按原来的路径编，和生成的 JPEG 逐字节一样。
		r := &Raster{W: p.Width, H: p.Height, Ch: 3, Pix: cover}
		want, err := encodeJPEG(r.Image(), JPEGQuality, p.DPI, ReadMeta(path, imagehdr.JPEG).forOutput(p.Output))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(p.Data, want) {
			t.Errorf("%+v：生成的 JPEG 和从封面拿到的图编出来的不一样", st)
		}
	}
}
