package imageedit

import (
	"cmp"
	"math"
	"slices"
)

// TextBox 是文字检测模型找到的一块字（一般是一行；M18-2）：一个旋转矩形，四个角按左上、右上、右下、左下排，坐标是检测
// 的那张图上的像素；Score 是框里的平均概率（0～1）。
type TextBox struct {
	Pts   [4][2]float64
	Score float64
}

// Scale 把框换到另一个分辨率：x 乘 sx、y 乘 sy（比如缩小图上的框换到全尺寸：sx = 全宽 ÷ 缩小图的宽）。
func (b TextBox) Scale(sx, sy float64) TextBox {
	for i := range b.Pts {
		b.Pts[i][0] *= sx
		b.Pts[i][1] *= sy
	}
	return b
}

// Bounds 是框的外接矩形 [x0, x1]×[y0, y1]。
func (b TextBox) Bounds() (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range b.Pts {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return x0, y0, x1, y1
}

// sides 是框的长边、短边的长度，和长边的方向（度，(−90, 90]，y 向下：正数是往右下斜）。
func (b TextBox) sides() (long, short, deg float64) {
	ax, ay := b.Pts[1][0]-b.Pts[0][0], b.Pts[1][1]-b.Pts[0][1]
	bx, by := b.Pts[2][0]-b.Pts[1][0], b.Pts[2][1]-b.Pts[1][1]
	la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
	dx, dy := ax, ay
	if lb > la {
		la, lb, dx, dy = lb, la, bx, by
	}
	deg = math.Atan2(dy, dx) * 180 / math.Pi
	if deg <= -90 {
		deg += 180
	} else if deg > 90 {
		deg -= 180
	}
	return la, lb, deg
}

// 文字检测模型辅助的检测（M18-2）：模型给的文字框（[Models.TextBoxes]）在缩小图上测，各项这样用——
//
//   - 自动纠斜（[textSkew]、[chooseSkew]）：文字行（长边 ≥ 3 倍短边的框）长边的方向按长度的平方加权取中位数（长的行方向准）；
//     竖排的列换算成同样的倾斜。文字行不到 3 行时（以表格为主、字少），短框（几个字、数字；分数 ≥ 0.7）和右边最近的、差不多
//     高的框连起来，连线的方向也算（权重是间距一半的平方）。和投影法（[detectSkew]）互相印证，见 [chooseSkew]：文字行有把握
//     时可以盖过投影法，没把握而和投影法差得太多时两个都不信（M21-2），连线的结果只在投影法测不出时用（M18-2b）。
//   - 自动去黑边（[cropAroundText]）：框不能切进文字框。
//
// 去装订孔、去噪点、去底色比过、没接（docs/design-models-ocr.md 4.3）。模型在转过、没纠斜的图上跑一次；纠斜之后的图上的框由它绕画布中心转过去（[rotateBoxes]），弯曲矫正之后的图另跑一次。结果
// 只取决于输入的像素和几何参数，不取决于先测哪一项。
//
// 参数是在合成扫描件和一张真实扫描件（成绩单）上调的（M18-2）；连线的用法在 M18-5 的合成页（短横条页、框线表格页）上收紧过（M18-2b）；
// 纠斜的"两个都不信"（skewConflict）是在用户的真实扫描件（一卷档案 202 页）上定的（M21-2）。

const (
	// textLineAspect：长边至少是短边的这么多倍的框算文字行（方向可靠）。
	textLineAspect = 3.0
	// textPairLines：文字行少于这么多时才用短框的连线。
	textPairLines = 3
	// textPairMaxGap：短框找右边的邻居，中心最远隔开短边的这么多倍。
	textPairMaxGap = 20.0
	// textPairMinScore：分数（框里的平均概率）至少这么多的短框才参与连线（M18-2b）。真字的框约 0.73～0.94；字很少的页上
	// 模型在框线交叉处、噪点上误找的小块约 0.4～0.7。文字行不另设门槛（同后处理的 0.4）。
	textPairMinScore = 0.7
	// textAgreeOK、textAgreeStrong：和中位数相差在这个角度（度）以内的算一致（测得出、有把握各用一个）。
	textAgreeOK     = 1.0
	textAgreeStrong = 0.5
	// skewConsistent：模型和投影法相差在这个角度（度）以内算一致（用投影法的，它更细）。
	skewConsistent = 0.5
	// skewConflict：至少 textPairLines 行文字行（没把握）和投影法相差超过这个角度（度）时两个都不信，测不出（M21-2）。真实扫描件
	// 上测对的页两个最多差 0.9°（文字行没把握时）；投影法被图纸的路网、框线带偏的两页差 3.7°、4°。
	skewConflict = 2.0
	// cropTextDepth：去黑边的框切进一个文字框超过它短边的这个比例才往外推（文字框四周本来就比字大一圈，约短边的 0.3）。
	cropTextDepth = 0.5
)

// textSkewResult 是从文字框测的倾斜：Angle 是要纠正的角度（同 Settings.Deskew.Angle，按 0.1° 取整）；N 是用到的行和连线数；
// FromLines 表示只用到了文字行（没有连线）。OK（测得出）：至少 2 个，和中位数相差 ≤ 1° 的按权重过 6 成，角度在 ±15° 以内；
// Strong（有把握）：只用到文字行，至少 3 行，相差 ≤ 0.5° 的过 75%。用到连线的结果永远不算有把握（M18-2b）：连线只在文字行
// 不到 3 行时才用，三四条连线彼此一致不足为凭——M18-5 在只有两三行短横条的合成页上，模型只找到几个分数 0.4～0.7 的小块，
// 它们的连线一致地斜 10° 以上。
type textSkewResult struct {
	Angle      float64
	N          int
	OK, Strong bool
	FromLines  bool
}

// textSkew 从文字框测倾斜（见上面的说明）。
func textSkew(boxes []TextBox) textSkewResult {
	type item struct{ deg, w float64 }
	type info struct{ cx, cy, short float64 }
	var items []item
	var short []info
	for _, b := range boxes {
		long, sh, deg := b.sides()
		if sh <= 0 {
			continue
		}
		if long >= textLineAspect*sh {
			// 竖排的列（接近 ±90°）换算成同样的倾斜。
			if deg > 45 {
				deg -= 90
			} else if deg < -45 {
				deg += 90
			}
			items = append(items, item{deg, long * long})
			continue
		}
		if b.Score < textPairMinScore {
			continue
		}
		var cx, cy float64
		for _, p := range b.Pts {
			cx, cy = cx+p[0]/4, cy+p[1]/4
		}
		short = append(short, info{cx, cy, sh})
	}
	nLines := len(items)
	if nLines < textPairLines {
		tan := math.Tan(skewRange * math.Pi / 180)
		for i, a := range short {
			best := -1
			for j, b := range short {
				dx, dy := b.cx-a.cx, b.cy-a.cy
				if j == i || dx <= 0 || math.Abs(dy) > dx*tan || max(a.short, b.short) > 2*min(a.short, b.short) ||
					dx > textPairMaxGap*max(a.short, b.short) {
					continue
				}
				if best < 0 || dx < short[best].cx-a.cx {
					best = j
				}
			}
			if best >= 0 {
				b := short[best]
				dx := b.cx - a.cx
				items = append(items, item{math.Atan2(b.cy-a.cy, dx) * 180 / math.Pi, dx * dx / 4})
			}
		}
	}
	if len(items) == 0 {
		return textSkewResult{}
	}
	// 按权重取中位数。
	slices.SortStableFunc(items, func(p, q item) int { return cmp.Compare(p.deg, q.deg) })
	var total, acc float64
	for _, it := range items {
		total += it.w
	}
	med := items[len(items)-1].deg
	for _, it := range items {
		if acc += it.w; acc >= total/2 {
			med = it.deg
			break
		}
	}
	share := func(tol float64) float64 {
		var in float64
		for _, it := range items {
			if math.Abs(it.deg-med) <= tol {
				in += it.w
			}
		}
		return in / total
	}
	res := textSkewResult{N: len(items), FromLines: len(items) == nLines}
	// 行往右下斜（y 向下时角度为正）要逆时针转回来：纠正的角度是它的相反数。
	res.Angle = math.Round(-med*10) / 10
	if res.Angle == 0 {
		res.Angle = 0 // 去掉 -0
	}
	res.OK = res.N >= 2 && share(textAgreeOK) >= 0.6 && math.Abs(res.Angle) <= skewRange
	res.Strong = res.OK && res.FromLines && res.N >= 3 && share(textAgreeStrong) >= 0.75
	return res
}

// chooseSkew 是自动纠斜在有文字框时的判定：投影法（[detectSkew] 的结果）和文字框（[textSkew]）——
//
//   - 文字框测不出 → 投影法的（和没有模型一样）；投影法测不出 → 文字框的（字少、字淡、以表格为主的页；文字行、连线的都用）；
//   - 两个相差 ≤ skewConsistent → 投影法的（一致，投影法 0.1° 一档、更细）；
//   - 相差得多 → 文字框有把握（Strong，只有至少 3 行文字行的结果会有）用它的；
//   - 没把握、只用到文字行、至少 textPairLines 行，而且相差超过 skewConflict → 测不出（M21-2）：真实扫描件里图纸、地图上
//     投影法被路网、框线带偏（转了 4°、6.3°），图上的几行字说接近 0° 但不够整齐、算不上有把握，两个都不信；
//   - 其余用投影法的（文字行只有两三行、行有点弯，差得不多时不如投影法）。
//
// 所以连线（用到连线的结果）只在投影法测不出时用，测得出时不盖过它、也不否决它（M18-2b）：M18-2 时三四条一致的连线也算有
// 把握，M18-5 在只有两三行短横条的合成页上发现，模型在框线、噪点上找到几个小块，连线把测对的投影法盖掉（歪 2° 测成 12°，
// 48 张错 8 张）。代价是框线为主、字很少的表格上投影法被框线和噪点带偏时不再由连线纠正（可能纠不全，但不会转错）。
//
// mixed 表示两个都测得出、但不一致（记日志用）。
func chooseSkew(angle float64, ok bool, ts textSkewResult) (a float64, aok, mixed bool) {
	switch {
	case !ts.OK:
		return angle, ok, false
	case !ok:
		return ts.Angle, true, false
	case math.Abs(angle-ts.Angle) <= skewConsistent:
		return angle, true, false
	case ts.Strong:
		return ts.Angle, true, true
	case ts.FromLines && ts.N >= textPairLines && math.Abs(angle-ts.Angle) > skewConflict:
		return 0, false, true
	}
	return angle, true, true
}

// rotateBoxes 把 w×h 的图上的框按纠斜的几何（绕画布中心顺时针转 angle 度，同 [deskew]）转过去。
func rotateBoxes(boxes []TextBox, angle float64, w, h int) []TextBox {
	if angle == 0 {
		return boxes
	}
	rad := angle * math.Pi / 180
	c, s := math.Cos(rad), math.Sin(rad)
	cx, cy := float64(w)/2, float64(h)/2
	out := make([]TextBox, len(boxes))
	for i, b := range boxes {
		for k, p := range b.Pts {
			x, y := p[0]-cx, p[1]-cy
			b.Pts[k] = [2]float64{c*x - s*y + cx, s*x + c*y + cy}
		}
		out[i] = b
	}
	return out
}

// cropAroundText 把去黑边的框 [x0, x1)×[y0, y1)（w×h 的图上）往外推，不切进文字框：一个文字框和框相交、有一部分在框外，
// 而且框的某条边切进它超过它短边的 cropTextDepth 时，这条边推到把它整个包进来（不超出图）。推过以后可能又碰到别的框，
// 再看一遍（最多三遍）。
func cropAroundText(x0, y0, x1, y1 int, boxes []TextBox, w, h int) (int, int, int, int) {
	for range 3 {
		px0, py0, px1, py1 := x0, y0, x1, y1
		for _, b := range boxes {
			bx0, by0, bx1, by1 := b.Bounds()
			if bx1 <= float64(x0) || bx0 >= float64(x1) || by1 <= float64(y0) || by0 >= float64(y1) {
				continue
			}
			_, sh, _ := b.sides()
			depth := cropTextDepth * sh
			if float64(x0)-bx0 > depth {
				x0 = max(0, int(math.Floor(bx0)))
			}
			if bx1-float64(x1) > depth {
				x1 = min(w, int(math.Ceil(bx1)))
			}
			if float64(y0)-by0 > depth {
				y0 = max(0, int(math.Floor(by0)))
			}
			if by1-float64(y1) > depth {
				y1 = min(h, int(math.Ceil(by1)))
			}
		}
		if x0 == px0 && y0 == py0 && x1 == px1 && y1 == py1 {
			break
		}
	}
	return x0, y0, x1, y1
}

// textCache 是文字检测模型找到的框（[previewDetector.textBoxes]）：base 是在转过 deg、没纠斜、没弯曲矫正的图上的（纠斜之后的
// 由它转过去），warped 是在弯曲矫正之后的图上另跑的（几何按 wdeg、wangle、wdw）。
type textCache struct {
	deg       int
	base      []TextBox
	baseOK    bool
	hasBase   bool
	wdeg      int
	wangle    float64
	wdw       *Dewarp
	warped    []TextBox
	warpedOK  bool
	hasWarped bool
}

// textBoxes 是缩小图按 deg、angle 转过、纠斜、按 dw 弯曲矫正之后的图上的文字框（坐标是那张图的像素）。Env 没给模型、模型不可用
// 时 ok 为 false。
func (d *previewDetector) textBoxes(deg int, angle float64, dw *Dewarp) ([]TextBox, bool) {
	m := d.p.env.models
	if m == nil {
		return nil, false
	}
	t := &d.text
	if dw != nil {
		if !t.hasWarped || t.wdeg != deg || t.wangle != angle || !t.wdw.Equal(dw) {
			r, _ := d.geometry(deg, angle, dw, false)
			t.warped, t.warpedOK = m.TextBoxes(r)
			t.wdeg, t.wangle, t.wdw, t.hasWarped = deg, angle, dw.clone(), true
		}
		return t.warped, t.warpedOK
	}
	if !t.hasBase || t.deg != deg {
		var r *Raster
		if d.img != nil && d.deg == deg && d.angle == 0 && d.dw == nil {
			r = d.img
		} else {
			r = rotate(d.p.Img, deg) // 不动几何缓存（它可能正留着纠斜之后的图）
		}
		t.base, t.baseOK = m.TextBoxes(r)
		t.deg, t.hasBase = deg, true
	}
	if !t.baseOK {
		return nil, false
	}
	w, h := d.p.Img.W, d.p.Img.H
	if deg == 90 || deg == 270 {
		w, h = h, w
	}
	return rotateBoxes(t.base, angle, w, h), true
}
