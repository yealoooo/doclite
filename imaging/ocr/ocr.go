// Package ocr 是服务端的文字识别（requirements 5.11"双层 PDF"、5.14；docs/design-models-ocr.md 6.1、6.2）：从调用方给的路径读
// 检测、识别模型（核对大小和 SHA-256，不嵌进可执行文件），用调用方给的推理库建会话，认出一页上每行的字、位置（四个角）和每个字
// 沿行方向的边界（[Engine.Recognize]、[Engine.RecognizeFile]）。只有服务端引用；不读配置、环境变量，没有全局状态，不管 HTTP、
// 数据库、存储。
//
// 一页的管线（pipeline.go）：给的图是存着的图按 EXIF 转正后的全尺寸（坐标都用它的，存着的图不动）→ 方向模型摆正（调用方给的
// [Orienter]，把握 ≥ [orientMin] 才用；不够时兜底：几个方向各认几行、取把握高的）→ 调用方给版面检测时去章（章框里换成红通道
// 的灰度，只改送去识别的那份）→ 检测（长边缩到 [DefaultDetLongEdge]，DB 后处理）→ 按先上后左排序 → 每行裁出来（竖的转 90°）
// → 识别（高 48，按宽度排序后成批，CTC 贪心解码）→ 坐标换回给的图。
package ocr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"

	"doclite/imaging/infer"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// Error 是 [Open] 的错误：Code 是原因的代码（[CodeMissing] 等；调用方按它换成给人看的话），Err 是详情（可能带路径，只写日志）。
type Error struct {
	Code string
	Err  error
}

// [Error] 的 Code（同 imaging/layout）。
const (
	CodeMissing   = "missing"    // 没有模型文件
	CodeMismatch  = "mismatch"   // 模型文件的大小或校验值不是认识的
	CodeNoRuntime = "no_runtime" // 没有推理库
	CodeLoad      = "load"       // 加载不了（读文件、建会话、输入输出对不上）
)

func (e *Error) Error() string {
	if e.Err == nil {
		return "文字识别模型不可用（" + e.Code + "）"
	}
	return "文字识别模型不可用（" + e.Code + "）：" + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// Paths 是模型文件的路径。
type Paths struct {
	Det string // 检测：PP-OCRv6_medium_det
	Rec string // 识别：PP-OCRv6_medium_rec，或 small_rec（快约一倍，章压住的字差一点，见 docs/design-models-ocr.md 6.1）
}

// Orienter 测整页应该顺时针转多少度才正和把握（imaging/docmodel 的 Models.Orient）。可以并发调用。
type Orienter interface {
	Orient(img *raster.Raster) (deg int, conf float64, ok bool)
}

// LayoutDetector 找印章（imaging/layout 的 Model.DetectLayout）。可以并发调用。
type LayoutDetector interface {
	DetectLayout(img *raster.Raster, want raster.LayoutWant) raster.LayoutFound
}

// 推荐的默认（docs/design-models-ocr.md 6.1 的实测）。
const (
	// DefaultDetLongEdge：检测时长边缩到这么多像素。
	DefaultDetLongEdge = 1600
	// DefaultRecBatch：识别一批最多几行（按宽度排序后成批）。6 和 16 一样快，16 的峰值多约 1.8 GB。
	DefaultRecBatch = 6
)

// Options 是 [Open] 的选项。零值可用（不摆正、不去章、一个线程）。
type Options struct {
	// Threads 是一次推理内部用几个线程（检测、识别各一个会话，<= 0 当 1）。
	Threads int
	// Orient 测方向（可为 nil：只靠兜底）；Layout 找印章（可为 nil：不去章）。
	Orient Orienter
	Layout LayoutDetector
	// Memory（可为 nil）：[Engine.RecognizeFile] 按 [Engine.FileMemory] 在里面等着占；调用方自己占预算时不给。
	Memory *membudget.Budget
	// MaxPixels 是 [Engine.RecognizeFile] 的像素总数上限（<= 0 不限）。
	MaxPixels int64
	// Log 记推理出错（可为 nil）。
	Log *slog.Logger

	// 下面几项只给实测用（0 是推荐的默认）；改了结果会变，版本号不变，服务端不要配。
	DetLongEdge int               // 检测的长边
	RecBatch    int               // 识别一批最多几行
	LowMemory   bool              // 推理库不用内存池（infer.SessionOptions.LowMemory）
	GraphLevel  int               // TEMP
	Config      map[string]string // TEMP
}

// Engine 是加载好的识别模型。可以并发用（每页另占的内存见 [Engine.Memory]，调用方自己限制同时识别几页）。
type Engine struct {
	det, rec *infer.Session
	dict     []string
	version  string
	opt      Options
	log      *slog.Logger
}

// Open 读模型文件，核对大小和 SHA-256（model.go 里认识的几个），用 rt（可为 nil：报 [CodeNoRuntime]）建会话。出错时是 [*Error]；
// 文件不对时不用推理库，rt 为 nil 也照样核对。
func Open(rt *infer.Runtime, p Paths, opt Options) (*Engine, error) {
	detData, det, err := readModel(p.Det, detModels)
	if err != nil {
		return nil, err
	}
	recData, rec, err := readModel(p.Rec, recModels)
	if err != nil {
		return nil, err
	}
	if rt == nil {
		return nil, &Error{Code: CodeNoRuntime}
	}
	// 不用内存池（峰值少约 0.3 GB，速度一样）、线程不空转（CPU 时间少 10%～15%，速度一样）：docs/design-models-ocr.md 6.1。
	so := infer.SessionOptions{Threads: opt.Threads, LowMemory: true, NoSpin: true}
	e := &Engine{dict: dictionary(), opt: opt, log: opt.Log}
	if e.log == nil {
		e.log = slog.New(slog.DiscardHandler)
	}
	if e.opt.DetLongEdge <= 0 {
		e.opt.DetLongEdge = DefaultDetLongEdge
	}
	if e.opt.RecBatch <= 0 {
		e.opt.RecBatch = DefaultRecBatch
	}
	if e.det, err = rt.NewSessionWith(detData, so); err != nil {
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	if e.rec, err = rt.NewSessionWith(recData, so); err != nil {
		e.det.Close()
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	if err := e.checkIO(); err != nil {
		e.Close()
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	e.version = versionOf(det, rec)
	return e, nil
}

// versionOf 是识别的版本号（存结果时一起存，换模型或改算法就变）：检测、识别都是 medium 时 pp-ocrv6-medium/<算法版本>，
// 否则写出各自的档位，比如 pp-ocrv6-medium-det-small-rec/1。
func versionOf(det, rec modelFile) string {
	if det.tier == rec.tier {
		return fmt.Sprintf("pp-ocrv6-%s/%d", det.tier, algoVersion)
	}
	return fmt.Sprintf("pp-ocrv6-%s-det-%s-rec/%d", det.tier, rec.tier, algoVersion)
}

// readModel 读 path，按大小和 SHA-256 认出是 known 里的哪个。
func readModel(path string, known []modelFile) ([]byte, modelFile, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, modelFile{}, &Error{Code: CodeMissing, Err: err}
	}
	if err != nil {
		return nil, modelFile{}, &Error{Code: CodeLoad, Err: err}
	}
	k := slices.IndexFunc(known, func(m modelFile) bool { return m.size == st.Size() })
	if k < 0 {
		return nil, modelFile{}, &Error{Code: CodeMismatch, Err: fmt.Errorf("%s 是 %d 字节，不是认识的模型（%s）", path, st.Size(), modelNames(known))}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, modelFile{}, &Error{Code: CodeLoad, Err: err}
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != known[k].sha256 {
		return nil, modelFile{}, &Error{Code: CodeMismatch, Err: fmt.Errorf("%s 的 SHA-256 是 %x，%s 应为 %s", path, sum, known[k].name, known[k].sha256)}
	}
	return data, known[k], nil
}

func modelNames(ms []modelFile) string {
	var b bytes.Buffer
	for i, m := range ms {
		if i > 0 {
			b.WriteString("、")
		}
		b.WriteString(m.name)
	}
	return b.String()
}

// checkIO 核对两个模型的输入输出（防止对接层、模型文件出错）：各一个 float32 输入、一个 float32 输出，识别的类别数和字典对得上。
func (e *Engine) checkIO() error {
	for _, s := range []*infer.Session{e.det, e.rec} {
		in, out := s.Inputs(), s.Outputs()
		if len(in) != 1 || in[0].Type != infer.Float32 || len(in[0].Shape) != 4 || len(out) < 1 || out[0].Type != infer.Float32 {
			return fmt.Errorf("模型的输入输出不对：%+v → %+v", in, out)
		}
	}
	if out := e.rec.Outputs()[0]; len(out.Shape) != 3 || (out.Shape[2] > 0 && out.Shape[2] != int64(len(e.dict))) {
		return fmt.Errorf("识别模型的输出 %v 和字典（%d 类）对不上", out.Shape, len(e.dict))
	}
	return nil
}

// Version 是识别的版本号（比如 pp-ocrv6-medium/1）：存结果时一起存，换了就要重新识别。
func (e *Engine) Version() string { return e.version }

// Close 释放会话（测试里用；服务端的跟进程一样长）。
func (e *Engine) Close() {
	e.det.Close()
	e.rec.Close()
}
