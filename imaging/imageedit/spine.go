package imageedit

// 书脊阴影（requirements 5.12，M14）：裁剪之后、去噪点之前，把靠近书脊发暗的一条（贴着纸的一条边，或两页摊开扫时的中间）
// 提亮到旁边纸面的亮度：每个通道乘同一个系数，字跟着按比例变亮但仍是深的，红章的色相不变。阴影在哪儿、多宽每次从图上找
// （不记数值），找不到就完全不动（输出和没开一样）。1 位黑白的原图不做。预览和保存同一套算法（尺寸按毫米换算），全是整数。
//
//  1. 纸面亮度：图分成约 spineCellMM 的格子，每格的纸面亮度同背景白化的纸色格子（[paperGrid]：不全白的像素亮度的 90% 分位；
//     全白的格子不到全图一半时——纠斜、弯曲矫正补的白、涂白的框外——不算，过半时算 255）。
//  2. 两个方向各做一遍：书脊竖着（找左、右、中间）时沿书脊（竖着）分成 spineSegments 段，每段每列取各格的 spineSegQ 分位
//     （照片、大块深色、密的字不影响），得到每段一条横向的纸面亮度曲线；各段的中位数是这一页的曲线。书脊横着（找上、下、
//     中间）同理。
//  3. 在曲线上找阴影带，都是"从书脊那头往纸面走"（[spineView]）：贴边的从图边起（先跳过贴着边、比纸面暗到 spineBorder% 以下
//     的黑边，不动）；两页摊开的在中间 spineMidLo%～spineMidHi% 里找最暗的一格，从它分成两半，每一半当作书脊在这一头的一页，
//     和贴边的同一套判断（书脊那头没有黑边，不跳），两半都成立才算。从带的起点往纸面走到亮度连着 3 格回到旁边纸面的
//     spineFlatEnd%（旁边纸面是带外紧挨着的一段格子的中位数，[spineRefWindow]，迭代三次）。要同时满足：
//     - 够深：最暗处比旁边的纸面暗 spineMinDepth% 以上；宽度在 spineMinWidthMM 到这一页（一半）长的 spineMaxWidth% 之间；
//     - 是逐渐变暗的：带里相邻两格的亮度差不超过阴影深度的 spineMaxStep%（陡的是黑边、底板、照片和表格的边）；
//     - 带以外的纸面至少有这一页（一半）长的 1/spineMinOutside、是平的（spineFlatLo～spineFlatHi 分位相差不超过
//       spineFlatTol%：整页从一边渐暗、四周暗角不是一条带；另一头的黑边不算）；
//     - 沿书脊方向都有：有数据的段至少一半，其中至少 spineConsist% 的段上这条带的深度不小于整条的一半（只在一角、一块的暗
//       不算）。
//     六个位置里只取深度 × 宽度最大的一条；另有一条也成立、深度不小于它 1/spineRivalRatio 的（几条边都暗：纸边阴影、暗角），
//     一条都不算。
//  4. 提亮：每段在带里每格的系数 = 这一段旁边纸面（同一个参考窗口的中位数）/ 平滑后的纸面亮度（段间 3 段的中位数、格间 3 格的
//     平均，每一页——两页摊开的每一半——两头的格子不平均），1～spineMaxGain/256 倍；带外是 1。每个像素的系数在格子中心、段中心之间线性插值（图边上在最外的
//     格子中心外面按直线延长），各通道乘同一个系数（定点数，超过 255 的取 255）。
//
// 参数是在合成的书页扫描件上调的（M14-2a），拿到真实扫描件后重调这些常量。

import "slices"

const (
	spineCellMM     = 1.5  // 纸面亮度格子的边长（毫米）
	spineSegments   = 8    // 沿书脊方向分几段
	spineSegQ       = 0.75 // 每段每列取各格的这个分位
	spineMinCells   = 16   // 曲线（去掉两头整段缺的）至少这么多格
	spinePaperQ     = 0.75 // 整条曲线的这个分位是纸面亮度 p0（黑边按它判断）
	spineMinPaper   = 60   // 纸面比这还暗的页不做
	spineBorder     = 35   // 贴边、比纸面暗到这个百分比以下的是黑边
	spineMaxBorder  = 4    // 黑边最多是这一边长的 1/这么多
	spineFlatEnd    = 97   // 亮度回到旁边纸面的这个百分比是阴影带的终点
	spineRefDiv     = 4    // 旁边纸面的参考窗口：带外紧挨着的 max(spineRefMin, 这一页长 / spineRefDiv) 格
	spineRefMin     = 4
	spineMinDepth   = 6    // 最暗处至少比旁边纸面暗这个百分比
	spineMinWidthMM = 4.0  // 阴影带至少这么宽（毫米）
	spineMaxWidth   = 30   // 阴影带最宽是这一页（两页摊开的一半）长的这个百分比
	spineMaxStep    = 45   // 带里相邻两格的亮度差最多是阴影深度的这个百分比
	spineMinOutside = 3    // 带以外的纸面至少是这一页长的 1/这么多
	spineFlatLo     = 0.05 // 带以外的纸面平：这两个分位
	spineFlatHi     = 0.95
	spineFlatTol    = 8  // 最多相差纸面的这个百分比
	spineMidLo      = 30 // 两页摊开的书脊在这一边长的这个百分比到 spineMidHi 之间找
	spineMidHi      = 70
	spineConsist    = 70   // 至少这个百分比的段上看得到这条带
	spineMaxGain    = 1024 // 最多提亮 4 倍（系数是 256 的定点数）
	spineRivalRatio = 2    // 另一条带的深度 × 它 ≥ 最好的那条的深度时，一条都不算
)

// spineView 是曲线上从书脊那头往纸面看的一段：第 i 格是曲线上的 start + dir·i（0 ≤ i < n）。贴边的从图边起；两页摊开的
// 从中间最暗的一格起往两边各一段。
type spineView struct{ start, dir, n int }

func (v spineView) at(i int) int { return v.start + v.dir*i }

// span 是 view 上 [i0, i1) 对应的曲线上的格子 [lo, hi)（升序）。
func (v spineView) span(i0, i1 int) (int, int) {
	a, b := v.at(i0), v.at(i1-1)
	return min(a, b), max(a, b) + 1
}

// spineSide 是一页（两页摊开的一半）上找到的阴影带：曲线上 [b, e) 是带，[rb, re) 是旁边纸面的参考窗口（都是升序的
// 格子下标），depth 是千分比。
type spineSide struct {
	b, e, rb, re int
	depth        int
}

// spineBand 是找到的阴影带：axis 0 是书脊竖着（曲线沿 x），1 是横着；side 0 贴低端（左、上）、1 贴高端（右、下）、2 中间
// （sides 有两段，split 是后一半的第一格，两半在它前面分开；贴边的 split 是 −1）。
type spineBand struct {
	axis, side int
	sides      []spineSide
	split      int
	depth      int
	score      int
}

// spineShadow 找书脊阴影并提亮（见文件开头）；找不到时原样返回 r。owned 为 false 时 r 不能改（要提亮时复制一份）。
// mm 是 r 上每毫米的像素数。
func spineShadow(r *Raster, owned bool, mm float64) *Raster {
	band, pr, cell, ok := spineFind(r, mm)
	if !ok {
		return r
	}
	if !owned {
		r = r.clone()
	}
	pr.brighten(r, band, cell)
	return r
}

// spineFind 找书脊阴影（见文件开头的 1–3）：找到的带、它那个方向的曲线、格子的边长（像素）。
func spineFind(r *Raster, mm float64) (spineBand, *spineProfile, int, bool) {
	cell := max(4, int(spineCellMM*mm+0.5))
	gx, gy := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	if gx < spineMinCells || gy < spineMinCells {
		return spineBand{}, nil, 0, false
	}
	cells := paperGrid(r, cell, gx, gy, nil)
	var rivals []spineBand
	var axes [2]*spineProfile
	for axis := 0; axis < 2; axis++ {
		pr := newSpineProfile(cells, gx, gy, axis)
		axes[axis] = pr
		if pr == nil {
			continue
		}
		for side := 0; side < 3; side++ {
			if b, ok := pr.find(side, float64(cell)/mm); ok {
				b.axis = axis
				rivals = append(rivals, b)
			}
		}
	}
	if len(rivals) == 0 {
		return spineBand{}, nil, 0, false
	}
	bi := 0
	for i, b := range rivals {
		if b.score > rivals[bi].score {
			bi = i
		}
	}
	best := rivals[bi]
	for i, o := range rivals {
		if i != bi && o.depth*spineRivalRatio >= best.depth {
			return spineBand{}, nil, 0, false
		}
	}
	return best, axes[best.axis], cell, true
}

// spineProfile 是一个方向上的纸面亮度曲线：n 格（垂直书脊的方向），k 段（沿书脊）。q[s][i] 是第 s 段第 i 格（−1 是缺），
// p 是各段的中位数（缺的格子按两边插值；lo、hi 之外两头整段缺的不算）。starts[s] 是第 s 段的第一个格子（沿书脊）。
type spineProfile struct {
	n, k   int
	q      [][]int
	p      []int
	lo, hi int
	starts []int
}

// newSpineProfile：axis 0 是曲线沿 x（书脊竖着，沿 y 分段），1 是沿 y。数据不够时为 nil。
func newSpineProfile(cells []int, gx, gy, axis int) *spineProfile {
	n, m := gx, gy // n 格横着，m 格沿书脊
	at := func(i, j int) int { return cells[j*gx+i] }
	if axis == 1 {
		n, m = gy, gx
		at = func(i, j int) int { return cells[i*gx+j] }
	}
	k := spineSegments
	pr := &spineProfile{n: n, k: k, q: make([][]int, k), p: make([]int, n), starts: make([]int, k+1)}
	for s := 0; s <= k; s++ {
		pr.starts[s] = s * m / k
	}
	var vals []int
	for s := 0; s < k; s++ {
		pr.q[s] = make([]int, n)
		for i := 0; i < n; i++ {
			vals = vals[:0]
			for j := pr.starts[s]; j < pr.starts[s+1]; j++ {
				if v := at(i, j); v >= 0 {
					vals = append(vals, v)
				}
			}
			span := pr.starts[s+1] - pr.starts[s]
			if 3*len(vals) < span || len(vals) == 0 {
				pr.q[s][i] = -1
				continue
			}
			pr.q[s][i] = quantile(vals, spineSegQ)
		}
	}
	for i := 0; i < n; i++ {
		vals = vals[:0]
		for s := 0; s < k; s++ {
			if v := pr.q[s][i]; v >= 0 {
				vals = append(vals, v)
			}
		}
		if 2*len(vals) < k {
			pr.p[i] = -1
			continue
		}
		pr.p[i] = median(vals)
	}
	pr.lo, pr.hi = 0, n
	for pr.lo < n && pr.p[pr.lo] < 0 {
		pr.lo++
	}
	for pr.hi > pr.lo && pr.p[pr.hi-1] < 0 {
		pr.hi--
	}
	if pr.hi-pr.lo < spineMinCells {
		return nil
	}
	spineFillGaps(pr.p[pr.lo:pr.hi])
	return pr
}

// spineFillGaps 把 v 里的 −1 按两边最近的值线性插值（两头的取最近的）。
func spineFillGaps(v []int) {
	last := -1
	for i := 0; i <= len(v); i++ {
		if i < len(v) && v[i] < 0 {
			continue
		}
		if i-last > 1 {
			for j := last + 1; j < i; j++ {
				switch {
				case last < 0 && i < len(v):
					v[j] = v[i]
				case i >= len(v) && last >= 0:
					v[j] = v[last]
				case last >= 0:
					v[j] = v[last] + (v[i]-v[last])*(j-last)/(i-last)
				}
			}
		}
		last = i
	}
}

// spineRefWindow 是旁边纸面的参考窗口：view 上带的终点 e 之后的 max(spineRefMin, n / spineRefDiv) 格（不超出这一页）。
// 找带、判断沿书脊方向都有、提亮都用它。
func spineRefWindow(e, n int) (int, int) {
	return e, min(n, e+max(spineRefMin, n/spineRefDiv))
}

// find 在曲线上找 side 的阴影带（0 低端、1 高端、2 中间；见文件开头的 3）。cellMM 是一格的毫米数。
func (pr *spineProfile) find(side int, cellMM float64) (spineBand, bool) {
	P := pr.p[pr.lo:pr.hi]
	n := len(P)
	p0 := quantile(P, spinePaperQ)
	if p0 < spineMinPaper {
		return spineBand{}, false
	}
	minW := max(2, int(spineMinWidthMM/cellMM+0.5))
	var views []spineView
	skip := true // 书脊那头是图边：先跳过黑边
	band := spineBand{side: side, split: -1}
	switch side {
	case 0:
		views = []spineView{{0, 1, n}}
	case 1:
		views = []spineView{{n - 1, -1, n}}
	default:
		j := n * spineMidLo / 100
		for i := j; i < n*spineMidHi/100; i++ {
			if P[i] < P[j] {
				j = i
			}
		}
		views = []spineView{{j, -1, j + 1}, {j + 1, 1, n - j - 1}}
		skip, band.split = false, j+1
	}
	width := 0
	for _, v := range views {
		sd, ok := pr.findSide(P, v, p0, minW, skip)
		if !ok {
			return spineBand{}, false
		}
		band.sides = append(band.sides, sd)
		band.depth = max(band.depth, sd.depth)
		width += sd.e - sd.b
	}
	band.score = band.depth * width
	return band, true
}

// findSide 在 view（一页，或两页摊开的一半）上找从书脊那头开始的阴影带（见文件开头的 3）。p0 是整条曲线的纸面亮度，
// skipBorder：书脊那头是图边，先跳过黑边。
func (pr *spineProfile) findSide(P []int, v spineView, p0, minW int, skipBorder bool) (spineSide, bool) {
	n := v.n
	Q := make([]int, n) // 按 view 排的曲线
	for i := range Q {
		Q[i] = P[v.at(i)]
	}
	b := 0
	if skipBorder {
		for b < n && Q[b]*100 < spineBorder*p0 {
			b++
		}
		if b*spineMaxBorder > n {
			return spineSide{}, false
		}
	}
	pf, e := p0, b
	for iter := 0; iter < 3; iter++ {
		e = spineWalk(Q, b, pf)
		if e >= n {
			return spineSide{}, false
		}
		r0, r1 := spineRefWindow(e, n)
		pf = median(Q[r0:r1])
	}
	if e-b < minW || (e-b)*100 > spineMaxWidth*n {
		return spineSide{}, false
	}
	pmin := slices.Min(Q[b:e])
	depth := 1000 - pmin*1000/max(1, pf)
	if depth < spineMinDepth*10 || !spineGradual(Q[b:min(n, e+1)], pf-pmin) {
		return spineSide{}, false
	}
	// 带以外是平的（另一头的黑边不算）。
	f := n
	for f > e && Q[f-1]*100 < spineBorder*p0 {
		f--
	}
	if f-e < n/spineMinOutside || !spineFlat(Q[e:f], pf) {
		return spineSide{}, false
	}
	sd := spineSide{depth: depth}
	sd.b, sd.e = v.span(b, e)
	sd.rb, sd.re = v.span(spineRefWindow(e, n))
	if !pr.alongSpine(sd) {
		return spineSide{}, false
	}
	return sd, true
}

// spineWalk 从 Q[i] 往后走，到亮度连着 3 格回到 pf 的 spineFlatEnd%（后两格放宽 1%）的第一格；走出曲线时返回 len(Q)。
func spineWalk(Q []int, i, pf int) int {
	for ; i < len(Q); i++ {
		ok := true
		for k := 0; k < 3 && i+k < len(Q); k++ {
			lim := spineFlatEnd
			if k > 0 {
				lim--
			}
			if Q[i+k]*100 < lim*pf {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return len(Q)
}

// spineGradual：相邻两格的亮度差都不超过阴影深度 span 的 spineMaxStep%（陡的是黑边、照片、表格的边）。
func spineGradual(v []int, span int) bool {
	for i := 1; i < len(v); i++ {
		if d := v[i] - v[i-1]; max(d, -d)*100 > spineMaxStep*max(1, span) {
			return false
		}
	}
	return true
}

// spineFlat：v 的 spineFlatLo～spineFlatHi 分位相差不超过 pf 的 spineFlatTol%。
func spineFlat(v []int, pf int) bool {
	if len(v) < 3 {
		return true
	}
	return (quantile(v, spineFlatHi)-quantile(v, spineFlatLo))*100 <= spineFlatTol*pf
}

// alongSpine：沿书脊方向都有——有数据的段至少一半，其中至少 spineConsist% 的段上，这条带（带里最暗的格子比参考窗口的
// 中位数）的深度不小于整条的一半。
func (pr *spineProfile) alongSpine(sd spineSide) bool {
	seen, good := 0, 0
	for s := 0; s < pr.k; s++ {
		q := pr.q[s][pr.lo:pr.hi]
		in := spineValid(q[sd.b:sd.e])
		ref := spineValid(q[sd.rb:sd.re])
		if len(in) == 0 || len(ref) == 0 {
			continue
		}
		seen++
		if d := 1000 - slices.Min(in)*1000/max(1, median(ref)); 2*d >= sd.depth {
			good++
		}
	}
	return seen*2 >= pr.k && good*100 >= spineConsist*seen
}

// spineValid 是 v 里不缺（≥ 0）的值。
func spineValid(v []int) []int {
	var out []int
	for _, x := range v {
		if x >= 0 {
			out = append(out, x)
		}
	}
	return out
}

// brighten 按找到的带提亮 r（就地；见文件开头的 4）。
func (pr *spineProfile) brighten(r *Raster, band spineBand, cell int) {
	n, k := pr.hi-pr.lo, pr.k
	// 每段平滑后的纸面亮度：段间 3 段的中位数（缺的用整页的），再格间 3 格的平均。
	sm := make([][]int, k)
	for s := 0; s < k; s++ {
		row := make([]int, n)
		for i := 0; i < n; i++ {
			var v []int
			for t := max(0, s-1); t <= min(k-1, s+1); t++ {
				if x := pr.q[t][pr.lo+i]; x >= 0 {
					v = append(v, x)
				}
			}
			if len(v) == 0 {
				row[i] = pr.p[pr.lo+i]
			} else {
				row[i] = median(v)
			}
		}
		out := slices.Clone(row) // 每一页（两页摊开的每一半）两头的格子不平均（书脊那头的阴影最陡，平均会把它抬高）
		for i := 1; i+1 < n; i++ {
			if i != band.split-1 && i != band.split {
				out[i] = (row[i-1] + row[i] + row[i+1] + 1) / 3
			}
		}
		sm[s] = out
	}
	// 每段每格的系数（256 的定点数）：带里是旁边纸面（参考窗口的中位数）/ 纸面亮度，带外 256。
	gains := make([][]int, k)
	for s := 0; s < k; s++ {
		g := make([]int, pr.n)
		for i := range g {
			g[i] = 256
		}
		row := sm[s]
		for _, sd := range band.sides {
			target := median(row[sd.rb:sd.re])
			for i := sd.b; i < sd.e; i++ {
				v := max(1, row[i])
				g[pr.lo+i] = min(spineMaxGain, max(256, (target*256+v/2)/v))
			}
		}
		gains[s] = g
	}
	// 段中心（沿书脊的像素）、格子中心（垂直书脊的像素）之间线性插值。
	along, cross := r.H, r.W
	if band.axis == 1 {
		along, cross = r.W, r.H
	}
	centers := make([]int, k)
	for s := 0; s < k; s++ {
		centers[s] = min(along-1, (pr.starts[s]+pr.starts[s+1])*cell/2)
	}
	// 每段在每个像素（垂直书脊方向）上的系数。
	pix := make([][]int32, k)
	for s := 0; s < k; s++ {
		p := make([]int32, cross)
		g := gains[s]
		for x := 0; x < cross; x++ {
			f := (2*x+1)*256/(2*cell) - 128 // 在格子中心之间的位置（256 的定点数）；两头在第一、最后一个中心外面的按直线延长
			c0 := min(max(f>>8, 0), pr.n-2)
			w := int32(f - c0*256)
			v := (int32(g[c0])*(256-w) + int32(g[c0+1])*w + 128) >> 8
			p[x] = min(spineMaxGain, max(256, v))
		}
		pix[s] = p
	}
	segAt := func(y int) (int, int32) { // 沿书脊的位置 → 左边的段和权重
		if y <= centers[0] {
			return 0, 0
		}
		for s := 0; s+1 < k; s++ {
			if y < centers[s+1] {
				return s, int32((y - centers[s]) * 256 / max(1, centers[s+1]-centers[s]))
			}
		}
		return k - 1, 0
	}
	ch := r.Ch
	apply := func(px []byte, g int32) {
		for c := range px {
			px[c] = byte(min(255, (int32(px[c])*g+128)>>8))
		}
	}
	if band.axis == 0 {
		parallelRows(r.H, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				s, w := segAt(y)
				a, b := pix[s], pix[min(k-1, s+1)]
				row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
				for x := 0; x < r.W; x++ {
					if g := (a[x]*(256-w) + b[x]*w + 128) >> 8; g > 256 {
						apply(row[x*ch:(x+1)*ch], g)
					}
				}
			}
		})
		return
	}
	sx := make([]int, r.W)
	wx := make([]int32, r.W)
	for x := range sx {
		sx[x], wx[x] = segAt(x)
	}
	parallelRows(r.H, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
			for x := 0; x < r.W; x++ {
				s, w := sx[x], wx[x]
				if g := (pix[s][y]*(256-w) + pix[min(k-1, s+1)][y]*w + 128) >> 8; g > 256 {
					apply(row[x*ch:(x+1)*ch], g)
				}
			}
		}
	})
}
