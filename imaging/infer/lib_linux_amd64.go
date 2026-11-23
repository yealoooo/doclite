package infer

import _ "embed"

// Linux x64 的推理库（M19-2，服务端：NuGet Microsoft.ML.OnnxRuntime 的 runtimes/linux-x64/native/libonnxruntime.so，见
// lib/README.md）。要 glibc 2.28 以上和 libstdc++（GCC 7 以上）；alpine 这类 musl 的系统、静态的镜像加载不了，退回规则法、
// 版面模型不可用。
//
//go:embed lib/onnxruntime-linux-amd64.so.gz
var libGz []byte

const (
	libName   = "libonnxruntime.so"
	libSHA256 = "4213d6d8c42ac4754865849cb139d31fc39127db6a326babf90bbc81a6eb52fc"
)
