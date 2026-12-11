package textdet

import (
	"math"
	"testing"
)

// DB 后处理：合成的概率图上，横的、斜的字块各一个框（往外扩过、角按左上右上右下左下排、方向对）；太小的、平均
// 概率不够的不算。
func TestDBBoxes(t *testing.T) {
	const w, h = 200, 120
	prob := make([]float32, w*h)
	fill := func(v float32, in func(x, y float64) bool) {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if in(float64(x)+0.5, float64(y)+0.5) {
					prob[y*w+x] = v
				}
			}
		}
	}
	fill(0.9, func(x, y float64) bool { return x >= 20 && x < 120 && y >= 10 && y < 20 }) // 横的
	rad := 10 * math.Pi / 180
	fill(0.8, func(x, y float64) bool { // 斜 10°（往右下）的，中心 (100, 70)，120×12
		dx, dy := x-100, y-70
		u, v := dx*math.Cos(rad)+dy*math.Sin(rad), -dx*math.Sin(rad)+dy*math.Cos(rad)
		return math.Abs(u) < 60 && math.Abs(v) < 6
	})
	fill(0.9, func(x, y float64) bool { return x >= 180 && x < 182 && y >= 10 && y < 12 })   // 太小
	fill(0.3, func(x, y float64) bool { return x >= 160 && x < 190 && y >= 100 && y < 110 }) // 概率不够
	boxes := Boxes(prob, w, h, Params{Thresh: 0.2, BoxThresh: 0.4, Unclip: 1.4, MaxBoxes: 3000})
	if len(boxes) != 2 {
		t.Fatalf("应有两个框：%+v", boxes)
	}
	// 横的：像素中心 20.5–119.5 × 10.5–19.5，99×9，往外扩 99·9·1.4/(2·108) = 5.775。
	want := [4][2]float64{{14.725, 4.725}, {125.275, 4.725}, {125.275, 25.275}, {14.725, 25.275}}
	for i, p := range boxes[0].Pts {
		if math.Abs(p[0]-want[i][0]) > 0.01 || math.Abs(p[1]-want[i][1]) > 0.01 {
			t.Fatalf("横的框 %v，应为 %v", boxes[0].Pts, want)
		}
	}
	if math.Abs(boxes[0].Score-0.9) > 0.01 {
		t.Errorf("横的框的得分 %.3f", boxes[0].Score)
	}
	b := boxes[1]
	ax, ay := b.Pts[1][0]-b.Pts[0][0], b.Pts[1][1]-b.Pts[0][1]
	if deg := math.Atan2(ay, ax) * 180 / math.Pi; math.Abs(deg-10) > 1 {
		t.Errorf("斜的框的方向 %.2f°，应约 10°：%v", deg, b.Pts)
	}
	if long := math.Hypot(ax, ay); long < 120 || long > 140 {
		t.Errorf("斜的框长 %.1f：%v", long, b.Pts)
	}
}
