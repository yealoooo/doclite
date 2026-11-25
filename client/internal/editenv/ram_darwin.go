package editenv

import "golang.org/x/sys/unix"

// totalRAM 是这台电脑的内存（字节），读不出来是 0。
func totalRAM() uint64 {
	n, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return 0
	}
	return n
}
