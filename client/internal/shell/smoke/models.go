package smoke

import (
	"bytes"
	"errors"
	"fmt"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/infer"
	"doclite/imaging/raster"
)

// checkModels（models 一步）：推理库能加载、方向模型和文字检测模型能跑出结果，文字增强在一张合成的小图上能生成。
func (r *Run) checkModels() (any, error) {
	m, env := r.host.EditEngine()
	if m == nil {
		return nil, errors.New("没有装模型")
	}
	if err := m.Warm(); err != nil {
		return nil, err
	}
	page := &raster.Raster{W: 300, H: 400, Ch: 1, Pix: bytes.Repeat([]byte{240}, 300*400)}
	rot, conf, ok := m.Orient(page)
	if !ok {
		return nil, errors.New("方向模型没有跑出结果")
	}
	boxes, ok := m.TextBoxes(page)
	if !ok {
		return nil, errors.New("文字检测模型没有跑出结果")
	}
	// 几行深灰的"字"（短横块），文字增强照常生成。
	for y := 60; y < 340; y += 40 {
		for x := 30; x < 270; x += 16 {
			for yy := y; yy < y+14; yy++ {
				for xx := x; xx < x+11; xx++ {
					page.Pix[yy*page.W+xx] = 150
				}
			}
		}
	}
	level := "medium"
	if _, _, err := env.Render(page, imageedit.Settings{TextEnhance: &level},
		imagehdr.Info{Width: page.W, Height: page.H, ColorMode: imagehdr.ColorGray}, false); err != nil {
		return nil, fmt.Errorf("文字增强：%w", err)
	}
	return map[string]any{"onnxruntime": infer.Version, "rotate": rot, "conf": conf, "text_boxes": len(boxes)}, nil
}
