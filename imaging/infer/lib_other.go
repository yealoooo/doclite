//go:build !(darwin && arm64) && !(linux && amd64)

package infer

// 别的平台没有嵌入推理库：Open 返回错误，上层用规则法。
var libGz []byte

const (
	libName   = ""
	libSHA256 = ""
)
