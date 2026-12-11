// Package sysmem 是客户端整张解码大图的内存预算（按这台电脑的内存定）：启动时（壳、devshell）建一个进程共用的
// membudget.Budget，封面、切块、缩略图、版本对比都从它里面占。
package sysmem

// MemoryLimit 是客户端整张解码大图的内存预算：这台电脑内存的四分之一，至少 1.5 GiB（用户 2026-11-25：16 GB 的电脑是
// 4 GiB；读不出内存时 1.5 GiB）。封面（internal/upload）、切块（internal/imagecache）、版本对比同时在做的几张图的估算加起来
// 不超过它，单张超过它的不做。估算留了两倍的余量，实际用的一般只有一半左右。
func MemoryLimit() int64 { return memoryLimit(totalRAM()) }

// minMemoryLimit 是内存预算的下限（1.5 GiB，按电脑内存定之前的固定值）。
const minMemoryLimit = 3 << 29

// memoryLimit 是内存 ram 字节（0 是读不出来）的电脑上的内存预算。
func memoryLimit(ram uint64) int64 { return max(minMemoryLimit, int64(min(ram, 1<<62)/4)) }
