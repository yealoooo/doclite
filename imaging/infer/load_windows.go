//go:build windows

package infer

import "errors"

// loadLibrary：Windows 上没有嵌入推理库（M31 起客户端不跑模型，只有服务端用：Linux、macOS），[Open] 在这之前就返回错误；只为编译。
func loadLibrary(string) (uintptr, error) { return 0, errors.New("Windows 上没有推理库") }
