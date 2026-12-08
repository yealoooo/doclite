// Package infer 是模型的推理层（requirements 5.14，M18-1；M19-2 扩展）：找到并加载推理库（ONNX Runtime）、从内存加载模型、
// 跑一次（session.go：简单的 [Session.Run] 是一个 float32 输入、第一个输出；[Session.RunNamed] 按名字给全部输入、取全部输出，
// 元素可以是 float32、int32、int64；每个会话自己定推理用几个线程）。不知道是什么模型；模型的前后处理在 imaging/docmodel（修图
// 用的）、imaging/layout（服务端的版面模型）。
//
// 推理库用 purego 调它的 C 接口（不用 cgo，见 capi.go）。库文件按平台嵌进可执行文件（lib/，gzip 压缩；macOS arm64、
// Windows x64、Linux x64（M19-2，服务端）有，别的平台没有），第一次用时解到调用方给的目录（客户端是数据目录下的 runtime/，
// 服务端是 RUNTIME_DIR）下的 onnxruntime-<版本>/，每次加载前核对 SHA-256，对不上就重新解。一个进程只加载一次。加载失败
// （这个平台没有库、文件写不了、系统太旧、Windows 缺 VC++ 运行库、Linux 不是 glibc……）时 [Open] 返回错误，上层退回规则法。
package infer

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Version 是嵌入的推理库的版本（lib/README.md）。
const Version = "1.32.0"

// Runtime 是加载好的推理库。
type Runtime struct {
	api uintptr // const OrtApi*
	env uintptr // OrtEnv*
	mem uintptr // OrtMemoryInfo*（CPU）
	// LibPath 是加载的库文件。
	LibPath string
}

var loaded struct {
	once sync.Once
	rt   *Runtime
	err  error
}

// Error 是 [Open] 的错误：Reason 是给人看的原因（中文、不带路径，界面显示用：M18-4b 的 imageops_models），Err 是详情（可能带
// 本机路径，只写日志）。
type Error struct {
	Reason string
	Err    error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return e.Reason
	}
	return e.Reason + "：" + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// ErrNotEmbedded：这个系统（GOOS/GOARCH）没有嵌入推理库（[Open] 的 [*Error] 包着它，用 errors.Is 判断；测试据此跳过要模型的用例）。
var ErrNotEmbedded = errors.New("没有嵌入推理库")

// Open 把嵌入的推理库解到 dir 下（已有且校验值对就直接用）并加载。一个进程只做一次：之后的调用（不管 dir）返回第一次的结果。
// 失败时是 [*Error]。
func Open(dir string) (*Runtime, error) {
	loaded.once.Do(func() { loaded.rt, loaded.err = open(dir) })
	return loaded.rt, loaded.err
}

func open(dir string) (*Runtime, error) {
	if libGz == nil {
		return nil, &Error{Reason: fmt.Sprintf("没有这个系统（%s/%s）的推理库", runtime.GOOS, runtime.GOARCH), Err: ErrNotEmbedded}
	}
	path, err := extract(dir)
	if err != nil {
		return nil, &Error{Reason: "推理库没能解到数据目录（磁盘满了或没有写权限）", Err: err}
	}
	getBase, err := loadLibrary(path)
	if err != nil {
		reason := "推理库加载不了"
		switch runtime.GOOS {
		case "darwin":
			reason += "（要 macOS 14 以上）"
		case "windows":
			reason += "（可能缺 VC++ 2015–2022 运行库）"
		case "linux":
			reason += "（要 glibc 2.28 以上，alpine 这类 musl 的系统不行）"
		}
		return nil, &Error{Reason: reason, Err: fmt.Errorf("加载推理库 %s：%w", path, err)}
	}
	fail := func(err error) error { return &Error{Reason: "推理库初始化失败", Err: err} }
	base, _, _ := purego.SyscallN(getBase)
	if base == 0 {
		return nil, fail(errors.New("OrtGetApiBase 返回空"))
	}
	rt := &Runtime{LibPath: path}
	if rt.api, _, _ = purego.SyscallN(ptrAt(base, 0), apiVersion); rt.api == 0 {
		ver, _, _ := purego.SyscallN(ptrAt(base, 1))
		return nil, fail(fmt.Errorf("推理库 %s 不支持接口版本 %d", goString(ver), apiVersion))
	}
	logID := cString("doclite")
	if err := rt.check(rt.call(fnCreateEnv, logLevelError, uintptr(unsafe.Pointer(&logID[0])), uintptr(unsafe.Pointer(&rt.env))), "CreateEnv"); err != nil {
		return nil, fail(err)
	}
	// Windows 版默认往系统的事件跟踪里写使用统计：关掉（离线的档案系统，不需要）。
	if err := rt.check(rt.call(fnDisableTelemetryEvents, rt.env), "DisableTelemetryEvents"); err != nil {
		return nil, fail(err)
	}
	if err := rt.check(rt.call(fnCreateCpuMemoryInfo, allocatorDevice, memTypeDefault, uintptr(unsafe.Pointer(&rt.mem))), "CreateCpuMemoryInfo"); err != nil {
		return nil, fail(err)
	}
	removeOldVersions(dir)
	return rt, nil
}

// libDir 是这个版本的推理库解到的目录。
func libDir(dir string) string { return filepath.Join(dir, "onnxruntime-"+Version) }

// extract 保证 dir/onnxruntime-<版本>/<库文件名> 是嵌入的那份（核对 SHA-256，没有或对不上就解压、写临时文件再改名），
// 返回它的路径。
func extract(dir string) (string, error) {
	path := filepath.Join(libDir(dir), libName)
	if sum, err := fileSHA256(path); err == nil && sum == libSHA256 {
		return path, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(libGz))
	if err != nil {
		return "", fmt.Errorf("嵌入的推理库坏了：%w", err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return "", fmt.Errorf("嵌入的推理库坏了：%w", err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != libSHA256 {
		return "", errors.New("嵌入的推理库校验值不对")
	}
	if err := os.MkdirAll(libDir(dir), 0o700); err != nil {
		return "", fmt.Errorf("建推理库的目录：%w", err)
	}
	tmp, err := os.CreateTemp(libDir(dir), libName+".*.tmp")
	if err != nil {
		return "", fmt.Errorf("写推理库：%w", err)
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("写推理库：%w", err)
	}
	return path, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// removeOldVersions 删掉 dir 下别的版本的推理库（升级以后留下的；删不掉就算了）。
func removeOldVersions(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cur := filepath.Base(libDir(dir))
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "onnxruntime-") && e.Name() != cur {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}
