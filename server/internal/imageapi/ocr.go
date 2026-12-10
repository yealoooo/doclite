package imageapi

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"

	"doclite/imaging/imgdecode"
	"doclite/imaging/infer"
	"doclite/imaging/membudget"
	"doclite/imaging/ocr"
)

// 文字识别（M27-2；requirements 5.11"双层 PDF"、5.14，docs/design-models-ocr.md 6.1、6.2）：只给导出双层 PDF 用（导出任务调
// [Service.Recognize]）。识别模型（imaging/ocr，PP-OCRv6 medium 检测 + 识别；文件不在仓库里）和推理库、版面模型（去章）、方向模型
// （识别前临时转正）一起在后台加载；同时识别几页（OCR_CONCURRENCY）和识别的内存预算（OCR_MEMORY_MB）另算，不和检测、处理接口抢。
// 加载不了只记日志，识别不可用（能力查询的 ocr 报原因，导出双层 PDF 建不了任务）。

// OCROptions 是文字识别的配置（config.OCR；路径由 app 换成默认位置）。
type OCROptions struct {
	// DetModel、RecModel 是检测、识别模型文件的路径；有一个是空的时识别不可用。
	DetModel, RecModel string
	// Threads 是识别一页时推理用几个线程（<= 0：4）。
	Threads int
	// Concurrency 是同时识别几页（<= 0：1）。
	Concurrency int
	// MemoryBytes 是识别的内存预算（<= 0：defaultOCRMemoryBytes）。
	MemoryBytes int64
}

// defaultOCRMemoryBytes 是识别的内存预算的默认值（同 config.DefaultOCRMemoryMB：A3 一页估约 2.7 GB）。
const defaultOCRMemoryBytes = 4096 << 20

// Recognizer 认一页的字（*ocr.Engine；测试里换成假的，不用 130 MB 的模型）。可以并发调用。
type Recognizer interface {
	// Version 是识别版本（结果按它和内容存）。
	Version() string
	// RecognizeFile 读 path 的图、按 EXIF 转正后识别（坐标是转正后的全尺寸）。
	RecognizeFile(ctx context.Context, path string) (*ocr.Result, error)
}

// fileMemory 是识别器估一页要的内存（*ocr.Engine 有；测试的假识别器没有，不占预算）。
type fileMemory interface {
	FileMemory(src *imgdecode.Source) int64
}

// layoutRunBytes 是识别时去章跑一次版面模型另占的内存（推理库里的，ocr.FileMemory 不含它；同 imaging/layout 的"每跑一次另占
// 约 0.5 GB"）：有版面模型时识别一页按 FileMemory 加上它在识别的预算里占。
const layoutRunBytes = 512 << 20

// 降级时识别版本的后缀（M27-2 审查）：方向模型、版面模型用不了时认出的结果和都能用时不一样（不转正只靠兜底、不去章），版本号
// 加上后缀，模型装好以后版本变了、这些页会重认。
const (
	suffixNoOrient = "+noorient"
	suffixNoSeal   = "+noseal"
)

// 识别不可用的原因（给人看，不带路径）。
const (
	reasonNoOCR          = "没有配置文字识别模型"
	reasonOCRMissing     = "没有文字识别模型文件"
	reasonOCRMismatch    = "文字识别模型文件不对（大小或校验值和记录的不一样）"
	reasonOCRNoRuntime   = "推理库不可用"
	reasonOCRLoad        = "文字识别模型加载不了（详情见日志）"
	reasonOCRUnavailable = "文字识别不可用"
)

// ocrReason 是 ocr.Open 的错误给人看的原因。
func ocrReason(err error) string {
	var oe *ocr.Error
	if errors.As(err, &oe) {
		switch oe.Code {
		case ocr.CodeMissing:
			return reasonOCRMissing
		case ocr.CodeMismatch:
			return reasonOCRMismatch
		case ocr.CodeNoRuntime:
			return reasonOCRNoRuntime
		}
	}
	return reasonOCRLoad
}

// OCRUnavailableError：文字识别用不了。Reason 给人看（不带路径）；Loading 是模型还在加载（稍后再试）。
type OCRUnavailableError struct {
	Reason  string
	Loading bool
}

func (e *OCRUnavailableError) Error() string { return "文字识别用不了：" + e.Reason }

// loadOCR 在后台加载识别模型（load 里调；rt 是推理库，rtReason 是它加载不了的原因，空的是能用）。
func (s *Service) loadOCR(rt *infer.Runtime, rtReason string) {
	o := s.opts.OCR
	switch {
	case s.opts.Recognizer != nil: // 测试装的识别器
		s.ocr = s.opts.Recognizer
		return
	case rtReason != "":
		s.ocrReason = rtReason
		return
	case o.DetModel == "" || o.RecModel == "":
		s.ocrReason = reasonNoOCR
		s.log.Warn("图像接口：没有配置文字识别模型（OCR_DET_MODEL_PATH、OCR_REC_MODEL_PATH），不能导出双层 PDF")
		return
	}
	// 内存预算不交给 ocr（它不算去章的版面模型），Recognize 自己占。
	opt := ocr.Options{Threads: o.Threads, MaxPixels: s.opts.MaxPixels, Log: s.log}
	suffix := ""
	if s.editReason == "" && s.edit != nil {
		opt.Orient = s.edit // 识别前临时转正（方向模型；用不了时只靠兜底）
	} else {
		suffix += suffixNoOrient
	}
	if s.layout != nil {
		opt.Layout = layoutDetector{s} // 去章（版面模型一次跑一个，同检测接口）
	} else {
		suffix += suffixNoSeal
	}
	eng, err := ocr.Open(rt, ocr.Paths{Det: o.DetModel, Rec: o.RecModel}, opt)
	if err != nil {
		s.ocrReason = ocrReason(err)
		s.log.Warn("图像接口：文字识别模型不可用，不能导出双层 PDF（见 server/models/README.md）", "det", o.DetModel, "rec", o.RecModel, "err", err)
		return
	}
	s.ocr, s.ocrSuffix = eng, suffix
	if suffix != "" {
		s.log.Warn("图像接口：方向模型或版面模型用不了，文字识别降级（不转正只靠兜底、不去章），识别版本加后缀；模型装好后这些页会重认",
			"suffix", suffix)
	}
	s.log.Info("图像接口：文字识别模型已加载", "version", eng.Version()+suffix, "threads", o.Threads, "concurrency", cap(s.ocrSlots),
		"memory_mb", s.ocrBudget.Limit()>>20)
}

// OCRVersion 是现在的识别版本：等后台加载结束（最多等到 ctx 结束）；用不了时是 [*OCRUnavailableError]。
func (s *Service) OCRVersion(ctx context.Context) (string, error) {
	if !s.wait(ctx) {
		return "", &OCRUnavailableError{Reason: reasonLoading, Loading: true}
	}
	if s.ocr == nil {
		return "", &OCRUnavailableError{Reason: s.ocrReason}
	}
	return s.ocr.Version() + s.ocrSuffix, nil
}

// OCRConcurrency 是同时识别几页（OCR_CONCURRENCY；导出时往前识别几页用它）。
func (s *Service) OCRConcurrency() int { return cap(s.ocrSlots) }

// Recognize 认 path 这张图（存着的图，按 EXIF 转正后识别，坐标是转正后的全尺寸）：等一个识别名额（同时识别的页数）→ 读文件头、
// 在识别的内存预算里等着占这一页要的（ocr 的估算，有版面模型时加上去章跑一次的 [layoutRunBytes]；超过整个预算是错误）→ 识别。
// ctx 结束时在两批之间停下（一批里、去章等版面模型时停不下，见 requirements 5.11）。用不了时是 [*OCRUnavailableError]；读图、
// 解码不了，太大，推理出错原样返回，识别时 panic 当成错误返回（记 Error 日志带堆栈）：调用方把这一页记成识别失败。
func (s *Service) Recognize(ctx context.Context, path string) (res *ocr.Result, err error) {
	if _, err := s.OCRVersion(ctx); err != nil {
		return nil, err
	}
	select {
	case s.ocrSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.ocrSlots }()
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("图像接口：识别时出错（内部错误）", "panic", r, "stack", string(debug.Stack()))
			res, err = nil, fmt.Errorf("识别时出错（内部错误）：%v", r)
		}
	}()
	if fm, ok := s.ocr.(fileMemory); ok {
		src, err := imgdecode.Open(path, s.opts.MaxPixels)
		if err != nil {
			return nil, err
		}
		need := fm.FileMemory(src)
		if s.layout != nil {
			need += layoutRunBytes
		}
		if need > s.ocrBudget.Limit() {
			return nil, fmt.Errorf("这张图太大（%d×%d），识别约要 %d MB 内存，超过识别的预算 %d MB（OCR_MEMORY_MB）",
				src.Info.Width, src.Info.Height, need>>20, s.ocrBudget.Limit()>>20)
		}
		if err := s.ocrBudget.Acquire(ctx, need); err != nil {
			return nil, err
		}
		defer func() {
			debug.FreeOSMemory() // 一页另占 1～3 GB，认完还给系统
			s.ocrBudget.Release(need)
		}()
	}
	return s.ocr.RecognizeFile(ctx, path)
}

// ocrCapability 是能力查询的 ocr 一项。
func (s *Service) ocrCapability(ctx context.Context) ocrAvailability {
	v, err := s.OCRVersion(ctx)
	if err != nil {
		var ue *OCRUnavailableError
		reason := reasonOCRUnavailable
		if errors.As(err, &ue) {
			reason = ue.Reason
		}
		return ocrAvailability{Reason: reason}
	}
	return ocrAvailability{Available: true, Version: v}
}

// ocrAvailability 是能力查询的 ocr：能不能识别（导出双层 PDF）、不能的原因、识别版本。
type ocrAvailability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Version   string `json:"version,omitempty"`
}

// newOCRBudget 是识别的内存预算。
func newOCRBudget(o OCROptions) *membudget.Budget {
	if o.MemoryBytes <= 0 {
		o.MemoryBytes = defaultOCRMemoryBytes
	}
	return membudget.New(o.MemoryBytes)
}
