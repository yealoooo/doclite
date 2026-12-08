// Package docmodel 是修图用的模型（requirements 5.14）：嵌入模型文件，做它们的前后处理，用 imaging/infer 跑，实现
// [imageedit.Models]。调用方（客户端一个进程一个）建一个（[New]）、建 imageedit.Env 时给它，并在后台先加载（[Models.Warm]）。
//
// 现在有文档方向模型（PP-LCNet_x1_0_doc_ori，自动摆正用，orient.go）和文字检测模型（PP-OCRv6_tiny_det，自动纠斜、
// 去黑边、文字增强用，textdet.go）。模型文件的来源、校验值、授权见 models/README.md。
package docmodel

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"doclite/imaging/infer"
)

var (
	//go:embed models/doc_ori.onnx
	docOriModel []byte
	//go:embed models/text_det.onnx
	textDetModel []byte
)

// Models 是加载好的模型。可以并发用。
type Models struct {
	dir string
	log *slog.Logger

	once   sync.Once
	orient *infer.Session
	det    *infer.Session
	err    error
}

// New 建一个（还不加载）。dir 是推理库解到的目录（由调用方定，客户端是数据目录下的 runtime/）；log 可为 nil。
func New(dir string, log *slog.Logger) *Models {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Models{dir: dir, log: log}
}

// Warm 加载推理库和模型（第一次调用时做，之后直接返回结果）：成功返回 nil；推理库、模型不可用时返回原因（记一行日志，之后
// 自动类的检测都用规则法）。
func (m *Models) Warm() error {
	m.once.Do(func() {
		t := time.Now()
		rt, err := infer.Open(m.dir)
		if err == nil {
			m.orient, err = rt.NewSession(docOriModel)
		}
		if err == nil {
			m.det, err = rt.NewSession(textDetModel)
		}
		if err != nil {
			m.log.Warn("模型不可用，自动类的检测用规则法", "err", err)
			if ie := (*infer.Error)(nil); !errors.As(err, &ie) {
				err = fmt.Errorf("%w：%w", ErrLoadFailed, err)
			}
			m.err = err
			return
		}
		m.log.Info("模型已加载", "onnxruntime", infer.Version, "lib", rt.LibPath, "ms", time.Since(t).Milliseconds())
	})
	return m.err
}

// ErrLoadFailed：推理库加载好了、模型却加载不了（[Models.Warm] 的错误 errors.Is 它，详情只写日志）。[Models.Available] 这时给的原因
// 是"修图用的模型加载不了（详情见日志）"，调用方可以按它换成自己的说法。
var ErrLoadFailed = errors.New("修图用的模型加载不了")

// Available 等模型加载完（[Models.Warm]），返回能不能用；不能用时 reason 是给人看的原因（中文、不带路径；[imageedit.Models]，
// 客户端的 imageops_models 也用它）：推理库的问题是 infer.Error 的 Reason，其余（[ErrLoadFailed]）是"修图用的模型加载不了（详情见日志）"。
func (m *Models) Available() (bool, string) {
	err := m.Warm()
	if err == nil {
		return true, ""
	}
	if ie := (*infer.Error)(nil); errors.As(err, &ie) {
		return false, ie.Reason
	}
	return false, "修图用的模型加载不了（详情见日志）"
}
