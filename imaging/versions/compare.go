package versions

// 版本对比（requirements 5.12"处理记录和版本对比"；约定见 client/BRIDGE.md"版本对比"的 CompareInfo、CompareDiff）：两版怎么
// 对齐、中间每一版的几步画在两边的哪里（[Compare]），差异每处可能是哪一步（[Explain]）。几何在 imageedit（[imageedit.Geometry]），
// 按像素比在 [versions.Diff]。

import (
	"math"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/raster"
)

// CompareInfo 是 imageops_compare 的结果。
type CompareInfo struct {
	Left        CompareSide    `json:"left"`
	Right       CompareSide    `json:"right"`
	Aligned     bool           `json:"aligned"`
	Transform   *Affine        `json:"transform"`
	Rotation    *float64       `json:"rotation"`
	Approximate bool           `json:"approximate"`
	Versions    []VersionSteps `json:"versions"`

	left, right *verInfo
}

// CompareSide 是对比的一边。
type CompareSide struct {
	SnapshotID string `json:"snapshot_id"`
	VersionNo  int64  `json:"version_no"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

// StepMarks 是一步的位置画在左边那版、右边那版上。
type StepMarks struct {
	Left  []Mark `json:"left"`
	Right []Mark `json:"right"`
}

// Mark 是图上的一个位置（那一版的全尺寸像素，连续坐标）。
type Mark struct {
	Shape   string       `json:"shape"`
	Removed bool         `json:"removed"`
	Points  [][2]float64 `json:"points"`
	Cols    int          `json:"cols,omitempty"`
	Rows    int          `json:"rows,omitempty"`
}

// Mark.Shape 的取值。
const (
	ShapeBox     = "box"
	ShapePolygon = "polygon"
	ShapeKeep    = "keep"
	ShapeGrid    = "grid"
)

// Compare 是 left、right 两版（snapshot_id，可以一样、左边可以比右边新）怎么对齐，中间每一版（版本号在两者之间，不含小的、含大的）
// 的几步和位置。不是这一页的版本时返回 [ErrVersionNotFound]，参数读不了时同 [History]。
func Compare(versions []Version, left, right string) (*CompareInfo, error) {
	pv, err := loadVersions(versions)
	if err != nil {
		return nil, err
	}
	l, r := pv.byID[left], pv.byID[right]
	if l == nil || r == nil {
		return nil, ErrVersionNotFound
	}
	out := &CompareInfo{Left: compareSide(l), Right: compareSide(r), Versions: []VersionSteps{}, left: l, right: r}
	if l.base == r.base && l.geo != nil && r.geo != nil {
		out.Aligned = true
		t := align(l.geo, r.geo)
		rot := t.Rotation()
		out.Transform, out.Rotation = &t, &rot
		out.Approximate = l.geo.Dewarped() || r.geo.Dewarped()
	}
	lo, hi := min(l.VersionNo, r.VersionNo), max(l.VersionNo, r.VersionNo)
	sides := &markSides{left: l, right: r}
	for _, v := range pv.list {
		if v.VersionNo > lo && v.VersionNo <= hi {
			out.Versions = append(out.Versions, pv.versionSteps(v, sides))
		}
	}
	return out, nil
}

func compareSide(v *verInfo) CompareSide {
	s := CompareSide{SnapshotID: v.SnapshotID, VersionNo: v.VersionNo, Width: v.Width, Height: v.Height}
	if (s.Width <= 0 || s.Height <= 0) && v.geo != nil {
		s.Width, s.Height = v.geo.Size()
	}
	return s
}

// Geometries 是两版的几何（比差异用；不是 Aligned 时可能为 nil）。
func (c *CompareInfo) Geometries() (left, right *imageedit.Geometry) { return c.left.geo, c.right.geo }

// markSource 是一步的一个位置，还没换到两边：settings 坐标系（geo 那一版的；不知道几何时 geo 为 nil，换不过去）上的框、裁剪留下的
// 部分、网格，或原图坐标的框（original）。
type markSource struct {
	shape    string // ShapeBox、ShapeKeep、ShapeGrid
	removed  bool
	original bool
	geo      *imageedit.Geometry
	box      [4]float64 // x0, y0, x1, y1
	grid     *imageedit.Dewarp
	gw, gh   int // 网格铺满的图（settings 坐标系）的尺寸
}

// 这几个由 history.go 的 compareGroup 用：f 是这个位置所在的那一版（参数、几何）。
func settingsBox(f frame, e imageedit.EraseBox, removed bool) markSource {
	return markSource{shape: ShapeBox, removed: removed, geo: f.geo,
		box: [4]float64{float64(e.X), float64(e.Y), float64(e.X + e.W), float64(e.Y + e.H)}}
}

func keepMark(f frame, c *imageedit.Crop, removed bool) markSource {
	return markSource{shape: ShapeKeep, removed: removed, geo: f.geo,
		box: [4]float64{float64(c.X), float64(c.Y), float64(c.X + c.W), float64(c.Y + c.H)}}
}

func gridMark(f frame, removed bool) markSource {
	gw, gh := imageedit.GeometrySize(f.w, f.h, f.st.Rotate)
	return markSource{shape: ShapeGrid, removed: removed, geo: f.geo, grid: f.st.Dewarp, gw: gw, gh: gh}
}

func originalBox(b raster.Box, removed bool) markSource {
	return markSource{shape: ShapeBox, removed: removed, original: true,
		box: [4]float64{float64(b.X), float64(b.Y), float64(b.X + b.W), float64(b.Y + b.H)}}
}

// markSides 是对比的两版：位置换到它们上面。
type markSides struct {
	left, right *verInfo
}

// place 把一步的位置换到两边（不是同一张原图、不知道几何的一边是空的）。base 是这一步所在的那一版的原图。
func (s *markSides) place(ms []markSource, base string) *StepMarks {
	out := &StepMarks{Left: []Mark{}, Right: []Mark{}}
	for _, m := range ms {
		if mk, ok := m.to(base, s.left); ok {
			out.Left = append(out.Left, mk)
		}
		if mk, ok := m.to(base, s.right); ok {
			out.Right = append(out.Right, mk)
		}
	}
	return out
}

// to 把原图是 base 的位置换到 t 那一版的图上；换不过去（不是同一张原图、不知道几何）、整个在图外、裁剪整张都留下时 ok 为 false。
func (m markSource) to(base string, t *verInfo) (Mark, bool) {
	if t.geo == nil || base != t.base {
		return Mark{}, false
	}
	return m.on(t.geo)
}

// on 把位置换到几何是 tg 的那一版的图上（同一张原图）；换不过去（不知道这个位置的几何）、整个在图外、裁剪整张都留下时 ok 为 false。
func (m markSource) on(tg *imageedit.Geometry) (Mark, bool) {
	if !m.original && m.geo == nil {
		return Mark{}, false
	}
	conv := func(x, y float64) [2]float64 {
		p := imageedit.Point{X: x, Y: y}
		var o imageedit.Point
		switch {
		case m.original:
			o, _ = tg.FromOriginal(p)
		case m.geo.SameFrame(tg):
			o = tg.SettingsToOutput(p)
		default:
			q, _ := m.geo.SettingsToOriginal(p)
			o, _ = tg.FromOriginal(q)
		}
		return [2]float64{round2(o.X), round2(o.Y)}
	}
	w, h := tg.Size()
	var mk Mark
	switch m.shape {
	case ShapeGrid:
		d := m.grid
		mk = Mark{Shape: ShapeGrid, Removed: m.removed, Cols: d.Cols, Rows: d.Rows}
		for j := 0; j < d.Rows; j++ {
			for i := 0; i < d.Cols; i++ {
				mk.Points = append(mk.Points, conv(float64(i*m.gw)/float64(d.Cols-1), float64(j*m.gh)/float64(d.Rows-1)))
			}
		}
	default:
		b := m.box
		c := [][2]float64{conv(b[0], b[1]), conv(b[2], b[1]), conv(b[2], b[3]), conv(b[0], b[3])}
		mk = Mark{Shape: m.shape, Removed: m.removed, Points: c}
		if m.shape == ShapeKeep {
			if covers(c, float64(w), float64(h)) {
				return Mark{}, false // 整张都留下
			}
		} else if axisAligned(c) {
			x0, y0, x1, y1 := bounds(c)
			mk.Shape, mk.Points = ShapeBox, [][2]float64{{x0, y0}, {x1, y1}}
		} else {
			mk.Shape = ShapePolygon
		}
	}
	x0, y0, x1, y1 := bounds(mk.Points)
	if x1 <= 0 || y1 <= 0 || x0 >= float64(w) || y0 >= float64(h) {
		return Mark{}, false // 整个在图外
	}
	return mk, true
}

func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

func bounds(pts [][2]float64) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	return x0, y0, x1, y1
}

// axisAligned：四个角围成的是横平竖直的框（每条边要么横、要么竖）。
func axisAligned(c [][2]float64) bool {
	const eps = 0.02
	for i := range c {
		a, b := c[i], c[(i+1)%len(c)]
		if math.Abs(a[0]-b[0]) > eps && math.Abs(a[1]-b[1]) > eps {
			return false
		}
	}
	return true
}

// covers：凸四边形 c 盖住了整张 w×h 的图（四个角都在里面，差半个像素以内也算）。
func covers(c [][2]float64, w, h float64) bool {
	for _, p := range [][2]float64{{0, 0}, {w, 0}, {w, h}, {0, h}} {
		if !insideConvex(c, p, 0.5) {
			return false
		}
	}
	return true
}

// insideConvex：p 在凸多边形 c 里（或离边不到 tol）。
func insideConvex(c [][2]float64, p [2]float64, tol float64) bool {
	sign := 0.0
	for i := range c {
		a, b := c[i], c[(i+1)%len(c)]
		ex, ey := b[0]-a[0], b[1]-a[1]
		l := math.Hypot(ex, ey)
		if l == 0 {
			continue
		}
		d := (ex*(p[1]-a[1]) - ey*(p[0]-a[0])) / l // 到这条边的有向距离
		if math.Abs(d) <= tol {
			continue
		}
		if sign == 0 {
			sign = math.Copysign(1, d)
		} else if math.Copysign(1, d) != sign {
			return false
		}
	}
	return true
}

// ---- 差异 ----

// CompareDiff 是 imageops_diff 的结果（ElapsedMS、Cached 由调用方填）。
type CompareDiff struct {
	Regions   []DiffRegion `json:"regions"`
	More      int          `json:"more"`
	Less      int          `json:"less"`
	Truncated bool         `json:"truncated"`
	Quiet     []StepRef    `json:"quiet"`
	ElapsedMS int64        `json:"elapsed_ms"`
	Cached    bool         `json:"cached"`
}

// DiffRegion 是一处差异（右边那版的像素）。
type DiffRegion struct {
	X         int      `json:"x"`
	Y         int      `json:"y"`
	W         int      `json:"w"`
	H         int      `json:"h"`
	Kind      string   `json:"kind"`
	Cause     *StepRef `json:"cause"`
	CausePage bool     `json:"cause_page"`
	Faint     bool     `json:"faint"`
}

// StepRef 是哪一版的哪一步。
type StepRef struct {
	VersionNo int64  `json:"version_no"`
	Type      string `json:"type"`
}

// quietTypes 是不在图上标的几步（摆正、裁边的）；整页的（pageTypes）也不标。
var quietTypes = map[string]bool{imageops.TypeRotate: true, imageops.TypeOrient: true, imageops.TypeDeskew: true, imageops.TypeDeskewBy: true, imageops.TypeCrop: true,
	imageops.TypeCropAuto: true, imageops.TypeDewarp: true}

// Explain 给 [versions.Diff] 找到的每处差异配上可能是哪一步（BRIDGE.md）：右边那版上位置（框、斜的框）和这一处重叠的那一步（几步
// 都重叠时取最后一版的最后一步）；没有就取整页的那一步（最后一版的最后一个）；都没有为 null。只看参数变了的几步。另列出不在图上标的
// 几步（quiet）。
func Explain(info *CompareInfo, found Changes) *CompareDiff {
	out := &CompareDiff{Regions: []DiffRegion{}, Quiet: []StepRef{}, Truncated: found.Truncated}
	var page *StepRef
	for _, v := range info.Versions {
		for _, s := range v.Steps {
			if s.Change == ChangeNone {
				continue
			}
			ref := &StepRef{VersionNo: v.VersionNo, Type: s.Type}
			if s.Page {
				page = ref
			}
			if s.Page || quietTypes[s.Type] {
				out.Quiet = append(out.Quiet, *ref)
			}
		}
	}
	for _, r := range found.Regions {
		d := DiffRegion{X: r.X, Y: r.Y, W: r.W, H: r.H, Kind: r.Kind, Faint: r.Faint}
		x0, y0, x1, y1 := float64(r.X), float64(r.Y), float64(r.X+r.W), float64(r.Y+r.H)
		for _, v := range info.Versions {
			for _, s := range v.Steps {
				if s.Change == ChangeNone || s.Marks == nil {
					continue
				}
				for _, m := range s.Marks.Right {
					if (m.Shape == ShapeBox || m.Shape == ShapePolygon) && overlapsRect(m, x0, y0, x1, y1) {
						d.Cause = &StepRef{VersionNo: v.VersionNo, Type: s.Type}
						break
					}
				}
			}
		}
		if d.Cause == nil && page != nil {
			ref := *page
			d.Cause, d.CausePage = &ref, true
		}
		if d.Kind == DiffMore {
			out.More++
		} else {
			out.Less++
		}
		out.Regions = append(out.Regions, d)
	}
	return out
}

// overlapsRect：框或斜的框 m 和 [x0, x1)×[y0, y1) 有重叠（分离轴：两个方向和多边形每条边的法向上投影都重叠）。
func overlapsRect(m Mark, x0, y0, x1, y1 float64) bool {
	pts := m.Points
	if m.Shape == ShapeBox {
		a, b := pts[0], pts[1]
		pts = [][2]float64{a, {b[0], a[1]}, b, {a[0], b[1]}}
	}
	rect := [][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	axes := [][2]float64{{1, 0}, {0, 1}}
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		axes = append(axes, [2]float64{a[1] - b[1], b[0] - a[0]})
	}
	project := func(ps [][2]float64, ax [2]float64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for _, p := range ps {
			v := p[0]*ax[0] + p[1]*ax[1]
			lo, hi = min(lo, v), max(hi, v)
		}
		return lo, hi
	}
	for _, ax := range axes {
		if ax == [2]float64{} {
			continue
		}
		alo, ahi := project(pts, ax)
		blo, bhi := project(rect, ax)
		if ahi <= blo || bhi <= alo {
			return false
		}
	}
	return true
}
