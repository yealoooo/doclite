// Package parallel 是 imaging 里按行、按块并行的小工具（只给 imaging 自己用）：协程里的 panic 接住、回到调用方的协程再抛。
package parallel

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

const (
	// MaxWorkers 是一次并行最多几个协程。
	MaxWorkers = 8
	// MinRows 是按行并行时每段至少几行。
	MinRows = 64
)

// Group 是一组并行的协程。某个协程 panic 时接住，等全部结束后在调用 Wait 的协程里再 panic：调用方（客户端、服务端）的
// recover 只接得住自己协程里的 panic，不接住的话别的协程里的一个越界会让整个进程退出。
type Group struct {
	wg    sync.WaitGroup
	once  sync.Once
	panic *workerPanic
}

// workerPanic 是协程里的 panic：原来的值和那个协程的调用栈。
type workerPanic struct {
	value any
	stack []byte
}

func (p *workerPanic) Error() string {
	return fmt.Sprintf("%v\n\n协程的调用栈：\n%s", p.value, p.stack)
}

// Go 在新协程里跑 fn。
func (g *Group) Go(fn func()) {
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		defer func() {
			if v := recover(); v != nil {
				g.once.Do(func() { g.panic = &workerPanic{value: v, stack: debug.Stack()} })
			}
		}()
		fn()
	}()
}

// Wait 等全部结束；有协程 panic 过时在这里再 panic（值是 *workerPanic）。
func (g *Group) Wait() {
	g.wg.Wait()
	if g.panic != nil {
		panic(g.panic)
	}
}

// For 把 [0, n) 分成几段并行（最多 MaxWorkers 个协程，每段至少 minChunk 个）。每个下标的结果只取决于输入，
// 所以分几段都一样。
func For(n, minChunk int, fn func(i0, i1 int)) {
	k := min(runtime.GOMAXPROCS(0), MaxWorkers, (n+minChunk-1)/max(1, minChunk))
	if k <= 1 {
		fn(0, n)
		return
	}
	chunk := (n + k - 1) / k
	var g Group
	for i0 := 0; i0 < n; i0 += chunk {
		i1 := min(n, i0+chunk)
		g.Go(func() { fn(i0, i1) })
	}
	g.Wait()
}

// MaxSegments 是 [For] 按行（每段至少 MinRows 行）分 n 行时最多几段（不看 CPU 个数）：内存估算里每段一份的缓冲按它算。
func MaxSegments(n int) int64 { return int64(min(MaxWorkers, (n+MinRows-1)/MinRows)) }
