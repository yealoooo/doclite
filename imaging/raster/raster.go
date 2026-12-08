// Package raster 是 imaging 的基础类型和公共小算法：转正后的图（[Raster]）、框（[Box]、[TextBox]）、版面检测器的约定
// （[LayoutWant]、[LayoutFound]）、亮度、连通块、直方图和分位数。不依赖引擎（imageedit）：模型包（docmodel、layout）只引用它。
package raster

import (
	"image"
	"slices"

	"doclite/imaging/internal/parallel"
)

// Raster 是一张转正后、合成到白底的图：按行存，每像素 Ch 个字节（1 灰度、3 RGB），没有 alpha。
type Raster struct {
	W, H, Ch int
	Pix      []byte
}

// New 建一张 w×h、每像素 ch 个字节的图（全 0）。
func New(w, h, ch int) *Raster {
	return &Raster{W: w, H: h, Ch: ch, Pix: make([]byte, w*h*ch)}
}

// Clone 复制一份。
func (r *Raster) Clone() *Raster {
	return &Raster{W: r.W, H: r.H, Ch: r.Ch, Pix: slices.Clone(r.Pix)}
}

// Image 换成 image.Image（编码 PNG、灰度 JPEG、预览用）：灰度是 *image.Gray（共用像素），RGB 是 *image.RGBA（复制一份）。
func (r *Raster) Image() image.Image {
	rect := image.Rect(0, 0, r.W, r.H)
	if r.Ch == 1 {
		return &image.Gray{Pix: r.Pix, Stride: r.W, Rect: rect}
	}
	out := image.NewRGBA(rect)
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		src, dst := r.Pix[y0*r.W*3:y1*r.W*3], out.Pix[y0*r.W*4:y1*r.W*4]
		for i, j := 0, 0; i < len(src); i, j = i+3, j+4 {
			dst[j], dst[j+1], dst[j+2], dst[j+3] = src[i], src[i+1], src[i+2], 255
		}
	})
	return out
}

// Luma 是 8 位 RGB 的亮度：0.299/0.587/0.114 的 16 位定点数，四舍五入（系数同 Go 的 color.GrayModel，它按 16 位的分量算，个别值
// 差 1）。解码成灰度、清理里的亮度都用它。
//
// 别处还有两种算法，按它们调过参数，不合并：自动检测的 imageedit luma（0.299/0.587/0.114 按千分之一取整，(299r + 587g + 114b
// + 500) / 1000，和这里个别值差 1）；书脊阴影按 16 倍的格子平均值算、版面的照片判断按没有取整的和算（量纲不同）。
func Luma(r, g, b byte) byte {
	return byte((19595*uint32(r) + 38470*uint32(g) + 7471*uint32(b) + 1<<15) >> 16)
}
