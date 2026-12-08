// Package cover 生成封面（requirements 5.6"封面"，用户决定 2026-09-28；服务端的处理流程、客户端的上传和修图都用它）：JPEG，长边 400
// （原图更小时不放大），按转正后的方向、不写 EXIF 方向，透明部分铺白，质量 75，超过 256 KiB 依次降到 60、45。server 的校验在
// server/internal/file/cover.go。同样的做法可以换长边（[EncodeLongEdge]，客户端本机图片的缩略图）。
//
// 做法：先按 2ⁿ×2ⁿ 的方块取平均缩到封面的 2–4 倍并按方向转正、铺白（imgdecode 的 RowReader、PlaceRows，和修图、客户端的切块读像素、
// 转正是同一套），再用 CatmullRom 缩到封面尺寸。
package cover

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"

	"doclite/imaging/imgdecode"
)

// 封面的规格。
const (
	LongEdge = 400
	quality  = 75
	MaxBytes = 256 << 10
)

// qualities 是依次试的 JPEG 质量：编出来超过 MaxBytes 就降一档。
var qualities = []int{quality, 60, 45}

// Size 是转正后 w×h 的原图对应的封面尺寸：长边 min(400, 原图长边)，短边按比例四舍五入（至少 1）。
// 和 server 的校验一致（长宽比：短边和 round(原图短边 × 封面长边 ÷ 原图长边) 相差不超过 1）。
func Size(w, h int) (int, int) { return sizeLongEdge(w, h, LongEdge) }

// sizeLongEdge 同 [Size]，长边是 min(longEdge, 原图长边)。
func sizeLongEdge(w, h, longEdge int) (int, int) {
	long, short := max(w, h), min(w, h)
	cl := min(longEdge, long)
	cs := max(1, int((int64(short)*int64(cl)*2+int64(long))/(2*int64(long))))
	if w >= h {
		return cl, cs
	}
	return cs, cl
}

// Encode 把一张图（文件里存的方向；生成好的图是 1）缩小、按 orientation（EXIF / TIFF 的方向 1–8，不认识的按 1）转正、透明铺白，
// 编成封面 JPEG。只读 img，不改它。
func Encode(img image.Image, orientation int) ([]byte, error) {
	return EncodeLongEdge(img, orientation, LongEdge)
}

// EncodeLongEdge 同 [Encode]，长边是 min(longEdge, 原图长边)（质量、大小上限不变）。
func EncodeLongEdge(img image.Image, orientation, longEdge int) ([]byte, error) {
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil, errors.New("图片是空的")
	}
	if orientation < 1 || orientation > 8 {
		orientation = 1
	}
	ow, oh := imgdecode.OrientedSize(orientation, b.Dx(), b.Dy())
	cw, ch := sizeLongEdge(ow, oh, longEdge)
	small, err := shrink(img, orientation, 2*cw, 2*ch)
	if err != nil {
		return nil, err
	}
	out := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.CatmullRom.Scale(out, out.Bounds(), small, small.Bounds(), draw.Src, nil)
	return encodeJPEG(out, MaxBytes)
}

// encodeJPEG 按 qualities 依次编，第一个不超过 limit 字节的就是结果（长边 400 的图质量 75 一般远小于 256 KiB）。
func encodeJPEG(img image.Image, limit int) ([]byte, error) {
	for _, q := range qualities {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			return nil, fmt.Errorf("编码 JPEG 失败：%w", err)
		}
		if buf.Len() <= limit {
			return buf.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("封面超过 %d KiB", limit>>10)
}

// shrink 把 img 缩小到转正后宽高仍不小于 minW×minH 的最小的 1/2ⁿ（按 2ⁿ×2ⁿ 的方块取平均，边上不满一块的按实际有的像素平均；
// 只读一遍、不另存原尺寸的像素），再按方向转正、合成到白底。灰度图返回 *image.Gray，其余 *image.RGBA。
func shrink(img image.Image, orientation, minW, minH int) (image.Image, error) {
	ch := 3
	switch img.(type) {
	case *image.Gray, *image.Gray16:
		ch = 1
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := imgdecode.OrientedSize(orientation, w, h)
	shift := 0
	for ow>>(shift+1) >= minW && oh>>(shift+1) >= minH {
		shift++
	}
	f := 1 << shift
	sw, sh := (w+f-1)/f, (h+f-1)/f
	small := make([]byte, sw*sh*ch)
	read := imgdecode.RowReader(img, ch)
	row := make([]byte, w*ch)
	acc := make([]uint32, sw*ch)
	for oy := 0; oy < sh; oy++ {
		clear(acc)
		y0, y1 := oy*f, min(h, oy*f+f)
		for y := y0; y < y1; y++ {
			read(y, row)
			for x := 0; x < w; x++ {
				o := (x >> shift) * ch
				for c := 0; c < ch; c++ {
					acc[o+c] += uint32(row[x*ch+c])
				}
			}
		}
		for ox := 0; ox < sw; ox++ {
			n := uint32((y1 - y0) * (min(w, ox*f+f) - ox*f))
			for c := 0; c < ch; c++ {
				small[(oy*sw+ox)*ch+c] = byte((acc[ox*ch+c] + n/2) / n)
			}
		}
	}
	tw, th, pix, err := imgdecode.PlaceRows(context.Background(), sw, sh, ch, orientation, func(y int, dst []byte) {
		copy(dst, small[y*sw*ch:(y+1)*sw*ch])
	})
	if err != nil {
		return nil, err
	}
	r := image.Rect(0, 0, tw, th)
	if ch == 1 {
		return &image.Gray{Pix: pix, Stride: tw, Rect: r}, nil
	}
	out := image.NewRGBA(r)
	for i, j := 0, 0; i < len(pix); i, j = i+3, j+4 {
		out.Pix[j], out.Pix[j+1], out.Pix[j+2], out.Pix[j+3] = pix[i], pix[i+1], pix[i+2], 255
	}
	return out, nil
}
