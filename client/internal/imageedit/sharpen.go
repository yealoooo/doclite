package imageedit

// 锐化（requirements 5.12，M14）：在灰度之后、二值化之前，USM（反锐化掩模）只做在亮度上：
//
//	Y 是亮度（灰度图就是像素；彩色按 0.299/0.587/0.114），B 是 Y 的高斯模糊（σ 按毫米定，按原图 DPI（没写按 300）和缩小的
//	比例换算成像素），d = Y − B；|d| ≤ 阈值的不动（纸面的颗粒、JPEG 的噪点不放大），阈值到 2 倍阈值之间逐渐加上，≥ 2 倍阈值的
//	整个加上：Y' = Y + 强度 × d。
//	再限制过冲：Y' 不超过 Y 的 3×3 邻域里最亮的（不比旁边的纸更白：不出白边，纠斜补白的角、涂白的框边上也不起线）；比 3×3
//	邻域里最暗的还暗的部分只留一半（模糊成灰色的细笔画能加深一些，粗笔画、红章的边上不起明显的黑圈）。
//	灰度图写 Y'；彩色图三个通道各加上 Y' − Y（同一个增量，色相基本不变，不出彩边）。
//
// 全是整数运算：高斯核在开头按 σ（取到 1/16 像素）算一次、换成和为 4096 的整数权重；横向、纵向两遍卷积都是整数，增量查表。
// 多线程只按行分工（每段先把它要的行横向模糊到自己的缓冲里，读的是不变的 Y 副本），所以同一组参数结果一样。
// 1 位黑白的原图（没开二值化时）不锐化：结果照样阈值成黑白，开不开一样。参数是在合成的公文扫描件上调的（M14-2c）。

import "math"

// sharpenLevel 是一档锐化：σ（毫米）、强度（/256）、阈值（亮度级）。
type sharpenLevel struct {
	sigmaMM   float64
	amount    int
	threshold int
}

// sharpenLevels 是各档的参数（300 dpi 时 σ 约 0.9、1.2、1.5 像素）。
var sharpenLevels = map[string]sharpenLevel{
	"small":  {sigmaMM: 0.08, amount: 192, threshold: 4}, // 强度 0.75
	"medium": {sigmaMM: 0.10, amount: 307, threshold: 4}, // 1.2
	"large":  {sigmaMM: 0.13, amount: 461, threshold: 5}, // 1.8
}

const (
	// sharpenDarkOver：比 3×3 邻域最暗的还暗的部分只留这么多（/256）。
	sharpenDarkOver = 128
	// sharpenBand：每段一次横向模糊的行数（缓冲是 (sharpenBand + 2·半径) 行 × 宽 × 2 字节）。
	sharpenBand = 64
	// sharpenMinSigma16：σ 不到 1/16 × 这个值像素（缩得很小的预览）时不锐化。
	sharpenMinSigma16 = 4
)

// sharpenKernel 是 σ（像素的 1/16）对应的一维高斯核：半径 ceil(3σ)，整数权重，和为 4096（误差补在中心）。
func sharpenKernel(s16 int) []int32 {
	sigma := float64(s16) / 16
	rad := max(1, int(math.Ceil(3*sigma)))
	f := make([]float64, rad+1)
	var sum float64
	for k := range f {
		f[k] = math.Exp(-float64(k*k) / (2 * sigma * sigma))
		if k == 0 {
			sum += f[k]
		} else {
			sum += 2 * f[k]
		}
	}
	w := make([]int32, 2*rad+1)
	var total int32
	for k := 1; k <= rad; k++ {
		v := int32(math.Round(f[k] / sum * 4096))
		w[rad+k], w[rad-k] = v, v
		total += 2 * v
	}
	w[rad] = 4096 - total
	return w
}

// sharpenLUT 是 d（×16，−4080～4080）→ 亮度的增量（已乘强度、过了阈值）。
func sharpenLUT(lv sharpenLevel) []int16 {
	lut := make([]int16, 2*4080+1)
	t16 := int64(lv.threshold) * 16
	for i := range lut {
		d := int64(i - 4080)
		a := d
		if a < 0 {
			a = -a
		}
		if a <= t16 {
			continue
		}
		// a ≥ 2t：a × 强度 / 256 / 16；t～2t：再乘 (a − t) / t（从 0 平滑地加上去）。
		num, den := a*int64(lv.amount), int64(4096)
		if a < 2*t16 {
			num, den = num*(a-t16), den*t16
		}
		v := (num + den/2) / den
		if d < 0 {
			v = -v
		}
		lut[i] = int16(v)
	}
	return lut
}

// sharpen 就地锐化 r（灰度或 RGB）：level 是档位，mm 是每毫米的像素数。
func sharpen(r *Raster, level string, mm float64) {
	lv, ok := sharpenLevels[level]
	if !ok || r.W < 3 || r.H < 3 {
		return
	}
	s16 := int(math.Round(lv.sigmaMM * mm * 16))
	if s16 < sharpenMinSigma16 {
		return
	}
	kernel := sharpenKernel(s16)
	rad := len(kernel) / 2
	lut := sharpenLUT(lv)
	w, h, ch := r.W, r.H, r.Ch

	// 亮度的副本（不变；各段横向模糊、取 3×3 的最小最大都读它）。
	y := make([]byte, w*h)
	if ch == 1 {
		copy(y, r.Pix)
	} else {
		parallelRows(h, func(y0, y1 int) {
			for i := y0 * w; i < y1*w; i++ {
				p := r.Pix[i*3 : i*3+3]
				y[i] = byte(lumaOf(p[0], p[1], p[2]))
			}
		})
	}
	clampRow := func(v int) int { return min(max(v, 0), h-1) }
	parallelRows(h, func(y0, y1 int) {
		buf := make([]uint16, (sharpenBand+2*rad)*w)
		acc := make([]int32, w)
		for b0 := y0; b0 < y1; b0 += sharpenBand {
			b1 := min(y1, b0+sharpenBand)
			// 横向：第 b0−rad 到 b1+rad−1 行（出图的行取最近的边上的行），结果 ×16。
			for k := 0; k < b1-b0+2*rad; k++ {
				src := y[clampRow(b0-rad+k)*w:][:w]
				dst := buf[k*w : (k+1)*w]
				for x := range dst {
					var s int32
					if x >= rad && x < w-rad {
						seg := src[x-rad : x+rad+1]
						for j, wt := range kernel {
							s += wt * int32(seg[j])
						}
					} else {
						for j, wt := range kernel {
							s += wt * int32(src[min(max(x+j-rad, 0), w-1)])
						}
					}
					dst[x] = uint16((s + 128) >> 8)
				}
			}
			// 纵向，再按增量改像素。
			for yy := b0; yy < b1; yy++ {
				clear(acc)
				base := yy - b0
				for j, wt := range kernel {
					row := buf[(base+j)*w : (base+j+1)*w]
					for x, v := range row {
						acc[x] += wt * int32(v)
					}
				}
				up, down := y[clampRow(yy-1)*w:][:w], y[clampRow(yy+1)*w:][:w]
				cur := y[yy*w:][:w]
				for x := 0; x < w; x++ {
					yv := int32(cur[x])
					b16 := (acc[x] + 2048) >> 12
					delta := int32(lut[yv*16-b16+4080])
					if delta == 0 {
						continue
					}
					xl, xr := max(x-1, 0), min(x+1, w-1)
					lo, hi := yv, yv
					for _, row := range [3][]byte{up, cur, down} {
						for _, v := range [3]byte{row[xl], row[x], row[xr]} {
							lo, hi = min(lo, int32(v)), max(hi, int32(v))
						}
					}
					ny := min(yv+delta, hi)
					if ny < lo {
						ny = max(0, lo-(lo-ny)*sharpenDarkOver/256)
					}
					if ny == yv {
						continue
					}
					i := yy*w + x
					if ch == 1 {
						r.Pix[i] = byte(ny)
						continue
					}
					dd := ny - yv
					p := r.Pix[i*3 : i*3+3]
					for c := range p {
						p[c] = byte(min(max(int32(p[c])+dd, 0), 255))
					}
				}
			}
		}
	})
}
