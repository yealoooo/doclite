package layout

import "doclite/imaging/imageedit"

// SealMinScore 是算作印章的最低分数。M19-2 在合成的盖章页上（大章、小章、淡章、章压字、蓝章、紫章、椭圆章、方章、两个章；红头、
// 红笔字、红色表格线、红色圆形标志、只有黑字的页，加上一张真实扫描件）量的：找到的章分数 0.59～0.94（白文方章最低），不是章的
// 框最高 0.09；12 mm 的小章压在正文上只有 0.13（找不到）。取 0.3：离两边都远。找错了（把红字当成章）印章增强会加深红字，宁可
// 漏掉，所以不往下压；拿真实的盖章页再调（M19-6）。
const SealMinScore = 0.3

// ReasonFailed 是推理出错时 [Detector.DetectSeals] 给的原因（详情只写日志）。
const ReasonFailed = "印章检测出错（详情见日志）"

var _ imageedit.SealDetector = (*Detector)(nil)

// DetectSeals 找 img 上的印章（imageedit.SealDetector）：img 是转正的预览图（M19-3：预览的缩小图按这一页的旋转转过、没纠斜），
// 返回分数不低于 [SealMinScore] 的 seal 框（img 的像素）和分数。推理出错时 ok 为 false。宽或高不到 2 像素的图（1×N 的图缩成的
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
			out = append(out, imageedit.FoundSeal{X: r.X0, Y: r.Y0, W: r.X1 - r.X0, H: r.Y1 - r.Y0, Score: r.Score})
		}
	}
	return out, true, ""
}
