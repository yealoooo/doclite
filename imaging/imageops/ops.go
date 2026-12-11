// Package imageops 是图像处理的"操作列表"（requirements 5.12"编辑器""图像处理页 /image"；约定见 client/BRIDGE.md 的
// "图像处理的操作（能力 imageops）"）：界面给一串操作（用户在一张图上依次点的动作），这里把它们叠到一页当前的参数上
// （[Compose]），自动的由检测器测，结果是一组普通的 imageedit.Settings。预览、生成、处理流程（都在服务端，[Job]）都用这一份。
// 纯函数，不依赖调用方（在共用模块 imaging）。
package imageops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"doclite/imaging/imageedit"
	"doclite/imaging/raster"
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
	TypeSeal        = "seal"         // 印章增强
	TypeTextEnhance = "text_enhance" // 文字增强
	TypeSharpen     = "sharpen"
	TypeGrayscale   = "grayscale"
	TypeBinarize    = "binarize"
	TypeAdjust      = "adjust"
	TypePhotoBoxes  = "photo_boxes" // 手画、删照片框
	TypeSealBoxes   = "seal_boxes"  // 手画、删章框
	// TypeDoc 是一键处理（M29-1）：内置的一整套处理，合成时一次做完摆正、纠斜、去装订孔、去书脊阴影、去黑边和纸边
	// （settings.edge）、背景平滑——不是用户的流程，记录里是一步（展开成的几步见 [docParts]）。
	TypeDoc = "doc"
	// TypeFlatten 是一键处理里的背景平滑（settings.flatten，M29-3）：同 [TypeEdge]，只在展开时用。
	TypeFlatten = "flatten"
	// TypeEdge 是一键处理里的纸边那一步（settings.edge）：只在展开时用，界面不能直接给（[Parse] 不认）；处理记录按它分组。
	TypeEdge = "edge"
)

// Op 是一个操作（BRIDGE.md 的 Op）。各种操作用到的字段不一样，用不到的是 nil / 空（JSON 里不写）。框（raster.Box）都是做这个
// 操作时用户看到的那张图上的整数像素。
type Op struct {
	Type string `json:"type"`
	// By：rotate 的角度（90 右转、270 左转）。
	By *int `json:"by,omitempty"`
	// Angle：deskew_by 在原来的角度上再加的度数。
	Angle *float64 `json:"angle,omitempty"`
	// Mode：crop_auto、crop 的方式（cut、fill）。
	Mode string `json:"mode,omitempty"`
	// X、Y、W、H：crop 的框。
	// Whole：crop 的框是裁之前的整页上的（预览 beforeCrop 的图，旋转、纠斜之后的全尺寸），替换原来的裁剪框（可以比原来的大：
	// 调整裁边，M29-2）；不写（false）时框是现在看到的图上的，和原来的取交集。
	Whole bool `json:"whole,omitempty"`
	X     *int `json:"x,omitempty"`
	Y     *int `json:"y,omitempty"`
	W     *int `json:"w,omitempty"`
	H     *int `json:"h,omitempty"`
	// Boxes：erase 的框；despeckle、text_enhance、sharpen、adjust 带它时是框选（只处理框里的）。
	Boxes []raster.Box `json:"boxes,omitempty"`
	// Add、Remove：photo_boxes、seal_boxes 这次画的框（看到的图上的像素）、要删的框（原图坐标，预览结果 boxes 里的 box 原样给）。
	Add    []raster.Box `json:"add,omitempty"`
	Remove []raster.Box `json:"remove,omitempty"`
	// Level：despeckle、whiten、seal、text_enhance、sharpen 的档（small、medium、large）。
	Level string `json:"level,omitempty"`
	// Threshold：binarize 的阈值（0 = 自动）。
	Threshold *int `json:"threshold,omitempty"`
	// Brightness、Contrast：adjust 在原来的值上再加的量（框选的是框里的值，不是"再加"）。
	Brightness *int `json:"brightness,omitempty"`
	Contrast   *int `json:"contrast,omitempty"`
	// Flatten：doc 的背景平滑强度（0～100，0 不平滑；不写是 [DocFlatten]，M29-3：界面上是"背景保留" = 100 − 它）。
	Flatten *int `json:"flatten,omitempty"`
	// Skip：doc 里不做的几步（M31-1，界面上单独关掉的；[docParts] 里的名字，不重复；背景平滑用 Flatten 关，不在这里）。
	Skip []string `json:"skip,omitempty"`
}

// DocFlatten 是一键处理不写 flatten 时的背景平滑强度（保留原貌优先：拉平三成）。
const DocFlatten = 30

// Manual：带【手动】的操作（手拖的角度、手画的裁剪框和擦除框；还有框选的四种、手画和删照片框、章框），批量里只对 current
// 那一页生效。
func (o Op) Manual() bool {
	return o.Type == TypeDeskewBy || o.Type == TypeCrop || o.Type == TypeErase || o.boxed() ||
		o.Type == TypePhotoBoxes || o.Type == TypeSealBoxes
}

// boxed：带 boxes 的去噪点、文字增强、锐化、亮度对比度（框选）。
func (o Op) boxed() bool { return areaTypes[o.Type] && o.Boxes != nil }

// areaTypes 是可以框选的几种。
var areaTypes = map[string]bool{TypeDespeckle: true, TypeTextEnhance: true, TypeSharpen: true, TypeAdjust: true}

// fields 是各种操作要有的字段（不多不少）。
var fields = map[string][]string{
	TypeRotate: {"by"}, TypeOrient: {}, TypeDeskew: {}, TypeDeskewBy: {"angle"}, TypeCropAuto: {"mode"},
	TypeCrop: {"x", "y", "w", "h", "mode"}, TypeDewarp: {}, TypeSpine: {}, TypeHoles: {}, TypeErase: {"boxes"},
	TypeDespeckle: {"level"}, TypeWhiten: {"level"}, TypeSeal: {"level"}, TypeTextEnhance: {"level"},
	TypeSharpen: {"level"}, TypeGrayscale: {}, TypeBinarize: {"threshold"}, TypeAdjust: {"brightness", "contrast"},
	TypePhotoBoxes: {}, TypeSealBoxes: {}, // add、remove 可选（至少一个框），见 parseOp
	TypeDoc: {},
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

// parseOp 解析一个操作：先看 JSON 和键（[decodeOp]、[checkKeys]），再看框选（[checkArea]）和各类操作的取值。
func parseOp(raw json.RawMessage) (Op, *Error) {
	op, keys, err := decodeOp(raw)
	if err != nil {
		return op, err
	}
	if err := checkKeys(op, keys); err != nil {
		return op, err
	}
	if _, ok := keys["boxes"]; ok && op.Type != TypeErase {
		if err := checkArea(op); err != nil {
			return op, err
		}
	}
	switch op.Type {
	case TypeRotate, TypeDeskewBy, TypeCropAuto, TypeCrop:
		err = checkGeometry(op)
	case TypeDoc:
		if f := op.Flatten; f != nil && (*f < 0 || *f > imageedit.MaxFlatten) {
			err = invalid("doc 的 flatten 要在 0 到 %d 之间", imageedit.MaxFlatten)
		}
		for i, name := range op.Skip {
			if !slices.ContainsFunc(docParts, func(p docPart) bool { return p.name == name }) || slices.Index(op.Skip, name) != i {
				names := make([]string, len(docParts))
				for k, p := range docParts {
					names[k] = p.name
				}
				err = invalid("doc 的 skip 只能是 %s 里的、不重复", strings.Join(names, "、"))
			}
		}
	case TypeErase, TypePhotoBoxes, TypeSealBoxes:
		err = checkBoxes(op)
	case TypeDespeckle, TypeWhiten, TypeSeal, TypeTextEnhance, TypeSharpen, TypeBinarize, TypeAdjust:
		err = checkTone(op)
	}
	return op, err
}

// decodeOp 把一个 JSON 对象严格地解成 Op（不认识的字段、后面多余的内容都不行），keys 是写了的键。
func decodeOp(raw json.RawMessage) (op Op, keys map[string]json.RawMessage, e *Error) {
	if err := json.Unmarshal(raw, &keys); err != nil || keys == nil {
		return op, keys, invalid("要是一个对象")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&op); err != nil {
		return op, keys, invalid("%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return op, keys, invalid("后面还有多余的内容")
	}
	return op, keys, nil
}

// checkKeys 看键：操作认识，要的字段都有（不是 null），可选的键（框选的 boxes，photo_boxes、seal_boxes 的 add、remove）
// 写了就不能是 null，没有别的键。
func checkKeys(op Op, keys map[string]json.RawMessage) *Error {
	want, ok := fields[op.Type]
	if !ok {
		return invalid("不认识的操作 %q", op.Type)
	}
	var optional []string
	switch {
	case areaTypes[op.Type]:
		optional = []string{"boxes"}
	case op.Type == TypePhotoBoxes || op.Type == TypeSealBoxes:
		optional = []string{"add", "remove"}
	case op.Type == TypeCrop:
		optional = []string{"whole"}
	case op.Type == TypeDoc:
		optional = []string{"flatten", "skip"}
	}
	extra := 0
	for _, k := range optional {
		if v, ok := keys[k]; ok {
			if string(bytes.TrimSpace(v)) == "null" {
				return invalid("%s 的 %s 不能是 null", op.Type, k)
			}
			extra++
		}
	}
	if len(keys) != len(want)+1+extra {
		return invalid("%s 的字段不对", op.Type)
	}
	for _, k := range want {
		if v, ok := keys[k]; !ok || string(bytes.TrimSpace(v)) == "null" {
			return invalid("%s 缺少 %s", op.Type, k)
		}
	}
	return nil
}

// badBox：x、y 是负数或宽高不大于 0。
func badBox(x, y, w, h int) bool { return x < 0 || y < 0 || w <= 0 || h <= 0 }

func badBoxes(list []raster.Box) bool {
	return slices.ContainsFunc(list, func(b raster.Box) bool { return badBox(b.X, b.Y, b.W, b.H) })
}

// checkArea 看框选（去噪点、文字增强、锐化、亮度对比度带的 boxes）的框。
func checkArea(op Op) *Error {
	if len(op.Boxes) < 1 || len(op.Boxes) > imageedit.MaxAreas {
		return invalid("%s 的框选要有 1–%d 个框", op.Type, imageedit.MaxAreas)
	}
	if badBoxes(op.Boxes) {
		return invalid("框选的框不对（x、y 不能是负数，宽高要大于 0）")
	}
	return nil
}

// checkGeometry 看旋转、手拖角度、裁剪的取值。
func checkGeometry(op Op) *Error {
	switch op.Type {
	case TypeRotate:
		if *op.By != 90 && *op.By != 270 {
			return invalid("rotate 的 by 只能是 90（右转）或 270（左转）")
		}
	case TypeDeskewBy:
		if a := *op.Angle; math.IsNaN(a) || math.IsInf(a, 0) || math.Abs(a) > 2*imageedit.MaxDeskew {
			return invalid("deskew_by 的 angle 要在 −30 到 30 之间")
		}
	case TypeCropAuto, TypeCrop:
		if op.Mode != imageedit.CropCut && op.Mode != imageedit.CropFill {
			return invalid("裁剪的方式只能是 cut（裁掉）或 fill（涂白）")
		}
		if op.Type == TypeCrop && badBox(*op.X, *op.Y, *op.W, *op.H) {
			return invalid("裁剪框不对（x、y 不能是负数，宽高要大于 0）")
		}
	}
	return nil
}

// checkBoxes 看擦除框和手画、删的照片框、章框。
func checkBoxes(op Op) *Error {
	if op.Type == TypeErase {
		if len(op.Boxes) < 1 || len(op.Boxes) > imageedit.MaxErase {
			return invalid("擦除框要有 1–%d 个", imageedit.MaxErase)
		}
		for _, b := range op.Boxes {
			if badBox(b.X, b.Y, b.W, b.H) {
				return invalid("擦除框不对（x、y 不能是负数，宽高要大于 0）")
			}
		}
		return nil
	}
	limit := imageedit.MaxPhotos
	if op.Type == TypeSealBoxes {
		limit = imageedit.MaxSeals
	}
	if len(op.Add)+len(op.Remove) == 0 {
		return invalid("%s 的 add、remove 至少要有一个框", op.Type)
	}
	if len(op.Add) > limit || len(op.Remove) > limit {
		return invalid("%s 的 add、remove 各最多 %d 个框", op.Type, limit)
	}
	if badBoxes(op.Add) || badBoxes(op.Remove) {
		return invalid("%s 的框不对（x、y 不能是负数，宽高要大于 0）", op.Type)
	}
	return nil
}

// checkTone 看各档（level）、二值化的阈值、亮度对比度的量。
func checkTone(op Op) *Error {
	switch op.Type {
	case TypeDespeckle, TypeWhiten, TypeSeal, TypeTextEnhance, TypeSharpen:
		if imageedit.Level(op.Level).Rank() == 0 {
			return invalid("%s 的 level 只能是 small、medium、large", op.Type)
		}
	case TypeBinarize:
		if t := *op.Threshold; t < 0 || t > 255 {
			return invalid("二值化的阈值要在 0（自动）到 255 之间")
		}
	case TypeAdjust:
		b, c := *op.Brightness, *op.Contrast
		if op.Boxes != nil {
			if b < -imageedit.MaxAdjust || b > imageedit.MaxAdjust || c < -imageedit.MaxAdjust || c > imageedit.MaxAdjust {
				return invalid("框选的亮度、对比度要在 −100 到 100 之间")
			}
			if b == 0 && c == 0 {
				return invalid("框选的亮度、对比度不能都是 0")
			}
		} else if b < -2*imageedit.MaxAdjust || b > 2*imageedit.MaxAdjust || c < -2*imageedit.MaxAdjust || c > 2*imageedit.MaxAdjust {
			return invalid("亮度、对比度每次加的量要在 −200 到 200 之间")
		}
	}
	return nil
}

// KnownType：t 是认识的操作（Op.Type 的取值）。
func KnownType(t string) bool {
	_, ok := fields[t]
	return ok
}
