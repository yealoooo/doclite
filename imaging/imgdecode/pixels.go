package imgdecode

import (
	"context"
	"image"
	"image/color"

	"doclite/imaging/raster"
)

// 解码出来的图（文件里存的方向）→ 转正、铺白的像素：修图（imageedit）整张用，客户端的切块、封面也用同一套（[RowReader]、
// [PlaceRows]），读像素、转正的结果处处一样。

// Pixels 把解码出来的图（文件里存的方向）整张按方向转正、合成到白底，按行存，每像素 ch 个字节（1 灰度、3 RGB）。
// 方向是 1、本来就是紧凑的灰度图时直接用它的像素（不复制）。ctx 到期时返回 KindCanceled。
func Pixels(ctx context.Context, img image.Image, ch, orientation int) (w, h int, pix []byte, err error) {
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if g, ok := img.(*image.Gray); ok && ch == 1 && (orientation < 2 || orientation > 8) && g.Stride == w && len(g.Pix) >= w*h {
		return w, h, g.Pix[:w*h], nil
	}
	return PlaceRows(ctx, w, h, ch, orientation, RowReader(img, ch))
}

// PlaceRows 逐行读存的像素（w×h，read 往 dst 写第 y 行的 w×ch 个字节），按方向放到转正后的位置（不认识的方向按 1），
// 返回转正后的宽高和像素。ctx 到期时返回 KindCanceled。
func PlaceRows(ctx context.Context, w, h, ch, orientation int, read func(y int, dst []byte)) (ow, oh int, pix []byte, err error) {
	if orientation < 1 || orientation > 8 {
		orientation = 1
	}
	ow, oh = OrientedSize(orientation, w, h)
	out := make([]byte, ow*oh*ch)
	row := make([]byte, w*ch)
	for y := 0; y < h; y++ {
		if y%256 == 0 && ctx.Err() != nil {
			return 0, 0, nil, errorf(KindCanceled, "读像素时超时或被取消")
		}
		if orientation == 1 {
			read(y, out[y*w*ch:(y+1)*w*ch])
			continue
		}
		read(y, row)
		p, step := rowPlacement(orientation, w, h, ow, y)
		for x := 0; x < w; x++ {
			copy(out[p*ch:p*ch+ch], row[x*ch:x*ch+ch])
			p += step
		}
	}
	return ow, oh, out, nil
}

// RowReader 返回一个按行读像素的函数：把存的第 y 行（从 0 起）写成 ch 个通道（1 灰度、3 RGB），透明合成到白底。
// 常见的几种图有快速路径，其余走 At()。
func RowReader(img image.Image, ch int) func(y int, dst []byte) {
	if read := grayRows(img, ch); read != nil {
		return read
	}
	put := pixelPut(ch)
	if read := colorRows(img, put); read != nil {
		return read
	}
	b := img.Bounds()
	w := b.Dx()
	return func(y int, dst []byte) {
		for x := 0; x < w; x++ {
			c := onWhite(img.At(b.Min.X+x, b.Min.Y+y))
			put(dst, x, c[0], c[1], c[2])
		}
	}
}

// pixelPut 返回写一个像素的函数：8 位的 r、g、bl 写成 ch 个通道（1 是亮度）。
func pixelPut(ch int) func(dst []byte, x int, r, g, bl uint32) {
	return func(dst []byte, x int, r, g, bl uint32) {
		if ch == 3 {
			dst[x*3], dst[x*3+1], dst[x*3+2] = byte(r), byte(g), byte(bl)
		} else {
			dst[x] = raster.Luma(byte(r), byte(g), byte(bl))
		}
	}
}

// grayRows 是灰度（8、16 位）和紧凑 RGB 的快速路径：按字节复制或展开；别的类型返回 nil。
func grayRows(img image.Image, ch int) func(y int, dst []byte) {
	b := img.Bounds()
	w := b.Dx()
	switch m := img.(type) {
	case *image.Gray:
		return func(y int, dst []byte) {
			off := m.PixOffset(b.Min.X, b.Min.Y+y)
			src := m.Pix[off : off+w]
			if ch == 1 {
				copy(dst, src)
				return
			}
			for x, v := range src {
				dst[x*3], dst[x*3+1], dst[x*3+2] = v, v, v
			}
		}
	case *image.Gray16:
		return func(y int, dst []byte) {
			src := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				v := src[x*2]
				if ch == 1 {
					dst[x] = v
				} else {
					dst[x*3], dst[x*3+1], dst[x*3+2] = v, v, v
				}
			}
		}
	case *RGB:
		return func(y int, dst []byte) {
			off := m.PixOffset(b.Min.X, b.Min.Y+y)
			src := m.Pix[off : off+w*3]
			if ch == 3 {
				copy(dst, src)
				return
			}
			for x := range w {
				dst[x] = raster.Luma(src[x*3], src[x*3+1], src[x*3+2])
			}
		}
	}
	return nil
}

// colorRows 是 YCbCr、RGBA、NRGBA、调色板、CMYK 的快速路径：换算成 RGB（透明合成到白底）再用 put 写；别的类型返回 nil。
func colorRows(img image.Image, put func(dst []byte, x int, r, g, bl uint32)) func(y int, dst []byte) {
	b := img.Bounds()
	w := b.Dx()
	switch m := img.(type) {
	case *image.YCbCr:
		return func(y int, dst []byte) {
			for x := 0; x < w; x++ {
				yi := m.YOffset(b.Min.X+x, b.Min.Y+y)
				ci := m.COffset(b.Min.X+x, b.Min.Y+y)
				r, g, bl := color.YCbCrToRGB(m.Y[yi], m.Cb[ci], m.Cr[ci])
				put(dst, x, uint32(r), uint32(g), uint32(bl))
			}
		}
	case *image.RGBA:
		// 预乘过 alpha：c + (255 − a)。
		return func(y int, dst []byte) {
			src := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				s := src[x*4 : x*4+4]
				bg := 255 - uint32(s[3])
				put(dst, x, min(255, uint32(s[0])+bg), min(255, uint32(s[1])+bg), min(255, uint32(s[2])+bg))
			}
		}
	case *image.NRGBA:
		// 没有预乘：c × a / 255 + (255 − a)，四舍五入。
		return func(y int, dst []byte) {
			src := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				s := src[x*4 : x*4+4]
				a := uint32(s[3])
				if a == 255 {
					put(dst, x, uint32(s[0]), uint32(s[1]), uint32(s[2]))
					continue
				}
				bg := 255 * (255 - a)
				put(dst, x, (uint32(s[0])*a+bg+127)/255, (uint32(s[1])*a+bg+127)/255, (uint32(s[2])*a+bg+127)/255)
			}
		}
	case *image.Paletted:
		var lut [256][3]uint32
		for i, c := range m.Palette {
			if i >= len(lut) {
				break
			}
			lut[i] = onWhite(c)
		}
		return func(y int, dst []byte) {
			off := m.PixOffset(b.Min.X, b.Min.Y+y)
			src := m.Pix[off : off+w]
			for x, idx := range src {
				c := lut[idx]
				put(dst, x, c[0], c[1], c[2])
			}
		}
	case *image.CMYK:
		return func(y int, dst []byte) {
			src := m.Pix[m.PixOffset(b.Min.X, b.Min.Y+y):]
			for x := 0; x < w; x++ {
				s := src[x*4 : x*4+4]
				r, g, bl := color.CMYKToRGB(s[0], s[1], s[2], s[3])
				put(dst, x, uint32(r), uint32(g), uint32(bl))
			}
		}
	}
	return nil
}

// onWhite 把任意颜色合成到白底，返回 8 位 RGB。
func onWhite(c color.Color) [3]uint32 {
	if c == nil {
		return [3]uint32{}
	}
	r, g, b, a := c.RGBA() // 16 位，预乘过 alpha
	bg := 0xffff - a
	return [3]uint32{min(255, (r+bg)>>8), min(255, (g+bg)>>8), min(255, (b+bg)>>8)}
}
