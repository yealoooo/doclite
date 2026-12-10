package imageedit

// 纸边（settings.edge，一键处理用，M29-1；用户 2026-12-11：保留原貌优先，纸色不刷白）：在裁好的图上（擦除、裁剪、书脊阴影之后）
//
//  1. 纸边外补纸色：去黑边只能裁成矩形，纸边斜、不齐时剩下的黑三角、细黑线、贴着纸边的灰带，补成这一页纸自己的颜色
//     （每条边按段取纸边往里一点的纸色，黄纸补黄）；
//  2. 页边往纸色提亮：纸边往里一圈（短边的 edgeBand‰）里不是墨的地方往纸色提亮，越靠纸边越多、到圈的里沿不动（复印的灰边、
//     碳粉道、边上的阴影都淡下去，和原纸连着过渡）；顺着纸边的黑道、贴着纸边的块、零星的点提满。墨（字、表格线、印章、手写）
//     是比局部背景明显暗的连通块，保住不动。纸色在页面中间取。
//
// 分析在长边 edgeLong 的缩小图上做（预览、全尺寸缩到同样大小，判断一样），全尺寸的像素按所在的缩小图格子取结果。全是整数运算，
// 同一张图结果逐字节一样。纸面太暗（照片、深色图）时只补纯黑；纸边外合起来太大（找错了）时不补；1 位黑白的图只补纸边外。

import (
	"slices"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	// edgeLong：分析用的缩小图的长边。
	edgeLong = 1200
	// edgeDarkPaper：纸面亮度低于它（照片、夜景、深色的图）时只补纯黑（亮度 < edgeBlack）、不提亮。
	edgeDarkPaper = 140
	edgeBlack     = 50
	// edgeOutside：纸边外是比纸面亮度暗 (100 − edgeOutside)% 以上、和图边连着的（图边先跳过最多短边 1% 的亮框）。
	edgeOutside = 70
	// edgeRise：纸边外往里走到亮回纸面的 edgeRise%（纸边上过渡的灰）。
	edgeRise = 85
	// edgeMaxDepth：一条边的纸边外最深占这一边的百分之几；edgeMaxArea：纸边外合起来超过面积的这个百分比时算找错了，不补。
	edgeMaxDepth = 20
	edgeMaxArea  = 25
	// edgeBand：页边一圈的宽度（短边的千分之几）。
	edgeBand = 80
	// edgeInk：墨是比局部背景（最大值滤波滤掉字、再平均）暗 (100 − edgeInk)% 以上的连通块。
	edgeInk = 72
	// 顺着纸边的黑道：沿边至少这一边的 edgeStreakAlong%，横着最宽短边的 edgeStreakAcross‰，八成以上在页边一圈里。
	edgeStreakAlong  = 4
	edgeStreakAcross = 12
	// edgeSeg：取纸边外补的纸色时，缩小图上几条线一段。
	edgeSeg = 8
)

// edgeMap 是缩小图上每个格子的结果：fill 是纸边外（补成 fillColor 那一段的纸色，side 是哪条边），否则 weight（2^16 = 提满）
// 是往 target 提亮多少。
type edgeMap struct {
	w, h      int
	side      []int8 // −1：在纸里
	seg       []int32
	weight    []uint32
	target    [][3]uint8
	fillColor [4][][3]uint8
}

// edgeClean 是 [Env.Render] 里纸边这一步：r 是书脊阴影之后的图，owned 是能不能就地改；没有要改的时原样返回 r。
func edgeClean(r *raster.Raster, owned, bilevel bool) *raster.Raster {
	m, ok := analyzeEdge(r, bilevel)
	if !ok {
		return r
	}
	if !owned {
		r = r.Clone()
	}
	m.apply(r)
	return r
}

// edgeSmall 是分析用的缩小图：亮度和（彩色时）颜色。
type edgeSmall struct {
	w, h int
	L    []uint8
	img  *raster.Raster
}

func shrinkEdge(r *raster.Raster) edgeSmall {
	tw, th := previewSize(r.W, r.H, edgeLong)
	img := raster.Downscale(r, tw, th)
	s := edgeSmall{w: img.W, h: img.H, L: make([]uint8, img.W*img.H), img: img}
	for i := range s.L {
		if img.Ch == 1 {
			s.L[i] = img.Pix[i]
		} else {
			s.L[i] = raster.Luma(img.Pix[3*i], img.Pix[3*i+1], img.Pix[3*i+2])
		}
	}
	return s
}

func analyzeEdge(r *raster.Raster, bilevel bool) (*edgeMap, bool) {
	if r.W < 16 || r.H < 16 {
		return nil, false
	}
	s := shrinkEdge(r)
	P := edgePaper(s)
	dark := P < edgeDarkPaper
	t := P * edgeOutside / 100
	if dark {
		t = edgeBlack
	}
	out := edgeOutsideMask(s, t)
	var depth [4][]int
	area := 0
	for side := range 4 {
		depth[side] = edgeDepth(s, out, P, side)
	}
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			if edgeSideOf(s.w, s.h, depth, x, y) >= 0 {
				area++
			}
		}
	}
	if area*100 > s.w*s.h*edgeMaxArea {
		return nil, false
	}
	paper := edgePaperColor(s, P)
	m := &edgeMap{w: s.w, h: s.h, side: make([]int8, s.w*s.h), seg: make([]int32, s.w*s.h),
		weight: make([]uint32, s.w*s.h), target: make([][3]uint8, s.w*s.h)}
	any := area > 0
	for side := range 4 {
		m.fillColor[side] = edgeFillColors(s, depth[side], side, P, paper)
	}
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			i := y*s.w + x
			side := edgeSideOf(s.w, s.h, depth, x, y)
			m.side[i] = int8(side)
			if side >= 0 {
				pos := y
				if side == 1 || side == 3 {
					pos = x
				}
				m.seg[i] = int32(pos / edgeSeg)
			}
		}
	}
	if !dark && !bilevel {
		any = edgeMargins(s, depth, P, paper, m) || any
	}
	return m, any
}

// edgePaper 是纸面亮度：中间 60%（四周各去 20%）的 80 分位。
func edgePaper(s edgeSmall) int {
	var hist [256]int
	n := 0
	for y := s.h / 5; y < s.h*4/5; y++ {
		for x := s.w / 5; x < s.w*4/5; x++ {
			hist[s.L[y*s.w+x]]++
			n++
		}
	}
	k, acc := n*80/100, 0
	for v := range 256 {
		acc += hist[v]
		if acc > k {
			return v
		}
	}
	return 255
}

// edgeOutsideMask：比 t 暗、和图边连着的格子（图边一圈 frame 宽里暗的都当起点，跳过亮框）。
func edgeOutsideMask(s edgeSmall, t int) []bool {
	o := make([]bool, s.w*s.h)
	frame := max(2, min(s.w, s.h)/100)
	var q []int
	push := func(i int) {
		if !o[i] && int(s.L[i]) < t {
			o[i] = true
			q = append(q, i)
		}
	}
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			if x < frame || y < frame || x >= s.w-frame || y >= s.h-frame {
				push(y*s.w + x)
			}
		}
	}
	for len(q) > 0 {
		i := q[len(q)-1]
		q = q[:len(q)-1]
		x, y := i%s.w, i/s.w
		if x > 0 {
			push(i - 1)
		}
		if x < s.w-1 {
			push(i + 1)
		}
		if y > 0 {
			push(i - s.w)
		}
		if y < s.h-1 {
			push(i + s.w)
		}
	}
	return o
}

// edgeAt：side 0 左、1 上、2 右、3 下；第 l 条线（左右是行，上下是列）离图边 k 的格子。
func edgeAt(w, h, side, l, k int) int {
	switch side {
	case 0:
		return l*w + k
	case 2:
		return l*w + (w - 1 - k)
	case 1:
		return k*w + l
	default:
		return (h-1-k)*w + l
	}
}

// edgeDepth 是一条边上每条线的纸边外深度（格子）：从图边往里数纸边外（中间允许不超过 frame 的空隙），再往里走到亮回纸面的
// edgeRise%；最后按线数 3% 的窗口取滑动中位数（表格线漏进去的尖去掉）。
func edgeDepth(s edgeSmall, o []bool, P, side int) []int {
	lines, length := s.h, s.w
	if side == 1 || side == 3 {
		lines, length = s.w, s.h
	}
	maxD := length * edgeMaxDepth / 100
	frame := max(2, min(s.w, s.h)/100)
	d := make([]int, lines)
	for l := range lines {
		last, gap := -1, 0
		for k := 0; k < maxD; k++ {
			if o[edgeAt(s.w, s.h, side, l, k)] {
				last, gap = k, 0
			} else if gap++; gap > frame {
				break
			}
		}
		e := last + 1
		if e > 0 {
			for e < maxD && int(s.L[edgeAt(s.w, s.h, side, l, e)])*100 < P*edgeRise {
				e++
			}
		}
		d[l] = e
	}
	win := max(3, lines*3/100)
	out := make([]int, lines)
	buf := make([]int, 0, 2*win+1)
	for l := range lines {
		buf = append(buf[:0], d[max(0, l-win):min(lines, l+win+1)]...)
		slices.Sort(buf)
		out[l] = buf[len(buf)/2]
	}
	return out
}

// edgeDists 是 (x, y) 离四条纸边的格数（负数：在那条边的纸边外）。有纸边外的边多算一格（纸边上的过渡）。
func edgeDists(w, h int, depth [4][]int, x, y int) [4]int {
	e := func(v int) int {
		if v > 0 {
			return v + 1
		}
		return 0
	}
	return [4]int{x - e(depth[0][y]), y - e(depth[1][x]), (w - 1 - x) - e(depth[2][y]), (h - 1 - y) - e(depth[3][x])}
}

// edgeSideOf：(x, y) 在哪条边的纸边外（−1：在纸里）；在几条边的纸边外时取离得最近的那条。
func edgeSideOf(w, h int, depth [4][]int, x, y int) int {
	ds := edgeDists(w, h, depth, x, y)
	side, best := -1, 0
	for k, d := range ds {
		if d < 0 && d < best {
			side, best = k, d
		}
	}
	return side
}

// edgeDist：(x, y) 在纸里时离最近的纸边几格、是哪条边。
func edgeDist(w, h int, depth [4][]int, x, y int) (side, d int) {
	ds := edgeDists(w, h, depth, x, y)
	side, d = 0, ds[0]
	for k := 1; k < 4; k++ {
		if ds[k] < d {
			side, d = k, ds[k]
		}
	}
	return side, d
}

func edgePixel(img *raster.Raster, i int) [3]int {
	if img.Ch == 1 {
		v := int(img.Pix[i])
		return [3]int{v, v, v}
	}
	return [3]int{int(img.Pix[3*i]), int(img.Pix[3*i+1]), int(img.Pix[3*i+2])}
}

// edgePaperColor 是纸色：中间 60% 里亮度在纸面的 90%～105% 的格子的平均；没有时是纸面亮度的灰。
func edgePaperColor(s edgeSmall, P int) [3]uint8 {
	var sum [3]int
	n := 0
	for y := s.h / 5; y < s.h*4/5; y++ {
		for x := s.w / 5; x < s.w*4/5; x++ {
			i := y*s.w + x
			if l := int(s.L[i]); l*100 >= P*90 && l*100 <= P*105 {
				c := edgePixel(s.img, i)
				sum[0], sum[1], sum[2] = sum[0]+c[0], sum[1]+c[1], sum[2]+c[2]
				n++
			}
		}
	}
	if n == 0 {
		return [3]uint8{uint8(P), uint8(P), uint8(P)}
	}
	return [3]uint8{uint8(sum[0] / n), uint8(sum[1] / n), uint8(sum[2] / n)}
}

// edgeFillColors 是一条边每段（edgeSeg 条线）纸边外补的纸色：纸边往里短边 2%～5% 那一条里亮度在纸面 88%～108% 的格子的平均，
// 不到 5 个时用整页的纸色（黄纸补黄、边上颜色不一样的跟着边走）。
func edgeFillColors(s edgeSmall, depth []int, side, P int, paper [3]uint8) [][3]uint8 {
	short := min(s.w, s.h)
	in0, in1 := short*20/1000+1, short*50/1000+2
	n := (len(depth) + edgeSeg - 1) / edgeSeg
	out := make([][3]uint8, n)
	length := s.w
	if side == 1 || side == 3 {
		length = s.h
	}
	for g := range n {
		var sum [3]int
		cnt := 0
		for l := g * edgeSeg; l < min(len(depth), (g+1)*edgeSeg); l++ {
			for k := depth[l] + in0; k < min(length, depth[l]+in1); k++ {
				i := edgeAt(s.w, s.h, side, l, k)
				if v := int(s.L[i]); v*100 >= P*88 && v*100 <= P*108 {
					c := edgePixel(s.img, i)
					sum[0], sum[1], sum[2] = sum[0]+c[0], sum[1]+c[1], sum[2]+c[2]
					cnt++
				}
			}
		}
		if cnt < 5 {
			out[g] = paper
		} else {
			out[g] = [3]uint8{uint8(sum[0] / cnt), uint8(sum[1] / cnt), uint8(sum[2] / cnt)}
		}
	}
	return out
}

// edgeMargins 填页边一圈的提亮（m.weight、m.target）：墨的连通块分成要保住的和要提满的（顺着纸边的黑道、贴着纸边的块、
// 零星的点），其余的格子按离纸边的远近提亮。有要改的返回 true。
func edgeMargins(s edgeSmall, depth [4][]int, P int, paper [3]uint8, m *edgeMap) bool {
	w, h := s.w, s.h
	short := min(w, h)
	band := max(3, short*edgeBand/1000)
	rad := max(2, short/100)
	bg := boxBlurU8(maxFilterU8(s.L, w, h, rad), w, h, rad)
	inPaper := func(i int) bool { return m.side[i] < 0 }
	ink := func(i int) bool { return inPaper(i) && int(s.L[i])*100 < int(bg[i])*edgeInk }
	protect := make([]bool, w*h)
	force := make([]bool, w*h)
	mark := func(dst []bool, x0, y0, x1, y1 int) {
		for y := max(0, y0); y <= min(h-1, y1); y++ {
			for x := max(0, x0); x <= min(w-1, x1); x++ {
				dst[y*w+x] = true
			}
		}
	}
	seen := make([]bool, w*h)
	var stack, pix []int
	for i0 := range s.L {
		if seen[i0] || !ink(i0) {
			continue
		}
		seen[i0] = true
		stack = append(stack[:0], i0)
		pix = pix[:0]
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			pix = append(pix, i)
			x, y := i%w, i/w
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					xx, yy := x+dx, y+dy
					if xx < 0 || yy < 0 || xx >= w || yy >= h {
						continue
					}
					if j := yy*w + xx; !seen[j] && ink(j) {
						seen[j] = true
						stack = append(stack, j)
					}
				}
			}
		}
		x0, y0, x1, y1 := w, h, -1, -1
		inBand, touch := 0, false
		var sideCnt [4]int
		for _, i := range pix {
			x, y := i%w, i/w
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			if side, d := edgeDist(w, h, depth, x, y); d <= band {
				inBand++
				sideCnt[side]++
				touch = touch || d <= 2
			}
		}
		side := 0
		for k := 1; k < 4; k++ {
			if sideCnt[k] > sideCnt[side] {
				side = k
			}
		}
		along, across, edgeLen := y1-y0+1, x1-x0+1, h
		if side == 1 || side == 3 {
			along, across, edgeLen = across, along, w
		}
		inMargin := inBand*10 >= len(pix)*8
		streak := inMargin && along*100 >= edgeLen*edgeStreakAlong && across*1000 <= short*edgeStreakAcross
		if len(pix) <= 2 || (inMargin && (streak || touch)) {
			mark(force, x0-1, y0-1, x1+1, y1+1)
			continue
		}
		for _, i := range pix {
			mark(protect, i%w-2, i/w-2, i%w+2, i/w+2)
		}
	}
	any := false
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if !inPaper(i) || (protect[i] && !force[i]) {
				continue
			}
			_, d := edgeDist(w, h, depth, x, y)
			switch {
			case force[i] && d*4 <= band: // 靠纸边的黑道、贴边的块：提满到纸色
				m.weight[i], m.target[i] = 1<<16, paper
			case force[i]: // 页边里面零星的点：提到周围底色（纸色按背景的比例），不比周围亮
				k := min(P, int(bg[i]))
				m.weight[i] = 1 << 16
				m.target[i] = [3]uint8{uint8(int(paper[0]) * k / P), uint8(int(paper[1]) * k / P), uint8(int(paper[2]) * k / P)}
			case d <= band:
				t := uint32((band - d) << 16 / band)
				m.weight[i], m.target[i] = t*t>>16, paper
			default:
				continue
			}
			any = any || m.weight[i] > 0
		}
	}
	return any
}

// apply 按缩小图的格子改全尺寸的像素：纸边外补那一段的纸色；在纸里的按权重往目标提亮（只提亮，不压暗）。
func (m *edgeMap) apply(r *raster.Raster) {
	ch := r.Ch
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy := min(m.h-1, y*m.h/r.H)
			row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
			for x := 0; x < r.W; x++ {
				i := sy*m.w + min(m.w-1, x*m.w/r.W)
				p := row[x*ch : x*ch+ch]
				if side := m.side[i]; side >= 0 {
					cols := m.fillColor[side]
					c := cols[min(len(cols)-1, int(m.seg[i]))]
					if ch == 1 {
						p[0] = raster.Luma(c[0], c[1], c[2])
					} else {
						p[0], p[1], p[2] = c[0], c[1], c[2]
					}
					continue
				}
				wt := m.weight[i]
				if wt == 0 {
					continue
				}
				c := m.target[i]
				if ch == 1 {
					c[0] = raster.Luma(c[0], c[1], c[2])
				}
				for k := range ch {
					if v, tg := uint32(p[k]), uint32(c[k]); v < tg {
						p[k] = uint8(v + ((tg-v)*wt+1<<15)>>16)
					}
				}
			}
		}
	})
}

// maxFilterU8 是 (2rad+1)² 的最大值滤波（先横后竖）。
func maxFilterU8(v []uint8, w, h, rad int) []uint8 {
	tmp := make([]uint8, len(v))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mx := uint8(0)
			for k := max(0, x-rad); k <= min(w-1, x+rad); k++ {
				mx = max(mx, v[y*w+k])
			}
			tmp[y*w+x] = mx
		}
	}
	out := make([]uint8, len(v))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mx := uint8(0)
			for k := max(0, y-rad); k <= min(h-1, y+rad); k++ {
				mx = max(mx, tmp[k*w+x])
			}
			out[y*w+x] = mx
		}
	}
	return out
}

// boxBlurU8 是 (2rad+1)² 的平均（先横后竖，边上按实际个数平均，整数）。
func boxBlurU8(v []uint8, w, h, rad int) []uint8 {
	tmp := make([]int, len(v))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s, n := 0, 0
			for k := max(0, x-rad); k <= min(w-1, x+rad); k++ {
				s += int(v[y*w+k])
				n++
			}
			tmp[y*w+x] = s / n
		}
	}
	out := make([]uint8, len(v))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s, n := 0, 0
			for k := max(0, y-rad); k <= min(h-1, y+rad); k++ {
				s += tmp[k*w+x]
				n++
			}
			out[y*w+x] = uint8(s / n)
		}
	}
	return out
}
