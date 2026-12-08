package imageedit

import (
	"cmp"
	"slices"
)

// 几何变了之后跟着重测（[Resettle]，操作列表的合成用，imaging/imageops）和参数的比较（[Same]）。都是纯函数：自动测的部分由
// [Detector] 给（[Preview] 实现）。

// DeskewMin：自动纠斜测出的角度绝对值小于它时当作已经是正的（不纠斜）。
const DeskewMin = 0.3

// Detector 是合成操作列表时的自动检测（[Preview.Detector] 给出）。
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
// 纠斜绕画布中心转，和 90° 的整数倍旋转可以交换，所以框跟着转仍框住同样的内容。弯曲矫正的网格转不了，原样留着，由 [Resettle]
// 决定重测（[dewarpStale]）。不改 st。
func RotateSettings(st Settings, delta, w, h int) Settings {
	out := st.Clone()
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

// dewarpStale：cur 的弯曲矫正网格对不上按 rotate、angle（纠斜的角度，不纠斜是 0）转过、纠斜的图了——原来有网格，方向或纠斜
// 的角度变了。[Resettle] 遇到时按新的图重测网格。
func dewarpStale(cur Settings, rotate int, angle float64) bool {
	return cur.Dewarp != nil && (rotate != cur.Rotate || angle != deskewAngle(cur.Deskew))
}

// Resettle：st 是在 prev 上改了方向、纠斜角度、网格之后的参数（操作列表，imaging/imageops），把跟着要重测的重测：原来的网格对不上了
// （[dewarpStale]）重测网格；纠斜的角度或网格变了，原来自动测出的裁剪框（裁剪的方式不变）、装订孔框（换掉原来 auto 的，手画的保留，
// 合起来最多 MaxErase 个）按新的图重测（找不到、没找到不变），手画的框不动。不改 prev、st 指向的值以外的东西：返回的是 st（调用方给的
// 是自己的副本）。
func Resettle(prev, st Settings, d Detector) Settings {
	angle := deskewAngle(st.Deskew)
	if dewarpStale(prev, st.Rotate, angle) {
		st.Dewarp = d.DetectDewarp(st.Rotate, angle)
	}
	if angle == deskewAngle(prev.Deskew) && st.Dewarp.Equal(prev.Dewarp) {
		return st
	}
	if c := st.Crop; c != nil && c.Auto {
		if found := d.DetectCrop(st.Rotate, angle, st.Dewarp); found != nil {
			found.Auto, found.Mode = true, c.Mode
			st.Crop = found
		}
	}
	if slices.ContainsFunc(st.Erase, func(e EraseBox) bool { return e.Auto }) {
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

// Same：两组参数生成的图一样——不看 auto，纠斜 0° 和不纠斜一样，擦除框不看先后，亮度对比度都是 0 和不调一样，弯曲矫正的
// 网格按值比；章框（M19-3）只在开了印章增强或文字增强时比（不看先后，没有和空的不一样）；照片框（M21-3）只在开了背景白化、去噪点或
// 二值化（M21-4）时比（不看先后，没有和空的一样：都不保住什么）；局部处理的框（M22-3）逐项比（文字增强、去噪点的框也算开了这一项）。
// 批量里一样的页跳过（参数没有变化）。
func Same(a, b Settings) bool {
	if a.Rotate != b.Rotate || deskewAngle(a.Deskew) != deskewAngle(b.Deskew) || !a.Dewarp.Equal(b.Dewarp) ||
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

// Clone 复制一份参数（指针、切片指向的值也复制）。
func (st Settings) Clone() Settings {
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
