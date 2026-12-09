// Package testkit 是 imaging 里各包的测试共用的小工具（只给测试用，internal：别的模块引用不了）：读样本、画合成的页、写临时
// 文件、造带 ICC 和 EXIF 的文件。只依赖 raster，引擎（imageedit）自己的测试也能用。
package testkit

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg" // 样本是 JPEG
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"doclite/imaging/raster"
)

// SamplesDir 是样本目录（imaging/testdata/samples，清单见它的 README.md），相对各包的目录。
const SamplesDir = "../testdata/samples"

// LoadRaster 读 path 的图（JPEG 等标准库认识的格式），转成 RGB 的 Raster；读不了时测试失败。
func LoadRaster(t testing.TB, path string) *raster.Raster {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	r := &raster.Raster{W: b.Dx(), H: b.Dy(), Ch: 3, Pix: make([]byte, b.Dx()*b.Dy()*3)}
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			i := (y*r.W + x) * 3
			r.Pix[i], r.Pix[i+1], r.Pix[i+2] = c.R, c.G, c.B
		}
	}
	return r
}

// WriteTemp 把 data 写进测试的临时目录，返回路径。
func WriteTemp(t testing.TB, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// WritePNG 把 img 编成 PNG 写进临时目录，返回路径。
func WritePNG(t testing.TB, img image.Image) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "page.png")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Ptr 是 v 的指针（参数里可选的项）。
func Ptr[T any](v T) *T { return &v }

// Allocated 是 fn 分配的字节数（runtime 的累计分配：调用的测试不能和别的测试并行）。
func Allocated(fn func()) int64 {
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	fn()
	runtime.ReadMemStats(&m1)
	return int64(m1.TotalAlloc - m0.TotalAlloc)
}
