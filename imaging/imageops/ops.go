// Package imageops 是图像处理的"操作列表"（requirements 5.12"编辑器""图像处理页 /image"，M17；约定见 client/BRIDGE.md 的
// "图像处理的操作（能力 imageops）"）：界面给一串操作（用户在一张图上依次点的动作），这里把它们叠到一页当前的参数上
// （[Compose]），自动的由检测器测，结果是一组普通的 imageedit.Settings。单页预览、单页保存、批量都用这一份。纯函数，不依赖
// 调用方（M19-1 起在共用模块 imaging；按来源缓存检测结果的在客户端 client/internal/detectcache）。
package imageops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"

	"doclite/imaging/imageedit"
)

// MaxOps 是一次最多几个操作。
const MaxOps = 50

// CodeInvalidOps：操作不对、太多、框出了图、交集为空（BRIDGE.md）。
const CodeInvalidOps = "invalid_ops"

// Error 是操作列表的错误（码是 [CodeInvalidOps]），Msg 是给人看的中文。
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func invalid(format string, args ...any) *Error { return &Error{Msg: fmt.Sprintf(format, args...)} }

// 操作的种类（Op.Type）。
const (
	TypeRotate      = "rotate"
	TypeOrient      = "orient"
	TypeDeskew      = "deskew"
	TypeDeskewBy    = "deskew_by"
	TypeCropAuto    = "crop_auto"
	TypeCrop        = "crop"
	TypeDewarp      = "dewarp"
	TypeSpine       = "spine"
	TypeHoles       = "holes"
	TypeErase       = "erase"
	TypeDespeckle   = "despeckle"
	TypeWhiten      = "whiten"
	TypeSeal        = "seal"         // 印章增强（M18-4a）
	TypeTextEnhance = "text_enhance" // 文字增强（M18-4b）
	TypeSharpen     = "sharpen"
	TypeGrayscale   = "grayscale"
	TypeBinarize    = "binarize"
	TypeAdjust      = "adjust"
	TypePhotoBoxes  = "photo_boxes" // 手画、删照片框（M22-3）
	TypeSealBoxes   = "seal_boxes"  // 手画、删章框（M22-3）
)

// Box 是一个框（做这个操作时用户看到的那张图上的整数像素）。
type Box struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Op 是一个操作（BRIDGE.md 的 Op）。各种操作用到的字段不一样，用不到的是 nil / 空（JSON 里不写）。
type Op struct {
	Type string `json:"type"`
	// By：rotate 的角度（90 右转、270 左转）。
	By *int `json:"by,omitempty"`
	// Angle：deskew_by 在原来的角度上再加的度数。
	Angle *float64 `json:"angle,omitempty"`
	// Mode：crop_auto、crop 的方式（cut、fill）。
	Mode string `json:"mode,omitempty"`
	// X、Y、W、H：crop 的框。
	X *int `json:"x,omitempty"`
	Y *int `json:"y,omitempty"`
	W *int `json:"w,omitempty"`
	H *int `json:"h,omitempty"`
	// Boxes：erase 的框；despeckle、text_enhance、sharpen、adjust 带它时是框选（M22-3，只处理框里的）。
	Boxes []Box `json:"boxes,omitempty"`
	// Add、Remove：photo_boxes、seal_boxes 这次画的框（看到的图上的像素）、要删的框（原图坐标，预览结果 boxes 里的 box 原样给）。
	Add    []Box `json:"add,omitempty"`
	Remove []Box `json:"remove,omitempty"`
	// Level：despeckle、whiten、seal、text_enhance、sharpen 的档（small、medium、large）。
	Level string `json:"level,omitempty"`
	// Threshold：binarize 的阈值（0 = 自动）。
	Threshold *int `json:"threshold,omitempty"`
	// Brightness、Contrast：adjust 在原来的值上再加的量（框选的是框里的值，不是"再加"）。
	Brightness *int `json:"brightness,omitempty"`
	Contrast   *int `json:"contrast,omitempty"`
}

// Manual：带【手动】的操作（手拖的角度、手画的裁剪框和擦除框；M22-3 起还有框选的四种、手画和删照片框、章框），批量里只对 current
// 那一页生效。
func (o Op) Manual() bool {
	return o.Type == TypeDeskewBy || o.Type == TypeCrop || o.Type == TypeErase || o.Boxed() ||
		o.Type == TypePhotoBoxes || o.Type == TypeSealBoxes
}

// Boxed：带 boxes 的去噪点、文字增强、锐化、亮度对比度（框选，M22-3）。
func (o Op) Boxed() bool { return areaTypes[o.Type] && o.Boxes != nil }

// areaTypes 是可以框选的几种（M22-3）。
var areaTypes = map[string]bool{TypeDespeckle: true, TypeTextEnhance: true, TypeSharpen: true, TypeAdjust: true}

var levelRank = map[string]int{"small": 1, "medium": 2, "large": 3}

// fields 是各种操作要有的字段（不多不少）。
var fields = map[string][]string{
	TypeRotate: {"by"}, TypeOrient: {}, TypeDeskew: {}, TypeDeskewBy: {"angle"}, TypeCropAuto: {"mode"},
	TypeCrop: {"x", "y", "w", "h", "mode"}, TypeDewarp: {}, TypeSpine: {}, TypeHoles: {}, TypeErase: {"boxes"},
	TypeDespeckle: {"level"}, TypeWhiten: {"level"}, TypeSeal: {"level"}, TypeTextEnhance: {"level"},
	TypeSharpen: {"level"}, TypeGrayscale: {}, TypeBinarize: {"threshold"}, TypeAdjust: {"brightness", "contrast"},
	TypePhotoBoxes: {}, TypeSealBoxes: {}, // add、remove 可选（至少一个框），见 parseOp
}

// Parse 解析、校验页面给的 ops（JSON 数组，可以是空的）：不认识的操作和键、缺字段、取值不对、超过 [MaxOps] 个是
// invalid_ops。框在不在图内要等合成时才知道（[Compose]）。
func Parse(raw json.RawMessage) ([]Op, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return nil, invalid("操作（ops）要是一个数组")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, invalid("操作的格式不对：%v", err)
	}
	if len(items) > MaxOps {
		return nil, invalid("操作最多 %d 个，现在是 %d 个", MaxOps, len(items))
	}
	ops := make([]Op, 0, len(items))
	for i, item := range items {
		op, err := parseOp(item)
		if err != nil {
			return nil, invalid("第 %d 个操作不对：%s", i+1, err.Msg)
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func parseOp(raw json.RawMessage) (Op, *Error) {
	var op Op
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return op, invalid("要是一个对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&op); err != nil {
		return op, invalid("%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return op, invalid("后面还有多余的内容")
	}
	want, ok := fields[op.Type]
	if !ok {
		return op, invalid("不认识的操作 %q", op.Type)
	}
	// 可选的键（M22-3）：框选的 boxes，photo_boxes、seal_boxes 的 add、remove。写了就不能是 null。
	var optional []string
	switch {
	case areaTypes[op.Type]:
		optional = []string{"boxes"}
	case op.Type == TypePhotoBoxes || op.Type == TypeSealBoxes:
		optional = []string{"add", "remove"}
	}
	extra := 0
	for _, k := range optional {
		if v, ok := keys[k]; ok {
			if string(bytes.TrimSpace(v)) == "null" {
				return op, invalid("%s 的 %s 不能是 null", op.Type, k)
			}
			extra++
		}
	}
	if len(keys) != len(want)+1+extra {
		return op, invalid("%s 的字段不对", op.Type)
	}
	for _, k := range want {
		if v, ok := keys[k]; !ok || string(bytes.TrimSpace(v)) == "null" {
			return op, invalid("%s 缺少 %s", op.Type, k)
		}
	}
	badBox := func(x, y, w, h int) bool { return x < 0 || y < 0 || w <= 0 || h <= 0 }
	badBoxes := func(list []Box) bool {
		return slices.ContainsFunc(list, func(b Box) bool { return badBox(b.X, b.Y, b.W, b.H) })
	}
	if _, ok := keys["boxes"]; ok && op.Type != TypeErase {
		if len(op.Boxes) < 1 || len(op.Boxes) > imageedit.MaxAreas {
			return op, invalid("%s 的框选要有 1–%d 个框", op.Type, imageedit.MaxAreas)
		}
		if badBoxes(op.Boxes) {
			return op, invalid("框选的框不对（x、y 不能是负数，宽高要大于 0）")
		}
	}
	switch op.Type {
	case TypeRotate:
		if *op.By != 90 && *op.By != 270 {
			return op, invalid("rotate 的 by 只能是 90（右转）或 270（左转）")
		}
	case TypeDeskewBy:
		if a := *op.Angle; math.IsNaN(a) || math.IsInf(a, 0) || math.Abs(a) > 2*imageedit.MaxDeskew {
			return op, invalid("deskew_by 的 angle 要在 −30 到 30 之间")
		}
	case TypeCropAuto, TypeCrop:
		if op.Mode != imageedit.CropCut && op.Mode != imageedit.CropFill {
			return op, invalid("裁剪的方式只能是 cut（裁掉）或 fill（涂白）")
		}
		if op.Type == TypeCrop && badBox(*op.X, *op.Y, *op.W, *op.H) {
			return op, invalid("裁剪框不对（x、y 不能是负数，宽高要大于 0）")
		}
	case TypeErase:
		if len(op.Boxes) < 1 || len(op.Boxes) > imageedit.MaxErase {
			return op, invalid("擦除框要有 1–%d 个", imageedit.MaxErase)
		}
		for _, b := range op.Boxes {
			if badBox(b.X, b.Y, b.W, b.H) {
				return op, invalid("擦除框不对（x、y 不能是负数，宽高要大于 0）")
			}
		}
	case TypeDespeckle, TypeWhiten, TypeSeal, TypeTextEnhance, TypeSharpen:
		if levelRank[op.Level] == 0 {
			return op, invalid("%s 的 level 只能是 small、medium、large", op.Type)
		}
	case TypeBinarize:
		if t := *op.Threshold; t < 0 || t > 255 {
			return op, invalid("二值化的阈值要在 0（自动）到 255 之间")
		}
	case TypeAdjust:
		b, c := *op.Brightness, *op.Contrast
		if op.Boxes != nil {
			if b < -imageedit.MaxAdjust || b > imageedit.MaxAdjust || c < -imageedit.MaxAdjust || c > imageedit.MaxAdjust {
				return op, invalid("框选的亮度、对比度要在 −100 到 100 之间")
			}
			if b == 0 && c == 0 {
				return op, invalid("框选的亮度、对比度不能都是 0")
			}
		} else if b < -2*imageedit.MaxAdjust || b > 2*imageedit.MaxAdjust || c < -2*imageedit.MaxAdjust || c > 2*imageedit.MaxAdjust {
			return op, invalid("亮度、对比度每次加的量要在 −200 到 200 之间")
		}
	case TypePhotoBoxes, TypeSealBoxes:
		limit := imageedit.MaxPhotos
		if op.Type == TypeSealBoxes {
			limit = imageedit.MaxSeals
		}
		if len(op.Add)+len(op.Remove) == 0 {
			return op, invalid("%s 的 add、remove 至少要有一个框", op.Type)
		}
		if len(op.Add) > limit || len(op.Remove) > limit {
			return op, invalid("%s 的 add、remove 各最多 %d 个框", op.Type, limit)
		}
		if badBoxes(op.Add) || badBoxes(op.Remove) {
			return op, invalid("%s 的框不对（x、y 不能是负数，宽高要大于 0）", op.Type)
		}
	}
	return op, nil
}
