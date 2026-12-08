package imageedit

// 锐化（requirements 5.12）：在灰度之后、二值化之前，USM（反锐化掩模）只做在亮度上：
//
//	Y 是亮度（灰度图就是像素；彩色按 0.299/0.587/0.114），B 是 Y 的高斯模糊（σ 按毫米定，按原图 DPI（没写按 300，低于 200 的
//	按 200）和缩小的比例换算成像素），d = Y − B；|d| ≤ 阈值的不动（纸面的颗粒、JPEG 的噪点不放大），阈值到 2 倍阈值之间逐渐
//	加上，≥ 2 倍阈值的整个加上：Y' = Y + 强度 × d。
//	再限制过冲：Y' 不超过 Y 的 3×3 邻域里最亮的（不比旁边的纸更白，不出白边）；比 3×3 邻域里最暗的还暗的部分只在反差大的
//	地方留：最暗的不到最亮的 60% 时留一半（模糊成灰色的细笔画能加深一些，粗笔画、红章的边上不起明显的黑圈），超过 75% 时
//	不留（纸挨着涂白、纠斜和弯曲矫正补白的地方：纸比白的暗不到四分之一，加深就是一条暗线），之间按比例。
//	灰度图写 Y'；彩色图三个通道各加上 Y' − Y（同一个增量，色相基本不变，不出彩边）。
//
// DPI 的下限：标成 72、96 dpi 的扫描件（多半是软件的默认值）按 DPI 换算出的 σ 只有零点几像素，核几乎就是 [0, 1, 0]，锐化不起
// 作用；按 200 dpi 算时各档 σ 约 0.63、0.79、1.02 像素。200 dpi 及以上（含没写 DPI 的）不受影响。
//
// 全是整数运算：高斯核在开头按 σ（取到 1/16 像素）算一次、换成和为 4096 的整数权重；横向、纵向两遍卷积都是整数（抽头在外层，
// 对称的两个抽头一起乘；整数加法换顺序结果不变），增量查表。多线程只按行分工（每段先把它要的行横向模糊到自己的缓冲里，读的是
// 不变的 Y），所以同一组参数结果一样。
// 1 位黑白的原图不锐化（批量也不给这种页写锐化）。参数是在合成的公文扫描件上调的。

import (
	"math"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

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
	// sharpenDarkOver：比 3×3 邻域最暗的还暗的部分最多留这么多（/256）；sharpenRatioFull、sharpenRatioNone：3×3 最暗的
	// 不到最亮的 sharpenRatioFull/256 时留满，超过 sharpenRatioNone/256 时不留（见 [sharpenKeepDark]）。
	sharpenDarkOver  = 128
	sharpenRatioFull = 154 // 0.6
	sharpenRatioNone = 192 // 0.75
	// sharpenBand：每段一次横向模糊的行数（缓冲是 (sharpenBand + 2·半径) 行 × 宽 × 2 字节）。
	sharpenBand = 64
	// sharpenMinDPI：换算 σ 时 DPI 低于它的按它算（DPI 写得很低的图，见文件开头）。
	sharpenMinDPI = 200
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

// sharpen 锐化 r（灰度或 RGB），返回结果；没有要改的（档位不认识、图太小、σ 太小）时原样返回 r。dpi 是原图的 DPI（0 是
// 没写），scale 是缩小的比例（全尺寸是 1）。owned 为 false 时 r 不能改（例如预览缓存着的缩小图）。读 r 写新图：灰度图的
// 模糊、3×3 直接读 r 的像素（不另存一份亮度），结果写到新的一张；彩色图另算一份亮度，owned 时就地改，否则写到新的一张。
func sharpen(r *raster.Raster, owned bool, level string, dpi int, scale float64) *raster.Raster {
	lv, ok := sharpenLevels[level]
	if !ok || r.W < 3 || r.H < 3 {
		return r
	}
	s16 := sharpenSigma16(lv, dpi, scale)
	if s16 < sharpenMinSigma16 {
		return r
	}
	sh := &sharpener{w: r.W, h: r.H, kernel: sharpenKernel(s16), lut: sharpenLUT(lv)}
	out := r
	if r.Ch == 1 {
		sh.y = r.Pix
		out = raster.New(r.W, r.H, 1)
	} else {
		sh.y = make([]byte, r.W*r.H)
		parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
			for i := y0 * r.W; i < y1*r.W; i++ {
				p := r.Pix[i*3 : i*3+3]
				sh.y[i] = raster.Luma(p[0], p[1], p[2])
			}
		})
		if !owned {
			out = raster.New(r.W, r.H, 3)
		}
	}
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) { sh.rows(r, out, y0, y1) })
	return out
}

// sharpener 是一次锐化：亮度 y（w×h，不变；各段的模糊、3×3 都读它）、高斯核、增量表。
type sharpener struct {
	y      []byte
	w, h   int
	kernel []int32
	lut    []int16
}

// rows 算第 [y0, y1) 行：每 sharpenBand 行一段，先把这一段要的行（上下各多 rad 行，出图的取边上的行）横向模糊到 buf，
// 再逐行纵向模糊、按增量改像素（src 的像素 → dst）。
func (s *sharpener) rows(src, dst *raster.Raster, y0, y1 int) {
	w, rad := s.w, len(s.kernel)/2
	buf := make([]uint16, (min(sharpenBand, y1-y0)+2*rad)*w) // 这一段不到 sharpenBand 行时只要这么多（极宽、很矮的图）
	acc := make([]int32, w)
	for b0 := y0; b0 < y1; b0 += sharpenBand {
		b1 := min(y1, b0+sharpenBand)
		for k := 0; k < b1-b0+2*rad; k++ {
			s.blurRow(buf[k*w:(k+1)*w], s.row(b0-rad+k), acc)
		}
		for yy := b0; yy < b1; yy++ {
			s.blurColumn(acc, buf[(yy-b0)*w:])
			s.applyRow(src, dst, yy, acc)
		}
	}
}

// row 是亮度的第 y 行（出图的取最近的边上的行）。
func (s *sharpener) row(y int) []byte {
	y = min(max(y, 0), s.h-1)
	return s.y[y*s.w : (y+1)*s.w]
}

// blurRow 横向模糊一行：dst[x] = Σ 权重 × src（出图的取边上的像素）÷ 256，四舍五入（亮度 ×16）。acc 是 w 个的缓冲。
// 两边都在图内的部分按抽头累加（抽头在外层、x 在内层，对称的两个抽头一起乘），靠边的逐个算；整数加法，和逐个算的结果一样。
func (s *sharpener) blurRow(dst []uint16, src []byte, acc []int32) {
	k := s.kernel
	rad, w := len(k)/2, len(src)
	if lo, hi := rad, w-rad; lo < hi {
		a := acc[lo:hi]
		c := k[rad]
		for i, v := range src[lo:hi] {
			a[i] = c * int32(v)
		}
		for d := 1; d <= rad; d++ {
			wt := k[rad+d]
			l, r := src[lo-d:hi-d], src[lo+d:hi+d]
			l, r = l[:len(a)], r[:len(a)]
			for i := range a {
				a[i] += wt * (int32(l[i]) + int32(r[i]))
			}
		}
	}
	for x := 0; x < w; x++ {
		if x == rad && rad < w-rad {
			x = w - rad // 中间已经算过
		}
		var sum int32
		for j, wt := range k {
			sum += wt * int32(src[min(max(x+j-rad, 0), w-1)])
		}
		acc[x] = sum
	}
	for x, v := range acc[:w] {
		dst[x] = uint16((v + 128) >> 8)
	}
}

// blurColumn 纵向模糊：acc[x] = Σ 权重 × 第 j 行（buf 从这一行往上 rad 行起，依次 2·rad + 1 行，每行 w 个），对称的两行一起乘。
func (s *sharpener) blurColumn(acc []int32, buf []uint16) {
	k, w := s.kernel, s.w
	rad := len(k) / 2
	acc = acc[:w]
	c := k[rad]
	for x, v := range buf[rad*w : (rad+1)*w] {
		acc[x] = c * int32(v)
	}
	for d := 1; d <= rad; d++ {
		wt := k[rad+d]
		up, down := buf[(rad-d)*w:(rad-d+1)*w], buf[(rad+d)*w:(rad+d+1)*w]
		for x := range acc {
			acc[x] += wt * (int32(up[x]) + int32(down[x]))
		}
	}
}

// applyRow 按模糊的结果改第 yy 行：d = Y − B 查表得增量，限制过冲（见文件开头），灰度写 Y'，彩色三个通道加同一个 Y' − Y。
// src 的这一行 → dst（dst 就是 src 时就地改）。
func (s *sharpener) applyRow(src, dst *raster.Raster, yy int, acc []int32) {
	w, ch := s.w, src.Ch
	if dst != src {
		copy(dst.Pix[yy*w*ch:(yy+1)*w*ch], src.Pix[yy*w*ch:])
	}
	up, cur, down := s.row(yy-1), s.row(yy), s.row(yy+1)
	for x := 0; x < w; x++ {
		yv := int32(cur[x])
		b16 := (acc[x] + 2048) >> 12
		delta := int32(s.lut[yv*16-b16+4080])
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
			ny = max(0, lo-sharpenKeepDark(lo-ny, lo, hi))
		}
		if ny == yv {
			continue
		}
		i := yy*w + x
		if ch == 1 {
			dst.Pix[i] = byte(ny)
			continue
		}
		dd := ny - yv
		p, q := src.Pix[i*3:i*3+3], dst.Pix[i*3:i*3+3]
		for c := range q {
			q[c] = byte(min(max(int32(p[c])+dd, 0), 255))
		}
	}
}

// sharpenBuffers 是 w×h 的图按 level 锐化（全尺寸，dpi 是原图的）时各段的缓冲（[sharpener.rows]：横向模糊的
// (段的行数，最多 sharpenBand) + 2·半径 行，每个 2 字节，加一行累加，4 字节；最多 8 段同时）一共的字节，内存估算用（
// 极宽、很矮的图上它比图本身大得多）。不锐化时是 0。
func sharpenBuffers(w, h int, level string, dpi int) int64 {
	lv, ok := sharpenLevels[level]
	s16 := sharpenSigma16(lv, dpi, 1)
	if !ok || w < 3 || h < 3 || s16 < sharpenMinSigma16 {
		return 0
	}
	rad := int64(len(sharpenKernel(s16)) / 2)
	workers := parallel.MaxSegments(h)
	chunk := (int64(h) + workers - 1) / workers
	return workers * ((min(sharpenBand, chunk)+2*rad)*int64(w)*2 + 4*int64(w))
}

// sharpenSigma16 是这一档在图上的 σ（像素的 1/16）：σ（毫米）× 原图 DPI（没写按 300，低于 sharpenMinDPI 的按它）× 缩小的
// 比例，换成像素。
func sharpenSigma16(lv sharpenLevel, dpi int, scale float64) int {
	s := lv.sigmaMM * PxPerMM(dpi, scale)
	if dpi > 0 && dpi < sharpenMinDPI {
		s = lv.sigmaMM * PxPerMM(sharpenMinDPI, scale)
	}
	return int(math.Round(s * 16))
}

// sharpenKeepDark：比 3×3 最暗的 lo 还暗了 over 的像素留下多少（3×3 最亮的是 hi）。反差大（lo 不到 hi 的
// sharpenRatioFull/256：字、模糊成灰的细笔画）留 sharpenDarkOver/256；反差小（lo 超过 hi 的 sharpenRatioNone/256：纸挨着涂白、
// 补白的地方，浅色的纸纹）不留；之间按比例。
func sharpenKeepDark(over, lo, hi int32) int32 {
	num := int64(hi)*sharpenRatioNone - int64(lo)*256
	den := int64(hi) * (sharpenRatioNone - sharpenRatioFull)
	switch {
	case num <= 0:
		return 0
	case num >= den:
		return over * sharpenDarkOver / 256
	}
	return int32(int64(over) * sharpenDarkOver * num / (256 * den))
}
