package versions

// 两版的差异（requirements 5.12"处理记录和版本对比""差异"；client/BRIDGE.md"版本对比"的 imageops_diff）：同一张原图修出来的
// 两版，比字和痕迹，不比颜色深浅。
//  1. 两版都缩到同一个比例（大的那版约 diffPixels 个像素，宽高同比例；[DiffScale]），按灰度读（[LoadScaled]）；
//  2. 右边那版的每个像素中心按两版的几何（imageedit.Geometry，含展平的网格）换回原图、再换到左边那版上，在左边双线性取值：左边那版
//     "搬到"右边的坐标上。只比两版都有的部分：换不过去的（左边裁掉、涂白的，任一边纠斜、展平补的白，右边涂白的）两边都当白，
//     不算差异，边上再往里收 diffEdgeMM（插值带进了补的白；图边上扫描黑边的渐变带里，两版编码的细微差别会在阈值附近翻来翻去）；
//  3. 两边都按"黑白"的自动做法（binarize.threshold 0：按纸色归一 + 局部阈值，imageedit.AutoInk）分成墨和纸，整页去底色、调亮度
//     不会整页都是差异；
//  4. 右边是墨、左边 diffTolMM 以内是白纸的是"多了"，左边是墨、右边 diffTolMM 以内没有墨的是"少了"（笔画边缘、插值差一两个像素
//     不算）。"白纸"是既不算墨、按纸色归一后也不暗于 diffPaperLevel：左边就看得见的淡线、淡字被加深了（锐化、文字增强、黑白）不是
//     多出来的东西，不算（真实的长折页框选锐化后，表格里浅灰的细线变黑，原来报了 50 多处"多了"）。少了的不这样放宽：淡字
//     被拉浅到还隐约看得见（纸色的约 80%）也要报，"看看有没有丢字"。而且这个像素的灰度真的变了 diffToneMin 级以上（多了的右边
//     更深、少了的右边更浅）：局部阈值看周围，裁掉黑边后挨着的浅灰线（书口的页边）会从纸变成墨，灰度却没变，不算；
//  5. 同一种差异相隔不到 diffJoinMM 的并成一处，差异的像素合计不到 diffMinMM2 的不要，最多 diffMaxRegions 处（多了留面积大的），
//     从上到下、再从左到右；
//  6. 少了的：左边那些墨里最暗的 1/10 按纸色归一后还不暗于 diffFaintLevel（比纸暗得不多）是淡字迹（faint，"看看有没有丢字"）。
//     看的是缩小时每个像素覆盖的原图区域里最暗的（[DiffImage] 的 Dark）：细的深笔画（大图纸上的线）按面积平均缩小后变浅，最暗的不变。
//
// 毫米按调用方给的 DPI（右边那版的，没有按 300）和缩小的比例换算。逐像素的换算是浮点，比的结果只用来给人看，不要求逐字节稳定。

import (
	"cmp"
	"context"
	"math"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/internal/parallel"
	"doclite/imaging/raster"
)

// diffPixels 是比差异时大的那版缩到的像素数（约 400 万）。
const diffPixels = 4_000_000

const (
	diffTolMM      = 0.25 // 墨的位置差这么多毫米以内不算差异
	diffJoinMM     = 1.0  // 同一种差异相隔不到这么多毫米的并成一处
	diffMinMM2     = 1.0  // 差异的像素合计不到这么多平方毫米的不要
	diffEdgeMM     = 1.5  // 两版都有的部分往里收这么多毫米（0.3 时真实扫描件裁过的边上冒出没有记录的细条）
	diffToneMin    = 24   // 差异的像素灰度至少变这么多级（见第 4 步）
	diffPaperLevel = 216  // 按纸色归一后不暗于它（纸是 255，约 85%）、也不算墨的是白纸（"多了"要左边是白纸，见第 4 步）
	diffMaxRegions = 50
	// diffFaintLevel：少了的墨里最暗的 1/10 按纸色归一后不暗于它（纸是 255）的是淡字迹。
	diffFaintLevel = 140
)

// 差异的种类（Change.Kind）。
const (
	DiffMore = "more" // 右边比左边多了墨
	DiffLess = "less" // 右边比左边少了墨
)

// DiffScale 是两版（w1×h1、w2×h2，各自的全尺寸）比差异时共用的缩小比例：大的那版缩到约 diffPixels 个像素，不放大。
func DiffScale(w1, h1, w2, h2 int) float64 {
	px := max(int64(w1)*int64(h1), int64(w2)*int64(h2))
	if px <= diffPixels {
		return 1
	}
	return math.Sqrt(float64(diffPixels) / float64(px))
}

// DiffSize 是 w×h 按 scale（[DiffScale]）缩小后的尺寸（四舍五入，至少 1，不超过原尺寸）。
func DiffSize(w, h int, scale float64) (int, int) {
	if scale >= 1 {
		return w, h
	}
	return min(w, max(1, int(math.Round(float64(w)*scale)))), min(h, max(1, int(math.Round(float64(h)*scale))))
}

// DiffImage 是比差异用的一版的图（缩小后的灰度）：Img 按面积取平均（同预览的缩小），Dark 是每个像素覆盖的原图区域里最暗的。
type DiffImage struct {
	Img, Dark *raster.Raster
}

// ScaleForDiff 把灰度图 r 缩到 tw×th（不大于 r）：按面积取平均的一张和每个像素取覆盖区域里最暗的一张（不用缩小时两张都是 r）。客户端
// 从切块的一层缩到比差异的尺寸时也用它。
func ScaleForDiff(r *raster.Raster, tw, th int) DiffImage {
	tw, th = min(tw, r.W), min(th, r.H)
	return DiffImage{Img: raster.Downscale(r, tw, th), Dark: raster.DownscaleDarkest(r, tw, th)}
}

// LoadScaled 读 src 这一版的图、转成灰度、缩到 tw×th（不放大，同 [ScaleForDiff]；占的内存预算见 imageedit 的 Source.ScaledMemory）。
func LoadScaled(ctx context.Context, src *imageedit.Source, tw, th int) (DiffImage, error) {
	img, dark, err := src.LoadScaled(ctx, tw, th)
	if err != nil {
		return DiffImage{}, err
	}
	return DiffImage{Img: img, Dark: dark}, nil
}

// DiffMemory 是 [Diff] 在右边那版缩小后是 w×h 时另占的内存（字节）：两版的灰度、搬过来的左边（两张）、纸色归一后的亮度、墨、几张
// 掩码、分块的编号，每像素约 20 字节，×2 + 余量。
func DiffMemory(w, h int) int64 {
	return 2*20*int64(w)*int64(h) + 16<<20
}

// DiffSide 是比差异的一边：这一版的图按 [DiffScale] 缩小后的灰度（[DiffImage]，Ch 为 1；Dark 为 nil 时用 Img），Geo 是这一版的
// 几何（全尺寸）。
type DiffSide struct {
	DiffImage
	Geo *imageedit.Geometry
}

// Change 是一处差异：X、Y、W、H 是右边那版的全尺寸像素（包住这一处），Kind 是 DiffMore、DiffLess，Faint 是少了的淡字迹，
// Area 是差异的像素数（比的那个尺寸上）。
type Change struct {
	X, Y, W, H int
	Kind       string
	Faint      bool
	Area       int
}

// Changes 是 [Diff] 的结果：Regions 从上到下、再从左到右；Truncated 是超过 diffMaxRegions 处、只留了面积大的。
type Changes struct {
	Regions   []Change
	Truncated bool
}

// Diff 比两版（同一张原图修出来的）的差异（算法见文件开头）。dpi 是右边那版的 DPI（没有为 0，按 300）。
func Diff(left, right DiffSide, dpi int) Changes {
	g := newDiffGrid(left, right, dpi)
	p := g.moveLeft(left, right)
	more, less := g.changedInk(p)
	return g.changes(g.regions(p, more, less))
}

// diffGrid 是比的尺寸：右边那版缩小后是 rw×rh（全尺寸 row×roh），sxr、syr、sxl、syl 是两版各自缩小的比例，mm 是每毫米的像素数。
type diffGrid struct {
	rw, rh, row, roh   int
	sxr, syr, sxl, syl float64
	mm                 float64
}

func newDiffGrid(left, right DiffSide, dpi int) diffGrid {
	var g diffGrid
	g.rw, g.rh = right.Img.W, right.Img.H
	g.row, g.roh = right.Geo.Size()
	low, loh := left.Geo.Size()
	g.sxr, g.syr = float64(g.rw)/float64(g.row), float64(g.rh)/float64(g.roh)
	g.sxl, g.syl = float64(left.Img.W)/float64(low), float64(left.Img.H)/float64(loh)
	g.mm = imageedit.PxPerMM(dpi, (g.sxr+g.syr)/2)
	return g
}

// diffPlanes 是第 2 步的结果（右边的坐标上）：搬过来的左边（按面积平均的、最暗的）、右边的灰度，换不过去的都是白；valid 是换得过去的。
type diffPlanes struct {
	moved, movedDark, right []byte
	valid                   []bool
}

// moveLeft 是第 2 步：左边搬到右边的坐标上；换不过去的两边都当白。
func (g diffGrid) moveLeft(left, right DiffSide) diffPlanes {
	R, L := right.Img, left.Img
	rw, rh := g.rw, g.rh
	n := rw * rh
	LD := left.Dark
	if LD == nil {
		LD = L
	}
	p := diffPlanes{moved: make([]byte, n), movedDark: make([]byte, n), right: make([]byte, n), valid: make([]bool, n)}
	parallel.For(rh, parallel.MinRows, func(y0, y1 int) {
		for v := y0; v < y1; v++ {
			for u := 0; u < rw; u++ {
				i := v*rw + u
				p.moved[i], p.movedDark[i], p.right[i] = 255, 255, 255
				o, ok := right.Geo.ToOriginal(imageedit.Point{X: (float64(u) + 0.5) / g.sxr, Y: (float64(v) + 0.5) / g.syr})
				if !ok {
					continue
				}
				q, ok := left.Geo.FromOriginal(o)
				if !ok {
					continue
				}
				p.moved[i] = bilinearGray(L, q.X*g.sxl-0.5, q.Y*g.syl-0.5)
				p.movedDark[i] = darkestGray(LD, q.X*g.sxl-0.5, q.Y*g.syl-0.5)
				p.right[i] = R.Pix[i]
				p.valid[i] = true
			}
		}
	})
	return p
}

// changedInk 是第 3、4 步：两边都按自动黑白分成墨和纸；右边有墨、左边附近是白纸的是多了，左边有墨、右边附近没有墨的是少了
// （两版不都有的、挨着边的不比）。
func (g diffGrid) changedInk(p diffPlanes) (more, less []bool) {
	rw, rh, mm := g.rw, g.rh, g.mm
	edge := max(1, int(math.Round(diffEdgeMM*mm)))
	inner := dilateMask(invertMask(p.valid), rw, rh, edge) // true：不比的（两版不都有，或挨着边）

	inkL, normL := imageedit.AutoInk(p.moved, rw, rh, mm)
	inkR, _ := imageedit.AutoInk(p.right, rw, rh, mm)

	tol := max(1, int(math.Round(diffTolMM*mm)))
	nearL, nearR := dilateMask(marks(inkL, normL), rw, rh, tol), dilateMask(inkR, rw, rh, tol)
	more, less = make([]bool, rw*rh), make([]bool, rw*rh)
	for i := range more {
		if inner[i] {
			continue
		}
		tone := int(p.moved[i]) - int(p.right[i]) // 正的：右边更深
		more[i] = inkR[i] && !nearL[i] && tone >= diffToneMin
		less[i] = inkL[i] && !nearR[i] && -tone >= diffToneMin
	}
	return more, less
}

// diffRegion 是比的尺寸上找到的一处差异。
type diffRegion struct {
	Change
	x0, y0, x1, y1 int // 比的尺寸上的外接框（含）
	label          int32
}

// regions 是第 5、6 步：并成一处，太小的不要；少了的再看是不是淡字迹。
func (g diffGrid) regions(p diffPlanes, more, less []bool) []diffRegion {
	rw, rh, mm := g.rw, g.rh, g.mm
	join := max(1, int(math.Round(diffJoinMM*mm/2)))
	minArea := max(1, int(math.Round(diffMinMM2*mm*mm)))
	labels := make([]int32, rw*rh)
	var all []diffRegion
	add := func(kind string, mask []bool) {
		for _, c := range components(mask, rw, rh, join, labels) {
			if c.area >= minArea {
				all = append(all, diffRegion{Change{Kind: kind, Area: c.area}, c.x0, c.y0, c.x1, c.y1, c.label})
			}
		}
	}
	add(DiffMore, more)
	add(DiffLess, less) // 之后 labels 是少了的那些块的编号
	keep := map[int32]bool{}
	for _, f := range all {
		if f.Kind == DiffLess {
			keep[f.label] = true
		}
	}
	var faint map[int32]bool
	if len(keep) > 0 {
		faint = faintLabels(keep, labels, less, imageedit.PaperNorm(&raster.Raster{W: rw, H: rh, Ch: 1, Pix: p.movedDark}, mm))
	}
	for i := range all {
		all[i].Faint = all[i].Kind == DiffLess && faint[all[i].label]
	}
	return all
}

// changes 留最多 diffMaxRegions 处（多了留面积大的），框换回右边那版的全尺寸，从上到下、再从左到右排。
func (g diffGrid) changes(all []diffRegion) Changes {
	var out Changes
	if len(all) > diffMaxRegions {
		slices.SortStableFunc(all, func(a, b diffRegion) int { return cmp.Compare(b.Area, a.Area) })
		all, out.Truncated = all[:diffMaxRegions], true
	}
	for _, f := range all {
		r := f.Change
		x0 := max(0, int(math.Floor(float64(f.x0)/g.sxr)))
		y0 := max(0, int(math.Floor(float64(f.y0)/g.syr)))
		x1 := min(g.row, int(math.Ceil(float64(f.x1+1)/g.sxr)))
		y1 := min(g.roh, int(math.Ceil(float64(f.y1+1)/g.syr)))
		r.X, r.Y, r.W, r.H = x0, y0, max(1, x1-x0), max(1, y1-y0)
		out.Regions = append(out.Regions, r)
	}
	slices.SortStableFunc(out.Regions, func(a, b Change) int { return cmp.Or(cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X)) })
	return out
}

// bilinearGray 是灰度图 r 在像素下标坐标 (x, y)（像素中心是整数）处的双线性插值，图外按边上的像素。
func bilinearGray(r *raster.Raster, x, y float64) byte {
	x = min(max(x, 0), float64(r.W-1))
	y = min(max(y, 0), float64(r.H-1))
	ix, iy := int(x), int(y)
	fx, fy := x-float64(ix), y-float64(iy)
	ix1, iy1 := min(ix+1, r.W-1), min(iy+1, r.H-1)
	p := r.Pix
	top := float64(p[iy*r.W+ix])*(1-fx) + float64(p[iy*r.W+ix1])*fx
	bot := float64(p[iy1*r.W+ix])*(1-fx) + float64(p[iy1*r.W+ix1])*fx
	return byte(math.Round(top*(1-fy) + bot*fy))
}

// darkestGray 是灰度图 r 在 (x, y)（同 [bilinearGray]）周围四个像素里最暗的。
func darkestGray(r *raster.Raster, x, y float64) byte {
	x = min(max(x, 0), float64(r.W-1))
	y = min(max(y, 0), float64(r.H-1))
	ix, iy := int(x), int(y)
	ix1, iy1 := min(ix+1, r.W-1), min(iy+1, r.H-1)
	p := r.Pix
	return min(p[iy*r.W+ix], p[iy*r.W+ix1], p[iy1*r.W+ix], p[iy1*r.W+ix1])
}

// marks 是看得见痕迹的像素：墨，或按纸色归一后暗于 diffPaperLevel 的（淡线、淡字）。
func marks(ink []bool, norm []byte) []bool {
	out := make([]bool, len(ink))
	for i, v := range ink {
		out[i] = v || norm[i] < diffPaperLevel
	}
	return out
}

func invertMask(m []bool) []bool {
	out := make([]bool, len(m))
	for i, v := range m {
		out[i] = !v
	}
	return out
}

// dilateMask 是 m（w×h）按 (2r+1)×(2r+1) 的方块膨胀：先横着、再竖着，每个方向按滑动的计数。
func dilateMask(m []bool, w, h, r int) []bool {
	tmp := make([]bool, len(m))
	parallel.For(h, parallel.MinRows, func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row, dst := m[y*w:(y+1)*w], tmp[y*w:(y+1)*w]
			cnt := 0
			for x := 0; x < min(r, w); x++ {
				if row[x] {
					cnt++
				}
			}
			for x := 0; x < w; x++ {
				if x+r < w && row[x+r] {
					cnt++
				}
				if x-r-1 >= 0 && row[x-r-1] {
					cnt--
				}
				dst[x] = cnt > 0
			}
		}
	})
	out := make([]bool, len(m))
	cols := make([]int, w)
	for y := 0; y < min(r, h); y++ {
		for x := 0; x < w; x++ {
			if tmp[y*w+x] {
				cols[x]++
			}
		}
	}
	for y := 0; y < h; y++ {
		if y+r < h {
			for x, v := range tmp[(y+r)*w : (y+r+1)*w] {
				if v {
					cols[x]++
				}
			}
		}
		if y-r-1 >= 0 {
			for x, v := range tmp[(y-r-1)*w : (y-r)*w] {
				if v {
					cols[x]--
				}
			}
		}
		for x, c := range cols {
			out[y*w+x] = c > 0
		}
	}
	return out
}

// diffComponent 是 [components] 找到的一块。
type diffComponent struct {
	label          int32
	area           int
	x0, y0, x1, y1 int
}

// components 把 m 按 join 膨胀之后的 8 连通分块（相隔不到 2·join 的并成一块），每块数 m 里的像素（面积、外接框）。labels 写每个
// 像素所在块的编号（1 起；不在任何块里是 0），没有 m 的像素的块不给。
func components(m []bool, w, h, join int, labels []int32) []diffComponent {
	grown := dilateMask(m, w, h, join)
	clear(labels)
	var out []diffComponent
	fresh := func(label int32) diffComponent { return diffComponent{label: label, x0: w, y0: h, x1: -1, y1: -1} }
	c := fresh(1)
	raster.EachBlob(grown, w, h, func(i int) {
		labels[i] = c.label
		if m[i] {
			x, y := i%w, i/w
			c.area++
			c.x0, c.y0, c.x1, c.y1 = min(c.x0, x), min(c.y0, y), max(c.x1, x), max(c.y1, y)
		}
	}, func(raster.Blob) bool {
		if c.area > 0 {
			out = append(out, c)
		}
		c = fresh(c.label + 1)
		return true
	})
	return out
}

// faintLabels 看 keep 里的每块（少了的）淡不淡：块里 m 的像素按 norm 的直方图，最暗的 1/10 不暗于 diffFaintLevel 的是淡的。
func faintLabels(keep map[int32]bool, labels []int32, m []bool, norm []byte) map[int32]bool {
	hist := map[int32]*[256]int{}
	for l := range keep {
		hist[l] = new([256]int)
	}
	for i, v := range m {
		if !v {
			continue
		}
		if hp := hist[labels[i]]; hp != nil {
			hp[norm[i]]++
		}
	}
	out := map[int32]bool{}
	for l, hp := range hist {
		total := 0
		for _, c := range hp {
			total += c
		}
		acc := 0
		for v, c := range hp {
			if acc += c; acc*10 >= total {
				out[l] = v >= diffFaintLevel
				break
			}
		}
	}
	return out
}
