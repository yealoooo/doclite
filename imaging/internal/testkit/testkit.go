// Package testkit 是 imaging 里几个包的测试共用的小工具（只给测试用，internal：别的模块引用不了）。imageedit 自己的测试不能用它
// （它引用 imageedit，会成环）。
package testkit

import (
	"image"
	"image/color"
	_ "image/jpeg" // 样本是 JPEG
	"os"
	"testing"

	"doclite/imaging/imageedit"
)

// LoadRaster 读 path 的图（JPEG 等标准库认识的格式），转成 RGB 的 Raster；读不了时测试失败。
func LoadRaster(t testing.TB, path string) *imageedit.Raster {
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
	r := &imageedit.Raster{W: b.Dx(), H: b.Dy(), Ch: 3, Pix: make([]byte, b.Dx()*b.Dy()*3)}
	for y := 0; y < r.H; y++ {
		for x := 0; x < r.W; x++ {
			c := color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA)
			i := (y*r.W + x) * 3
			r.Pix[i], r.Pix[i+1], r.Pix[i+2] = c.R, c.G, c.B
		}
	}
	return r
}
