package imageedit

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"math"
	"slices"

	"doclite/imaging/imagehdr"
)

// 批量处理的参数和每页的合并（requirements 5.12"图像处理页"，client/BRIDGE.md"自动检测、批量处理"）：只改打开的项，
// 每页原来的其他参数保留。合并是纯函数：自动测的部分由 [Detector] 给（[Preview] 实现）。

// DeskewMin：自动纠斜测出的角度绝对值小于它时当作已经是正的（不纠斜）。
const DeskewMin = 0.3

// Ops 是批量处理的参数（BRIDGE.md 的 BatchOps）。JSON 的写法是规整后的（没开的项不写）。
type Ops struct {
	// Rotate 是在每页原来的角度上再顺时针转的角度：90、180、270；0 是不转。
	Rotate int `json:"rotate,omitempty"`
	// Orient：每页自动转正（M13；不能和 Rotate 同时开）。
	Orient bool `json:"orient,omitempty"`
	// Deskew：每页自动纠斜。
	Deskew bool `json:"deskew,omitempty"`
	// Dewarp：每页自动测弯曲矫正（M14）。
	Dewarp bool `json:"dewarp,omitempty"`
	// Crop：每页自动去黑边，Mode 是 cut 或 fill。
	Crop *OpsCrop `json:"crop,omitempty"`
	// Holes：每页去装订孔（M13）。
	Holes bool `json:"holes,omitempty"`
	// Spine：每页开书脊阴影（M14）。
	Spine bool `json:"spine,omitempty"`
	// Despeckle、Whiten、Adjust、Grayscale、Sharpen、Binarize：每页的这一项写成它（M12-5、M13、M14）。
	Despeckle *string   `json:"despeckle,omitempty"`
	Whiten    *string   `json:"whiten,omitempty"`
	Adjust    *Adjust   `json:"adjust,omitempty"`
	Grayscale bool      `json:"grayscale,omitempty"`
	Sharpen   *string   `json:"sharpen,omitempty"`
	Binarize  *Binarize `json:"binarize,omitempty"`
}

// OpsCrop 是自动去黑边的方式。
type OpsCrop struct {
	Mode string `json:"mode"`
}

// ParseOps 解析、校验页面给的 BatchOps：不认识的键、取值不对、一项都没开是 invalid_settings。rotate 写 0 或 null、
// orient、deskew、dewarp、holes、spine、grayscale 写 false 或 null、crop、despeckle、whiten、adjust、binarize 写 null 都当没开。
// orient 和 rotate 不能同时开；adjust 两项不能都是 0。
func ParseOps(raw json.RawMessage) (Ops, error) {
	var in struct {
		Rotate    *int      `json:"rotate"`
		Orient    *bool     `json:"orient"`
		Deskew    *bool     `json:"deskew"`
		Dewarp    *bool     `json:"dewarp"`
		Crop      *OpsCrop  `json:"crop"`
		Holes     *bool     `json:"holes"`
		Spine     *bool     `json:"spine"`
		Despeckle *string   `json:"despeckle"`
		Whiten    *string   `json:"whiten"`
		Adjust    *Adjust   `json:"adjust"`
		Grayscale *bool     `json:"grayscale"`
		Sharpen   *string   `json:"sharpen"`
		Binarize  *Binarize `json:"binarize"`
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return Ops{}, invalid("批量处理的参数（ops）要是一个对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return Ops{}, invalid("批量处理的参数不对：%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Ops{}, invalid("批量处理的参数后面还有多余的内容")
	}
	var ops Ops
	if in.Rotate != nil {
		switch *in.Rotate {
		case 0, 90, 180, 270:
			ops.Rotate = *in.Rotate
		default:
			return Ops{}, invalid("批量旋转只能是 90、180、270 度，不能是 %d", *in.Rotate)
		}
	}
	ops.Orient = in.Orient != nil && *in.Orient
	if ops.Orient && ops.Rotate != 0 {
		return Ops{}, invalid("自动转正和旋转只能开一个")
	}
	ops.Deskew = in.Deskew != nil && *in.Deskew
	ops.Dewarp = in.Dewarp != nil && *in.Dewarp
	ops.Spine = in.Spine != nil && *in.Spine
	if in.Crop != nil {
		if in.Crop.Mode != CropCut && in.Crop.Mode != CropFill {
			return Ops{}, invalid("去黑边的方式只能是 cut（裁掉）或 fill（涂白）")
		}
		ops.Crop = &OpsCrop{Mode: in.Crop.Mode}
	}
	ops.Holes = in.Holes != nil && *in.Holes
	for _, v := range []*string{in.Despeckle, in.Whiten, in.Sharpen} {
		if v != nil && !levels[*v] {
			return Ops{}, invalid("去噪点、背景白化、锐化只能是 small、medium、large 或 null")
		}
	}
	if a := in.Adjust; a != nil {
		if a.Brightness < -MaxAdjust || a.Brightness > MaxAdjust || a.Contrast < -MaxAdjust || a.Contrast > MaxAdjust {
			return Ops{}, invalid("亮度、对比度要在 −100 到 100 之间")
		}
		if a.Brightness == 0 && a.Contrast == 0 {
			return Ops{}, invalid("亮度、对比度不能都是 0")
		}
	}
	if b := in.Binarize; b != nil && (b.Threshold < 0 || b.Threshold > 255) {
		return Ops{}, invalid("二值化的阈值要在 0（自动）到 255 之间")
	}
	ops.Despeckle, ops.Whiten, ops.Adjust, ops.Sharpen, ops.Binarize = in.Despeckle, in.Whiten, in.Adjust, in.Sharpen, in.Binarize
	ops.Grayscale = in.Grayscale != nil && *in.Grayscale
	if ops.Rotate == 0 && !ops.Orient && !ops.Deskew && !ops.Dewarp && ops.Crop == nil && !ops.Holes && !ops.Spine &&
		ops.Despeckle == nil && ops.Whiten == nil && ops.Adjust == nil && !ops.Grayscale && ops.Sharpen == nil &&
		ops.Binarize == nil {
		return Ops{}, invalid("批量处理至少要开一项")
	}
	return ops, nil
}

// Detector 是合并时的自动检测（[Preview.Detector] 给出）。
type Detector interface {
	// DetectOrient 在原图（只按文件里的方向转正）上测文字的方向（方向模型优先、规则法兜底）：返回这一页应该用的
	// settings.rotate；测不出时 ok 为 false。
	DetectOrient() (rotate int, ok bool)
	// DetectDeskew 在按 deg 转过、没纠斜的图上测倾斜；测不出时 ok 为 false。
	DetectDeskew(deg int) (angle float64, ok bool)
	// DetectDewarp 在按 deg、angle 转过、纠斜之后的图上测文字行的弯曲（M14）；测不出、行本来就直为 nil。
	DetectDewarp(deg int, angle float64) *Dewarp
	// DetectCrop 在按 deg、angle 转过、纠斜、按 dw 弯曲矫正之后的图上找纸面（全尺寸的框）；找不到为 nil。
	DetectCrop(deg int, angle float64, dw *Dewarp) *Crop
	// DetectHoles 在同 DetectCrop 的图上找装订孔（全尺寸的框，Auto 为 true）；没找到为空。
	DetectHoles(deg int, angle float64, dw *Dewarp) []EraseBox
	// DetectLayout 用 [Env] 的版面检测器在按 deg 转过、没纠斜的图上找 want 里的几样（印章 M19-3，照片 M21-3；layoutdetect.go），
	// 一次找完：框是原图转正后的全尺寸坐标（settings.seals、settings.photos 的坐标系），分数高的在前、印章最多 MaxSeals 个、照片
	// 最多 MaxPhotos 个。没给检测器、测不了时见 [FindResult]。
	DetectLayout(deg int, want LayoutWant) LayoutResult
	// DetectSpine 在按 st 的旋转、纠斜、弯曲矫正、擦除、裁剪生成到书脊阴影这一步的输入上找书脊阴影（M21-3，spine.go）：找得到
	// 时 true。1 位黑白的原图总是 false（不做书脊阴影）。
	DetectSpine(st Settings) bool
}

// RotateSettings 在 st 上再顺时针转 delta 度（0、90、180、270）：原来有裁剪框、擦除框的，框跟着转（和 web 的 rotateCrop
// 同一个换算：转 90 时 x' = H − (y+h)、y' = x、宽高互换，W×H 是原来转过之后的全尺寸）。w×h 是转正后原图的全尺寸。
// 纠斜绕画布中心转，和 90° 的整数倍旋转可以交换，所以框跟着转仍框住同样的内容。弯曲矫正的网格转不了，原样留着，由 [Merge]
// 决定重测（[DewarpStale]）。不改 st。
func RotateSettings(st Settings, delta, w, h int) Settings {
	out := st.clone()
	delta = ((delta % 360) + 360) % 360
	if delta == 0 {
		return out
	}
	W, H := GeometrySize(w, h, st.Rotate)
	turn := func(x, y, bw, bh *int) {
		switch delta {
		case 90:
			*x, *y, *bw, *bh = H-(*y+*bh), *x, *bh, *bw
		case 180:
			*x, *y = W-(*x+*bw), H-(*y+*bh)
		case 270:
			*x, *y, *bw, *bh = *y, W-(*x+*bw), *bh, *bw
		}
	}
	if c := out.Crop; c != nil {
		turn(&c.X, &c.Y, &c.W, &c.H)
	}
	for i := range out.Erase {
		e := &out.Erase[i]
		turn(&e.X, &e.Y, &e.W, &e.H)
	}
	out.Rotate = (st.Rotate + delta) % 360
	return out
}

// DewarpStale：cur 的弯曲矫正网格对不上按 rotate、angle（纠斜的角度，不纠斜是 0）转过、纠斜的图了——原来有网格，方向或纠斜
// 的角度变了。合并（[Merge]）、自动检测（imageedit_detect）遇到时按新的图重测网格。
func DewarpStale(cur Settings, rotate int, angle float64) bool {
	return cur.Dewarp != nil && (rotate != cur.Rotate || angle != deskewAngle(cur.Deskew))
}

// Merge 按批量的参数改一页的 settings（BRIDGE.md"每页的合并"）：先转（或自动转正：在原图上测方向，rotate 写成测出的角度；
// 测不出不变；框都跟着转），再自动纠斜（在转过、没纠斜的图上测；|角度| < 0.3 → 不纠斜，测不出 → 不变），再弯曲矫正（M14：
// 在转过、纠斜之后的图上测，测不出、行本来就直 → 不矫正；没开弯曲矫正、但原来的网格对不上了的（[DewarpStale]）同样重测），
// 再自动去黑边（在转过、纠斜、弯曲矫正之后的图上测；找不到 → 不变），再去装订孔（同去黑边的图上找；找到的换掉原来 auto 的
// 擦除框，手动的保留，合起来最多 MaxErase 个；没找到 → 不变），再书脊阴影（M14；M21-3 起在书脊阴影这一步的输入上找不到时不写，
// 保持原来的），再写上去噪点、背景白化、亮度对比度、灰度、锐化、二值化（[WithCleanup]），最后开了背景白化或二值化（M21-4）、原来
// 没有照片框时找一次照片（M21-3：测了写进 photos，没有照片写 `[]`，测不了不写）。纠斜的角度或网格变了时（M14-4a），原来自动测出的
// 裁剪框、擦除框框的是挪动之前的内容：没开去黑边、去装订孔也按新的图重测（裁剪的方式不变；找不到、没找到不变），手画的框不动。
// 检测都在清理之前的图上做。w×h 是转正后原图的全尺寸；mode 是原图的颜色（文件头的 ColorMode）：1 位黑白的原图不写书脊阴影（和背景白化、锐化一样对它没有
// 效果，写了只会出一个像素不变的新版本）。不改 cur。
func Merge(cur Settings, ops Ops, w, h int, mode imagehdr.ColorMode, d Detector) Settings {
	delta := ops.Rotate
	if ops.Orient {
		delta = 0
		if r, ok := d.DetectOrient(); ok {
			delta = r - cur.Rotate
		}
	}
	st := RotateSettings(cur, delta, w, h)
	if ops.Deskew {
		if a, ok := d.DetectDeskew(st.Rotate); ok {
			if math.Abs(a) < DeskewMin {
				st.Deskew = nil
			} else {
				st.Deskew = &Deskew{Angle: a, Auto: true}
			}
		}
	}
	var mode0 string
	if ops.Crop != nil {
		mode0 = ops.Crop.Mode
	}
	st = settle(cur, st, ops.Dewarp, mode0, ops.Holes, d)
	if ops.Spine && mode != imagehdr.ColorBW && d.DetectSpine(st) { // 找不到书脊阴影：不写（保持原来的，M21-3）
		st.Spine = true
	}
	st = WithCleanup(st, ops, mode)
	// 照片框（M21-3、M21-4）：测了才写，测不了照旧。
	if (ops.Whiten != nil || ops.Binarize != nil) && mode != imagehdr.ColorBW && st.Photos == nil {
		if found := d.DetectLayout(st.Rotate, LayoutWant{Photos: true}).Photos; found.Status == FindDetected {
			st.Photos = append([]PhotoBox{}, found.Boxes...)
		}
	}
	return st
}

// Resettle：st 是在 prev 上改了方向、纠斜角度之后的参数（M17 的操作列表，imaging/imageops），按 [Merge] 的同一套规则把跟着
// 要重测的重测：原来的网格对不上了（[DewarpStale]）重测网格；纠斜的角度或网格变了，原来自动测出的裁剪框、装订孔框按新的图
// 重测（找不到、没找到不变），手画的框不动。不改 prev、st 指向的值以外的东西：返回的是 st（调用方给的是自己的副本）。
func Resettle(prev, st Settings, d Detector) Settings {
	return settle(prev, st, false, "", false, d)
}

// settle 是 [Merge] 里旋转、纠斜之后的几步：弯曲矫正（dewarp 为 true，或原来的网格对不上了）→ 去黑边（cropMode 不为空，或
// 角度、网格变了而原来的框是自动的）→ 去装订孔（holes 为 true，或角度、网格变了而原来有自动的框）。cur 是这一页原来的参数。
func settle(cur, st Settings, dewarp bool, cropMode string, holes bool, d Detector) Settings {
	angle := deskewAngle(st.Deskew)
	if dewarp || DewarpStale(cur, st.Rotate, angle) {
		st.Dewarp = d.DetectDewarp(st.Rotate, angle)
	}
	moved := angle != deskewAngle(cur.Deskew) || !st.Dewarp.same(cur.Dewarp)
	if c := st.Crop; cropMode != "" || (moved && c != nil && c.Auto) {
		if found := d.DetectCrop(st.Rotate, angle, st.Dewarp); found != nil {
			found.Auto = true
			if cropMode != "" {
				found.Mode = cropMode
			} else {
				found.Mode = c.Mode
			}
			st.Crop = found
		}
	}
	if holes || (moved && slices.ContainsFunc(st.Erase, func(e EraseBox) bool { return e.Auto })) {
		if found := d.DetectHoles(st.Rotate, angle, st.Dewarp); len(found) > 0 {
			var erase []EraseBox
			for _, e := range st.Erase {
				if !e.Auto {
					erase = append(erase, e)
				}
			}
			for _, e := range found {
				if len(erase) >= MaxErase {
					break
				}
				e.Auto = true
				erase = append(erase, e)
			}
			st.Erase = erase
		}
	}
	return st
}

// Clone 复制一份参数（指针、切片指向的值也复制）。
func (st Settings) Clone() Settings { return st.clone() }

// Equal：两个网格一样（都是 nil 也算）。
func (d *Dewarp) Equal(o *Dewarp) bool { return d.same(o) }

// WithCleanup 把批量参数里开着的去噪点、背景白化、亮度对比度、灰度、锐化、二值化写进 st（其他项不动）。mode 是原图的颜色：
// 对它没有效果的项不写——灰度只写给彩色的原图，背景白化、锐化不写给 1 位黑白的原图（不写才和原来的参数一样、[Same] 判为
// 没变化，不出像素不变的新版本）；去噪点、亮度对比度、二值化对 1 位黑白的原图有效果，照写。批量生成时先用它得到初始参数
// （[GenerateOptions.Prepare] 不能改输出格式、不能另开这几项：输出格式、内存预算按初始参数定；这时还不知道原图的颜色，mode
// 给 imagehdr.ColorColor，几项都写上），合并的结果里这几项和它一样或者少写。不改 st。
func WithCleanup(st Settings, ops Ops, mode imagehdr.ColorMode) Settings {
	out := st.clone()
	bilevel := mode == imagehdr.ColorBW
	if ops.Despeckle != nil {
		v := *ops.Despeckle
		out.Despeckle = &v
	}
	if ops.Whiten != nil && !bilevel {
		v := *ops.Whiten
		out.Whiten = &v
	}
	if ops.Adjust != nil {
		v := *ops.Adjust
		out.Adjust = &v
	}
	if ops.Grayscale && mode == imagehdr.ColorColor {
		out.Grayscale = true
	}
	if ops.Sharpen != nil && !bilevel {
		v := *ops.Sharpen
		out.Sharpen = &v
	}
	if ops.Binarize != nil {
		v := *ops.Binarize
		out.Binarize = &v
	}
	return out
}

// Same：两组参数生成的图一样——不看 auto，纠斜 0° 和不纠斜一样，擦除框不看先后，亮度对比度都是 0 和不调一样，弯曲矫正的
// 网格按值比；章框（M19-3）只在开了印章增强或文字增强时比（不看先后，没有和空的不一样）；照片框（M21-3）只在开了背景白化、去噪点或
// 二值化（M21-4）时比（不看先后，没有和空的一样：都不保住什么）；局部处理的框（M22-3）逐项比（文字增强、去噪点的框也算开了这一项）。
// 批量里一样的页跳过（参数没有变化）。
func Same(a, b Settings) bool {
	if a.Rotate != b.Rotate || deskewAngle(a.Deskew) != deskewAngle(b.Deskew) || !a.Dewarp.same(b.Dewarp) ||
		a.Spine != b.Spine {
		return false
	}
	if (a.Crop == nil) != (b.Crop == nil) {
		return false
	}
	if a.Crop != nil {
		x, y := *a.Crop, *b.Crop
		x.Auto, y.Auto = false, false
		if x != y {
			return false
		}
	}
	if !sameBoxes(a.Erase, b.Erase) {
		return false
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	bin := func(p *Binarize) int {
		if p == nil {
			return -1
		}
		return p.Threshold
	}
	adj := func(p *Adjust) Adjust {
		if p == nil {
			return Adjust{}
		}
		return *p
	}
	return str(a.Despeckle) == str(b.Despeckle) && str(a.Whiten) == str(b.Whiten) && str(a.Seal) == str(b.Seal) &&
		str(a.TextEnhance) == str(b.TextEnhance) && adj(a.Adjust) == adj(b.Adjust) &&
		a.Grayscale == b.Grayscale && str(a.Sharpen) == str(b.Sharpen) && bin(a.Binarize) == bin(b.Binarize) &&
		(a.Seal == nil && !a.textOn() || sameBoxSet(a.Seals, b.Seals)) &&
		(a.Whiten == nil && !a.despeckleOn() && a.Binarize == nil || samePhotos(a.Photos, b.Photos)) &&
		sameAreas(a.Areas, b.Areas)
}

// deskewAngle 是纠斜的角度（不纠斜是 0）。
func deskewAngle(d *Deskew) float64 {
	if d == nil {
		return 0
	}
	return d.Angle
}

// sameBoxes：两组擦除框一样（不看先后、不看 auto）。
func sameBoxes(a, b []EraseBox) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(s []EraseBox) []EraseBox {
		out := make([]EraseBox, len(s))
		for i, e := range s {
			e.Auto = false
			out[i] = e
		}
		slices.SortFunc(out, func(p, q EraseBox) int {
			return cmp.Or(cmp.Compare(p.X, q.X), cmp.Compare(p.Y, q.Y), cmp.Compare(p.W, q.W), cmp.Compare(p.H, q.H))
		})
		return out
	}
	return slices.Equal(key(a), key(b))
}

// clone 复制一份（指针、切片指向的值也复制）。
func (st Settings) clone() Settings {
	out := st
	if st.Deskew != nil {
		d := *st.Deskew
		out.Deskew = &d
	}
	out.Dewarp = st.Dewarp.clone()
	if st.Crop != nil {
		c := *st.Crop
		out.Crop = &c
	}
	out.Erase = slices.Clone(st.Erase)
	if st.Despeckle != nil {
		v := *st.Despeckle
		out.Despeckle = &v
	}
	if st.Whiten != nil {
		v := *st.Whiten
		out.Whiten = &v
	}
	if st.Seal != nil {
		v := *st.Seal
		out.Seal = &v
	}
	if st.TextEnhance != nil {
		v := *st.TextEnhance
		out.TextEnhance = &v
	}
	out.Seals = slices.Clone(st.Seals) // nil 还是 nil，空的还是空的
	out.Photos = slices.Clone(st.Photos)
	out.Areas = st.Areas.Clone()
	if st.Adjust != nil {
		v := *st.Adjust
		out.Adjust = &v
	}
	if st.Sharpen != nil {
		v := *st.Sharpen
		out.Sharpen = &v
	}
	if st.Binarize != nil {
		v := *st.Binarize
		out.Binarize = &v
	}
	return out
}
