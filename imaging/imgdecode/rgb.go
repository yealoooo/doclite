package imgdecode

import (
	"image"
	"image/color"
)

// RGB 是每像素 3 字节（R、G、B）、不透明的图（标准库没有这种）：修图引擎把生成的彩色图不复制地交给调用方生成封面（M21），
// [RowReader] 有它的快速路径。
type RGB struct {
	Pix    []byte
	Stride int
	Rect   image.Rectangle
}

func (m *RGB) ColorModel() color.Model { return color.RGBAModel }

func (m *RGB) Bounds() image.Rectangle { return m.Rect }

func (m *RGB) At(x, y int) color.Color {
	if !(image.Point{X: x, Y: y}.In(m.Rect)) {
		return color.RGBA{}
	}
	i := m.PixOffset(x, y)
	return color.RGBA{R: m.Pix[i], G: m.Pix[i+1], B: m.Pix[i+2], A: 255}
}

// PixOffset 是 (x, y) 的第一个字节在 Pix 里的下标。
func (m *RGB) PixOffset(x, y int) int { return (y-m.Rect.Min.Y)*m.Stride + (x-m.Rect.Min.X)*3 }
