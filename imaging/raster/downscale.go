package raster

import (
	"math"

	"doclite/imaging/internal/parallel"
)

// FitLongEdge 是 w×h 缩到长边不超过 longEdge 的尺寸（四舍五入，至少 1；本来就不超过时不变）。
func FitLongEdge(w, h, longEdge int) (int, int) {
	long := max(w, h)
	if long <= longEdge {
		return w, h
	}
	return ScaleSize(w, h, float64(longEdge)/float64(long))
}

// ScaleSize 是 w×h 乘 f 之后的尺寸（四舍五入，至少 1）。
func ScaleSize(w, h int, f float64) (int, int) {
	return max(1, int(math.Round(float64(w)*f))), max(1, int(math.Round(float64(h)*f)))
}

// Downscale 把 r 缩小到 tw×th（不大于 r），按面积取平均：输出的每个像素是它覆盖的原图区域的平均值，权重是整数的
// 重叠长度，结果确定。先竖着把几行按权重累加，再横着累加。预览、比差异用。
func Downscale(r *Raster, tw, th int) *Raster {
	if tw >= r.W && th >= r.H {
		return r
	}
	ch := r.Ch
	xs, ys := spanList(r.W, tw), spanList(r.H, th)
	out := New(tw, th, ch)
	total := uint64(r.W) * uint64(r.H)
	stride := r.W * ch
	parallel.For(th, parallel.MinRows, func(y0, y1 int) {
		acc := make([]uint32, stride)
		for oy := y0; oy < y1; oy++ {
			clear(acc)
			sp := ys[oy]
			for k, wgt := range sp.w {
				row := r.Pix[(sp.first+k)*stride : (sp.first+k+1)*stride]
				for i, v := range row {
					acc[i] += uint32(v) * wgt
				}
			}
			o := oy * tw * ch
			for ox := 0; ox < tw; ox++ {
				sx := xs[ox]
				for c := 0; c < ch; c++ {
					var sum uint64
					for k, wgt := range sx.w {
						sum += uint64(acc[(sx.first+k)*ch+c]) * uint64(wgt)
					}
					out.Pix[o+ox*ch+c] = byte((sum + total/2) / total)
				}
			}
		}
	})
	return out
}

// span 是缩小后一个像素在原图一个方向上覆盖的范围：从 first 起的几个像素，各自的权重（重叠长度，合计 = 原图长度）。
type span struct {
	first int
	w     []uint32
}

// SpanBytes 是缩小时每个输出的行、列记录的一个 span 本身占的字节（first 加切片头；内存估算用）。
const SpanBytes = 32

// spanList：n 个像素缩成 m 个（m ≤ n）。原图第 i 个像素占 [i·m, (i+1)·m)，缩小后第 j 个占 [j·n, (j+1)·n)。权重一次分配到位
// （一共约 n + m 个，每个 4 字节）。
func spanList(n, m int) []span {
	out := make([]span, m)
	for j := range out {
		lo, hi := j*n, (j+1)*n
		first := lo / m
		sp := span{first: first, w: make([]uint32, 0, (hi+m-1)/m-first)}
		for i := first; i*m < hi; i++ {
			sp.w = append(sp.w, uint32(min(hi, (i+1)*m)-max(lo, i*m)))
		}
		out[j] = sp
	}
	return out
}

// DownscaleDarkest 把灰度图 r 缩到 tw×th（不大于 r）：每个像素是它覆盖的原图区域（同 [Downscale] 的 span）里最暗的，先竖着、再横着取。
// 不用缩小时原样返回 r。
func DownscaleDarkest(r *Raster, tw, th int) *Raster {
	if tw >= r.W && th >= r.H {
		return r
	}
	xs, ys := spanList(r.W, tw), spanList(r.H, th)
	out := New(tw, th, 1)
	parallel.For(th, parallel.MinRows, func(y0, y1 int) {
		col := make([]byte, r.W)
		for oy := y0; oy < y1; oy++ {
			sp := ys[oy]
			copy(col, r.Pix[sp.first*r.W:(sp.first+1)*r.W])
			for k := 1; k < len(sp.w); k++ {
				for x, v := range r.Pix[(sp.first+k)*r.W : (sp.first+k+1)*r.W] {
					col[x] = min(col[x], v)
				}
			}
			row := out.Pix[oy*tw : (oy+1)*tw]
			for ox := range row {
				sx := xs[ox]
				m := byte(255)
				for _, v := range col[sx.first : sx.first+len(sx.w)] {
					m = min(m, v)
				}
				row[ox] = m
			}
		}
	})
	return out
}
