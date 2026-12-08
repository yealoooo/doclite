package imageops

// 局部处理（client/BRIDGE.md"局部处理"）：带 boxes 的去噪点、文字增强、锐化、亮度对比度（框选，[area]）把框换回原图坐标加到
// settings.areas；photo_boxes、seal_boxes（[editBoxes]、[applyEdits]）手画、删照片框和章框；预览结果带回参数里的框在图上的位置
// （[BoxesOn]）。

import (
	"math"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/raster"
)

// toOriginal 把看到的图（同 erase：前面的操作都做完之后的全尺寸输出）上的框 b 换回原图转正后的坐标：四个角按 st 的几何换回原图，
// 取外接矩形（往外取整、截到图内；纠斜过的会稍大一点）。框出了看到的图、换回去整个在图外时 ok 为 false。
func toOriginal(st imageedit.Settings, b raster.Box, w, h int) (raster.Box, bool) {
	sb, ok := toSettings(b, view(st, w, h))
	if !ok {
		return raster.Box{}, false
	}
	g := imageedit.NewGeometry(st, w, h)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]int{{sb.X, sb.Y}, {sb.X + sb.W, sb.Y}, {sb.X + sb.W, sb.Y + sb.H}, {sb.X, sb.Y + sb.H}} {
		p, _ := g.SettingsToOriginal(imageedit.Point{X: float64(c[0]), Y: float64(c[1])})
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	// 往外取整；差 1e-6 以内的当整数（浮点的零头，不同 CPU 上可能差最后一位）。
	const eps = 1e-6
	ix0, iy0 := max(0, int(math.Floor(x0+eps))), max(0, int(math.Floor(y0+eps)))
	ix1, iy1 := min(w, int(math.Ceil(x1-eps))), min(h, int(math.Ceil(y1-eps)))
	if ix0 >= ix1 || iy0 >= iy1 {
		return raster.Box{}, false
	}
	return raster.Box{X: ix0, Y: iy0, W: ix1 - ix0, H: iy1 - iy0}, true
}

// addAreas 把框（原图坐标）带上 op 的档（或亮度、对比度）加到 a 那一组后面（a 可为 nil；返回新的一份，不改 a）。
func addAreas(a *imageedit.Areas, op Op, boxes []raster.Box) *imageedit.Areas {
	out := a.Clone()
	if out == nil {
		out = &imageedit.Areas{}
	}
	for _, b := range boxes {
		lv := imageedit.AreaLevel{X: b.X, Y: b.Y, W: b.W, H: b.H, Level: op.Level}
		switch op.Type {
		case TypeTextEnhance:
			out.TextEnhance = append(out.TextEnhance, lv)
		case TypeDespeckle:
			out.Despeckle = append(out.Despeckle, lv)
		case TypeSharpen:
			out.Sharpen = append(out.Sharpen, lv)
		case TypeAdjust:
			out.Adjust = append(out.Adjust, imageedit.AreaAdjust{X: b.X, Y: b.Y, W: b.W, H: b.H,
				Brightness: *op.Brightness, Contrast: *op.Contrast})
		}
	}
	return out
}

// area 做带 boxes 的去噪点、文字增强、锐化、亮度对比度（BRIDGE.md"局部处理"的"合成"）：框换回原图坐标（[toOriginal]），带上这次的档
// （或亮度、对比度）加到 areas 那一组后面，整页的那一项不变。文字增强、锐化对 1 位黑白的原图是 not_applicable、不写。框出了看到的图、
// 四种合起来超过 MaxAreas 个是 [*Error]。st 是调用方自己的副本。
func area(st imageedit.Settings, op Op, w, h int, mode imagehdr.ColorMode) (imageedit.Settings, Result, *Error) {
	if mode == imagehdr.ColorBW && (op.Type == TypeTextEnhance || op.Type == TypeSharpen) {
		return st, Result{Status: StatusNotApplicable}, nil
	}
	boxes := make([]raster.Box, 0, len(op.Boxes))
	for _, b := range op.Boxes {
		ob, ok := toOriginal(st, b, w, h)
		if !ok {
			return st, Result{}, invalid("框选的框超出了现在的图")
		}
		boxes = append(boxes, ob)
	}
	st.Areas = addAreas(st.Areas, op, boxes)
	if n := st.Areas.Count(); n > imageedit.MaxAreas {
		return st, Result{}, invalid("局部处理的框合起来最多 %d 个，现在是 %d 个", imageedit.MaxAreas, n)
	}
	return st, applied(), nil
}

// boxEdit 是一次手画、删照片框（seals 为 false）或章框：add 已经换回原图坐标，remove 是原图坐标。
type boxEdit struct {
	seals       bool
	add, remove []raster.Box
}

// editBoxes 是 photo_boxes、seal_boxes 这一步（BRIDGE.md"局部处理"的"合成"）：photo_boxes 对 1 位黑白的原图、seal_boxes 对不是彩色的
// 原图是 not_applicable（没有 edit）；否则 add 的框按这时的参数换回原图坐标（[toOriginal]），结果 applied，框留到叠完、找完之后再改
// （[applyEdits]）。add 的框出了看到的图是 [*Error]。
func editBoxes(st imageedit.Settings, op Op, w, h int, mode imagehdr.ColorMode) (Result, *boxEdit, *Error) {
	seals := op.Type == TypeSealBoxes
	if (seals && mode != imagehdr.ColorColor) || (!seals && mode == imagehdr.ColorBW) {
		return Result{Status: StatusNotApplicable}, nil, nil
	}
	e := &boxEdit{seals: seals}
	for _, b := range op.Add {
		ob, ok := toOriginal(st, b, w, h)
		if !ok {
			return Result{}, nil, invalid("画的框超出了现在的图")
		}
		e.add = append(e.add, ob)
	}
	for _, b := range op.Remove {
		e.remove = append(e.remove, raster.Box{X: b.X, Y: b.Y, W: b.W, H: b.H})
	}
	return applied(), e, nil
}

// applyEdits 按先后做手画、删照片框和章框：起点是叠完、找完之后参数里的 photos / seals；还没有的（找不了、没有检测器）当作没有框——
// 章框这次找了（searched）、找到了而 [withSeals] 没写进参数的（没记下印章增强、文字增强）用找到的。每一步先去掉 remove 里 x、y、w、h
// 一样的框（没有一样的就算了），再加上 add 的（把框拖回原处也不丢）。结果是空的写 `[]`（测过、没有，以后不再找）。照片框超过
// MaxPhotos 个、章框超过 MaxSeals 个是 [*Error]。
func applyEdits(st imageedit.Settings, edits []boxEdit, searched bool, found imageedit.FindResult) (imageedit.Settings, *Error) {
	if len(edits) == 0 {
		return st, nil
	}
	photos, seals := st.Photos, st.Seals
	if seals == nil && searched && found.Status == imageedit.FindDetected {
		seals = found.PlainBoxes()
	}
	photos, seals = append([]raster.Box{}, photos...), append([]raster.Box{}, seals...)
	var editP, editS bool
	for _, e := range edits {
		list, limit, what := &photos, imageedit.MaxPhotos, "照片框"
		if e.seals {
			list, limit, what = &seals, imageedit.MaxSeals, "章框"
			editS = true
		} else {
			editP = true
		}
		*list = slices.DeleteFunc(*list, func(b raster.Box) bool { return slices.Contains(e.remove, b) })
		*list = append(*list, e.add...)
		if len(*list) > limit {
			return st, invalid("%s最多 %d 个，现在是 %d 个", what, limit, len(*list))
		}
	}
	if editP {
		st.Photos = photos
	}
	if editS {
		st.Seals = seals
	}
	return st, nil
}

// ---- 预览结果的 boxes ----
