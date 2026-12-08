package raster

import "math"

// Box 是一个整数像素的框（x、y 是左上角，W、H > 0）。坐标系看用在哪：settings 里的章框、照片框是原图按文件里的方向转正后的
// 全尺寸像素；操作列表里的框是做这一步时用户看到的那张图上的像素。
type Box struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// TextBox 是文字检测模型找到的一块字（一般是一行）：一个旋转矩形，四个角按左上、右上、右下、左下排，坐标是检测的那张图上的
// 像素；Score 是框里的平均概率（0～1）。
type TextBox struct {
	Pts   [4][2]float64
	Score float64
}

// Scale 把框换到另一个分辨率：x 乘 sx、y 乘 sy（比如缩小图上的框换到全尺寸：sx = 全宽 ÷ 缩小图的宽）。
func (b TextBox) Scale(sx, sy float64) TextBox {
	for i := range b.Pts {
		b.Pts[i][0] *= sx
		b.Pts[i][1] *= sy
	}
	return b
}

// Bounds 是框的外接矩形 [x0, x1]×[y0, y1]。
func (b TextBox) Bounds() (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range b.Pts {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return x0, y0, x1, y1
}

// Sides 是框的长边、短边的长度，和长边的方向（度，(−90, 90]，y 向下：正数是往右下斜）。
func (b TextBox) Sides() (long, short, deg float64) {
	ax, ay := b.Pts[1][0]-b.Pts[0][0], b.Pts[1][1]-b.Pts[0][1]
	bx, by := b.Pts[2][0]-b.Pts[1][0], b.Pts[2][1]-b.Pts[1][1]
	la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
	dx, dy := ax, ay
	if lb > la {
		la, lb, dx, dy = lb, la, bx, by
	}
	deg = math.Atan2(dy, dx) * 180 / math.Pi
	if deg <= -90 {
		deg += 180
	} else if deg > 90 {
		deg -= 180
	}
	return la, lb, deg
}
