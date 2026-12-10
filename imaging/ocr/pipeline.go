package ocr

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"time"
	"unicode/utf8"

	"doclite/imaging/raster"
)

const (
	// previewLongEdge：方向模型、版面模型看的缩小图的长边（两个模型自己还要再缩：方向 224、版面 800）。
	previewLongEdge = 1600
	// orientMin：方向模型的把握至少这么多才直接用（同修图的自动摆正，imageedit 的 orientModelMin）。
	orientMin = 0.7
	// fallbackLines：方向兜底时每个方向认几行（挑面积最大的）。
	fallbackLines = 12
	// verticalPenalty：方向兜底时竖排的行占的比例每多 1，把握扣这么多（[Engine.guessRotation]）。按真实件上量的定：读出来几乎一样的
	// 两个方向，把握差不到 0.08、竖排的行的比例差 1/3 以上；对的方向和错的方向把握差 0.25 以上。
	verticalPenalty = 0.3
)

// Recognize 认 img（存着的图按 EXIF 转正后的全尺寸，1 或 3 通道；不改它）上的字。ctx 到期时在两批之间停下，返回它的错误。
// 推理出错时返回错误（详情可能带推理库的话，只写日志）。没有字时 Lines 为空、不是错误。
func (e *Engine) Recognize(ctx context.Context, img *raster.Raster) (*Result, error) {
	if img == nil || img.W < 1 || img.H < 1 || (img.Ch != 1 && img.Ch != 3) || len(img.Pix) != img.W*img.H*img.Ch {
		return nil, errors.New("图不对")
	}
	start := time.Now()
	res := &Result{Engine: e.version, Width: img.W, Height: img.H, RotationBy: ByNone}
	pv := downscaleTo(img, previewLongEdge)
	rot, sure := e.orient(pv)
	work := e.removeSeals(img, pv, rot)
	res.Timing.Prepare = time.Since(start)

	t := time.Now()
	boxes, err := e.detect(work, rot)
	if err != nil {
		return nil, err
	}
	res.Timing.Detect = time.Since(t)
	if len(boxes) == 0 {
		res.Timing.Total = time.Since(start)
		return res, nil
	}

	t = time.Now()
	var redetect time.Duration
	res.RotationBy = ByModel
	if !sure {
		res.RotationBy = ByFallback
		best, err := e.guessRotation(ctx, work, boxes, rot)
		if err != nil {
			return nil, err
		}
		if (best-rot)%180 != 0 { // 横竖换了：在新的方向上重新检测（模型是在正的字上训练的）
			td := time.Now()
			if boxes, err = e.detect(work, best); err != nil {
				return nil, err
			}
			redetect = time.Since(td)
			res.Timing.Detect += redetect
		}
		rot = best
	}
	res.Rotation = rot
	res.Lines, err = e.readLines(ctx, work, boxes, rot)
	if err != nil {
		return nil, err
	}
	res.Timing.Recognize = time.Since(t) - redetect
	res.Timing.Total = time.Since(start)
	return res, nil
}

// downscaleTo 是 img 按面积平均缩到长边不超过 edge（本来不大于时就是 img）。
func downscaleTo(img *raster.Raster, edge int) *raster.Raster {
	if max(img.W, img.H) <= edge {
		return img
	}
	f := float64(edge) / float64(max(img.W, img.H))
	return raster.Downscale(img, max(1, int(float64(img.W)*f+0.5)), max(1, int(float64(img.H)*f+0.5)))
}

// orient 用方向模型测 pv 要顺时针转多少度：sure 是有把握（≥ orientMin）。没有模型、测不出、没把握时是 0、false（由兜底定）。
func (e *Engine) orient(pv *raster.Raster) (rot int, sure bool) {
	if e.opt.Orient == nil {
		return 0, false
	}
	deg, conf, ok := e.opt.Orient.Orient(pv)
	if !ok || conf < orientMin {
		return 0, false
	}
	return deg, true
}

// removeSeals 去章（调用方给了版面检测、图是彩色的时候）：在转正的缩小图上找章，章框（换回 img 的坐标、取外接矩形）里换成红通道
// 的灰度（红章变淡、黑字还是黑的），改在一份副本上（不改 img）。没有章、找不了时就是 img。
func (e *Engine) removeSeals(img, pv *raster.Raster, rot int) *raster.Raster {
	if e.opt.Layout == nil || img.Ch != 3 {
		return img
	}
	upright := raster.Rotate(pv, rot)
	found := e.opt.Layout.DetectLayout(upright, raster.LayoutWant{Seals: true})
	if !found.Seals.OK {
		e.log.Warn("文字识别：找不了章，不去章", "reason", found.Seals.Reason)
		return img
	}
	if len(found.Seals.Boxes) == 0 {
		return img
	}
	fw, fh := frameSize(img.W, img.H, rot)
	sx, sy := float64(fw)/float64(upright.W), float64(fh)/float64(upright.H)
	work := img.Clone()
	for _, b := range found.Seals.Boxes {
		x0, y0, x1, y1 := float64(img.W), float64(img.H), 0.0, 0.0
		for _, p := range [][2]float64{{b.X, b.Y}, {b.X + b.W, b.Y + b.H}} {
			q := fromFrame([2]float64{p[0] * sx, p[1] * sy}, rot, img.W, img.H)
			x0, y0, x1, y1 = min(x0, q[0]), min(y0, q[1]), max(x1, q[0]), max(y1, q[1])
		}
		redToGray(work, int(max(x0, 0)), int(max(y0, 0)), min(int(x1+0.999), img.W), min(int(y1+0.999), img.H))
	}
	return work
}

// redToGray 把彩色图 [x0, x1)×[y0, y1) 里的像素换成红通道的灰度。
func redToGray(r *raster.Raster, x0, y0, x1, y1 int) {
	for y := y0; y < y1; y++ {
		row := r.Pix[y*r.W*3 : (y+1)*r.W*3]
		for x := x0; x < x1; x++ {
			row[x*3+1], row[x*3+2] = row[x*3], row[x*3]
		}
	}
}

// readLines 按框架 rot 排好阅读顺序、认出每行；认不出的（没有字、把握不到 recMinScore）、太窄的不要。
func (e *Engine) readLines(ctx context.Context, img *raster.Raster, boxes []quad, rot int) ([]Line, error) {
	var quads []quad
	var vertical []bool
	var tops [][2]float64
	var heights []float64
	for _, b := range boxes {
		q, v := readingQuad(b, rot, img.W, img.H)
		var f quad
		for i, p := range b {
			f[i] = toFrame(p, rot, img.W, img.H)
		}
		f = orderCorners(f)
		fwid, fht := quadSize(f)
		if min(fwid, fht) < minLineSide {
			continue
		}
		quads, vertical = append(quads, q), append(vertical, v)
		tops, heights = append(tops, f[0]), append(heights, fht)
	}
	order := sortReading(tops, heights)
	sorted := make([]quad, len(order))
	for i, k := range order {
		sorted[i] = quads[k]
	}
	recs, err := e.recognizeQuads(ctx, img, sorted)
	if err != nil {
		return nil, err
	}
	var lines []Line
	for i, r := range recs {
		if r.text == "" || r.score < recMinScore {
			continue
		}
		lines = append(lines, Line{Quad: sorted[i], Text: r.text, Score: r.score, Bounds: r.bounds, Vertical: vertical[order[i]]})
	}
	return lines, nil
}

// guessRotation 是方向兜底（方向模型没把握、没有模型时）：挑面积最大的 fallbackLines 行，按四个方向（相对检测时的方向 detRot：0、180、
// 90、270）各认一遍，取"把握按字数加权的平均 − verticalPenalty × 这个方向上竖排的行占的比例"最高的（一样时取先试的）。扣竖排的分是因为
// 有两对方向读出来几乎一样：横排的行按 0° 读和按 90° 读（转 90° 后是竖的，再转回来读）是同样的像素，0° 和 270°、180° 和 90°
// 对竖的行也一样；这时竖排的行少的那个是对的。几个方向读出来的框完全一样时只认一次。
func (e *Engine) guessRotation(ctx context.Context, img *raster.Raster, boxes []quad, detRot int) (int, error) {
	sample := slices.Clone(boxes)
	area := func(q quad) float64 { w, h := quadSize(orderCorners(q)); return w * h }
	slices.SortStableFunc(sample, func(a, b quad) int { return cmp.Compare(area(b), area(a)) })
	sample = sample[:min(len(sample), fallbackLines)]
	type tried struct {
		quads []quad
		score float64
	}
	var done []tried
	best, bestScore := detRot, math.Inf(-1)
	for _, d := range []int{0, 180, 90, 270} {
		rot := (detRot + d) % 360
		qs := make([]quad, len(sample))
		vertical := 0
		for i, b := range sample {
			var v bool
			if qs[i], v = readingQuad(b, rot, img.W, img.H); v {
				vertical++
			}
		}
		score := -1.0
		if k := slices.IndexFunc(done, func(t tried) bool { return slices.Equal(t.quads, qs) }); k >= 0 {
			score = done[k].score
		} else {
			recs, err := e.recognizeQuads(ctx, img, qs)
			if err != nil {
				return 0, err
			}
			var sum float64
			n := 0
			for _, r := range recs {
				k := utf8.RuneCountInString(r.text)
				sum += r.score * float64(k)
				n += k
			}
			if n > 0 {
				score = sum / float64(n)
			}
			done = append(done, tried{qs, score})
		}
		e.log.Debug("文字识别：方向兜底", "rot", rot, "score", score, "vertical", vertical, "lines", len(sample))
		if score -= verticalPenalty * float64(vertical) / float64(len(sample)); score > bestScore {
			best, bestScore = rot, score
		}
	}
	return best, nil
}
