package ocr

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/internal/textdet"
)

// 坐标：结果、行的四个角都是给的图（存着的图按 EXIF 转正后）的像素。识别时的"框架"是给的图顺时针转了 rot 度（0、90、180、270）
// 之后的样子（内容转正后）：检测在框架里做（缩小的图转过再送进模型），排序、定阅读方向也在框架里，图本身不转。点是连续坐标
// （像素 (x, y) 占 [x, x+1)×[y, y+1)）。

// quad 是四个点。
type quad = [4][2]float64

// frameSize 是 w×h 的图转 rot 度之后的宽高。
func frameSize(w, h, rot int) (int, int) {
	if rot == 90 || rot == 270 {
		return h, w
	}
	return w, h
}

// toFrame 把 w×h 的图上的点换到它顺时针转 rot 度之后的图上。
func toFrame(p [2]float64, rot, w, h int) [2]float64 {
	x, y := p[0], p[1]
	switch rot {
	case 90:
		return [2]float64{float64(h) - y, x}
	case 180:
		return [2]float64{float64(w) - x, float64(h) - y}
	case 270:
		return [2]float64{y, float64(w) - x}
	}
	return p
}

// fromFrame 是 [toFrame] 反过来：w×h 的图转 rot 度之后的图上的点换回原图（w、h 是原图的）。
func fromFrame(p [2]float64, rot, w, h int) [2]float64 {
	fw, fh := frameSize(w, h, rot)
	return toFrame(p, (360-rot)%360, fw, fh)
}

// verticalRatio：框架里行的高 / 宽至少这么多算竖排（同 PaddleOCR：裁出来转 90° 再认）。
const verticalRatio = 1.5

// quadSize 是按左上、右上、右下、左下排的四个点的宽（上下两边长的大的）、高（左右两边长的大的）。
func quadSize(q quad) (float64, float64) {
	d := func(a, b [2]float64) float64 { return math.Hypot(a[0]-b[0], a[1]-b[1]) }
	return max(d(q[0], q[1]), d(q[3], q[2])), max(d(q[0], q[3]), d(q[1], q[2]))
}

// placed 是一行按框架的阅读方向排好的样子（[readingQuad]）：quad 是给的图上的四个点（左上、右上、右下、左下）；vertical 是这一行
// 在框架里是竖的；top 是框架里（按左上、右上、右下、左下排、竖排没转之前的）左上角，width、height 是框架里的宽高（[quadSize]）。
type placed struct {
	quad          quad
	vertical      bool
	top           [2]float64
	width, height float64
}

// readingQuad 是给的图（w×h）上一行的四个点按框架 rot 的阅读方向排好（左上、右上、右下、左下，换回给的图的坐标）；竖的行（框架里
// 高 ≥ verticalRatio 倍宽）从上往下读：框架里的右上、右下、左下、左上。
func readingQuad(pts quad, rot, w, h int) placed {
	var f quad
	for i, p := range pts {
		f[i] = toFrame(p, rot, w, h)
	}
	f = textdet.OrderCorners(f)
	p := placed{top: f[0]}
	p.width, p.height = quadSize(f)
	if p.height >= verticalRatio*p.width {
		f, p.vertical = quad{f[1], f[2], f[3], f[0]}, true
	}
	for i, q := range f {
		p.quad[i] = fromFrame(q, rot, w, h)
	}
	return p
}

// sortReading 按框架里的阅读顺序排行（同 PaddleOCR：先按左上角的 y、x 排，再把上下差不到半个行高、在左边的往前挪）。
// tops 是每行在框架里的左上角，heights 是框架里的行高；返回下标的顺序。
func sortReading(tops [][2]float64, heights []float64) []int {
	idx := make([]int, len(tops))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		return cmp.Or(cmp.Compare(tops[a][1], tops[b][1]), cmp.Compare(tops[a][0], tops[b][0]))
	})
	for i := 0; i+1 < len(idx); i++ {
		for j := i; j >= 0; j-- {
			a, b := idx[j], idx[j+1]
			if math.Abs(tops[b][1]-tops[a][1]) < 0.5*min(heights[a], heights[b]) && tops[b][0] < tops[a][0] {
				idx[j], idx[j+1] = b, a
				continue
			}
			break
		}
	}
	return idx
}
