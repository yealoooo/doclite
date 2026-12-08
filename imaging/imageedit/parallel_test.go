package imageedit

import (
	"strings"
	"testing"
)

func TestParallelForCoversEveryIndexOnce(t *testing.T) {
	for _, n := range []int{0, 1, 63, 64, 1000, 4097} {
		hits := make([]int, n)
		parallelFor(n, minRows, func(i0, i1 int) {
			for i := i0; i < i1; i++ {
				hits[i]++
			}
		})
		for i, h := range hits {
			if h != 1 {
				t.Fatalf("n=%d: index %d visited %d times", n, i, h)
			}
		}
	}
}

func TestParallelForPanicReachesCaller(t *testing.T) {
	defer func() {
		v := recover()
		p, ok := v.(*workerPanic)
		if !ok || !strings.Contains(p.Error(), "boom") {
			t.Fatalf("recovered %v, want *workerPanic with the original value", v)
		}
	}()
	parallelFor(1000, 1, func(i0, _ int) {
		if i0 > 0 {
			panic("boom")
		}
	})
	t.Fatal("parallelFor returned without panicking")
}
