// Package infer 是模型的推理层（requirements 5.14，M18-1）：找到并加载推理库（ONNX Runtime）、从内存加载模型、跑一次
// （输入一个 float32 张量，取第一个输出的 float32 张量）。不知道是什么模型；模型的前后处理在 internal/docmodel。
//
// 推理库用 purego 调它的 C 接口（不用 cgo，见 capi.go）。库文件按平台嵌进可执行文件（lib/，gzip 压缩；macOS arm64 和
// Windows x64 有，别的平台没有），第一次用时解到数据目录下的 runtime/onnxruntime-<版本>/，每次加载前核对 SHA-256，对不上就
// 重新解。一个进程只加载一次。加载失败（这个平台没有库、文件写不了、系统太旧、Windows 缺 VC++ 运行库……）时 [Open] 返回
// 错误，上层退回规则法。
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

// Open 把嵌入的推理库解到 dir 下（已有且校验值对就直接用）并加载。一个进程只做一次：之后的调用（不管 dir）返回第一次的结果。
// 失败时是 [*Error]。
func Open(dir string) (*Runtime, error) {
	loaded.once.Do(func() { loaded.rt, loaded.err = open(dir) })
	return loaded.rt, loaded.err
}

func open(dir string) (*Runtime, error) {
	if libGz == nil {
		return nil, &Error{Reason: fmt.Sprintf("没有这个系统（%s/%s）的推理库", runtime.GOOS, runtime.GOARCH)}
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

// Session 是一个加载好的模型。可以并发 Run（推理库保证）。
type Session struct {
	rt      *Runtime
	h       uintptr // OrtSession*
	in, out []byte  // 第一个输入、输出的名字（以 0 结尾）
}

// NewSession 从内存里的模型建会话。一次推理只用一个线程（批量处理本来就几页同时做）。
func (rt *Runtime) NewSession(model []byte) (*Session, error) {
	if len(model) == 0 {
		return nil, errors.New("模型是空的")
	}
	var opts uintptr
	if err := rt.check(rt.call(fnCreateSessionOptions, uintptr(unsafe.Pointer(&opts))), "CreateSessionOptions"); err != nil {
		return nil, err
	}
	defer rt.call(fnReleaseSessionOptions, opts)
	for _, set := range []struct {
		fn   int
		v    uintptr
		name string
	}{
		{fnSetIntraOpNumThreads, 1, "SetIntraOpNumThreads"},
		{fnSetInterOpNumThreads, 1, "SetInterOpNumThreads"},
		{fnSetSessionGraphOptimizationLevel, graphOptimizeAll, "SetSessionGraphOptimizationLevel"},
	} {
		if err := rt.check(rt.call(set.fn, opts, set.v), set.name); err != nil {
			return nil, err
		}
	}
	s := &Session{rt: rt}
	if err := rt.check(rt.call(fnCreateSessionFromArray, rt.env, uintptr(unsafe.Pointer(&model[0])), uintptr(len(model)), opts,
		uintptr(unsafe.Pointer(&s.h))), "CreateSessionFromArray"); err != nil {
		return nil, err
	}
	runtime.KeepAlive(model)
	var alloc uintptr
	if err := rt.check(rt.call(fnGetAllocatorWithDefaultOptions, uintptr(unsafe.Pointer(&alloc))), "GetAllocatorWithDefaultOptions"); err != nil {
		return nil, err
	}
	name := func(fn int, what string) ([]byte, error) {
		var p uintptr
		if err := rt.check(rt.call(fn, s.h, 0, alloc, uintptr(unsafe.Pointer(&p))), what); err != nil {
			return nil, err
		}
		defer rt.call(fnAllocatorFree, alloc, p)
		return cString(goString(p)), nil
	}
	var err error
	if s.in, err = name(fnSessionGetInputName, "SessionGetInputName"); err != nil {
		return nil, err
	}
	if s.out, err = name(fnSessionGetOutputName, "SessionGetOutputName"); err != nil {
		return nil, err
	}
	return s, nil
}

// Run 跑一次：input 按 shape（比如 [1, 3, 224, 224]）作为第一个输入，返回第一个输出的数据和形状。
func (s *Session) Run(input []float32, shape []int64) ([]float32, []int64, error) {
	n := int64(1)
	for _, d := range shape {
		n *= d
	}
	if len(shape) == 0 || n != int64(len(input)) || n == 0 {
		return nil, nil, fmt.Errorf("输入的形状 %v 和长度 %d 对不上", shape, len(input))
	}
	rt := s.rt
	var in uintptr
	if err := rt.check(rt.call(fnCreateTensorWithDataAsOrtValue, rt.mem, uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)*4),
		uintptr(unsafe.Pointer(&shape[0])), uintptr(len(shape)), elementTypeFloat, uintptr(unsafe.Pointer(&in))), "CreateTensorWithDataAsOrtValue"); err != nil {
		return nil, nil, err
	}
	defer rt.call(fnReleaseValue, in)
	inNames := []uintptr{uintptr(unsafe.Pointer(&s.in[0]))}
	outNames := []uintptr{uintptr(unsafe.Pointer(&s.out[0]))}
	ins := []uintptr{in}
	outs := []uintptr{0}
	status := rt.call(fnRun, s.h, 0, uintptr(unsafe.Pointer(&inNames[0])), uintptr(unsafe.Pointer(&ins[0])), 1,
		uintptr(unsafe.Pointer(&outNames[0])), 1, uintptr(unsafe.Pointer(&outs[0])))
	// 张量直接用的 input 的内存（推理库不复制），Run 返回之前不能回收。
	runtime.KeepAlive(input)
	runtime.KeepAlive(shape)
	runtime.KeepAlive(s)
	if err := rt.check(status, "Run"); err != nil {
		return nil, nil, err
	}
	out := outs[0]
	defer rt.call(fnReleaseValue, out)
	var info uintptr
	if err := rt.check(rt.call(fnGetTensorTypeAndShape, out, uintptr(unsafe.Pointer(&info))), "GetTensorTypeAndShape"); err != nil {
		return nil, nil, err
	}
	defer rt.call(fnReleaseTensorTypeAndShapeInfo, info)
	var et uint32 // ONNXTensorElementDataType（C 的 enum，4 字节）
	if err := rt.check(rt.call(fnGetTensorElementType, info, uintptr(unsafe.Pointer(&et))), "GetTensorElementType"); err != nil {
		return nil, nil, err
	}
	if et != elementTypeFloat {
		return nil, nil, fmt.Errorf("输出不是 float32（类型 %d）", et)
	}
	var nd uintptr
	if err := rt.check(rt.call(fnGetDimensionsCount, info, uintptr(unsafe.Pointer(&nd))), "GetDimensionsCount"); err != nil {
		return nil, nil, err
	}
	if nd == 0 || nd > 8 {
		return nil, nil, fmt.Errorf("输出的维数 %d 不对", nd)
	}
	dims := make([]int64, nd)
	if err := rt.check(rt.call(fnGetDimensions, info, uintptr(unsafe.Pointer(&dims[0])), nd), "GetDimensions"); err != nil {
		return nil, nil, err
	}
	count := int64(1)
	for _, d := range dims {
		if d <= 0 {
			return nil, nil, fmt.Errorf("输出的形状 %v 不对", dims)
		}
		count *= d
	}
	if count > maxTensorElements {
		return nil, nil, fmt.Errorf("输出太大：%v", dims)
	}
	var p uintptr
	if err := rt.check(rt.call(fnGetTensorMutableData, out, uintptr(unsafe.Pointer(&p))), "GetTensorMutableData"); err != nil {
		return nil, nil, err
	}
	src := unsafe.Slice((*float32)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), count)
	return append([]float32(nil), src...), dims, nil
}
