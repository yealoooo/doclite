package versions

// 两版对齐（requirements 5.12"处理记录和版本对比""对齐"；client/BRIDGE.md"版本对比"）：两版都按各自的几何（imageedit.Geometry）
// 换回原图、再换到另一版上，不用图像配准。

import (
	"math"

	"doclite/imaging/imageedit"
)

// Affine 是一个仿射变换：x' = A·x + C·y + E，y' = B·x + D·y + F（同 CSS 的 matrix(a, b, c, d, e, f)）。
type Affine struct {
	A float64 `json:"a"`
	B float64 `json:"b"`
	C float64 `json:"c"`
	D float64 `json:"d"`
	E float64 `json:"e"`
	F float64 `json:"f"`
}

// Apply 是 p 经过这个变换的位置。
func (t Affine) Apply(p imageedit.Point) imageedit.Point {
	return imageedit.Point{X: t.A*p.X + t.C*p.Y + t.E, Y: t.B*p.X + t.D*p.Y + t.F}
}

// Rotation 是变换的转角（度，顺时针为正，同 CSS 的 rotate；−180～180；按 10⁻⁶ 度取整）。
func (t Affine) Rotation() float64 {
	return roundTo(math.Atan2(t.B, t.A)*180/math.Pi, 1e-6)
}

// align 是从 from 那一版的图到 to 那一版的图的换算（两版是同一张原图修出来的）：只有转角和平移（修图不缩放），不算展平的位移。
func align(from, to *imageedit.Geometry) Affine {
	at := func(x, y float64) imageedit.Point {
		return to.RigidFromOriginal(from.RigidToOriginal(imageedit.Point{X: x, Y: y}))
	}
	o, ex, ey := at(0, 0), at(1, 0), at(0, 1)
	r := func(v float64) float64 { return roundTo(v, 1e-9) }
	return Affine{A: r(ex.X - o.X), B: r(ex.Y - o.Y), C: r(ey.X - o.X), D: r(ey.Y - o.Y), E: r(o.X), F: r(o.Y)}
}

// roundTo 把 v 按 step 四舍五入（去掉浮点运算留下的 1e-17 之类的零头）。
func roundTo(v, step float64) float64 {
	r := math.Round(v/step) * step
	if r == 0 {
		return 0 // 不要 −0
	}
	return r
}
