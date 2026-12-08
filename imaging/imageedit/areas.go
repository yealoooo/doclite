package imageedit

// 局部处理（requirements 5.12"局部处理"，client/BRIDGE.md"局部处理"）：settings.areas 记着框选的框，文字增强、去噪点、锐化、
// 亮度对比度只处理框里的。框是原图按文件里的方向转正后的全尺寸整数像素（同章框，不受旋转、纠斜、展平、裁剪影响），四种合起来最多
// MaxAreas 个。各自在固定生效顺序里整页那一步的同一个位置做（不多一步）：
//   - 效果：框里是整页的加上框的——档取两个里大的，亮度、对比度两个相加（限制在 −100～100）；整页没开就只有框里。同一种的框叠住的
//     地方档取大的：按框里的档从小到大一层层混（[levelLayers]：同一档的框权重取大的，大的一档盖住小的）；亮度对比度按 areas.adjust
//     里的先后一个个混（[adjustAreas]：后面的盖住前面的，不叠加）。框的档不比整页的大的框什么都不改；
//   - 范围：这一步的图上每个像素的中心按生成时取像素的同一套换算换回原图（[areaMap]：加上裁掉的偏移 → 展平（取纠斜后的图上
//     y + D 处，同 [dewarp] 的定点数）→ 纠斜的逆（绕画布中心，同 [deskew] 的定点数）→ 旋转的逆 → 按比例放大到全尺寸，2^16 的
//     定点数），落在框里（框先截到图内：超出图的部分不算）的才算，所以纠斜过的图上框是斜的。先按外接框（[areaMap.bound]：同章框的
//     换算，展平按网格里最大位移的 3 倍加高——Catmull-Rom 插值会冲过网格点——再各边多 2 像素）定要看的范围，只在里面逐像素换算；
//   - 框边：像素离框边（原图上量，横竖取近的）d，过渡宽 R = min(过渡的毫米 × 原图 DPI（没有按 300）/ 25.4, 框的短边 / 4)，权重
//     min(256, 256·d / R)（0～256 的整数，框外是 0）：锐化、亮度对比度 2 mm（[sharpenAreas]、[adjustAreas]：整页那一档的结果和
//     框里那一档的结果按权重混，框外一个字节都不变，往里单调地加到全强度，全强度的地方和整页开这一档逐字节一样）；文字增强 1 mm
//     （[Env.textEnhance]：笔画加深的倍数按权重混，只改字行里的笔画）；去噪点不过渡（[despeckleAreas]：只去整个在框里的点和斑）。
// 全是整数（定点数），多线程只按行分工，同一组参数结果逐字节一样。没有 areas 时走原来的路，结果逐字节不变（引擎版本不变）。

import (
	"math"
	"slices"

	"doclite/imaging/imagehdr"
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// MaxAreas 是局部处理的框（四种合起来）的个数上限。
const MaxAreas = 30

// 框边过渡的宽（十分之一毫米）：锐化、亮度对比度 2 mm，文字增强 1 mm（去噪点不过渡）。
const (
	areaRampMM10 = 20
	textRampMM10 = 10
)

// Areas 是 settings.areas：按操作分组的框选的框。规整后空的组是 nil（不写），全空的 Areas 是 nil。
type Areas struct {
	TextEnhance []AreaLevel  `json:"text_enhance,omitempty"`
	Despeckle   []AreaLevel  `json:"despeckle,omitempty"`
	Sharpen     []AreaLevel  `json:"sharpen,omitempty"`
	Adjust      []AreaAdjust `json:"adjust,omitempty"`
}

// AreaLevel 是文字增强、去噪点、锐化的一个框：框（写法同 [raster.Box]）和框里的档（small、medium、large；和整页的取大的）。
type AreaLevel struct {
	X     int    `json:"x"`
	Y     int    `json:"y"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Level string `json:"level"`
}

// AreaAdjust 是亮度对比度的一个框：框（写法同 [raster.Box]）和框里的亮度、对比度（各 −100～100，不能都是 0；和整页的相加）。
type AreaAdjust struct {
	X          int `json:"x"`
	Y          int `json:"y"`
	W          int `json:"w"`
	H          int `json:"h"`
	Brightness int `json:"brightness"`
	Contrast   int `json:"contrast"`
}

// Box 是这个框。
func (a AreaLevel) Box() raster.Box { return raster.Box{X: a.X, Y: a.Y, W: a.W, H: a.H} }

// Box 是这个框。
func (a AreaAdjust) Box() raster.Box { return raster.Box{X: a.X, Y: a.Y, W: a.W, H: a.H} }

// Count 是四种合起来的框数（a 为 nil 时是 0）。
func (a *Areas) Count() int {
	if a == nil {
		return 0
	}
	return len(a.TextEnhance) + len(a.Despeckle) + len(a.Sharpen) + len(a.Adjust)
}

// Clone 复制一份（nil 还是 nil）。
func (a *Areas) Clone() *Areas {
	if a == nil {
		return nil
	}
	return &Areas{TextEnhance: slices.Clone(a.TextEnhance), Despeckle: slices.Clone(a.Despeckle),
		Sharpen: slices.Clone(a.Sharpen), Adjust: slices.Clone(a.Adjust)}
}

// normalized：空的组是 nil，全空是 nil（不改 a 指向的值）。
func (a *Areas) normalized() *Areas {
	if a.Count() == 0 {
		return nil
	}
	out := *a
	empty := func(s []AreaLevel) []AreaLevel {
		if len(s) == 0 {
			return nil
		}
		return s
	}
	out.TextEnhance, out.Despeckle, out.Sharpen = empty(a.TextEnhance), empty(a.Despeckle), empty(a.Sharpen)
	if len(a.Adjust) == 0 {
		out.Adjust = nil
	}
	return &out
}

// sameAreas：两组框一样（规整后的写法逐项比；先后也算：亮度对比度后面的盖住前面的）。
func sameAreas(a, b *Areas) bool {
	a, b = a.normalized(), b.normalized()
	if a == nil || b == nil {
		return a == b
	}
	return slices.Equal(a.TextEnhance, b.TextEnhance) && slices.Equal(a.Despeckle, b.Despeckle) &&
		slices.Equal(a.Sharpen, b.Sharpen) && slices.Equal(a.Adjust, b.Adjust)
}

// validAreas 校验 settings.areas：四种合起来最多 MaxAreas 个；x、y 不是负数，宽高大于 0（超出图的生成时不算，这里不查）；档是
// small、medium、large；亮度、对比度各 −100～100、不能都是 0。
func validAreas(a *Areas) error {
	if a == nil {
		return nil
	}
	if n := a.Count(); n > MaxAreas {
		return invalid("局部处理的框最多 %d 个，现在是 %d 个", MaxAreas, n)
	}
	bad := func(x, y, w, h int) bool { return w <= 0 || h <= 0 || x < 0 || y < 0 }
	for _, g := range [][]AreaLevel{a.TextEnhance, a.Despeckle, a.Sharpen} {
		for _, b := range g {
			if bad(b.X, b.Y, b.W, b.H) {
				return invalid("局部处理的框不对（x、y 不能是负数，宽高要大于 0）")
			}
			if Level(b.Level).Rank() == 0 {
				return invalid("局部处理的框的档只能是 small、medium、large")
			}
		}
	}
	for _, b := range a.Adjust {
		if bad(b.X, b.Y, b.W, b.H) {
			return invalid("局部处理的框不对（x、y 不能是负数，宽高要大于 0）")
		}
		if b.Brightness < -MaxAdjust || b.Brightness > MaxAdjust || b.Contrast < -MaxAdjust || b.Contrast > MaxAdjust {
			return invalid("局部处理的亮度、对比度要在 −100 到 100 之间")
		}
		if b.Brightness == 0 && b.Contrast == 0 {
			return invalid("局部处理的亮度、对比度不能都是 0")
		}
	}
	return nil
}

// textOn、despeckleOn、adjustOn：开了这一项（整页的，或局部处理的框）。
func (st Settings) textOn() bool {
	return st.TextEnhance != nil || st.Areas != nil && len(st.Areas.TextEnhance) > 0
}

func (st Settings) despeckleOn() bool {
	return st.Despeckle != nil || st.Areas != nil && len(st.Areas.Despeckle) > 0
}

func (st Settings) adjustOn() bool {
	return st.Adjust != nil || st.Areas != nil && len(st.Areas.Adjust) > 0
}

// areaKinds 是 areas 里有哪几组（位掩码：文字增强 1、去噪点 2、锐化 4、亮度对比度 8）。
func (st Settings) areaKinds() int {
	a, k := st.Areas, 0
	if a == nil {
		return 0
	}
	for i, n := range []int{len(a.TextEnhance), len(a.Despeckle), len(a.Sharpen), len(a.Adjust)} {
		if n > 0 {
			k |= 1 << i
		}
	}
	return k
}

// ---- 这一步的图上的像素换回原图 ----

// areaMap 是这一步的图（[Env.Render] 里裁剪之后，zw×zh；全尺寸或预览的缩小图）上的像素换回原图转正后的全尺寸坐标（见文件开头）。
type areaMap struct {
	st       Settings
	fw, fh   int // 原图转正后的全尺寸
	pw, ph   int // 旋转之前的图（这一步的比例）
	gw, gh   int // 旋转、纠斜、展平之后的图（这一步的比例）
	ox, oy   int // 裁掉的偏移
	zw, zh   int // 这一步的图
	skew     bool
	cos, sin int64 // 纠斜的三角函数（2^deskewFrac 的定点数，同 [deskew]）
	dw       *Dewarp
	xn       []int32 // 展平横向的插值（同 [dewarp]：每列 4 个网格点和权重）
	xw       []int64
	yt       []dewarpTap
	kx, ky   int64 // 放大到全尺寸的比例（2^20 的定点数；全尺寸时正好是 2^20）
	dpi      int   // 算法用的 DPI（[algorithmDPI]）
}

// areaMapAt 是 st 在 pw×ph（[Env.Render] 的输入：转正后的原图，全尺寸或预览的缩小图）上生成时，裁剪之后那张图的 [areaMap]。
func (st Settings) areaMapAt(info imagehdr.Info, pw, ph int) *areaMap {
	gw, gh := GeometrySize(pw, ph, st.Rotate)
	m := &areaMap{st: st, fw: info.Width, fh: info.Height, pw: pw, ph: ph, gw: gw, gh: gh, zw: gw, zh: gh,
		dpi: algorithmDPI(info.DPI)}
	fgw, fgh := GeometrySize(info.Width, info.Height, st.Rotate)
	if c := st.Crop; c != nil && c.Mode == CropCut {
		x0, y0, x1, y1 := scaleRect(c, gw, gh, fgw, fgh)
		m.ox, m.oy, m.zw, m.zh = x0, y0, x1-x0, y1-y0
	}
	if a := st.Deskew.Degrees(); a != 0 {
		rad := a * math.Pi / 180
		m.skew = true
		m.cos = int64(math.Round(math.Cos(rad) * (1 << deskewFrac)))
		m.sin = int64(math.Round(math.Sin(rad) * (1 << deskewFrac)))
	}
	if d := st.Dewarp; d != nil {
		m.dw = d
		xt := dewarpTaps(gw, d.Cols)
		m.xn, m.xw = make([]int32, 4*gw), make([]int64, 4*gw)
		for x := range xt {
			for j := 0; j < 4; j++ {
				m.xn[4*x+j], m.xw[4*x+j] = int32(xt[x].node(j, d.Cols)), xt[x].w[j]
			}
		}
		m.yt = dewarpTaps(gh, d.Rows)
	}
	m.kx = (int64(info.Width) << 20) / int64(max(1, pw))
	m.ky = (int64(info.Height) << 20) / int64(max(1, ph))
	return m
}

// bound 是原图上的框 b 在这一步的图上的外接范围 [x0, y0, x1, y1)（见文件开头；整个在图外时 ok 为 false）。
func (m *areaMap) bound(b raster.Box) (r [4]int, ok bool) {
	plain := m.st
	plain.Dewarp = nil
	fx0, fy0, fx1, fy1, ok := plain.boxGeometry(b, m.fw, m.fh)
	if !ok {
		return r, false
	}
	fgw, fgh := GeometrySize(m.fw, m.fh, m.st.Rotate)
	if d := m.dw; d != nil {
		mx := 0
		for _, v := range d.DY {
			mx = max(mx, v, -v)
		}
		pad := 3*((mx*fgh+9999)/10000) + 2
		fy0, fy1 = max(0, fy0-pad), min(fgh, fy1+pad)
	}
	x0, y0, x1, y1 := scaleBox(raster.Box{X: fx0, Y: fy0, W: fx1 - fx0, H: fy1 - fy0}, m.gw, m.gh, fgw, fgh)
	r = [4]int{max(x0-m.ox-2, 0), max(y0-m.oy-2, 0), min(x1-m.ox+2, m.zw), min(y1-m.oy+2, m.zh)}
	return r, r[0] < r[2] && r[1] < r[3]
}

// areaBox 是一个框在这一步的图上：原图上的范围（截到图内，2^16 的定点数）、过渡的宽，和这一步的图上包住它的范围 b。
type areaBox struct {
	x0, y0, x1, y1 int64
	ramp           int64 // 从框边往里过渡的宽（原图上，2^16 的定点数）；0 不过渡
	b              [4]int
}

// box 是原图上的框 b 的 [areaBox]，过渡宽 rampMM10（十分之一毫米，0 不过渡）。框整个在图外时 ok 为 false。
func (m *areaMap) box(b raster.Box, rampMM10 int64) (areaBox, bool) {
	x0, y0, x1, y1 := max(b.X, 0), max(b.Y, 0), min(b.X+b.W, m.fw), min(b.Y+b.H, m.fh)
	if x0 >= x1 || y0 >= y1 {
		return areaBox{}, false
	}
	bb, ok := m.bound(b)
	if !ok {
		return areaBox{}, false
	}
	ab := areaBox{x0: int64(x0) << 16, y0: int64(y0) << 16, x1: int64(x1) << 16, y1: int64(y1) << 16, b: bb}
	if rampMM10 > 0 {
		ab.ramp = min(rampMM10*int64(m.dpi)<<16/254, int64(min(x1-x0, y1-y0))<<14)
	}
	return ab, true
}

// weight 是原图上 (px, py)（2^16 的定点数）的像素在这个框里的权重（0～256，见文件开头）。
func (b *areaBox) weight(px, py int64) int32 {
	if px < b.x0 || px >= b.x1 || py < b.y0 || py >= b.y1 {
		return 0
	}
	if b.ramp == 0 {
		return 256
	}
	d := min(px-b.x0, b.x1-px, py-b.y0, b.y1-py)
	if d >= b.ramp {
		return 256
	}
	return int32(d << 8 / b.ramp)
}

// areaRow 逐行算这一步的图上的像素在原图上的位置（每个协程一个）。
type areaRow struct {
	m      *areaMap
	px, py []int64 // 第 x 个像素的中心在原图上的位置（2^16 的定点数）
	col    []int64
}

func (m *areaMap) row() *areaRow {
	ar := &areaRow{m: m, px: make([]int64, m.zw), py: make([]int64, m.zw)}
	if m.dw != nil {
		ar.col = make([]int64, m.dw.Cols)
	}
	return ar
}

// at 算第 y 行 [x0, x1) 的像素中心在原图上的位置（写进 px、py）。
func (ar *areaRow) at(y, x0, x1 int) {
	m := ar.m
	yg := y + m.oy
	if d := m.dw; d != nil { // 同 [dewarp]：各列网格点在这一行的位移（2^16 的定点像素）
		ty := &m.yt[yg]
		for i := range ar.col {
			var v int64
			for j := 0; j < 4; j++ {
				if ty.w[j] != 0 {
					v += ty.w[j] * int64(d.DY[ty.node(j, d.Rows)*d.Cols+i])
				}
			}
			ar.col[i] = roundDiv(v*int64(m.gh)*4, 10000)
		}
	}
	pw, ph := int64(m.pw)<<16, int64(m.ph)<<16
	for x := x0; x < x1; x++ {
		xg := x + m.ox
		X, Y := int64(xg)<<16+1<<15, int64(yg)<<16+1<<15
		if m.dw != nil {
			k := 4 * xg
			col := ar.col
			dq := m.xw[k]*col[m.xn[k]] + m.xw[k+1]*col[m.xn[k+1]] + m.xw[k+2]*col[m.xn[k+2]] + m.xw[k+3]*col[m.xn[k+3]]
			Y += (dq + 1<<(dewarpFrac-1)) >> dewarpFrac
		}
		if m.skew { // 同 [deskew]：取原图 中心 + R⁻¹·(目标 − 中心)
			dX, dY := 2*X-int64(m.gw)<<16, 2*Y-int64(m.gh)<<16
			X = (m.cos*dX+m.sin*dY)>>(deskewFrac+1) + int64(m.gw)<<15
			Y = (-m.sin*dX+m.cos*dY)>>(deskewFrac+1) + int64(m.gh)<<15
		}
		switch m.st.Rotate { // 同 [rotate]
		case 90:
			X, Y = Y, ph-X
		case 180:
			X, Y = pw-X, ph-Y
		case 270:
			X, Y = pw-Y, X
		}
		ar.px[x], ar.py[x] = X*m.kx>>20, Y*m.ky>>20
	}
}

// areaLayer 是一层：同一种效果（同一档，或同一组亮度对比度）的框，权重取它们里大的。b 是这些框在这一步的图上的外接范围的并。
type areaLayer struct {
	boxes []areaBox
	b     [4]int
	level string     // 文字增强、去噪点、锐化：框里的档（已经和整页的取大的）
	lut   *[256]byte // 亮度对比度：框里的表
}

func (l *areaLayer) add(ab areaBox) {
	if len(l.boxes) == 0 {
		l.b = ab.b
	} else {
		l.b = unionRect(l.b, ab.b)
	}
	l.boxes = append(l.boxes, ab)
}

func unionRect(a, b [4]int) [4]int {
	return [4]int{min(a[0], b[0]), min(a[1], b[1]), max(a[2], b[2]), max(a[3], b[3])}
}

// layersBound 是几层的外接范围的并（没有层时是空的）。
func layersBound(layers []*areaLayer) [4]int {
	var r [4]int
	for i, l := range layers {
		if i == 0 {
			r = l.b
		} else {
			r = unionRect(r, l.b)
		}
	}
	return r
}

// rowHit：第 y 行有这一层的框（按外接范围）。
func (l *areaLayer) rowHit(y int) bool { return y >= l.b[1] && y < l.b[3] }

// weights 把第 y 行这一层的权重写进 out（下标是 x）：返回写了的范围 [lo, hi)（范围外的 out 不动；范围里不在框里的是 0）。ar 已经算好
// 这一行在这个范围里的位置。这一行没有框时 lo ≥ hi。
func (l *areaLayer) weights(ar *areaRow, y int, out []int32) (lo, hi int) {
	lo, hi = math.MaxInt, math.MinInt
	for i := range l.boxes {
		if b := l.boxes[i].b; y >= b[1] && y < b[3] {
			lo, hi = min(lo, b[0]), max(hi, b[2])
		}
	}
	if lo >= hi {
		return 0, 0
	}
	clear(out[lo:hi])
	for i := range l.boxes {
		ab := &l.boxes[i]
		if b := ab.b; y >= b[1] && y < b[3] {
			for x := b[0]; x < b[2]; x++ {
				if w := ab.weight(ar.px[x], ar.py[x]); w > out[x] {
					out[x] = w
				}
			}
		}
	}
	return lo, hi
}

// levelLayers 把文字增强、去噪点、锐化的框按框里的档（和整页的 page 取大的）分层，从小到大；档不比整页的大的框不要（框里和整页一样）。
// rampMM10 是过渡的宽（十分之一毫米）。
func levelLayers(page *string, list []AreaLevel, m *areaMap, rampMM10 int64) []*areaLayer {
	pr := 0
	if page != nil {
		pr = Level(*page).Rank()
	}
	var by [4]*areaLayer
	for _, a := range list {
		r := Level(a.Level).Rank()
		if r <= pr {
			continue
		}
		ab, ok := m.box(a.Box(), rampMM10)
		if !ok {
			continue
		}
		if by[r] == nil {
			by[r] = &areaLayer{level: string(levelsByRank[r])}
		}
		by[r].add(ab)
	}
	var out []*areaLayer
	for _, l := range by {
		if l != nil {
			out = append(out, l)
		}
	}
	return out
}

// mix 是 a、b 按 b 的权重 w（0～256）混合（四舍五入）。
func mix(a, b, w int32) int32 { return (a*(256-w) + b*w + 128) >> 8 }

// ---- 亮度对比度 ----

// adjustAreas 是有框时的亮度对比度（文件开头）：整页按 page（可为 nil）查表，框里按 areas.adjust 的先后一个个混：每个框的表是整页的
// 和框的相加（限制在 −100～100），从这一步的输入查，按权重混进去（后面的盖住前面的）。r 已经可以就地改。
func adjustAreas(r *raster.Raster, page *Adjust, list []AreaAdjust, m *areaMap) {
	var pb, pc int
	var plut *[256]byte
	if page != nil {
		pb, pc = page.Brightness, page.Contrast
		plut = adjustLUT(pb, pc)
	}
	clamp := func(v int) int { return max(-MaxAdjust, min(MaxAdjust, v)) }
	var layers []*areaLayer
	for _, a := range list {
		if ab, ok := m.box(a.Box(), areaRampMM10); ok {
			l := &areaLayer{lut: adjustLUT(clamp(pb+a.Brightness), clamp(pc+a.Contrast))}
			l.add(ab)
			layers = append(layers, l)
		}
	}
	if len(layers) == 0 {
		if plut != nil {
			applyLUT(r, plut)
		}
		return
	}
	roi, ch := layersBound(layers), r.Ch
	parallel.For(r.H, parallel.MinRows, func(y0, y1 int) {
		ar, wt := m.row(), make([]int32, r.W)
		in := make([]byte, (roi[2]-roi[0])*ch) // 这一行框里那段的输入
		for y := y0; y < y1; y++ {
			row := r.Pix[y*r.W*ch : (y+1)*r.W*ch]
			hit := y >= roi[1] && y < roi[3] && slices.ContainsFunc(layers, func(l *areaLayer) bool { return l.rowHit(y) })
			if hit {
				copy(in, row[roi[0]*ch:roi[2]*ch])
			}
			if plut != nil {
				for i, v := range row {
					row[i] = plut[v]
				}
			}
			if !hit {
				continue
			}
			ar.at(y, roi[0], roi[2])
			for _, l := range layers {
				lo, hi := l.weights(ar, y, wt)
				for x := lo; x < hi; x++ {
					w := wt[x]
					if w == 0 {
						continue
					}
					for k := x * ch; k < (x+1)*ch; k++ {
						row[k] = byte(mix(int32(row[k]), int32(l.lut[in[k-roi[0]*ch]]), w))
					}
				}
			}
		}
	})
}

// ---- 锐化 ----

// sharpenAreas 是有框时的锐化（文件开头）：整页按 page（可为 nil：不锐化）锐化；框里每一档（从小到大）在框的外接范围（加上模糊的
// 半径）裁出来的输入上锐化一份，按权重混进结果。返回结果（同 [sharpen]：owned 为 false 时不改 r）。
func sharpenAreas(r *raster.Raster, owned bool, page *string, list []AreaLevel, sg *stage) *raster.Raster {
	dpi, scale, m := sg.info.DPI, sg.scale, sg.areas
	layers := levelLayers(page, list, m, areaRampMM10)
	if len(layers) == 0 {
		if page != nil {
			return sharpen(r, owned, *page, dpi, scale)
		}
		return r
	}
	roi := layersBound(layers)
	rad := 0
	for _, l := range layers {
		if s16 := sharpenSigma16(sharpenLevels[l.level], dpi, scale); s16 >= sharpenMinSigma16 {
			rad = max(rad, len(sharpenKernel(s16))/2)
		}
	}
	c := [4]int{max(0, roi[0]-rad-2), max(0, roi[1]-rad-2), min(r.W, roi[2]+rad+2), min(r.H, roi[3]+rad+2)}
	in := cut(r, c[0], c[1], c[2], c[3]) // 整页锐化可能就地改 r，先留一份框里的输入
	if in == r {
		in = r.Clone()
	}
	out := r
	if page != nil {
		out = sharpen(r, owned, *page, dpi, scale)
	}
	if out == r && !owned {
		out = r.Clone()
	}
	ch := r.Ch
	for _, l := range layers {
		s := sharpen(in, false, l.level, dpi, scale)
		if s == in {
			continue // 图太小、σ 太小：这一档不锐化
		}
		parallel.For(l.b[3]-l.b[1], parallel.MinRows, func(a0, a1 int) {
			ar, wt := m.row(), make([]int32, r.W)
			for y := l.b[1] + a0; y < l.b[1]+a1; y++ {
				ar.at(y, l.b[0], l.b[2])
				lo, hi := l.weights(ar, y, wt)
				orow, srow := out.Pix[y*r.W*ch:(y+1)*r.W*ch], s.Pix[(y-c[1])*s.W*ch:(y-c[1]+1)*s.W*ch]
				for x := lo; x < hi; x++ {
					if w := wt[x]; w > 0 {
						for k := 0; k < ch; k++ {
							o := x*ch + k
							orow[o] = byte(mix(int32(orow[o]), int32(srow[(x-c[0])*ch+k]), w))
						}
					}
				}
			}
		})
	}
	return out
}

// ---- 去噪点 ----

// despeckleAreas 是框里的去噪点（文件开头）：整页那一档（page，可为 nil）已经去过；框里的档（和整页的取大的）从小到大，每一档在
// 框的外接范围（加上判断孤立、成串、斑要看的余量，按纸色格子对齐）裁出来的一块上按这一档再去一遍，只去要改的像素（点和外面一圈、
// 斑和它带上的一圈）整个落在这一档及更大的档的框里的。bg 是整张的纸色（[estimatePaper]）。
func (e *Env) despeckleAreas(r *raster.Raster, bg *background, page *string, list []AreaLevel, sg *stage) {
	mm, photos, m := sg.mm, sg.photos, sg.areas
	layers := levelLayers(page, list, m, 0)
	for i, l := range layers {
		var boxes []areaBox // 这一档及更大的档的框
		for _, ll := range layers[i:] {
			boxes = append(boxes, ll.boxes...)
		}
		roi := layersBound(layers[i:])
		maxSize := despeckleMM[l.level] * mm
		limit := int(math.Floor(maxSize + 1))
		stain := int(math.Floor(maxSize*stainK + 1))
		margin := max(chainK*limit, isolateK*limit, int(math.Ceil(isolateMinMM*mm)), stainGapK*stain,
			int(math.Ceil(stainGapMM*mm))) + 2*max(2*limit+4, stain) + 2*bg.cell
		cell := bg.cell
		x0, y0 := max(0, roi[0]-margin)/cell*cell, max(0, roi[1]-margin)/cell*cell
		x1, y1 := min(r.W, (roi[2]+margin+cell-1)/cell*cell), min(r.H, (roi[3]+margin+cell-1)/cell*cell)
		sub := cut(r, x0, y0, x1, y1)
		if sub == r {
			sub = r.Clone()
		}
		sbg := bg.sub(x0/cell, y0/cell, (x1+cell-1)/cell, (y1+cell-1)/cell)
		// in：裁出来的这一块上哪些像素在框里。
		in := make([]bool, sub.W*sub.H)
		parallel.For(roi[3]-roi[1], parallel.MinRows, func(a0, a1 int) {
			ar := m.row()
			for y := roi[1] + a0; y < roi[1]+a1; y++ {
				ar.at(y, roi[0], roi[2])
				for k := range boxes {
					ab := &boxes[k]
					if y < ab.b[1] || y >= ab.b[3] {
						continue
					}
					row := in[(y-y0)*sub.W : (y-y0+1)*sub.W]
					for x := ab.b[0]; x < ab.b[2]; x++ {
						if !row[x-x0] && ab.weight(ar.px[x], ar.py[x]) > 0 {
							row[x-x0] = true
						}
					}
				}
			}
		})
		// allow：[ax0, ax1]×[ay0, ay1]（裁出来的这一块的坐标，含两头）里的像素都在框里（图外的不算，这一块外面、图里面的算不在）。
		allow := func(ax0, ay0, ax1, ay1 int) bool {
			ax0, ay0, ax1, ay1 = max(ax0, -x0), max(ay0, -y0), min(ax1, r.W-1-x0), min(ay1, r.H-1-y0)
			if ax0 < 0 || ay0 < 0 || ax1 >= sub.W || ay1 >= sub.H {
				return false
			}
			for y := ay0; y <= ay1; y++ {
				if slices.Contains(in[y*sub.W+ax0:y*sub.W+ax1+1], false) {
					return false
				}
			}
			return true
		}
		if why := despeckleIn(sub, sbg, maxSize, mm, photos.shifted(-x0, -y0), allow); why != "" && e.log != nil {
			e.log.Info("去噪点（框选）："+why, "w", sub.W, "h", sub.H)
		}
		for y := y0; y < y1; y++ {
			copy(r.Pix[(y*r.W+x0)*r.Ch:(y*r.W+x1)*r.Ch], sub.Pix[(y-y0)*sub.W*sub.Ch:])
		}
	}
}

// sub 是格子 [i0, i1)×[j0, j1) 那一块的纸色（从第 i0、j0 个格子的左上角裁出来的图用：格子的下标、插值都对得上，裁出来的边上
// 半格以内按边上的格子外推，和整张的不一样）。
func (b *background) sub(i0, j0, i1, j1 int) *background {
	i1, j1 = min(i1, b.gx), min(j1, b.gy)
	gx, gy, nc := i1-i0, j1-j0, b.nc
	v := make([]int32, gx*gy*nc)
	for j := 0; j < gy; j++ {
		copy(v[j*gx*nc:(j+1)*gx*nc], b.v[((j0+j)*b.gx+i0)*nc:])
	}
	return &background{cell: b.cell, gx: gx, gy: gy, nc: nc, v: v}
}

// shifted 是框都挪了 (dx, dy) 的照片框（z 为 nil 时是 nil）。
func (z *photoZones) shifted(dx, dy int) *photoZones {
	if z == nil {
		return nil
	}
	out := &photoZones{ramp: z.ramp, boxes: make([][4]int, len(z.boxes))}
	for i, b := range z.boxes {
		out.boxes[i] = [4]int{b[0] + dx, b[1] + dy, b[2] + dx, b[3] + dy}
	}
	return out
}

// ---- 内存估算 ----

// areaPixels 是这几个框（原图坐标）换到旋转、纠斜、展平之后的全尺寸图上的外接范围的并，各边加 margin 像素、截到图内的像素数
// （内存估算用：框选裁出来的一块不大于它）。没有框时是 0。
func (st Settings) areaPixels(list []raster.Box, info imagehdr.Info, margin int) int64 {
	gw, gh := GeometrySize(info.Width, info.Height, st.Rotate)
	var r [4]int
	n := 0
	for _, b := range list {
		x0, y0, x1, y1, ok := st.boxGeometry(b, info.Width, info.Height)
		if !ok {
			continue
		}
		bb := [4]int{x0, y0, x1, y1}
		if n == 0 {
			r = bb
		} else {
			r = unionRect(r, bb)
		}
		n++
	}
	if n == 0 {
		return 0
	}
	if d := st.Dewarp; d != nil {
		mx := 0
		for _, v := range d.DY {
			mx = max(mx, v, -v)
		}
		margin += 2 * ((mx*gh + 9999) / 10000)
	}
	w := int64(min(gw, r[2]+margin) - max(0, r[0]-margin))
	h := int64(min(gh, r[3]+margin) - max(0, r[1]-margin))
	return w * h
}

// areaBuffers 是局部处理另要的内存（字节，全尺寸；[Source.GenerateMemory]）：去噪点裁出来的一块（像素、每像素 4 字节的块号、1 字节的
// 掩码），锐化裁出来的输入和一档的结果（各一份像素，彩色另有一份亮度）。ch 是处理时的通道数。
func (st Settings) areaBuffers(info imagehdr.Info, ch int) int64 {
	a := st.Areas
	if a == nil {
		return 0
	}
	mm := PxPerMM(info.DPI, 1)
	boxes := func(list []AreaLevel) ([]raster.Box, string) {
		var out []raster.Box
		top := ""
		for _, b := range list {
			out = append(out, b.Box())
			if Level(b.Level).Rank() > Level(top).Rank() {
				top = b.Level
			}
		}
		return out, top
	}
	var n int64
	if list, top := boxes(a.Despeckle); len(list) > 0 {
		maxSize := despeckleMM[top] * mm
		limit, stain := int(maxSize+1), int(maxSize*stainK+1)
		margin := max(chainK*limit, stainGapK*stain, int(math.Ceil(stainGapMM*mm))) + 2*max(2*limit+4, stain) +
			4*int(math.Round(bgCellMM*mm)) + 8
		n += st.areaPixels(list, info, margin) * int64(ch+5)
	}
	if list, top := boxes(a.Sharpen); len(list) > 0 && !isBilevelSource(info) {
		rad := 1
		if s16 := sharpenSigma16(sharpenLevels[top], info.DPI, 1); s16 >= sharpenMinSigma16 {
			rad = len(sharpenKernel(s16)) / 2
		}
		n += st.areaPixels(list, info, rad+4) * int64(2*ch+1)
	}
	return n
}
