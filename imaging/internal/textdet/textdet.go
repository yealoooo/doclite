// Package textdet 是 PP-OCR 文字检测模型（DB 系列）共用的前后处理（只给 imaging 自己用）：修图的 tiny 检测（docmodel）和识别的
// medium 检测（ocr）用同一套，只是参数不同。
//
// 预处理（[Input]，照模型的 inference.yml）：缩到 [Size] 定的尺寸（按面积取平均），通道按 BGR → 每个像素 ÷255、减均值、除标准差
// （ImageNet 的值按 B、G、R 的次序用，同 PaddleOCR）→ CHW。灰度图三个通道一样。
//
// 后处理 DB（[Boxes]）：概率 > Thresh 的像素按 8 连通分块 → 每块取最小外接旋转矩形 → 矩形里的平均概率 ≥ BoxThresh 才算 →
// 按 Unclip 往外扩（模型学的是缩进去的字芯）。自己写的，没引入代码。
package textdet

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// Mean、Std 是归一化用的均值、标准差（ImageNet 的；第 c 个输出通道用第 c 个：文字检测按 B、G、R 的次序用，方向模型按 R、G、B）。
var (
	Mean = [3]float32{0.485, 0.456, 0.406}
	Std  = [3]float32{0.229, 0.224, 0.225}
)

// multipleOf：送进模型的宽高取它的倍数。
const multipleOf = 32

// Size 是 w×h 的图送进模型的尺寸：长边缩到 longEdge（不放大），各取最近的 32 的倍数（至少 32）。
func Size(w, h, longEdge int) (int, int) {
	f := min(1, float64(longEdge)/float64(max(w, h)))
	round := func(v int) int {
		return max(multipleOf, int(math.Round(float64(v)*f/multipleOf))*multipleOf)
	}
	return round(w), round(h)
}

// Input 是 img（1 或 3 通道）缩到 w×h、预处理之后的输入（CHW，通道按 B、G、R；[Window] 的整张）。
func Input(img *raster.Raster, w, h int) []float32 { return Window(img, w, h, 0, 0, w, h, true) }

// Window 是 img（1 或 3 通道）缩到 w×h 之后 (x0, y0) 起的 cw×chh 一块（只算这一块）预处理之后的输入（CHW）：每个输出像素是它在
// 原图上覆盖的那块像素的平均（放大时就是最近的那个像素），÷255、减 [Mean]、除 [Std]；bgr 时通道按 B、G、R（文字检测），否则按
// R、G、B（方向模型，docmodel）。灰度图三个通道一样。按行并行，结果和分几段无关。
func Window(img *raster.Raster, w, h, x0, y0, cw, chh int, bgr bool) []float32 {
	span := func(i, src, dst int) (int, int) {
		a := i * src / dst
		return a, max(a+1, (i+1)*src/dst)
	}
	plane := cw * chh
	out := make([]float32, 3*plane)
	parallel.For(chh, 16, func(r0, r1 int) {
		for y := r0; y < r1; y++ {
			sy0, sy1 := span(y0+y, img.H, h)
			for x := 0; x < cw; x++ {
				sx0, sx1 := span(x0+x, img.W, w)
				var sum [3]int // R、G、B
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
					src := c
					if bgr {
						src = 2 - c
					}
					v := float32(sum[src]) / n / 255
					out[c*plane+y*cw+x] = (v - Mean[c]) / Std[c]
				}
			}
		}
	})
	return out
}

// Params 是 DB 后处理的参数（模型的 inference.yml 的 PostProcess，或调用方自己定的）。
type Params struct {
	Thresh    float64 // 概率大于它的像素算字
	BoxThresh float64 // 框里的平均概率至少这么多才算
	Unclip    float64 // 往外扩的比例：距离 = 面积 × Unclip / 周长
	MaxBoxes  int     // 最多这么多块
}

// minSide：外接矩形的短边不到这么多（概率图的像素）不算。
const minSide = 3

// Boxes 是 DB 后处理（参数 p）：w×h 的概率图上的字块的旋转矩形（概率图的坐标），按块在图上出现的先后（从上到下扫）排。
func Boxes(prob []float32, w, h int, p Params) []raster.TextBox {
	seen := make([]bool, w*h)
	var out []raster.TextBox
	var stack, comp []int32
	blocks := 0
	thresh := float32(p.Thresh)
	for start, v := range prob {
		if v <= thresh || seen[start] {
			continue
		}
		if blocks++; blocks > p.MaxBoxes {
			break
		}
		// 8 连通的一块（直接在概率图上走，不先转成掩码再用 raster.EachBlob：起点的判断是"不 ≤ 门槛"，NaN 的像素也能当起点，
		// 换成掩码后结果会不一样）。
		comp, stack = comp[:0], append(stack[:0], int32(start))
		seen[start] = true
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			comp = append(comp, int32(i))
			x, y := i%w, i/w
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					if j := ny*w + nx; prob[j] > thresh && !seen[j] {
						seen[j] = true
						stack = append(stack, int32(j))
					}
				}
			}
		}
		r, ok := minAreaRect(rowExtremes(comp, w))
		if !ok || min(r.w, r.h) < minSide {
			continue
		}
		score := rectMean(prob, w, h, r)
		if score < p.BoxThresh {
			continue
		}
		// 往外扩：距离 = 面积 × Unclip / 周长（同 PaddleOCR 用多边形偏移再取外接矩形，对矩形就是四边各扩这么多）。
		d := r.w * r.h * p.Unclip / (2 * (r.w + r.h))
		r.w, r.h = r.w+2*d, r.h+2*d
		if min(r.w, r.h) < minSide+2 {
			continue
		}
		out = append(out, r.box(score, float64(w), float64(h)))
	}
	return out
}

// rowExtremes 是一块像素（下标）每行最左、最右的像素中心（像素 (x, y) 占 [x, x+1)×[y, y+1)，中心是 (x+½, y+½)）：
// 凸包只取决于它们。
func rowExtremes(comp []int32, w int) [][2]float64 {
	y0, y1 := math.MaxInt, -1
	for _, i := range comp {
		y := int(i) / w
		y0, y1 = min(y0, y), max(y1, y)
	}
	lo := make([]int, y1-y0+1)
	hi := make([]int, y1-y0+1)
	for k := range lo {
		lo[k], hi[k] = math.MaxInt, -1
	}
	for _, i := range comp {
		x, k := int(i)%w, int(i)/w-y0
		lo[k], hi[k] = min(lo[k], x), max(hi[k], x)
	}
	pts := make([][2]float64, 0, 2*len(lo))
	for k := range lo {
		cy := float64(y0+k) + 0.5
		pts = append(pts, [2]float64{float64(lo[k]) + 0.5, cy})
		if hi[k] != lo[k] {
			pts = append(pts, [2]float64{float64(hi[k]) + 0.5, cy})
		}
	}
	return pts
}

// rotRect 是旋转矩形：中心 (cx, cy)，沿单位向量 (ux, uy) 长 w、沿它的法向 (−uy, ux) 长 h。
type rotRect struct {
	cx, cy, ux, uy, w, h float64
}

// minAreaRect 是点集的最小外接旋转矩形（凸包上逐条边试，矩形的一条边和凸包的某条边重合）。点都在一条线上时 ok 为 false。
func minAreaRect(pts [][2]float64) (rotRect, bool) {
	hull := convexHull(pts)
	if len(hull) < 3 {
		return rotRect{}, false
	}
	best, area := rotRect{}, math.Inf(1)
	for i := range hull {
		a, b := hull[i], hull[(i+1)%len(hull)]
		ex, ey := b[0]-a[0], b[1]-a[1]
		n := math.Hypot(ex, ey)
		if n == 0 {
			continue
		}
		ux, uy := ex/n, ey/n
		u0, u1, v0, v1 := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, p := range hull {
			u := p[0]*ux + p[1]*uy
			v := -p[0]*uy + p[1]*ux
			u0, u1, v0, v1 = min(u0, u), max(u1, u), min(v0, v), max(v1, v)
		}
		if s := (u1 - u0) * (v1 - v0); s < area {
			cu, cv := (u0+u1)/2, (v0+v1)/2
			area = s
			best = rotRect{cx: cu*ux - cv*uy, cy: cu*uy + cv*ux, ux: ux, uy: uy, w: u1 - u0, h: v1 - v0}
		}
	}
	return best, area > 0
}

// convexHull 是凸包（Andrew 单调链，逆时针，不含共线的点）。
func convexHull(pts [][2]float64) [][2]float64 {
	p := slices.Clone(pts)
	slices.SortFunc(p, func(a, b [2]float64) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	p = slices.Compact(p)
	if len(p) < 3 {
		return p
	}
	cross := func(o, a, b [2]float64) float64 {
		return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0])
	}
	hull := make([][2]float64, 0, 2*len(p))
	for _, q := range p {
		for len(hull) >= 2 && cross(hull[len(hull)-2], hull[len(hull)-1], q) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, q)
	}
	lower := len(hull) + 1
	for i := len(p) - 2; i >= 0; i-- {
		q := p[i]
		for len(hull) >= lower && cross(hull[len(hull)-2], hull[len(hull)-1], q) <= 0 {
			hull = hull[:len(hull)-1]
		}
		hull = append(hull, q)
	}
	return hull[:len(hull)-1]
}

// corners 是矩形的四个角（没排序）。
func (r rotRect) corners() [4][2]float64 {
	hx, hy := r.ux*r.w/2, r.uy*r.w/2  // 沿 u 的半边
	vx, vy := -r.uy*r.h/2, r.ux*r.h/2 // 沿法向的半边
	return [4][2]float64{
		{r.cx - hx - vx, r.cy - hy - vy},
		{r.cx + hx - vx, r.cy + hy - vy},
		{r.cx + hx + vx, r.cy + hy + vy},
		{r.cx - hx + vx, r.cy - hy + vy},
	}
}

// rectMean 是矩形里（像素中心落在里面的）概率的平均。
func rectMean(prob []float32, w, h int, r rotRect) float64 {
	c := r.corners()
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range c {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	var sum float64
	n := 0
	for y := max(0, int(math.Floor(y0))); y <= min(h-1, int(math.Ceil(y1))); y++ {
		for x := max(0, int(math.Floor(x0))); x <= min(w-1, int(math.Ceil(x1))); x++ {
			dx, dy := float64(x)+0.5-r.cx, float64(y)+0.5-r.cy
			u, v := dx*r.ux+dy*r.uy, -dx*r.uy+dy*r.ux
			if math.Abs(u) <= r.w/2+1e-9 && math.Abs(v) <= r.h/2+1e-9 {
				sum += float64(prob[y*w+x])
				n++
			}
		}
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

// box 把矩形换成 [raster.TextBox]：四个角落在 [0, w]×[0, h] 里，按左上、右上、右下、左下排（[OrderCorners]）。
func (r rotRect) box(score, w, h float64) raster.TextBox {
	c := r.corners()
	for i := range c {
		c[i][0] = min(w, max(0, c[i][0]))
		c[i][1] = min(h, max(0, c[i][1]))
	}
	return raster.TextBox{Pts: OrderCorners(c), Score: score}
}

// OrderCorners 把四个点按左上、右上、右下、左下排（同 PaddleOCR：按 x 分成左右两对，每对里 y 小的在上）。
func OrderCorners(q [4][2]float64) [4][2]float64 {
	slices.SortStableFunc(q[:], func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	tl, bl := q[0], q[1]
	if bl[1] < tl[1] {
		tl, bl = bl, tl
	}
	tr, br := q[2], q[3]
	if br[1] < tr[1] {
		tr, br = br, tr
	}
	return [4][2]float64{tl, tr, br, bl}
}

// Enclose 是点集的最小外接旋转矩形（四个角按左上、右上、右下、左下排，不夹到图里），Score 不填。点都在一条线上时 ok 为 false。
// 识别把分块检测时被块边切开的一行并起来用。
func Enclose(pts [][2]float64) (raster.TextBox, bool) {
	r, ok := minAreaRect(pts)
	if !ok {
		return raster.TextBox{}, false
	}
	return r.box(0, math.Inf(1), math.Inf(1)), true
}
