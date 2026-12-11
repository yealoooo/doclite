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

// edgeMap 是缩小图上每个格子的结果：side ≥ 0 是纸边外（补成那条边那一段的纸色 fillColor，段按 [edgeSeg] 条线分），否则
// weight（2^16 = 提满）是往 target 提亮多少。
type edgeMap struct {
	w, h      int
	side      []int8 // −1：在纸里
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
	luma []uint8
	img  *raster.Raster
}

func shrinkEdge(r *raster.Raster) edgeSmall {
	tw, th := raster.FitLongEdge(r.W, r.H, edgeLong)
	img := raster.Downscale(r, tw, th)
	s := edgeSmall{w: img.W, h: img.H, luma: make([]uint8, img.W*img.H), img: img}
	for i := range s.luma {
		if img.Ch == 1 {
			s.luma[i] = img.Pix[i]
		} else {
			s.luma[i] = raster.Luma(img.Pix[3*i], img.Pix[3*i+1], img.Pix[3*i+2])
		}
	}
	return s
}

func analyzeEdge(r *raster.Raster, bilevel bool) (*edgeMap, bool) {
	if r.W < 16 || r.H < 16 {
		return nil, false
	}
	s := shrinkEdge(r)
	paperL := edgePaper(s)
	dark := paperL < edgeDarkPaper
	t := paperL * edgeOutside / 100
	if dark {
		t = edgeBlack
	}
	out := edgeOutsideMask(s, t)
	var depth [4][]int
	for side := range 4 {
		depth[side] = edgeDepth(s, out, paperL, side)
	}
	n := s.w * s.h
	m := &edgeMap{w: s.w, h: s.h, side: make([]int8, n)}
	area := 0
	for y := 0; y < s.h; y++ {
		for x := 0; x < s.w; x++ {
			side := edgeSideOf(s.w, s.h, depth, x, y)
			m.side[y*s.w+x] = int8(side)
			if side >= 0 {
				area++
			}
		}
	}
	if area*100 > n*edgeMaxArea {
		return nil, false
	}
	paper := edgePaperColor(s, paperL)
	for side := range 4 {
		m.fillColor[side] = edgeFillColors(s, depth[side], side, paperL, paper)
	}
	m.weight, m.target = make([]uint32, n), make([][3]uint8, n)
	changed := area > 0
	if !dark && !bilevel {
		changed = edgeMargins(s, depth, paperL, paper, m) || changed
	}
	return m, changed
}

// edgePaper 是纸面亮度：中间 60%（四周各去 20%）的 80 分位。
func edgePaper(s edgeSmall) int {
	var hist [256]int
	n := 0
	for y := s.h / 5; y < s.h*4/5; y++ {
		for x := s.w / 5; x < s.w*4/5; x++ {
			hist[s.luma[y*s.w+x]]++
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
		if !o[i] && int(s.luma[i]) < t {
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

// edgeDepth 是一条边上每条线的纸边外深度（格子）：从图边往里数纸边外（中间允许不超过 frame 的空隙），再往里走到亮回纸面
// （亮度 paperL）的 edgeRise%；最后按线数 3% 的窗口取滑动中位数（表格线漏进去的尖去掉）。
func edgeDepth(s edgeSmall, o []bool, paperL, side int) []int {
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
			for e < maxD && int(s.luma[edgeAt(s.w, s.h, side, l, e)])*100 < paperL*edgeRise {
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

// edgeDistances 是 (x, y) 离四条纸边的格数（负数：在那条边的纸边外）。有纸边外的边多算一格（纸边上的过渡）。
func edgeDistances(w, h int, depth [4][]int, x, y int) [4]int {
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
	ds := edgeDistances(w, h, depth, x, y)
	side, best := -1, 0
	for k, d := range ds {
		if d < 0 && d < best {
			side, best = k, d
		}
	}
	return side
}

// nearestEdge：(x, y) 在纸里时离最近的纸边几格、是哪条边。
func nearestEdge(w, h int, depth [4][]int, x, y int) (side, d int) {
	ds := edgeDistances(w, h, depth, x, y)
	side, d = 0, ds[0]
	for k := 1; k < 4; k++ {
		if ds[k] < d {
			side, d = k, ds[k]
		}
	}
	return side, d
}

// colorSum 累加缩小图上一些格子的颜色（取平均用）。
type colorSum struct {
	sum [3]int
	n   int
}

// addIn 在格子 i 的亮度在纸面亮度 paperL 的 lo%～hi% 里时加上它的颜色。
func (c *colorSum) addIn(s edgeSmall, i, paperL, lo, hi int) {
	l := int(s.luma[i])
	if l*100 < paperL*lo || l*100 > paperL*hi {
		return
	}
	if s.img.Ch == 1 {
		c.sum[0], c.sum[1], c.sum[2] = c.sum[0]+l, c.sum[1]+l, c.sum[2]+l
	} else {
		p := s.img.Pix[3*i : 3*i+3]
		c.sum[0], c.sum[1], c.sum[2] = c.sum[0]+int(p[0]), c.sum[1]+int(p[1]), c.sum[2]+int(p[2])
	}
	c.n++
}

func (c colorSum) mean() [3]uint8 {
	return [3]uint8{uint8(c.sum[0] / c.n), uint8(c.sum[1] / c.n), uint8(c.sum[2] / c.n)}
}

// edgePaperColor 是纸色：中间 60% 里亮度在纸面的 90%～105% 的格子的平均；没有时是纸面亮度的灰。
func edgePaperColor(s edgeSmall, paperL int) [3]uint8 {
	var c colorSum
	for y := s.h / 5; y < s.h*4/5; y++ {
		for x := s.w / 5; x < s.w*4/5; x++ {
			c.addIn(s, y*s.w+x, paperL, 90, 105)
		}
	}
	if c.n == 0 {
		return [3]uint8{uint8(paperL), uint8(paperL), uint8(paperL)}
	}
	return c.mean()
}

// edgeFillColors 是一条边每段（edgeSeg 条线）纸边外补的纸色：纸边往里短边 2%～5% 那一条里亮度在纸面 88%～108% 的格子的平均，
// 不到 5 个时用整页的纸色（黄纸补黄、边上颜色不一样的跟着边走）。
func edgeFillColors(s edgeSmall, depth []int, side, paperL int, paper [3]uint8) [][3]uint8 {
	short := min(s.w, s.h)
	in0, in1 := short*20/1000+1, short*50/1000+2
	n := (len(depth) + edgeSeg - 1) / edgeSeg
	out := make([][3]uint8, n)
	length := s.w
	if side == 1 || side == 3 {
		length = s.h
	}
	for g := range n {
		var c colorSum
		for l := g * edgeSeg; l < min(len(depth), (g+1)*edgeSeg); l++ {
			for k := depth[l] + in0; k < min(length, depth[l]+in1); k++ {
				c.addIn(s, edgeAt(s.w, s.h, side, l, k), paperL, 88, 108)
			}
		}
		if c.n < 5 {
			out[g] = paper
		} else {
			out[g] = c.mean()
		}
	}
	return out
}

// edgeMargins 填页边一圈的提亮（m.weight、m.target）：墨的连通块分成要保住的和要提满的（[edgeInkBlobs]），其余在纸里的格子
// 按离纸边的远近提亮。有要改的返回 true。
func edgeMargins(s edgeSmall, depth [4][]int, paperL int, paper [3]uint8, m *edgeMap) bool {
	w, h := s.w, s.h
	short := min(w, h)
	band := max(3, short*edgeBand/1000)
	rad := max(2, short/100)
	bg := boxBlurU8(maxFilterU8(s.luma, w, h, rad), w, h, rad)
	protect, force := edgeInkBlobs(s, depth, m.side, bg, band)
	changed := false
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			if m.side[i] >= 0 || (protect[i] && !force[i]) {
				continue
			}
			_, d := nearestEdge(w, h, depth, x, y)
			switch {
			case force[i] && d*4 <= band: // 靠纸边的黑道、贴边的块：提满到纸色
				m.weight[i], m.target[i] = 1<<16, paper
			case force[i]: // 页边里面零星的点：提到周围底色（纸色按背景的比例），不比周围亮
				k := min(paperL, int(bg[i]))
				m.weight[i] = 1 << 16
				m.target[i] = [3]uint8{uint8(int(paper[0]) * k / paperL), uint8(int(paper[1]) * k / paperL), uint8(int(paper[2]) * k / paperL)}
			case d <= band:
				m.weight[i], m.target[i] = edgeWeight(d, band), paper
			default:
				continue
			}
			changed = changed || m.weight[i] > 0
		}
	}
	return changed
}

// edgeWeight 是离纸边 d 格（0 ≤ d ≤ band）的提亮权重：(1 − d/band)² × 2^16，纸边上（d = 0）提满、到 band 不动。64 位算
// （d = 0 时 2^16 的平方超出 32 位）。
func edgeWeight(d, band int) uint32 {
	t := uint64(band-d) << 16 / uint64(band)
	return uint32(t * t >> 16)
}

// edgeInkBlobs 找页边上的墨（在纸里、比局部背景 bg 暗 (100 − edgeInk)% 以上的格子）的 8 连通块，分成要提满的（force，连同周围
// 一格：零星的点（不超过 2 格），和八成以上在页边一圈（离纸边不超过 band）里、顺着纸边的黑道或贴着纸边（不超过 2 格）的块）和
// 要保住的（protect，连同周围两格：字、表格线、印章、手写）。side 是 [edgeMap] 的。
func edgeInkBlobs(s edgeSmall, depth [4][]int, side []int8, bg []uint8, band int) (protect, force []bool) {
	w, h := s.w, s.h
	short := min(w, h)
	ink := make([]bool, w*h)
	for i := range ink {
		ink[i] = side[i] < 0 && int(s.luma[i])*100 < int(bg[i])*edgeInk
	}
	protect, force = make([]bool, w*h), make([]bool, w*h)
	mark := func(dst []bool, x0, y0, x1, y1 int) {
		for y := max(0, y0); y <= min(h-1, y1); y++ {
			for x := max(0, x0); x <= min(w-1, x1); x++ {
				dst[y*w+x] = true
			}
		}
	}
	var pix []int
	raster.EachBlob(ink, w, h, func(i int) { pix = append(pix, i) }, func(b raster.Blob) bool {
		defer func() { pix = pix[:0] }()
		inBand, touch := 0, false
		var sideCnt [4]int
		for _, i := range pix {
			if k, d := nearestEdge(w, h, depth, i%w, i/w); d <= band {
				inBand++
				sideCnt[k]++
				touch = touch || d <= 2
			}
		}
		main := 0
		for k := 1; k < 4; k++ {
			if sideCnt[k] > sideCnt[main] {
				main = k
			}
		}
		along, across, edgeLen := b.Y1-b.Y0+1, b.X1-b.X0+1, h
		if main == 1 || main == 3 {
			along, across, edgeLen = across, along, w
		}
		inMargin := inBand*10 >= b.N*8
		streak := inMargin && along*100 >= edgeLen*edgeStreakAlong && across*1000 <= short*edgeStreakAcross
		if b.N <= 2 || (inMargin && (streak || touch)) {
			mark(force, b.X0-1, b.Y0-1, b.X1+1, b.Y1+1)
			return true
		}
		for _, i := range pix {
			mark(protect, i%w-2, i/w-2, i%w+2, i/w+2)
		}
		return true
	})
	return protect, force
}

// apply 按缩小图的格子改全尺寸的像素：纸边外补那一段的纸色；在纸里的按权重往目标提亮（只提亮，不压暗）。
func (m *edgeMap) apply(r *raster.Raster) {
	ch := r.Ch
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			sy := min(m.h-1, y*m.h/r.H)
			row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
			for x := 0; x < r.W; x++ {
				sx := min(m.w-1, x*m.w/r.W)
				i := sy*m.w + sx
				p := row[x*ch : x*ch+ch]
				if side := m.side[i]; side >= 0 {
					seg := sy / edgeSeg // 左右两条边按行分段，上下按列
					if side == 1 || side == 3 {
						seg = sx / edgeSeg
					}
					cols := m.fillColor[side]
					c := cols[min(len(cols)-1, seg)]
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
