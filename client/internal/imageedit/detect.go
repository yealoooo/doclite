package imageedit

// 自动纠斜、自动去黑边（requirements 5.12，M12-4）：都在预览用的缩小图上测（[Preview]，长边约 2400，同一张原图在修图窗口
// 和批量里是同一张缩小图，所以测出来一样），结果换算到全尺寸、记成具体数值。纯算法，结果只取决于输入的像素
// （三角函数只在开头算、换成定点数，投影、计数全是整数）。
//
// 纠斜（[detectSkew]）：灰度 → 阈值（Otsu，且至少比纸面暗 40）→ 去掉贴着图边的深色区域（黑边、底板；从图边泛洪）和
// 红色（印章）→ 只留字大小的连通块（照片、大片深色、印章、表格框线不算）→ 这些像素在 −15°～15° 上做投影：每个角度把像素
// 投到"转正之后的行"上，分数是相邻两行像素数之差的平方和（文字行转正时行的上下沿最陡，分数最高）。先 0.5° 一档粗找，再在
// 最好的附近 0.1° 一档细找，三点抛物线插值后按 0.1° 取整。测不出：字太少（空白页）、太多（大片深色），或分数的峰不够高
// （最好的分数 < 各角度分数中位数的 skewMinPeak 倍：照片、没有成行的字）。
//
// 去黑边（[detectCrop]）：在转过、纠斜之后的缩小图上，纸面亮度 P 取中间一块的 75% 分位；比 0.75P 暗、和图边（或纠斜后角上
// 补白的地方）连着的像素算"纸外"。每条边逐行（逐列）看纸外有多宽：至少 4 成的行有 ≥ minBorder 的深色、纸边是陡的（离纸边
// 3% 以内有比 0.5P 还暗的像素；书脊、折痕的阴影是慢慢变暗的），而且这些行上纸边的位置排成一条直线（稳健拟合的残差小；
// 照片、图案不会）才算这条边有黑边。框的这条边取纸边位置的 90% 分位（偏里），再往里跳过纸边的阴影（亮度回到 0.9P 为止），
// 但不越过字（比 0.7P 暗、不在纸外的像素）。四条边都没有黑边时为 null。
//
// 参数是在合成的公文扫描件上调的（M12-4，还没有真实样本）；拿到真实扫描件后重调这些常量。

import (
	"cmp"
	"math"
	"runtime"
	"slices"
	"sync"
)

const (
	// skewRange、skewCoarse、skewFine：纠斜测的范围、粗找和细找的步长（度）。
	skewRange  = MaxDeskew
	skewCoarse = 0.5
	skewFine   = 0.1
	// skewMinPeak：最好的分数至少是各角度分数中位数的这么多倍，才算测得出（成行的字）。
	skewMinPeak = 2.0
	// skewMaxPoints：投影最多用这么多个深色像素（多了按扫描顺序等间隔抽取）。
	skewMaxPoints = 400_000
	// textPaperQ、textMinContrast：取字的阈值至少比纸面（亮度的这个分位）暗这么多（[textMask]）。
	textPaperQ      = 0.80
	textMinContrast = 40
)

// luma 是灰度（单通道直接用；RGB 按 0.299/0.587/0.114，同 tiles 转灰度的权重）。
func luma(r *Raster) []byte {
	if r.Ch == 1 {
		return r.Pix
	}
	g := make([]byte, r.W*r.H)
	parallelRows(r.H, func(y0, y1 int) {
		for i := y0 * r.W; i < y1*r.W; i++ {
			p := r.Pix[i*3 : i*3+3]
			g[i] = byte((299*int(p[0]) + 587*int(p[1]) + 114*int(p[2]) + 500) / 1000)
		}
	})
	return g
}

// reddish：明显偏红的像素（红章、红头），不算文字行。
func reddish(r *Raster, i int) bool {
	if r.Ch != 3 {
		return false
	}
	p := r.Pix[i*3 : i*3+3]
	return int(p[0]) > int(p[1])+50 && int(p[0]) > int(p[2])+50
}

func histogram(g []byte) *[256]int {
	var h [256]int
	for _, v := range g {
		h[v]++
	}
	return &h
}

// percentile 是直方图的 q 分位（0–1）。
func percentile(h *[256]int, q float64) int {
	total := 0
	for _, n := range h {
		total += n
	}
	want := int(math.Ceil(q * float64(total)))
	acc := 0
	for v, n := range h {
		acc += n
		if acc >= want && acc > 0 {
			return v
		}
	}
	return 255
}

// otsu 是 Otsu 阈值：v < t 算暗。
func otsu(h *[256]int) int {
	var total, sum int64
	for v, n := range h {
		total += int64(n)
		sum += int64(v) * int64(n)
	}
	var wb, sb int64
	best, t := -1.0, 128
	for v := 0; v < 256; v++ {
		wb += int64(h[v])
		if wb == 0 {
			continue
		}
		wf := total - wb
		if wf == 0 {
			break
		}
		sb += int64(v) * int64(h[v])
		mb, mf := float64(sb)/float64(wb), float64(sum-sb)/float64(wf)
		between := float64(wb) * float64(wf) * (mb - mf) * (mb - mf)
		if between > best {
			best, t = between, v+1
		}
	}
	return t
}

// floodFromEdges：从图的四条边出发，沿 pass 为 true 的像素（4 连通）能走到的地方。
func floodFromEdges(w, h int, pass []bool) []bool {
	seen := make([]bool, w*h)
	stack := make([]int32, 0, 4096)
	push := func(i int) {
		if pass[i] && !seen[i] {
			seen[i] = true
			stack = append(stack, int32(i))
		}
	}
	for x := 0; x < w; x++ {
		push(x)
		push((h-1)*w + x)
	}
	for y := 0; y < h; y++ {
		push(y * w)
		push(y*w + w - 1)
	}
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
func textMask(r *Raster) ([]bool, bool) {
	w, h := r.W, r.H
	g := luma(r)
	hist := histogram(g)
	paper := percentile(hist, textPaperQ)
	t := min(otsu(hist), paper-textMinContrast)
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
func detectSkew(r *Raster) (angle float64, ok bool) {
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
	n := len(xs)
	// 太少（空白页、几个污点）、太多（大片深色）都测不出。
	if n < max(500, w*h/2000) || n > w*h*3/10 {
		return 0, false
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
	score := func(deg float64) int64 { return projectionScore(xs, ys, deg, nb) }

	coarse := angles(-skewRange, skewRange, skewCoarse)
	cs := scores(coarse, score)
	bi := argmax(cs)
	med := median(cs)
	if med <= 0 || float64(cs[bi]) < skewMinPeak*float64(med) {
		return 0, false
	}
	fine := angles(max(-skewRange, coarse[bi]-skewCoarse), min(skewRange, coarse[bi]+skewCoarse), skewFine)
	fs := scores(fine, score)
	fi := argmax(fs)
	a := fine[fi]
	if fi > 0 && fi < len(fs)-1 {
		s0, s1, s2 := float64(fs[fi-1]), float64(fs[fi]), float64(fs[fi+1])
		if d := s0 - 2*s1 + s2; d < 0 {
			a += 0.5 * (s0 - s2) / d * skewFine
		}
	}
	a = math.Round(a*10) / 10
	a = max(-skewRange, min(skewRange, a))
	if a == 0 {
		a = 0 // 去掉 -0
	}
	return a, true
}

// smallComponents 是 dark 里外接框高不超过 maxH 的 8 连通块的像素，坐标是相对画布中心的 2 倍坐标（按扫描顺序）。
func smallComponents(dark []bool, w, h, maxH int) (xs, ys []int32) {
	seen := make([]bool, len(dark))
	var comp, stack []int32
	for start, d := range dark {
		if !d || seen[start] {
			continue
		}
		comp, stack = comp[:0], append(stack[:0], int32(start))
		seen[start] = true
		y0, y1 := start/w, start/w
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			comp = append(comp, int32(i))
			x, y := i%w, i/w
			y0, y1 = min(y0, y), max(y1, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					if j := ny*w + nx; dark[j] && !seen[j] {
						seen[j] = true
						stack = append(stack, int32(j))
					}
				}
			}
		}
		if y1-y0+1 > maxH {
			continue
		}
		for _, i := range comp {
			xs = append(xs, int32(2*(int(i)%w)+1-w))
			ys = append(ys, int32(2*(int(i)/w)+1-h))
		}
	}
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
	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, min(runtime.GOMAXPROCS(0), 8)))
	for i, d := range degs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			out[i] = score(d)
			<-sem
		}()
	}
	wg.Wait()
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

// median 是 v 的中位数：排好序后下标 n/2 的那个（偶数个时取中间两个里大的那个）。不改 v；v 不能是空的。
func median[T cmp.Ordered](v []T) T {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[len(s)/2]
}

// quantile 是 v 的 q 分位（0–1，最近的秩：排好序后的第 ⌈q·n⌉ 个，至少第 1 个；q·n 按浮点算）。不改 v；v 不能是空的。
// 和 [median] 的取法不同（q = 0.5、偶数个时取中间两个里小的那个）：两种都是原来各处的取法，检测的参数是按它们调的，不合并。
func quantile[T cmp.Ordered](v []T, q float64) T {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, max(0, int(math.Ceil(q*float64(len(s))))-1))]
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
	cropBorderDark    = 0.75 // 比纸面暗到这个比例算黑边（和图边连着时）
	cropVeryDark      = 0.50 // 黑边里要有比纸面暗到这个比例的像素，而且离纸边不超过 cropMaxTransition%（纸边是陡的）
	cropMaxTransition = 3
	cropTextDark      = 0.70 // 比纸面暗到这个比例算字（框不能越过）
	cropShadowEnd     = 0.90 // 纸边的阴影：亮度回到纸面的这个比例为止
	cropMinRows       = 0.4  // 至少这么多比例的行（列）上有黑边，这条边才算有黑边
	cropMaxScan       = 0.4  // 从边往里最多找这么远（图宽、高的比例）的纸边
)

// detectCrop 在 r（转过、纠斜之后的缩小图）上找纸面：返回框 [x0, x1)×[y0, y1)（r 上的坐标）。outside 标出纠斜后角上补白的
// 像素（没纠斜时为 nil）：它们不是纸，和图边一样算"纸外"的起点。没有明显的黑边时 ok 为 false。
func detectCrop(r *Raster, outside []bool) (x0, y0, x1, y1 int, ok bool) {
	w, h := r.W, r.H
	if w < 32 || h < 32 {
		return 0, 0, 0, 0, false
	}
	g := luma(r)
	// 纸面亮度：中间一块的 75% 分位（字只占一小部分，黑边在外圈）。
	var hist [256]int
	for y := h / 4; y < h*3/4; y++ {
		for _, v := range g[y*w+w/4 : y*w+w*3/4] {
			hist[v]++
		}
	}
	paper := float64(percentile(&hist, 0.75))
	if paper < 80 {
		return 0, 0, 0, 0, false
	}
	tb, tt, ts, tv := int(paper*cropBorderDark), int(paper*cropTextDark), int(paper*cropShadowEnd), int(paper*cropVeryDark)
	pass := make([]bool, w*h)
	for i, v := range g {
		pass[i] = int(v) < tb || (outside != nil && outside[i])
	}
	off := floodFromEdges(w, h, pass) // 纸外：黑边（含和它连着的阴影）、补白的角
	dark := func(i int) bool { return off[i] && int(g[i]) < tb && (outside == nil || !outside[i]) }

	// 字的范围（框不能越过）：比 0.7P 暗、不在纸外的像素。
	tx0, ty0, tx1, ty1 := w, h, 0, 0
	for y := 0; y < h; y++ {
		for x, v := range g[y*w : y*w+w] {
			if int(v) < tt && !off[y*w+x] {
				tx0, tx1 = min(tx0, x), max(tx1, x+1)
				ty0, ty1 = min(ty0, y), max(ty1, y+1)
			}
		}
	}

	minBorder := max(3, (max(w, h)*3+500)/1000)
	edge := func(lines, length int, at func(line, k int) int, textLimit int) (int, bool) {
		return sideEdge(lines, length, at, dark, off, g, tv, ts, minBorder, textLimit)
	}
	var found bool
	x0, y0, x1, y1 = 0, 0, w, h
	// 左：第 line 行从左往右第 k 个；右：从右往左；上、下同理。textLimit 是这一侧字的最外沿到边的距离。
	if e, ok := edge(h, w, func(y, k int) int { return y*w + k }, tx0); ok {
		x0, found = e, true
	}
	if e, ok := edge(h, w, func(y, k int) int { return y*w + w - 1 - k }, w-tx1); ok {
		x1, found = w-e, true
	}
	if e, ok := edge(w, h, func(x, k int) int { return k*w + x }, ty0); ok {
		y0, found = e, true
	}
	if e, ok := edge(w, h, func(x, k int) int { return (h-1-k)*w + x }, h-ty1); ok {
		y1, found = h-e, true
	}
	if !found || x1-x0 < w*3/10 || y1-y0 < h*3/10 {
		return 0, 0, 0, 0, false
	}
	return x0, y0, x1, y1, true
}

// sideEdge 看一条边（lines 条线，每条从边往里 length 个像素，at 给出下标）：有没有黑边，有的话框的这条边离图边多远。
func sideEdge(lines, length int, at func(line, k int) int, dark func(int) bool, off []bool, g []byte, veryDark,
	shadowEnd, minBorder, textLimit int) (int, bool) {
	scan := int(float64(length) * cropMaxScan)
	maxTransition := max(4, length*cropMaxTransition/100)
	type obs struct{ line, pos int }
	var bordered []obs
	valid := 0
	for l := 0; l < lines; l++ {
		k, dk := 0, 0
		for k < scan && off[at(l, k)] {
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
		sharp := false
		for j := k - 1; j >= max(0, k-maxTransition); j-- {
			if i := at(l, j); dark(i) && int(g[i]) < veryDark {
				sharp = true
				break
			}
		}
		if sharp {
			bordered = append(bordered, obs{l, k})
		}
	}
	if valid < lines*3/10 || len(bordered) < max(8, int(cropMinRows*float64(valid))) {
		return 0, false
	}
	// 纸边要是一条直线：pos = a + b·line，斜率取相隔半数的两点的斜率的中位数、截距取中位数（角上转到另一条边的线不影响），
	// 残差的中位数要小；框的这条边取直线附近的那些线上纸边位置的 90% 分位（偏里）。
	n := len(bordered)
	half := n / 2
	slopes := make([]float64, 0, n-half)
	for i := 0; i+half < n; i++ {
		p, q := bordered[i], bordered[i+half]
		slopes = append(slopes, float64(q.pos-p.pos)/float64(q.line-p.line))
	}
	slices.Sort(slopes)
	b := slopes[len(slopes)/2]
	icp := make([]float64, n)
	for i, o := range bordered {
		icp[i] = float64(o.pos) - b*float64(o.line)
	}
	slices.Sort(icp)
	a := icp[n/2]
	res := make([]int64, n)
	for i, o := range bordered {
		res[i] = int64(math.Abs(float64(o.pos) - (a + b*float64(o.line))))
	}
	medRes := median(res)
	if medRes > int64(max(2, length/200)) {
		return 0, false
	}
	var pos []int64
	inliers := bordered[:0:0]
	for i, o := range bordered {
		if res[i] <= max(3, 3*medRes) {
			pos = append(pos, int64(o.pos))
			inliers = append(inliers, o)
		}
	}
	slices.Sort(pos)
	e := int(pos[len(pos)*9/10])
	// 纸边的阴影：从纸边往里，亮度回到 0.9P 为止（各线取中位数，最多 2% 的长度）。
	maxShadow := max(2, length/50)
	sh := make([]int64, 0, len(inliers))
	for _, o := range inliers {
		k := 0
		for k < maxShadow && e+k < length && int(g[at(o.line, e+k)]) < shadowEnd {
			k++
		}
		sh = append(sh, int64(k))
	}
	e += int(median(sh)) + 1
	// 不越过字：字离这条边 textLimit，框至少留 2 个像素。
	if textLimit-2 < e {
		e = max(0, textLimit-2)
	}
	return e, true
}

// Detector 是这张缩小图上的自动检测（[Detector] 的实现）。转过、纠斜、弯曲矫正之后的图和图外掩码按（方向, 角度, 网格）
// 留着上一次的：同一次合并、同一次检测命令里先测纠斜、再测弯曲、再找黑边和装订孔，旋转、纠斜、矫正都只做一次（能从上一次
// 接着做的接着做）。一个 Detector 不并发用，用完就丢（不长期占着内存）；同一张 Preview 可以同时有几个。
func (p *Preview) Detector() Detector { return &previewDetector{p: p} }

type previewDetector struct {
	p *Preview
	// 上一次的几何：缩小图按 deg、angle、dw 转过、纠斜、矫正之后的图 img；outside 是其中补白的像素（要的时候才算，
	// hasOutside 表示算过，没纠斜、没矫正时是 nil）。
	deg        int
	angle      float64
	dw         *Dewarp
	img        *Raster
	outside    []bool
	hasOutside bool
	// text 是文字检测模型找到的框（M18-2，[previewDetector.textBoxes]；换几何时留着）。
	text textCache
}

// geometry 是缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正之后的图；withOutside 时另给图外掩码（[outsideMask]）。
// 返回的图、掩码是共用的，不能改。
func (d *previewDetector) geometry(deg int, angle float64, dw *Dewarp, withOutside bool) (*Raster, []bool) {
	if d.img == nil || d.deg != deg || d.angle != angle || !d.dw.same(dw) {
		var r *Raster
		switch {
		case d.img != nil && d.deg == deg && d.dw == nil && d.angle == angle: // 只差弯曲矫正
			r = d.img
		case d.img != nil && d.deg == deg && d.dw == nil && d.angle == 0: // 转过、没纠斜
			r = deskew(d.img, angle)
		default:
			r = deskew(rotate(d.p.Img, deg), angle)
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
	r := &Raster{W: w, H: h, Ch: 1, Pix: make([]byte, w*h)}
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
// （[detectOrientAuto]，M18-1）；测不出（空白页、照片、模型没把握且规则法证据不够）时 ok 为 false。
func (d *previewDetector) DetectOrient() (int, bool) {
	return detectOrientAuto(d.p.Img)
}

// DetectDeskew 在缩小图按 deg 转过、没纠斜的图上测文字行的倾斜（自动纠斜）：返回要纠正的角度（0.1° 一档，正数顺时针）；
// 测不出（空白页、照片、没有成行的字）时 ok 为 false。投影法（[detectSkew]）和文字检测模型的文字框（M18-2，[chooseSkew]）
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
	if im := models.Load(); mixed && im != nil && im.log != nil {
		im.log.Info("自动纠斜：文字框和投影法测得不一样", "text", ts.Angle, "n", ts.N, "lines", ts.FromLines,
			"strong", ts.Strong, "projection", angle, "use", a)
	}
	return a, aok
}

// DetectDewarp 在缩小图按 deg、angle 转过、纠斜之后的图上测文字行的弯曲（弯曲矫正的"自动"、批量的弯曲矫正）：返回这一页
// 该用的网格；测不出（没有成行的横排字）、行本来就直时为 nil。
func (d *previewDetector) DetectDewarp(deg int, angle float64) *Dewarp {
	r, _ := d.geometry(deg, angle, nil, false)
	return detectDewarp(r)
}

// DetectCrop 在缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正（M14，可为 nil）之后的图上找纸面（自动去黑边）：返回全尺寸、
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
	fx0, fy0, fx1, fy1 := toFull(x0, y0, x1, y1, r.W, r.H, gw, gh)
	if fx1 <= fx0 || fy1 <= fy0 {
		return nil
	}
	return &Crop{X: fx0, Y: fy0, W: fx1 - fx0, H: fy1 - fy0}
}
