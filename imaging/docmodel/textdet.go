package docmodel

// 文字检测模型（PP-OCRv6_tiny_det）：找出图上一行行字的位置（不认字），给出每行的旋转矩形。
//
// 预处理照模型自带的 models/text_det.yml：长边缩到 detLongEdge（本来不到就不缩），宽高各取最近的 32 的倍数（至少 32）
// → 通道按 BGR → 每个像素 ÷255、减均值、除标准差（yml 里的 ImageNet 值按 B、G、R 的次序用，同 PaddleOCR）→ CHW，输入
// [1, 3, H, W]。缩小按面积取平均（同方向模型）。灰度图三个通道一样。
//
// 输出是同样大小的概率图 [1, 1, H, W]（每个像素是字的概率）。后处理是 DB（[dbBoxes]）：概率 > dbThresh 的像素按 8 连通
// 分块 → 每块取最小外接旋转矩形 → 矩形里的平均概率 ≥ dbBoxThresh 才算 → 按 dbUnclip 往外扩（模型学的是缩进去的字芯）
// → 换回输入图的坐标。参数都是 yml 里的。

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/raster"
)

const (
	// detLongEdge：检测时长边缩到这么多像素（比过 640、736、960、1280：960 和 1280 的结果一样，960 快一倍；更小的
	// 在 300 dpi 的成绩单上字太小，行的方向不准）。
	detLongEdge = 960
	// detMinSide：短边不到这么多像素的图不测。
	detMinSide = 32
	// DB 后处理的参数（text_det.yml 的 PostProcess）。
	dbThresh      = 0.2
	dbBoxThresh   = 0.4
	dbUnclip      = 1.4
	dbMaxBoxes    = 3000
	dbMinSide     = 3 // 外接矩形的短边不到这么多（概率图的像素）不算
	detMultipleOf = 32
)

var (
	detMean = [3]float32{0.485, 0.456, 0.406} // 按 B、G、R
	detStd  = [3]float32{0.229, 0.224, 0.225}
)

// TextBoxes 找 img 上的字（[imageedit.Models]）：返回每行的旋转矩形，坐标是 img 的像素。模型不可用、图太小、出错时 ok 为
// false；没有字时 ok 为 true、没有框。
func (m *Models) TextBoxes(img *raster.Raster) ([]raster.TextBox, bool) {
	if m.Warm() != nil || img == nil || min(img.W, img.H) < detMinSide || (img.Ch != 1 && img.Ch != 3) {
		return nil, false
	}
	w, h := detSize(img.W, img.H)
	prob, dims, err := m.det.Run(detInput(img, w, h), []int64{1, 3, int64(h), int64(w)})
	if err != nil {
		m.log.Warn("文字检测模型出错", "err", err)
		return nil, false
	}
	if len(dims) != 4 || dims[0] != 1 || dims[1] != 1 || dims[2] != int64(h) || dims[3] != int64(w) {
		m.log.Warn("文字检测模型的输出不对", "dims", dims)
		return nil, false
	}
	boxes := dbBoxes(prob, w, h)
	sx, sy := float64(img.W)/float64(w), float64(img.H)/float64(h)
	for i := range boxes {
		boxes[i] = boxes[i].Scale(sx, sy)
	}
	return boxes, true
}

// detSize 是 w×h 的图送进模型的尺寸：长边缩到 detLongEdge（不放大），各取最近的 32 的倍数（至少 32）。
func detSize(w, h int) (int, int) {
	f := min(1, float64(detLongEdge)/float64(max(w, h)))
	round := func(v int) int {
		return max(detMultipleOf, int(math.Round(float64(v)*f/detMultipleOf))*detMultipleOf)
	}
	return round(w), round(h)
}

// detInput 是 img 缩到 w×h、预处理之后的输入（CHW，通道按 B、G、R）：每个输出像素是它在原图上覆盖的那块像素的平均
// （放大时就是最近的那个像素）。
func detInput(img *raster.Raster, w, h int) []float32 {
	span := func(i, src, dst int) (int, int) {
		a := i * src / dst
		return a, max(a+1, (i+1)*src/dst)
	}
	plane := w * h
	out := make([]float32, 3*plane)
	for y := 0; y < h; y++ {
		sy0, sy1 := span(y, img.H, h)
		for x := 0; x < w; x++ {
			sx0, sx1 := span(x, img.W, w)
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
				v := float32(sum[2-c]) / n / 255 // 第 c 个通道是 B、G、R
				out[c*plane+y*w+x] = (v - detMean[c]) / detStd[c]
			}
		}
	}
	return out
}

// dbBoxes 是 DB 后处理：w×h 的概率图上的字块的旋转矩形（概率图的坐标），按块在图上出现的先后（从上到下扫）排。
func dbBoxes(prob []float32, w, h int) []raster.TextBox {
	seen := make([]bool, w*h)
	var out []raster.TextBox
	var stack, comp []int32
	blocks := 0
	for start, p := range prob {
		if p <= dbThresh || seen[start] {
			continue
		}
		if blocks++; blocks > dbMaxBoxes {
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
					if j := ny*w + nx; prob[j] > dbThresh && !seen[j] {
						seen[j] = true
						stack = append(stack, int32(j))
					}
				}
			}
		}
		r, ok := minAreaRect(rowExtremes(comp, w))
		if !ok || min(r.w, r.h) < dbMinSide {
			continue
		}
		score := rectMean(prob, w, h, r)
		if score < dbBoxThresh {
			continue
		}
		// 往外扩：距离 = 面积 × dbUnclip / 周长（同 PaddleOCR 用多边形偏移再取外接矩形，对矩形就是四边各扩这么多）。
		d := r.w * r.h * dbUnclip / (2 * (r.w + r.h))
		r.w, r.h = r.w+2*d, r.h+2*d
		if min(r.w, r.h) < dbMinSide+2 {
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

// box 把矩形换成 [raster.TextBox]：四个角落在 [0, w]×[0, h] 里，按左上、右上、右下、左下排（同 PaddleOCR：按 x 分成
// 左右两对，每对里 y 小的在上）。
func (r rotRect) box(score, w, h float64) raster.TextBox {
	c := r.corners()
	for i := range c {
		c[i][0] = min(w, max(0, c[i][0]))
		c[i][1] = min(h, max(0, c[i][1]))
	}
	p := c[:]
	slices.SortStableFunc(p, func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	tl, bl := p[0], p[1]
	if bl[1] < tl[1] {
		tl, bl = bl, tl
	}
	tr, br := p[2], p[3]
	if br[1] < tr[1] {
		tr, br = br, tr
	}
	return raster.TextBox{Pts: [4][2]float64{tl, tr, br, bl}, Score: score}
}
