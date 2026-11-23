package imageedit

// 自动转正（requirements 5.12，M13）：在预览的缩小图上（只按文件里的方向转正，不按 settings 转、不纠斜）测这一页应该转多少
// （settings.rotate）。宁可测不出，不能转错：
//
//  1. 取字：和自动纠斜同一套（阈值、去掉贴边的深色和红色），只留宽、高都不超过长边 1/25 的连通块（照片、表格框线、长横线
//     不算）。字太少（空白页）、太多（大片深色）测不出。
//  2. 两个方向（不转、转 90°）各在 ±15° 里用投影找倾斜（同纠斜，0.5° 粗找、0.1° 细找；峰不到中位数的 2 倍的方向不算），
//     把字的掩码转正（旋转、纠斜），假定文字行是横的，按行切开（每行像素数的投影），在每一行里数标点的票：
//     中文横排的全角标点（，。、）在字格的左下：比字小得多（长边 ≤ orientSmall × 行高）、同一行里没有别的块和它在横向上
//     重叠（字的点、撇和字的其他部分上下叠着）、一边紧挨着字（空隙 ≤ orientNear × 行高）、另一边空着（≥ orientFar ×
//     行高，全角字格的另一半；行末没有字也算）。行的上下沿取它左右 4 个行高以内大块（高 ≥ 半个行高）上沿、下沿的中位数。
//     在行的下部（中心 ≥ orientHigh）贴着左边的是"正"的一票（A），在上部（≤ orientLow）贴着右边的是"倒"的一票（B，转
//     180° 后左下变右上），下部贴右边、上部贴左边的是"不像横排"的一票（C：竖排的标点在字格右上，竖排的页转成横的以后
//     在右下或左上）。同时量笔画的粗细：不超过 1/4 行高的横向连续墨的平均长度 / 竖向的（宋体、仿宋的竖笔比横笔粗，字正着
//     或倒着时 > 1，横躺着时 < 1；黑体也略大于 1）。
//  3. 定方向：字是正的那个方向（笔画比 ≥ orientStroke，另一个方向 ≤ 1/orientStroke）上，行和行之间要有行距（相邻两行空隙
//     的中位数 ≥ orientLineGap × 行高：竖排的页在这个方向上切出来的"行"之间只有字距），A ≥ orientMinVotes 且 A ≥
//     orientVoteRatio ×（B + C）、另一个方向上的票数合计 ≤ A / orientVoteRatio（或者一张反对票都没有、A ≥
//     orientCleanVotes）→ 就是这个方向；B 同理 → 再加 180°；
//     否则测不出。字少（标点少）、以表格为主、照片、空白页、竖排（字正着的方向上没有行距，另一个方向上都是 C）、标点居中的
//     字体（苹果的黑体）、很小很浅的字（笔画比分不清）都测不出。
//
// 参数是在合成的公文扫描件上调的（M13-2a），拿到真实扫描件后重调这些常量。
//
// M18-1 起自动摆正先用方向模型（models.go 的 [detectOrientAuto]）：模型可用且把握够就用模型的，这里的规则法是兜底。

import "math"

const (
	// orientDirRatio：横、竖两个方向投影的最高分要差这么多倍才算分得清。
	orientDirRatio = 1.25
	// orientSmall：标点的长边不超过行高的这个比例；orientMinSize：不小于（太小的是噪点）。
	orientSmall   = 0.42
	orientMinSize = 0.08
	// orientLow、orientHigh：小块中心在行里的位置（0 = 上沿，1 = 下沿）≥ orientHigh 算下部，≤ orientLow 算上部。
	orientLow  = 0.40
	orientHigh = 0.60
	// orientNear、orientFar：贴着一边的字：这一边的空隙不超过行高的 orientNear 倍，另一边的空隙至少 orientFar 倍（全角标点
	// 的字格另一半是空的；字的点、撇离旁边的笔画很近）。
	orientNear = 0.40
	orientFar  = 0.45
	// orientMinVotes、orientVoteRatio：判定要的票数和倍数。
	orientMinVotes  = 5
	orientVoteRatio = 3
	// orientCleanVotes：一张反对票都没有（这个方向上的另外两种、另一个方向上的全部都是 0）时要的票数。成绩单、名单这样
	// 以表格为主的页标点很少（真实扫描件 0068.jpg：4 票对 0）。
	orientCleanVotes = 3
	// orientStroke：字是正的（或倒的）那个方向上，横向的笔画宽至少是竖向的这么多倍（另一个方向上反过来）。仿宋的横竖笔画
	// 差不多粗（正着时约 1.00～1.09），M14-2c 从 1.05 降到 1.02（转错仍靠行距和标点的票挡住，竖排的仿宋、楷体仍测不出）。
	orientStroke = 1.02
	// orientLineGap：行是横的：相邻两行的空隙的中位数至少是行高的这么多倍。
	orientLineGap = 0.3
)

// orientVotes 是标点的票：A 正、B 倒、C 不像横排。
type orientVotes struct{ A, B, C int }

// detectOrient 测 r（只按文件里的方向转正的缩小图）应该顺时针转多少度才正（0、90、180、270）；测不出时 ok 为 false。
func detectOrient(r *Raster) (int, bool) {
	rot, _, ok := orientDetail(r)
	return rot, ok
}

// orientDetail 同 detectOrient，另给出定方向用的那个方向上的票（测试用）。
func orientDetail(r *Raster) (int, orientVotes, bool) {
	frames, ok := orientFrames(r)
	if !ok {
		return 0, orientVotes{}, false
	}
	return decideOrient(frames)
}

// orientFrames 取字，按不转、转 90° 两个方向各数一遍（见文件开头的 1、2）。字太少、太多时 ok 为 false。
func orientFrames(r *Raster) ([2]orientFrame, bool) {
	var frames [2]orientFrame
	w, h := r.W, r.H
	if w < 64 || h < 64 {
		return frames, false
	}
	dark, ok := textMask(r)
	if !ok {
		return frames, false
	}
	glyph := blobMask(glyphBlobs(dark, w, h, max(8, max(w, h)/25)), w*h)
	var xs, ys []int32
	for i, d := range glyph {
		if d {
			xs = append(xs, int32(2*(i%w)+1-w))
			ys = append(ys, int32(2*(i/w)+1-h))
		}
	}
	n := len(xs)
	if n < max(500, w*h/2000) || n > w*h*3/10 {
		return frames, false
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
	mask := newRaster(w, h, 1)
	for i, d := range glyph {
		if !d {
			mask.Pix[i] = 255
		}
	}
	var inks [2][]bool
	var dims [2][2]int
	for k, base := range []int{0, 90} {
		f := &frames[k]
		f.base = base
		center := float64(base)
		as := angles(center-skewRange, center+skewRange, skewCoarse)
		ss := scores(as, score)
		bi := argmax(ss)
		med := median(ss)
		if med <= 0 || float64(ss[bi]) < skewMinPeak*float64(med) {
			continue
		}
		fine := angles(max(center-skewRange, as[bi]-skewCoarse), min(center+skewRange, as[bi]+skewCoarse), skewFine)
		fs := scores(fine, score)
		// 投影的角度 deg 就是纠斜要转的角度（同 detectSkew）；按 90° 转过以后要再转 deg − 90。
		angle := fine[argmax(fs)] - center
		m := deskew(rotate(mask, base), angle)
		ink := make([]bool, len(m.Pix))
		for i, x := range m.Pix {
			ink[i] = x < 128
		}
		f.votes, f.lineH, f.lineGap = punctVotes(ink, m.W, m.H)
		f.ok = true
		inks[k], dims[k] = ink, [2]int{m.W, m.H}
	}
	// 笔画宽的比：两个方向用同一个上限（较小的行高的 1/4；行切错了的方向上行高会很大）。
	em := 0.0
	for _, f := range frames {
		if f.ok && f.lineH > 0 && (em == 0 || f.lineH < em) {
			em = f.lineH
		}
	}
	for k := range frames {
		if frames[k].ok {
			frames[k].stroke = strokeRatio(inks[k], dims[k][0], dims[k][1], em)
		}
	}
	return frames, true
}

// orientFrame 是按 base（0 或 90）转过、纠斜之后（文字行假定是横的）数出来的东西。
type orientFrame struct {
	base    int
	ok      bool // 投影有成行的峰
	votes   orientVotes
	lineH   float64 // 行高的中位数
	lineGap float64 // 相邻两行之间的空隙的中位数（横排的行距；竖排的页按列切开的"行"之间只有字距）
	stroke  float64 // 横向的笔画宽 / 竖向的笔画宽（宋体正着时竖笔粗、横笔细，> 1）
}

// decideOrient 按两个方向上数出来的东西定方向（见文件开头）：字是正的（或倒的）那个方向，行要是横的，标点的票要够，
// 另一个方向上（字是横躺着的）差不多没有票。
func decideOrient(frames [2]orientFrame) (int, orientVotes, bool) {
	f, o := frames[0], frames[1]
	if !f.ok || (o.ok && o.stroke > f.stroke) {
		f, o = o, f
	}
	if !f.ok || f.stroke < orientStroke || (o.ok && o.stroke*orientStroke > 1) {
		return 0, f.votes, false
	}
	// 行是横的：行和行之间有行距（竖排的页在这个方向上切出来的"行"之间只有字距）。
	if f.lineGap < orientLineGap*f.lineH {
		return 0, f.votes, false
	}
	v := f.votes
	other := o.votes.A + o.votes.B + o.votes.C
	// enough：票够多且明显占优，或者票少一些但一张反对票都没有。
	enough := func(n, against int) bool {
		if n >= orientCleanVotes && against+other == 0 {
			return true
		}
		return n >= orientMinVotes && n >= orientVoteRatio*against && orientVoteRatio*other <= n
	}
	switch {
	case enough(v.A, v.B+v.C):
		return f.base, v, true
	case enough(v.B, v.A+v.C):
		return f.base + 180, v, true
	}
	return 0, v, false
}

// strokeRatio 是 ink（文字行是横的）里横向、竖向的笔画宽的比：不超过 0.25 个行高的横向连续墨的平均长度 / 竖向的。
func strokeRatio(ink []bool, w, h int, lineH float64) float64 {
	limit := max(3, int(0.25*lineH))
	var hs, hn, vs, vn int
	for y := 0; y < h; y++ {
		run := 0
		for x := 0; x <= w; x++ {
			if x < w && ink[y*w+x] {
				run++
				continue
			}
			if run > 0 && run <= limit {
				hs += run
				hn++
			}
			run = 0
		}
	}
	for x := 0; x < w; x++ {
		run := 0
		for y := 0; y <= h; y++ {
			if y < h && ink[y*w+x] {
				run++
				continue
			}
			if run > 0 && run <= limit {
				vs += run
				vn++
			}
			run = 0
		}
	}
	if hn == 0 || vn == 0 || vs == 0 {
		return 1
	}
	return (float64(hs) / float64(hn)) / (float64(vs) / float64(vn))
}

// glyphBlobs 是 dark 里外接框的宽、高都不超过 maxSide 的 8 连通块（带像素；字大小的块：照片、大片深色、表格框线、长横线
// 都去掉），按第一个像素的扫描顺序。
func glyphBlobs(dark []bool, w, h, maxSide int) []blob {
	all := labelBoxes(dark, w, h, true)
	out := all[:0]
	for _, c := range all {
		if c.x1-c.x0+1 <= maxSide && c.y1-c.y0+1 <= maxSide {
			out = append(out, c)
		}
	}
	return out
}

// blobMask 是 blobs 的像素的掩码（n 个像素）。
func blobMask(blobs []blob, n int) []bool {
	out := make([]bool, n)
	for _, c := range blobs {
		for _, i := range c.pix {
			out[i] = true
		}
	}
	return out
}

// blob 是一个 8 连通块：外接框 [x0, x1]×[y0, y1]（含）、像素数；pix 是各像素的下标（只在要的时候给）。
type blob struct {
	x0, y0, x1, y1 int
	n              int
	pix            []int32
}

// labelBoxes 给 mask 里的 8 连通块算外接框和像素数（按第一个像素的扫描顺序）。withPix 时带上各像素的下标（按走到的顺序）。
func labelBoxes(mask []bool, w, h int, withPix bool) []blob {
	var out []blob
	var pix []int32
	var visit func(x, y int)
	if withPix {
		visit = func(x, y int) { pix = append(pix, int32(y*w+x)) }
	}
	eachBlob(mask, w, h, visit, func(b blob) {
		b.pix, pix = pix, nil
		out = append(out, b)
	})
	return out
}

// eachBlob 逐个走 mask 里的 8 连通块（按第一个像素的扫描顺序，块里深度优先）：走到每个像素时调 visit（可为 nil），一块
// 走完时调 done（外接框、像素数，不带 pix）。
func eachBlob(mask []bool, w, h int, visit func(x, y int), done func(b blob)) {
	seen := make([]bool, len(mask))
	var stack []int32
	for start, d := range mask {
		if !d || seen[start] {
			continue
		}
		b := blob{x0: start % w, y0: start / w, x1: start % w, y1: start / w}
		stack = append(stack[:0], int32(start))
		seen[start] = true
		for len(stack) > 0 {
			i := int(stack[len(stack)-1])
			stack = stack[:len(stack)-1]
			b.n++
			x, y := i%w, i/w
			if visit != nil {
				visit(x, y)
			}
			b.x0, b.x1 = min(b.x0, x), max(b.x1, x)
			b.y0, b.y1 = min(b.y0, y), max(b.y1, y)
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := x+dx, y+dy
					if nx < 0 || ny < 0 || nx >= w || ny >= h {
						continue
					}
					if j := ny*w + nx; mask[j] && !seen[j] {
						seen[j] = true
						stack = append(stack, int32(j))
					}
				}
			}
		}
		done(b)
	}
}

// punctVotes 在转正后（行是横的）的字的掩码上数标点的票（见文件开头）。
func punctVotes(ink []bool, w, h int) (orientVotes, float64, float64) {
	var v orientVotes
	// 行：每行像素数的投影，超过 p95 的 1/50 的连续行是一行文字（隔 2 像素以内的并起来）。
	prof := make([]int, h)
	for y := 0; y < h; y++ {
		for _, d := range ink[y*w : (y+1)*w] {
			if d {
				prof[y]++
			}
		}
	}
	var nz []int64
	for _, p := range prof {
		if p > 0 {
			nz = append(nz, int64(p))
		}
	}
	if len(nz) == 0 {
		return v, 0, 0
	}
	t := max(1, int(quantile(nz, 0.95))/50)
	type band struct{ y0, y1 int } // [y0, y1)
	var bands []band
	for y := 0; y < h; {
		if prof[y] <= t {
			y++
			continue
		}
		y0 := y
		for y < h && prof[y] > t {
			y++
		}
		if k := len(bands) - 1; k >= 0 && y0-bands[k].y1 <= 2 {
			bands[k].y1 = y
		} else {
			bands = append(bands, band{y0, y})
		}
	}
	var heights []int64
	for _, b := range bands {
		if b.y1-b.y0 >= 6 {
			heights = append(heights, int64(b.y1-b.y0))
		}
	}
	if len(heights) == 0 {
		return v, 0, 0
	}
	medH := float64(median(heights))
	// 块按中心所在的行分开。
	lines := make([][]blob, len(bands))
	for _, c := range labelBoxes(ink, w, h, false) {
		cy := (c.y0 + c.y1) / 2
		lo, hi := 0, len(bands)
		for lo < hi {
			mid := (lo + hi) / 2
			if bands[mid].y1 <= cy {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo < len(bands) && bands[lo].y0 <= cy {
			lines[lo] = append(lines[lo], c)
		}
	}
	for li, b := range bands {
		bh := float64(b.y1 - b.y0)
		if bh < 0.5*medH || bh > 2.5*medH {
			continue
		}
		cs := lines[li]
		for i, s := range cs {
			sw, sh := s.x1-s.x0+1, s.y1-s.y0+1
			if float64(max(sw, sh)) > orientSmall*bh || float64(max(sw, sh)) < max(2, orientMinSize*bh) || s.n < 3 {
				continue
			}
			// 横向上和别的块重叠的不算（字的一部分）；同时找左右最近的块。
			gapL, gapR := math.Inf(1), math.Inf(1)
			alone := true
			reach := 2 * bh
			for j, o := range cs {
				if j == i {
					continue
				}
				if o.x1 >= s.x0-1 && o.x0 <= s.x1+1 {
					alone = false
					break
				}
				if o.x1 < s.x0 {
					if d := float64(s.x0 - o.x1 - 1); d <= reach {
						gapL = min(gapL, d)
					}
				} else if d := float64(o.x0 - s.x1 - 1); d <= reach {
					gapR = min(gapR, d)
				}
			}
			if !alone {
				continue
			}
			// 行的上下沿：左右 4 个行高以内大块的上沿、下沿的中位数。
			scx := float64(s.x0+s.x1) / 2
			var tops, bots []int64
			for j, o := range cs {
				if j == i || float64(o.y1-o.y0+1) < 0.5*bh || math.Abs(float64(o.x0+o.x1)/2-scx) > 4*bh {
					continue
				}
				tops = append(tops, int64(o.y0))
				bots = append(bots, int64(o.y1+1))
			}
			if len(tops) < 3 {
				continue
			}
			top, bot := float64(median(tops)), float64(median(bots))
			if bot-top < 0.5*bh {
				continue
			}
			frac := (float64(s.y0+s.y1+1)/2 - top) / (bot - top)
			near, far := orientNear*bh, orientFar*bh
			left := gapL <= near && gapR >= far
			right := gapR <= near && gapL >= far
			low, high := frac >= orientHigh, frac <= orientLow
			switch {
			case low && left:
				v.A++
			case high && right:
				v.B++
			case low && right, high && left:
				v.C++
			}
		}
	}
	var gaps []int64
	for i := 1; i < len(bands); i++ {
		gaps = append(gaps, int64(bands[i].y0-bands[i-1].y1))
	}
	gap := 0.0
	if len(gaps) > 0 {
		gap = float64(median(gaps))
	}
	return v, medH, gap
}
