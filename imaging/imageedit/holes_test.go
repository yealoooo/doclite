package imageedit

import (
	"testing"

	"doclite/imaging/internal/testkit"
	"doclite/imaging/raster"
)

// 找装订孔：黑底板上的纸，左边两个黑孔 → 两个框（盖住孔）；正文旁边的 ●、空心圆圈、只有一个孔都不算。
func TestHoles(t *testing.T) {
	const dpi = 150
	mm := PxPerMM(dpi, 1)
	page := func() *raster.Raster {
		r := testkit.Plain(1300, 1800, 25) // 黑底板
		testkit.Rect(r, 50, 50, 1290, 1790, 240)
		testkit.TextPage(r, 260, 250, 900, 1300, 5)
		testkit.Rect(r, 50, 50, 1290, 250, 240)
		return r
	}
	hole := func(r *raster.Raster, cx, cy float64) { testkit.Disk(r, cx, cy, 6*mm, 25) }
	r := page()
	cy0, cy1 := 50+1740/2-40*mm, 50+1740/2+40*mm
	hole(r, 50+10*mm, cy0)
	hole(r, 50+10*mm, cy1)
	boxes := detectHoles(r, nil, mm)
	if len(boxes) != 2 {
		t.Fatalf("两个孔：找到 %v", boxes)
	}
	for i, cy := range []float64{cy0, cy1} {
		b, cx := boxes[i], 50+10*mm
		if float64(b[0]) > cx-3*mm-1 || float64(b[2]) < cx+3*mm+1 || float64(b[1]) > cy-3*mm-1 || float64(b[3]) < cy+3*mm+1 {
			t.Fatalf("框 %v 没盖住孔 (%.0f, %.0f)", b, cx, cy)
		}
	}
	// 干扰：只有一个孔；字旁边的 ●（离纸边 20 mm，紧挨着字）；空心圆圈。
	r = page()
	hole(r, 50+10*mm, cy0)
	for _, cy := range []float64{cy0 + 20*mm, cy1} {
		testkit.Disk(r, 50+20*mm, cy, 4*mm, 20)
		testkit.Rect(r, int(50+23*mm), int(cy-2*mm), int(50+60*mm), int(cy+2*mm), 30)
	}
	for _, cy := range []float64{cy0 - 30*mm, cy1 + 30*mm} {
		testkit.Disk(r, 50+12*mm, cy, 6*mm, 25)
		testkit.Disk(r, 50+12*mm, cy, 5*mm, 240)
	}
	if boxes := detectHoles(r, nil, mm); len(boxes) != 0 {
		t.Fatalf("不该找到孔：%v", boxes)
	}
}
