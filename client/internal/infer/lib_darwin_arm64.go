package infer

import _ "embed"

// macOS arm64 的推理库（NuGet Microsoft.ML.OnnxRuntime 的 runtimes/osx-arm64/native/libonnxruntime.dylib，见 lib/README.md）。
// 要 macOS 14 以上（库文件写的最低版本），更旧的系统加载失败、退回规则法。
//
//go:embed lib/onnxruntime-darwin-arm64.dylib.gz
var libGz []byte

const (
	libName   = "libonnxruntime.dylib"
	libSHA256 = "21ff304871400e846a30c8a1165d15173add56598afb45f98227e2dfc716a497"
)
