package testkit

import "doclite/imaging/raster"

// RedSeals 是假的版面检测器：在给它的图上找明显偏红的像素，外接框当一个章（分数 0.9），另给 25 个分数低的小框；照片测了、没有。
// Got 是最近一次给它的图的宽高。
type RedSeals struct{ Got [2]int }

// DetectLayout 见 [RedSeals]。
func (s *RedSeals) DetectLayout(img *raster.Raster, want raster.LayoutWant) raster.LayoutFound {
	s.Got = [2]int{img.W, img.H}
	if !want.Seals {
		return raster.LayoutFound{Photos: raster.FoundSet{OK: want.Photos}}
	}
	x0, y0, x1, y1 := img.W, img.H, -1, -1
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			if p := img.Pix[(y*img.W+x)*3:]; int(p[0])-int(p[1]) > 60 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	var out []raster.FoundBox
	for i := range 25 {
		out = append(out, raster.FoundBox{X: float64(i), Y: 1, W: 2, H: 2, Score: 0.01 * float64(i)})
	}
	out = append(out, raster.FoundBox{X: float64(x0), Y: float64(y0), W: float64(x1 - x0 + 1), H: float64(y1 - y0 + 1), Score: 0.9})
	return raster.LayoutFound{Seals: raster.FoundSet{OK: true, Boxes: out}}
}
