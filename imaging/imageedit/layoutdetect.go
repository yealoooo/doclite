package imageedit

// 版面检测（M19-3 找印章，M21-3 加了找照片）：调用方给的 [LayoutDetector]（服务端是版面模型，客户端带会话调服务端的检测接口）
// 在预览的缩小图上找印章、照片，框换回原图转正后的全尺寸坐标（settings.seals、settings.photos 的坐标系）。同一张图上要找的几样
// 一次找完：服务端只跑一次版面模型，客户端只发一个请求。

import (
	"cmp"
	"math"
	"slices"

	"doclite/imaging/imagehdr"
)

// Box 是一个框（settings.seals 的章框、settings.photos 的照片框，[SealBox]、[PhotoBox]）：原图按文件里的方向转正后的全尺寸整数
// 像素，W、H > 0。
type Box struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// FoundBox 是 [LayoutDetector] 找到的一个框（印章或照片）：框（给它的图的像素，可以带小数）和分数（越大越像，只用来取前几个）。
type FoundBox struct {
	X, Y, W, H float64
	Score      float64
}

// FindResult 是 [Detector.DetectLayout] 里一样东西（印章或照片）的结果。
type FindResult struct {
	// Status 是 FindNoDetector、FindUnavailable 或 FindDetected。
	Status string
	// Boxes：FindDetected 时找到的框（原图转正后的全尺寸坐标，分数高的在前，最多 MaxSeals 个；照片最多 MaxPhotos 个）；没有
	// 时是空的（不是 nil），可以直接当 settings.seals（settings.photos）。
	Boxes []Box
	// Reason：FindUnavailable 时给人看的原因。
	Reason string
}

// FindResult.Status 的取值。
const (
	FindNoDetector  = "no_detector" // [Env] 没给版面检测器：不写 seals、photos（印章增强照 M18 按颜色，背景白化、二值化照旧）
	FindUnavailable = "unavailable" // 检测器测不了这张图
	FindDetected    = "detected"    // 测了（可能没有）
)

// LayoutDetector 找版面上的印章、照片：调用方建 [Env] 时给（服务端用版面模型，客户端带会话调服务端的检测接口；可为 nil：不找，
// 印章增强照 M18 按颜色、背景白化、二值化照旧）。它是单独的接口，不放进 [Models]（那是本机的模型）。实现可以并发调用。
type LayoutDetector interface {
	// DetectLayout 在 img 上找 want 里的几样。img 是预览的缩小图（长边不超过 PreviewLongEdge）按这一页的 settings.rotate 转过、
	// 没纠斜的图（检测接口是只按文件里的方向转正的预览），是共用的，不能改。问了的每样各给一个结果：框是 img 的像素、带分数
	// （顺序不限）；测不了（模型用不了、连不上服务端……）时 OK 为 false，Reason 是给人看的原因（中文、不带路径）。没有时 OK 为
	// true、没有框。没问的是零值。
	DetectLayout(img *Raster, want LayoutWant) LayoutFound
}

// LayoutWant 是要找哪几样。
type LayoutWant struct {
	Seals  bool // 印章（印章增强、文字增强用）
	Photos bool // 照片（背景白化、去噪点用，M21-3；二值化在框里用误差扩散的点，M21-4）
}

// LayoutFound 是 [LayoutDetector.DetectLayout] 的结果。
type LayoutFound struct {
	Seals, Photos FoundSet
}

// FoundSet 是一样东西的检测结果（见 [LayoutDetector.DetectLayout]）。
type FoundSet struct {
	OK     bool
	Reason string
	Boxes  []FoundBox
}

// LayoutResult 是 [Detector.DetectLayout] 的结果：问了的每样各一个（没问的是零值，Status 为空）。
type LayoutResult struct {
	Seals  FindResult
	Photos FindResult
}

// DetectLayout 在缩小图按 deg 转过、没纠斜的图上用 [Env] 的版面检测器找 want 里的几样（一次找完），框换回原图转正后的全尺寸坐标
// （[boxesToOriginal]；印章留分数高的 MaxSeals 个，照片 MaxPhotos 个）。没给检测器时问了的都是 FindNoDetector，测不了的是
// FindUnavailable（带原因）。
func (d *previewDetector) DetectLayout(deg int, want LayoutWant) LayoutResult {
	var out LayoutResult
	ld := d.p.env.layout
	switch {
	case !want.Seals && !want.Photos:
		return out
	case ld == nil:
		if want.Seals {
			out.Seals.Status = FindNoDetector
		}
		if want.Photos {
			out.Photos.Status = FindNoDetector
		}
		return out
	}
	img, _ := d.geometry(deg, 0, nil, false)
	found := ld.DetectLayout(img, want)
	result := func(f FoundSet, limit int, what string) FindResult {
		if !f.OK {
			reason := f.Reason
			if reason == "" {
				reason = what + "检测没有给出结果"
			}
			return FindResult{Status: FindUnavailable, Reason: reason}
		}
		return FindResult{Status: FindDetected,
			Boxes: boxesToOriginal(f.Boxes, deg, d.p.Img.W, d.p.Img.H, d.p.Info.Width, d.p.Info.Height, limit)}
	}
	if want.Seals {
		out.Seals = result(found.Seals, MaxSeals, "印章")
	}
	if want.Photos {
		out.Photos = result(found.Photos, MaxPhotos, "照片")
	}
	return out
}

// ---- 检测接口：印章、照片在哪（M19-4、M21-3） ----

// BoxDetection 是检测接口里一样东西（印章或照片）的结果（[Preview.DetectLayout]）。
type BoxDetection struct {
	// Status 同 [FindResult.Status]：FindNoDetector、FindUnavailable 或 FindDetected。
	Status string
	// Items：FindDetected 时找到的框和分数，分数高的在前，印章最多 MaxSeals 个、照片最多 MaxPhotos 个；没有时是空的（不是 nil）。
	Items []ScoredBox
	// Reason：FindUnavailable 时给人看的原因。
	Reason string
}

// LayoutDetection 是 [Preview.DetectLayout] 的结果：问了的才有。
type LayoutDetection struct {
	Seals, Photos *BoxDetection
}

// DetectLayout 用 [Env] 的版面检测器在这张预览图上找 want 里的几样（服务端的检测接口用，M19-4、M21-3；一次找完）：图只按文件里的
// 方向转正（不再按参数转），框换回原图转正后的全尺寸坐标、带分数（换算、取前几个同合成时的 [Detector.DetectLayout]）。没给检测器
// 时问了的都是 FindNoDetector，测不了的是 FindUnavailable（带原因）。
func (p *Preview) DetectLayout(want LayoutWant) LayoutDetection {
	var out LayoutDetection
	if !want.Seals && !want.Photos {
		return out
	}
	var found LayoutFound
	ld := p.env.layout
	if ld != nil {
		found = ld.DetectLayout(p.Img, want)
	}
	result := func(f FoundSet, limit int, what string) *BoxDetection {
		switch {
		case ld == nil:
			return &BoxDetection{Status: FindNoDetector}
		case !f.OK:
			reason := f.Reason
			if reason == "" {
				reason = what + "检测没有给出结果"
			}
			return &BoxDetection{Status: FindUnavailable, Reason: reason}
		}
		return &BoxDetection{Status: FindDetected,
			Items: scoredBoxesToOriginal(f.Boxes, 0, p.Img.W, p.Img.H, p.Info.Width, p.Info.Height, limit)}
	}
	if want.Seals {
		out.Seals = result(found.Seals, MaxSeals, "印章")
	}
	if want.Photos {
		out.Photos = result(found.Photos, MaxPhotos, "照片")
	}
	return out
}

// sameBoxSet：两组框（章框、照片框）一样（nil 和空的不一样；不看先后）。
func sameBoxSet(a, b []Box) bool {
	if (a == nil) != (b == nil) || len(a) != len(b) {
		return false
	}
	key := func(s []Box) []Box {
		out := slices.Clone(s)
		slices.SortFunc(out, func(p, q Box) int {
			return cmp.Or(cmp.Compare(p.X, q.X), cmp.Compare(p.Y, q.Y), cmp.Compare(p.W, q.W), cmp.Compare(p.H, q.H))
		})
		return out
	}
	return slices.Equal(key(a), key(b))
}

// zoneBoxes 把原图坐标的框（章框，或同一个写法的照片框）换到 w×h 的图上（[Env.Render] 里旋转、纠斜、弯曲矫正之后、擦除和裁剪
// 之前的图，全尺寸或预览的缩小图；算法见 seals.go 的开头）：[boxGeometry] → 按比例换到这张图上（同裁剪框）→ 减去裁掉的偏移。返回裁掉
// 之后的图（zw×zh）上的框 [x0, y0, x1, y1)，超出图的部分不要，整个在图外的不要。
func (st Settings) zoneBoxes(list []Box, info imagehdr.Info, w, h int) (boxes [][4]int, zw, zh int) {
	gw, gh := GeometrySize(info.Width, info.Height, st.Rotate)
	ox, oy := 0, 0 // 裁掉之后的图在 w×h 上的位置
	zw, zh = w, h
	if c := st.Crop; c != nil && c.Mode == CropCut {
		x0, y0, x1, y1 := scaleRect(c, w, h, gw, gh)
		ox, oy, zw, zh = x0, y0, x1-x0, y1-y0
	}
	for _, b := range list {
		fx0, fy0, fx1, fy1, ok := st.boxGeometry(b, info.Width, info.Height)
		if !ok {
			continue
		}
		x0, y0, x1, y1 := scaleBox(fx0, fy0, fx1-fx0, fy1-fy0, w, h, gw, gh)
		x0, y0, x1, y1 = max(x0-ox, 0), max(y0-oy, 0), min(x1-ox, zw), min(y1-oy, zh)
		if x0 >= x1 || y0 >= y1 {
			continue
		}
		boxes = append(boxes, [4]int{x0, y0, x1, y1})
	}
	return boxes, zw, zh
}

// boxGeometry 是框 b（章框或照片框，w×h 的原图转正后的全尺寸坐标）在旋转、纠斜、弯曲矫正之后的全尺寸图上的范围 [x0, x1)×[y0, y1)：旋转
// 精确换；纠斜取绕画布中心转过的矩形的外接框（同 [deskew] 的定点数），四边多 1 像素；弯曲矫正上下各加高网格里最大的位移再多
// 1 像素；超出图的部分不要。整个在图外时 ok 为 false。
func (st Settings) boxGeometry(b Box, w, h int) (x0, y0, x1, y1 int, ok bool) {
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

// ScoredBox 是检测接口（[Preview.DetectLayout]）找到的一个框（印章或照片）：原图按文件里的方向转正后的全尺寸整数像素（同
// settings.seals 的坐标系）和检测器给的分数。
type ScoredBox struct {
	Box
	Score float64
}

// boxesToOriginal 是 [scoredBoxesToOriginal] 去掉分数（结果不是 nil，没有时是空的）。
func boxesToOriginal(found []FoundBox, deg, pw, ph, w, h, limit int) []Box {
	scored := scoredBoxesToOriginal(found, deg, pw, ph, w, h, limit)
	out := make([]Box, len(scored))
	for i, s := range scored {
		out[i] = s.Box
	}
	return out
}

// scoredBoxesToOriginal 把在 pw×ph 的缩小图按 deg 转过之后的图上找到的框换回 w×h（原图转正后的全尺寸）：先转回去（旋转的逆），
// 再按两个方向各自的比例放大，左上取下整、右下取上整，超出图的部分不要；宽高不是正数、不是有限数的不要。按分数从高到低（一样的按
// 原来的先后）取前 limit 个（印章 MaxSeals，照片 MaxPhotos），带着分数。结果不是 nil（没有时是空的）。
func scoredBoxesToOriginal(found []FoundBox, deg, pw, ph, w, h, limit int) []ScoredBox {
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
	list := make([]ScoredBox, 0, len(found))
	for _, f := range found {
		if !finite(f.X, f.Y, f.W, f.H, f.Score) || !(f.W > 0 && f.H > 0) {
			continue
		}
		x0, y0 := max(f.X, 0), max(f.Y, 0)
		x1, y1 := min(f.X+f.W, float64(rw)), min(f.Y+f.H, float64(rh))
		switch deg { // 转回去：[boxGeometry] 的逆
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
		list = append(list, ScoredBox{Box{X: bx0, Y: by0, W: bx1 - bx0, H: by1 - by0}, f.Score})
	}
	slices.SortStableFunc(list, func(a, b ScoredBox) int { return cmp.Compare(b.Score, a.Score) })
	return list[:min(len(list), limit)]
}
