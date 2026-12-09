package layout

import (
	"math"
	"slices"

	"doclite/imaging/raster"
)

// 照片框：版面模型标成 image 的框里，按像素挑出真照片（连续调：证件照、照片、航拍照片），给背景白化用（框里的纸色
// 改用框外四周的纸色，照片不被拉白）。模型把图纸、地图、图表、流程图、手写也标成 image，认错了图纸上的折缝阴影就跟不上，所以
// 宁可漏掉、不能认错：每个条件都要过，拿不准的都不算。
//
// 依据是用户的真实扫描件（202 页，预览长边 2400；分数 ≥ 0.3、面积 ≥ 0.5% 的 image、chart、header_image 框 104 个，其中照片
// 19 个：18 张成绩单上的证件照，灰底带网点或蓝底，加一页整页的航拍照片；其余是图纸、地图、网点柱状图、饼图、折线图、流程图、
// 手写、页码）。下面的数都是在这 104 个框上量的。
//
//   - 类别、分数：19 张照片都是 image（0.91～0.96），图纸也有 0.97 的，分数分不开，靠像素；chart 不会是照片，header_image、
//     footer_image 在样本里都是页角上的页码。所以只看 image；分数门槛和印章（[sealMinScore]）一样，一次 Detect 两样都够用。
//   - 格子：约 1 mm（长边 / 300，8 像素）一格，记各通道的和、2×2 平均后亮度的最小和最大（2×2 平均把证件照灰底的细网点
//     平掉，1～2 像素的线还在）。纸色取框外一圈（窗口：每边往外框长边的 15%）格子亮度的第 85 百分位。
//   - "实"的格子：格子里最亮的也比纸暗 6% 以上，或者有颜色（蓝底）。照片矩形从模型的框开始收、放（边上一行实的过半）。
//     照片：矩形里实的 ≥ 90%（门槛 85%）、盖住模型框 ≥ 70%（门槛 60%）、和纸一样亮的像素 ≤ 6.6%（门槛 15%）。网点柱状图、
//     饼图的矩形只是柱子、饼，盖住框最多 49%。
//   - 整张图纸（13 个）：扫描仪的白底围着发黄的图纸，按框外的纸色整张都是实的。所以再按矩形自己最亮的一档（格子平均亮度的
//     第 90 百分位，图纸上就是它的纸）量：整块比它暗 6% 以上的格子，照片 ≥ 15%（门槛 10%），图纸 ≤ 5.4%；纸色上的细线、
//     网纹（最暗 < 0.7 倍、最亮够亮）和实的格子之比，照片 ≤ 1.1，图纸 ≥ 4.5（门槛 2）。复印成灰的作图区（平的灰底上画线）
//     也在这一条上去掉（实的 0.4%）。
//   - 深浅：实的格子按纸色每 1/16 一档、占 ≥ 3% 的档数，照片 5～9 档，灰底作图区 3 档，平涂的色块更少（门槛 4）。
//
// 结果：19 张照片都认出来，非照片一个没认错；每个非照片至少有两条不过，任一门槛放松 25% 也没有认错的。拿不准的两个：复印成灰
// 的地图（整片是灰的连续调，和照片分不开）算照片，复印的地图（灰底上密的线）不算。转成灰度结果一样。
//
// 照片框：模型的框和照片矩形合起来，外面一格里还有实的（≥ 10%，斜放的照片的角、底下压着的另一张照片）就再往外放（最多框边长的
// 15%），最后每边再放一格（照片的边落在半个格子里）。19 张照片框外没有和照片连着的实的格子。框比照片大一点不要紧：框里的纸照样
// 按四周的纸色白化。
//
// 认不出的：底色和纸差不多白（暗不到约 8%）的证件照、四周没有纸的照片（框占满整张图）、粗网点印的照片（网点比 2×2 大）。
// 一页所有框加起来约 2 ms（中位）、最多约 27 ms（16 个框的图纸页）。
//
// 文字行（审查后加的，[tooMuchText]）：像素上和照片分不开的"复印成灰的地图"（整片灰的连续调）上有几十个地名、标注，照片里几乎
// 没有成行的字。像素判定过了的框再用文字检测模型（服务端修图用的 imaging/docmodel，[Options.Text]）在框里数文字行，有
// photoMaxTextLines 行以上的不算照片。在用户的真实件上量的（框从预览上裁下来给模型）：19 张照片 0～2 行（18 张证件照 0 或 1 行：
// 脸、衣服常被当成一大块"字"，c-0011 底下一串编号是 1 行；整页效果图 2 行：标题和页码），仓库样本的照片页 2 行、0068 的证件照 0 行；
// 复印成灰的地图 30 行。门槛 5：照片最多的 2 行到它差一倍半，地图是它的 6 倍。证件照的框约 10 ms，整页大的框约 100 ms（M3 Pro，
// 模型一个线程；只有像素判定过了的框才跑，没有照片的页不多花时间）。文字检测模型用不了（服务端没装修图模型）时不查，只按像素判断，
// 那时复印成灰的地图会当成照片。

// photoMinScore 是候选框的最低分数（Detect 的 minScore 用它）。
const photoMinScore = 0.3

// photoMaxTextLines：照片框里的文字行有这么多行以上就不算照片（依据见文件开头）。
const photoMaxTextLines = 5

// tooMuchText：img 上的照片框 [x0, x1)×[y0, y1) 里文字检测模型找到 photoMaxTextLines 行以上的字（地图、图纸上的地名、标注），不算
// 照片。text 为 nil、模型用不了、出错时不查（返回 false，只按像素判断）。
func tooMuchText(img *raster.Raster, x0, y0, x1, y1 float64, text TextFinder) bool {
	if text == nil {
		return false
	}
	ix0, iy0 := max(0, int(math.Floor(x0))), max(0, int(math.Floor(y0)))
	ix1, iy1 := min(img.W, int(math.Ceil(x1))), min(img.H, int(math.Ceil(y1)))
	if ix1 <= ix0 || iy1 <= iy0 {
		return false
	}
	ch := img.Ch
	c := &raster.Raster{W: ix1 - ix0, H: iy1 - iy0, Ch: ch, Pix: make([]byte, (ix1-ix0)*(iy1-iy0)*ch)}
	for y := iy0; y < iy1; y++ {
		copy(c.Pix[(y-iy0)*c.W*ch:], img.Pix[(y*img.W+ix0)*ch:(y*img.W+ix1)*ch])
	}
	lines, ok := text.TextBoxes(c)
	return ok && len(lines) >= photoMaxTextLines
}

// photoBox：r 是版面模型在 img 上找到的一块（Detect 的结果，分数 ≥ photoMinScore，任何类别都可能传进来）。是照片时返回
// 照片框（img 的像素，可以带小数，在图内）和 true，否则 ok 为 false。
func photoBox(img *raster.Raster, r region) (x0, y0, x1, y1 float64, ok bool) {
	if img == nil || (img.Ch != 1 && img.Ch != 3) || len(img.Pix) != img.W*img.H*img.Ch {
		return 0, 0, 0, 0, false
	}
	// 坐标里有 NaN、无穷大时和也是。
	if s := r.X0 + r.Y0 + r.X1 + r.Y1; r.Label != "image" || !(r.Score >= photoMinScore) || math.IsNaN(s) || math.IsInf(s, 0) {
		return 0, 0, 0, 0, false
	}
	g := newPhotoGrid(img, r)
	if g == nil {
		return 0, 0, 0, 0, false
	}
	if f := g.measure(img); !f.isPhoto() {
		return 0, 0, 0, 0, false
	}
	return g.outBox(img)
}

// 门槛（依据见文件开头）。
const (
	photoCellDiv   = 300  // 格子边长 ≈ 图的长边 / photoCellDiv（取偶数；长边 2400 时 8 像素）
	photoMinCells  = 8    // 框的宽、高至少这么多格
	photoMarginK   = 0.15 // 窗口：框每边往外 max(4 格, 框长边 × photoMarginK)；框外的部分估纸色，也在里面找照片的边
	photoTone      = 0.06 // 格子里最亮的（2×2 平均后）也比参照暗这么多算"实"
	photoColor     = 0.12 // 按纸色归一后各通道最大减最小 ≥ 它算有颜色（也算实）
	photoInk       = 0.7  // 不实、最暗的（2×2 平均后）< 参照 × photoInk 的格子算"线"（细线、字、网纹）
	photoHalf      = 0.5  // 照片矩形的边：边上一行（列）实的格子过半
	photoMinFill   = 0.85 // 照片矩形里实的格子至少这么多
	photoMinCover  = 0.6  // 照片矩形至少盖住模型框的这么多
	photoMaxBright = 0.15 // 照片矩形里和纸一样亮的像素最多这么多
	photoMinSolid  = 0.1  // 照片矩形里按它自己最亮的一档算实的格子至少这么多
	photoLineK     = 2.0  // 按它自己最亮的一档算线的格子不超过实的这么多倍
	photoMinLevels = 4    // 实的格子的深浅（按纸色的 1/16 一档，占 ≥ 3% 的才算）至少这么多档
	photoGrowFrac  = 0.1  // 照片框外面一格里实的 ≥ 它就再往外放一格
	photoGrowMax   = 0.15 // 往外放最多框边长的这么多
)

// photoCell 是一个格子：各通道的和（灰度图只用第一个）、像素数、2×2 平均后亮度的最小、最大值。
type photoCell struct {
	sum      [3]int
	n        int
	min, max uint8
}

// photoGrid 是框四周一个窗口里的格子。坐标：像素 (x, y) 在格子 ((x−wx)/u, (y−wy)/u)。
type photoGrid struct {
	u, wx, wy, gw, gh  int
	gray               bool
	cells              []photoCell
	bi0, bj0, bi1, bj1 int        // 模型的框（中心在框里的格子）
	paperL             float64    // 纸的亮度（框外的格子）
	paper              [3]float64 // 纸色（各通道）
	solid              []bool     // 按纸色算实的格子
	ri0, rj0, ri1, rj1 int        // 照片矩形（格子）
}

// photoFeat 是判定用的特征（[photoGrid.measure]）。
type photoFeat struct {
	fill, cover, bright float64 // 照片矩形里实的比例、盖住模型框的比例、和纸一样亮的像素比例
	solidQ, lineQ       float64 // 按照片矩形自己最亮的一档：实的、线的格子比例
	levels              int     // 实的格子的深浅占几档
}

func (f photoFeat) isPhoto() bool {
	return f.fill >= photoMinFill && f.cover >= photoMinCover && f.bright <= photoMaxBright &&
		f.solidQ >= photoMinSolid && f.lineQ <= photoLineK*f.solidQ && f.levels >= photoMinLevels
}

// newPhotoGrid 建格子、估纸色。框太小、框外没有地方估纸色时是 nil。
func newPhotoGrid(img *raster.Raster, r region) *photoGrid {
	u := 2 * max(1, int(math.Round(float64(max(img.W, img.H))/(2*photoCellDiv))))
	bx0, by0 := max(int(math.Floor(r.X0)), 0), max(int(math.Floor(r.Y0)), 0)
	bx1, by1 := min(int(math.Ceil(r.X1)), img.W), min(int(math.Ceil(r.Y1)), img.H)
	if bx1-bx0 < photoMinCells*u || by1-by0 < photoMinCells*u {
		return nil
	}
	m := max(4*u, int(photoMarginK*float64(max(bx1-bx0, by1-by0))))
	wx, wy := max(bx0-m, 0), max(by0-m, 0)
	w, h := min(bx1+m, img.W)-wx, min(by1+m, img.H)-wy
	g := &photoGrid{u: u, wx: wx, wy: wy, gw: (w + u - 1) / u, gh: (h + u - 1) / u, gray: img.Ch == 1}
	g.cells = make([]photoCell, g.gw*g.gh)
	for k := range g.cells {
		g.cells[k].min = 255
	}
	g.scan(img, w, h)
	// 模型的框：中心在框里的格子。
	in := func(k, o, lo, hi int) bool { c := o + k*u + u/2; return c >= lo && c < hi }
	g.bi0, g.bj0 = g.gw, g.gh
	for i := range g.gw {
		if in(i, wx, bx0, bx1) {
			g.bi0, g.bi1 = min(g.bi0, i), i+1
		}
	}
	for j := range g.gh {
		if in(j, wy, by0, by1) {
			g.bj0, g.bj1 = min(g.bj0, j), j+1
		}
	}
	if !g.estimatePaper() {
		return nil
	}
	g.solid = make([]bool, len(g.cells))
	for k := range g.cells {
		c := &g.cells[k]
		g.solid[k] = float64(c.max) < g.paperL*(1-photoTone) || g.chroma(c) >= photoColor
	}
	return g
}

// scan 把窗口里的像素记进格子：和按原像素，最小、最大按 2×2 平均后的亮度（照片、底纹的网点平掉，1～2 像素的线还在）。
func (g *photoGrid) scan(img *raster.Raster, w, h int) {
	ch, u := img.Ch, g.u
	for y := 0; y < h; y += 2 {
		row := g.cells[(y/u)*g.gw:]
		for x := 0; x < w; x += 2 {
			c := &row[x/u]
			s, n := 0, 0
			for dy := 0; dy < 2 && y+dy < h; dy++ {
				p := img.Pix[((g.wy+y+dy)*img.W+g.wx+x)*ch:]
				for dx := 0; dx < 2 && x+dx < w; dx++ {
					if ch == 1 {
						c.sum[0] += int(p[0])
						s += 1000 * int(p[0])
					} else {
						c.sum[0] += int(p[0])
						c.sum[1] += int(p[1])
						c.sum[2] += int(p[2])
						s += 299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])
					}
					n++
					p = p[ch:]
				}
			}
			c.n += n
			l := uint8((s + 500*n) / (1000 * n))
			c.min, c.max = min(c.min, l), max(c.max, l)
		}
	}
}

func (g *photoGrid) inBox(i, j int) bool { return i >= g.bi0 && i < g.bi1 && j >= g.bj0 && j < g.bj1 }

// estimatePaper：框外格子平均亮度的第 85 百分位是纸的亮度，亮于第 70 百分位的格子的平均颜色是纸色（框外有字、线、照片的别处
// 也不碍事）。框外不到 8 格时估不了。
func (g *photoGrid) estimatePaper() bool {
	var ls []float64
	for j := range g.gh {
		for i := range g.gw {
			if !g.inBox(i, j) {
				ls = append(ls, g.lum(&g.cells[j*g.gw+i]))
			}
		}
	}
	if len(ls) < 8 {
		return false
	}
	slices.Sort(ls)
	g.paperL = ls[len(ls)*85/100]
	cut := ls[len(ls)*70/100]
	var s [3]float64
	n := 0
	for j := range g.gh {
		for i := range g.gw {
			c := &g.cells[j*g.gw+i]
			if !g.inBox(i, j) && g.lum(c) >= cut {
				for k := range s {
					s[k] += float64(c.sum[k]) / float64(c.n)
				}
				n++
			}
		}
	}
	for k := range s {
		g.paper[k] = max(s[k]/float64(n), 1)
	}
	if g.gray {
		g.paper[1], g.paper[2] = g.paper[0], g.paper[0]
	}
	return g.paperL >= 1
}

func (g *photoGrid) lum(c *photoCell) float64 {
	if g.gray {
		return float64(c.sum[0]) / float64(c.n)
	}
	// 格子的平均亮度：按通道的和算、不取整（和 raster.Luma 的逐像素取整不同，门槛按它调过）。
	return (0.299*float64(c.sum[0]) + 0.587*float64(c.sum[1]) + 0.114*float64(c.sum[2])) / float64(c.n)
}

// chroma 是格子的平均颜色按纸色归一后各通道最大减最小（灰度图是 0）。
func (g *photoGrid) chroma(c *photoCell) float64 {
	if g.gray {
		return 0
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for k := range 3 {
		q := float64(c.sum[k]) / float64(c.n) / g.paper[k]
		lo, hi = min(lo, q), max(hi, q)
	}
	return hi - lo
}

// solidFrac 是格子 [i0, i1) × [j0, j1)（夹到窗口里）中实的比例；空的范围是 -1。
func (g *photoGrid) solidFrac(i0, j0, i1, j1 int) float64 {
	i0, j0, i1, j1 = max(i0, 0), max(j0, 0), min(i1, g.gw), min(j1, g.gh)
	if i0 >= i1 || j0 >= j1 {
		return -1
	}
	t := 0
	for j := j0; j < j1; j++ {
		for i := i0; i < i1; i++ {
			if g.solid[j*g.gw+i] {
				t++
			}
		}
	}
	return float64(t) / float64((i1-i0)*(j1-j0))
}

// measure 找照片矩形（[photoGrid.fitRect]）、算特征。
func (g *photoGrid) measure(img *raster.Raster) photoFeat {
	g.fitRect()
	i0, j0, i1, j1 := g.ri0, g.rj0, g.ri1, g.rj1
	var f photoFeat
	f.fill = g.solidFrac(i0, j0, i1, j1)
	ix, iy := max(0, min(i1, g.bi1)-max(i0, g.bi0)), max(0, min(j1, g.bj1)-max(j0, g.bj0))
	f.cover = float64(ix*iy) / float64((g.bi1-g.bi0)*(g.bj1-g.bj0))
	f.levels, f.solidQ, f.lineQ = g.tones()
	f.bright = g.brightFrac(img)
	return f
}

// fitRect 找照片矩形（填 ri0、rj0、ri1、rj1）：从模型的框开始，边上一行（列）实的不过半就往里收，外面一行（列）实的过半就往外放，
// 直到不变。
func (g *photoGrid) fitRect() {
	i0, j0, i1, j1 := g.bi0, g.bj0, g.bi1, g.bj1
	for range 8 {
		n := 0
		for ; i1-i0 > 2 && g.solidFrac(i0, j0, i0+1, j1) < photoHalf; n++ {
			i0++
		}
		for ; i1-i0 > 2 && g.solidFrac(i1-1, j0, i1, j1) < photoHalf; n++ {
			i1--
		}
		for ; j1-j0 > 2 && g.solidFrac(i0, j0, i1, j0+1) < photoHalf; n++ {
			j0++
		}
		for ; j1-j0 > 2 && g.solidFrac(i0, j1-1, i1, j1) < photoHalf; n++ {
			j1--
		}
		for ; g.solidFrac(i0-1, j0, i0, j1) >= photoHalf; n++ {
			i0--
		}
		for ; g.solidFrac(i1, j0, i1+1, j1) >= photoHalf; n++ {
			i1++
		}
		for ; g.solidFrac(i0, j0-1, i1, j0) >= photoHalf; n++ {
			j0--
		}
		for ; g.solidFrac(i0, j1, i1, j1+1) >= photoHalf; n++ {
			j1++
		}
		if n == 0 {
			break
		}
	}
	g.ri0, g.rj0, g.ri1, g.rj1 = i0, j0, i1, j1
}

// tones 是照片矩形里实的格子的深浅分布（按纸色分 16 档，占到 3% 的档数），和按照片矩形自己最亮的一档（格子平均亮度的
// 第 90 百分位）算的实的、线的格子的比例。
func (g *photoGrid) tones() (levels int, solidQ, lineQ float64) {
	i0, j0, i1, j1 := g.ri0, g.rj0, g.ri1, g.rj1
	var ls []float64
	var hist [16]int
	nSolid := 0
	for j := j0; j < j1; j++ {
		for i := i0; i < i1; i++ {
			l := g.lum(&g.cells[j*g.gw+i])
			ls = append(ls, l)
			if g.solid[j*g.gw+i] {
				hist[min(15, max(0, int(16*(1-l/g.paperL))))]++
				nSolid++
			}
		}
	}
	for _, h := range hist {
		if nSolid > 0 && float64(h) >= 0.03*float64(nSolid) {
			levels++
		}
	}
	slices.Sort(ls)
	lq := ls[len(ls)*90/100]
	solid, line := 0, 0
	for j := j0; j < j1; j++ {
		for i := i0; i < i1; i++ {
			c := &g.cells[j*g.gw+i]
			switch {
			case float64(c.max) < lq*(1-photoTone):
				solid++
			case float64(c.min) < lq*photoInk:
				line++
			}
		}
	}
	return levels, float64(solid) / float64(len(ls)), float64(line) / float64(len(ls))
}

// brightFrac 是照片矩形里和纸一样亮（≥ 纸的亮度 × (1 − photoTone)）的像素的比例。
func (g *photoGrid) brightFrac(img *raster.Raster) float64 {
	px0, py0, px1, py1 := g.pixels(img, g.ri0, g.rj0, g.ri1, g.rj1)
	lim := 1000 * g.paperL * (1 - photoTone)
	bright := 0
	for y := py0; y < py1; y++ {
		p := img.Pix[(y*img.W+px0)*img.Ch:]
		for x := px0; x < px1; x++ {
			var l int
			if img.Ch == 1 {
				l = 1000 * int(p[0])
			} else {
				l = 299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])
			}
			if float64(l) >= lim {
				bright++
			}
			p = p[img.Ch:]
		}
	}
	return float64(bright) / float64((px1-px0)*(py1-py0))
}

// pixels 是格子范围对应的像素范围（夹到图里）。
func (g *photoGrid) pixels(img *raster.Raster, i0, j0, i1, j1 int) (x0, y0, x1, y1 int) {
	return max(g.wx+i0*g.u, 0), max(g.wy+j0*g.u, 0), min(g.wx+i1*g.u, img.W), min(g.wy+j1*g.u, img.H)
}

// outBox 是给出去的照片框：模型的框和照片矩形合起来，外面一圈还有实的格子（照片的边、斜放的照片的角）就再往外放，
// 最后每边再放一格，夹到图里。
func (g *photoGrid) outBox(img *raster.Raster) (x0, y0, x1, y1 float64, ok bool) {
	i0, j0 := min(g.bi0, g.ri0), min(g.bj0, g.rj0)
	i1, j1 := max(g.bi1, g.ri1), max(g.bj1, g.rj1)
	gx := max(1, int(photoGrowMax*float64(i1-i0)))
	gy := max(1, int(photoGrowMax*float64(j1-j0)))
	for k := 0; k < gx && g.solidFrac(i0-1, j0, i0, j1) >= photoGrowFrac; k++ {
		i0--
	}
	for k := 0; k < gx && g.solidFrac(i1, j0, i1+1, j1) >= photoGrowFrac; k++ {
		i1++
	}
	for k := 0; k < gy && g.solidFrac(i0, j0-1, i1, j0) >= photoGrowFrac; k++ {
		j0--
	}
	for k := 0; k < gy && g.solidFrac(i0, j1, i1, j1+1) >= photoGrowFrac; k++ {
		j1++
	}
	px0, py0, px1, py1 := g.pixels(img, i0-1, j0-1, i1+1, j1+1)
	return float64(px0), float64(py0), float64(px1), float64(py1), true
}
