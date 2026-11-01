// Package imageedit 是修图的处理引擎（requirements 5.12、第 6 节"修图引擎"）：参数模型（edit_ops 的 settings）、
// 按固定顺序从原图生成（旋转 → 纠斜 → 裁剪 / 涂白 → 去噪点 → 背景白化 → 二值化）、按输出规则编码（JPEG 质量 95、
// PNG、1 位 PNG、TIFF Deflate，DPI 照抄原图）。纯算法加编码，不依赖壳；解码用 internal/imgdecode，读像素、转正
// 用 internal/tiles（和封面、切块同一套），内存预算和它们共用（tiles.MemoryBudget）。
//
// M12-2 只有旋转、手动纠斜、裁剪和涂白；去噪点、背景白化、二值化（M12-5）收到开着的值时报"暂不支持"。
// M12-4 加了自动纠斜、自动去黑边（detect.go，在预览的缩小图上测）和批量处理每页的参数合并（batch.go）。
// 同一组参数生成两次结果逐字节一样：几何变换全用整数运算（纠斜的三角函数只在开头算一次、换成定点数），
// 多线程只按行分工，压缩器是确定的。
package imageedit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
)

// Engine 是算法版本（edit_ops 的 engine）。算法改了要换一个，旧版本照旧，下次保存按新算法算。
const Engine = "doclite-client/1"

// Settings 是 edit_ops 的 settings（requirements 5.12）：每项一个开关加参数，没开的项是 null 或不写。
// 坐标、尺寸都是全尺寸原图（转正后）上的像素。
type Settings struct {
	// Rotate 是顺时针旋转的角度：0、90、180、270。
	Rotate int `json:"rotate"`
	// Deskew 是纠斜：在旋转之后再转 Angle 度（−15～15，正数顺时针，同 CSS 的 rotate），画布尺寸不变、转出去的角补白。
	Deskew *Deskew `json:"deskew,omitempty"`
	// Crop 是裁剪框（旋转、纠斜之后的像素）：cut 裁掉框外，fill 框外涂白、尺寸不变。
	Crop *Crop `json:"crop,omitempty"`
	// 以下三项是 M12-5 的：despeckle、whiten 是 small / medium / large，binarize.threshold 0 = 自动、1–255 手动。
	Despeckle *string   `json:"despeckle,omitempty"`
	Whiten    *string   `json:"whiten,omitempty"`
	Binarize  *Binarize `json:"binarize,omitempty"`
}

// Deskew 是纠斜的参数。Auto 只用来在界面上显示"自动"（角度记成具体数值）。
type Deskew struct {
	Angle float64 `json:"angle"`
	Auto  bool    `json:"auto,omitempty"`
}

// Crop 是裁剪框。Auto 同 Deskew.Auto。
type Crop struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	W    int    `json:"w"`
	H    int    `json:"h"`
	Mode string `json:"mode"`
	Auto bool   `json:"auto,omitempty"`
}

// Binarize 是二值化的参数。
type Binarize struct {
	Threshold int `json:"threshold"`
}

// 裁剪的方式。
const (
	CropCut  = "cut"
	CropFill = "fill"
)

// MaxDeskew 是纠斜角度的上限（度）。
const MaxDeskew = 15.0

// 错误码（Error.Code）。解码失败时是 imgdecode 的 Kind：unsupported_format、unsupported、corrupt、io。
const (
	CodeInvalidSettings = "invalid_settings"  // 参数不对（含裁剪框超出旋转、纠斜后的图）
	CodeNotSupportedYet = "not_supported_yet" // 去噪点、背景白化、二值化（这一版还没有）
	CodeTooLarge        = "too_large"         // 超过内存预算、像素上限：这张图太大，不能在本机修
	CodeCanceled        = "canceled"          // ctx 到期或取消
)

// Error 是引擎的错误：Code 见上，Msg 是给人看的中文（不带本机路径）。
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

func invalid(format string, args ...any) *Error { return errorf(CodeInvalidSettings, format, args...) }

// levels 是去噪点、背景白化的档位。
var levels = map[string]bool{"small": true, "medium": true, "large": true}

// ParseSettings 解析、校验页面给的 settings（JSON 对象）：不认识的键、类型不对、取值超出范围是 invalid_settings；
// 去噪点、背景白化、二值化开着时是 not_supported_yet。裁剪框是否在图内要知道图的尺寸，见 [Settings.Check]。
func ParseSettings(raw json.RawMessage) (Settings, error) {
	var st Settings
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return st, invalid("修图参数（settings）要是一个对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&st); err != nil {
		return Settings{}, invalid("修图参数不对：%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Settings{}, invalid("修图参数后面还有多余的内容")
	}
	switch st.Rotate {
	case 0, 90, 180, 270:
	default:
		return Settings{}, invalid("旋转只能是 0、90、180、270 度，不能是 %d", st.Rotate)
	}
	if d := st.Deskew; d != nil && (math.IsNaN(d.Angle) || math.Abs(d.Angle) > MaxDeskew) {
		return Settings{}, invalid("纠斜角度要在 −15° 到 15° 之间")
	}
	if c := st.Crop; c != nil {
		if c.W <= 0 || c.H <= 0 || c.X < 0 || c.Y < 0 {
			return Settings{}, invalid("裁剪框不对（x、y 不能是负数，宽高要大于 0）")
		}
		if c.Mode != CropCut && c.Mode != CropFill {
			return Settings{}, invalid("裁剪的方式只能是 cut（裁掉）或 fill（涂白）")
		}
	}
	for _, v := range []*string{st.Despeckle, st.Whiten} {
		if v != nil && !levels[*v] {
			return Settings{}, invalid("去噪点、背景白化只能是 small、medium、large 或 null")
		}
	}
	if b := st.Binarize; b != nil && (b.Threshold < 0 || b.Threshold > 255) {
		return Settings{}, invalid("二值化的阈值要在 0（自动）到 255 之间")
	}
	if st.Despeckle != nil || st.Whiten != nil || st.Binarize != nil {
		return Settings{}, errorf(CodeNotSupportedYet, "这个版本的客户端还不能去噪点、背景白化、二值化")
	}
	return st, nil
}

// GeometrySize 是 w×h（转正后的原图）旋转、纠斜之后的尺寸：转 90、270 度宽高交换，纠斜不改画布尺寸。
// 裁剪框的坐标就在这个尺寸里。
func GeometrySize(w, h, rotate int) (int, int) {
	if rotate == 90 || rotate == 270 {
		return h, w
	}
	return w, h
}

// Check 核对裁剪框在 w×h（转正后的原图全尺寸）旋转、纠斜之后的图内。
func (st Settings) Check(w, h int) error {
	c := st.Crop
	if c == nil {
		return nil
	}
	gw, gh := GeometrySize(w, h, st.Rotate)
	if c.X+c.W > gw || c.Y+c.H > gh {
		return invalid("裁剪框（%d, %d, %d×%d）超出了旋转、纠斜之后的图（%d×%d）", c.X, c.Y, c.W, c.H, gw, gh)
	}
	return nil
}

// OutputSize 是保存时生成的图的尺寸（w×h 是转正后的原图全尺寸）：裁掉时是裁剪框的大小，否则同 [GeometrySize]。
func (st Settings) OutputSize(w, h int) (int, int) {
	if c := st.Crop; c != nil && c.Mode == CropCut {
		return c.W, c.H
	}
	return GeometrySize(w, h, st.Rotate)
}

// EditOps 组出上传时的 edit_ops：`{"engine","settings","batch_id"?}`（requirements 5.12）。settings 是校验过的、
// 规整后的写法（没开的项不写）。
func EditOps(st Settings, batchID string) ([]byte, error) {
	return json.Marshal(struct {
		Engine   string   `json:"engine"`
		Settings Settings `json:"settings"`
		BatchID  string   `json:"batch_id,omitempty"`
	}{Engine, st, batchID})
}
