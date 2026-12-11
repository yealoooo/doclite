package docmodel

// 文字检测模型（PP-OCRv6_tiny_det）：找出图上一行行字的位置（不认字），给出每行的旋转矩形。
//
// 预处理照模型自带的 models/text_det.yml：长边缩到 detLongEdge（本来不到就不缩），宽高各取最近的 32 的倍数（至少 32）
// → 通道按 BGR → 每个像素 ÷255、减均值、除标准差 → CHW，输入 [1, 3, H, W]（imaging/internal/textdet 的 Input，识别的
// medium 检测也用它）。
//
// 输出是同样大小的概率图 [1, 1, H, W]（每个像素是字的概率）。后处理是 DB（textdet.Boxes），参数 [dbParams] 是 yml 里的。

import (
	"doclite/imaging/internal/textdet"
	"doclite/imaging/raster"
)

const (
	// detLongEdge：检测时长边缩到这么多像素（比过 640、736、960、1280：960 和 1280 的结果一样，960 快一倍；更小的
	// 在 300 dpi 的成绩单上字太小，行的方向不准）。
	detLongEdge = 960
	// detMinSide：短边不到这么多像素的图不测。
	detMinSide = 32
)

// dbParams 是 DB 后处理的参数（text_det.yml 的 PostProcess）。
var dbParams = textdet.Params{Thresh: 0.2, BoxThresh: 0.4, Unclip: 1.4, MaxBoxes: 3000}

// TextBoxes 找 img 上的字（[imageedit.Models]）：返回每行的旋转矩形，坐标是 img 的像素。模型不可用、图太小、出错时 ok 为
// false；没有字时 ok 为 true、没有框。
func (m *Models) TextBoxes(img *raster.Raster) ([]raster.TextBox, bool) {
	if m.Warm() != nil || img == nil || min(img.W, img.H) < detMinSide || (img.Ch != 1 && img.Ch != 3) {
		return nil, false
	}
	w, h := textdet.Size(img.W, img.H, detLongEdge)
	prob, dims, err := m.det.Run(textdet.Input(img, w, h), []int64{1, 3, int64(h), int64(w)})
	if err != nil {
		m.log.Warn("文字检测模型出错", "err", err)
		return nil, false
	}
	if len(dims) != 4 || dims[0] != 1 || dims[1] != 1 || dims[2] != int64(h) || dims[3] != int64(w) {
		m.log.Warn("文字检测模型的输出不对", "dims", dims)
		return nil, false
	}
	boxes := textdet.Boxes(prob, w, h, dbParams)
	sx, sy := float64(img.W)/float64(w), float64(img.H)/float64(h)
	for i := range boxes {
		boxes[i] = boxes[i].Scale(sx, sy)
	}
	return boxes, true
}
