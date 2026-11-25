package editenv

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// memoryStatusEx 是 Windows 的 MEMORYSTATUSEX（64 字节）。
type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

// totalRAM 是这台电脑的内存（字节），读不出来是 0。
func totalRAM() uint64 {
	m := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	if procGlobalMemoryStatusEx.Find() != nil {
		return 0
	}
	if ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return 0
	}
	return m.TotalPhys
}
