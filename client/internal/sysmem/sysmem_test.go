package sysmem

import (
	"runtime"
	"testing"
)

// 内存预算是电脑内存的四分之一，至少 1.5 GiB；macOS、Windows 上读得出内存（别的系统按读不出来）。
func TestMemoryLimit(t *testing.T) {
	for ram, want := range map[uint64]int64{0: 3 << 29, 4 << 30: 3 << 29, 8 << 30: 2 << 30, 16 << 30: 4 << 30, 1 << 63: 1 << 60} {
		if got := memoryLimit(ram); got != want {
			t.Errorf("内存 %d：预算 %d，应为 %d", ram, got, want)
		}
	}
	if ram := totalRAM(); ram == 0 && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		t.Error("读不出这台电脑的内存")
	}
	t.Logf("内存 %d MB，预算 %d MB", totalRAM()>>20, MemoryLimit()>>20)
}
