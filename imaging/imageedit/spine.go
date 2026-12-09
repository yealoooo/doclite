package imageedit

// 书脊阴影（requirements 5.12；按真实扫描件改过找和提亮，引擎因此换成 doclite-client/3）：裁剪之后、去噪点之前，把靠近书脊
// 发暗的一条（贴着纸的一条边，两页摊开扫时的中间，折页图纸中间的折缝）提亮到旁边纸面：字、线、印章跟着按比例变亮但仍是深的。阴影在
// 哪儿、多宽每次从图上找（不记数值），找不到就完全不动（输出和没开一样；[spineFind] 分得出找没找到）。1 位黑白的原图不做。预览和保存
// 同一套算法（尺寸按毫米换算），全是整数。
//
//  1. 纸面亮度：图分成约 spineCellMM 的格子，每格的纸面亮度同背景白化的纸色格子（[paperGrid]：不全白的像素亮度的 90% 分位；
//     全白的格子不到全图一半时——纠斜、弯曲矫正补的白、涂白的框外——不算，过半时算 255）。
//  2. 两个方向各做一遍：书脊竖着（找左、右、中间）时沿书脊（竖着）分成 spineSegments 段，每段每列取各格的 spineSegQ 分位
//     （照片、大块深色、密的字不影响），得到每段一条横向的纸面亮度曲线；用到的几段（整条是全部，见 3 的最后）的中位数是找带用的
//     曲线。书脊横着（找上、下、中间）同理。
//  3. 在曲线上找阴影带，都是"从书脊那头往纸面走"（[spineView]）：贴边的从图边起（先跳过贴着边、比纸面暗到 spineBorder% 以下
//     的黑边，不动）；两页摊开的在中间 spineMidLo%～spineMidHi% 里找最暗的一格，从它分成两半，每一半当作书脊在这一头的一页，
//     和贴边的同一套判断（书脊那头没有黑边，不跳），两半都成立才算。从带的起点往纸面走到亮度连着 3 格回到旁边纸面的
//     spineFlatEnd%（旁边纸面是带外紧挨着的一段格子的中位数，[spineRefWindow]，迭代三次）。要同时满足：
//     - 贴边的只找沿纸的长边的（[spineEdgeAxis]）：书脊、装订边总是沿着长边，沿短边贴着上下页边的暗带是页边的阴影（真实件
//       0001/0001、0044 原来被当成书脊）；差不多是方的（长边不到短边的 spineSquare%）两个方向都找；
//     - 黑边不提亮（spineBorder 35% → 50%；0001/0002 左边 1.5～31 mm 的黑条是纸面的 29%～44%，原来被提亮成灰白的花条）；
//     - 够深：最暗处比旁边的纸面暗 spineMinDepth% 以上；宽度在 spineMinWidthMM 到这一页（一半）长的 spineMaxWidth% 之间；
//     - 是逐渐变暗的：带里相邻两格的亮度差不超过阴影深度的 spineMaxStep%（陡的是黑边、底板、照片和表格的边）；
//     - 带以外的纸面至少有这一页（一半）长的 1/spineMinOutside、是平的（spineFlatLo～spineFlatHi 分位相差不超过
//       spineFlatTol%：整页从一边渐暗、四周暗角不是一条带；另一头的黑边不算）；
//     - 沿书脊方向都有：有数据的段至少一半，其中至少 spineConsist% 的段上这条带的深度不小于整条的一半（只在一角、一块的暗
//       不算）。
//     整条找不到时（[spineProfile.findRuns]）再试只在一头的阴影：从图的一头起连着的 L 段（L 从 spineSegments − 1 往下到
//     spineMinRun，两头都试，取能找到的最长的）的曲线，同样的判断，这几段每段都要有、深度都不小于整条的一半。真实件上折页图纸中间
//     的折缝只在下面 2～4 段（0002/0149、0152、0153、0157，往上逐渐变浅），书页的装订边也常常一头深一头浅。
//     六个位置里只取深度 × 宽度 × 段数最大的一条；另有一条也成立、深度不小于它 1/spineRivalRatio 的（几条边都暗：纸边阴影、暗角），
//     一条都不算。
//  4. 提亮（按格子算，[spineProfile.field]；原来每段一条曲线，跟不上沿书脊变宽变窄的折缝，折缝两边留两条灰带）：
//     - 提亮的段：整条的是全部；只在一头的从找到的几段往另一头延长到这条带不到 spineMinDepth% 深为止，头尾（不在图边的）
//       spineTaper 格里逐渐减到不提亮；提亮的格子是带里，再往纸面那边多带宽的 spineSpread%；
//     - 每格的纸面值：格子里像素的中位数（彩色图 R、G、B 各自，[spineMedians]；陡的阴影边上不偏亮，压着字、线的格子不算），
//       沿书脊 spineLocalH 格以内取中位数，垂直书脊按 1:2:1 平均（书脊那头的一格不平均：那头的阴影最陡）；
//     - 系数 = 同一行旁边纸面（参考窗口的中位数）/ 纸面值，1～spineMaxGain/256 倍；彩色图三个通道各自算（折缝里的纸是灰的，
//       0002/0149 的 R/B 是 1.03，旁边的纸 1.14：三个通道乘同一个系数会提亮成一条发蓝的灰带）；
//     - 每个像素的系数、旁边纸面在格子中心之间双线性插值；乘上去以后跟纸面差得不多的颗粒离纸面的差缩回约 1 倍（[spineLift]：
//       深的折缝提亮两三倍，颗粒跟着放大，背景白化以后成了花斑）。
//
// 参数先在合成的书页扫描件上调，后来在真实扫描件（202 页）上重调了几项。

import (
	"slices"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	spineCellMM     = 1.5  // 纸面亮度格子的边长（毫米）
	spineSegments   = 8    // 沿书脊方向分几段
	spineSegQ       = 0.75 // 每段每列取各格的这个分位
	spineMinCells   = 16   // 曲线（去掉两头整段缺的）至少这么多格
	spinePaperQ     = 0.75 // 整条曲线的这个分位是纸面亮度 p0（黑边按它判断）
	spineMinPaper   = 60   // 纸面比这还暗的页不做
	spineBorder     = 50   // 贴边、比纸面暗到这个百分比以下的是黑边（35 → 50）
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
	spineSquare     = 115  // 长边不到短边的这个百分比算差不多是方的：贴边的带两个方向都找
	spineMinRun     = 2    // 只在一头的阴影至少连着这么多段
	// 提亮（按格子算）：沿书脊 spineLocalH 格以内取中位数；带往纸面那边多带宽的 spineSpread%；只在一头的阴影，提亮的段的
	// 头尾 spineTaper 格里逐渐减到不提亮；跟纸面差得不多的颗粒按 spineGrain/256 的比例只按 1 倍算（[spineLift]）。
	spineLocalH = 3
	spineSpread = 50
	spineTaper  = 6
	spineGrain  = 77
	// spineContent：一格像素亮度的中位数比 paperGrid 的分位暗到这个百分比以下，这一格压着字、线，提亮时不用它（[spineMedians]）。
	spineContent = 85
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
func spineShadow(r *raster.Raster, owned bool, mm float64) *raster.Raster {
	band, pr, cell, ok := spineFind(r, mm)
	if !ok {
		return r
	}
	if !owned {
		r = r.Clone()
	}
	pr.brighten(r, band, cell)
	return r
}

// DetectSpine 在缩小图按 st 生成到书脊阴影这一步的输入（旋转、纠斜、弯曲矫正、擦除、裁剪，同 [Env.Render]）上找书脊阴影（合成时
// 书脊阴影的"没找到"）：找得到时 true。1 位黑白的原图不做书脊阴影，总是 false。保存时在全尺寸上重新找，挨着门槛的页可能
// 不一样（遗留）。
func (d *previewDetector) DetectSpine(st Settings) bool {
	info := d.p.Info
	if isBilevelSource(info) {
		return false
	}
	img, _ := d.geometry(st.Rotate, st.Deskew.Degrees(), st.Dewarp, false)
	gw, gh := GeometrySize(info.Width, info.Height, st.Rotate)
	scale := float64(img.W) / float64(gw)
	r, _ := eraseCrop(img, false, st, info, gw, gh, scale)
	_, _, _, ok := spineFind(r, PxPerMM(info.DPI, scale))
	return ok
}

// spineFind 找书脊阴影（见文件开头的 1–3）：找到的带、它那个方向（和那几段）的曲线、格子的边长（像素）。找不到时 ok 为
// false（内部分得出找没找到）。
func spineFind(r *raster.Raster, mm float64) (spineBand, *spineProfile, int, bool) {
	cell := max(4, int(spineCellMM*mm+0.5))
	gx, gy := (r.W+cell-1)/cell, (r.H+cell-1)/cell
	if gx < spineMinCells || gy < spineMinCells {
		return spineBand{}, nil, 0, false
	}
	cells := paperGrid(r, cell, gx, gy, nil)
	band, pr, ok := spineDetect(cells, gx, gy, float64(cell)/mm)
	return band, pr, cell, ok
}

// spineDetect 在纸面亮度格子（gx × gy 个，cellMM 是一格的毫米数）上找书脊阴影（见文件开头的 2、3）。
func spineDetect(cells []int, gx, gy int, cellMM float64) (spineBand, *spineProfile, bool) {
	var rivals []spineBand
	var profs []*spineProfile
	for axis := 0; axis < 2; axis++ {
		base := newSpineProfile(cells, gx, gy, axis)
		for side := 0; side < 3; side++ {
			if side < 2 && !spineEdgeAxis(axis, gx, gy) {
				continue
			}
			if b, pr, ok := base.findRuns(side, cellMM); ok {
				b.axis = axis
				rivals = append(rivals, b)
				profs = append(profs, pr)
			}
		}
	}
	if len(rivals) == 0 {
		return spineBand{}, nil, false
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
			return spineBand{}, nil, false
		}
	}
	return best, profs[bi], true
}

// spineEdgeAxis：axis 这个方向上找不找贴边的带。书脊、装订边总是沿着纸的长边（竖版的页在左右，横版的页在上下）；
// 沿短边贴着上下页边的暗带是页边的阴影，不是书脊（真实件 0001/0001、0044）。差不多是方的（长边不到短边的 spineSquare/100）
// 两个方向都找。两页摊开在中间的不受影响。
func spineEdgeAxis(axis, gx, gy int) bool {
	along, cross := gy, gx // axis 0：带是竖的，沿着 y
	if axis == 1 {
		along, cross = gx, gy
	}
	return along >= cross || cross*100 < along*spineSquare
}

// spineProfile 是一个方向上的纸面亮度曲线：n 格（垂直书脊的方向），k 段（沿书脊）。q[s][i] 是第 s 段第 i 格（−1 是缺），
// starts[s] 是第 s 段的第一个格子（沿书脊）。[r0, r1) 是用到的段（整条，或只在一头的几段），p 是这几段的中位数（缺的
// 格子按两边插值；lo、hi 之外两头整段缺的不算）。
type spineProfile struct {
	n, k   int
	q      [][]int
	starts []int
	// 原来的格子（提亮时用来定范围）：cells 是纸面亮度，按 [gy][gx] 排；axis 是方向。
	cells        []int
	gx, gy, axis int
	r0, r1       int
	p            []int
	lo, hi       int
}

// newSpineProfile：axis 0 是曲线沿 x（书脊竖着，沿 y 分段），1 是沿 y。只算每段的 q（曲线 p 由 [spineProfile.run] 给）。
func newSpineProfile(cells []int, gx, gy, axis int) *spineProfile {
	n, m := gx, gy // n 格横着，m 格沿书脊
	at := func(i, j int) int { return cells[j*gx+i] }
	if axis == 1 {
		n, m = gy, gx
		at = func(i, j int) int { return cells[i*gx+j] }
	}
	k := spineSegments
	pr := &spineProfile{n: n, k: k, q: make([][]int, k), starts: make([]int, k+1), cells: cells, gx: gx, gy: gy, axis: axis}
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
			pr.q[s][i] = raster.Quantile(vals, spineSegQ)
		}
	}
	return pr
}

// run 是只用 [r0, r1) 这几段的曲线：每格是这几段的中位数，有数据的段不到一半的格子缺。去掉两头整段缺的以后不到
// spineMinCells 格时为 nil。
func (pr *spineProfile) run(r0, r1 int) *spineProfile {
	out := *pr
	out.r0, out.r1 = r0, r1
	out.p = make([]int, pr.n)
	var vals []int
	for i := 0; i < pr.n; i++ {
		vals = vals[:0]
		for s := r0; s < r1; s++ {
			if v := pr.q[s][i]; v >= 0 {
				vals = append(vals, v)
			}
		}
		if len(vals) == 0 || 2*len(vals) < r1-r0 {
			out.p[i] = -1
			continue
		}
		out.p[i] = raster.Median(vals)
	}
	out.lo, out.hi = 0, pr.n
	for out.lo < pr.n && out.p[out.lo] < 0 {
		out.lo++
	}
	for out.hi > out.lo && out.p[out.hi-1] < 0 {
		out.hi--
	}
	if out.hi-out.lo < spineMinCells {
		return nil
	}
	spineFillGaps(out.p[out.lo:out.hi])
	return &out
}

// partial：只用了一头的几段。
func (pr *spineProfile) partial() bool { return pr.r1-pr.r0 < pr.k }

// findRuns 找 side 的阴影带（见文件开头的 3）：先用整条（所有段）的曲线；找不到时再试只在一头的几段——从图的一头
// （上、下，或左、右）起连着的 L 段（L 从 k − 1 往下到 spineMinRun，两头都试），取能找到的最长的（一样长取分数大的）。
// 返回带和找到它的那条曲线。
func (pr *spineProfile) findRuns(side int, cellMM float64) (spineBand, *spineProfile, bool) {
	if full := pr.run(0, pr.k); full != nil {
		if b, ok := full.find(side, cellMM); ok {
			return b, full, true
		}
	}
	for L := pr.k - 1; L >= spineMinRun; L-- {
		var best spineBand
		var bp *spineProfile
		for _, r := range [2][2]int{{0, L}, {pr.k - L, pr.k}} {
			sub := pr.run(r[0], r[1])
			if sub == nil {
				continue
			}
			if b, ok := sub.find(side, cellMM); ok && (bp == nil || b.score > best.score) {
				best, bp = b, sub
			}
		}
		if bp != nil {
			return best, bp, true
		}
	}
	return spineBand{}, nil, false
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
	p0 := raster.Quantile(P, spinePaperQ)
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
	band.score = band.depth * width * (pr.r1 - pr.r0)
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
		pf = raster.Median(Q[r0:r1])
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
	return (raster.Quantile(v, spineFlatHi)-raster.Quantile(v, spineFlatLo))*100 <= spineFlatTol*pf
}

// alongSpine：沿书脊方向都有。整条的：有数据的段至少一半，其中至少 spineConsist% 的段上，这条带（带里最暗的格子比参考
// 窗口的中位数）的深度不小于整条的一半。只在一头的几段：这几段每段都要有数据、深度都不小于整条的一半。
func (pr *spineProfile) alongSpine(sd spineSide) bool {
	seen, good := 0, 0
	for s := pr.r0; s < pr.r1; s++ {
		q := pr.q[s][pr.lo:pr.hi]
		in := spineValid(q[sd.b:sd.e])
		ref := spineValid(q[sd.rb:sd.re])
		if len(in) == 0 || len(ref) == 0 {
			if pr.partial() {
				return false
			}
			continue
		}
		seen++
		if d := 1000 - slices.Min(in)*1000/max(1, raster.Median(ref)); 2*d >= sd.depth {
			good++
		} else if pr.partial() {
			return false
		}
	}
	return seen*2 >= pr.r1-pr.r0 && good*100 >= spineConsist*seen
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
func (pr *spineProfile) brighten(r *raster.Raster, band spineBand, cell int) {
	g0, g1 := pr.brightenRun(band)
	f := pr.field(r, band, cell, g0, g1)
	if f == nil {
		return
	}
	along, cross := r.H, r.W
	if band.axis == 1 {
		along, cross = r.W, r.H
	}
	// 每个像素在格子中心之间的位置：左（上）边的格子和右（下）边格子的权重（0–256）；两头在最外的中心外面的按直线延长。
	interp := func(px, cells, lo, hi int) (c0 []int32, w []int32, p0, p1 int) {
		p0, p1 = max(0, (lo-1)*cell), min(px, (hi+1)*cell) // 只看有系数的格子附近
		c0, w = make([]int32, p1-p0), make([]int32, p1-p0)
		for x := p0; x < p1; x++ {
			f := (2*x+1)*256/(2*cell) - 128
			c := min(max(f>>8, 0), cells-2)
			c0[x-p0], w[x-p0] = int32(c), int32(f-c*256)
		}
		return c0, w, p0, p1
	}
	ac, aw, a0, a1 := interp(cross, f.n, f.i0, f.i1)
	bc, bw, b0, b1 := interp(along, f.m, f.j0, f.j1)
	ch, nc := r.Ch, len(f.g)
	at := func(v []int32, i, j int32, wi, wj int32) int32 { // 双线性插值（i 是垂直书脊的格子，j 是沿书脊的）
		n := int32(f.n)
		top := v[j*n+i]*(256-wi) + v[j*n+i+1]*wi
		bot := v[(j+1)*n+i]*(256-wi) + v[(j+1)*n+i+1]*wi
		return int32((int64(top)*int64(256-wj) + int64(bot)*int64(wj) + 1<<15) >> 16)
	}
	pixel := func(px []byte, a, b int) {
		i, wi, j, wj := ac[a-a0], aw[a-a0], bc[b-b0], bw[b-b0]
		var g, t [3]int32
		lift := false
		for c := 0; c < nc; c++ {
			g[c] = min(spineMaxGain, max(256, at(f.g[c], i, j, wi, wj)))
			t[c] = at(f.t[c], i, j, wi, wj)
			lift = lift || g[c] > 256
		}
		if lift {
			spineLift(px, g[:nc], t[:nc])
		}
	}
	if band.axis == 0 {
		parallel.For(b1-b0, parallel.MinRows, func(y0, y1 int) {
			for y := b0 + y0; y < b0+y1; y++ {
				row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
				for x := a0; x < a1; x++ {
					pixel(row[x*ch:(x+1)*ch], x, y)
				}
			}
		})
		return
	}
	parallel.For(a1-a0, parallel.MinRows, func(y0, y1 int) {
		for y := a0 + y0; y < a0+y1; y++ {
			row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
			for x := b0; x < b1; x++ {
				pixel(row[x*ch:(x+1)*ch], y, x)
			}
		}
	})
}

// spineLift 把像素 px（1 或 3 个通道）按每个通道的系数 g（256 的定点数，≥ 256）提亮，t 是这里提亮后的纸面值（旁边纸面）。字、线、
// 印章按系数乘（和纸面的比例不变）；跟纸面差得不多的（纸面的颗粒、JPEG 的噪点）离纸面的差只按 1 倍算（深的折缝提亮两三倍时
// 颗粒跟着放大，背景白化以后成了花斑，0002/0149）。按亮度定：乘出来的亮度比纸面暗 d，d ≤ D 时离纸面的差缩成 d·256/g，D～2D 之间
// 线性回到 d，D = t·(1 − 256/g)·spineGrain/256（t、g 是亮度的）；各通道离纸面的差按同一个比例缩（颜色不变）。
func spineLift(px []byte, g, t []int32) {
	var y [3]int32
	for c := range g {
		y[c] = (int32(px[c])*g[c] + 128) >> 8
	}
	yl, tl, gl := y[0], t[0], g[0]
	if len(g) == 3 {
		// 同 raster.Luma 的公式，但作用在 int32 上（t、g 是放大过的值，超出 8 位），不能直接用它。
		luma := func(v [3]int32) int32 { return (19595*v[0] + 38470*v[1] + 7471*v[2] + 1<<15) >> 16 }
		yl, tl, gl = luma(y), luma([3]int32(t)), luma([3]int32(g))
	}
	gl = max(gl, 257)
	d := tl - yl
	D := tl * (gl - 256) / gl * spineGrain >> 8
	f := int32(256) // 离纸面的差缩成原来的 f/256
	switch {
	case D <= 0 || d >= 2*D:
	case d <= D:
		f = 256 * 256 / gl
	default:
		k0 := D * 256 / gl // d = D 时的
		f = (k0 + (d-D)*(2*D-k0)/D) * 256 / d
	}
	for c := range g {
		v := y[c]
		if f < 256 {
			v = t[c] - (t[c]-y[c])*f/256
		}
		px[c] = byte(min(255, max(0, v)))
	}
}

// spineField 是提亮的系数和提亮后的纸面值（每个通道一张 n × m 的格子：n 格垂直书脊，m 格沿书脊；256 的定点数），只有
// [i0, i1) × [j0, j1) 里的格子有大于 1 的系数。
type spineField struct {
	n, m           int
	i0, i1, j0, j1 int
	g, t           [][]int32
}

// field 算提亮的系数（见文件开头的 4；按格子算，跟得上沿书脊变宽变窄的阴影）。[g0, g1) 是要提亮的段。
func (pr *spineProfile) field(r *raster.Raster, band spineBand, cell, g0, g1 int) *spineField {
	n := pr.n
	m := pr.gy
	if pr.axis == 1 {
		m = pr.gx
	}
	f := &spineField{n: n, m: m, j0: pr.starts[g0], j1: pr.starts[g1], i0: n, i1: 0}
	fc := &spineFieldCalc{pr: pr, f: f, g0: g0, g1: g1}
	fc.layout(band)
	if f.i0 >= f.i1 || f.j0 >= f.j1 {
		return nil
	}
	fc.ri0, fc.ri1 = max(fc.ri0, pr.lo), min(fc.ri1, pr.hi)
	fc.rj0, fc.rj1 = max(0, f.j0-spineLocalH), min(m, f.j1+spineLocalH)
	med := spineMedians(r, pr, cell, fc.ri0, fc.ri1, fc.rj0, fc.rj1)
	loc := make([]int, n*m)
	var vals []int
	for _, v := range med {
		g, t := make([]int32, n*m), make([]int32, n*m)
		for c := range g {
			g[c] = 256
		}
		f.g, f.t = append(f.g, g), append(f.t, t)
		vals = fc.localMedians(v, loc, vals)
		fc.gains(loc, g, t)
		for j := 0; j < m; j++ { // 段外的行照抄最近的一行
			if j < f.j0 || j >= f.j1 {
				src := min(max(j, f.j0), f.j1-1)
				copy(t[j*n:(j+1)*n], t[src*n:(src+1)*n])
			}
		}
	}
	return f
}

// spineSpan 是一段带（两页摊开的两半各一段）要提亮的格子 [b, e)，se 是书脊那头的一格，[rb, re) 是旁边纸面。
type spineSpan struct{ b, e, se, rb, re int }

// spineFieldCalc 是 [spineProfile.field] 算一张 [spineField] 的中间数据：要提亮的段 [g0, g1)、各段带（spans），算纸面值的格子
// [ri0, ri1)（垂直书脊）× [rj0, rj1)（沿书脊）。
type spineFieldCalc struct {
	pr                 *spineProfile
	f                  *spineField
	g0, g1             int
	spans              []spineSpan
	ri0, ri1, rj0, rj1 int
}

// layout 定各段带要提亮的格子：带里，再往纸面那边多带宽的 spineSpread%（至少 2 格；阴影在有的地方比曲线上的宽）；同时定 f 的
// [i0, i1) 和要算纸面值的格子 [ri0, ri1)（还没夹到 [lo, hi)）。
func (fc *spineFieldCalc) layout(band spineBand) {
	pr, f := fc.pr, fc.f
	fc.ri0, fc.ri1 = pr.n, 0
	for _, sd := range band.sides {
		sp := spineSpan{b: pr.lo + sd.b, e: pr.lo + sd.e, rb: pr.lo + sd.rb, re: pr.lo + sd.re}
		ext := max(2, (sp.e-sp.b)*spineSpread/100)
		if sd.rb >= sd.e { // 纸面在高的那头
			sp.se, sp.e = sp.b, min(sp.e+ext, pr.hi)
		} else {
			sp.se, sp.b = sp.e-1, max(sp.b-ext, pr.lo)
		}
		fc.spans = append(fc.spans, sp)
		f.i0, f.i1 = min(f.i0, sp.b), max(f.i1, sp.e)
		fc.ri0, fc.ri1 = min(fc.ri0, sp.b-1, sp.rb), max(fc.ri1, sp.e+1, sp.re)
	}
}

// localMedians 把一个通道的格子值 v 沿书脊 spineLocalH 格以内取中位数，写进 loc（段里的行；没有值的是 −1）。压着字、线的格子
// spineMedians 已经去掉了；取亮的分位会跟不上沿书脊变深的阴影。vals 是复用的缓冲，返回用过的。
func (fc *spineFieldCalc) localMedians(v, loc, vals []int) []int {
	n, f := fc.pr.n, fc.f
	for j := f.j0; j < f.j1; j++ {
		for i := 0; i < n; i++ {
			loc[j*n+i] = -1
			if i < fc.ri0 || i >= fc.ri1 {
				continue
			}
			vals = vals[:0]
			for jj := max(fc.rj0, j-spineLocalH); jj < min(fc.rj1, j+spineLocalH+1); jj++ {
				if x := v[jj*n+i]; x >= 0 {
					vals = append(vals, x)
				}
			}
			if len(vals) > 0 {
				loc[j*n+i] = raster.Median(vals)
			}
		}
	}
	return vals
}

// gains 按 loc（[spineFieldCalc.localMedians]）算段里每一行的提亮系数 g 和提亮后的纸面值 t。
func (fc *spineFieldCalc) gains(loc []int, g, t []int32) {
	pr, f, spans := fc.pr, fc.f, fc.spans
	n, ri0, ri1 := pr.n, fc.ri0, fc.ri1
	targets := make([]int, len(spans))
	for j := f.j0; j < f.j1; j++ {
		raw := slices.Clone(loc[j*n : (j+1)*n])
		spineFillGaps(raw[ri0:ri1])
		// 垂直书脊方向按 1:2:1 平均；书脊那头的一格不平均（那头的阴影最陡，平均会把它抬高；贴边的还挨着黑边）。
		sm := slices.Clone(raw)
		for i := ri0 + 1; i+1 < ri1; i++ {
			sm[i] = (raw[i-1] + 2*raw[i] + raw[i+1] + 2) / 4
		}
		for _, sp := range spans {
			sm[sp.se] = raw[sp.se]
		}
		// 沿书脊的权重：要提亮的段的头尾、不在图边的，spineTaper 格里逐渐减到 0（接上不提亮的段）。
		wt := 256
		if fc.g0 > 0 {
			wt = min(wt, (j-f.j0+1)*256/(spineTaper+1))
		}
		if fc.g1 < pr.k {
			wt = min(wt, (f.j1-j)*256/(spineTaper+1))
		}
		for k, sp := range spans {
			targets[k] = 0
			if ref := spineValid(sm[sp.rb:sp.re]); len(ref) > 0 {
				targets[k] = raster.Median(ref)
			}
			for i := sp.b; i < sp.e && targets[k] > 0; i++ {
				x := max(1, sm[i])
				gain := min(spineMaxGain, max(256, (targets[k]*256+x/2)/x))
				g[j*n+i] = int32(256 + (gain-256)*wt/256)
			}
		}
		// 提亮后的纸面值：每格用最近的那段带的旁边纸面（插值时带外的格子也要有）。
		for i := 0; i < n; i++ {
			best, dist := 0, n+1
			for k, sp := range spans {
				if d := max(sp.b-i, i-sp.e+1, 0); d < dist {
					best, dist = targets[k], d
				}
			}
			t[j*n+i] = int32(best)
		}
	}
}

// spineMedians 是提亮用的纸面值：垂直书脊 [i0, i1)、沿书脊 [j0, j1) 的格子里像素值的中位数，彩色图 R、G、B 各一张，
// 灰度图一张（按 [gy][gx] 换成 j·n + i 排，算的范围外是 −1）。找阴影用的纸面亮度（[paperGrid]）是亮的 10% 的，在陡的阴影边上偏亮
// （一格里亮的那头），提亮后阴影的两边留着两条灰带（0002/0149）；中位数在一格里是中间的亮度，噪点也平均掉。亮度的中位数比
// paperGrid 的暗到 spineContent% 以下的格子压着字、线（和带平行的图框线：0002/0166），算缺；全白、算不了的格子同 paperGrid
// （255、−1）。
func spineMedians(r *raster.Raster, pr *spineProfile, cell, i0, i1, j0, j1 int) [][]int {
	n, ch := pr.n, r.Ch
	out := make([][]int, ch)
	for c := range out {
		out[c] = make([]int, pr.gx*pr.gy)
		for k := range out[c] {
			out[c][k] = -1
		}
	}
	medianOf := func(h *[256]int32, half int32) int {
		acc := int32(0)
		for v := 0; v < 256; v++ {
			if acc += h[v]; acc >= half {
				return v
			}
		}
		return 255
	}
	parallel.For(j1-j0, 4, func(a, b int) {
		var hist [4][256]int32 // R、G、B（灰度图只用第一个）、亮度
		for j := j0 + a; j < j0+b; j++ {
			for i := i0; i < i1; i++ {
				gi, gj := i, j // 格子的列、行
				if pr.axis == 1 {
					gi, gj = j, i
				}
				c := gj*pr.gx + gi
				if v := pr.cells[c]; v < 0 || v == 255 {
					for k := 0; k < ch; k++ {
						out[k][j*n+i] = v
					}
					continue
				}
				x0, y0 := gi*cell, gj*cell
				x1, y1 := min(r.W, x0+cell), min(r.H, y0+cell)
				for k := range hist {
					clear(hist[k][:])
				}
				for y := y0; y < y1; y++ {
					row := r.Pix[(y*r.W+x0)*ch : (y*r.W+x1)*ch]
					for x := 0; x < len(row); x += ch {
						if ch == 1 {
							hist[3][row[x]]++
							continue
						}
						hist[0][row[x]]++
						hist[1][row[x+1]]++
						hist[2][row[x+2]]++
						hist[3][raster.Luma(row[x], row[x+1], row[x+2])]++
					}
				}
				half := int32((x1-x0)*(y1-y0)+1) / 2
				if medianOf(&hist[3], half)*100 < pr.cells[c]*spineContent {
					continue
				}
				if ch == 1 {
					out[0][j*n+i] = medianOf(&hist[3], half)
					continue
				}
				for k := 0; k < 3; k++ {
					out[k][j*n+i] = medianOf(&hist[k], half)
				}
			}
		}
	})
	return out
}

// brightenRun 是要提亮的段 [g0, g1)：整条的是所有段；只在一头的从找到的几段往另一头接着延长，到这条带在那一段上
// 不到 spineMinDepth% 深为止（阴影往一头渐渐变浅：0002/0149 的折缝在找到的下四段以上还有一段浅的）。
func (pr *spineProfile) brightenRun(band spineBand) (int, int) {
	g0, g1 := pr.r0, pr.r1
	if !pr.partial() {
		return g0, g1
	}
	deep := func(s int) bool {
		q := pr.q[s][pr.lo:pr.hi]
		for _, sd := range band.sides {
			in, ref := spineValid(q[sd.b:sd.e]), spineValid(q[sd.rb:sd.re])
			if len(in) > 0 && len(ref) > 0 && 1000-slices.Min(in)*1000/max(1, raster.Median(ref)) >= spineMinDepth*10 {
				return true
			}
		}
		return false
	}
	if g0 == 0 {
		for g1 < pr.k && deep(g1) {
			g1++
		}
	} else {
		for g0 > 0 && deep(g0-1) {
			g0--
		}
	}
	return g0, g1
}
