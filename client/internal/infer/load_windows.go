//go:build windows

package infer

import "golang.org/x/sys/windows"

// loadLibrary 加载库文件，返回 OrtGetApiBase 的地址。LOAD_WITH_ALTERED_SEARCH_PATH：它依赖的 DLL（VC++ 运行库）先在库文件
// 所在的目录里找。
func loadLibrary(path string) (uintptr, error) {
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return 0, err
	}
	return windows.GetProcAddress(h, "OrtGetApiBase")
}
