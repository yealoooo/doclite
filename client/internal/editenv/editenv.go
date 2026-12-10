// Package editenv 是客户端的修图环境：引擎（imaging/imageedit）、内存预算（imaging/membudget）在共用模块里，没有全局状态；
// 客户端启动时（壳、devshell）建一份进程级的默认传下去——一个内存预算（封面、切块、缩略图、版本对比共用）、一个 imageedit.Env
// （不装模型：M31 起图像处理都在服务端）。另外把引擎中性的说明换成客户端界面上的说法。
package editenv

import (
	"fmt"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
)

// MemoryLimit 是客户端整张解码大图的内存预算：这台电脑内存的四分之一，至少 1.5 GiB（用户 2026-11-25：16 GB 的电脑是
// 4 GiB，大蓝图能在本机修；读不出内存时 1.5 GiB）。封面（internal/upload）、切块（internal/imagecache）、修图同时在做的几张图
// 的估算加起来不超过它，单张超过它的不做。估算留了两倍的余量，实际用的一般只有一半左右。
func MemoryLimit() int64 { return memoryLimit(totalRAM()) }

// minMemoryLimit 是内存预算的下限（1.5 GiB，按电脑内存定之前的固定值）。
const minMemoryLimit = 3 << 29

// memoryLimit 是内存 ram 字节（0 是读不出来）的电脑上的内存预算。
func memoryLimit(ram uint64) int64 { return max(minMemoryLimit, int64(min(ram, 1<<62)/4)) }

// NewEnv 建客户端的引擎环境：memory 是进程共用的预算；像素上限同上传（imagehdr.DefaultMaxPixels）。M31 起图像处理都在服务端，
// 客户端不装模型、版面检测器，引擎只用来读本机图片的文件头、生成缩略图和封面、版本对比。
func NewEnv(memory *membudget.Budget) *imageedit.Env {
	return imageedit.NewEnv(imageedit.EnvConfig{Memory: memory, MaxPixels: imagehdr.DefaultMaxPixels})
}

// Message 是引擎的错误给人看的话：超过内存预算的 too_large、没有模型的 model_unavailable 用客户端的说法（本机、客户端的上限、
// 这台电脑），其余照引擎的。
func Message(e *imageedit.Error) string {
	switch {
	case e.Code == imageedit.CodeTooLarge && e.Need > 0:
		return fmt.Sprintf("这张图太大（%d×%d），在本机处理约要 %d MB 内存，超过客户端的上限 %d MB，不能在本机修",
			e.Width, e.Height, e.Need>>20, e.Limit>>20)
	}
	return e.Msg
}
