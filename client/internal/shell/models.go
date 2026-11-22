package shell

import (
	"bytes"
	"errors"

	"doclite/client/internal/appdata"
	"doclite/client/internal/docmodel"
	"doclite/client/internal/imageedit"
	"doclite/client/internal/infer"
)

// startModels 装上修图用的模型（M18-1，internal/docmodel）并在后台先加载（第一次要把推理库解到数据目录）。加载不了时只记
// 日志，自动类的检测用规则法。
func (s *Shell) startModels() {
	s.models = docmodel.New(appdata.RuntimeDir(s.cfg.DataDir), s.log)
	imageedit.SetModels(s.models, s.log)
	go s.models.Warm()
}

// checkModels（自检的 models 一步）：推理库能加载、方向模型和文字检测模型（M18-2）能跑出结果。
func (r *smokeRun) checkModels() (any, error) {
	m := r.s.models
	if m == nil {
		return nil, errors.New("没有装模型")
	}
	if err := m.Warm(); err != nil {
		return nil, err
	}
	page := &imageedit.Raster{W: 300, H: 400, Ch: 1, Pix: bytes.Repeat([]byte{240}, 300*400)}
	rot, conf, ok := m.Orient(page)
	if !ok {
		return nil, errors.New("方向模型没有跑出结果")
	}
	boxes, ok := m.TextBoxes(page)
	if !ok {
		return nil, errors.New("文字检测模型没有跑出结果")
	}
	return map[string]any{"onnxruntime": infer.Version, "rotate": rot, "conf": conf, "text_boxes": len(boxes)}, nil
}
