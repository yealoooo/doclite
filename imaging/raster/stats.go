package raster

import (
	"cmp"
	"math"
	"slices"
)

// Histogram 是灰度值的直方图。
func Histogram(g []byte) *[256]int {
	var h [256]int
	for _, v := range g {
		h[v]++
	}
	return &h
}

// Percentile 是直方图的 q 分位（0–1）。
func Percentile(h *[256]int, q float64) int {
	total := 0
	for _, n := range h {
		total += n
	}
	want := int(math.Ceil(q * float64(total)))
	acc := 0
	for v, n := range h {
		acc += n
		if acc >= want && acc > 0 {
			return v
		}
	}
	return 255
}

// Otsu 是 Otsu 阈值：v < t 算暗。
func Otsu(h *[256]int) int {
	var total, sum int64
	for v, n := range h {
		total += int64(n)
		sum += int64(v) * int64(n)
	}
	var wb, sb int64
	best, t := -1.0, 128
	for v := 0; v < 256; v++ {
		wb += int64(h[v])
		if wb == 0 {
			continue
		}
		wf := total - wb
		if wf == 0 {
			break
		}
		sb += int64(v) * int64(h[v])
		mb, mf := float64(sb)/float64(wb), float64(sum-sb)/float64(wf)
		between := float64(wb) * float64(wf) * (mb - mf) * (mb - mf)
		if between > best {
			best, t = between, v+1
		}
	}
	return t
}

// Median 是 v 的中位数：排好序后下标 n/2 的那个（偶数个时取中间两个里大的那个）。不改 v；v 不能是空的。
func Median[T cmp.Ordered](v []T) T {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[len(s)/2]
}

// Quantile 是 v 的 q 分位（0–1，最近的秩：排好序后的第 ⌈q·n⌉ 个，至少第 1 个；q·n 按浮点算）。不改 v；v 不能是空的。
// 和 [Median] 的取法不同（q = 0.5、偶数个时取中间两个里小的那个）：两种都是原来各处的取法，检测的参数是按它们调的，不合并。
func Quantile[T cmp.Ordered](v []T, q float64) T {
	s := slices.Clone(v)
	slices.Sort(s)
	return s[min(len(s)-1, max(0, int(math.Ceil(q*float64(len(s))))-1))]
}
