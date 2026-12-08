// Package editenv 是客户端的修图环境（M19-1）：修图引擎（imaging/imageedit）、模型（imaging/docmodel）、内存预算
// （imaging/membudget）在共用模块里，没有全局状态；客户端启动时（壳、devshell）建一份进程级的默认传下去——一个内存预算
// （封面、切块、修图共用）、一套模型、版面检测器（找印章 M19-6、照片 M21-3，走服务端，internal/layoutdetect）、一个 imageedit.Env。另外把引擎、
// 模型中性的说明换成客户端界面上的说法。
package editenv

import (
	"errors"
	"fmt"
	"log/slog"

	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// MemoryLimit 是客户端整张解码大图的内存预算：这台电脑内存的四分之一，至少 1.5 GiB（M21，用户 2026-11-25：16 GB 的电脑是
// 4 GiB，大蓝图能在本机修；读不出内存时 1.5 GiB）。封面（internal/upload）、切块（internal/imagecache）、修图同时在做的几张图
// 的估算加起来不超过它，单张超过它的不做。估算留了两倍的余量，实际用的一般只有一半左右。
func MemoryLimit() int64 { return memoryLimit(totalRAM()) }

// minMemoryLimit 是内存预算的下限（1.5 GiB，M21 之前的固定值）。
const minMemoryLimit = 3 << 29

// memoryLimit 是内存 ram 字节（0 是读不出来）的电脑上的内存预算。
func memoryLimit(ram uint64) int64 { return max(minMemoryLimit, int64(min(ram, 1<<62)/4)) }

// NewEnv 建客户端的引擎环境：memory 是进程共用的预算；models 是修图用的模型（nil 时没有模型：自动类只用规则法，文字增强
// 报 model_unavailable），log 记模型和规则法测得不一样的页；像素上限同上传（imagehdr.DefaultMaxPixels）。不装版面检测器
// （合成时不找印章、照片，印章增强照 M18 按颜色，背景白化、二值化照旧），结果和 M19-6 之前逐字节一样。
func NewEnv(memory *membudget.Budget, models *docmodel.Models, log *slog.Logger) *imageedit.Env {
	return NewEnvWithLayout(memory, models, log, nil)
}

// NewEnvWithLayout 同 NewEnv，另装版面检测器 layout（M19-6 印章、M21-3 照片：带会话调服务端的检测接口，internal/layoutdetect；
// 合成时找章框、照片框记进 settings.seals、settings.photos）。layout 为 nil 时同 NewEnv。
func NewEnvWithLayout(memory *membudget.Budget, models *docmodel.Models, log *slog.Logger,
	layout imageedit.LayoutDetector) *imageedit.Env {
	cfg := imageedit.EnvConfig{Memory: memory, MaxPixels: imagehdr.DefaultMaxPixels, Layout: layout}
	if models != nil {
		cfg.Models, cfg.Log = clientModels{models}, log
	}
	return imageedit.NewEnv(cfg)
}

// clientModels 是装进引擎的模型：不能用时的原因是客户端的说法（[Available]）。
type clientModels struct{ *docmodel.Models }

func (m clientModels) Available() (bool, string) { return Available(m.Models) }

// Available 是修图用的模型能不能用（等加载完；imageops_models、文字增强用）：m 为 nil 时是这个客户端没有装模型；不能用时的
// 原因是客户端的说法（不带路径，详情在客户端日志里）。
func Available(m *docmodel.Models) (bool, string) {
	if m == nil {
		return false, "这个客户端没有装修图用的模型"
	}
	ok, reason := m.Available()
	if !ok && errors.Is(m.Warm(), docmodel.ErrLoadFailed) {
		reason = "修图用的模型加载不了（详情见客户端日志）"
	}
	return ok, reason
}

// Message 是引擎的错误给人看的话：超过内存预算的 too_large、没有模型的 model_unavailable 用客户端的说法（本机、客户端的上限、
// 这台电脑），其余照引擎的。
func Message(e *imageedit.Error) string {
	switch {
	case e.Code == imageedit.CodeTooLarge && e.Need > 0:
		return fmt.Sprintf("这张图太大（%d×%d），在本机处理约要 %d MB 内存，超过客户端的上限 %d MB，不能在本机修",
			e.Width, e.Height, e.Need>>20, e.Limit>>20)
	case e.Code == imageedit.CodeModelUnavailable && e.NoModels:
		return "这台电脑上没有文字检测模型，不能做文字增强"
	}
	return e.Msg
}
