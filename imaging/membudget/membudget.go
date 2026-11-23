// Package membudget 是整张解码、处理大图的内存预算：同时在做的几张图的估算加起来不超过上限，单张超过上限的不做。
// 调用方建一个（[New]）传给要用的地方：客户端一个进程一个（封面、切块、修图共用），服务端自己建自己的。
package membudget

import (
	"context"
	"sync"
)

// Budget 是一份内存预算。可以并发用。
type Budget struct {
	limit int64

	mu   sync.Mutex
	used int64
	// freed 在有预算还回来时关闭、换一个新的（等预算的在它上面等，能同时看 ctx）。
	freed chan struct{}
}

// New 建一个上限是 limit 字节的预算。
func New(limit int64) *Budget {
	return &Budget{limit: limit, freed: make(chan struct{})}
}

// Limit 是上限（字节）。
func (b *Budget) Limit() int64 { return b.limit }

// Acquire 等到预算里有 n 字节并占上（n 不能超过 [Budget.Limit]，否则永远等不到）。ctx 先取消时返回它的错误，什么也不占。
// 用完调 [Budget.Release]。
func (b *Budget) Acquire(ctx context.Context, n int64) error {
	for {
		b.mu.Lock()
		if b.used+n <= b.limit {
			b.used += n
			b.mu.Unlock()
			return nil
		}
		freed := b.freed
		b.mu.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// TryAcquire 不等待：预算里现在有 n 字节就占上、返回 true，没有就返回 false（什么也不占）。占上的用完调 [Budget.Release]。
func (b *Budget) TryAcquire(n int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used+n > b.limit {
		return false
	}
	b.used += n
	return true
}

// Release 还回 [Budget.Acquire]、[Budget.TryAcquire] 占的 n 字节。
func (b *Budget) Release(n int64) {
	b.mu.Lock()
	b.used -= n
	close(b.freed)
	b.freed = make(chan struct{})
	b.mu.Unlock()
}
