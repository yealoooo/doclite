// Package modelfile 读调用方给路径的模型文件（不嵌进可执行文件的：服务端的版面模型、文字识别模型），按大小和 SHA-256 认出是
// 哪个，读不了、认不出时给 [*Error]（只给 imaging 自己用；imaging/layout、imaging/ocr 把 Error 和几个 Code 原样导出）。
package modelfile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
)

// Error 是模型加载不了的错误：What 是哪个模型（"版面模型"、"文字识别模型"），Code 是原因的代码（[CodeMissing] 等；调用方按它
// 换成给人看的话），Err 是详情（可能带路径，只写日志）。
type Error struct {
	What string
	Code string
	Err  error
}

// [Error] 的 Code。
const (
	CodeMissing   = "missing"    // 没有模型文件
	CodeMismatch  = "mismatch"   // 模型文件的大小或校验值不是认识的
	CodeNoRuntime = "no_runtime" // 没有推理库
	CodeLoad      = "load"       // 加载不了（读文件、建会话、输入输出对不上）
)

func (e *Error) Error() string {
	if e.Err == nil {
		return e.What + "不可用（" + e.Code + "）"
	}
	return e.What + "不可用（" + e.Code + "）：" + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// File 是一个认识的模型文件：名字、大小（字节）、SHA-256。
type File struct {
	Name   string
	Size   int64
	SHA256 string
}

// Read 读 path，按大小和 SHA-256 认出是 known 里的第几个。出错时是 [*Error]（What 是 what）。
func Read(what, path string, known []File) ([]byte, int, error) {
	fail := func(code string, err error) ([]byte, int, error) {
		return nil, -1, &Error{What: what, Code: code, Err: err}
	}
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(CodeMissing, err)
	}
	if err != nil {
		return fail(CodeLoad, err)
	}
	k := slices.IndexFunc(known, func(f File) bool { return f.Size == st.Size() })
	if k < 0 {
		names := make([]string, len(known))
		for i, f := range known {
			names[i] = f.Name
		}
		return fail(CodeMismatch, fmt.Errorf("%s 是 %d 字节，不是认识的模型（%s）", path, st.Size(), strings.Join(names, "、")))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fail(CodeLoad, err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != known[k].SHA256 {
		return fail(CodeMismatch, fmt.Errorf("%s 的 SHA-256 是 %x，%s 应为 %s", path, sum, known[k].Name, known[k].SHA256))
	}
	return data, k, nil
}
