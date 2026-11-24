package layout

import "doclite/imaging/imageedit"

// PhotoMinScore 是版面模型的 image 框算作照片的最低分数（占位，合并时换成分照片和图纸的那一版）。
const PhotoMinScore = 0.3

// photoBox 是版面模型的框 r 里的照片（img 的像素）；不是照片时 ok 为 false。占位：r.Label == "image" 时原样返回框。
func photoBox(img *imageedit.Raster, r Region) (x0, y0, x1, y1 float64, ok bool) {
	return r.X0, r.Y0, r.X1, r.Y1, r.Label == "image"
}
