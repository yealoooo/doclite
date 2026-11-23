package imageedit

// 章框（requirements 5.12、5.14，M19-3；docs/design-models-ocr.md 5.3）：settings.seals 记着印章在哪，印章增强、文字增强按它
// 分哪里是印章（只靠颜色分不开印章和红头、红笔字）。
//
// 框由调用方给的印章检测器（[SealDetector]，在 [Env] 里）找：合成操作列表时（imaging/imageops）有印章增强或文字增强、参数里还没有
// seals 时，在预览的缩小图按这一页的旋转转正（没纠斜）之后的图上找（[Detector.DetectSeals]），框换回原图转正后的全尺寸坐标、
// 按分数取前 MaxSeals 个，记进参数。所以改角度、裁剪、撤销都不用重测，重新生成也不再找。没给检测器时不找、不写 seals（照 M18）。
//
// 生成时（[Env.Render]）框从原图坐标换到印章增强这一步的图上（[Settings.sealZonesAt]）：旋转精确换；纠斜取转过的矩形的外接框
// （按引擎自己的纠斜：绕画布中心、画布尺寸不变，定点数；插值往外带半个像素，四边多 1 像素）；弯曲矫正按网格里最大的上下位移上下
// 各加高（多 1 像素）；再按比例换到
// 这张图上（同裁剪框、擦除框：左上取下整、右下取上整），减去裁掉的偏移，超出图的部分不要。有 seals 时，印章特有的处理都只在框里：
//   - 印章增强只加深框里的（[sealEnhance]，纸色、色度起点仍在整张上估，所以框里的结果和按颜色时一样）；
//   - 背景白化"开了印章增强时淡章不拉白"只在框里（[whitenRaster]）；
//   - 文字增强只有框里的印章色不加深（连同挨着它们 textCoreMM 的一圈），框外的红、紫笔画当普通的字加深（[Env.textEnhance]）。
// seals 是空的（`[]`）时哪里都不是框。没有 seals 时走原来的路，结果逐字节不变。全是整数（纠斜的三角函数换成定点数），同一组参数
// 在哪台电脑上结果都一样。

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/imagehdr"
)

// SealBox 是一个章框（settings.seals 的一项）：原图按文件里的方向转正后的全尺寸整数像素，W、H > 0。
type SealBox struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// MaxSeals 是章框的个数上限（edit_ops ≤ 4 KiB）。
const MaxSeals = 20

// SealDetector 找印章（M19-3）：调用方建 [Env] 时给（服务端用版面模型，客户端带会话调服务端的检测接口；可为 nil：不找，照 M18
// 按颜色）。它是单独的接口，不放进 [Models]（那是本机的模型）。实现可以并发调用。
type SealDetector interface {
	// DetectSeals 在 img 上找印章。img 是预览的缩小图（长边不超过 PreviewLongEdge）按这一页的 settings.rotate 转过、没纠斜的图，
	// 是共用的，不能改。返回 img 像素坐标的框和分数（顺序不限）；测不了（模型用不了、连不上服务端……）时 ok 为 false，reason 是
	// 给人看的原因（中文、不带路径）。没有章时 ok 为 true、没有框。
	DetectSeals(img *Raster) (seals []FoundSeal, ok bool, reason string)
}

// FoundSeal 是 [SealDetector] 找到的一个印章：框（img 的像素，可以带小数）和分数（越大越像，只用来取前 MaxSeals 个）。
type FoundSeal struct {
	X, Y, W, H float64
	Score      float64
}

// SealResult 是 [Detector.DetectSeals] 的结果。
type SealResult struct {
	// Status 是 SealsNoDetector、SealsUnavailable 或 SealsDetected。
	Status string
	// Boxes：SealsDetected 时找到的框（原图转正后的全尺寸坐标，分数高的在前，最多 MaxSeals 个）；没有章时是空的（不是 nil），
	// 可以直接当 settings.seals。
	Boxes []SealBox
	// Reason：SealsUnavailable 时给人看的原因。
	Reason string
}

// SealResult.Status 的取值。
const (
	SealsNoDetector  = "no_detector" // [Env] 没给印章检测器：不写 seals，照 M18 按颜色
	SealsUnavailable = "unavailable" // 检测器测不了这张图
	SealsDetected    = "detected"    // 测了（可能没有章）
)

// validSeals 校验 settings.seals：最多 MaxSeals 个，x、y 不是负数，宽高大于 0（超出图的生成时不算，这里不查）。
func validSeals(seals []SealBox) error {
	if len(seals) > MaxSeals {
		return invalid("章框最多 %d 个，现在是 %d 个", MaxSeals, len(seals))
	}
	for _, b := range seals {
		if b.W <= 0 || b.H <= 0 || b.X < 0 || b.Y < 0 {
			return invalid("章框不对（x、y 不能是负数，宽高要大于 0）")
		}
	}
	return nil
}

// sameSeals：两组章框一样（nil 和空的不一样；不看先后）。
func sameSeals(a, b []SealBox) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	key := func(s []SealBox) []SealBox {
		out := slices.Clone(s)
		slices.SortFunc(out, func(p, q SealBox) int {
			return cmp.Or(cmp.Compare(p.X, q.X), cmp.Compare(p.Y, q.Y), cmp.Compare(p.W, q.W), cmp.Compare(p.H, q.H))
		})
		return out
	}
	return slices.Equal(key(a), key(b))
}

// ---- 生成：章框换到印章增强这一步的图上 ----

// sealZones 是章框在某一步的图上的位置：图的 h 行按框的上下边分成几段，同一段里各行落在框里的区间一样；spans[i] 是从第 ys[i] 行
// 到下一段之前各行的区间 [x0, x1)（按 x 排、不重叠，ys 升序、ys[0] = 0）。不按行存（M19-5 审查：极高的图上每行一个切片、相同的
// 20 个框每行 append 20 次，比图本身还大）：段数最多 2·MaxSeals + 1。nil 表示参数里没有 seals（按颜色、整张都算）。
type sealZones struct {
	h     int
	ys    []int
	spans [][][2]int
}

// row 是第 y 行落在框里的区间（y 在图外时为空）。
func (z *sealZones) row(y int) [][2]int {
	if y < 0 || y >= z.h || len(z.ys) == 0 {
		return nil
	}
	i, found := slices.BinarySearch(z.ys, y)
	if !found {
		i--
	}
	return z.spans[i]
}

// sealZonesAt 把 st.Seals 换到印章增强这一步的图上（算法见文件开头）。w×h 是 [Env.Render] 里旋转、纠斜、弯曲矫正之后、擦除和
// 裁剪之前的图的尺寸（全尺寸，或预览的缩小图），info 是原图的文件头（宽高是转正后的全尺寸）。st.Seals 为 nil 时返回 nil。
func (st Settings) sealZonesAt(info imagehdr.Info, w, h int) *sealZones {
	if st.Seals == nil {
		return nil
	}
	gw, gh := GeometrySize(info.Width, info.Height, st.Rotate)
	ox, oy, zw, zh := 0, 0, w, h // 裁掉之后的图在 w×h 上的位置
	if c := st.Crop; c != nil && c.Mode == CropCut {
		x0, y0, x1, y1 := scaleRect(c, w, h, gw, gh)
		ox, oy, zw, zh = x0, y0, x1-x0, y1-y0
	}
	var boxes [][4]int // 换过去的框 [x0, y0, x1, y1)
	cuts := []int{0, zh}
	for _, b := range st.Seals {
		fx0, fy0, fx1, fy1, ok := st.sealGeometry(b, info.Width, info.Height)
		if !ok {
			continue
		}
		x0, y0, x1, y1 := scaleBox(fx0, fy0, fx1-fx0, fy1-fy0, w, h, gw, gh)
		x0, y0, x1, y1 = max(x0-ox, 0), max(y0-oy, 0), min(x1-ox, zw), min(y1-oy, zh)
		if x0 >= x1 || y0 >= y1 {
			continue
		}
		boxes = append(boxes, [4]int{x0, y0, x1, y1})
		cuts = append(cuts, y0, y1)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	z := &sealZones{h: zh}
	for i := 0; i+1 < len(cuts); i++ {
		y := cuts[i]
		var s [][2]int
		for _, b := range boxes {
			if b[1] <= y && y < b[3] {
				s = append(s, [2]int{b[0], b[2]})
			}
		}
		z.ys = append(z.ys, y)
		z.spans = append(z.spans, mergeSpans(s))
	}
	return z
}

// sealGeometry 是章框 b（w×h 的原图转正后的全尺寸坐标）在旋转、纠斜、弯曲矫正之后的全尺寸图上的范围 [x0, x1)×[y0, y1)：旋转
// 精确换；纠斜取绕画布中心转过的矩形的外接框（同 [deskew] 的定点数），四边多 1 像素；弯曲矫正上下各加高网格里最大的位移再多
// 1 像素；超出图的部分不要。整个在图外时 ok 为 false。
func (st Settings) sealGeometry(b SealBox, w, h int) (x0, y0, x1, y1 int, ok bool) {
	x0, y0, x1, y1 = max(b.X, 0), max(b.Y, 0), min(b.X+b.W, w), min(b.Y+b.H, h)
	if x0 >= x1 || y0 >= y1 {
		return 0, 0, 0, 0, false
	}
	switch st.Rotate { // 同 [rotate]：90° 时原图的 (x, y) 到 (h − y, x)
	case 90:
		x0, y0, x1, y1 = h-y1, x0, h-y0, x1
	case 180:
		x0, y0, x1, y1 = w-x1, h-y1, w-x0, h-y0
	case 270:
		x0, y0, x1, y1 = y0, w-x1, y1, w-x0
	}
	gw, gh := GeometrySize(w, h, st.Rotate)
	if a := deskewAngle(st.Deskew); a != 0 {
		// [deskew] 取原图 R⁻¹·(目标 − 中心) 处的值，所以原图上的点 p 到 中心 + R·(p − 中心)，R = [[cos, −sin], [sin, cos]]。
		// 坐标用 2 倍的整数（相对画布中心），三角函数是 2^deskewFrac 的定点数。
		rad := a * math.Pi / 180
		c := int64(math.Round(math.Cos(rad) * (1 << deskewFrac)))
		s := int64(math.Round(math.Sin(rad) * (1 << deskewFrac)))
		lx, ly, hx, hy := int64(math.MaxInt64), int64(math.MaxInt64), int64(math.MinInt64), int64(math.MinInt64)
		for _, p := range [4][2]int{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} {
			dx, dy := int64(2*p[0]-gw), int64(2*p[1]-gh)
			X, Y := c*dx-s*dy, s*dx+c*dy
			lx, ly, hx, hy = min(lx, X), min(ly, Y), max(hx, X), max(hy, Y)
		}
		den := int64(2) << deskewFrac
		x0 = int(floorDiv(lx+int64(gw)<<deskewFrac, den)) - 1 // 双线性插值往外带半个像素：四边各多 1 像素
		y0 = int(floorDiv(ly+int64(gh)<<deskewFrac, den)) - 1
		x1 = int(ceilDiv(hx+int64(gw)<<deskewFrac, den)) + 1
		y1 = int(ceilDiv(hy+int64(gh)<<deskewFrac, den)) + 1
	}
	if d := st.Dewarp; d != nil {
		m := 0
		for _, v := range d.DY {
			m = max(m, v, -v)
		}
		pad := (m*gh+9999)/10000 + 1
		y0, y1 = y0-pad, y1+pad
	}
	x0, y0, x1, y1 = max(x0, 0), max(y0, 0), min(x1, gw), min(y1, gh)
	return x0, y0, x1, y1, x0 < x1 && y0 < y1
}

// empty：没有一个像素在框里（z 为 nil 时是整张，不算空）。
func (z *sealZones) empty() bool {
	if z == nil {
		return false
	}
	for _, s := range z.spans {
		if len(s) > 0 {
			return false
		}
	}
	return true
}

// cursor 是第 y 行的 [spanCursor]；z 为 nil（参数里没有 seals）时整行都算。
func (z *sealZones) cursor(y int) spanCursor {
	if z == nil {
		return spanCursor{all: true}
	}
	return spanCursor{sp: z.row(y)}
}

// spanCursor 依次（x 不减小）回答 x 在不在一行的区间里；all 时都在。
type spanCursor struct {
	sp  [][2]int
	k   int
	all bool
}

func (c *spanCursor) in(x int) bool {
	if c.all {
		return true
	}
	for c.k < len(c.sp) && c.sp[c.k][1] <= x {
		c.k++
	}
	return c.k < len(c.sp) && c.sp[c.k][0] <= x
}

// mergeSpans 把一行的区间 [x0, x1) 按 x 排、重叠和相接的合并（就地，返回结果）。
func mergeSpans(s [][2]int) [][2]int {
	if len(s) < 2 {
		return s
	}
	slices.SortFunc(s, func(p, q [2]int) int { return cmp.Compare(p[0], q[0]) })
	out := s[:1]
	for _, sp := range s[1:] {
		if last := &out[len(out)-1]; sp[0] <= last[1] {
			last[1] = max(last[1], sp[1])
		} else {
			out = append(out, sp)
		}
	}
	return out
}

// ---- 合成：在预览的缩小图上找印章 ----

// DetectSeals 在缩小图按 deg 转过、没纠斜的图上用 [Env] 的印章检测器找印章，框换回原图转正后的全尺寸坐标（[sealsToOriginal]）。
// 没给检测器时是 SealsNoDetector，测不了时是 SealsUnavailable（带原因）。
func (d *previewDetector) DetectSeals(deg int) SealResult {
	sd := d.p.env.seals
	if sd == nil {
		return SealResult{Status: SealsNoDetector}
	}
	img, _ := d.geometry(deg, 0, nil, false)
	found, ok, reason := sd.DetectSeals(img)
	if !ok {
		if reason == "" {
			reason = "印章检测没有给出结果"
		}
		return SealResult{Status: SealsUnavailable, Reason: reason}
	}
	return SealResult{Status: SealsDetected, Boxes: sealsToOriginal(found, deg, d.p.Img.W, d.p.Img.H, d.p.Info.Width, d.p.Info.Height)}
}

// ---- 检测接口：只找印章（M19-4） ----

// ScoredSeal 是 [Preview.DetectSeals] 找到的一个印章：框（原图按文件里的方向转正后的全尺寸整数像素，同 settings.seals 的坐标系）
// 和检测器给的分数。
type ScoredSeal struct {
	SealBox
	Score float64
}

// SealDetection 是 [Preview.DetectSeals] 的结果。
type SealDetection struct {
	// Status 同 [SealResult.Status]：SealsNoDetector、SealsUnavailable 或 SealsDetected。
	Status string
	// Seals：SealsDetected 时找到的章，分数高的在前，最多 MaxSeals 个；没有章时是空的（不是 nil）。
	Seals []ScoredSeal
	// Reason：SealsUnavailable 时给人看的原因。
	Reason string
}

// DetectSeals 用 [Env] 的印章检测器在这张预览图上找印章（服务端的检测接口用，M19-4）：图只按文件里的方向转正（不再按参数转），
// 框换回原图转正后的全尺寸坐标、带分数（换算、取前 MaxSeals 个同合成时的 [Detector.DetectSeals]）。没给检测器时是
// SealsNoDetector，测不了时是 SealsUnavailable（带原因）。
func (p *Preview) DetectSeals() SealDetection {
	sd := p.env.seals
	if sd == nil {
		return SealDetection{Status: SealsNoDetector}
	}
	found, ok, reason := sd.DetectSeals(p.Img)
	if !ok {
		if reason == "" {
			reason = "印章检测没有给出结果"
		}
		return SealDetection{Status: SealsUnavailable, Reason: reason}
	}
	return SealDetection{Status: SealsDetected, Seals: scoredSealsToOriginal(found, 0, p.Img.W, p.Img.H, p.Info.Width, p.Info.Height)}
}

// sealsToOriginal 是 [scoredSealsToOriginal] 去掉分数（结果不是 nil，没有章时是空的）。
func sealsToOriginal(found []FoundSeal, deg, pw, ph, w, h int) []SealBox {
	scored := scoredSealsToOriginal(found, deg, pw, ph, w, h)
	out := make([]SealBox, len(scored))
	for i, s := range scored {
		out[i] = s.SealBox
	}
	return out
}

// scoredSealsToOriginal 把在 pw×ph 的缩小图按 deg 转过之后的图上找到的框换回 w×h（原图转正后的全尺寸）：先转回去（旋转的逆），
// 再按两个方向各自的比例放大，左上取下整、右下取上整，超出图的部分不要；宽高不是正数、不是有限数的不要。按分数从高到低（一样的按
// 原来的先后）取前 MaxSeals 个，带着分数。结果不是 nil（没有章时是空的）。
func scoredSealsToOriginal(found []FoundSeal, deg, pw, ph, w, h int) []ScoredSeal {
	finite := func(v ...float64) bool {
		for _, f := range v {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return false
			}
		}
		return true
	}
	rw, rh := GeometrySize(pw, ph, deg)
	fx, fy := float64(w)/float64(pw), float64(h)/float64(ph)
	list := make([]ScoredSeal, 0, len(found))
	for _, f := range found {
		if !finite(f.X, f.Y, f.W, f.H, f.Score) || !(f.W > 0 && f.H > 0) {
			continue
		}
		x0, y0 := max(f.X, 0), max(f.Y, 0)
		x1, y1 := min(f.X+f.W, float64(rw)), min(f.Y+f.H, float64(rh))
		switch deg { // 转回去：[sealGeometry] 的逆
		case 90:
			x0, y0, x1, y1 = y0, float64(ph)-x1, y1, float64(ph)-x0
		case 180:
			x0, y0, x1, y1 = float64(pw)-x1, float64(ph)-y1, float64(pw)-x0, float64(ph)-y0
		case 270:
			x0, y0, x1, y1 = float64(pw)-y1, x0, float64(pw)-y0, x1
		}
		bx0, by0 := max(0, int(math.Floor(x0*fx))), max(0, int(math.Floor(y0*fy)))
		bx1, by1 := min(w, int(math.Ceil(x1*fx))), min(h, int(math.Ceil(y1*fy)))
		if bx0 >= bx1 || by0 >= by1 {
			continue
		}
		list = append(list, ScoredSeal{SealBox{X: bx0, Y: by0, W: bx1 - bx0, H: by1 - by0}, f.Score})
	}
	slices.SortStableFunc(list, func(a, b ScoredSeal) int { return cmp.Compare(b.Score, a.Score) })
	return list[:min(len(list), MaxSeals)]
}
