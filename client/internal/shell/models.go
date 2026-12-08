package shell

import (
	"bytes"
	"errors"
	"fmt"

	"doclite/client/internal/appdata"
	"doclite/client/internal/editenv"
	"doclite/client/internal/layoutdetect"
	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/infer"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// initEngine 建修图的进程级默认（M19-1，internal/editenv）：memory 是整个进程共用的内存预算（封面、切块、修图），修图用的
// 模型（M18-1，imaging/docmodel；推理库解到数据目录的 runtime/，这时还不加载），版面检测器（找印章 M19-6、照片 M21-3，带会话调服务端的检测接口，
// internal/layoutdetect；每次调用时取会话代理当前的服务器和会话），装着它们的引擎环境。要在登记命令之前建（s.proxy 已经有了）。
func (s *Shell) initEngine(memory *membudget.Budget) {
	s.memory = memory
	s.models = docmodel.New(appdata.RuntimeDir(s.cfg.DataDir), s.log)
	s.layout = layoutdetect.New(s.proxy, s.log)
	s.engine = editenv.NewEnvWithLayout(memory, s.models, s.log, s.layout)
}

// startModels 在后台先加载修图用的模型（第一次要把推理库解到数据目录）。加载不了时只记日志，自动类的检测用规则法。
func (s *Shell) startModels() {
	go s.models.Warm()
}

// modelsAvailable 是 imageops_models（M18-4b）：模型能不能用（等加载完），不能用时的原因（不带路径）。
func (s *Shell) modelsAvailable() (bool, string) {
	return editenv.Available(s.models)
}

// checkModels（自检的 models 一步）：推理库能加载、方向模型和文字检测模型（M18-2）能跑出结果，文字增强（M18-4b）在一张合成的
// 小图上能生成。
func (r *smokeRun) checkModels() (any, error) {
	m := r.s.models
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
	if _, _, err := r.s.engine.Render(page, imageedit.Settings{TextEnhance: &level},
		imagehdr.Info{Width: page.W, Height: page.H, ColorMode: imagehdr.ColorGray}, false); err != nil {
		return nil, fmt.Errorf("文字增强：%w", err)
	}
	return map[string]any{"onnxruntime": infer.Version, "rotate": rot, "conf": conf, "text_boxes": len(boxes)}, nil
}
