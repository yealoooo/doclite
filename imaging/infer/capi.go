package infer

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ONNX Runtime 的 C 接口：OrtGetApiBase() → GetApi(apiVersion) 得到一张函数指针表（struct OrtApi），按固定位置取函数。
// 位置照嵌入的那版推理库的头文件 onnxruntime_c_api.h（1.32.0，ORT_API_VERSION 32）数：struct OrtApi 的第几项，从 0 数
// （表一共 429 项，和其中的分号数一致）。表只往后加，旧的位置不变；换推理库的版本时照新头文件核对一遍，并跑 imaging/docmodel
// 的测试（固定输入 → 记录的输出）。
const apiVersion = 32

const (
	fnGetErrorMessage                  = 2
	fnCreateEnv                        = 3
	fnDisableTelemetryEvents           = 6
	fnCreateSessionFromArray           = 8
	fnRun                              = 9
	fnCreateSessionOptions             = 10
	fnDisableMemPattern                = 17
	fnDisableCpuMemArena               = 19
	fnSetSessionGraphOptimizationLevel = 23
	fnSetIntraOpNumThreads             = 24
	fnSetInterOpNumThreads             = 25
	fnSessionGetInputCount             = 30
	fnSessionGetOutputCount            = 31
	fnSessionGetInputTypeInfo          = 33
	fnSessionGetOutputTypeInfo         = 34
	fnSessionGetInputName              = 36
	fnSessionGetOutputName             = 37
	fnCreateTensorWithDataAsOrtValue   = 49
	fnGetTensorMutableData             = 51
	fnCastTypeInfoToTensorInfo         = 55
	fnGetTensorElementType             = 60
	fnGetDimensionsCount               = 61
	fnGetDimensions                    = 62
	fnGetTensorTypeAndShape            = 65
	fnCreateCpuMemoryInfo              = 69
	fnAllocatorFree                    = 76
	fnGetAllocatorWithDefaultOptions   = 78
	fnReleaseStatus                    = 93
	fnReleaseSession                   = 95
	fnReleaseValue                     = 96
	fnReleaseTypeInfo                  = 98
	fnReleaseTensorTypeAndShapeInfo    = 99
	fnReleaseSessionOptions            = 100
	fnAddSessionConfigEntry            = 130
)

// 头文件里的枚举值。
const (
	logLevelError     = 3  // ORT_LOGGING_LEVEL_ERROR
	allocatorDevice   = 0  // OrtDeviceAllocator
	memTypeDefault    = 0  // OrtMemTypeDefault
	graphOptimizeAll  = 99 // ORT_ENABLE_ALL
	pointerSize       = int(unsafe.Sizeof(uintptr(0)))
	maxTensorElements = 1 << 28
)

// ptrAt 是 base 指向的指针数组的第 i 项（C 的内存：函数表、OrtApiBase）。
func ptrAt(base uintptr, i int) uintptr {
	p := *(*unsafe.Pointer)(unsafe.Pointer(&base))
	return *(*uintptr)(unsafe.Add(p, i*pointerSize))
}

// goString 复制 C 的以 0 结尾的字符串。
func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	b := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	n := 0
	for *(*byte)(unsafe.Add(b, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(b), n))
}

// cString 是以 0 结尾的副本（传给 C；调用期间要留着）。
func cString(s string) []byte { return append([]byte(s), 0) }

// call 调函数表里的第 fn 个函数。
//
// 加 go:uintptrescapes 指令：参数里由指针转成的 uintptr，所指的东西放到堆上、调用期间不回收（同 purego.SyscallN）。不加的话，
// 栈上的数组、变量会在栈扩容时挪走，C 读写到的是旧地址（验证时遇到过：Run 偶尔报 "NULL input supplied"）。
// 交给 C 之后还要用的 Go 内存（张量的数据）由调用方 runtime.KeepAlive。
//
//go:uintptrescapes
func (rt *Runtime) call(fn int, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(ptrAt(rt.api, fn), args...)
	return r
}

// check 把 OrtStatus*（非 0 是出错）变成 error：取出消息后释放。
func (rt *Runtime) check(status uintptr, what string) error {
	if status == 0 {
		return nil
	}
	msg := goString(rt.call(fnGetErrorMessage, status))
	rt.call(fnReleaseStatus, status)
	return fmt.Errorf("推理库 %s：%s", what, msg)
}
