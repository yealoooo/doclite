package versions

import (
	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/raster"
)

// PreviewBoxes 是预览结果的 boxes（BRIDGE.md 的 PreviewBoxes）：参数里的照片框、章框（一一对应）和局部处理的框（按文字增强、去噪点、
// 锐化、亮度对比度的顺序、各组里的先后）在这一版的全尺寸输出上的位置。
type PreviewBoxes struct {
	Photos []PreviewBox     `json:"photos"`
	Seals  []PreviewBox     `json:"seals"`
	Areas  []PreviewAreaBox `json:"areas"`
}

// PreviewBox 是一个框：参数里的原图坐标和在全尺寸输出上的位置（box 或 polygon，removed 总是 false；整个换到图外的为 nil）。
type PreviewBox struct {
	Box  raster.Box `json:"box"`
	Mark *Mark      `json:"mark"`
}

// PreviewAreaBox 是一个局部处理的框：哪一种和档（或亮度、对比度）。
type PreviewAreaBox struct {
	PreviewBox
	Type       string  `json:"type"`
	Level      *string `json:"level,omitempty"`
	Brightness *int    `json:"brightness,omitempty"`
	Contrast   *int    `json:"contrast,omitempty"`
}

// BoxesOn 是 st 的框在按它从 w×h（原图转正后的全尺寸）生成的图上的位置（[PreviewBoxes]）。
func BoxesOn(st imageedit.Settings, w, h int) PreviewBoxes {
	g := imageedit.NewGeometry(st, w, h)
	at := func(b raster.Box) PreviewBox {
		pb := PreviewBox{Box: b}
		if mk, ok := originalBox(b, false).on(g); ok {
			pb.Mark = &mk
		}
		return pb
	}
	out := PreviewBoxes{Photos: []PreviewBox{}, Seals: []PreviewBox{}, Areas: []PreviewAreaBox{}}
	for _, b := range st.Photos {
		out.Photos = append(out.Photos, at(b))
	}
	for _, b := range st.Seals {
		out.Seals = append(out.Seals, at(b))
	}
	if a := st.Areas; a != nil {
		for _, g := range []struct {
			typ  string
			list []imageedit.AreaLevel
		}{{imageops.TypeTextEnhance, a.TextEnhance}, {imageops.TypeDespeckle, a.Despeckle}, {imageops.TypeSharpen, a.Sharpen}} {
			for _, b := range g.list {
				out.Areas = append(out.Areas, PreviewAreaBox{PreviewBox: at(b.Box()), Type: g.typ, Level: ptrTo(b.Level)})
			}
		}
		for _, b := range a.Adjust {
			out.Areas = append(out.Areas, PreviewAreaBox{PreviewBox: at(b.Box()), Type: imageops.TypeAdjust,
				Brightness: ptrTo(b.Brightness), Contrast: ptrTo(b.Contrast)})
		}
	}
	return out
}
