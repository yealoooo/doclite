package imageedit

// 自动纠斜、自动去黑边（requirements 5.12）：都在预览用的缩小图上测（[Preview]，长边约 2400，同一张原图在修图窗口
// 和批量里是同一张缩小图，所以测出来一样），结果换算到全尺寸、记成具体数值。纯算法，结果只取决于输入的像素
// （三角函数只在开头算、换成定点数，投影、计数全是整数）。
//
// 纠斜（[detectSkew]）：灰度 → 阈值（Otsu，且至少比纸面暗 40）→ 去掉贴着图边的深色区域（黑边、底板；从图边泛洪）和
// 红色（印章）→ 只留字大小的连通块（照片、大片深色、印章、表格框线不算）→ 这些像素在 −15°～15° 上做投影：每个角度把像素
// 投到"转正之后的行"上，分数是相邻两行像素数之差的平方和（文字行转正时行的上下沿最陡，分数最高）。先 0.5° 一档粗找，再在
// 最好的附近 0.1° 一档细找，三点抛物线插值后按 0.1° 取整。测不出：字太少（空白页）、太多（大片深色），分数的峰不够高
// （最好的分数 < 各角度分数中位数的 skewMinPeak 倍：照片、没有成行的字），或峰顶在 ±15° 的边上（离边不到 skewEdge：
// 真正的峰多半在范围外，歪得超出范围或是照片、图案的纹路；真实扫描件里整页照片在这里测出 −15°）。有文字检测模型时和模型
// 找到的文字行互相印证（[chooseSkew]；和没把握的文字行差 2° 以上时测不出）。
//
// 去黑边（[detectCrop]）：在转过、纠斜之后的缩小图上，纸面亮度 P 取中间一块的 75% 分位；比 0.75P 暗（或纠斜后角上补白）的
// 像素算"纸外"。每条边逐行（逐列）从图边往里看：先跳过一圈不暗的边（扫描软件补的白框、盖板的白边，最宽 cropMaxFrame：
// 真实扫描件的黑条和图边之间普遍隔着这样一圈，原来要黑边贴着图边，都找不到），再往里连着的纸外有多宽：至少 4 成的行有
// ≥ minBorder 的深色、纸边是陡的（离纸边 3% 以内有比 0.5P 还暗的像素；书脊、折痕的阴影是慢慢变暗的），而且这些行上纸边的
// 位置排成一条直线（稳健拟合的残差小；照片、图案不会）才算这条边有黑边；和图边隔着白框的还要真的黑（每条线上黑边里最暗的
// 像素，中位数 ≤ cropFrameCore·P；复印件底边的灰条、书口不算，灰条上可能印着页码）。框的这条边取纸边位置的 90% 分位
// （偏里），再往里跳过纸边的阴影（亮度回到 0.9P 为止），但不越过字：比 0.7P 暗、不和图边或黑边连着的像素（孤立的一个像素
// 是噪点，黑边外面白框里的不算）。框边切过和黑边连着的字（压在黑条上的页码）时这条边不裁（[cropSide.cutsGlyph]）。
// 四条边都没有黑边、或有黑边但都不能裁时为 null。
//
// 一条边上找不到这样的黑边时（cropband.go）：纸的长边上再看相邻页的边、书口的灰带（翻页处露出的上一页和这一页之间的
// 阴影带，框裁在阴影带靠正文的一侧），再看细黑线（扫描床露出来的一两个像素宽的黑）。黑边、细黑线在框的角上一头宽一头窄
// （卷角）时，靠角的那一段黑也裁掉（[cropSide.wedge]）。
//
// 参数是在合成的公文扫描件上调的；后来在用户的真实扫描件（一卷档案 202 页）上加了白框、灰条、噪点、压在黑条上的
// 字几条；再后来在同一卷的小册子平扫页上加了相邻页的边、书口、细黑线、卷角。

import (
	"math"
	"slices"

	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

const (
	// skewRange、skewCoarse、skewFine：纠斜测的范围、粗找和细找的步长（度）。
	skewRange  = MaxDeskew
	skewCoarse = 0.5
	skewFine   = 0.1
	// skewMinPeak：最好的分数至少是各角度分数中位数的这么多倍，才算测得出（成行的字）。
	skewMinPeak = 2.0
	// skewEdge：测出的角度离 ±skewRange 不到这么多（度）算峰顶在范围的边上，测不出。
	skewEdge = 0.25
	// skewMaxPoints：投影最多用这么多个深色像素（多了按扫描顺序等间隔抽取）。
	skewMaxPoints = 400_000
	// textPaperQ、textMinContrast：取字的阈值至少比纸面（亮度的这个分位）暗这么多（[textMask]）。
	textPaperQ      = 0.80
	textMinContrast = 40
)

// luma 是灰度（单通道直接用；RGB 按 0.299/0.587/0.114，同 imgdecode 读成灰度的权重）。按千分之一取整（(299r + 587g + 114b + 500)
// / 1000），和 raster.Luma（16 位定点，解码、清理用）个别值差 1：纠斜、去黑边、转正等检测的门槛是按这个算法调的，不合并。
func luma(r *raster.Raster) []byte {
	if r.Ch == 1 {
		return r.Pix
	}
	g := make([]byte, r.W*r.H)
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		for i := y0 * r.W; i < y1*r.W; i++ {
			p := r.Pix[i*3 : i*3+3]
			g[i] = byte((299*int(p[0]) + 587*int(p[1]) + 114*int(p[2]) + 500) / 1000)
		}
	})
	return g
}

// reddish：明显偏红的像素（红章、红头），不算文字行。
func reddish(r *raster.Raster, i int) bool {
	if r.Ch != 3 {
		return false
	}
	p := r.Pix[i*3 : i*3+3]
	return int(p[0]) > int(p[1])+50 && int(p[0]) > int(p[2])+50
}

// floodFromEdges：从图的四条边出发，沿 pass 为 true 的像素（4 连通）能走到的地方。
func floodFromEdges(w, h int, pass []bool) []bool {
	return flood(w, h, pass, func(push func(int)) { pushEdges(w, h, push) })
}

// pushEdges 把图的四条边上的像素都给 push。
func pushEdges(w, h int, push func(int)) {
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
}

// flood：从 seeds 给出的像素出发，沿 pass 为 true 的像素（4 连通）能走到的地方（起点本身也要 pass）。
func flood(w, h int, pass []bool, seeds func(push func(int))) []bool {
	seen := make([]bool, w*h)
	stack := make([]int32, 0, 4096)
	push := func(i int) {
		if pass[i] && !seen[i] {
			seen[i] = true
			stack = append(stack, int32(i))
		}
	}
	seeds(push)
	for len(stack) > 0 {
		i := int(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		x, y := i%w, i/w
		if x > 0 {
			push(i - 1)
		}
		if x < w-1 {
			push(i + 1)
		}
		if y > 0 {
			push(i - w)
		}
		if y < h-1 {
			push(i + w)
		}
	}
	return seen
}

// textMask 是取字的第一步（自动纠斜、自动转正、测弯曲共用）：灰度 → 阈值（Otsu，且至少比纸面——亮度的 textPaperQ 分位——
// 暗 textMinContrast）→ 去掉和图边连着的深色（黑边、底板；从图边泛洪）和红色（印章、红头）。阈值不到 1（整张很暗）时 ok
// 为 false。
func textMask(r *raster.Raster) ([]bool, bool) {
	w, h := r.W, r.H
	g := luma(r)
	hist := raster.Histogram(g)
	paper := raster.Percentile(hist, textPaperQ)
	t := min(raster.Otsu(hist), paper-textMinContrast)
	if t <= 0 {
		return nil, false
	}
	dark := make([]bool, w*h)
	for i, v := range g {
		dark[i] = int(v) < t
	}
	border := floodFromEdges(w, h, dark)
	for i := range dark {
		dark[i] = dark[i] && !border[i] && !reddish(r, i)
	}
	return dark, true
}

// detectSkew 测 r（转过、没纠斜的缩小图）上文字行的倾斜：返回要纠正的角度（正数顺时针，同 Settings.Deskew.Angle，
// 按 0.1° 取整）；测不出时 ok 为 false。
func detectSkew(r *raster.Raster) (angle float64, ok bool) {
	w, h := r.W, r.H
	if w < 32 || h < 32 {
		return 0, false
	}
	dark, ok := textMask(r)
	if !ok {
		return 0, false
	}
	// 只用字大小的连通块（8 连通，外接框高不超过图高的 1/25）：照片、大片深色、印章、表格的框线都去掉。
	xs, ys := smallComponents(dark, w, h, max(8, h/25))
	score, ok := skewScore(xs, ys, w, h)
	if !ok {
		return 0, false
	}
	fine, fs, ok := skewPeak(score, 0)
	if !ok {
		return 0, false
	}
	fi := argmax(fs)
	a := fine[fi]
	if fi > 0 && fi < len(fs)-1 {
		s0, s1, s2 := float64(fs[fi-1]), float64(fs[fi]), float64(fs[fi+1])
		if d := s0 - 2*s1 + s2; d < 0 {
			a += 0.5 * (s0 - s2) / d * skewFine
		}
	}
	a = math.Round(a*10) / 10
	// 峰顶在范围的边上（离 ±15° 不到 skewEdge）：真正的峰多半在范围外——歪得超出 ±15°，或者是照片、图案的纹路（整页
	// 照片在这里测出 −15°），测不出。
	if math.Abs(a) > skewRange-skewEdge {
		return 0, false
	}
	if a == 0 {
		a = 0 // 去掉 -0
	}
	return a, true
}

// skewScore 是文字点（相对画布中心的 2 倍坐标）按角度投影的打分：点太少（空白页、几个污点）、太多（大片深色）时 ok 为
// false；多于 skewMaxPoints 时等距抽稀。xs、ys 会被改。
func skewScore(xs, ys []int32, w, h int) (score func(deg float64) int64, ok bool) {
	n := len(xs)
	if n < max(500, w*h/2000) || n > w*h*3/10 {
		return nil, false
	}
	if step := (n + skewMaxPoints - 1) / skewMaxPoints; step > 1 {
		k := 0
		for i := 0; i < n; i += step {
			xs[k], ys[k] = xs[i], ys[i]
			k++
		}
		xs, ys = xs[:k], ys[:k]
	}
	nb := int(math.Hypot(float64(w), float64(h))) + 4
	return func(deg float64) int64 { return projectionScore(xs, ys, deg, nb) }, true
}

// skewPeak 在 center ± skewRange 里按 skewCoarse 粗找投影的峰（峰不到中位数的 skewMinPeak 倍时 ok 为 false），再在峰的
// 两边按 skewFine 细找：返回细找的角度和分数。
func skewPeak(score func(float64) int64, center float64) (fine []float64, fs []int64, ok bool) {
	coarse := angles(center-skewRange, center+skewRange, skewCoarse)
	cs := scores(coarse, score)
	bi := argmax(cs)
	med := raster.Median(cs)
	if med <= 0 || float64(cs[bi]) < skewMinPeak*float64(med) {
		return nil, nil, false
	}
	fine = angles(max(center-skewRange, coarse[bi]-skewCoarse), min(center+skewRange, coarse[bi]+skewCoarse), skewFine)
	return fine, scores(fine, score), true
}

// smallComponents 是 dark 里外接框高不超过 maxH 的 8 连通块的像素，坐标是相对画布中心的 2 倍坐标（按扫描顺序）。
func smallComponents(dark []bool, w, h, maxH int) (xs, ys []int32) {
	var comp []int32
	raster.EachBlob(dark, w, h, func(i int) { comp = append(comp, int32(i)) }, func(b raster.Blob) bool {
		if b.Y1-b.Y0+1 <= maxH {
			for _, i := range comp {
				xs = append(xs, int32(2*(int(i)%w)+1-w))
				ys = append(ys, int32(2*(int(i)/w)+1-h))
			}
		}
		comp = comp[:0]
		return true
	})
	return xs, ys
}

// angles 是 [lo, hi] 上步长 step 的角度（按整数个 0.1° 算，避免浮点累加的误差）。
func angles(lo, hi, step float64) []float64 {
	l, hh, s := int(math.Round(lo*10)), int(math.Round(hi*10)), int(math.Round(step*10))
	var out []float64
	for v := l; v <= hh; v += s {
		out = append(out, float64(v)/10)
	}
	return out
}

// scores 并行算各角度的分数。
func scores(degs []float64, score func(float64) int64) []int64 {
	out := make([]int64, len(degs))
	parallel.For(len(degs), 1, func(i0, i1 int) {
		for i := i0; i < i1; i++ {
			out[i] = score(degs[i])
		}
	})
	return out
}

func argmax(v []int64) int {
	bi := 0
	for i, x := range v {
		if x > v[bi] {
			bi = i
		}
	}
	return bi
}

// projectionScore：把点（相对画布中心的 2 倍坐标）顺时针转 deg 度后的纵坐标 y' = x·sin + y·cos 按 1 像素分行计数，
// 分数是相邻两行计数之差的平方和。
func projectionScore(xs, ys []int32, deg float64, nb int) int64 {
	rad := deg * math.Pi / 180
	const frac = 16
	s := int64(math.Round(math.Sin(rad) * (1 << frac)))
	c := int64(math.Round(math.Cos(rad) * (1 << frac)))
	bins := make([]int32, nb)
	off := int64(nb/2) << (frac + 1)
	for i := range xs {
		b := (int64(xs[i])*s + int64(ys[i])*c + off) >> (frac + 1)
		bins[b]++
	}
	var sum int64
	for i := 1; i < nb; i++ {
		d := int64(bins[i] - bins[i-1])
		sum += d * d
	}
	return sum
}

// cropParams 是去黑边的参数（按缩小图的尺寸算）。
const (
	cropBorderDark    = 0.75 // 比纸面暗到这个比例算黑边（和图边连着时；同 paperPass 的门槛）
	cropVeryDark      = 0.50 // 黑边里要有比纸面暗到这个比例的像素，而且离纸边不超过 cropMaxTransition%（纸边是陡的）
	cropMaxTransition = 3
	cropTextDark      = 0.70 // 比纸面暗到这个比例算字（框不能越过）
	cropShadowEnd     = 0.90 // 纸边的阴影：亮度回到纸面的这个比例为止
	cropMinRows       = 0.4  // 至少这么多比例的行（列）上有黑边，这条边才算有黑边
	cropMaxScan       = 0.4  // 从边往里最多找这么远（图宽、高的比例）的纸边
	// cropMaxFrame：黑边和图边之间可以隔着一圈不暗的边（扫描软件补的白框、扫描仪盖板的白边），最宽这么多（长边的千分之一，
	// 缩小图上约 60 像素）。真实扫描件的黑条外面普遍有 10～40 像素（缩小图上）的白框，原来要黑边贴着图边，都找不到。
	cropMaxFrame = 25
	// cropFrameCore：和图边隔着白框的黑边要真的黑，每条线上最暗的像素（中位数）不超过纸面的这个比例（黑条、黑底板
	// 0～0.25P；复印件底边的灰条、书口 0.31～0.48P，复印件底边的灰条上印着页码）。
	cropFrameCore = 0.28
	// cropGlyphMin、cropGlyphInk：框边切过的和黑边连着的一块算字（这条边不裁，[cropSide.cutsGlyph]）要横着至少这么多条线、
	// 里面很暗的像素至少这么多，伸进纸面至少 minBorder（压在黑条上的页码伸进纸面 20 多像素、很暗的像素一百多个；
	// 黑条边上的毛刺只伸进几个像素）。
	cropGlyphMin = 3
	cropGlyphInk = 5
)

// detectCrop 在 r（转过、纠斜之后的缩小图）上找纸面：返回框 [x0, x1)×[y0, y1)（r 上的坐标）。outside 标出纠斜后角上补白的
// 像素（没纠斜时为 nil）：它们不是纸，和图边一样算"纸外"的起点。没有明显的黑边时 ok 为 false。
func detectCrop(r *raster.Raster, outside []bool) (x0, y0, x1, y1 int, ok bool) {
	w, h := r.W, r.H
	if w < 32 || h < 32 {
		return 0, 0, 0, 0, false
	}
	pg := newCropPage(r, outside)
	if pg == nil {
		return 0, 0, 0, 0, false
	}
	c := &cropFind{pg: pg, w: w, h: h}
	// 四条边。左：第 line 行从左往右第 k 个；右：从右往左；上、下同理。
	c.sides = [4]cropSide{
		{h, w, func(y, k int) int { return y*w + k }, pg},
		{h, w, func(y, k int) int { return y*w + w - 1 - k }, pg},
		{w, h, func(x, k int) int { return k*w + x }, pg},
		{w, h, func(x, k int) int { return (h-1-k)*w + x }, pg},
	}
	if !c.findBands() {
		return 0, 0, 0, 0, false
	}
	c.markOff()
	e, lim := c.edges()
	c.wedges(&e, lim)
	c.keepGlyphs(&e)
	x0, y0, x1, y1 = e[0], e[2], w-e[1], h-e[3]
	if x0 == 0 && y0 == 0 && x1 == w && y1 == h {
		return 0, 0, 0, 0, false // 黑边都没法裁（找到了但会切到字）
	}
	if x1-x0 < w*3/10 || y1-y0 < h*3/10 {
		return 0, 0, 0, 0, false
	}
	return x0, y0, x1, y1, true
}

// minPaper：纸面亮度低于它的不像纸（不找黑边、装订孔）。
const minPaper = 80

// paperPass 是纸面亮度 P（中间一块的 75% 分位：字只占一小部分，黑边在外圈）和"纸外"的候选（比 0.75P 暗，或 outside 标出的
// 纠斜后角上补白的）；P 低于 minPaper 时 ok 为 false。
func paperPass(g []byte, w, h int, outside []bool) (paper int, pass []bool, ok bool) {
	var hist [256]int
	for y := h / 4; y < h*3/4; y++ {
		for _, v := range g[y*w+w/4 : y*w+w*3/4] {
			hist[v]++
		}
	}
	paper = raster.Percentile(&hist, 0.75)
	if paper < minPaper {
		return paper, nil, false
	}
	tb := paper * 3 / 4
	pass = make([]bool, w*h)
	for i, v := range g {
		pass[i] = int(v) < tb || (outside != nil && outside[i])
	}
	return paper, pass, true
}

// newCropPage 算一页的纸面亮度和门槛（见 [cropPage]）；纸面太暗（不像纸）时返回 nil。
func newCropPage(r *raster.Raster, outside []bool) *cropPage {
	w, h := r.W, r.H
	g := luma(r)
	p, pass, ok := paperPass(g, w, h, outside)
	if !ok {
		return nil
	}
	paper := float64(p)
	tb, tt := int(paper*cropBorderDark), int(paper*cropTextDark)
	long := max(w, h)
	return &cropPage{g: g, paper: paper, pass: pass, dark: func(i int) bool { return int(g[i]) < tb && (outside == nil || !outside[i]) },
		textDark: tt, shadowEnd: int(paper * cropShadowEnd), veryDark: int(paper * cropVeryDark), frameCore: int(paper * cropFrameCore),
		minBorder: max(3, (long*3+500)/1000), frame: max(4, (long*cropMaxFrame+500)/1000), glyphMax: max(8, long/25)}
}

// cropFind 是 [detectCrop] 找纸面的中间结果：一页的公共数据、四条边（左、右、上、下）、各边找到的黑边（bands；valley 是按书口
// 灰带找到的）。
type cropFind struct {
	pg     *cropPage
	w, h   int
	sides  [4]cropSide
	bands  [4][]cropObs
	valley [4]bool
}

// findBands 找四条边的黑边；黑边找不到时：纸的长边上看相邻页的边、书口的灰带，再看细黑线（cropband.go）。一条都没有时返回 false。
func (c *cropFind) findBands() bool {
	found := false
	for i, sd := range c.sides {
		c.bands[i] = sd.band()
		if c.bands[i] == nil && sd.lines >= sd.length {
			c.bands[i] = sd.valley()
			c.valley[i] = c.bands[i] != nil
		}
		if c.bands[i] == nil {
			c.bands[i] = sd.thinBand()
		}
		found = found || c.bands[i] != nil
	}
	return found
}

// markOff 标出纸外（pg.off）：和图边（或纠斜补白的角）连着的深色，加上找到的黑边（和图边隔着白框的也算）和它连着的深色。
func (c *cropFind) markOff() {
	w, h := c.w, c.h
	c.pg.off = flood(w, h, c.pg.pass, func(push func(int)) {
		pushEdges(w, h, push)
		for i, band := range c.bands {
			for _, o := range band {
				for k := o.start; k < o.pos; k++ {
					push(c.sides[i].at(o.line, k))
				}
			}
		}
	})
}

// edges 定各边的框（e，离边的像素数；没有黑边的是 0）和字挡住的界限（lim）。字（框不能越过）：比 0.7P 暗、不在纸外的像素，
// 上下左右至少有一个也是（孤立的一个像素是噪点：白框里零星的噪点原来会让整条边不裁）。
func (c *cropFind) edges() (e, lim [4]int) {
	w, h, g, pg := c.w, c.h, c.pg.g, c.pg
	tt := pg.textDark
	ink := func(i int) bool { return int(g[i]) < tt && !pg.off[i] }
	text := func(i int) bool {
		x, y := i%w, i/w
		return ink(i) && (x > 0 && ink(i-1) || x < w-1 && ink(i+1) || y > 0 && ink(i-w) || y < h-1 && ink(i+w))
	}
	for i, band := range c.bands {
		switch {
		case c.valley[i]:
			lim[i] = c.sides[i].textLimit(band, text, outerStart(band))
			e[i] = c.sides[i].edge(band, lim[i], 98)
		case band != nil:
			lim[i] = c.sides[i].textLimit(band, text, 0)
			e[i] = c.sides[i].edge(band, lim[i], 90)
		}
	}
	return e, lim
}

// wedges：卷角处一头宽一头窄的黑边（[cropSide.wedge]）：靠框的角还连着的黑，再往里裁一点。
func (c *cropFind) wedges(e *[4]int, lim [4]int) {
	for i := range e {
		if e[i] > 0 && !c.valley[i] {
			lo, hi := c.along(*e, i)
			e[i] += c.sides[i].wedge(e[i], lo, hi, max(c.pg.minBorder, c.sides[i].length*3/100), lim[i])
		}
	}
}

// along 是第 i 条边在框 e 里的那一段：左右两边是 [上, 下)，上下两边是 [左, 右)。
func (c *cropFind) along(e [4]int, i int) (lo, hi int) {
	if i >= 2 {
		return e[0], c.w - e[1]
	}
	return e[2], c.h - e[3]
}

// keepGlyphs：框边切过和黑边连着的字的、相邻页的边上有东西穿过的，这条边不裁；不裁了以后框变大，别的边再看一遍。
func (c *cropFind) keepGlyphs(e *[4]int) {
	w, h := c.w, c.h
	var seen []bool
	for changed := true; changed; {
		changed = false
		for i := range e {
			if e[i] == 0 {
				continue
			}
			lo, hi := c.along(*e, i)
			if seen == nil {
				seen = make([]bool, w*h)
			} else {
				clear(seen)
			}
			sd := c.sides[i]
			if sd.cutsGlyph(e[i], lo, hi, seen) || c.valley[i] && sd.crosses(e[i], lo, hi, max(4, sd.length/100)) {
				e[i], changed = 0, true
			}
		}
	}
}

// cropSide 是图的一条边：lines 条线，每条从边往里 length 个像素，at 给出第 line 条线上离边第 k 个像素的下标。
type cropSide struct {
	lines, length int
	at            func(line, k int) int
	pg            *cropPage
}

// cropPage 是去黑边检测时一页（缩小图转过、纠斜之后）的公共数据，四条边（[cropSide]）共用：灰度 g、纸面亮度 paper（P）和按它定的
// 几个门槛、按图的长边定的几个尺寸、"纸外"的像素。
type cropPage struct {
	g     []byte
	paper float64
	// pass 是"纸外"的候选（比 0.75P 暗，或纠斜后角上补白的），dark 是其中真的暗的（不算补白的角）；off 是和图边、黑边连着的纸外
	// （定了黑边之后才有）。
	pass []bool
	dark func(int) bool
	off  []bool
	// 门槛（亮度）：字（cropTextDark·P）、纸边阴影到头（cropShadowEnd·P）、很暗（cropVeryDark·P）、和图边隔着白框的黑边要多黑
	// （cropFrameCore·P）。
	textDark, shadowEnd, veryDark, frameCore int
	// minBorder 是黑边至少多宽，frame 是黑边外最宽的白框，glyphMax 是字的大小上限（像素，按图的长边定）。
	minBorder, frame, glyphMax int
}

// cropObs 是一条线上的黑边：从离边 start 个像素到 pos（不含）是纸外，pos 是纸边。
type cropObs struct{ line, start, pos int }

// band 看这条边有没有黑边：有的话返回排成直线的那些线上的黑边（[cropSide.edge] 由它定框），没有为 nil。纸外的候选（pass、dark）见
// [cropPage]。
func (sd cropSide) band() []cropObs {
	pass, dark, g, veryDark, coreDark, minBorder, frame := sd.pg.pass, sd.pg.dark, sd.pg.g, sd.pg.veryDark, sd.pg.frameCore,
		sd.pg.minBorder, sd.pg.frame
	lines, length, at := sd.lines, sd.length, sd.at
	scan := int(float64(length) * cropMaxScan)
	maxTransition := max(4, length*cropMaxTransition/100)
	var bordered []cropObs
	valid := 0
	for l := 0; l < lines; l++ {
		// 先跳过图边上一圈不暗的边（白框，最多 frame 个像素），再往里连着的都是纸外。
		start := 0
		for start < min(frame, scan) && !pass[at(l, start)] {
			start++
		}
		if start == min(frame, scan) {
			valid++ // 这条线上没有黑边
			continue
		}
		k, dk := start, 0
		for k < scan && pass[at(l, k)] {
			if dark(at(l, k)) {
				dk++
			}
			k++
		}
		if k >= scan {
			continue // 整条线都在纸外（上下的黑边）
		}
		valid++
		if dk < minBorder {
			continue
		}
		// 纸边要陡：离纸边 maxTransition 以内有很暗（< 0.5P）的像素。书脊、折痕的阴影是慢慢变暗的，不算黑边。
		for j := k - 1; j >= max(start, k-maxTransition); j-- {
			if i := at(l, j); dark(i) && int(g[i]) < veryDark {
				bordered = append(bordered, cropObs{l, start, k})
				break
			}
		}
	}
	if valid < lines*3/10 || len(bordered) < max(8, int(cropMinRows*float64(valid))) {
		return nil
	}
	inliers := straight(bordered, max(2, length/200))
	if inliers == nil {
		return nil
	}
	// 和图边隔着白框的，要真的黑：每条线上黑边里最暗的像素，中位数不超过 coreDark（扫描仪盖板、书外的黑底）。灰的条（复印件
	// 的边、书口）上可能印着页码，不裁（纸的长边上的书口、相邻页的边另看，[cropSide.valley]）。
	starts := make([]int, len(inliers))
	for i, o := range inliers {
		starts[i] = o.start
	}
	if raster.Median(starts) > 0 && raster.Median(sd.cores(inliers)) > coreDark {
		return nil
	}
	return inliers
}

// straight：纸边要是一条直线。pos = a + b·line，斜率取相隔半数的两点的斜率的中位数、截距取中位数（角上转到另一条边的线
// 不影响），残差的中位数不超过 maxRes；返回直线附近的那些线，不是直线时为 nil。
func straight(obs []cropObs, maxRes int) []cropObs {
	n := len(obs)
	half := n / 2
	slopes := make([]float64, 0, n-half)
	for i := 0; i+half < n; i++ {
		p, q := obs[i], obs[i+half]
		slopes = append(slopes, float64(q.pos-p.pos)/float64(q.line-p.line))
	}
	slices.Sort(slopes)
	b := slopes[len(slopes)/2]
	icp := make([]float64, n)
	for i, o := range obs {
		icp[i] = float64(o.pos) - b*float64(o.line)
	}
	slices.Sort(icp)
	a := icp[n/2]
	res := make([]int64, n)
	for i, o := range obs {
		res[i] = int64(math.Abs(float64(o.pos) - (a + b*float64(o.line))))
	}
	medRes := raster.Median(res)
	if medRes > int64(maxRes) {
		return nil
	}
	inliers := obs[:0:0]
	for i, o := range obs {
		if res[i] <= max(3, 3*medRes) {
			inliers = append(inliers, o)
		}
	}
	return inliers
}

// cores 是每条线上纸外那一段（[start, pos)）里最暗的像素。
func (sd cropSide) cores(obs []cropObs) []int {
	g := sd.pg.g
	cores := make([]int, len(obs))
	for i, o := range obs {
		cores[i] = 255
		for k := o.start; k < o.pos; k++ {
			cores[i] = min(cores[i], int(g[sd.at(o.line, k)]))
		}
	}
	return cores
}

// cutsGlyph：框的这条边（离图边 e，框里的一段是第 [lo, hi) 条线）切过一个和黑边连着的字（压在黑条上的页码……）。从框边上
// 纸外的像素往里，沿纸外的像素（4 连通，只看框里）连成块：有一块伸进纸面至少 minReach 个像素、横着至少 cropGlyphMin 条线、
// 里面比 0.5P 还暗的像素至少 cropGlyphInk 个，长宽都不超过 glyphMax（字的大小；更大的是另一条边的黑边、底板），而且不碰到
// 框的角（角上连着的是另一条边的黑条）时为 true。字和黑条连在一起，分不出字在黑条里的那一半，所以这条边不裁。
func (sd cropSide) cutsGlyph(e, lo, hi int, seen []bool) bool {
	off, g, veryDark, minReach, glyphMax := sd.pg.off, sd.pg.g, sd.pg.veryDark, sd.pg.minBorder, sd.pg.glyphMax
	if e >= sd.length {
		return false
	}
	type pt struct{ line, k int }
	var stack []pt
	for l := lo; l < hi; l++ {
		i := sd.at(l, e)
		if !off[i] || seen[i] {
			continue
		}
		seen[i] = true
		first, last, reach, ink := l, l, e, 0
		stack = append(stack[:0], pt{l, e})
		for len(stack) > 0 {
			p := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			first, last, reach = min(first, p.line), max(last, p.line), max(reach, p.k)
			if p.k > e && int(g[sd.at(p.line, p.k)]) < veryDark {
				ink++
			}
			for _, q := range [4]pt{{p.line - 1, p.k}, {p.line + 1, p.k}, {p.line, p.k - 1}, {p.line, p.k + 1}} {
				if q.line < lo || q.line >= hi || q.k < e || q.k >= sd.length {
					continue
				}
				if i := sd.at(q.line, q.k); off[i] && !seen[i] {
					seen[i] = true
					stack = append(stack, q)
				}
			}
		}
		if first > lo && last < hi-1 && reach-e >= minReach && last-first+1 >= cropGlyphMin && ink >= cropGlyphInk &&
			last-first < glyphMax && reach-e < glyphMax {
			return true
		}
	}
	return false
}

// textLimit 是这一侧离边最近的字到边的距离。有黑边的线上黑边外面（白框里）的不算：那是纸外的东西；没有黑边的线上
// 离边 outer 以内的也不算（相邻页的边：外面那一页上的页码、表格；别的为 0）。
func (sd cropSide) textLimit(band []cropObs, text func(int) bool, outer int) int {
	skip := make([]int, sd.lines)
	for l := range skip {
		skip[l] = outer
	}
	for _, o := range band {
		skip[o.line] = o.start
	}
	best := sd.length
	for l := 0; l < sd.lines; l++ {
		for k := skip[l]; k < best; k++ {
			if text(sd.at(l, k)) {
				best = k
				break
			}
		}
	}
	return best
}

// edge 是框的这条边离图边多远：黑边上纸边位置的 q% 分位（偏里；黑边 90，相邻页的边、书口的灰带 98：整条都要裁掉），再往里
// 跳过纸边的阴影，但不越过字（字离这条边 textLimit）。
func (sd cropSide) edge(band []cropObs, textLimit, q int) int {
	g, shadowEnd := sd.pg.g, sd.pg.shadowEnd
	pos := make([]int64, len(band))
	for i, o := range band {
		pos[i] = int64(o.pos)
	}
	slices.Sort(pos)
	e := int(pos[len(pos)*q/100])
	// 纸边的阴影：从纸边往里，亮度回到 0.9P 为止（各线取中位数，最多 2% 的长度）。
	maxShadow := max(2, sd.length/50)
	sh := make([]int64, 0, len(band))
	for _, o := range band {
		k := 0
		for k < maxShadow && e+k < sd.length && int(g[sd.at(o.line, e+k)]) < shadowEnd {
			k++
		}
		sh = append(sh, int64(k))
	}
	e += int(raster.Median(sh)) + 1
	// 不越过字：框至少留 2 个像素。
	if textLimit-2 < e {
		e = max(0, textLimit-2)
	}
	return e
}

// Detector 是这张缩小图上的自动检测（[AutoDetector] 的实现）。转过、纠斜、弯曲矫正之后的图和图外掩码按（方向, 角度, 网格）
// 留着上一次的：同一次合成里先测纠斜、再测弯曲、再找黑边和装订孔，旋转、纠斜、矫正都只做一次（能从上一次
// 接着做的接着做）。一个 AutoDetector 不并发用，用完就丢（不长期占着内存）；同一张 Preview 可以同时有几个。
func (p *Preview) Detector() AutoDetector { return &previewDetector{p: p} }

type previewDetector struct {
	p *Preview
	// 上一次的几何：缩小图按 deg、angle、dw 转过、纠斜、矫正之后的图 img；outside 是其中补白的像素（要的时候才算，
	// hasOutside 表示算过，没纠斜、没矫正时是 nil）。
	deg        int
	angle      float64
	dw         *Dewarp
	img        *raster.Raster
	outside    []bool
	hasOutside bool
	// text 是文字检测模型找到的框（[previewDetector.textBoxes]；换几何时留着）。
	text textCache
}

// geometry 是缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正之后的图；withOutside 时另给图外掩码（[outsideMask]）。
// 返回的图、掩码是共用的，不能改。
func (d *previewDetector) geometry(deg int, angle float64, dw *Dewarp, withOutside bool) (*raster.Raster, []bool) {
	if d.img == nil || d.deg != deg || d.angle != angle || !d.dw.Equal(dw) {
		var r *raster.Raster
		switch {
		case d.img != nil && d.deg == deg && d.dw == nil && d.angle == angle: // 只差弯曲矫正
			r = d.img
		case d.img != nil && d.deg == deg && d.dw == nil && d.angle == 0: // 转过、没纠斜
			r = deskew(d.img, angle)
		default:
			r = deskew(raster.Rotate(d.p.Img, deg), angle)
		}
		if dw != nil {
			r = dewarp(r, dw)
		}
		*d = previewDetector{p: d.p, deg: deg, angle: angle, dw: dw.clone(), img: r, text: d.text}
	}
	if withOutside && !d.hasOutside {
		d.outside, d.hasOutside = outsideMask(d.img.W, d.img.H, angle, dw), true
	}
	return d.img, d.outside
}

// outsideMask 是 w×h 的图按 angle 纠斜、按 d 弯曲矫正之后补白的像素（来自原图以外；找黑边、装订孔时和图边一样算纸外的
// 起点）：同一套变换转一张全黑的图，变白的就是。没纠斜、没矫正时为 nil。
func outsideMask(w, h int, angle float64, d *Dewarp) []bool {
	if angle == 0 && d == nil {
		return nil
	}
	r := &raster.Raster{W: w, H: h, Ch: 1, Pix: make([]byte, w*h)}
	r = deskew(r, angle)
	if d != nil {
		r = dewarp(r, d)
	}
	out := make([]bool, w*h)
	for i, v := range r.Pix {
		out[i] = v > 127
	}
	return out
}

// DetectOrient 在缩小图（只按文件里的方向转正）上测这一页应该用的 settings.rotate（自动转正）：方向模型优先，规则法兜底
// （[detectOrientAuto]）；测不出（空白页、照片、模型没把握且规则法证据不够）时 ok 为 false。
func (d *previewDetector) DetectOrient() (int, bool) {
	return d.p.env.detectOrientAuto(d.p.Img)
}

// DetectDeskew 在缩小图按 deg 转过、没纠斜的图上测文字行的倾斜（自动纠斜）：返回要纠正的角度（0.1° 一档，正数顺时针）；
// 测不出（空白页、照片、没有成行的字）时 ok 为 false。投影法（[detectSkew]）和文字检测模型的文字框（[chooseSkew]）
// 互相印证，没有模型时只用投影法。
func (d *previewDetector) DetectDeskew(deg int) (float64, bool) {
	r, _ := d.geometry(deg, 0, nil, false)
	angle, ok := detectSkew(r)
	boxes, mok := d.textBoxes(deg, 0, nil)
	if !mok {
		return angle, ok
	}
	ts := textSkew(boxes)
	a, aok, mixed := chooseSkew(angle, ok, ts)
	if log := d.p.env.log; mixed && log != nil {
		log.Info("自动纠斜：文字框和投影法测得不一样", "text", ts.Angle, "n", ts.N, "lines", ts.FromLines,
			"strong", ts.Strong, "projection", angle, "use", a, "ok", aok)
	}
	return a, aok
}

// DetectDewarp 在缩小图按 deg、angle 转过、纠斜之后的图上测文字行的弯曲（弯曲矫正的"自动"、批量的弯曲矫正）：返回这一页
// 该用的网格；测不出（没有成行的横排字）、行本来就直时为 nil。
func (d *previewDetector) DetectDewarp(deg int, angle float64) *Dewarp {
	r, _ := d.geometry(deg, angle, nil, false)
	return detectDewarp(r)
}

// DetectCrop 在缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正（可为 nil）之后的图上找纸面（自动去黑边）：返回全尺寸、
// 旋转纠斜之后的整数坐标的框（Mode 为空）；纸边外没有明显的深色边、找不到纸边时为 nil。
func (d *previewDetector) DetectCrop(deg int, angle float64, dw *Dewarp) *Crop {
	r, outside := d.geometry(deg, angle, dw, true)
	x0, y0, x1, y1, ok := detectCrop(r, outside)
	if !ok {
		return nil
	}
	if boxes, ok := d.textBoxes(deg, angle, dw); ok {
		x0, y0, x1, y1 = cropAroundText(x0, y0, x1, y1, boxes, r.W, r.H)
	}
	gw, gh := GeometrySize(d.p.Info.Width, d.p.Info.Height, deg)
	// 换算到全尺寸：左上取下整、右下取上整（框里的东西不会少），落在图内。
	fx0, fy0, fx1, fy1 := toFull([4]int{x0, y0, x1, y1}, r.W, r.H, gw, gh)
	if fx1 <= fx0 || fy1 <= fy0 {
		return nil
	}
	return &Crop{X: fx0, Y: fy0, W: fx1 - fx0, H: fy1 - fy0}
}
