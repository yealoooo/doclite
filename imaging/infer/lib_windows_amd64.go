package infer

import _ "embed"

// Windows x64 的推理库（NuGet Microsoft.ML.OnnxRuntime 的 runtimes/win-x64/native/onnxruntime.dll，见 lib/README.md）。
// 依赖 VC++ 2015–2022 运行库（MSVCP140、MSVCP140_1、VCRUNTIME140、VCRUNTIME140_1）：系统里没有、库目录里也没有时加载失败、
// 退回规则法；安装包（M8）要带上。
//
//go:embed lib/onnxruntime-windows-amd64.dll.gz
var libGz []byte

const (
	libName   = "onnxruntime.dll"
	libSHA256 = "348c3d29d6995eee37e3451825eaddb7ea7400be3afda6ca2286b12bc775f042"
)
