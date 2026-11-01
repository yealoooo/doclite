package imageedit

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
)

// 批量处理的参数和每页的合并（requirements 5.12"图像处理页"，client/BRIDGE.md"自动检测、批量处理"）：只改打开的项，
// 每页原来的其他参数保留。合并是纯函数：自动测的部分由 [Detector] 给（[Preview] 实现）。

// DeskewMin：自动纠斜测出的角度绝对值小于它时当作已经是正的（不纠斜）。
const DeskewMin = 0.3

// Ops 是批量处理的参数（BRIDGE.md 的 BatchOps）。
type Ops struct {
	// Rotate 是在每页原来的角度上再顺时针转的角度：90、180、270；0 是不转。
	Rotate int `json:"rotate,omitempty"`
	// Deskew：每页自动纠斜。
	Deskew bool `json:"deskew,omitempty"`
	// Crop：每页自动去黑边，Mode 是 cut 或 fill。
	Crop *OpsCrop `json:"crop,omitempty"`
	// Despeckle、Whiten、Binarize：每页的这一项写成它（M12-5）。
	Despeckle *string   `json:"despeckle,omitempty"`
	Whiten    *string   `json:"whiten,omitempty"`
	Binarize  *Binarize `json:"binarize,omitempty"`
}

// OpsCrop 是自动去黑边的方式。
type OpsCrop struct {
	Mode string `json:"mode"`
}

// ParseOps 解析、校验页面给的 BatchOps：不认识的键、取值不对、一项都没开是 invalid_settings。rotate 写 0 或 null、
// deskew 写 false 或 null、crop、despeckle、whiten、binarize 写 null 都当没开。
func ParseOps(raw json.RawMessage) (Ops, error) {
	var in struct {
		Rotate    *int      `json:"rotate"`
		Deskew    *bool     `json:"deskew"`
		Crop      *OpsCrop  `json:"crop"`
		Despeckle *string   `json:"despeckle"`
		Whiten    *string   `json:"whiten"`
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
	ops.Deskew = in.Deskew != nil && *in.Deskew
	if in.Crop != nil {
		if in.Crop.Mode != CropCut && in.Crop.Mode != CropFill {
			return Ops{}, invalid("去黑边的方式只能是 cut（裁掉）或 fill（涂白）")
		}
		ops.Crop = &OpsCrop{Mode: in.Crop.Mode}
	}
	for _, v := range []*string{in.Despeckle, in.Whiten} {
		if v != nil && !levels[*v] {
			return Ops{}, invalid("去噪点、背景白化只能是 small、medium、large 或 null")
		}
	}
	if b := in.Binarize; b != nil && (b.Threshold < 0 || b.Threshold > 255) {
		return Ops{}, invalid("二值化的阈值要在 0（自动）到 255 之间")
	}
	ops.Despeckle, ops.Whiten, ops.Binarize = in.Despeckle, in.Whiten, in.Binarize
	if ops.Rotate == 0 && !ops.Deskew && ops.Crop == nil && ops.Despeckle == nil && ops.Whiten == nil && ops.Binarize == nil {
		return Ops{}, invalid("批量处理至少要开一项")
	}
	return ops, nil
}

// Detector 是合并时的自动检测（[Preview] 实现）。
type Detector interface {
	// DetectDeskew 在按 deg 转过、没纠斜的图上测倾斜；测不出时 ok 为 false。
	DetectDeskew(deg int) (angle float64, ok bool)
	// DetectCrop 在按 deg、angle 转过、纠斜之后的图上找纸面（全尺寸的框）；找不到为 nil。
	DetectCrop(deg int, angle float64) *Crop
}

// RotateSettings 在 st 上再顺时针转 delta 度（0、90、180、270）：原来有裁剪框的，框跟着转（和 web 的 rotateCrop 同一个
// 换算：转 90 时 x' = H − (y+h)、y' = x、宽高互换，W×H 是原来转过之后的全尺寸）。w×h 是转正后原图的全尺寸。
// 纠斜绕画布中心转，和 90° 的整数倍旋转可以交换，所以框跟着转仍框住同样的内容。不改 st。
func RotateSettings(st Settings, delta, w, h int) Settings {
	out := st.clone()
	delta = ((delta % 360) + 360) % 360
	if delta == 0 {
		return out
	}
	W, H := GeometrySize(w, h, st.Rotate)
	if c := out.Crop; c != nil {
		x, y, cw, ch := c.X, c.Y, c.W, c.H
		switch delta {
		case 90:
			c.X, c.Y, c.W, c.H = H-(y+ch), x, ch, cw
		case 180:
			c.X, c.Y = W-(x+cw), H-(y+ch)
		case 270:
			c.X, c.Y, c.W, c.H = y, W-(x+cw), ch, cw
		}
	}
	out.Rotate = (st.Rotate + delta) % 360
	return out
}

// Merge 按批量的参数改一页的 settings（BRIDGE.md"每页的合并"）：先转（框跟着转），再自动纠斜（在转过、没纠斜的图上测；
// |角度| < 0.3 → 不纠斜，测不出 → 不变），再自动去黑边（在转过、纠斜之后的图上测；找不到 → 不变），最后写上去噪点、
// 背景白化、二值化（[WithCleanup]）。检测都在清理之前的图上做。w×h 是转正后原图的全尺寸。不改 cur。
func Merge(cur Settings, ops Ops, w, h int, d Detector) Settings {
	st := RotateSettings(cur, ops.Rotate, w, h)
	if ops.Deskew {
		if a, ok := d.DetectDeskew(st.Rotate); ok {
			if math.Abs(a) < DeskewMin {
				st.Deskew = nil
			} else {
				st.Deskew = &Deskew{Angle: a, Auto: true}
			}
		}
	}
	if ops.Crop != nil {
		var angle float64
		if st.Deskew != nil {
			angle = st.Deskew.Angle
		}
		if c := d.DetectCrop(st.Rotate, angle); c != nil {
			c.Mode, c.Auto = ops.Crop.Mode, true
			st.Crop = c
		}
	}
	return WithCleanup(st, ops)
}

// WithCleanup 把批量参数里开着的去噪点、背景白化、二值化写进 st（其他项不动）。批量生成时先用它得到初始参数
// （[GenerateOptions.Prepare] 不能开关这几项：输出格式、内存预算按初始参数定），合并的结果里这几项和它一样。不改 st。
func WithCleanup(st Settings, ops Ops) Settings {
	out := st.clone()
	if ops.Despeckle != nil {
		v := *ops.Despeckle
		out.Despeckle = &v
	}
	if ops.Whiten != nil {
		v := *ops.Whiten
		out.Whiten = &v
	}
	if ops.Binarize != nil {
		v := *ops.Binarize
		out.Binarize = &v
	}
	return out
}

// Same：两组参数生成的图一样——不看 auto，纠斜 0° 和不纠斜一样。批量里一样的页跳过（参数没有变化）。
func Same(a, b Settings) bool {
	angle := func(d *Deskew) float64 {
		if d == nil {
			return 0
		}
		return d.Angle
	}
	if a.Rotate != b.Rotate || angle(a.Deskew) != angle(b.Deskew) {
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
	return str(a.Despeckle) == str(b.Despeckle) && str(a.Whiten) == str(b.Whiten) && bin(a.Binarize) == bin(b.Binarize)
}

// clone 复制一份（指针指向的值也复制）。
func (st Settings) clone() Settings {
	out := st
	if st.Deskew != nil {
		d := *st.Deskew
		out.Deskew = &d
	}
	if st.Crop != nil {
		c := *st.Crop
		out.Crop = &c
	}
	if st.Despeckle != nil {
		v := *st.Despeckle
		out.Despeckle = &v
	}
	if st.Whiten != nil {
		v := *st.Whiten
		out.Whiten = &v
	}
	if st.Binarize != nil {
		v := *st.Binarize
		out.Binarize = &v
	}
	return out
}
