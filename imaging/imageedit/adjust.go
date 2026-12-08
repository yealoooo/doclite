package imageedit

import (
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// 亮度、对比度（requirements 5.12）：在背景白化之后，整张统一查一张表（彩色的三个通道用同一张表），之后才转灰度、
// 二值化。表只取决于两个整数，全是整数运算：
//
//	对比度 c（−100～100）：以 128 为中心拉开或压缩，系数 k = (100 + 2c)/100（c ≥ 0，最大 3 倍）或 (100 + 0.8c)/100
//	  （c < 0，最小 0.2 倍）；
//	亮度 b（−100～100）：整体加 b × 1.28（最多 ±128）；
//	out = clamp(round((v − 128) × k) + 128 + round(b × 1.28), 0, 255)。
//
// 文档上纸面（约 240）在 128 的上面，所以加对比度时纸更白、字更黑；减对比度时都往 128 靠（发灰）。

// adjustLUT 是亮度 b、对比度 c 的查找表。
func adjustLUT(b, c int) *[256]byte {
	k := int64(500 + 10*c) // 系数 × 500：(100 + 2c)/100
	if c < 0 {
		k = int64(500 + 4*c) // (100 + 0.8c)/100
	}
	off := roundDiv(int64(b)*128, 100)
	var lut [256]byte
	for v := range lut {
		o := roundDiv(int64(v-128)*k, 500) + 128 + off
		lut[v] = byte(min(255, max(0, o)))
	}
	return &lut
}

// roundDiv 是 a / d 四舍五入（d > 0，负数按绝对值四舍五入）。
func roundDiv(a, d int64) int64 {
	if a < 0 {
		return -((-a + d/2) / d)
	}
	return (a + d/2) / d
}

// applyLUT 就地按表改每个字节（彩色的三个通道同一张表）。
func applyLUT(r *raster.Raster, lut *[256]byte) {
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		row := r.Pix[y0*r.W*r.Ch : y1*r.W*r.Ch]
		for i, v := range row {
			row[i] = lut[v]
		}
	})
}
