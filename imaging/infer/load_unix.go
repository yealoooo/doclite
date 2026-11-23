//go:build !windows

package infer

import "github.com/ebitengine/purego"

// loadLibrary 加载库文件，返回 OrtGetApiBase 的地址。
func loadLibrary(path string) (uintptr, error) {
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, err
	}
	return purego.Dlsym(h, "OrtGetApiBase")
}
