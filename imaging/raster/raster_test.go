package raster

import (
	"image/color"
	"testing"
)

// 亮度：灰的像素不变；和 Go 的 color.GrayModel（同样的系数，按 16 位算）最多差 1。
func TestLuma(t *testing.T) {
	for v := 0; v < 256; v++ {
		if got := Luma(byte(v), byte(v), byte(v)); int(got) != v {
			t.Fatalf("Luma(%d, %d, %d) = %d", v, v, v, got)
		}
	}
	for r := 0; r < 256; r += 5 {
		for g := 0; g < 256; g += 7 {
			for b := 0; b < 256; b += 11 {
				want := color.GrayModel.Convert(color.RGBA{uint8(r), uint8(g), uint8(b), 255}).(color.Gray).Y
				if got := Luma(byte(r), byte(g), byte(b)); max(got, want)-min(got, want) > 1 {
					t.Fatalf("Luma(%d, %d, %d) = %d，应为 %d", r, g, b, got, want)
				}
			}
		}
	}
}

// 连通块：8 连通（斜着挨着的算一块），按第一个像素的扫描顺序，外接框、像素数和像素下标都对；done 返回 false 时停下。
func TestBlobs(t *testing.T) {
	const w, h = 6, 4
	mask := make([]bool, w*h)
	for _, p := range [][2]int{{4, 0}, {5, 1}, {0, 1}, {1, 2}, {1, 3}} { // 右上一块（斜着连），左边一块
		mask[p[1]*w+p[0]] = true
	}
	got := Blobs(mask, w, h, true)
	if len(got) != 2 {
		t.Fatalf("应有 2 块：%+v", got)
	}
	if b := got[0]; b.X0 != 4 || b.Y0 != 0 || b.X1 != 5 || b.Y1 != 1 || b.N != 2 || len(b.Pix) != 2 || b.Pix[0] != 4 {
		t.Errorf("第一块 %+v", b)
	}
	if b := got[1]; b.X0 != 0 || b.Y0 != 1 || b.X1 != 1 || b.Y1 != 3 || b.N != 3 {
		t.Errorf("第二块 %+v", b)
	}
	n := 0
	EachBlob(mask, w, h, nil, func(Blob) bool { n++; return false })
	if n != 1 {
		t.Errorf("done 返回 false 后又走了 %d 块", n-1)
	}
}

// 缩小：按面积取平均（各像素的权重是重叠的长度，四舍五入）；取最暗的那张是覆盖区域里最小的；不用缩小时原样返回。
func TestDownscale(t *testing.T) {
	r := &Raster{W: 3, H: 2, Ch: 1, Pix: []byte{0, 90, 180, 30, 120, 255}}
	if got := Downscale(r, 1, 1).Pix[0]; got != 113 { // (0+90+180+30+120+255)/6 = 112.5 → 113
		t.Errorf("平均 %d，应为 113", got)
	}
	if got := DownscaleDarkest(r, 1, 1).Pix[0]; got != 0 {
		t.Errorf("最暗 %d，应为 0", got)
	}
	if d := Downscale(r, 2, 1); d.W != 2 || d.H != 1 || d.Pix[0] != 45 || d.Pix[1] != 180 { // 左边 1.5 列、右边 1.5 列
		t.Errorf("缩到 2×1：%v", d.Pix)
	}
	if Downscale(r, 3, 2) != r || DownscaleDarkest(r, 5, 5) != r {
		t.Error("不用缩小时应当原样返回")
	}
}

// 分位数的两种取法：中位数取中间两个里大的，Quantile 取最近的秩（0.5 时是小的）；直方图的分位、Otsu 把两团分开。
func TestStats(t *testing.T) {
	v := []int{4, 1, 3, 2}
	if Median(v) != 3 || Quantile(v, 0.5) != 2 || Quantile(v, 0) != 1 || Quantile(v, 1) != 4 || v[0] != 4 {
		t.Errorf("Median %d，Quantile %d %d %d，v %v", Median(v), Quantile(v, 0.5), Quantile(v, 0), Quantile(v, 1), v)
	}
	g := make([]byte, 0, 200)
	for i := 0; i < 100; i++ {
		g = append(g, 40, 200)
	}
	h := Histogram(g)
	if p := Percentile(h, 0.25); p != 40 {
		t.Errorf("25%% 分位 %d", p)
	}
	if th := Otsu(h); th <= 40 || th > 200 {
		t.Errorf("Otsu 阈值 %d 没把 40 和 200 分开", th)
	}
}
