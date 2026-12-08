package docmodel

import (
	"math"
	"testing"

	"doclite/imaging/raster"
)

// detFixedInput 是文字检测模型的一个固定输入（1×3×64×96，已经归一化）：白底上两行"字"（每个字 8×10，几道横竖）。
func detFixedInput() []float32 {
	const w, h = 96, 64
	in := make([]float32, 3*w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := float32(0.95)
			for _, y0 := range []int{16, 38} {
				if y >= y0 && y < y0+10 && x >= 8 && x < 88 {
					cx, cy := (x-8)%10, y-y0
					if cx < 8 && (cy == 1 || cy == 5 || cy == 8 || cx == 2 || cx == 6) {
						v = 0.1
					}
				}
			}
			for c := 0; c < 3; c++ {
				in[c*w*h+y*w+x] = (v - detMean[c]) / detStd[c]
			}
		}
	}
	return in
}

// 推理库和文字检测模型的对接：固定输入的输出和记录的一致；DB 后处理给出两行。
func TestTextDetFixedInput(t *testing.T) {
	m := models(t)
	out, dims, err := m.det.Run(detFixedInput(), []int64{1, 3, 64, 96})
	if err != nil {
		t.Fatal(err)
	}
	if len(dims) != 4 || dims[0] != 1 || dims[1] != 1 || dims[2] != 64 || dims[3] != 96 || len(out) != 64*96 {
		t.Fatalf("输出的形状 %v", dims)
	}
	var sum float64
	n := 0
	for _, v := range out {
		sum += float64(v)
		if v > dbThresh {
			n++
		}
	}
	// 两行中间是字、两行之间不是（各平台都该这样）。
	if out[21*96+48] < 0.99 || out[43*96+48] < 0.99 || out[30*96+48] > 1e-2 {
		t.Fatalf("两行中间、两行之间的概率 %v %v %v", out[21*96+48], out[43*96+48], out[30*96+48])
	}
	// 2026-11-23 用推理库 1.32.0（macOS arm64）跑出来的：概率的和、> 0.2 的像素数，两行中间、两行之间的概率。别的平台只比上面的。
	if recordedPlatform() && (math.Abs(sum-894.777) > 0.05 || n < 909 || n > 915 || math.Abs(float64(out[21*96+48])-0.99997884) > 1e-4 ||
		math.Abs(float64(out[43*96+48])-0.99987787) > 1e-4 || out[30*96+48] > 1e-3) {
		t.Fatalf("输出和记录的不一样：和 %.3f，> 0.2 的 %d 个，%v %v %v", sum, n, out[21*96+48], out[43*96+48], out[30*96+48])
	}
	boxes := dbBoxes(out, 96, 64)
	if len(boxes) != 2 {
		t.Fatalf("应有两行：%+v", boxes)
	}
	for i, y := range []float64{21, 43} {
		x0, y0, x1, y1 := boxes[i].Bounds()
		if x0 > 8 || x1 < 87 || y0 > y-5 || y1 < y+5 || y1-y0 > 18 {
			t.Errorf("第 %d 行的框 %+v", i+1, boxes[i])
		}
	}
}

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
	boxes := dbBoxes(prob, w, h)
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

// 合成扫描件：正的页上找到的行数大致对（19 行字和页码），行是横的；转 90° 后行是竖的；空白页没有框。
func TestTextBoxesScan(t *testing.T) {
	m := models(t)
	page := loadRaster(t, "scan-stamp.jpg")
	count := func(r *raster.Raster, vertical bool) (int, int) {
		boxes, ok := m.TextBoxes(r)
		if !ok {
			t.Fatal("文字检测没有结果")
		}
		lines := 0
		for _, b := range boxes {
			x0, y0, x1, y1 := b.Bounds()
			if x0 < 0 || y0 < 0 || x1 > float64(r.W) || y1 > float64(r.H) {
				t.Fatalf("框出了图：%v", b.Pts)
			}
			if wd, ht := x1-x0, y1-y0; (!vertical && wd >= 4*ht) || (vertical && ht >= 4*wd) {
				lines++
			}
		}
		return len(boxes), lines
	}
	if n, lines := count(page, false); n < 17 || n > 23 || lines < 15 {
		t.Errorf("正的页：%d 个框，其中横的长行 %d", n, lines)
	}
	if n, lines := count(rotateCW(page, 90), true); n < 17 || n > 23 || lines < 15 {
		t.Errorf("转 90° 的页：%d 个框，其中竖的长行 %d", n, lines)
	}
	blank := &raster.Raster{W: 600, H: 850, Ch: 1, Pix: make([]byte, 600*850)}
	for i := range blank.Pix {
		blank.Pix[i] = 240
	}
	if boxes, ok := m.TextBoxes(blank); !ok || len(boxes) != 0 {
		t.Errorf("空白页：%d 个框（%v）", len(boxes), ok)
	}
}
