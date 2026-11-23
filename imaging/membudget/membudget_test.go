package membudget

import (
	"context"
	"testing"
	"time"
)

// 占满了再要的：TryAcquire 不等、直接 false；Acquire 等到有人还回来；ctx 先取消时什么也不占。
func TestBudget(t *testing.T) {
	b := New(100)
	if b.Limit() != 100 {
		t.Fatalf("Limit = %d", b.Limit())
	}
	if err := b.Acquire(context.Background(), 60); err != nil {
		t.Fatal(err)
	}
	if b.TryAcquire(50) {
		t.Fatal("只剩 40，TryAcquire(50) 应当是 false")
	}
	if !b.TryAcquire(40) {
		t.Fatal("剩 40，TryAcquire(40) 应当是 true")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := b.Acquire(ctx, 1); err == nil {
		t.Fatal("占满了，ctx 到期前应当等不到")
	}
	got := make(chan error, 1)
	go func() { got <- b.Acquire(context.Background(), 50) }()
	select {
	case err := <-got:
		t.Fatalf("还没还就占上了：%v", err)
	case <-time.After(20 * time.Millisecond):
	}
	b.Release(60)
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	b.Release(40)
	b.Release(50)
	if !b.TryAcquire(100) {
		t.Fatal("全还回来以后应当能占满")
	}
}
