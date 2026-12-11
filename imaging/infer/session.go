package infer

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"unsafe"
)

// ElementType 是张量的元素类型（头文件里 ONNXTensorElementDataType 的值）。这里只收发 Float32、Int32、Int64。
type ElementType int

const (
	Float32 ElementType = 1 // ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT
	Int32   ElementType = 6 // ONNX_TENSOR_ELEMENT_DATA_TYPE_INT32
	Int64   ElementType = 7 // ONNX_TENSOR_ELEMENT_DATA_TYPE_INT64
)

func (t ElementType) String() string {
	switch t {
	case Float32:
		return "float32"
	case Int32:
		return "int32"
	case Int64:
		return "int64"
	}
	return fmt.Sprintf("type%d", int(t))
}

// Tensor 是一个输入或输出：形状和数据。数据按元素类型只用一个字段（Float32、Int32 或 Int64），元素个数是形状各维的乘积
// （输出可以是 0 个：比如一个框也没找到）。
type Tensor struct {
	Shape   []int64
	Float32 []float32
	Int32   []int32
	Int64   []int64
}

// Type 是 t 的元素类型：哪个数据字段不是 nil（不止一个或都是 nil 时是 0）。
func (t Tensor) Type() ElementType {
	var typ ElementType
	n := 0
	if t.Float32 != nil {
		typ, n = Float32, n+1
	}
	if t.Int32 != nil {
		typ, n = Int32, n+1
	}
	if t.Int64 != nil {
		typ, n = Int64, n+1
	}
	if n != 1 {
		return 0
	}
	return typ
}

// IO 是模型的一个输入或输出：名字、元素类型（不是张量时是 0；别的类型照样记下编号）、形状（-1 是不定的维）。
type IO struct {
	Name  string
	Type  ElementType
	Shape []int64
}

// Session 是一个加载好的模型。可以并发 Run（推理库保证）。
type Session struct {
	rt                *Runtime
	h                 uintptr // OrtSession*
	inputs, outputs   []IO
	inNames, outNames [][]byte // 各输入、输出的名字（以 0 结尾，传给 C）
}

// SessionOptions 是建会话的选项。
type SessionOptions struct {
	// Threads 是一次推理内部用几个线程（推理库的 intra-op 线程数）；<= 0 当 1。修图的模型（docmodel）都是 1（本来就几页同时做）；
	// 版面模型、文字识别按 CPU 核数和同时处理的个数定。
	Threads int
	// LowMemory：不用推理库的内存池、不按上一次推理预先分配（中间结果用完就还，不留给下一次）。在版面模型上量过：速度一样，
	// 跑一次的峰值少约 1/3。修图的模型（docmodel）不用（结果和以前一样）。
	LowMemory bool
	// NoSpin：推理线程没活时不空转等着（推理库的 session.intra_op.allow_spinning = 0）。在识别模型上量过：速度一样，CPU 时间少
	// 约 10%～15%（空转的时间省给别的请求）。修图的模型（docmodel）不用（一个线程，本来就不空转）。
	NoSpin bool
}

// NewSession 从内存里的模型建会话，一次推理只用一个线程（[SessionOptions] 的默认）。
func (rt *Runtime) NewSession(model []byte) (*Session, error) {
	return rt.NewSessionWith(model, SessionOptions{})
}

// NewSessionWith 从内存里的模型建会话（推理库会复制它要的，返回后 model 可以丢掉）。
func (rt *Runtime) NewSessionWith(model []byte, opt SessionOptions) (*Session, error) {
	if len(model) == 0 {
		return nil, errors.New("模型是空的")
	}
	threads := max(opt.Threads, 1)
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
		{fnSetIntraOpNumThreads, uintptr(threads), "SetIntraOpNumThreads"},
		{fnSetInterOpNumThreads, 1, "SetInterOpNumThreads"},
		{fnSetSessionGraphOptimizationLevel, graphOptimizeAll, "SetSessionGraphOptimizationLevel"},
	} {
		if err := rt.check(rt.call(set.fn, opts, set.v), set.name); err != nil {
			return nil, err
		}
	}
	if opt.NoSpin {
		key, val := cString("session.intra_op.allow_spinning"), cString("0")
		if err := rt.check(rt.call(fnAddSessionConfigEntry, opts, uintptr(unsafe.Pointer(&key[0])), uintptr(unsafe.Pointer(&val[0]))),
			"AddSessionConfigEntry"); err != nil {
			return nil, err
		}
	}
	if opt.LowMemory {
		if err := rt.check(rt.call(fnDisableCpuMemArena, opts), "DisableCpuMemArena"); err != nil {
			return nil, err
		}
		if err := rt.check(rt.call(fnDisableMemPattern, opts), "DisableMemPattern"); err != nil {
			return nil, err
		}
	}
	s := &Session{rt: rt}
	if err := rt.check(rt.call(fnCreateSessionFromArray, rt.env, uintptr(unsafe.Pointer(&model[0])), uintptr(len(model)), opts,
		uintptr(unsafe.Pointer(&s.h))), "CreateSessionFromArray"); err != nil {
		return nil, err
	}
	runtime.KeepAlive(model)
	var err error
	if s.inputs, err = s.listIO(fnSessionGetInputCount, fnSessionGetInputName, fnSessionGetInputTypeInfo, "Input", "输入"); err == nil {
		s.outputs, err = s.listIO(fnSessionGetOutputCount, fnSessionGetOutputName, fnSessionGetOutputTypeInfo, "Output", "输出")
	}
	if err == nil && (len(s.inputs) == 0 || len(s.outputs) == 0) {
		err = errors.New("模型没有输入或没有输出")
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	for _, io := range s.inputs {
		s.inNames = append(s.inNames, cString(io.Name))
	}
	for _, io := range s.outputs {
		s.outNames = append(s.outNames, cString(io.Name))
	}
	return s, nil
}

// listIO 列出会话的输入（或输出）：个数、名字、类型和形状。what 是函数名里的 Input、Output，label 是给人看的。
func (s *Session) listIO(fnCount, fnName, fnTypeInfo int, what, label string) ([]IO, error) {
	rt := s.rt
	var n uintptr
	if err := rt.check(rt.call(fnCount, s.h, uintptr(unsafe.Pointer(&n))), "SessionGet"+what+"Count"); err != nil {
		return nil, err
	}
	if n > 64 {
		return nil, fmt.Errorf("模型的%s太多：%d 个", label, n)
	}
	var alloc uintptr
	if err := rt.check(rt.call(fnGetAllocatorWithDefaultOptions, uintptr(unsafe.Pointer(&alloc))), "GetAllocatorWithDefaultOptions"); err != nil {
		return nil, err
	}
	out := make([]IO, n)
	for i := range out {
		var p uintptr
		if err := rt.check(rt.call(fnName, s.h, uintptr(i), alloc, uintptr(unsafe.Pointer(&p))), "SessionGet"+what+"Name"); err != nil {
			return nil, err
		}
		out[i].Name = goString(p)
		rt.call(fnAllocatorFree, alloc, p)
		var ti uintptr // OrtTypeInfo*
		if err := rt.check(rt.call(fnTypeInfo, s.h, uintptr(i), uintptr(unsafe.Pointer(&ti))), "SessionGet"+what+"TypeInfo"); err != nil {
			return nil, err
		}
		var info uintptr // const OrtTensorTypeAndShapeInfo*（属于 ti，不单独释放；不是张量时是 0）
		err := rt.check(rt.call(fnCastTypeInfoToTensorInfo, ti, uintptr(unsafe.Pointer(&info))), "CastTypeInfoToTensorInfo")
		if err == nil && info != 0 {
			out[i].Type, out[i].Shape, err = rt.typeAndShape(info)
		}
		rt.call(fnReleaseTypeInfo, ti)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// typeAndShape 读张量的元素类型和形状（info 是 OrtTensorTypeAndShapeInfo*；不定的维是 -1）。
func (rt *Runtime) typeAndShape(info uintptr) (ElementType, []int64, error) {
	var et uint32 // ONNXTensorElementDataType（C 的 enum，4 字节）
	if err := rt.check(rt.call(fnGetTensorElementType, info, uintptr(unsafe.Pointer(&et))), "GetTensorElementType"); err != nil {
		return 0, nil, err
	}
	var nd uintptr
	if err := rt.check(rt.call(fnGetDimensionsCount, info, uintptr(unsafe.Pointer(&nd))), "GetDimensionsCount"); err != nil {
		return 0, nil, err
	}
	if nd > 8 {
		return 0, nil, fmt.Errorf("维数 %d 不对", nd)
	}
	dims := make([]int64, nd)
	if nd > 0 {
		if err := rt.check(rt.call(fnGetDimensions, info, uintptr(unsafe.Pointer(&dims[0])), nd), "GetDimensions"); err != nil {
			return 0, nil, err
		}
	}
	return ElementType(et), dims, nil
}

// Inputs 是模型的输入（按模型里的顺序）。
func (s *Session) Inputs() []IO { return cloneIO(s.inputs) }

// Outputs 是模型的输出（按模型里的顺序，也是 [Session.RunNamed] 返回的顺序）。
func (s *Session) Outputs() []IO { return cloneIO(s.outputs) }

func cloneIO(ios []IO) []IO {
	out := slices.Clone(ios)
	for i := range out {
		out[i].Shape = slices.Clone(out[i].Shape)
	}
	return out
}

// Close 释放会话（之后不能再用；正在跑的要先跑完）。会话一般跟进程一样长，不用关；加载到一半出错、测试里用。
func (s *Session) Close() {
	if s.h != 0 {
		s.rt.call(fnReleaseSession, s.h)
		s.h = 0
	}
}

// Run 跑一次：input 按 shape（比如 [1, 3, 224, 224]）作为第一个输入，返回第一个输出的数据和形状（要是 float32、每一维都大于 0）。
func (s *Session) Run(input []float32, shape []int64) ([]float32, []int64, error) {
	n := int64(1)
	for _, d := range shape {
		n *= d
	}
	if len(shape) == 0 || n != int64(len(input)) || n == 0 {
		return nil, nil, fmt.Errorf("输入的形状 %v 和长度 %d 对不上", shape, len(input))
	}
	outs, err := s.run([]Tensor{{Shape: shape, Float32: input}}, []int{0}, []int{0})
	if err != nil {
		return nil, nil, err
	}
	out := outs[0]
	if out.Float32 == nil {
		return nil, nil, errors.New("输出不是 float32")
	}
	if len(out.Shape) == 0 || slices.ContainsFunc(out.Shape, func(d int64) bool { return d <= 0 }) {
		return nil, nil, fmt.Errorf("输出的形状 %v 不对", out.Shape)
	}
	return out.Float32, out.Shape, nil
}

// RunNamed 跑一次：inputs 按名字给模型的全部输入（元素类型要和 [Session.Inputs] 的一样），返回 outputs 列出的输出（按列出的
// 顺序；不列就是全部，顺序同 [Session.Outputs]）。只取要的输出时，推理库只算得出它们要的那部分。
func (s *Session) RunNamed(inputs map[string]Tensor, outputs ...string) ([]Tensor, error) {
	if len(inputs) != len(s.inputs) {
		return nil, fmt.Errorf("模型要 %d 个输入，给了 %d 个", len(s.inputs), len(inputs))
	}
	ins := make([]Tensor, len(s.inputs))
	inIdx := make([]int, len(s.inputs))
	for i, io := range s.inputs {
		t, ok := inputs[io.Name]
		if !ok {
			return nil, fmt.Errorf("没有给输入 %s", io.Name)
		}
		if t.Type() != io.Type {
			return nil, fmt.Errorf("输入 %s 应是 %v，给的是 %v", io.Name, io.Type, t.Type())
		}
		ins[i], inIdx[i] = t, i
	}
	var outIdx []int
	for _, name := range outputs {
		k := slices.IndexFunc(s.outputs, func(io IO) bool { return io.Name == name })
		if k < 0 {
			return nil, fmt.Errorf("模型没有输出 %s", name)
		}
		outIdx = append(outIdx, k)
	}
	if len(outputs) == 0 {
		for i := range s.outputs {
			outIdx = append(outIdx, i)
		}
	}
	return s.run(ins, inIdx, outIdx)
}

// run 跑一次：ins[i] 是第 inIdx[i] 个输入，取第 outIdx[...] 个输出。
func (s *Session) run(ins []Tensor, inIdx, outIdx []int) ([]Tensor, error) {
	rt := s.rt
	values := make([]uintptr, len(ins)) // OrtValue*
	defer func() {
		for _, v := range values {
			if v != 0 {
				rt.call(fnReleaseValue, v)
			}
		}
	}()
	for i, t := range ins {
		v, err := rt.newTensor(t)
		if err != nil {
			return nil, fmt.Errorf("输入 %s：%w", s.inputs[inIdx[i]].Name, err)
		}
		values[i] = v
	}
	inNames := make([]uintptr, len(inIdx))
	for i, k := range inIdx {
		inNames[i] = uintptr(unsafe.Pointer(&s.inNames[k][0]))
	}
	outNames := make([]uintptr, len(outIdx))
	for i, k := range outIdx {
		outNames[i] = uintptr(unsafe.Pointer(&s.outNames[k][0]))
	}
	outs := make([]uintptr, len(outIdx))
	status := rt.call(fnRun, s.h, 0, uintptr(unsafe.Pointer(&inNames[0])), uintptr(unsafe.Pointer(&values[0])), uintptr(len(values)),
		uintptr(unsafe.Pointer(&outNames[0])), uintptr(len(outNames)), uintptr(unsafe.Pointer(&outs[0])))
	// 张量直接用的输入的内存（推理库不复制），名字在 s 里：Run 返回之前都不能回收。
	runtime.KeepAlive(ins)
	runtime.KeepAlive(s)
	defer func() {
		for _, v := range outs {
			if v != 0 {
				rt.call(fnReleaseValue, v)
			}
		}
	}()
	if err := rt.check(status, "Run"); err != nil {
		return nil, err
	}
	result := make([]Tensor, len(outs))
	for i, v := range outs {
		t, err := rt.readTensor(v)
		if err != nil {
			return nil, fmt.Errorf("输出 %s：%w", s.outputs[outIdx[i]].Name, err)
		}
		result[i] = t
	}
	return result, nil
}

// newTensor 建一个直接用 t 的数据的张量（推理库不复制：用完之前 t 不能回收）。用完 ReleaseValue。
func (rt *Runtime) newTensor(t Tensor) (uintptr, error) {
	n := int64(1)
	for _, d := range t.Shape {
		if d <= 0 {
			return 0, fmt.Errorf("形状 %v 不对", t.Shape)
		}
		n *= d
	}
	var count int
	switch t.Type() {
	case Float32:
		count = len(t.Float32)
	case Int32:
		count = len(t.Int32)
	case Int64:
		count = len(t.Int64)
	default:
		return 0, errors.New("数据要是 float32、int32、int64 中的一种")
	}
	if len(t.Shape) == 0 || n != int64(count) {
		return 0, fmt.Errorf("形状 %v 和长度 %d 对不上", t.Shape, count)
	}
	var v, status uintptr
	shape, nd := uintptr(unsafe.Pointer(&t.Shape[0])), uintptr(len(t.Shape))
	switch t.Type() {
	case Float32:
		status = rt.call(fnCreateTensorWithDataAsOrtValue, rt.mem, uintptr(unsafe.Pointer(&t.Float32[0])), uintptr(count*4), shape, nd,
			uintptr(Float32), uintptr(unsafe.Pointer(&v)))
	case Int32:
		status = rt.call(fnCreateTensorWithDataAsOrtValue, rt.mem, uintptr(unsafe.Pointer(&t.Int32[0])), uintptr(count*4), shape, nd,
			uintptr(Int32), uintptr(unsafe.Pointer(&v)))
	case Int64:
		status = rt.call(fnCreateTensorWithDataAsOrtValue, rt.mem, uintptr(unsafe.Pointer(&t.Int64[0])), uintptr(count*8), shape, nd,
			uintptr(Int64), uintptr(unsafe.Pointer(&v)))
	}
	runtime.KeepAlive(t)
	if err := rt.check(status, "CreateTensorWithDataAsOrtValue"); err != nil {
		return 0, err
	}
	return v, nil
}

// readTensor 复制输出的张量（float32、int32、int64；可以是 0 个元素）。
func (rt *Runtime) readTensor(v uintptr) (Tensor, error) {
	var info uintptr
	if err := rt.check(rt.call(fnGetTensorTypeAndShape, v, uintptr(unsafe.Pointer(&info))), "GetTensorTypeAndShape"); err != nil {
		return Tensor{}, err
	}
	et, dims, err := rt.typeAndShape(info)
	rt.call(fnReleaseTensorTypeAndShapeInfo, info)
	if err != nil {
		return Tensor{}, err
	}
	if slices.ContainsFunc(dims, func(d int64) bool { return d < 0 }) {
		return Tensor{}, fmt.Errorf("形状 %v 不对", dims)
	}
	count := int64(1)
	if slices.Contains(dims, 0) {
		count = 0
	}
	for _, d := range dims {
		if count == 0 {
			break
		}
		if count > maxTensorElements/d {
			return Tensor{}, fmt.Errorf("太大：%v", dims)
		}
		count *= d
	}
	var p unsafe.Pointer
	if count > 0 {
		var addr uintptr
		if err := rt.check(rt.call(fnGetTensorMutableData, v, uintptr(unsafe.Pointer(&addr))), "GetTensorMutableData"); err != nil {
			return Tensor{}, err
		}
		p = *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	}
	t := Tensor{Shape: dims}
	switch et {
	case Float32:
		t.Float32 = copyData[float32](p, count)
	case Int32:
		t.Int32 = copyData[int32](p, count)
	case Int64:
		t.Int64 = copyData[int64](p, count)
	default:
		return Tensor{}, fmt.Errorf("元素类型 %d 不支持", int(et))
	}
	return t, nil
}

// copyData 复制 C 内存 p 里的 n 个 T（n 为 0 时 p 可以是空的，返回空的、不是 nil）。
func copyData[T float32 | int32 | int64](p unsafe.Pointer, n int64) []T {
	out := make([]T, n)
	if n > 0 {
		copy(out, unsafe.Slice((*T)(p), n))
	}
	return out
}
