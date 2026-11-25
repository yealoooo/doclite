//go:build !darwin && !windows

package editenv

// totalRAM 是这台电脑的内存：只在 macOS、Windows 上读，别的系统按读不出来（0，预算取下限）。
func totalRAM() uint64 { return 0 }
