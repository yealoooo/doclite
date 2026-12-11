package ocr

import (
	"fmt"
	"math"

	"doclite/imaging/internal/textdet"
	"doclite/imaging/raster"
)

// 检测：图按 [Engine.detScale] 缩小、转到框架里，送进检测模型。A4 这样的页整张一次；比 A4（300 dpi）大的图（A3、图纸、长条的
// 表）不再往小缩（字会太小认不出），按同样的比例缩，太大的分成边长 DetLongEdge 的块（相邻的重叠 detOverlap）一块块检测，被块边
// 切开的行再并起来（[mergeTiles]）。每块的大小有上限，所以检测的内存、一次推理的时间和图多大无关。

// dbParams 是检测的 DB 后处理参数（同 PaddleOCR 3.x 的 OCR 管线默认：0.3 / 0.6 / 1.5；模型 yml 里的是 0.2 / 0.45 / 1.4）。
var dbParams = textdet.Params{Thresh: 0.3, BoxThresh: 0.6, Unclip: 1.5, MaxBoxes: 3000}

const (
	// detRefLongEdge：A4 按 300 dpi 扫的长边。缩小的比例不小于 DetLongEdge / detRefLongEdge（比 A4 大的图按 A4 的比例缩）。
	detRefLongEdge = 3508
	// detOverlap：分块时相邻两块至少重叠这么多像素（检测的尺度上；一个字、几个字的短行整个落在重叠里，长行被切开后两边的框在
	// 重叠里相交，并得起来）。
	detOverlap = 192
	// detWholeFactor：缩小后的图面积不超过 DetLongEdge² × 它、长边不超过 DetLongEdge × 它时整张一次（A3 是 A4 的两倍）。
	detWholeFactor = 2
)

// detScale 是检测时 w×h（框架里）的图缩小的比例：长边缩到 DetLongEdge，但不小于 DetLongEdge / detRefLongEdge，不放大。
func (e *Engine) detScale(w, h int) float64 {
	edge := float64(e.opt.DetLongEdge)
	return min(1, max(edge/float64(max(w, h)), edge/detRefLongEdge))
}

// span 是一维上的一段 [at, at+n)。
type span struct{ at, n int }

// tileSpans 把长度 n 分成每段最长 size、相邻至少重叠 overlap 的几段（均匀排开；n 不超过 size 时一段）。
func tileSpans(n, size, overlap int) []span {
	if n <= size {
		return []span{{0, n}}
	}
	k := int(math.Ceil(float64(n-overlap) / float64(size-overlap)))
	out := make([]span, k)
	step := float64(n-size) / float64(k-1)
	for i := range out {
		out[i] = span{int(math.Round(float64(i) * step)), size}
	}
	return out
}

// tileBox 是在一块上找到的行（四个角是缩小后整张图的坐标）和它是第几块。
type tileBox struct {
	q     quad
	tile  int
	score float64
}

// detect 在框架 rot 里检测 img 上的行，框的四个点换回 img 的坐标（没排序）。
func (e *Engine) detect(img *raster.Raster, rot int) ([]quad, error) {
	fw, fh := frameSize(img.W, img.H, rot)
	s := e.detScale(fw, fh)
	sw, sh := max(1, int(math.Round(float64(fw)*s))), max(1, int(math.Round(float64(fh)*s)))
	uw, uh := frameSize(sw, sh, rot) // 不转时的尺寸
	small := raster.Rotate(raster.Downscale(img, min(uw, img.W), min(uh, img.H)), rot)
	edge := e.opt.DetLongEdge
	xs, ys := []span{{0, small.W}}, []span{{0, small.H}}
	if small.W*small.H > detWholeFactor*edge*edge || max(small.W, small.H) > detWholeFactor*edge {
		xs, ys = tileSpans(small.W, edge, detOverlap), tileSpans(small.H, edge, detOverlap)
	}
	var all []tileBox
	for _, ty := range ys {
		for _, tx := range xs {
			boxes, err := e.detectTile(crop(small, tx, ty))
			if err != nil {
				return nil, err
			}
			for _, b := range boxes {
				var q quad
				for k, p := range b.Pts {
					q[k] = [2]float64{p[0] + float64(tx.at), p[1] + float64(ty.at)}
				}
				all = append(all, tileBox{q: q, tile: tileIndex(tx, ty), score: b.Score})
			}
		}
	}
	if len(xs)*len(ys) > 1 {
		all = mergeTiles(all)
	}
	sx, sy := float64(fw)/float64(small.W), float64(fh)/float64(small.H)
	out := make([]quad, len(all))
	for i, b := range all {
		for k, p := range b.q {
			out[i][k] = fromFrame([2]float64{p[0] * sx, p[1] * sy}, rot, img.W, img.H)
		}
	}
	return out, nil
}

// tileIndex 是一块的编号（左上角的位置，同一块唯一）。
func tileIndex(x, y span) int { return y.at<<20 | x.at }

// crop 是 r 的一块（整张时就是 r）。
func crop(r *raster.Raster, x, y span) *raster.Raster {
	if x.at == 0 && y.at == 0 && x.n == r.W && y.n == r.H {
		return r
	}
	out := raster.New(x.n, y.n, r.Ch)
	for j := range y.n {
		copy(out.Pix[j*x.n*r.Ch:(j+1)*x.n*r.Ch], r.Pix[((y.at+j)*r.W+x.at)*r.Ch:((y.at+j)*r.W+x.at+x.n)*r.Ch])
	}
	return out
}

// detectTile 跑一次检测模型：img 的宽高各取最近的 32 的倍数送进去，框是 img 的坐标。
func (e *Engine) detectTile(img *raster.Raster) ([]raster.TextBox, error) {
	dw, dh := textdet.Size(img.W, img.H, max(img.W, img.H))
	prob, dims, err := e.det.Run(textdet.Input(img, dw, dh), []int64{1, 3, int64(dh), int64(dw)})
	if err != nil {
		return nil, fmt.Errorf("检测模型：%w", err)
	}
	if len(dims) != 4 || dims[0] != 1 || dims[1] != 1 || dims[2] != int64(dh) || dims[3] != int64(dw) {
		return nil, fmt.Errorf("检测模型的输出 %v 不对", dims)
	}
	boxes := textdet.Boxes(prob, dw, dh, dbParams)
	for i := range boxes {
		boxes[i] = boxes[i].Scale(float64(img.W)/float64(dw), float64(img.H)/float64(dh))
	}
	return boxes, nil
}

// mergeTiles 把不同块上找到的同一行并起来：两个框来自不同的块、外接矩形相交、方向差不到 10°、粗细差不多（短边之比不到 1.6）、
// 在一条线上（中心沿法向差不到细的那个的一半）→ 并成两个框的角点的最小外接旋转矩形。并出来的接着并，直到没有可并的。
func mergeTiles(boxes []tileBox) []tileBox {
	for merged := true; merged; {
		merged = false
		for i := 0; i < len(boxes) && !merged; i++ {
			for j := i + 1; j < len(boxes); j++ {
				a, b := boxes[i], boxes[j]
				if a.tile == b.tile || !sameLine(a.q, b.q) {
					continue
				}
				pts := make([][2]float64, 0, 8)
				pts = append(append(pts, a.q[:]...), b.q[:]...)
				box, ok := textdet.Enclose(pts)
				if !ok {
					continue
				}
				boxes[i] = tileBox{q: box.Pts, tile: -1, score: max(a.score, b.score)} // 并出来的不属于哪一块，和谁都能再并
				boxes = append(boxes[:j], boxes[j+1:]...)
				merged = true
				break
			}
		}
	}
	return boxes
}

// sameLine：两个框（左上、右上、右下、左下）像是同一行被切开的两段（见 [mergeTiles]）。
func sameLine(a, b quad) bool {
	ax0, ay0, ax1, ay1 := raster.TextBox{Pts: a}.Bounds()
	bx0, by0, bx1, by1 := raster.TextBox{Pts: b}.Bounds()
	if min(ax1, bx1) <= max(ax0, bx0) || min(ay1, by1) <= max(ay0, by0) {
		return false
	}
	_, ha, da := raster.TextBox{Pts: a}.Sides()
	_, hb, db := raster.TextBox{Pts: b}.Sides()
	diff := math.Abs(da - db)
	if diff > 90 {
		diff = 180 - diff
	}
	if diff > 10 || max(ha, hb) > 1.6*min(ha, hb) {
		return false
	}
	// 中心沿 a 的法向的距离。
	rad := da * math.Pi / 180
	nx, ny := -math.Sin(rad), math.Cos(rad)
	ca, cb := lineCenter(a), lineCenter(b)
	return math.Abs((cb[0]-ca[0])*nx+(cb[1]-ca[1])*ny) < 0.5*min(ha, hb)
}

// lineCenter 是四个角的中心。
func lineCenter(q quad) [2]float64 {
	return [2]float64{(q[0][0] + q[1][0] + q[2][0] + q[3][0]) / 4, (q[0][1] + q[1][1] + q[2][1] + q[3][1]) / 4}
}
