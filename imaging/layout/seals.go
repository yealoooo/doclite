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

// ReasonFailed 是推理出错时 [Detector.DetectSeals] 给的原因（详情只写日志）。
const ReasonFailed = "印章检测出错（详情见日志）"

var _ imageedit.SealDetector = (*Detector)(nil)

// DetectSeals 找 img 上的印章（imageedit.SealDetector）：img 是转正的预览图（M19-3：预览的缩小图按这一页的旋转转过、没纠斜），
// 返回分数不低于 [SealMinScore] 的 seal 框（img 的像素，每边按 [SealMargin] 放宽）和分数。推理出错时 ok 为 false。宽或高不到 2 像素的图（1×N 的图缩成的
// 预览）不可能有章，不跑模型，当没有章（M19-4）。
func (d *Detector) DetectSeals(img *imageedit.Raster) ([]imageedit.FoundSeal, bool, string) {
	if img != nil && (img.W < 2 || img.H < 2) {
		return nil, true, ""
	}
	regs, err := d.Detect(img, SealMinScore)
	if err != nil {
		d.log.Warn("版面模型出错", "err", err)
		return nil, false, ReasonFailed
	}
	var out []imageedit.FoundSeal
	for _, r := range regs {
		if r.Label == "seal" {
			out = append(out, widen(r, img.W, img.H))
		}
	}
	return out, true, ""
}

// widen 把模型的框每边按 [SealMargin] 放宽，裁到 w×h 的图里。
func widen(r Region, w, h int) imageedit.FoundSeal {
	mx, my := SealMargin*(r.X1-r.X0), SealMargin*(r.Y1-r.Y0)
	x0, y0 := max(r.X0-mx, 0), max(r.Y0-my, 0)
	x1, y1 := min(r.X1+mx, float64(w)), min(r.Y1+my, float64(h))
	return imageedit.FoundSeal{X: x0, Y: y0, W: x1 - x0, H: y1 - y0, Score: r.Score}
}
