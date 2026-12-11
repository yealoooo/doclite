package imageops

import (
	"math"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/raster"
)

// 一个操作的结果（OpsPreview.results）。
const (
	StatusApplied       = "applied"
	StatusNothing       = "nothing"        // 自动的没测出东西
	StatusNotApplicable = "not_applicable" // 对这张图没有意义，或这一页跳过了的【手动】操作
	// StatusUnavailable：要的检测这张图测不了（印章检测器测不了时的印章增强），这一步跳过、不写进参数，Reason 写原因。
	StatusUnavailable = "unavailable"
)

// Result 是一个操作的结果：Value 是测出的角度（orient、deskew）、阈值（binarize，由画预览的一方填；自动时是整页一个阈值的等价值，
// 实际按局部定），其余 nil；
// Reason 只有 unavailable 才有（给人看的原因）。
type Result struct {
	Status string   `json:"status"`
	Value  *float64 `json:"value"`
	Reason string   `json:"reason,omitempty"`
	// Parts 只有一键处理（doc）有（M31-1）：它做的每一步（[docParts] 的名字和背景平滑 flatten，按先后；skip 掉的、不平滑时的背景平滑
	// 不在里面）各自的结果，界面写"做了什么"。
	Parts []Part `json:"parts,omitempty"`
}

// Part 是一键处理里一步的结果：Value 同 [Result]（摆正、纠斜是角度）。
type Part struct {
	Name   string   `json:"name"`
	Status string   `json:"status"`
	Value  *float64 `json:"value"`
}

func applied() Result { return Result{Status: StatusApplied} }
func nothing() Result { return Result{Status: StatusNothing} }
func valued(status string, v float64) Result {
	return Result{Status: status, Value: &v}
}

// view 是用户现在看到的图（全尺寸输出）在 settings 坐标系（旋转、纠斜、弯曲矫正之后的全尺寸）里的位置：有 cut 的裁剪框时
// 就是那个框，否则是整张。
func view(st imageedit.Settings, w, h int) raster.Box {
	if c := st.Crop; c != nil && c.Mode == imageedit.CropCut {
		return raster.Box{X: c.X, Y: c.Y, W: c.W, H: c.H}
	}
	gw, gh := imageedit.GeometrySize(w, h, st.Rotate)
	return raster.Box{X: 0, Y: 0, W: gw, H: gh}
}

// toSettings 把看到的图上的框换算到 settings 的坐标系；框出了看到的图时 ok 为 false。
func toSettings(b raster.Box, v raster.Box) (raster.Box, bool) {
	if b.W > v.W || b.H > v.H || b.X > v.W-b.W || b.Y > v.H-b.H {
		return raster.Box{}, false
	}
	return raster.Box{X: b.X + v.X, Y: b.Y + v.Y, W: b.W, H: b.H}, true
}

// intersect 是两个框的交集；为空时 ok 为 false。
func intersect(a, b raster.Box) (raster.Box, bool) {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return raster.Box{}, false
	}
	return raster.Box{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// Prelim 是生成之前就能定的那部分（imageedit.Generate 的初始参数：输出格式、内存预算按它定）：cur 加上不用看图的几项
// （去噪点、背景白化、印章增强、文字增强、锐化、灰度、二值化、亮度对比度、书脊阴影），这时还不知道原图的颜色，都按彩色写上。[Compose] 的结果里
// 这几项和它一样或者少写（对原图没有效果的不写）。框选的操作还换不了坐标：框原样（看到的图上的）占位加进 areas 那一组（内存
// 按框的大小估，[Compose] 的结果里 areas 的组和它一样或者少）。不改 cur。
func Prelim(cur imageedit.Settings, ops []Op) imageedit.Settings {
	st := cur.Clone()
	expanded, _ := expandDoc(ops)
	for _, op := range expanded {
		if op.boxed() {
			st.Areas = addAreas(st.Areas, op, op.Boxes)
			continue
		}
		tone(&st, op, imagehdr.ColorColor)
	}
	return st
}

// tone 做不用看图的几项；不是这几项时 ok 为 false。mode 是原图的颜色：1 位黑白的原图不写背景白化、书脊阴影、文字增强、锐化，
// 不是彩色的原图不写灰度、印章增强（对它们没有效果，写了只会出一个像素不变的新版本）。文字增强在模型用不了时照样写（生成时报
// model_unavailable）。
func tone(st *imageedit.Settings, op Op, mode imagehdr.ColorMode) (res Result, ok bool) {
	bilevel := mode == imagehdr.ColorBW
	na := Result{Status: StatusNotApplicable}
	level := func(p **string) {
		if *p == nil || imageedit.Level(op.Level).Rank() > imageedit.Level(**p).Rank() {
			v := op.Level
			*p = &v
		}
	}
	switch op.Type {
	case TypeEdge:
		st.Edge = true
	case TypeFlatten:
		if bilevel {
			return na, true
		}
		v := *op.Flatten
		st.Flatten = &v
	case TypeSpine:
		if bilevel {
			return na, true
		}
		st.Spine = true
	case TypeDespeckle:
		level(&st.Despeckle)
	case TypeWhiten:
		if bilevel {
			return na, true
		}
		level(&st.Whiten)
	case TypeSeal:
		if mode != imagehdr.ColorColor {
			return na, true
		}
		level(&st.Seal)
	case TypeTextEnhance:
		if bilevel {
			return na, true
		}
		level(&st.TextEnhance)
	case TypeSharpen:
		if bilevel {
			return na, true
		}
		level(&st.Sharpen)
	case TypeGrayscale:
		if mode != imagehdr.ColorColor {
			return na, true
		}
		st.Grayscale = true
	case TypeBinarize:
		st.Binarize = &imageedit.Binarize{Threshold: *op.Threshold}
	case TypeAdjust:
		var a imageedit.Adjust
		if st.Adjust != nil {
			a = *st.Adjust
		}
		clamp := func(v int) int { return max(-imageedit.MaxAdjust, min(imageedit.MaxAdjust, v)) }
		a.Brightness, a.Contrast = clamp(a.Brightness+*op.Brightness), clamp(a.Contrast+*op.Contrast)
		st.Adjust = &a
		if a == (imageedit.Adjust{}) {
			st.Adjust = nil
		}
	default:
		return Result{}, false
	}
	return applied(), true
}

// Compose 把一串操作依次叠到一页当前的参数 cur 上（BRIDGE.md"合成"）。w×h 是转正后原图的全尺寸，mode 是原图的颜色，
// d 是这张图的检测器（自动的由它测，印章、照片也由它找（[imageedit.AutoDetector.DetectLayout]，用的是建它的 Env 里的版面检测器）；
// 要结果稳定由调用方包一层缓存）。manual 为 false 时跳过带【手动】的操作（批量里不是 current 的页）。返回合成后的参数（规整的写法，
// 过了 Check）和每个操作的结果（和 ops 一一对应）；框出了图、手画的框交集为空、手画的擦除框太多是 [*Error]（自动的不报错：记
// nothing 或丢掉多出的）。不改 cur。书脊阴影的"没找到"见 [withSpine]，印章增强、文字增强和章框（settings.seals）、背景白化、二值化
// 和照片框（settings.photos）的规则见 [withLayout]；框选的操作和改照片框、章框见 areas.go（[area]、[editBoxes]、[applyEdits]）。
func Compose(cur imageedit.Settings, ops []Op, manual bool, w, h int, mode imagehdr.ColorMode,
	d imageedit.AutoDetector) (imageedit.Settings, []Result, error) {
	return composeSkip(cur, ops, w, h, mode, d, func(op Op) (Result, bool) {
		return Result{Status: StatusNotApplicable}, op.Manual() && !manual
	})
}

// composeSkip 同 [Compose]；skip 说哪些操作这次不做（当作没有这一步，结果记它给的）：Compose 跳过的是批量里不是 current 的页上
// 带【手动】的操作，[Job] 另跳过模型用不了时的文字增强。
func composeSkip(cur imageedit.Settings, ops []Op, w, h int, mode imagehdr.ColorMode, d imageedit.AutoDetector,
	skip func(Op) (Result, bool)) (imageedit.Settings, []Result, error) {
	outer := ops
	ops, from := expandDoc(ops)
	st := cur.Clone()
	results := make([]Result, len(ops))
	var edits []boxEdit // 手画、删照片框和章框：坐标按做这一步时的参数换好，叠完、找完之后再按先后做
	for i, op := range ops {
		if res, ok := skip(op); ok {
			results[i] = res
			continue
		}
		var err *Error
		switch {
		case op.boxed():
			st, results[i], err = area(st, op, w, h, mode)
		case op.Type == TypePhotoBoxes || op.Type == TypeSealBoxes:
			var e *boxEdit
			if results[i], e, err = editBoxes(st, op, w, h, mode); e != nil {
				edits = append(edits, *e)
			}
		default:
			if res, ok := tone(&st, op, mode); ok {
				results[i] = res
				continue
			}
			st, results[i], err = geometry(st, op, w, h, d)
		}
		if err != nil {
			return imageedit.Settings{}, nil, invalid("第 %d 个操作（%s）：%s", i+1, op.Type, err.Msg)
		}
	}
	// 有展平书页时网格按最后的方向、角度再测一次：中间转到测不出的方向网格被清掉，再转回来要找得回来；
	// 最后测不出，这个操作就是 nothing。
	if slices.ContainsFunc(ops, func(op Op) bool { return op.Type == TypeDewarp }) {
		next := st.Clone()
		next.Dewarp = d.DetectDewarp(st.Rotate, st.Deskew.Degrees())
		res := applied()
		if next.Dewarp == nil {
			res = nothing()
		}
		st = imageedit.Resettle(st, next, d)
		for i, op := range ops {
			if op.Type == TypeDewarp {
				results[i] = res
			}
		}
	}
	st = withSpine(cur, st, ops, results, d)
	var err *Error
	if st, err = withLayout(cur, st, ops, results, edits, mode, d); err != nil {
		return imageedit.Settings{}, nil, err
	}
	if len(st.Erase) == 0 {
		st.Erase = nil
	}
	if err := st.Check(w, h); err != nil {
		return imageedit.Settings{}, nil, invalid("%v", err)
	}
	return st, foldDoc(outer, from, results), nil
}

// docPart 是一键处理（[TypeDoc]）里的一步：name 是它在 skip、Result.Parts 里的名字，op 是展开成的操作。
type docPart struct {
	name string
	op   Op
}

// docParts 是一键处理展开成的几步，按这个先后叠：orient 摆正、deskew 纠斜、holes 去装订孔、spine 去书脊阴影、crop 裁边（去黑边，
// 裁掉）、edge 纸边外补纸色和页边清理；这几步可以用 skip 关。最后是背景平滑（[docFlattenPart]，背景保留；它用 flatten 字段关，
// 不在 skip 里）。
var docParts = []docPart{
	{"orient", Op{Type: TypeOrient}}, {"deskew", Op{Type: TypeDeskew}}, {"holes", Op{Type: TypeHoles}},
	{"spine", Op{Type: TypeSpine}}, {"crop", Op{Type: TypeCropAuto, Mode: imageedit.CropCut}}, {"edge", Op{Type: TypeEdge}},
}

// docFlattenPart 是背景平滑在 Result.Parts 里的名字。
const docFlattenPart = "flatten"

// DocTypes 是一键处理展开成的几种操作（[docParts] 的先后，最后是背景平滑）：处理记录按它们的参数算一键处理改了什么。
func DocTypes() []string {
	out := make([]string, 0, len(docParts)+1)
	for _, p := range docParts {
		out = append(out, p.op.Type)
	}
	return append(out, TypeFlatten)
}

func isDoc(op Op) bool { return op.Type == TypeDoc }

// origin 是展开后的一步从哪来：owner 是原来的第几个操作，part 是一键处理里那一步的名字（不是一键处理的为空）。
type origin struct {
	owner int
	part  string
}

// expandDoc 把一键处理换成它的几步（[docParts] 里没 skip 掉的，加上强度不是 0 时的背景平滑），别的操作原样；from 和展开后的
// 一一对应。没有一键处理时 expanded 就是 ops。
func expandDoc(ops []Op) (expanded []Op, from []origin) {
	if !slices.ContainsFunc(ops, isDoc) {
		from = make([]origin, len(ops))
		for i := range ops {
			from[i].owner = i
		}
		return ops, from
	}
	for i, op := range ops {
		if !isDoc(op) {
			expanded, from = append(expanded, op), append(from, origin{owner: i})
			continue
		}
		for _, p := range docParts {
			if !slices.Contains(op.Skip, p.name) {
				expanded, from = append(expanded, p.op), append(from, origin{i, p.name})
			}
		}
		v := DocFlatten
		if op.Flatten != nil {
			v = *op.Flatten
		}
		if v != 0 {
			expanded, from = append(expanded, Op{Type: TypeFlatten, Flatten: &v}), append(from, origin{i, docFlattenPart})
		}
	}
	return expanded, from
}

// foldDoc 把展开后各步的结果合回原来的操作（ops 是展开之前的，from 见 [expandDoc]）：一键处理有一步做了（applied）就是 applied，
// 都没做是 nothing（不带值），Parts 是各步的结果。
func foldDoc(ops []Op, from []origin, results []Result) []Result {
	if !slices.ContainsFunc(ops, isDoc) {
		return results
	}
	out := make([]Result, len(ops))
	for i, op := range ops {
		if isDoc(op) {
			out[i] = nothing()
		}
	}
	for j, r := range results {
		f := from[j]
		if f.part == "" {
			out[f.owner] = r
			continue
		}
		if r.Status == StatusApplied {
			out[f.owner].Status = StatusApplied
		}
		out[f.owner].Parts = append(out[f.owner].Parts, Part{Name: f.part, Status: r.Status, Value: r.Value})
	}
	return out
}

// withSpine 收尾书脊阴影（BRIDGE.md"合成"）：记下了（applied）书脊阴影时，在预览上按最后的参数生成到书脊阴影这一步的
// 输入（旋转、纠斜、弯曲矫正、擦除、裁剪之后）找一次（[imageedit.AutoDetector.DetectSpine]）；找不到 → 这些操作记 nothing、不写进参数
// （spine 回到 cur 的：起点开着的照旧开着，没开的不开）。起点已经开着、这次又点了的同样找，找不到同样记 nothing。st 是调用方自己的
// 副本，results 就地改。
func withSpine(cur, st imageedit.Settings, ops []Op, results []Result, d imageedit.AutoDetector) imageedit.Settings {
	var idx []int
	for i, op := range ops {
		if op.Type == TypeSpine && results[i].Status == StatusApplied {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 || d.DetectSpine(st) {
		return st
	}
	for _, i := range idx {
		results[i] = nothing()
	}
	st.Spine = cur.Spine
	return st
}

// withLayout 按版面检测收尾印章增强、文字增强（章框）和背景白化、二值化（照片框；BRIDGE.md"合成"），再按先后做
// 手画、删照片框和章框（edits，[applyEdits]）。st 是叠完操作之后的参数（调用方自己的副本），results 是各操作的结果（就地改）。
// 要找的一次找完（[imageedit.AutoDetector.DetectLayout]，在按最后的旋转转正的图上）：
//   - 章框：记下了印章增强或文字增强（文字增强的框选也算）、有改章框的、参数里还没有 seals、原图是彩色时找，结果的规则见
//     [withSeals]；
//   - 照片框：记下了背景白化或二值化、有改照片框的、参数里还没有 photos、原图不是 1 位黑白时找。找到了写进 photos；没有照片写
//     `photos: []`；没有检测器、测不了时不写（背景白化、二值化照常做、照常 applied，不带原因、不报错）。参数里已经有 photos（cur
//     带来的）时不再找。
//
// 有改章框的（seal_boxes）时印章增强不在 [withSeals] 里判，改完章框之后按最后的 seals 判（有框 applied，[] 是 nothing）。改的照片框
// 超过 MaxPhotos 个、章框超过 MaxSeals 个是 [*Error]。
func withLayout(cur, st imageedit.Settings, ops []Op, results []Result, edits []boxEdit, mode imagehdr.ColorMode,
	d imageedit.AutoDetector) (imageedit.Settings, *Error) {
	recorded := func(typ string) bool {
		for i, op := range ops {
			if op.Type == typ && results[i].Status == StatusApplied {
				return true
			}
		}
		return false
	}
	seal, text := recorded(TypeSeal), recorded(TypeTextEnhance)
	editPhotos := slices.ContainsFunc(edits, func(e boxEdit) bool { return !e.seals })
	editSeals := slices.ContainsFunc(edits, func(e boxEdit) bool { return e.seals })
	want := raster.LayoutWant{
		Seals:  (seal || text || editSeals) && st.Seals == nil && mode == imagehdr.ColorColor,
		Photos: (recorded(TypeWhiten) || recorded(TypeFlatten) || recorded(TypeBinarize) || editPhotos) && st.Photos == nil && mode != imagehdr.ColorBW,
	}
	var found imageedit.LayoutResult
	if want.Seals || want.Photos {
		found = d.DetectLayout(st.Rotate, want)
	}
	if want.Photos && found.Photos.Status == imageedit.FindDetected {
		st.Photos = found.Photos.PlainBoxes() // 没有照片时是空的（不是 nil）
	}
	if !editSeals {
		st = withSeals(cur, st, ops, results, sealFinish{seal: seal, text: text, searched: want.Seals, found: found.Seals})
		return applyEdits(st, edits, want.Seals, found.Seals)
	}
	// 有改章框的：先改完章框，印章增强再按最后的 seals 判——有框照常 applied（找章测不了但画了框的也是，不带原因），
	// 是 [] 记 nothing、不写进参数。文字增强照旧（seals 由改章框写）。
	st, err := applyEdits(st, edits, want.Seals, found.Seals)
	if err == nil && seal && len(st.Seals) == 0 {
		dropSeal(cur, &st, ops, results, nothing())
	}
	return st, err
}

// dropSeal：印章增强的操作（记下了的）都记成 res、不写进参数（st.Seal 回到 cur 的）。
func dropSeal(cur imageedit.Settings, st *imageedit.Settings, ops []Op, results []Result, res Result) {
	for i, op := range ops {
		if op.Type == TypeSeal && results[i].Status == StatusApplied {
			results[i] = res
		}
	}
	st.Seal = nil
	if cur.Seal != nil {
		v := *cur.Seal
		st.Seal = &v
	}
}

// sealFinish 是 [withLayout] 交给 [withSeals] 的：seal、text 是记下了（applied）印章增强、文字增强；searched 是这次找了章
// （记下了其中一个、参数里还没有 seals、原图是彩色），found 是找的结果。
type sealFinish struct {
	seal, text, searched bool
	found                imageedit.FindResult
}

// withSeals 按章框收尾印章增强、文字增强（BRIDGE.md"合成"；f 见 [sealFinish]）：
//   - 没有版面检测器 → 不写 seals（印章增强按颜色）；
//   - 测不了 → 印章增强记 unavailable（带原因）、不写进参数（seal 回到 cur 的），文字增强照常做、不写 seals；
//   - 找到了框 → 写进 seals；
//   - 测了、没有章 → 印章增强记 nothing、不写进参数；记下了文字增强时写 `seals: []`（红字当普通的字加深），否则不写。
//
// 参数里已经有 seals（cur 带来的）时不找；那是空的（测过、没有章）时印章增强同样记 nothing、不写进参数。
func withSeals(cur, st imageedit.Settings, ops []Op, results []Result, f sealFinish) imageedit.Settings {
	seal, text, found := f.seal, f.text, f.found
	if !seal && !text {
		return st
	}
	drop := func(res Result) { dropSeal(cur, &st, ops, results, res) }
	if f.searched {
		switch found.Status {
		case imageedit.FindUnavailable:
			if seal {
				drop(Result{Status: StatusUnavailable, Reason: found.Reason})
			}
			return st
		case imageedit.FindDetected:
			if len(found.Boxes) > 0 || text {
				st.Seals = found.PlainBoxes() // 没有章时是空的（不是 nil）
			}
			if len(found.Boxes) == 0 && seal {
				drop(nothing())
			}
			return st
		}
	}
	if st.Seals != nil && len(st.Seals) == 0 && seal {
		drop(nothing())
	}
	return st
}

// geometry 做要看图、改几何的操作。st 是调用方自己的副本，可以改。
func geometry(st imageedit.Settings, op Op, w, h int, d imageedit.AutoDetector) (imageedit.Settings, Result, *Error) {
	g := geoStep{st: st, w: w, h: h, d: d}
	switch op.Type {
	case TypeRotate:
		return g.turn(*op.By), applied(), nil
	case TypeOrient:
		return g.orient()
	case TypeDeskew:
		return g.deskew()
	case TypeDeskewBy:
		a := st.Deskew.Degrees() + *op.Angle
		a = math.Round(max(-imageedit.MaxDeskew, min(imageedit.MaxDeskew, a))*10) / 10
		return g.skew(a, false), applied(), nil
	case TypeDewarp:
		next := st.Clone()
		next.Dewarp = d.DetectDewarp(st.Rotate, st.Deskew.Degrees())
		res := applied()
		if next.Dewarp == nil {
			res = nothing()
		}
		return imageedit.Resettle(st, next, d), res, nil
	case TypeCropAuto, TypeCrop:
		return g.crop(op)
	case TypeErase:
		return g.erase(op)
	case TypeHoles:
		return g.holes()
	}
	return st, Result{}, invalid("不认识的操作")
}

// geoStep 是 [geometry] 做一个操作时的输入：st 是调用方自己的副本（各方法在自己的副本上改、返回），w、h 是原图的宽高。
type geoStep struct {
	st   imageedit.Settings
	w, h int
	d    imageedit.AutoDetector
}

// turn 转 delta 度（框跟着转），原来的网格对不上了重测，网格变了原来自动的框重测。
func (g geoStep) turn(delta int) imageedit.Settings {
	return imageedit.Resettle(g.st, imageedit.RotateSettings(g.st, delta, g.w, g.h), g.d)
}

// skew 把纠斜角度写成 angle（auto 只用来显示），之后同 turn。
func (g geoStep) skew(angle float64, auto bool) imageedit.Settings {
	next := g.st.Clone()
	next.Deskew = nil
	if angle != 0 {
		next.Deskew = &imageedit.Deskew{Angle: angle, Auto: auto}
	}
	return imageedit.Resettle(g.st, next, g.d)
}

// orient 自动转正：测出的方向和现在的一样是 nothing（带方向）。
func (g geoStep) orient() (imageedit.Settings, Result, *Error) {
	r, ok := g.d.DetectOrient()
	switch {
	case !ok:
		return g.st, nothing(), nil
	case r == g.st.Rotate:
		return g.st, valued(StatusNothing, float64(r)), nil
	}
	return g.turn(r - g.st.Rotate), valued(StatusApplied, float64(r)), nil
}

// deskew 自动纠斜。
func (g geoStep) deskew() (imageedit.Settings, Result, *Error) {
	a, ok := g.d.DetectDeskew(g.st.Rotate)
	switch {
	case !ok:
		return g.st, nothing(), nil
	case math.Abs(a) < imageedit.DeskewMin:
		// 已经是正的（|角度| < DeskewMin）：写成不纠斜；原来就没有纠斜的是 nothing。
		if g.st.Deskew == nil {
			return g.st, valued(StatusNothing, a), nil
		}
		return g.skew(0, false), valued(StatusApplied, a), nil
	}
	return g.skew(a, true), valued(StatusApplied, a), nil
}

// crop 自动裁剪、手画裁剪框（不是 whole 的）：和原来的裁剪框取交集；whole 的见 [geoStep.cropWhole]。
func (g geoStep) crop(op Op) (imageedit.Settings, Result, *Error) {
	if op.Whole {
		return g.cropWhole(op)
	}
	st := g.st
	var box raster.Box
	auto := op.Type == TypeCropAuto
	if auto {
		found := g.d.DetectCrop(st.Rotate, st.Deskew.Degrees(), st.Dewarp)
		if found == nil {
			return st, nothing(), nil
		}
		box = raster.Box{X: found.X, Y: found.Y, W: found.W, H: found.H}
	} else {
		var ok bool
		if box, ok = toSettings(raster.Box{X: *op.X, Y: *op.Y, W: *op.W, H: *op.H}, view(st, g.w, g.h)); !ok {
			return st, Result{}, invalid("裁剪框超出了现在的图")
		}
	}
	if c := st.Crop; c != nil {
		var ok bool
		if box, ok = intersect(box, raster.Box{X: c.X, Y: c.Y, W: c.W, H: c.H}); !ok {
			if op.Type == TypeCropAuto { // 自动的不让整页失败：当作没测出，裁剪不变
				return st, nothing(), nil
			}
			return st, Result{}, invalid("裁剪框和原来的裁剪框没有重叠的部分")
		}
		auto = auto && c.Auto
	}
	st.Crop = &imageedit.Crop{X: box.X, Y: box.Y, W: box.W, H: box.H, Mode: op.Mode, Auto: auto}
	return st, applied(), nil
}

// cropWhole 是调整裁边（whole 的手画裁剪框）：框是裁之前的整页上的，替换原来的裁剪框（可以比原来的大）。框出了整页时
// [Compose] 最后的 Settings.Check 报错。
func (g geoStep) cropWhole(op Op) (imageedit.Settings, Result, *Error) {
	st := g.st
	st.Crop = &imageedit.Crop{X: *op.X, Y: *op.Y, W: *op.W, H: *op.H, Mode: op.Mode}
	return st, applied(), nil
}

// erase 加手画的擦除框。
func (g geoStep) erase(op Op) (imageedit.Settings, Result, *Error) {
	st := g.st
	v := view(st, g.w, g.h)
	for _, b := range op.Boxes {
		sb, ok := toSettings(b, v)
		if !ok {
			return st, Result{}, invalid("擦除框超出了现在的图")
		}
		st.Erase = append(st.Erase, imageedit.EraseBox{X: sb.X, Y: sb.Y, W: sb.W, H: sb.H})
	}
	if len(st.Erase) > imageedit.MaxErase {
		return st, Result{}, invalid("擦除框合起来最多 %d 个", imageedit.MaxErase)
	}
	return st, applied(), nil
}

// holes 去装订孔：找到的换掉原来自动的擦除框，手画的留着。
func (g geoStep) holes() (imageedit.Settings, Result, *Error) {
	st := g.st
	found := g.d.DetectHoles(st.Rotate, st.Deskew.Degrees(), st.Dewarp)
	if len(found) == 0 {
		return st, nothing(), nil
	}
	st.Erase = imageedit.WithHoles(st.Erase, found)
	return st, applied(), nil
}
