package raster

import "doclite/imaging/internal/parallel"

// Rotate 顺时针转 deg 度（0、90、180、270）。别的角度原样返回 r。
func Rotate(r *Raster, deg int) *Raster {
	w, h, ch := r.W, r.H, r.Ch
	// 目标图的 (X, Y) 取原图下标 base + X*sx + Y*sy 的像素（以像素计）：
	//   90  原图 (x, y) → (h−1−y, x)，所以 (X, Y) ← (Y, h−1−X)
	//   180 (X, Y) ← (w−1−X, h−1−Y)
	//   270 原图 (x, y) → (y, w−1−x)，所以 (X, Y) ← (w−1−Y, X)
	var base, sx, sy, ow, oh int
	switch deg {
	case 90:
		base, sx, sy, ow, oh = (h-1)*w, -w, 1, h, w
	case 180:
		base, sx, sy, ow, oh = h*w-1, -1, -w, w, h
	case 270:
		base, sx, sy, ow, oh = w-1, w, -1, h, w
	default:
		return r
	}
	out := New(ow, oh, ch)
	src, dst := r.Pix, out.Pix
	parallel.For(oh, parallel.MinRows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			p, o := base+y*sy, y*ow*ch
			if ch == 1 {
				for x := 0; x < ow; x++ {
					dst[o+x] = src[p]
					p += sx
				}
				continue
			}
			for x := 0; x < ow; x++ {
				q := p * 3
				dst[o], dst[o+1], dst[o+2] = src[q], src[q+1], src[q+2]
				o += 3
				p += sx
			}
		}
	})
	return out
}
