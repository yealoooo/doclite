package imageedit

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"testing"

	"doclite/client/internal/imagehdr"
)

func level(v string) *string { return &v }

// disk 在灰度或 RGB 图上画一个直径 d 像素的实心圆点（中心 cx, cy），颜色 col（灰度只用第一个）。
func disk(r *Raster, cx, cy, d float64, col ...byte) {
	rad := d / 2
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			if (float64(x)+0.5-cx)*(float64(x)+0.5-cx)+(float64(y)+0.5-cy)*(float64(y)+0.5-cy) <= rad*rad {
				copy(r.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], col)
			}
		}
	}
}

func rect(r *Raster, x0, y0, x1, y1 int, col ...byte) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			copy(r.Pix[(y*r.W+x)*r.Ch:(y*r.W+x+1)*r.Ch], col)
		}
	}
}

func plain(w, h int, col ...byte) *Raster {
	r := newRaster(w, h, len(col))
	rect(r, 0, 0, w, h, col...)
	return r
}

// darkest 是 [x0, x1)×[y0, y1) 里最暗的灰度。
func darkest(r *Raster, x0, y0, x1, y1 int) int {
	m := 255
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			m = min(m, pixLuma(r, y*r.W+x))
		}
	}
	return m
}

// 去噪点（300 dpi，1 mm ≈ 11.8 像素，发黄的纸 225）：孤立的小点去掉、填成纸色（不是白）；字旁边的"。"、省略号的点、
// "；"的点和逗号留下；小一档只去更小的点；输入不改。
func TestDespeckle(t *testing.T) {
	src := plain(900, 500, 225)
	// "字"：几个方块笔画，右边 10 像素是"。"（直径 6 像素，约 0.5 mm）
	for i := 0; i < 4; i++ {
		rect(src, 40+i*60, 40, 40+i*60+44, 46, 30)
		rect(src, 40+i*60+19, 40, 40+i*60+25, 90, 30)
	}
	disk(src, 40+3*60+44+13, 84, 6, 30)
	// 孤立的点：0.25 mm（3 像素）、0.5 mm（6 像素）、0.85 mm（10 像素）
	disk(src, 500, 100, 3, 40)
	disk(src, 600, 100, 6, 40)
	disk(src, 700, 100, 10, 40)
	// 省略号：3 个 6 像素的点，中心相距 20
	for i := 0; i < 3; i++ {
		disk(src, 200+float64(i)*20, 300, 6, 30)
	}
	// "；"：6 像素的点，下面 8 像素是 8 像素高的逗号
	disk(src, 600, 300, 6, 30)
	rect(src, 597, 312, 603, 320, 30)
	orig := bytes.Clone(src.Pix)
	info := imagehdr.Info{Width: src.W, Height: src.H, DPI: 300, ColorMode: imagehdr.ColorGray}

	out, thr := Render(src, Settings{Despeckle: level("medium")}, info, false)
	if thr != 0 || !bytes.Equal(src.Pix, orig) {
		t.Fatal("没开二值化阈值应为 0；输入不能改")
	}
	for _, c := range []struct {
		name           string
		x0, y0, x1, y1 int
		gone           bool
	}{
		{"0.25 mm 的点", 495, 95, 505, 105, true},
		{"0.5 mm 的点", 594, 94, 606, 106, true},
		{"0.85 mm 的点（比中档大）", 694, 94, 706, 106, false},
		{"字旁边的句号", 270, 78, 290, 90, false},
		{"字", 40, 40, 90, 90, false},
		{"省略号", 195, 295, 245, 305, false},
		{"分号的点", 595, 295, 605, 305, false},
		{"分号的逗号", 595, 310, 605, 322, false},
	} {
		d := darkest(out, c.x0, c.y0, c.x1, c.y1)
		if gone := d > 200; gone != c.gone {
			t.Errorf("中档：%s 去掉 = %v（最暗 %d），应为 %v", c.name, gone, d, c.gone)
		}
	}
	// 填成周围的纸色，不是白色
	if v := out.Pix[100*out.W+600]; v < 215 || v > 235 {
		t.Errorf("去掉的点填成 %d，应接近纸色 225", v)
	}
	// 小档：只去 0.3 mm 以下的
	out, _ = Render(src, Settings{Despeckle: level("small")}, info, false)
	if darkest(out, 495, 95, 505, 105) < 200 || darkest(out, 594, 94, 606, 106) > 100 {
		t.Error("小档应只去掉 0.25 mm 的点")
	}
	// 大档：0.85 mm 的也去掉，字、标点照样留下
	out, _ = Render(src, Settings{Despeckle: level("large")}, info, false)
	if darkest(out, 694, 94, 706, 106) < 200 || darkest(out, 270, 78, 290, 90) > 100 || darkest(out, 195, 295, 245, 305) > 100 {
		t.Error("大档应去掉 0.85 mm 的点、留下句号和省略号")
	}
	// 尺寸按 DPI 换算：同一张图当 600 dpi，6 像素只有 0.25 mm，小档也去掉
	info.DPI = 600
	out, _ = Render(src, Settings{Despeckle: level("small")}, info, false)
	if darkest(out, 594, 94, 606, 106) < 200 {
		t.Error("600 dpi 时 6 像素的点小档应去掉")
	}

	// 1 位黑白的原图（0/255）也能去噪点
	bw := plain(600, 300, 255)
	rect(bw, 40, 40, 200, 46, 0)
	disk(bw, 400, 150, 4, 0)
	out, _ = Render(bw, Settings{Despeckle: level("small")}, imagehdr.Info{Width: 600, Height: 300, ColorMode: imagehdr.ColorBW}, false)
	if darkest(out, 395, 145, 405, 155) != 255 || darkest(out, 40, 40, 200, 46) != 0 {
		t.Error("1 位原图：点应去掉、横线留下")
	}
}

func hueSat(r *Raster, x, y int) (h, s float64) {
	p := r.Pix[(y*r.W+x)*3 : (y*r.W+x)*3+3]
	R, G, B := float64(p[0]), float64(p[1]), float64(p[2])
	mx, mn := math.Max(R, math.Max(G, B)), math.Min(R, math.Min(G, B))
	if mx == mn {
		return 0, 0
	}
	switch mx {
	case R:
		h = math.Mod(60*(G-B)/(mx-mn)+360, 360)
	case G:
		h = 60*(B-R)/(mx-mn) + 120
	default:
		h = 60*(R-G)/(mx-mn) + 240
	}
	return h, (mx - mn) / mx
}

// 背景白化：发黄、左暗右亮（光照不匀）的纸面变白，黑字仍黑，红章的色相、饱和度不变（不变灰、不变粉）；灰度图照样；
// 1 位黑白的原图不变。
func TestWhiten(t *testing.T) {
	const w, h = 600, 400
	paper := [3]float64{236, 222, 178}
	src := newRaster(w, h, 3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			f := 0.7 + 0.3*float64(x)/w // 光照：左边暗到 70%
			c := paper
			if x >= 60 && x < 300 && y%40 < 6 && y > 40 && y < 360 { // 黑字的横笔画
				c = [3]float64{20, 20, 20}
			}
			if dx, dy := float64(x-450), float64(y-200); dx*dx+dy*dy < 80*80 && (dx*dx+dy*dy > 65*65 || dx*dx+dy*dy < 25*25) {
				c = [3]float64{c[0] * 205 / 255, c[1] * 35 / 255, c[2] * 45 / 255} // 红章：叠在纸上（正片叠底）
			}
			for k := 0; k < 3; k++ {
				src.Pix[(y*w+x)*3+k] = byte(math.Round(c[k] * f))
			}
		}
	}
	info := imagehdr.Info{Width: w, Height: h, DPI: 300, ColorMode: imagehdr.ColorColor}
	h0, s0 := hueSat(src, 450, 200)
	for _, lv := range []string{"small", "medium", "large"} {
		out, _ := Render(src, Settings{Whiten: level(lv)}, info, false)
		for _, p := range [][2]int{{10, 10}, {580, 390}, {30, 200}, {350, 30}} { // 纸面（含左边暗的地方）
			if q := out.Pix[(p[1]*w+p[0])*3 : (p[1]*w+p[0])*3+3]; q[0] < 250 || q[1] < 250 || q[2] < 250 {
				t.Errorf("%s：纸面 %v 是 %v，应变白", lv, p, q)
			}
		}
		if d := darkest(out, 60, 80, 300, 86); d > 40 {
			t.Errorf("%s：黑字变成 %d", lv, d)
		}
		h1, s1 := hueSat(out, 450, 200)
		if math.Abs(h1-h0) > 2 || math.Abs(s1-s0) > 0.03 || out.Pix[(200*w+450)*3] < src.Pix[(200*w+450)*3] {
			t.Errorf("%s：红章 色相 %.1f→%.1f 饱和度 %.2f→%.2f，应不变（只拉亮）", lv, h0, h1, s0, s1)
		}
	}
	// 灰度：纸面 190 变白，字仍黑
	g := plain(400, 300, 190)
	rect(g, 50, 100, 300, 106, 40)
	out, _ := Render(g, Settings{Whiten: level("medium")}, imagehdr.Info{Width: 400, Height: 300, ColorMode: imagehdr.ColorGray}, false)
	if out.Pix[10*400+10] != 255 || darkest(out, 50, 100, 300, 106) > 55 {
		t.Errorf("灰度：纸面 %d、字 %d", out.Pix[10*400+10], darkest(out, 50, 100, 300, 106))
	}
	// 1 位黑白的原图不白化
	bw := plain(200, 100, 200)
	out, _ = Render(bw, Settings{Whiten: level("large")}, imagehdr.Info{Width: 200, Height: 100, ColorMode: imagehdr.ColorBW}, false)
	if !bytes.Equal(out.Pix, bw.Pix) {
		t.Error("1 位黑白的原图不应白化")
	}
}

// 二值化：自动阈值（Otsu，不低于纸面的 3/4）和手动阈值；结果只有黑白；彩色原图开了二值化存成 1 位 TIFF G4（M14），
// 预览给出这次用的阈值。
func TestBinarize(t *testing.T) {
	src := plain(300, 200, 230)
	rect(src, 20, 20, 280, 40, 30)    // 黑字
	rect(src, 20, 100, 280, 104, 160) // 浅色字（约纸面的 70%）
	info := imagehdr.Info{Width: 300, Height: 200, ColorMode: imagehdr.ColorGray}
	out, thr := Render(src, Settings{Binarize: &Binarize{}}, info, false)
	if thr < 161 || thr > 230 {
		t.Fatalf("自动阈值 %d，应在浅色字和纸面之间", thr)
	}
	for _, v := range out.Pix {
		if v != 0 && v != 255 {
			t.Fatalf("有灰色 %d", v)
		}
	}
	if out.Pix[30*300+50] != 0 || out.Pix[102*300+50] != 0 || out.Pix[150*300+50] != 255 {
		t.Fatal("自动：黑字、浅色字应黑，纸面白")
	}
	out, thr = Render(src, Settings{Binarize: &Binarize{Threshold: 100}}, info, false)
	if thr != 100 || out.Pix[30*300+50] != 0 || out.Pix[102*300+50] != 255 {
		t.Fatal("手动阈值 100：浅色字（160）应白")
	}

	// 彩色 JPEG 原图开二值化：1 位 TIFF G4（M14），server 读出 bw；预览是单通道黑白、带阈值。
	path := filepath.Join(samplesDir, "jpeg-exif6.jpg")
	st := Settings{Despeckle: level("small"), Whiten: level("medium"), Binarize: &Binarize{}}
	p, err := Generate(context.Background(), path, st, GenerateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hdr, err := imagehdr.Parse(bytes.NewReader(p.Data), int64(len(p.Data)), 0)
	if err != nil || hdr.Format != imagehdr.TIFF || hdr.ColorMode != imagehdr.ColorBW || p.Threshold == 0 ||
		p.Output.ColorMode() != imagehdr.ColorBW {
		t.Fatalf("彩色原图二值化后：%+v %v，阈值 %d", hdr, err, p.Threshold)
	}
	pv, err := LoadPreview(context.Background(), path, 800)
	if err != nil {
		t.Fatal(err)
	}
	r, thr, err := pv.Render(st, false)
	if err != nil || r.Ch != 1 || thr == 0 {
		t.Fatalf("预览：%d 通道，阈值 %d，%v", r.Ch, thr, err)
	}
	// 同一组参数两次结果一样
	q, _ := Generate(context.Background(), path, st, GenerateOptions{})
	if !bytes.Equal(p.Data, q.Data) {
		t.Fatal("清理两次结果不一样")
	}
}
