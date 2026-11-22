package docmodel

// 文档方向模型（PP-LCNet_x1_0_doc_ori）：整页分成 0、90、180、270 四类。
//
// 预处理照模型自带的 models/doc_ori.yml：短边缩到 256 → 中间裁 224×224 → 每个像素 ÷255、减均值、除标准差（ImageNet 的，
// 按 RGB）→ CHW，输入 [1, 3, 224, 224]。缩小用按面积取平均（官方用 OpenCV 的双线性；M18-1 在样本上比过，四个方向的结果
// 一样、概率差不到 0.01）。中间裁会丢掉长边两头的内容（A4 竖页上下各约 15%），照官方的做。通道按 RGB 还是 BGR，在样本上
// 结果一样（扫描件基本是灰的），用 RGB。灰度图三个通道一样。
//
// 输出是四类的概率（模型里带了 softmax）。类 k 的意思是"图现在被顺时针转了 k×90°"（M18-1 拿一张正的扫描件按四个方向各转
// 一次核对过），所以要顺时针再转 (4−k)×90° 才正。

import (
	"math"

	"doclite/client/internal/imageedit"
)

const (
	orientShort = 256
	orientCrop  = 224
	// orientMinSide：短边不到这么多像素的图不测（太小，看不出字）。
	orientMinSide = 64
)

var (
	orientMean = [3]float32{0.485, 0.456, 0.406}
	orientStd  = [3]float32{0.229, 0.224, 0.225}
)

// Orient 测 img 应该顺时针转多少度才正，conf 是模型给这个方向的概率（[imageedit.Models]）。模型不可用、图太小、出错时
// ok 为 false。
func (m *Models) Orient(img *imageedit.Raster) (int, float64, bool) {
	if m.Warm() != nil || img == nil || min(img.W, img.H) < orientMinSide || (img.Ch != 1 && img.Ch != 3) {
		return 0, 0, false
	}
	probs, _, err := m.orient.Run(orientInput(img), []int64{1, 3, orientCrop, orientCrop})
	if err != nil {
		m.log.Warn("方向模型出错", "err", err)
		return 0, 0, false
	}
	if len(probs) != 4 {
		m.log.Warn("方向模型的输出不对", "n", len(probs))
		return 0, 0, false
	}
	k := 0
	for i, p := range probs {
		if p > probs[k] {
			k = i
		}
	}
	return (4 - k) % 4 * 90, float64(probs[k]), true
}

// orientInput 是 img 预处理之后的输入（CHW）：只算短边缩到 256 之后中间那 224×224 块，每个输出像素是它在原图上覆盖的那块
// 像素的平均（放大时就是最近的那个像素）。
func orientInput(img *imageedit.Raster) []float32 {
	scale := float64(orientShort) / float64(min(img.W, img.H))
	w := int(math.Round(float64(img.W) * scale))
	h := int(math.Round(float64(img.H) * scale))
	x0, y0 := (w-orientCrop)/2, (h-orientCrop)/2
	// span 是缩小后的第 i 个像素在原图上覆盖的范围 [a, b)（至少一个像素）。
	span := func(i, src, dst int) (int, int) {
		a := i * src / dst
		return a, max(a+1, (i+1)*src/dst)
	}
	plane := orientCrop * orientCrop
	out := make([]float32, 3*plane)
	for y := 0; y < orientCrop; y++ {
		sy0, sy1 := span(y0+y, img.H, h)
		for x := 0; x < orientCrop; x++ {
			sx0, sx1 := span(x0+x, img.W, w)
			var sum [3]int
			for sy := sy0; sy < sy1; sy++ {
				row := img.Pix[(sy*img.W)*img.Ch:]
				for sx := sx0; sx < sx1; sx++ {
					if img.Ch == 1 {
						v := int(row[sx])
						sum[0] += v
						sum[1] += v
						sum[2] += v
						continue
					}
					p := row[sx*3 : sx*3+3]
					sum[0] += int(p[0])
					sum[1] += int(p[1])
					sum[2] += int(p[2])
				}
			}
			n := float32((sy1 - sy0) * (sx1 - sx0))
			for c := 0; c < 3; c++ {
				v := float32(sum[c]) / n / 255
				out[c*plane+y*orientCrop+x] = (v - orientMean[c]) / orientStd[c]
			}
		}
	}
	return out
}
