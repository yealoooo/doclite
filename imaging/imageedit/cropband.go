package imageedit

// 去黑边的另外两种边（小册子平扫的页）：[cropSide.band] 找不到时再看。
//
// 细黑线（[cropSide.thinBand]）：扫描床露出来的一条黑，缩小图上只有一两个到几个像素宽，band 要每条线上的黑边至少 minBorder，
// 测不出。不要求宽度，证据要更强：差不多每条线上都有、排成一条直线、真的黑，往里没有连着的细横线（表格外框连着表格里的线）。
//
// 相邻页的边、书口的灰带（[cropSide.valley]，只看纸的长边）：翻页处露出的上一页（外面是另一页的纸，只有页码、表格的下沿
// 之类）和这一页之间的阴影带、书口那一条灰，从外面的亮处暗下去、再亮回这一页的纸面；灰带和这一页的正文之间是空白，没有
// 表格线和字穿过（[cropSide.crosses]）。框的这条边裁在灰带靠正文的一侧。灰带不是真的黑：表格外框、横线、黑边都比它黑。

import (
	"slices"

	"doclite/imaging/raster"
)

const (
	// cropThinRows：细黑线要在这么多比例的线上都有（跳过白框之后就是它），而且排在一条直线上。
	cropThinRows = 0.8
	// cropValleyRows：相邻页的边、书口的灰带要在这么多比例的线上都有，而且灰带的里沿排在一条直线上；cropValleySpan：从有灰带的
	// 第一条线到最后一条线要横穿这么多比例（这一页上的表格外框到不了两头：成绩单的表格右框 71%～74%）。
	cropValleyRows = 0.7
	cropValleySpan = 0.85
	// cropValleyStart、cropValleyWidth：灰带从离图边这么远以内开始（千分之几），最宽这么多（千分之几）。真实的小册子
	// 上灰带从离图边 1%～5% 开始，宽 0.5%～2%。
	cropValleyStart = 60
	cropValleyWidth = 30
	// cropValleyRise：灰带外侧要比灰带里最暗的亮这么多（纸面的比例）。
	cropValleyRise = 0.15
	// cropValleyBack：灰带里侧要亮回纸面的这个比例（离灰带的里沿不超过长度的 2%）。
	cropValleyBack = 0.8
	// cropValleyCore：灰带里最暗的（各线的中位数）不比纸面的这个比例更暗（表格外框、横线、黑边、图纸的图框是真的黑，
	// 0.3P 以下；阴影带、书口 0.4P～0.6P）。灰带（比 0.75P 暗的部分）宽度的中位数至少是长度的 1/400（表格的细线 2～3 像素）。
	cropValleyCore = 0.35
	// cropCrossContrast：穿过灰带的线条比旁边（隔几条线）暗这么多（纸面的比例）。
	cropCrossContrast = 0.15
)

// thinBand 找细黑线：每条线上跳过白框（最多 frame）以后，和图边连着的那一段纸外（同 [cropSide.band] 的 start、pos），这样的
// 线占 cropThinRows 以上、纸边排成一条直线（残差的中位数不超过 2 像素）、是细线（宽度的中位数不到 minBorder：宽的灰条是复印件
// 的边，上面可能印着页码）、够黑（每条线上最暗的，中位数不超过 coreDark：细线在缩小图上和白边混在一起会变淡），而且
// 不是表格外框（[cropSide.spurs]）时返回这些线，不然为 nil。
func (sd cropSide) thinBand() []cropObs {
	pass, dark, coreDark, minBorder, frame, spurMin := sd.pg.pass, sd.pg.dark, sd.pg.veryDark, sd.pg.minBorder, sd.pg.frame,
		sd.pg.glyphMax
	lines, length, at := sd.lines, sd.length, sd.at
	scan := int(float64(length) * cropMaxScan)
	var obs []cropObs
	full := make([]bool, lines)
	valid := 0
	for l := 0; l < lines; l++ {
		start := 0
		for start < min(frame, scan) && !pass[at(l, start)] {
			start++
		}
		if start == min(frame, scan) {
			valid++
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
			full[l] = true
			continue
		}
		valid++
		if dk > 0 {
			obs = append(obs, cropObs{l, start, k})
		}
	}
	need := max(8, int(cropThinRows*float64(valid)))
	if valid < lines*3/10 || len(obs) < need {
		return nil
	}
	inliers := straight(obs, 2)
	if len(inliers) < len(obs)*3/4 {
		return nil
	}
	widths := make([]int, len(inliers))
	for i, o := range inliers {
		widths[i] = o.pos - o.start
	}
	if raster.Median(widths) >= minBorder || raster.Median(sd.cores(inliers)) > coreDark || sd.spurs(obs, full, spurMin) {
		return nil
	}
	return inliers
}

// spurs：细黑线往里连着细的横线（表格外框连着表格里的横线、竖线：这条线是这一页上的，不是纸外的黑）。中间九成的线里，纸外
// 一直连到很里面（整条线都是，或者比各线纸边的中位数往里 spurMin 以上）的线连成的一组算一处，只有几个像素粗（框线的粗细）
// 的有两处以上时为 true。卷角处一大片黑（几十上百条线）不算。
func (sd cropSide) spurs(obs []cropObs, full []bool, spurMin int) bool {
	pos := make([]int, len(obs))
	for i, o := range obs {
		pos[i] = o.pos
	}
	deep := slices.Clone(full)
	mid := raster.Median(pos)
	for _, o := range obs {
		deep[o.line] = o.pos-mid >= spurMin
	}
	thick, n := max(4, sd.lines/300), 0
	for l, run := sd.lines/20, 0; l <= sd.lines-sd.lines/20; l++ {
		if l < sd.lines-sd.lines/20 && deep[l] {
			run++
			continue
		}
		if run > 0 && run <= thick {
			n++
		}
		run = 0
	}
	return n >= 2
}

// valley 找相邻页的边、书口的灰带（只用于纸的长边）：每条线上离图边 cropValleyStart 以内开始的最里面一段纸外（比 0.75P 暗，
// pass），外侧比它亮、里侧很快亮回纸面、再往里一段没有字和线的，是这条线上的灰带（[cropSide.valleyAt]）。这样的线占
// cropValleyRows 以上、横穿 cropValleySpan 以上、灰带的里沿排成一条直线（可以略斜）、灰带不是细线也不是真的黑时返回这些线
// （start、pos 是灰带的外沿、里沿），不然为 nil。
func (sd cropSide) valley() []cropObs {
	paper := sd.pg.paper
	var obs []cropObs
	for l := 0; l < sd.lines; l++ {
		if s, p, ok := sd.valleyAt(l); ok {
			obs = append(obs, cropObs{l, s, p})
		}
	}
	need := max(8, int(cropValleyRows*float64(sd.lines)))
	if len(obs) < need {
		return nil
	}
	inliers := straight(obs, max(2, sd.length/200))
	if len(inliers) < need || inliers[len(inliers)-1].line-inliers[0].line < int(cropValleySpan*float64(sd.lines)) {
		return nil
	}
	widths := make([]int, len(inliers))
	for i, o := range inliers {
		widths[i] = o.pos - o.start
	}
	if raster.Median(widths) < max(3, sd.length/400) || raster.Median(sd.cores(inliers)) < int(cropValleyCore*paper) {
		return nil
	}
	return inliers
}

// valleyAt 看第 l 条线上有没有灰带，有的话是 [s, p)（离图边）。
func (sd cropSide) valleyAt(l int) (s, p int, ok bool) {
	pass, g, paper := sd.pg.pass, sd.pg.g, sd.pg.paper
	length, at := sd.length, sd.at
	maxStart := length * cropValleyStart / 1000
	maxWidth := max(4, length*cropValleyWidth/1000)
	look, back, gap := max(4, length/100), max(4, length/50), max(4, length/100)
	// 离图边 maxStart 以内开始的最里面一段纸外。
	s, p = -1, -1
	for k := 0; k <= maxStart && k < length; {
		if !pass[at(l, k)] {
			k++
			continue
		}
		e := k
		for e < length && pass[at(l, e)] {
			e++
		}
		s, p, k = k, e, e
	}
	if s <= 0 || p-s < 2 || p-s > maxWidth {
		return 0, 0, false
	}
	core := 255
	for k := s; k < p; k++ {
		core = min(core, int(g[at(l, k)]))
	}
	// 外侧比它亮。
	outer := 0
	for k := max(0, s-look); k < s; k++ {
		outer = max(outer, int(g[at(l, k)]))
	}
	if float64(outer) < float64(core)+cropValleyRise*paper {
		return 0, 0, false
	}
	// 里侧很快亮回纸面，再往里一段没有字、线。
	q := p
	for q < min(length, p+back) && float64(g[at(l, q)]) < cropValleyBack*paper {
		q++
	}
	if q >= min(length, p+back) || q+gap > length {
		return 0, 0, false
	}
	for k := q; k < q+gap; k++ {
		if float64(g[at(l, k)]) < cropTextDark*paper {
			return 0, 0, false
		}
	}
	return s, p, true
}

// outerStart 是灰带外沿离图边最近的（[cropSide.textLimit] 里没测到灰带的线上，这以外的字是外面那一页上的）。
func outerStart(band []cropObs) int {
	s := band[0].start
	for _, o := range band {
		s = min(s, o.start)
	}
	return s
}

// crosses：框的这条边（离图边 e，框里的一段是第 [lo, hi) 条线）有东西穿过（相邻页的边、书口的灰带用）：离两头各 3% 以外，
// 有线在 e 和再往里 d 的地方都是深色的线条——比 ink 暗、比隔几条线的地方暗 cropCrossContrast·P 以上（表格的竖线、字的笔画；
// 纸面一大片发暗的阴影不算）。有就说明灰带在这一页里面（折痕、底纹），不是另一页的边。
func (sd cropSide) crosses(e, lo, hi, d int) bool {
	g, ink, paper := sd.pg.g, sd.pg.textDark, sd.pg.paper
	if e+d >= sd.length {
		return true
	}
	o, m := max(3, sd.lines/400), (hi-lo)*3/100
	stroke := func(l, k int) bool {
		v := int(g[sd.at(l, k)])
		side := max(int(g[sd.at(l-o, k)]), int(g[sd.at(l+o, k)]))
		return v < ink && float64(side-v) > cropCrossContrast*paper
	}
	for l := max(lo+m, o); l < min(hi-m, sd.lines-o); l++ {
		if stroke(l, e) && stroke(l, e+d) {
			return true
		}
	}
	return false
}

// wedge：卷角处一头宽一头窄的黑边。框的这条边（离图边 e，框里的一段是第 [lo, hi) 条线）上，从 e 往里还连着很黑
// （比 veryDark 暗）的像素：连着 minBorder 以上的线只在靠两头的地方（各自从框的角开始连成一段）、最多 maxW、裁过去不越过字
// （离边 textLimit）时，返回要再往里裁多少，不然为 0。
func (sd cropSide) wedge(e, lo, hi, maxW, textLimit int) int {
	g, veryDark, minBorder := sd.pg.g, sd.pg.veryDark, sd.pg.minBorder
	ext := func(l int) int {
		k := e
		for k < min(sd.length, e+maxW+1) && int(g[sd.at(l, k)]) < veryDark {
			k++
		}
		return k - e
	}
	w, a, b := 0, lo, hi-1
	for ; a <= b && ext(a) >= minBorder; a++ {
		w = max(w, ext(a))
	}
	for ; b >= a && ext(b) >= minBorder; b-- {
		w = max(w, ext(b))
	}
	for l := a; l <= b; l++ {
		if ext(l) >= minBorder {
			return 0
		}
	}
	if w > maxW || e+w > textLimit-2 {
		return 0
	}
	return w
}
