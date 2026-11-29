package imageedit

// 两版对齐（M22-2，requirements 5.12"处理记录和版本对比""对齐"；client/BRIDGE.md"版本对比"）：一版的图 = 原图（转正后的全尺寸
// w×h）→ 旋转 → 纠斜（绕画布中心）→ 展平（只上下挪）→ 裁掉（cut 减去框的左上角；fill 不变尺寸），和 [Env.Render] 的几何一样。
// 同一张原图修出来的两版，图上的点都能按各自的参数换回原图、再换到另一版上，不用图像配准。
//
// 坐标是连续的：像素 (x, y) 占 [x, x+1) × [y, y+1)，像素中心是 (x + ½, y + ½)。各步的换算（和生成时取像素的位置一致）：
//   - 旋转（[rotate]）：90° 时原图的 (x, y) 到 (h − y, x)，180° 到 (w − x, h − y)，270° 到 (y, w − x)；
//   - 纠斜（[deskew]）：转过的图上的点 q 到 C + R·(q − C)，C 是画布中心，R = [[cos, −sin], [sin, cos]]（角度顺时针为正）；
//   - 展平（[dewarp]）：生成的图上的 (x, y) 取纠斜后的图上的 (x, y + D(x, y))，D 是网格在 (x/宽·(cols−1), y/高·(rows−1)) 处的
//     Catmull-Rom 插值（两端按直线延长）× 高 / 10000。反过来（纠斜后的图 → 展平后的图）按列解 y' + D(x, y') = y（牛顿法）；
//   - 裁掉：cut 减去框的左上角；fill 坐标不变。
//
// 这里用浮点（引擎生成时用定点数，差不到 0.1 像素）。

import (
	"math"
)

// Point 是连续坐标上的一个点。
type Point struct {
	X, Y float64
}

// Geometry 是一版的图和它的原图之间的几何（[NewGeometry]）。
type Geometry struct {
	w, h     int // 原图转正后的全尺寸
	rotate   int
	angle    float64
	cos, sin float64
	dewarp   *Dewarp
	crop     *Crop
	gw, gh   int // 旋转之后的尺寸（纠斜、展平不改）：settings 里框的坐标系
}

// NewGeometry 是按 st 从 w×h 的原图（转正后）生成的那一版的几何。
func NewGeometry(st Settings, w, h int) *Geometry {
	g := &Geometry{w: w, h: h, rotate: st.Rotate, angle: deskewAngle(st.Deskew), dewarp: st.Dewarp.clone()}
	if c := st.Crop; c != nil {
		cc := *c
		g.crop = &cc
	}
	if g.dewarp != nil && g.dewarp.zero() {
		g.dewarp = nil
	}
	rad := g.angle * math.Pi / 180
	g.sin, g.cos = math.Sincos(rad)
	g.gw, g.gh = GeometrySize(w, h, st.Rotate)
	return g
}

// Size 是这一版的图的尺寸（同 [Settings.OutputSize]）。
func (g *Geometry) Size() (int, int) {
	if c := g.crop; c != nil && c.Mode == CropCut {
		return c.W, c.H
	}
	return g.gw, g.gh
}

// OriginalSize 是原图转正后的尺寸。
func (g *Geometry) OriginalSize() (int, int) { return g.w, g.h }

// Dewarped：这一版展平过（叠着看只能大致对上）。
func (g *Geometry) Dewarped() bool { return g.dewarp != nil }

// SameFrame：两版 settings 的坐标系一样（同一张原图、转角、纠斜角、网格都一样；裁剪可以不同），框可以直接比、直接搬。
func (g *Geometry) SameFrame(o *Geometry) bool {
	return g.w == o.w && g.h == o.h && g.rotate == o.rotate && g.angle == o.angle && g.dewarp.same(o.dewarp)
}

// cutOffset 是裁掉的偏移（cut 时框的左上角，其余是 0）。
func (g *Geometry) cutOffset() (float64, float64) {
	if c := g.crop; c != nil && c.Mode == CropCut {
		return float64(c.X), float64(c.Y)
	}
	return 0, 0
}

// SettingsToOutput 把 settings 的坐标系（旋转、纠斜、展平之后的全尺寸）上的点换到这一版的图上（减去裁掉的偏移）。
func (g *Geometry) SettingsToOutput(v Point) Point {
	ox, oy := g.cutOffset()
	return Point{v.X - ox, v.Y - oy}
}

// OutputToSettings 是 [Geometry.SettingsToOutput] 的逆。
func (g *Geometry) OutputToSettings(o Point) Point {
	ox, oy := g.cutOffset()
	return Point{o.X + ox, o.Y + oy}
}

// inside：p 在 w×h 的图里。
func inside(p Point, w, h int) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < float64(w) && p.Y < float64(h)
}

// kept：settings 坐标系上的点 v 留在这一版里（没有裁掉、没有涂白）。
func (g *Geometry) kept(v Point) bool {
	if c := g.crop; c != nil {
		return v.X >= float64(c.X) && v.Y >= float64(c.Y) && v.X < float64(c.X+c.W) && v.Y < float64(c.Y+c.H)
	}
	return inside(v, g.gw, g.gh)
}

// SettingsToOriginal 把 settings 坐标系上的点换回原图（转正后）：展平（取纠斜后的图上的点）→ 纠斜的逆 → 旋转的逆。ok：这个点上
// 是原图的内容（展平、纠斜时没有取到图外补的白）。
func (g *Geometry) SettingsToOriginal(v Point) (Point, bool) {
	ok := inside(v, g.gw, g.gh)
	d := v
	if g.dewarp != nil {
		dy, _ := g.dewarpAt(v.X, v.Y)
		d.Y += dy
		ok = ok && inside(d, g.gw, g.gh)
	}
	q := g.unskew(d)
	ok = ok && inside(q, g.gw, g.gh)
	return g.unturn(q), ok
}

// OriginalToSettings 是 [Geometry.SettingsToOriginal] 的逆：旋转 → 纠斜 → 展平（按列反解）。ok：原图上的这个点在这一版的
// settings 坐标系里还在（没有转出画布、没有挪出图）。
func (g *Geometry) OriginalToSettings(p Point) (Point, bool) {
	ok := inside(p, g.w, g.h)
	d := g.skew(g.turn(p))
	ok = ok && inside(d, g.gw, g.gh)
	if g.dewarp != nil {
		d.Y = g.undewarp(d.X, d.Y)
		ok = ok && inside(d, g.gw, g.gh)
	}
	return d, ok
}

// ToOriginal 把这一版的图上的点换回原图。ok：这个点上是原图的内容（在图里、没涂白、不是纠斜和展平补的白）。
func (g *Geometry) ToOriginal(o Point) (Point, bool) {
	v := g.OutputToSettings(o)
	p, ok := g.SettingsToOriginal(v)
	return p, ok && g.kept(v)
}

// FromOriginal 把原图上的点换到这一版的图上。ok：这个点在这一版里还在（没裁掉、没涂白、没转出去、没挪出去）。
func (g *Geometry) FromOriginal(p Point) (Point, bool) {
	v, ok := g.OriginalToSettings(p)
	return g.SettingsToOutput(v), ok && g.kept(v)
}

// turn 是旋转（原图 w×h → 转过的 gw×gh）。
func (g *Geometry) turn(p Point) Point {
	w, h := float64(g.w), float64(g.h)
	switch g.rotate {
	case 90:
		return Point{h - p.Y, p.X}
	case 180:
		return Point{w - p.X, h - p.Y}
	case 270:
		return Point{p.Y, w - p.X}
	}
	return p
}

// unturn 是 turn 的逆。
func (g *Geometry) unturn(q Point) Point {
	w, h := float64(g.w), float64(g.h)
	switch g.rotate {
	case 90:
		return Point{q.Y, h - q.X}
	case 180:
		return Point{w - q.X, h - q.Y}
	case 270:
		return Point{w - q.Y, q.X}
	}
	return q
}

// skew 是纠斜：绕画布中心顺时针转 angle 度。
func (g *Geometry) skew(q Point) Point {
	if g.angle == 0 {
		return q
	}
	cx, cy := float64(g.gw)/2, float64(g.gh)/2
	dx, dy := q.X-cx, q.Y-cy
	return Point{cx + g.cos*dx - g.sin*dy, cy + g.sin*dx + g.cos*dy}
}

// unskew 是 skew 的逆。
func (g *Geometry) unskew(d Point) Point {
	if g.angle == 0 {
		return d
	}
	cx, cy := float64(g.gw)/2, float64(g.gh)/2
	dx, dy := d.X-cx, d.Y-cy
	return Point{cx + g.cos*dx + g.sin*dy, cy - g.sin*dx + g.cos*dy}
}

// dewarpAt 是网格在 settings 坐标系的 (x, y) 处的位移（像素，正数是取下面的）和它对 y 的导数。
func (g *Geometry) dewarpAt(x, y float64) (dy, ddy float64) {
	d := g.dewarp
	nx, wx, _ := catmullTaps(x/float64(g.gw)*float64(d.Cols-1), d.Cols)
	ny, wy, dwy := catmullTaps(y/float64(g.gh)*float64(d.Rows-1), d.Rows)
	var v, dv float64
	for j := 0; j < 4; j++ {
		if wy[j] == 0 && dwy[j] == 0 {
			continue
		}
		row := d.DY[ny[j]*d.Cols : (ny[j]+1)*d.Cols]
		var s float64
		for i := 0; i < 4; i++ {
			s += wx[i] * float64(row[nx[i]])
		}
		v += wy[j] * s
		dv += dwy[j] * s
	}
	k := float64(g.gh) / 10000
	return v * k, dv * float64(d.Rows-1) / float64(g.gh) * k
}

// undewarp 按列解 y' + D(x, y') = y（展平的逆，牛顿法；网格是平滑的，几步就收敛）。
func (g *Geometry) undewarp(x, y float64) float64 {
	dy, _ := g.dewarpAt(x, y)
	v := y - dy
	for i := 0; i < 20; i++ {
		dy, ddy := g.dewarpAt(x, v)
		f := v + dy - y
		if math.Abs(f) < 1e-6 {
			break
		}
		v -= f / max(1+ddy, 0.2) // 导数接近 0（网格折得很急）时步子不要太大
	}
	return v
}

// catmullTaps 是网格坐标 s（0 ≤ s ≤ nodes−1，超出的按两端算）上用到的 4 个网格点（下标已限制在网格内）、Catmull-Rom 的权重和
// 权重对 s 的导数。同 [dewarpTaps]：两端外面补的点按直线延长（p(−1) = 2p(0) − p(1)，p(nodes) = 2p(nodes−1) − p(nodes−2)），
// 折算到里面的点上。
func catmullTaps(s float64, nodes int) (idx [4]int, w, dw [4]float64) {
	s = min(max(s, 0), float64(nodes-1))
	k := min(int(s), nodes-2)
	t := s - float64(k)
	t2, t3 := t*t, t*t*t
	w = [4]float64{(-t3 + 2*t2 - t) / 2, (3*t3 - 5*t2 + 2) / 2, (-3*t3 + 4*t2 + t) / 2, (t3 - t2) / 2}
	dw = [4]float64{(-3*t2 + 4*t - 1) / 2, (9*t2 - 10*t) / 2, (-9*t2 + 8*t + 1) / 2, (3*t2 - 2*t) / 2}
	fold := func(v *[4]float64) {
		if k-1 < 0 {
			v[1] += 2 * v[0]
			v[2] -= v[0]
			v[0] = 0
		}
		if k+2 > nodes-1 {
			v[2] += 2 * v[3]
			v[1] -= v[3]
			v[3] = 0
		}
	}
	fold(&w)
	fold(&dw)
	for j := range idx {
		idx[j] = min(max(k-1+j, 0), nodes-1)
	}
	return idx, w, dw
}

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
func (t Affine) Apply(p Point) Point {
	return Point{t.A*p.X + t.C*p.Y + t.E, t.B*p.X + t.D*p.Y + t.F}
}

// Rotation 是变换的转角（度，顺时针为正，同 CSS 的 rotate；−180～180；按 10⁻⁶ 度取整）。
func (t Affine) Rotation() float64 {
	return roundTo(math.Atan2(t.B, t.A)*180/math.Pi, 1e-6)
}

// Align 是从 from 那一版的图到 to 那一版的图的换算（两版是同一张原图修出来的）：只有转角和平移（修图不缩放），不算展平的位移。
func Align(from, to *Geometry) Affine {
	at := func(x, y float64) Point { return to.rigidFromOriginal(from.rigidToOriginal(Point{x, y})) }
	o, ex, ey := at(0, 0), at(1, 0), at(0, 1)
	r := func(v float64) float64 { return roundTo(v, 1e-9) }
	return Affine{A: r(ex.X - o.X), B: r(ex.Y - o.Y), C: r(ey.X - o.X), D: r(ey.Y - o.Y), E: r(o.X), F: r(o.Y)}
}

// rigidToOriginal、rigidFromOriginal 同 [Geometry.ToOriginal]、[Geometry.FromOriginal]，但不算展平。
func (g *Geometry) rigidToOriginal(o Point) Point { return g.unturn(g.unskew(g.OutputToSettings(o))) }

func (g *Geometry) rigidFromOriginal(p Point) Point { return g.SettingsToOutput(g.skew(g.turn(p))) }

// roundTo 把 v 按 step 四舍五入（去掉浮点运算留下的 1e-17 之类的零头）。
func roundTo(v, step float64) float64 {
	r := math.Round(v/step) * step
	if r == 0 {
		return 0 // 不要 −0
	}
	return r
}
