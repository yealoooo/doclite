package imageedit

import (
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// 擦除（requirements 5.12）：在纠斜之后、裁剪之前，每个框里的像素换成周围的纸色。整数运算，结果只取决于输入。
//
// 每个框：取框外一圈（离框 eraseGapMM 起、宽 eraseRingMM 的环）的像素，亮度不低于"环上亮度的 90% 分位 − max(12, 15%)"的
// 算纸（字、黑线、黑底板、孔的阴影都不算）。四条边各自按 eraseSegMM 一段取纸的平均颜色（没有纸的段用同一条边上最近的段补），
// 段和段之间线性过渡，得到上、下、左、右四条边上的颜色；框里每个像素按 Coons 曲面（四条边的线性混合减去四个角的双线性）
// 过渡，所以大框里也是按位置渐变的，发黄、光照不匀的纸上不留白块、不留色带。框贴着图边、那一边没有环时用对边的颜色，
// 上下（左右）都没有时用另外两边的平均按位置过渡；环上一点都没有时填白。1 位黑白的原图填白。

const (
	eraseGapMM  = 0.3 // 环离框的距离（跳过框边上的过渡）
	eraseRingMM = 1.0 // 环的宽
	eraseSegMM  = 2.0 // 每条边分段取色的段长
	// erasePaperPct：环上亮度 ≥ 90% 分位 − max(erasePaperMin, 分位 × erasePaperPct/100) 的像素算纸。
	erasePaperPct = 15
	erasePaperMin = 12
	erasePaperQ   = 0.90 // 环上亮度取这个分位
	// eraseMinGap、eraseMinRing、eraseMinSeg：环离框、环的宽、分段的段长至少这么多像素（小图上毫米换算出来太小时）。
	eraseMinGap  = 1
	eraseMinRing = 2
	eraseMinSeg  = 4
)

// eraseBoxes 就地擦除 boxes（全尺寸 gw×gh 上的框，按比例换算到 r 上）。mm 是 r 上每毫米的像素数；bilevel：原图是 1 位
// 黑白（填白）。
func eraseBoxes(r *raster.Raster, boxes []EraseBox, gw, gh int, mm float64, bilevel bool) {
	for _, b := range boxes {
		x0, y0, x1, y1 := scaleBox(raster.Box{X: b.X, Y: b.Y, W: b.W, H: b.H}, r.W, r.H, gw, gh)
		if bilevel {
			for y := y0; y < y1; y++ {
				row := r.Pix[(y*r.W+x0)*r.Ch : (y*r.W+x1)*r.Ch]
				for i := range row {
					row[i] = 255
				}
			}
			continue
		}
		fillPaper(r, x0, y0, x1, y1, mm)
	}
}

// eraseSide 是框的一条边上每个像素位置的纸色（×16，每像素 ch 个）；ok 为 false 表示这条边没有环（贴着图边）或没有纸。
type eraseSide struct {
	v  []int32
	ok bool
}

// fillPaper 把 [x0, x1)×[y0, y1) 填成周围的纸色（算法见文件开头）。
func fillPaper(r *raster.Raster, x0, y0, x1, y1 int, mm float64) {
	ch := r.Ch
	e := &eraseRing{r: r, gap: max(eraseMinGap, int(eraseGapMM*mm+0.5)), ring: max(eraseMinRing, int(eraseRingMM*mm+0.5)),
		seg: max(eraseMinSeg, int(eraseSegMM*mm+0.5))}
	gap, ring := e.gap, e.ring
	// 环：外框 [ox0, ox1)×[oy0, oy1)，去掉内框 [ix0, ix1)×[iy0, iy1)，都裁到图内。
	ix0, iy0, ix1, iy1 := x0-gap, y0-gap, x1+gap, y1+gap
	ox0, oy0, ox1, oy1 := max(0, ix0-ring), max(0, iy0-ring), min(r.W, ix1+ring), min(r.H, iy1+ring)
	var hist [256]int
	total := 0
	for y := oy0; y < oy1; y++ {
		for x := ox0; x < ox1; x++ {
			if x >= ix0 && x < ix1 && y >= iy0 && y < iy1 {
				continue
			}
			hist[pixLuma(r, y*r.W+x)]++
			total++
		}
	}
	w, h := x1-x0, y1-y0
	if total == 0 {
		for y := y0; y < y1; y++ {
			row := r.Pix[(y*r.W+x0)*ch : (y*r.W+x1)*ch]
			for i := range row {
				row[i] = 255
			}
		}
		return
	}
	ref := raster.Percentile(&hist, erasePaperQ)
	e.paperMin = ref - max(erasePaperMin, ref*erasePaperPct/100)

	top := e.side(w, func(p0, p1 int) (int, int, int, int) { return x0 + p0, iy0 - ring, x0 + p1, iy0 })
	bot := e.side(w, func(p0, p1 int) (int, int, int, int) { return x0 + p0, iy1, x0 + p1, iy1 + ring })
	lft := e.side(h, func(p0, p1 int) (int, int, int, int) { return ix0 - ring, y0 + p0, ix0, y0 + p1 })
	rgt := e.side(h, func(p0, p1 int) (int, int, int, int) { return ix1, y0 + p0, ix1 + ring, y0 + p1 })
	sides, ok := completeSides([4]eraseSide{top, bot, lft, rgt}, w, h, ch)
	if !ok {
		return // 环上没有纸（不会出现：90% 分位以上总是纸）
	}
	coonsFill(r, x0, y0, w, h, sides)
}

// eraseRing 是擦除一个框时取环上纸色的参数：环离框 gap、宽 ring，每条边按 seg 一段（都是像素），亮度不低于 paperMin 的算纸。
type eraseRing struct {
	r              *raster.Raster
	gap, ring, seg int
	paperMin       int
}

// side 取一条边：n 个位置（沿边的像素），band(p0, p1) 给出沿边 [p0, p1) 这一段外面的环（矩形，可能出图）。
func (e *eraseRing) side(n int, band func(p0, p1 int) (bx0, by0, bx1, by1 int)) eraseSide {
	r, ch, seg := e.r, e.r.Ch, e.seg
	cells := (n + seg - 1) / seg
	sums := make([]int64, cells*ch)
	cnts := make([]int64, cells)
	found := false
	for k := 0; k < cells; k++ {
		p0, p1 := k*seg, min(n, (k+1)*seg)
		if k == 0 {
			p0 = -e.gap - e.ring // 第一段、最后一段带上角上的环
		}
		if k == cells-1 {
			p1 = n + e.gap + e.ring
		}
		bx0, by0, bx1, by1 := band(p0, p1)
		bx0, by0, bx1, by1 = max(bx0, 0), max(by0, 0), min(bx1, r.W), min(by1, r.H)
		for y := by0; y < by1; y++ {
			for x := bx0; x < bx1; x++ {
				i := y*r.W + x
				if pixLuma(r, i) < e.paperMin {
					continue
				}
				for c := 0; c < ch; c++ {
					sums[k*ch+c] += int64(r.Pix[i*ch+c])
				}
				cnts[k]++
			}
		}
		found = found || cnts[k] > 0
	}
	if !found {
		return eraseSide{}
	}
	// 每段的平均（×16）；没有纸的段用最近的有纸的段（先找左边，再找右边）。
	vals := make([]int32, cells*ch)
	for k := 0; k < cells; k++ {
		src := -1
		for d := 0; src < 0; d++ {
			if k-d >= 0 && cnts[k-d] > 0 {
				src = k - d
			} else if k+d < cells && cnts[k+d] > 0 {
				src = k + d
			}
		}
		for c := 0; c < ch; c++ {
			vals[k*ch+c] = int32((sums[src*ch+c]*16 + cnts[src]/2) / cnts[src])
		}
	}
	// 段中心之间线性插值到每个位置（同纸色的格子插值）。
	i0, wt := bgAxis(n, seg, cells)
	out := make([]int32, n*ch)
	for p := 0; p < n; p++ {
		a := int(i0[p])
		b := min(a+1, cells-1)
		for c := 0; c < ch; c++ {
			out[p*ch+c] = (vals[a*ch+c]*(256-wt[p]) + vals[b*ch+c]*wt[p] + 128) >> 8
		}
	}
	return eraseSide{v: out, ok: true}
}

// completeSides 补齐四条边（上、下、左、右；上下长 w、左右长 h，每像素 ch 个）的颜色：框贴着图边、那一边没有环时用对边的颜色，
// 上下（左右）都没有时用另外两边的平均按位置过渡。四条都没有时 ok 为 false。
func completeSides(s [4]eraseSide, w, h, ch int) ([4]eraseSide, bool) {
	top, bot, lft, rgt := s[0], s[1], s[2], s[3]
	mean := func(s eraseSide) []int64 { return sideAverage(s, ch) }
	switch {
	case !top.ok && !bot.ok && !lft.ok && !rgt.ok:
		return s, false
	case !top.ok && !bot.ok:
		lm, rm := sideMean(lft, rgt, mean), sideMean(rgt, lft, mean)
		top = rampSide(w, lm, rm, ch)
		bot = top
	case !lft.ok && !rgt.ok:
		tm, bm := sideMean(top, bot, mean), sideMean(bot, top, mean)
		lft = rampSide(h, tm, bm, ch)
		rgt = lft
	}
	if !top.ok {
		top = bot
	}
	if !bot.ok {
		bot = top
	}
	if !lft.ok {
		lft = rgt
	}
	if !rgt.ok {
		rgt = lft
	}
	return [4]eraseSide{top, bot, lft, rgt}, true
}

// sideAverage 是一条边的平均颜色（×16，每像素 ch 个）。
func sideAverage(s eraseSide, ch int) []int64 {
	m := make([]int64, ch)
	n := int64(len(s.v) / ch)
	for p := 0; p < len(s.v); p += ch {
		for c := 0; c < ch; c++ {
			m[c] += int64(s.v[p+c])
		}
	}
	for c := range m {
		m[c] = (m[c] + n/2) / n
	}
	return m
}

// rampSide 是 n 个位置上从 a 到 b 的线性过渡（×16）。
func rampSide(n int, a, b []int64, ch int) eraseSide {
	out := make([]int32, n*ch)
	for p := 0; p < n; p++ {
		t := int64(2*p + 1) // 位置 (p + ½)/n，×2n
		for c := 0; c < ch; c++ {
			out[p*ch+c] = int32((a[c]*(int64(2*n)-t) + b[c]*t + int64(n)) / int64(2*n))
		}
	}
	return eraseSide{v: out, ok: true}
}

// coonsFill 按 Coons 曲面把 r 上从 (x0, y0) 起 w×h 的框填成四条边（上、下、左、右）的颜色的过渡：
// P = (1−v)T(u) + vB(u) + (1−u)L(v) + uR(v) − 四个角的双线性。u、v 是 ×4096 的定点数。
func coonsFill(r *raster.Raster, x0, y0, w, h int, s [4]eraseSide) {
	const one = 4096
	ch := r.Ch
	top, bot, lft, rgt := s[0], s[1], s[2], s[3]
	var c00, c10, c01, c11 [3]int64
	for c := 0; c < ch; c++ {
		c00[c] = (int64(top.v[c]) + int64(lft.v[c]) + 1) / 2
		c10[c] = (int64(top.v[(w-1)*ch+c]) + int64(rgt.v[c]) + 1) / 2
		c01[c] = (int64(bot.v[c]) + int64(lft.v[(h-1)*ch+c]) + 1) / 2
		c11[c] = (int64(bot.v[(w-1)*ch+c]) + int64(rgt.v[(h-1)*ch+c]) + 1) / 2
	}
	parallel.For(h, parallel.MinRows, func(ya, yb int) {
		for yy := ya; yy < yb; yy++ {
			v := int64(2*yy+1) * one / int64(2*h)
			row := r.Pix[((y0+yy)*r.W+x0)*ch:]
			for xx := 0; xx < w; xx++ {
				u := int64(2*xx+1) * one / int64(2*w)
				for c := 0; c < ch; c++ {
					edges := (one-v)*int64(top.v[xx*ch+c]) + v*int64(bot.v[xx*ch+c]) +
						(one-u)*int64(lft.v[yy*ch+c]) + u*int64(rgt.v[yy*ch+c])
					corners := ((one-u)*(one-v)*c00[c] + u*(one-v)*c10[c] + (one-u)*v*c01[c] + u*v*c11[c]) / one
					val := (edges - corners + one*8) / (one * 16)
					row[xx*ch+c] = byte(min(255, max(0, val)))
				}
			}
		}
	})
}

// sideMean 是边 s 的平均颜色；s 没有时用 alt 的。
func sideMean(s, alt eraseSide, mean func(eraseSide) []int64) []int64 {
	if s.ok {
		return mean(s)
	}
	return mean(alt)
}
