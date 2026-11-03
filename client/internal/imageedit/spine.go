package imageedit

// 书脊阴影（requirements 5.12，M14）：裁剪之后、去噪点之前，把靠近书脊发暗的一条（贴着纸的一条边，或两页摊开扫时的中间）
// 提亮到旁边纸面的亮度：每个通道乘同一个系数，字跟着按比例变亮但仍是深的，红章的色相不变。阴影在哪儿、多宽每次从图上找
// （不记数值），找不到就完全不动（输出和没开一样）。1 位黑白的原图不做。预览和保存同一套算法（尺寸按毫米换算），全是整数。
//
//  1. 纸面亮度：图分成约 spCellMM 的格子，每格取亮度的 90% 分位（字只占格子的一小部分）。差不多全白（≥ 253）的像素过半的
//     格子：这种格子不到全图一半时是纠斜、弯曲矫正补的白、涂白的框外，不算；过半时纸本来就是白的，算 255。
//  2. 两个方向各做一遍：书脊竖着（找左、右、中间）时沿书脊（竖着）分成 spSegments 段，每段每列取各格的 75% 分位（照片、
//     大块深色、密的字不影响），得到每段一条横向的纸面亮度曲线；各段的中位数是这一页的曲线。书脊横着（找上、下、中间）同理。
//  3. 在曲线上找阴影带。贴边的：先跳过贴着边、比纸面暗到 spBorder% 以下的黑边（不动），往里走到亮度回到旁边纸面的 spFlatEnd%
//     为止，就是阴影带；中间的：在中间 40% 里找最暗的一格，往两边走到亮度回到两边纸面的 spFlatEnd%。要同时满足：
//     - 够深：最暗处比旁边的纸面暗 spMinDepth% 以上；宽度在 spMinWidthMM 到这一边长的 spMaxEdge%（中间的每侧 spMaxMid%）之间；
//     - 是逐渐变暗的：带里相邻两格的亮度差不超过阴影深度的 spMaxStep%（陡的是黑边、底板、照片和表格的边）；
//     - 带以外的纸面是平的（5%～95% 分位相差不超过 spFlatTol%：整页从一边渐暗、四周暗角不是一条带）；
//     - 沿书脊方向都有：至少 spConsist% 的段上这条带的深度不小于整页的一半（只在一角、一块的暗不算）。
//     六个位置里只取最深最宽的一条；另有一条也成立、深度不小于它一半的（几条边都暗：纸边阴影、暗角），一条都不算。
//  4. 提亮：每段在带里每格的系数 = 旁边纸面（中间的按两边插值）/ 这一段平滑后的纸面亮度（段间 3 段的中位数、格间 3 格的平均，
//     两头的格子不平均），1～spMaxGain/256 倍；带外是 1。每个像素的系数在格子中心、段中心之间线性插值（图边上在最外的格子中心
//     外面按直线延长），各通道乘同一个系数（定点数，超过 255 的取 255）。
//
// 参数是在合成的书页扫描件上调的（M14-2a），拿到真实扫描件后重调这些常量。

import "slices"

const (
	spCellMM     = 1.5  // 纸面亮度格子的边长（毫米）
	spSegments   = 8    // 沿书脊方向分几段
	spBorder     = 35   // 贴边、比纸面暗到这个百分比以下的是黑边
	spFlatEnd    = 97   // 亮度回到旁边纸面的这个百分比是阴影带的终点
	spMinDepth   = 6    // 最暗处至少比旁边纸面暗这个百分比
	spMinWidthMM = 4.0  // 阴影带至少这么宽（毫米）
	spMaxEdge    = 30   // 贴边的阴影带最宽是这一边长的这个百分比
	spMaxMid     = 15   // 中间的阴影带每侧最宽
	spMaxStep    = 45   // 带里相邻两格的亮度差最多是阴影深度的这个百分比
	spFlatTol    = 8    // 带以外的纸面 5%～95% 分位最多相差这个百分比
	spConsist    = 70   // 至少这个百分比的段上看得到这条带
	spMaxGain    = 1024 // 最多提亮 4 倍（系数是 256 的定点数）
	spSaturated  = 253  // 差不多全白
	spMinPaper   = 60   // 纸面比这还暗的页不做
	spRivalRatio = 2    // 另一条带的深度 × 它 ≥ 最好的那条的深度时，一条都不算
)

// spBand 是找到的阴影带：axis 0 是书脊竖着（曲线沿 x），1 是横着；side 0 贴低端（左、上）、1 贴高端（右、下）、2 中间。
// [b, e) 是曲线上的格子（中间的是两侧回到纸面的位置），depth 是千分比。
type spBand struct {
	axis, side int
	b, e, mid  int
	depth      int
	score      int
}

// spineShadow 找书脊阴影并提亮（见文件开头）；找不到时原样返回 r。owned 为 false 时 r 不能改（要提亮时复制一份）。
// mm 是 r 上每毫米的像素数。
func spineShadow(r *Raster, owned bool, mm float64) *Raster {
	cell := max(4, int(spCellMM*mm+0.5))
	gx, gy := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	if gx < 16 || gy < 16 {
		return r
	}
	cells := paperCells(r, cell, gx, gy)
	var rivals []spBand
	var axes [2]*spProfile
	for axis := 0; axis < 2; axis++ {
		pr := newProfile(cells, gx, gy, axis)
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
		return r
	}
	bi := 0
	for i, b := range rivals {
		if b.score > rivals[bi].score {
			bi = i
		}
	}
	best := rivals[bi]
	for i, o := range rivals {
		if i != bi && o.depth*spRivalRatio >= best.depth {
			return r
		}
	}
	if !owned {
		r = &Raster{W: r.W, H: r.H, Ch: r.Ch, Pix: append([]byte(nil), r.Pix...)}
	}
	axes[best.axis].brighten(r, best, cell)
	return r
}

// paperCells 是每个格子的纸面亮度（亮度的 90% 分位）；不算的格子是 −1（见文件开头的 1）。按 [gy][gx] 排。
func paperCells(r *Raster, cell, gx, gy int) []int {
	val := make([]int, gx*gy)
	sat := make([]bool, gx*gy)
	parallelFor(gy, 4, func(j0, j1 int) {
		var hist [256]int32
		for j := j0; j < j1; j++ {
			for i := 0; i < gx; i++ {
				x0, y0 := i*cell, j*cell
				x1, y1 := min(r.W, x0+cell), min(r.H, y0+cell)
				clear(hist[:])
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						hist[pixLuma(r, y*r.W+x)]++
					}
				}
				total := int32((x1 - x0) * (y1 - y0))
				var white int32
				for v := spSaturated; v < 256; v++ {
					white += hist[v]
				}
				if 2*white > total {
					sat[j*gx+i] = true
				}
				want, acc := total-total*9/10, int32(0)
				p := 0
				for v := 255; v >= 0; v-- {
					acc += hist[v]
					if acc >= max(1, want) {
						p = v
						break
					}
				}
				val[j*gx+i] = p
			}
		}
	})
	nsat := 0
	for _, s := range sat {
		if s {
			nsat++
		}
	}
	for i, s := range sat {
		if s {
			if 2*nsat >= len(sat) {
				val[i] = 255
			} else {
				val[i] = -1
			}
		}
	}
	return val
}

// spProfile 是一个方向上的纸面亮度曲线：n 格（垂直书脊的方向），k 段（沿书脊）。q[s][i] 是第 s 段第 i 格（−1 是缺），
// p 是各段的中位数（缺的格子按两边插值；lo、hi 之外两头整段缺的不算）。starts[s] 是第 s 段的第一个格子（沿书脊）。
type spProfile struct {
	n, k   int
	q      [][]int
	p      []int
	lo, hi int
	starts []int
}

// newProfile：axis 0 是曲线沿 x（书脊竖着，沿 y 分段），1 是沿 y。数据不够时为 nil。
func newProfile(cells []int, gx, gy, axis int) *spProfile {
	n, m := gx, gy // n 格横着，m 格沿书脊
	at := func(i, j int) int { return cells[j*gx+i] }
	if axis == 1 {
		n, m = gy, gx
		at = func(i, j int) int { return cells[i*gx+j] }
	}
	k := spSegments
	pr := &spProfile{n: n, k: k, q: make([][]int, k), p: make([]int, n), starts: make([]int, k+1)}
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
			slices.Sort(vals)
			pr.q[s][i] = vals[min(len(vals)-1, len(vals)*3/4)]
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
		slices.Sort(vals)
		pr.p[i] = vals[len(vals)/2]
	}
	pr.lo, pr.hi = 0, n
	for pr.lo < n && pr.p[pr.lo] < 0 {
		pr.lo++
	}
	for pr.hi > pr.lo && pr.p[pr.hi-1] < 0 {
		pr.hi--
	}
	if pr.hi-pr.lo < 16 {
		return nil
	}
	fillGaps(pr.p[pr.lo:pr.hi])
	return pr
}

// fillGaps 把 v 里的 −1 按两边最近的值线性插值（两头的取最近的）。
func fillGaps(v []int) {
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

// pctInt 是 v 的 q/100 分位（最近的秩）。
func pctInt(v []int, q int) int {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, max(0, (len(s)*q+99)/100-1))]
}

// find 在曲线上找 side 的阴影带（0 低端、1 高端、2 中间；见文件开头的 3）。cellMM 是一格的毫米数。
func (pr *spProfile) find(side int, cellMM float64) (spBand, bool) {
	P := pr.p[pr.lo:pr.hi]
	n := len(P)
	p0 := pctInt(P, 75)
	if p0 < spMinPaper {
		return spBand{}, false
	}
	minW := max(2, int(spMinWidthMM/cellMM+0.5))
	if side == 2 {
		return pr.findMiddle(P, p0, minW)
	}
	// 高端的倒过来按低端做。
	Q := P
	if side == 1 {
		Q = slices.Clone(P)
		slices.Reverse(Q)
	}
	b := 0
	for b < n && Q[b]*100 < spBorder*p0 {
		b++
	}
	if b*4 > n {
		return spBand{}, false
	}
	pf, e := p0, b
	for iter := 0; iter < 3; iter++ {
		e = walkToPaper(Q, b, 1, pf)
		if e >= n {
			return spBand{}, false
		}
		pf = medianInt(Q[e:min(n, e+max(4, n/4))])
	}
	if e-b < minW || (e-b)*100 > spMaxEdge*n {
		return spBand{}, false
	}
	pmin := slices.Min(Q[b:e])
	depth := 1000 - pmin*1000/max(1, pf)
	if depth < spMinDepth*10 || !gradual(Q[b:min(n, e+1)], pf-pmin) {
		return spBand{}, false
	}
	// 带以外是平的（另一头的黑边不算）。
	f := n
	for f > e && Q[f-1]*100 < spBorder*p0 {
		f--
	}
	if f-e < n/3 || !flat(Q[e:f], pf) {
		return spBand{}, false
	}
	band := spBand{side: side, b: b, e: e, depth: depth, score: depth * (e - b)}
	if !pr.consistent(band, side == 1) {
		return spBand{}, false
	}
	return band, true
}

// findMiddle 找中间的阴影带（两页摊开）。
func (pr *spProfile) findMiddle(P []int, p0, minW int) (spBand, bool) {
	n := len(P)
	j := n * 3 / 10
	for i := j; i < n*7/10; i++ {
		if P[i] < P[j] {
			j = i
		}
	}
	pfL, pfR := p0, p0
	var eL, eR int
	for iter := 0; iter < 3; iter++ {
		eL = walkToPaper(P, j, -1, pfL)
		eR = walkToPaper(P, j, 1, pfR)
		if eL < 0 || eR >= n {
			return spBand{}, false
		}
		pfL = medianInt(P[max(0, eL-max(4, n/5)) : eL+1])
		pfR = medianInt(P[eR:min(n, eR+max(4, n/5))])
	}
	if j-eL < 1 || eR-j < 1 || eR-eL < minW || (j-eL)*100 > spMaxMid*n || (eR-j)*100 > spMaxMid*n {
		return spBand{}, false
	}
	pf := min(pfL, pfR)
	pmin := P[j]
	depth := 1000 - pmin*1000/max(1, pf)
	if depth < spMinDepth*10 || !gradual(P[eL:eR+1], pf-pmin) {
		return spBand{}, false
	}
	l, r := 0, n
	for l < eL && P[l]*100 < spBorder*p0 {
		l++
	}
	for r > eR && P[r-1]*100 < spBorder*p0 {
		r--
	}
	if eL-l < n/6 || r-eR < n/6 || !flat(P[l:eL+1], pfL) || !flat(P[eR:r], pfR) {
		return spBand{}, false
	}
	band := spBand{side: 2, b: eL, e: eR + 1, mid: j, depth: depth, score: depth * (eR - eL)}
	if !pr.consistent(band, false) {
		return spBand{}, false
	}
	return band, true
}

// walkToPaper 从 i 往 dir 方向走，到亮度连着 3 格回到 pf 的 spFlatEnd% 的第一格（走出曲线时返回 −1 或 len）。
func walkToPaper(P []int, i, dir, pf int) int {
	for ; i >= 0 && i < len(P); i += dir {
		ok := true
		for k := 0; k < 3; k++ {
			j := i + k*dir
			if j < 0 || j >= len(P) {
				break
			}
			lim := spFlatEnd
			if k > 0 {
				lim--
			}
			if P[j]*100 < lim*pf {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return i
}

// gradual：相邻两格的亮度差都不超过阴影深度 span 的 spMaxStep%（陡的是黑边、照片、表格的边）。
func gradual(v []int, span int) bool {
	for i := 1; i < len(v); i++ {
		d := v[i] - v[i-1]
		if d < 0 {
			d = -d
		}
		if d*100 > spMaxStep*max(1, span) {
			return false
		}
	}
	return true
}

// flat：v 的 5%～95% 分位相差不超过 pf 的 spFlatTol%。
func flat(v []int, pf int) bool {
	if len(v) < 3 {
		return true
	}
	return (pctInt(v, 95)-pctInt(v, 5))*100 <= spFlatTol*pf
}

func medianInt(v []int) int {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[len(s)/2]
}

// consistent：至少 spConsist% 的段（有数据的）上，这条带的深度不小于整页的一半。rev：band 是倒过来的曲线上的下标。
func (pr *spProfile) consistent(band spBand, rev bool) bool {
	n := pr.hi - pr.lo
	seen, good := 0, 0
	for s := 0; s < pr.k; s++ {
		q := pr.q[s][pr.lo:pr.hi]
		if rev {
			q = slices.Clone(q)
			slices.Reverse(q)
		}
		var in, out []int
		for i := band.b; i < band.e; i++ {
			if q[i] >= 0 {
				in = append(in, q[i])
			}
		}
		var ref []int
		if band.side == 2 {
			ref = append(ref, q[max(0, band.b-n/5):band.b+1]...)
			ref = append(ref, q[band.e-1:min(n, band.e+n/5)]...)
		} else {
			ref = q[band.e:min(n, band.e+max(4, n/4))]
		}
		for _, v := range ref {
			if v >= 0 {
				out = append(out, v)
			}
		}
		if len(in) == 0 || len(out) == 0 {
			continue
		}
		seen++
		if d := 1000 - slices.Min(in)*1000/max(1, medianInt(out)); 2*d >= band.depth {
			good++
		}
	}
	return seen*2 >= pr.k && good*100 >= spConsist*seen
}

// brighten 按找到的带提亮 r（就地；见文件开头的 4）。
func (pr *spProfile) brighten(r *Raster, band spBand, cell int) {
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
				row[i] = medianInt(v)
			}
		}
		out := slices.Clone(row) // 两头的格子不平均（贴边的阴影最陡，平均会把它抬高）
		for i := 1; i+1 < n; i++ {
			out[i] = (row[i-1] + row[i] + row[i+1] + 1) / 3
		}
		sm[s] = out
	}
	// 每段每格的系数（256 的定点数）：带里是旁边纸面 / 纸面亮度，带外 256。下标换回没倒过来的曲线。
	idx := func(i int) int { // 倒过来的曲线上的下标 → 曲线上的
		if band.side == 1 {
			return n - 1 - i
		}
		return i
	}
	gains := make([][]int, k)
	for s := 0; s < k; s++ {
		g := make([]int, pr.n)
		for i := range g {
			g[i] = 256
		}
		row := sm[s]
		at := func(i int) int { return row[idx(i)] }
		var pfL, pfR int
		if band.side == 2 {
			pfL = medianInt(row[max(0, band.b-n/5) : band.b+1])
			pfR = medianInt(row[band.e-1 : min(n, band.e+n/5)])
		} else {
			var ref []int
			for i := band.e; i < min(n, band.e+max(4, n/4)); i++ {
				ref = append(ref, at(i))
			}
			pfL = medianInt(ref)
			pfR = pfL
		}
		for i := band.b; i < band.e; i++ {
			target := pfL
			if band.side == 2 && band.e-1 > band.b {
				target = pfL + (pfR-pfL)*(i-band.b)/(band.e-1-band.b)
			}
			v := max(1, at(i))
			gn := min(spMaxGain, max(256, (target*256+v/2)/v))
			g[pr.lo+idx(i)] = gn
		}
		gains[s] = g
	}
	// 段中心（沿书脊的像素）、格子中心（垂直书脊的像素）之间线性插值。
	along := r.H
	if band.axis == 1 {
		along = r.W
	}
	centers := make([]int, k)
	for s := 0; s < k; s++ {
		centers[s] = min(along-1, (pr.starts[s]+pr.starts[s+1])*cell/2)
	}
	cross := r.W
	if band.axis == 1 {
		cross = r.H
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
			p[x] = min(spMaxGain, max(256, v))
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
	if band.axis == 0 {
		parallelRows(r.H, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				s, w := segAt(y)
				a, b := pix[s], pix[min(k-1, s+1)]
				row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
				for x := 0; x < r.W; x++ {
					g := (a[x]*(256-w) + b[x]*w + 128) >> 8
					if g <= 256 {
						continue
					}
					for c := 0; c < ch; c++ {
						row[x*ch+c] = byte(min(255, (int32(row[x*ch+c])*g+128)>>8))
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
				g := (pix[s][y]*(256-w) + pix[min(k-1, s+1)][y]*w + 128) >> 8
				if g <= 256 {
					continue
				}
				for c := 0; c < ch; c++ {
					row[x*ch+c] = byte(min(255, (int32(row[x*ch+c])*g+128)>>8))
				}
			}
		}
	})
}
