// Package imageedit 是修图的处理引擎（requirements 5.12、第 6 节"修图引擎"）：参数模型（edit_ops 的 settings）、
// 按固定顺序从原图生成（旋转 → 纠斜 → 弯曲矫正 → 擦除 → 裁剪 / 涂白 → 书脊阴影 → 去噪点 → 背景白化 → 印章增强 → 文字增强 →
// 亮度对比度 → 灰度 → 锐化 → 二值化）、按输出规则编码（JPEG 质量 95、PNG、1 位 TIFF G4、TIFF Deflate，DPI 照抄原图，带上原图的 ICC 和 EXIF 的几项）。
// 纯算法，不依赖调用方（客户端、服务端都用，在共用模块 imaging）；解码、读像素、转正用 imaging/imgdecode，编码用 imaging/imgencode，
// 基础类型（图、框）在 imaging/raster；模型、内存预算（imaging/membudget）、像素上限由调用方建的 [Env] 给，没有全局状态。
//
// 各步在哪：旋转、纠斜、裁剪和涂白（geometry.go）；自动纠斜、自动去黑边（detect.go、cropband.go，在预览的缩小图上测）；几何变了
// 之后跟着重测、参数的比较（resettle.go，操作列表的合成用，imaging/imageops）；去噪点、背景白化（cleanup.go）、二值化（binarize.go）；
// 自动转正（orient.go）、擦除和找装订孔（erase.go、holes.go）、亮度对比度和灰度（adjust.go）；弯曲矫正（dewarp.go）、书脊阴影
// （spine.go）、锐化（sharpen.go）；印章增强（seal.go）；文字增强（textenhance.go，用文字检测模型找文字行）；章框 seals（seals.go：
// 印章增强、文字增强按框分哪里是印章，框由调用方给的版面检测器找）；照片框 photos（photos.go：背景白化、去噪点保住照片）；局部处理
// areas（areas.go：文字增强、去噪点、锐化、亮度对比度只处理框里的，没有 areas 时结果逐字节不变）。背景白化的纸色改成能跟上阴影时
// 引擎版本换成 doclite-client/2，书脊阴影、文字增强按真实扫描件改过之后换成 doclite-client/3。
// 同一组参数生成两次结果逐字节一样：几何变换、清理全用整数运算（纠斜的三角函数只在开头算一次、换成定点数；清理用
// 查表和定点数），多线程只按行分工，压缩器是确定的。
package imageedit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strings"
)

// Engine 是算法版本（edit_ops 的 engine）。算法改了要换一个，旧版本照旧，下次保存按新算法算。
// doclite-client/2：去噪点、背景白化的纸色能跟上阴影（cleanup.go），同样的参数结果和 /1 不一样。
// doclite-client/3（按真实扫描件改的生成时才算的几项，同样的参数结果和 /2 不一样；参数、操作、结果的意思都不变）：
//   - 书脊阴影（spine.go）：贴边的只找沿纸的长边的（上下页边的阴影不当书脊）；黑边按纸面的 50% 以下算、不提亮；只在一头的阴影
//     （折页图纸中间只在下半段的折缝）也找；提亮按 1.5 mm 的格子算、彩色图三个通道各自提亮、提亮后的颗粒不放大；
//   - 文字增强（textenhance.go）：文字行里的纸面按局部的算，阴影里的字行不再整框压暗成深色方块；
//   - 去噪点（cleanup.go）：彩色图另去孤立的黄褐色的斑（约 1 mm 的霉斑、锈斑）。
//   - 二值化（binarize.go）：自动阈值按纸色归一后按局部定（Sauvola），不再整页一个阈值；照片框里用误差扩散的点（自动、
//     手动都是）。手动阈值、没有照片框时和 /2 一样。
const Engine = "doclite-client/3"

// Settings 是 edit_ops 的 settings（requirements 5.12）：每项一个开关加参数，没开的项是 null 或不写。
// 坐标、尺寸都是全尺寸原图（转正后）上的像素。
type Settings struct {
	// Rotate 是顺时针旋转的角度：0、90、180、270。
	Rotate int `json:"rotate"`
	// Deskew 是纠斜：在旋转之后再转 Angle 度（−15～15，正数顺时针，同 CSS 的 rotate），画布尺寸不变、转出去的角补白。
	Deskew *Deskew `json:"deskew,omitempty"`
	// Dewarp 是弯曲矫正的位移网格（dewarp.go）：只由自动检测给出；位移全是 0 的规整成 nil（不写）。
	Dewarp *Dewarp `json:"dewarp,omitempty"`
	// Erase 是擦除框（旋转、纠斜之后的像素，同 Crop 的坐标系；最多 MaxErase 个）：框里填成周围的纸色。
	// 规整后空的是 nil（不写）。
	Erase []EraseBox `json:"erase,omitempty"`
	// Crop 是裁剪框（旋转、纠斜之后的像素）：cut 裁掉框外，fill 框外涂白、尺寸不变。
	Crop *Crop `json:"crop,omitempty"`
	// Spine：书脊阴影（spine.go）；false 不写。
	Spine bool `json:"spine,omitempty"`
	// Edge：纸边（edge.go，一键处理用）：纸边外剩下的补成纸色、页边往纸色提亮；false 不写。
	Edge bool `json:"edge,omitempty"`
	// 清理（cleanup.go）：despeckle、whiten 是 small / medium / large，binarize.threshold 0 = 自动、1–255 手动
	// （亮度低于阈值的算黑）。
	Despeckle *string `json:"despeckle,omitempty"`
	Whiten    *string `json:"whiten,omitempty"`
	// Flatten 是背景平滑（M29-3，一键处理的"背景保留"滑杆；cleanup.go 的 [whitenRaster] 带 [flattenMix]）：整页的纸面按局部纸色归一、
	// 走背景白化小档的曲线，再染回这一页的纸色（不刷白），和原图按强度（1～100，百分之几）混合——阴影、深浅不匀、复印的底灰往这页
	// 纸的颜色拉平，字按同一比例。开了背景白化时不做（白化已经拉平了）；1 位黑白的原图、纸面太暗的图不做。
	Flatten *int `json:"flatten,omitempty"`
	// Seal 是印章增强（seal.go）：small / medium / large；只对彩色原图有效果。
	Seal *string `json:"seal,omitempty"`
	// TextEnhance 是文字增强（textenhance.go）：small / medium / large；要文字检测模型，1 位黑白的原图不做。
	TextEnhance *string `json:"text_enhance,omitempty"`
	// Seals 是章框（seals.go）：印章增强、文字增强按它分哪里是印章。坐标是原图按文件里的方向转正后的全尺寸像素（不受
	// 旋转、纠斜、弯曲矫正、裁剪影响），最多 MaxSeals 个，超出图的部分生成时不算。nil（不写）= 没测过，按颜色（印章增强
	// 全图按颜色加深，文字增强印章色都不加深）；空的 = 测过、没有章（印章增强什么都不加深，文字增强红字当普通的字加深）；有框 =
	// 印章增强只加深框里的，文字增强只有框里的印章色不加深。nil 和空的意思不一样：空的照样写成 `[]`（omitzero），规整时不变成 nil。
	Seals []SealBox `json:"seals,omitzero"`
	// Photos 是照片框（photos.go）：背景白化、去噪点按它保住照片（框里不拉白、不去噪点），二值化在框里用误差扩散的点。
	// 写法、坐标系同 Seals，最多 MaxPhotos 个。nil（不写）= 没测过，空的 = 测过、没有照片，两种生成的结果一样（白化、二值化照旧）；
	// 空的照样写成 `[]`（omitzero）。
	Photos []PhotoBox `json:"photos,omitzero"`
	// Areas 是局部处理的框（areas.go）：文字增强、去噪点、锐化、亮度对比度只处理框里的（框里的效果是整页的加上框的）。坐标系同
	// Seals，四种合起来最多 MaxAreas 个。规整后空的组去掉、全空的是 nil（不写）；没有时和没有这一项逐字节一样。
	Areas *Areas `json:"areas,omitempty"`
	// Adjust 是亮度、对比度（各 −100～100）：两项都是 0 时规整成 nil（不写）。
	Adjust *Adjust `json:"adjust,omitempty"`
	// Grayscale：彩色转灰度；false 不写。
	Grayscale bool `json:"grayscale,omitempty"`
	// Sharpen 是锐化（sharpen.go）：small / medium / large。
	Sharpen  *string   `json:"sharpen,omitempty"`
	Binarize *Binarize `json:"binarize,omitempty"`
}

// EraseBox 是一个擦除框。Auto 是"找装订孔"找到的（只用来显示；批量"去装订孔"只换掉 auto 的框）。
type EraseBox struct {
	X    int  `json:"x"`
	Y    int  `json:"y"`
	W    int  `json:"w"`
	H    int  `json:"h"`
	Auto bool `json:"auto,omitempty"`
}

// Adjust 是亮度、对比度（公式见 adjust.go）。
type Adjust struct {
	Brightness int `json:"brightness"`
	Contrast   int `json:"contrast"`
}

// Deskew 是纠斜的参数。Auto 只用来在界面上显示"自动"（角度记成具体数值）。
type Deskew struct {
	Angle float64 `json:"angle"`
	Auto  bool    `json:"auto,omitempty"`
}

// Degrees 是纠斜的角度（d 为 nil、不纠斜时是 0）。
func (d *Deskew) Degrees() float64 {
	if d == nil {
		return 0
	}
	return d.Angle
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

// MaxErase 是擦除框的个数上限；MaxAdjust 是亮度、对比度的绝对值上限；MaxFlatten 是背景平滑的强度上限。
const (
	MaxErase   = 30
	MaxAdjust  = 100
	MaxFlatten = 100
)

// 错误码（Error.Code）。解码失败时是 imgdecode 的 Kind：unsupported_format、unsupported、corrupt、io。
const (
	CodeInvalidSettings = "invalid_settings" // 参数不对（含裁剪框超出旋转、纠斜后的图）
	CodeTooLarge        = "too_large"        // 超过内存预算、像素上限：这张图太大
	CodeCanceled        = "canceled"         // ctx 到期或取消
	// CodeModelUnavailable：开了文字增强，但文字检测模型用不了。
	CodeModelUnavailable = "model_unavailable"
)

// Error 是引擎的错误：Code 见上，Msg 是给人看的中文（不带本机路径，也不写调用方的说法：调用方要用自己的话时按 Code 和下面的
// 数据换）。
type Error struct {
	Code string
	Msg  string
	// Width、Height、Need、Limit 只有超过内存预算的 too_large 才有：原图转正后的宽高，处理要的内存和预算的上限（字节）。
	Width, Height int
	Need, Limit   int64
	// NoModels：model_unavailable 里 [Env] 没给模型的那种。
	NoModels bool
}

func (e *Error) Error() string { return e.Msg }

func errorf(code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

func invalid(format string, args ...any) *Error { return errorf(CodeInvalidSettings, format, args...) }

// Level 是档位：去噪点、背景白化、印章增强、文字增强、锐化（整页的和局部处理的框）的 small、medium、large。参数里照旧写成字符串，
// 校验、比大小都经过它（[Level.Rank]）。
type Level string

const (
	LevelSmall  Level = "small"
	LevelMedium Level = "medium"
	LevelLarge  Level = "large"
)

// levelsByRank 是按 [Level.Rank] 排的档（下标 0 不是档）。
var levelsByRank = [4]Level{"", LevelSmall, LevelMedium, LevelLarge}

// Rank 是档的大小：small 1、medium 2、large 3（取大的时比它）；不是这三档是 0（校验用）。
func (l Level) Rank() int {
	for r := 1; r < len(levelsByRank); r++ {
		if levelsByRank[r] == l {
			return r
		}
	}
	return 0
}

// ParseSettings 解析、校验页面给的 settings（JSON 对象）：不认识的键、类型不对、取值超出范围是 invalid_settings。
// 裁剪框、擦除框是否在图内要知道图的尺寸，见 [Settings.Check]。结果是规整后的（空的 erase、两项都是 0 的 adjust、位移全是 0 的
// dewarp 是 nil）。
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
	if d := st.Dewarp; d != nil {
		if err := d.validate(); err != nil {
			return Settings{}, err
		}
	}
	if c := st.Crop; c != nil {
		if c.W <= 0 || c.H <= 0 || c.X < 0 || c.Y < 0 {
			return Settings{}, invalid("裁剪框不对（x、y 不能是负数，宽高要大于 0）")
		}
		if c.Mode != CropCut && c.Mode != CropFill {
			return Settings{}, invalid("裁剪的方式只能是 cut（裁掉）或 fill（涂白）")
		}
	}
	for _, v := range []*string{st.Despeckle, st.Whiten, st.Seal, st.TextEnhance, st.Sharpen} {
		if v != nil && Level(*v).Rank() == 0 {
			return Settings{}, invalid("去噪点、背景白化、印章增强、文字增强、锐化只能是 small、medium、large 或 null")
		}
	}
	if f := st.Flatten; f != nil && (*f < 1 || *f > MaxFlatten) {
		return Settings{}, invalid("背景平滑的强度要在 1 到 %d 之间", MaxFlatten)
	}
	if b := st.Binarize; b != nil && (b.Threshold < 0 || b.Threshold > 255) {
		return Settings{}, invalid("二值化的阈值要在 0（自动）到 255 之间")
	}
	if len(st.Erase) > MaxErase {
		return Settings{}, invalid("擦除框最多 %d 个，现在是 %d 个", MaxErase, len(st.Erase))
	}
	for _, e := range st.Erase {
		if e.W <= 0 || e.H <= 0 || e.X < 0 || e.Y < 0 {
			return Settings{}, invalid("擦除框不对（x、y 不能是负数，宽高要大于 0）")
		}
	}
	if a := st.Adjust; a != nil {
		if a.Brightness < -MaxAdjust || a.Brightness > MaxAdjust || a.Contrast < -MaxAdjust || a.Contrast > MaxAdjust {
			return Settings{}, invalid("亮度、对比度要在 −100 到 100 之间")
		}
	}
	if err := validBoxes("章框", st.Seals, MaxSeals); err != nil {
		return Settings{}, err
	}
	if err := validBoxes("照片框", st.Photos, MaxPhotos); err != nil {
		return Settings{}, err
	}
	if err := validAreas(st.Areas); err != nil {
		return Settings{}, err
	}
	return st.normalized(), nil
}

// UnknownSettingsKeys 列出 raw（settings 的 JSON 对象）里 [ParseSettings] 不认识的键（ParseSettings 照样拒绝它们，这里只是为了
// 写明是哪几个；服务端的处理接口用：比如更新的修图引擎写的参数）。顶层的写键名，里面的写路径（"crop.rotation"、
// "erase[].z"），按字母排序、同一个只列一次；键名和字段名的对应同 encoding/json（不分大小写）。raw 不是合法的 JSON 时返回 nil
// （格式错由 ParseSettings 报）。
func UnknownSettingsKeys(raw json.RawMessage) []string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	unknownKeys(v, reflect.TypeFor[Settings](), "", &out)
	slices.Sort(out)
	return slices.Compact(out)
}

// unknownKeys 把 v（JSON 解出来的值）里 t（Settings 或它里面的类型）没有的键记进 out，path 是 v 的路径。类型对不上的不管
// （ParseSettings 报）。
func unknownKeys(v any, t reflect.Type, path string, out *[]string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Struct:
		m, _ := v.(map[string]any)
		for k, sub := range m {
			name := k
			if path != "" {
				name = path + "." + k
			}
			f, ok := jsonField(t, k)
			if !ok {
				*out = append(*out, name)
				continue
			}
			unknownKeys(sub, f.Type, name, out)
		}
	case reflect.Slice:
		arr, _ := v.([]any)
		for _, e := range arr {
			unknownKeys(e, t.Elem(), path+"[]", out)
		}
	}
}

// jsonField 是结构 t 里 JSON 键名是 key 的字段（不分大小写，同 encoding/json）。
func jsonField(t reflect.Type, key string) (reflect.StructField, bool) {
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		if strings.EqualFold(name, key) {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// normalized 是规整后的写法：空的 erase、两项都是 0 的 adjust、位移全是 0 的 dewarp 是 nil（edit_ops 里不写）；areas 里空的组去掉、
// 全空的是 nil；空的 seals、photos 不动（`[]` 是"测过、没有"，和不写意思不一样）。不改 st 指向的值。
func (st Settings) normalized() Settings {
	st.Areas = st.Areas.normalized()
	if d := st.Dewarp; d != nil && d.zero() {
		st.Dewarp = nil
	}
	if len(st.Erase) == 0 {
		st.Erase = nil
	}
	if a := st.Adjust; a != nil && a.Brightness == 0 && a.Contrast == 0 {
		st.Adjust = nil
	}
	return st
}

// GeometrySize 是 w×h（转正后的原图）旋转、纠斜（、弯曲矫正）之后的尺寸：转 90、270 度宽高交换，纠斜、弯曲矫正不改画布尺寸。
// 裁剪框的坐标就在这个尺寸里。
func GeometrySize(w, h, rotate int) (int, int) {
	if rotate == 90 || rotate == 270 {
		return h, w
	}
	return w, h
}

// Check 核对裁剪框、擦除框在 w×h（转正后的原图全尺寸）旋转、纠斜之后的图内。
func (st Settings) Check(w, h int) error {
	gw, gh := GeometrySize(w, h, st.Rotate)
	if c := st.Crop; c != nil && (c.W > gw || c.H > gh || c.X > gw-c.W || c.Y > gh-c.H) {
		return invalid("裁剪框（%d, %d, %d×%d）超出了旋转、纠斜之后的图（%d×%d）", c.X, c.Y, c.W, c.H, gw, gh)
	}
	for _, e := range st.Erase {
		if e.W > gw || e.H > gh || e.X > gw-e.W || e.Y > gh-e.H {
			return invalid("擦除框（%d, %d, %d×%d）超出了旋转、纠斜之后的图（%d×%d）", e.X, e.Y, e.W, e.H, gw, gh)
		}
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

// Step 是处理记录 edit_ops.steps 的一项（requirements 5.12"处理记录和版本对比"）：操作的种类（client/BRIDGE.md 的
// Op.type）和结果（applied、nothing、not_applicable、unavailable），不带坐标——位置从这一版和上一版的 settings 比出来。
// Undetected：自动摆正、自动纠斜 nothing 且没有测出值（测不出，不是"已经是正的"）；其余不写，以前存的没有这个键。
// 由 imageops.Steps 给。
type Step struct {
	Type       string `json:"type"`
	Status     string `json:"status"`
	Undetected bool   `json:"undetected,omitempty"`
}

// EditOps 组出上传时的 edit_ops：`{"engine","settings","steps"?,"batch_id"?}`（requirements 5.12）。settings 是校验过的、
// 规整后的写法（没开的项不写）；steps 是处理记录，为空不写；batchID 为空不写。
func EditOps(st Settings, steps []Step, batchID string) ([]byte, error) {
	return json.Marshal(struct {
		Engine   string   `json:"engine"`
		Settings Settings `json:"settings"`
		Steps    []Step   `json:"steps,omitempty"`
		BatchID  string   `json:"batch_id,omitempty"`
	}{Engine, st, steps, batchID})
}
