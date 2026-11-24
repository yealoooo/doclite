package imageedit

import (
	"hash/maphash"
	"log/slog"

	"doclite/imaging/membudget"
)

// Env 是引擎的运行环境：模型、版面检测器（M19-3 印章，M21-3 照片）、日志、内存预算、像素上限，加上它自己的文字行缓存。imageedit 没有全局状态，读原图、生成、
// 预览、自动检测都从一个 Env 走（[Env.Open]、[Env.Generate]、[Env.LoadPreview]、[Env.Render]，预览的 [Preview.Detector]、
// [Preview.Render] 用建它的 Env）。调用方建好传进来（客户端一个进程一个；服务端自己建；测试各建各的）。可以并发用。
type Env struct {
	models    Models
	layout    LayoutDetector
	log       *slog.Logger
	memory    *membudget.Budget
	maxPixels int64
	texts     textBoxCache
}

// EnvConfig 是 [NewEnv] 的参数。
type EnvConfig struct {
	// Models 是模型辅助的检测（可为 nil：自动类只用规则法，文字增强报 model_unavailable）。
	Models Models
	// Layout 是版面检测器（M19-3 找印章，M21-3 找照片；layoutdetect.go；可为 nil：合成时不找、不写 settings.seals、settings.photos，
	// 印章增强照 M18 按颜色，背景白化照旧）。
	Layout LayoutDetector
	// Log 记模型和规则法测得不一样的页（调门槛用；可为 nil）。
	Log *slog.Logger
	// Memory 是内存预算（必填）：整张解码、处理按估算（[Source.Estimate]）占它，预算不够时等别的做完，单张超过上限的报
	// too_large。可以和调用方别的整张解码（封面、切块）共用一个。
	Memory *membudget.Budget
	// MaxPixels 是原图像素总数的上限（同 imagehdr.Parse，<= 0 不限），超过的报 too_large。
	MaxPixels int64
}

// NewEnv 建一个运行环境。
func NewEnv(c EnvConfig) *Env {
	if c.Memory == nil {
		panic("imageedit.NewEnv：没有给内存预算")
	}
	return &Env{models: c.Models, layout: c.Layout, log: c.Log, memory: c.Memory, maxPixels: c.MaxPixels,
		texts: textBoxCache{seed: maphash.MakeSeed()}}
}

// MemoryLimit 是内存预算的上限：[Source.Estimate] 超过它的图做不了（too_large），调用方可以先用它筛。
func (e *Env) MemoryLimit() int64 { return e.memory.Limit() }
