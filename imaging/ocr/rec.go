package ocr

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// 识别（PP-OCRv6 rec 的 inference.yml，同 PaddleX 的 TextRecognition）：每行按四个角裁出来、缩到高 recHeight（宽按比例），
// 通道按 BGR，(v ÷ 255 − 0.5) ÷ 0.5，CHW；一批里按最宽的那行（至少 recMinWidth）补 0（归一化之后的 0，就是灰）。行按宽度排序
// 后成批（宽度差不多的放一批，补的少）。输出每个时间步各类的概率，CTC 贪心解码：取每步概率最大的类，连着一样的并成一个，去掉
// 空白；行的把握是每个字第一步的概率的平均（同 PaddleOCR）。

const (
	recHeight   = 48
	recMinWidth = 320  // rec_image_shape [3, 48, 320]：一批至少这么宽
	recMaxWidth = 4800 // 再宽的行（框不对：比如一条很长的横线）缩到这么宽
	// recMinScore：把握低于它的行不要（同 PaddleOCR 的 drop_score；多是噪点、线条认成的字）。
	recMinScore = 0.5
	// minLineSide：行的高（框架里的短边）不到这么多像素的不认。
	minLineSide = 4
)

// recLine 是一行的识别结果。
type recLine struct {
	text   string
	score  float64
	bounds []int
}

// recognizeQuads 认 img 上的几行（四个角按阅读方向排），结果和 quads 一一对应。按宽度排序后每批最多 e.opt.RecBatch 行。
func (e *Engine) recognizeQuads(ctx context.Context, img *raster.Raster, quads []quad) ([]recLine, error) {
	widths := make([]int, len(quads))
	order := make([]int, len(quads))
	for i, q := range quads {
		qw, qh := quadSize(q)
		widths[i] = min(recMaxWidth, max(1, int(math.Ceil(recHeight*qw/max(qh, 1)))))
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(widths[a], widths[b]) })
	out := make([]recLine, len(quads))
	for b0 := 0; b0 < len(order); b0 += e.opt.RecBatch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := order[b0:min(len(order), b0+e.opt.RecBatch)]
		bw := recMinWidth
		for _, i := range batch {
			bw = max(bw, widths[i])
		}
		plane := recHeight * bw
		in := make([]float32, len(batch)*3*plane)
		parallel.For(len(batch), 1, func(k0, k1 int) {
			for k := k0; k < k1; k++ {
				i := batch[k]
				cropInto(in[k*3*plane:(k+1)*3*plane], bw, img, quads[i], widths[i])
			}
		})
		probs, dims, err := e.rec.Run(in, []int64{int64(len(batch)), 3, recHeight, int64(bw)})
		if err != nil {
			return nil, fmt.Errorf("识别模型：%w", err)
		}
		if len(dims) != 3 || dims[0] != int64(len(batch)) || dims[2] != int64(len(e.dict)) {
			return nil, fmt.Errorf("识别模型的输出 %v 不对", dims)
		}
		steps, classes := int(dims[1]), int(dims[2])
		for k, i := range batch {
			out[i] = e.decode(probs[k*steps*classes:(k+1)*steps*classes], steps, classes, widths[i], bw)
		}
	}
	return out, nil
}

// cropInto 把 img 上 q 围住的一行（左上、右上、右下、左下）缩成 w×recHeight，按识别的预处理写进 dst（[3][recHeight][stride]，
// 右边没写的是 0）。每个输出像素取它在 q 里对应的那一小块的平均（缩小多的多取几个点，放大时双线性），出了图的当白色。
func cropInto(dst []float32, stride int, img *raster.Raster, q quad, w int) {
	qw, qh := quadSize(q)
	// 每个输出像素在原图上约 sx × sy 个像素：每个方向取 ceil 个点平均。
	nx := max(1, int(math.Ceil(qw/float64(w))))
	ny := max(1, int(math.Ceil(qh/recHeight)))
	plane := recHeight * stride
	for v := range recHeight {
		for u := range w {
			var sum [3]float64
			for j := range ny {
				t := (float64(v) + (float64(j)+0.5)/float64(ny)) / recHeight
				for i := range nx {
					s := (float64(u) + (float64(i)+0.5)/float64(nx)) / float64(w)
					x := (1-s)*(1-t)*q[0][0] + s*(1-t)*q[1][0] + s*t*q[2][0] + (1-s)*t*q[3][0]
					y := (1-s)*(1-t)*q[0][1] + s*(1-t)*q[1][1] + s*t*q[2][1] + (1-s)*t*q[3][1]
					c := bilinear(img, x, y)
					sum[0] += c[0]
					sum[1] += c[1]
					sum[2] += c[2]
				}
			}
			n := float64(nx * ny)
			for c := range 3 { // 通道按 B、G、R
				dst[c*plane+v*stride+u] = float32((sum[2-c]/n/255 - 0.5) / 0.5)
			}
		}
	}
}

// bilinear 是 img 上连续坐标 (x, y) 处的颜色（R、G、B；灰度三个一样）：按像素中心双线性插值，出了图的部分当白色。
func bilinear(img *raster.Raster, x, y float64) [3]float64 {
	fx, fy := x-0.5, y-0.5
	x0, y0 := int(math.Floor(fx)), int(math.Floor(fy))
	ax, ay := fx-float64(x0), fy-float64(y0)
	var out [3]float64
	for dy := range 2 {
		wy := ay
		if dy == 0 {
			wy = 1 - ay
		}
		for dx := range 2 {
			wx := ax
			if dx == 0 {
				wx = 1 - ax
			}
			wgt := wx * wy
			if wgt == 0 {
				continue
			}
			px, py := x0+dx, y0+dy
			if px < 0 || py < 0 || px >= img.W || py >= img.H {
				out[0] += 255 * wgt
				out[1] += 255 * wgt
				out[2] += 255 * wgt
				continue
			}
			i := (py*img.W + px) * img.Ch
			if img.Ch == 1 {
				v := float64(img.Pix[i]) * wgt
				out[0] += v
				out[1] += v
				out[2] += v
				continue
			}
			out[0] += float64(img.Pix[i]) * wgt
			out[1] += float64(img.Pix[i+1]) * wgt
			out[2] += float64(img.Pix[i+2]) * wgt
		}
	}
	return out
}

// decode 是一行的 CTC 贪心解码：probs 是 steps × classes 的概率；这一行宽 w 像素，整批宽 bw（右边补的不算）。
func (e *Engine) decode(probs []float32, steps, classes, w, bw int) recLine {
	type char struct {
		class      int
		first, end int // 时间步 [first, end]
		prob       float32
	}
	var chars []char
	prev := 0
	for t := range steps {
		row := probs[t*classes : (t+1)*classes]
		best := 0
		for k, p := range row {
			if p > row[best] {
				best = k
			}
		}
		switch {
		case best == 0:
		case best == prev:
			chars[len(chars)-1].end = t
		default:
			chars = append(chars, char{class: best, first: t, end: t, prob: row[best]})
		}
		prev = best
	}
	if len(chars) == 0 {
		return recLine{}
	}
	var text strings.Builder
	var sum float64
	centers := make([]float64, len(chars))
	for i, c := range chars {
		text.WriteString(e.dict[c.class])
		sum += float64(c.prob)
		// 中心：时间步 [first, end] 的中间，换成这一行宽度的比例（每步占整批宽度的 1/steps）。
		centers[i] = (float64(c.first+c.end) + 1) / 2 / float64(steps) * float64(bw) / float64(w)
	}
	return recLine{text: text.String(), score: sum / float64(len(chars)), bounds: charBounds(centers, w)}
}

// charBounds 是字的边界（千分位，n 个字 n+1 个数，不减）：相邻两个字的中心的中点；两头按字距的一半往外放（只有一个字时按一个
// 行高，按方块字算）。centers 是各字中心占行宽的比例，w 是行宽（像素，行高是 recHeight）。
func charBounds(centers []float64, w int) []int {
	n := len(centers)
	var half float64
	if n >= 2 {
		gaps := make([]float64, n-1)
		for i := range gaps {
			gaps[i] = centers[i+1] - centers[i]
		}
		half = raster.Median(gaps) / 2
	} else {
		half = float64(recHeight) / 2 / float64(w)
	}
	pos := make([]float64, n+1)
	pos[0] = centers[0] - half
	for i := 1; i < n; i++ {
		pos[i] = (centers[i-1] + centers[i]) / 2
	}
	pos[n] = centers[n-1] + half
	out := make([]int, n+1)
	for i, p := range pos {
		out[i] = int(math.Round(min(max(p, 0), 1) * 1000))
		if i > 0 && out[i] < out[i-1] {
			out[i] = out[i-1]
		}
	}
	return out
}
