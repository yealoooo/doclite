package layout

import "doclite/imaging/imageedit"

// SealMinScore 是算作印章的最低分数。M19-2 在合成的盖章页上（大章、小章、淡章、章压字、蓝章、紫章、椭圆章、方章、两个章；红头、
// 红笔字、红色表格线、红色圆形标志、只有黑字的页，加上一张真实扫描件）量的：找到的章分数 0.59～0.94（白文方章最低），不是章的
// 框最高 0.09；12 mm 的小章压在正文上只有 0.13（找不到）。取 0.3：离两边都远。找错了（把红字当成章）印章增强会加深红字，宁可
// 漏掉，所以不往下压。M19-6 拿用户的 6 张真实扫描件（成绩单，落款上压着红色圆章、章压字、有照片和蓝色签字）核对：6 个章都找到，
// 0.68～0.87；不是章的候选最高 0.12（章的一部分）、照片 0.06。门槛不改。
const SealMinScore = 0.3

// SealMargin 是章框每边往外放宽的比例（按框的宽、高，M19-6）：模型的框贴着章的外沿，真实扫描件上章外圈上下的弧常常露出框外
// 十几到二十几个像素（预览上，约框高的 3%～6%）；框外露出的弧印章增强不加深，文字增强还会把它当成普通的字加深（章边上出深色
// 小块）。放宽到 6%～8% 时露在框外的章基本都包进来了，再大只多进来黑字扫描时的彩色毛边。取 8%，超出图的部分不要。
const SealMargin = 0.08

// 推理出错时 [Detector.DetectLayout] 给的原因（详情只写日志）。
const (
	ReasonFailed       = "印章检测出错（详情见日志）"
	ReasonPhotosFailed = "照片检测出错（详情见日志）"
)

var _ imageedit.LayoutDetector = (*Detector)(nil)

// DetectLayout 找 img 上的印章、照片（imageedit.LayoutDetector；M19-3 印章，M21-3 照片）：img 是转正的预览图（合成时是预览的缩小图
// 按这一页的旋转转过、没纠斜）。要的几样只跑一次模型：
//   - 印章：分数不低于 [SealMinScore] 的 seal 框（每边按 [SealMargin] 放宽）；
//   - 照片：分数不低于 [PhotoMinScore]、[photoBox] 按像素说是照片、框里的文字行不多（[tooMuchText]）的框（版面模型把照片、图纸、
//     地图都标成 image，照片怎么分出来见 photoclass.go）；互相重叠、包含的照片框并成一个外接框（[mergeOverlaps]：同一张照片模型
//     给了两个框，放大后几乎一样，不占两个名额）。
//
// 框是 img 的像素、带分数。推理出错时问了的都是测不了（OK 为 false）。宽或高不到 2 像素的图（1×N 的图缩成的预览）不可能有章、
// 照片，不跑模型，当没有（M19-4）。
func (d *Detector) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	var out imageedit.LayoutFound
	if !want.Seals && !want.Photos {
		return out
	}
	if img != nil && (img.W < 2 || img.H < 2) {
		out.Seals.OK, out.Photos.OK = want.Seals, want.Photos
		return out
	}
	minScore := 1.0
	if want.Seals {
		minScore = min(minScore, SealMinScore)
	}
	if want.Photos {
		minScore = min(minScore, PhotoMinScore)
	}
	regs, err := d.Detect(img, minScore)
	if err != nil {
		d.log.Warn("版面模型出错", "err", err)
		if want.Seals {
			out.Seals.Reason = ReasonFailed
		}
		if want.Photos {
			out.Photos.Reason = ReasonPhotosFailed
		}
		return out
	}
	out.Seals.OK, out.Photos.OK = want.Seals, want.Photos
	for _, r := range regs {
		if want.Seals && r.Label == "seal" && r.Score >= SealMinScore {
			out.Seals.Boxes = append(out.Seals.Boxes, widen(r, img.W, img.H))
		}
		if !want.Photos || r.Score < PhotoMinScore {
			continue
		}
		x0, y0, x1, y1, ok := photoBox(img, r)
		if ok && x1 > x0 && y1 > y0 && !tooMuchText(img, x0, y0, x1, y1, d.text) {
			out.Photos.Boxes = append(out.Photos.Boxes, imageedit.FoundBox{X: x0, Y: y0, W: x1 - x0, H: y1 - y0, Score: r.Score})
		}
	}
	out.Photos.Boxes = mergeOverlaps(out.Photos.Boxes)
	return out
}

// mergeOverlaps 把互相重叠（交集的面积大于 0）、包含的框并成它们的外接框（分数取大的），并出来的框又和别的重叠时接着并，直到
// 两两不重叠。顺序按每组里第一个框原来的先后。
func mergeOverlaps(boxes []imageedit.FoundBox) []imageedit.FoundBox {
	overlap := func(a, b imageedit.FoundBox) bool {
		return min(a.X+a.W, b.X+b.W) > max(a.X, b.X) && min(a.Y+a.H, b.Y+b.H) > max(a.Y, b.Y)
	}
	for merged := true; merged; {
		merged = false
		for i := 0; i < len(boxes) && !merged; i++ {
			for j := i + 1; j < len(boxes); j++ {
				if a, b := boxes[i], boxes[j]; overlap(a, b) {
					x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
					x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+a.H, b.Y+b.H)
					boxes[i] = imageedit.FoundBox{X: x0, Y: y0, W: x1 - x0, H: y1 - y0, Score: max(a.Score, b.Score)}
					boxes = append(boxes[:j], boxes[j+1:]...)
					merged = true
					break
				}
			}
		}
	}
	return boxes
}

// widen 把模型的框每边按 [SealMargin] 放宽，裁到 w×h 的图里。
func widen(r Region, w, h int) imageedit.FoundBox {
	mx, my := SealMargin*(r.X1-r.X0), SealMargin*(r.Y1-r.Y0)
	x0, y0 := max(r.X0-mx, 0), max(r.Y0-my, 0)
	x1, y1 := min(r.X1+mx, float64(w)), min(r.Y1+my, float64(h))
	return imageedit.FoundBox{X: x0, Y: y0, W: x1 - x0, H: y1 - y0, Score: r.Score}
}
