package imageedit

// 找装订孔（requirements 5.12）：在转过、纠斜之后的缩小图上（同去黑边），找靠近纸边、大小相近、排成一排的圆形深色孔
// （黑底板透过来的黑孔、白底板时灰色的孔影）。要保守：正文里的"○●〇"、圆章、表格里的圆圈、照片里的圆点都不能当成孔。
//
//  1. 纸外：比纸面亮度 P（中间一块的 75% 分位）的 0.75 暗、和图边（或纠斜补白的角）连着的像素（同去黑边）。每行、每列
//     纸面的左右、上下边就是纸外以内的第一个像素（没有黑边时就是图边）。
//  2. 墨：不在纸外、比局部纸色暗 max(14, 7%) 以上的像素，或有颜色的像素（各通道最大减最小 ≥ 48）。局部纸色是约 10 mm 的
//     格子里亮度的 90% 分位、再取 3×3 格的最大（压在字上、孔上的格子不受影响）。墨按 8 连通分块。
//  3. 一个块是"像孔"的，要：大小（外接框宽高的平均）在 holeMinMM～holeMaxMM 之间；宽高比 ≤ 1.2；面积是外接框内切椭圆的
//     0.88～1.10（实心的圆：○〇◎ 这种圈、字都不是）；边上的像素到中心的距离的变异系数 ≤ 0.12、平均是半径的 0.8～1.2 倍
//     （圆）；有颜色的像素不到 1 成（红章不是）；周围一圈（离中心 1.25 倍半径 + 1 像素起、宽 max(1.5 mm, 0.6 倍半径)）
//     在纸上的部分至少占 4 成，其中的墨不到 3%（孔周围是空白的纸：列表的 ●、表格里的 ●、照片上的点旁边都有字、线、图）；
//     中心离最近的纸边不超过 holeMaxEdgeMM。
//  4. 排成一排：同一条纸边旁边的"像孔"的块，离纸边的距离相差不到 max(2 mm, 0.25 倍直径)、直径相差不到 1.25 倍、亮度相差
//     不到 60 的分成一组；一组 2～6 个、相邻两个沿纸边相距至少 max(20 mm, 3 倍直径) 才算装订孔（一个孔不算）。
//  5. 每个孔给一个框：外接框往外扩 max(0.8 mm, 0.2 倍直径)（盖住孔边的阴影、模糊），换算到全尺寸。
//
// 参数是在合成的扫描件上调的，拿到真实扫描件后重调这些常量。

import (
	"math"
	"slices"

	"doclite/imaging/raster"
)

const (
	holeMinMM     = 3.5  // 孔的直径下限
	holeMaxMM     = 11.5 // 上限（常见 4–10 mm，加上阴影、模糊）
	holeMaxEdgeMM = 25.0 // 孔的中心离纸边最远
	holeCellMM    = 10.0 // 局部纸色的格子
	holeMinSpanMM = 20.0 // 同一排相邻两个孔沿纸边至少相距
	holeMarginMM  = 0.8  // 框比孔大一圈
	holeCenterTol = 0.2  // 一排孔的中心离纸边中点最远（边长的比例）
	holeMarginK   = 0.2  // 框比孔大一圈：至少直径的这么多倍

	holeMinPaper = 80   // 纸面亮度 P 低于它的不找
	holeMinCell  = 16   // 局部纸色的格子至少这么多像素
	holePaperQ   = 0.90 // 局部纸色取格子里亮度的这个分位
	holeInkMin   = 14   // 墨比局部纸色至少暗这么多级，
	holeInkPct   = 7    // 或局部纸色的这么多 %（取大的）
	holeColor    = 48   // 各通道最大减最小至少这么多的像素算有颜色
	holeAspect   = 1.2  // 孔的外接框宽高比最大
	holeFillMin  = 0.88 // 面积是外接框内切椭圆的这么多倍以上，
	holeFillMax  = 1.10 // 以下（实心的圆）
	// holeColoredMax：有颜色的像素不到这么多（比例）。
	holeColoredMax = 0.1
)

// holeCand 是一个"像孔"的块。
type holeCand struct {
	b      raster.Blob
	cx, cy float64 // 中心
	d      float64 // 直径（像素）
	luma   float64 // 平均亮度
	side   int     // 最近的纸边：0 左、1 右、2 上、3 下
	edge   float64 // 中心到那条纸边的距离（像素）
	hole   bool    // 离纸边够近、周围是空白的纸（像孔）
}

// detectHoles 在 r（转过、纠斜之后的缩小图）上找装订孔，返回各孔的框 [x0, x1)×[y0, y1)（r 上的坐标）。outside 标出纠斜后
// 角上补白的像素（没纠斜时为 nil）。mm 是 r 上每毫米的像素数。没找到为 nil。步骤见文件开头。
func detectHoles(r *raster.Raster, outside []bool, mm float64) [][4]int {
	w, h := r.W, r.H
	if w < 64 || h < 64 || mm <= 0 {
		return nil
	}
	g := luma(r)
	var hist [256]int
	for y := h / 4; y < h*3/4; y++ {
		for _, v := range g[y*w+w/4 : y*w+w*3/4] {
			hist[v]++
		}
	}
	paper := raster.Percentile(&hist, 0.75)
	if paper < holeMinPaper {
		return nil
	}
	tb := paper * 3 / 4
	pass := make([]bool, w*h)
	for i, v := range g {
		pass[i] = int(v) < tb || (outside != nil && outside[i])
	}
	hp := &holePage{r: r, g: g, w: w, h: h, mm: mm, off: floodFromEdges(w, h, pass)}
	hp.findEdges()
	hp.findInk(paper)
	return hp.rows(hp.candidates())
}

// holePage 是找装订孔时一页的公共数据（[detectHoles] 的各步）。
type holePage struct {
	r    *raster.Raster
	g    []byte // 亮度（[luma]）
	w, h int
	mm   float64
	// off 是纸外（第 1 步）；left、right 是每行纸面的左右边，top、bottom 是每列的上下边（整行、整列都在纸外时为 −1）；ink 是墨
	// （第 2 步）。
	off                      []bool
	left, right, top, bottom []int
	ink                      []bool
}

// findEdges 定每行、每列的纸边（第 1 步）。
func (hp *holePage) findEdges() {
	w, h, off := hp.w, hp.h, hp.off
	hp.left, hp.right = make([]int, h), make([]int, h)
	for y := 0; y < h; y++ {
		hp.left[y], hp.right[y] = -1, -1
		for x := 0; x < w; x++ {
			if !off[y*w+x] {
				hp.left[y] = x
				break
			}
		}
		for x := w - 1; x >= 0; x-- {
			if !off[y*w+x] {
				hp.right[y] = x + 1
				break
			}
		}
	}
	hp.top, hp.bottom = make([]int, w), make([]int, w)
	for x := 0; x < w; x++ {
		hp.top[x], hp.bottom[x] = -1, -1
		for y := 0; y < h; y++ {
			if !off[y*w+x] {
				hp.top[x] = y
				break
			}
		}
		for y := h - 1; y >= 0; y-- {
			if !off[y*w+x] {
				hp.bottom[x] = y + 1
				break
			}
		}
	}
}

// findInk 标出墨（第 2 步）：局部纸色是格子里不在纸外的像素的亮度 holePaperQ 分位，再取 3×3 格的最大（没有的按 paper）。
func (hp *holePage) findInk(paper int) {
	w, h, g, off := hp.w, hp.h, hp.g, hp.off
	cell := max(holeMinCell, int(holeCellMM*hp.mm+0.5))
	gx, gy := (w+cell-1)/cell, (h+cell-1)/cell
	level := make([]int, gx*gy)
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			var ch [256]int
			cnt := 0
			for y := j * cell; y < min(h, (j+1)*cell); y++ {
				for x := i * cell; x < min(w, (i+1)*cell); x++ {
					if k := y*w + x; !off[k] {
						ch[g[k]]++
						cnt++
					}
				}
			}
			level[j*gx+i] = -1
			if cnt*4 >= cell*cell {
				level[j*gx+i] = raster.Percentile(&ch, holePaperQ)
			}
		}
	}
	local := make([]int, gx*gy)
	for j := 0; j < gy; j++ {
		for i := 0; i < gx; i++ {
			m := -1
			for jj := max(0, j-1); jj <= min(gy-1, j+1); jj++ {
				for ii := max(0, i-1); ii <= min(gx-1, i+1); ii++ {
					m = max(m, level[jj*gx+ii])
				}
			}
			if m < 0 {
				m = paper
			}
			local[j*gx+i] = m
		}
	}
	hp.ink = make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			k := y*w + x
			if off[k] {
				continue
			}
			lv := local[(y/cell)*gx+x/cell]
			hp.ink[k] = int(g[k]) < lv-max(holeInkMin, lv*holeInkPct/100)
		}
	}
}

// colored：第 k 个像素有颜色（各通道最大减最小至少 holeColor）。
func (hp *holePage) colored(k int) bool {
	if hp.r.Ch != 3 {
		return false
	}
	p := hp.r.Pix[k*3 : k*3+3]
	return int(max(p[0], p[1], p[2]))-int(min(p[0], p[1], p[2])) >= holeColor
}

// candidates 是圆形的实心块（大小、形状、颜色像孔，第 3 步），记下最近的纸边；hole 是还离纸边够近、周围是空白的纸。
func (hp *holePage) candidates() []holeCand {
	w, h, mm := hp.w, hp.h, hp.mm
	minD, maxD := holeMinMM*mm, holeMaxMM*mm
	var rounds []holeCand
	for _, b := range raster.Blobs(hp.ink, w, h, true) {
		bw, bh := float64(b.X1-b.X0+1), float64(b.Y1-b.Y0+1)
		d := (bw + bh) / 2
		if d < minD || d > maxD || max(bw, bh) > holeAspect*min(bw, bh) {
			continue
		}
		if fill := float64(b.N) / (math.Pi / 4 * bw * bh); fill < holeFillMin || fill > holeFillMax {
			continue
		}
		var sx, sy, sl float64
		nc := 0
		for _, p := range b.Pix {
			i := int(p)
			sx += float64(i % w)
			sy += float64(i / w)
			sl += float64(hp.g[i])
			if hp.colored(i) {
				nc++
			}
		}
		n := float64(len(b.Pix))
		if float64(nc) >= holeColoredMax*n {
			continue
		}
		c := holeCand{b: b, cx: sx / n, cy: sy / n, d: d, luma: sl / n}
		if !roundBlob(&c, hp.ink, w, h) {
			continue
		}
		x, y := int(c.cx+0.5), int(c.cy+0.5)
		dist := [4]float64{math.Inf(1), math.Inf(1), math.Inf(1), math.Inf(1)}
		if hp.left[y] >= 0 {
			dist[0], dist[1] = c.cx-float64(hp.left[y]), float64(hp.right[y])-c.cx
		}
		if hp.top[x] >= 0 {
			dist[2], dist[3] = c.cy-float64(hp.top[x]), float64(hp.bottom[x])-c.cy
		}
		for s := 1; s < 4; s++ {
			if dist[s] < dist[c.side] {
				c.side = s
			}
		}
		c.edge = dist[c.side]
		if c.edge < c.d/2 || c.edge > 2*holeMaxEdgeMM*mm {
			continue
		}
		c.hole = c.edge <= holeMaxEdgeMM*mm && clearAround(&c, hp.ink, hp.off, w, h, mm)
		rounds = append(rounds, c)
	}
	return rounds
}

// rows 把每条纸边旁边像孔的块按离边的距离、直径、亮度分组（第 4 步），排成一排的给框（第 5 步）。
func (hp *holePage) rows(rounds []holeCand) [][4]int {
	w, h, mm := hp.w, hp.h, hp.mm
	var out [][4]int
	for side := 0; side < 4; side++ {
		var list []holeCand
		for _, c := range rounds {
			if c.side == side && c.hole {
				list = append(list, c)
			}
		}
		used := make([]bool, len(list))
		for i := range list {
			if used[i] {
				continue
			}
			group := []int{i}
			for j := i + 1; j < len(list); j++ {
				if !used[j] && sameRow(list[i], list[j], mm) {
					group = append(group, j)
				}
			}
			for _, k := range group {
				used[k] = true
			}
			if !validRow(list, group, side, mm, w, h) || listLike(list[i], rounds, mm) {
				continue
			}
			for _, k := range group {
				c := list[k]
				m := int(max(holeMarginMM*mm, holeMarginK*c.d) + 0.5)
				out = append(out, [4]int{max(0, c.b.X0-m), max(0, c.b.Y0-m), min(w, c.b.X1+1+m), min(h, c.b.Y1+1+m)})
			}
		}
	}
	return out
}

// listLike：同一条纸边旁边、和 seed 一排的位置上还有不像孔的同样的圆块（周围有字，或离纸边稍远）——是列表的 ●、表格里的
// 一列 ●，不是孔。
func listLike(seed holeCand, rounds []holeCand, mm float64) bool {
	for _, c := range rounds {
		if c.side == seed.side && !c.hole && sameRow(seed, c, mm) {
			return true
		}
	}
	return false
}

// roundBlob：块是圆的（边上的像素到中心的距离差不多，平均差不多是半径）。
func roundBlob(c *holeCand, ink []bool, w, h int) bool {
	var sum, sum2, n float64
	for _, p := range c.b.Pix {
		i := int(p)
		x, y := i%w, i/w
		if x > 0 && x < w-1 && y > 0 && y < h-1 && ink[i-1] && ink[i+1] && ink[i-w] && ink[i+w] {
			continue
		}
		dx, dy := float64(x)-c.cx, float64(y)-c.cy
		d := math.Sqrt(dx*dx+dy*dy) + 0.5
		sum += d
		sum2 += d * d
		n++
	}
	if n < 8 {
		return false
	}
	mean := sum / n
	sd := math.Sqrt(max(0, sum2/n-mean*mean))
	r := c.d / 2
	return sd <= 0.12*mean && mean >= 0.8*r && mean <= 1.2*r
}

// clearAround：块周围一圈在纸上的部分够多，而且差不多没有墨。
func clearAround(c *holeCand, ink, off []bool, w, h int, mm float64) bool {
	r := c.d / 2
	r0 := 1.25*r + 1
	r1 := r0 + max(1.5*mm, 0.6*r)
	var total, paper, dark int
	for y := max(0, int(c.cy-r1)); y <= min(h-1, int(c.cy+r1)); y++ {
		for x := max(0, int(c.cx-r1)); x <= min(w-1, int(c.cx+r1)); x++ {
			dx, dy := float64(x)-c.cx, float64(y)-c.cy
			d := math.Sqrt(dx*dx + dy*dy)
			if d < r0 || d > r1 {
				continue
			}
			total++
			k := y*w + x
			if off[k] {
				continue
			}
			paper++
			if ink[k] {
				dark++
			}
		}
	}
	return total > 0 && paper*10 >= total*4 && dark*100 <= paper*3
}

// sameRow：两个像孔的块像是同一排的（离同一条纸边一样远、一样大、一样深）。
func sameRow(a, b holeCand, mm float64) bool {
	tol := max(2*mm, 0.25*max(a.d, b.d))
	return math.Abs(a.edge-b.edge) <= tol && max(a.d, b.d) <= 1.25*min(a.d, b.d) && math.Abs(a.luma-b.luma) <= 60
}

// validRow：一组是一排装订孔：2～6 个，沿纸边相邻两个至少相距 max(20 mm, 3 倍直径)，整排的中心离这条边的中点不超过
// 边长的 holeCenterTol（打孔机、手工打孔都是对着纸边的中间打的）。w×h 是图的尺寸。
func validRow(list []holeCand, group []int, side int, mm float64, w, h int) bool {
	if len(group) < 2 || len(group) > 6 {
		return false
	}
	pos := make([]float64, 0, len(group))
	var d, sum float64
	for _, k := range group {
		c := list[k]
		p := c.cx
		if side <= 1 {
			p = c.cy
		}
		pos = append(pos, p)
		sum += p
		d = max(d, c.d)
	}
	length := float64(w)
	if side <= 1 {
		length = float64(h)
	}
	if math.Abs(sum/float64(len(pos))-length/2) > holeCenterTol*length {
		return false
	}
	slices.Sort(pos)
	for i := 1; i < len(pos); i++ {
		if pos[i]-pos[i-1] < max(holeMinSpanMM*mm, 3*d) {
			return false
		}
	}
	return true
}

// DetectHoles 在缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正（可为 nil）之后的图上找装订孔（找装订孔、去装订孔）：
// 返回全尺寸、旋转纠斜之后的整数坐标的框（Auto 为 true，比孔大一圈）；没找到为 nil。
func (d *previewDetector) DetectHoles(deg int, angle float64, dw *Dewarp) []EraseBox {
	r, outside := d.geometry(deg, angle, dw, true)
	gw, gh := GeometrySize(d.p.Info.Width, d.p.Info.Height, deg)
	boxes := detectHoles(r, outside, PxPerMM(d.p.Info.DPI, float64(r.W)/float64(gw)))
	var out []EraseBox
	for _, b := range boxes {
		x0, y0, x1, y1 := toFull(b, r.W, r.H, gw, gh)
		if x1 > x0 && y1 > y0 {
			out = append(out, EraseBox{X: x0, Y: y0, W: x1 - x0, H: y1 - y0, Auto: true})
		}
	}
	return out
}

// toFull 把 w×h 的缩小图上的框 b = [x0, x1)×[y0, y1) 换算到全尺寸 gw×gh：左上取下整、右下取上整（框里的东西不会少），落在图内。
func toFull(b [4]int, w, h, gw, gh int) (int, int, int, int) {
	x0, y0, x1, y1 := b[0], b[1], b[2], b[3]
	fx0 := int(int64(x0) * int64(gw) / int64(w))
	fy0 := int(int64(y0) * int64(gh) / int64(h))
	fx1 := min(gw, int((int64(x1)*int64(gw)+int64(w)-1)/int64(w)))
	fy1 := min(gh, int((int64(y1)*int64(gh)+int64(h)-1)/int64(h)))
	return fx0, fy0, fx1, fy1
}
