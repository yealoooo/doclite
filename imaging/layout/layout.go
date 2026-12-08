// Package layout 是服务端的版面模型（requirements 5.14，M19-2；docs/design-models-ocr.md 3.3、5.2）：从调用方给的路径读模型文件
// （核对大小和 SHA-256，不嵌进可执行文件）、用调用方给的推理库建会话、做前后处理，找出页面上的版面元素（[Detector.Detect]）；
// 用来找印章、照片（[Detector.DetectLayout]，实现 imageedit.LayoutDetector；照片 M21-3）。只有服务端引用（客户端不引用，可执行文件不变大）；
// 不读配置、环境变量，没有全局状态。
package layout

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"slices"

	"doclite/imaging/imageedit"
	"doclite/imaging/infer"
)

// Error 是 [Open] 的错误：Code 是原因的代码（[CodeMissing] 等；调用方按它换成给人看的话），Err 是详情（可能带路径，只写日志）。
type Error struct {
	Code string
	Err  error
}

// [Error] 的 Code。
const (
	CodeMissing   = "missing"    // 没有模型文件
	CodeMismatch  = "mismatch"   // 模型文件的大小或校验值和记录的不一样
	CodeNoRuntime = "no_runtime" // 没有推理库
	CodeLoad      = "load"       // 加载不了（读文件、建会话、输入输出对不上）
)

func (e *Error) Error() string {
	if e.Err == nil {
		return "版面模型不可用（" + e.Code + "）"
	}
	return "版面模型不可用（" + e.Code + "）：" + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// Options 是 [Open] 的选项。
type Options struct {
	// Threads 是一次推理内部用几个线程（<= 0 当 1）。
	Threads int
	// Log 记推理出错（可为 nil）。
	Log *slog.Logger
	// Text 是文字检测（可为 nil；服务端给修图用的 imaging/docmodel）：照片候选里数文字行，满是字的（地图、图纸）不算照片
	// （[tooMuchText]）。没给、用不了时只按像素判断照片。
	Text TextFinder
}

// TextFinder 找图上的文字行（imageedit.Models 的 TextBoxes，服务端是 imaging/docmodel 的文字检测模型）：每行一个旋转矩形；用不了、
// 出错时 ok 为 false。可以并发调用。
type TextFinder interface {
	TextBoxes(img *imageedit.Raster) ([]imageedit.TextBox, bool)
}

// Detector 是加载好的版面模型。可以并发用（每跑一次另占约 0.5 GB，调用方自己限制同时跑几个）。
type Detector struct {
	sess *infer.Session
	log  *slog.Logger
	text TextFinder
}

// Open 读 path 的模型文件，核对大小和 SHA-256（[ModelSize]、[ModelSHA256]），用 rt（可为 nil：报 [CodeNoRuntime]）建会话
// （省内存的选项：infer.SessionOptions.LowMemory）。出错时是 [*Error]；文件不对时不用推理库，rt 为 nil 也照样核对。
func Open(rt *infer.Runtime, path string, opt Options) (*Detector, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &Error{Code: CodeMissing, Err: err}
	}
	if err != nil {
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	if st.Size() != ModelSize {
		return nil, &Error{Code: CodeMismatch, Err: fmt.Errorf("%s 是 %d 字节，%s 应为 %d 字节", path, st.Size(), ModelName, ModelSize)}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != ModelSHA256 {
		return nil, &Error{Code: CodeMismatch, Err: fmt.Errorf("%s 的 SHA-256 是 %x，%s 应为 %s", path, sum, ModelName, ModelSHA256)}
	}
	if rt == nil {
		return nil, &Error{Code: CodeNoRuntime}
	}
	sess, err := rt.NewSessionWith(data, infer.SessionOptions{Threads: opt.Threads, LowMemory: true})
	if err != nil {
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	if err := checkIO(sess); err != nil {
		sess.Close()
		return nil, &Error{Code: CodeLoad, Err: err}
	}
	log := opt.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Detector{sess: sess, log: log, text: opt.Text}, nil
}

// checkIO 核对模型的输入输出和记录的一样（model.go；防止对接层出错）。
func checkIO(s *infer.Session) error {
	var ins []string
	for _, io := range s.Inputs() {
		if io.Type != infer.Float32 {
			return fmt.Errorf("输入 %s 是 %v，应为 float32", io.Name, io.Type)
		}
		ins = append(ins, io.Name)
	}
	slices.Sort(ins)
	if want := []string{inImShape, inImage, inScale}; !slices.Equal(ins, want) {
		return fmt.Errorf("模型的输入是 %v，应为 %v", ins, want)
	}
	outs := s.Outputs()
	if k := slices.IndexFunc(outs, func(io infer.IO) bool { return io.Name == outBoxes }); k < 0 || outs[k].Type != infer.Float32 ||
		len(outs[k].Shape) != 2 || outs[k].Shape[1] < boxCols {
		return fmt.Errorf("模型的输出不对：%+v", outs)
	}
	return nil
}

// Close 释放会话（测试里用；服务端的跟进程一样长）。
func (d *Detector) Close() { d.sess.Close() }

// Region 是找到的一块版面元素：类别（inference.yml 的 label_list，比如 seal、text、doc_title）、分数（0～1）、框（输入图的像素，
// 可以带小数）。
type Region struct {
	Label          string
	Score          float64
	X0, Y0, X1, Y1 float64
}

// Detect 找 img（1 或 3 通道，至少 2×2）上分数不低于 minScore 的版面元素（同一类重叠的只留分数高的），框是 img 的像素，按分数
// 从高到低。
func (d *Detector) Detect(img *imageedit.Raster, minScore float64) ([]Region, error) {
	if img == nil || img.W < 2 || img.H < 2 || (img.Ch != 1 && img.Ch != 3) || len(img.Pix) != img.W*img.H*img.Ch {
		return nil, errors.New("图不对")
	}
	outs, err := d.sess.RunNamed(map[string]infer.Tensor{
		inImage:   {Shape: []int64{1, 3, inputSize, inputSize}, Float32: inputTensor(img, inputSize)},
		inImShape: {Shape: []int64{1, 2}, Float32: []float32{inputSize, inputSize}},
		inScale:   {Shape: []int64{1, 2}, Float32: []float32{float32(inputSize) / float32(img.H), float32(inputSize) / float32(img.W)}},
	}, outBoxes)
	if err != nil {
		return nil, err
	}
	return regions(outs[0], img.W, img.H, minScore), nil
}

// nmsIoU：同一类的两个框交并比超过它算同一个（只留分数高的）。
const nmsIoU = 0.5

// regions 是 fetch_name_0（每行：类别、分数、x0、y0、x1、y1……，已经是输入图的像素）里分数够的框：夹到图里，去掉不到 1 像素宽高
// 的、类别不认识的，同一类里和分数更高的框重叠（交并比 > nmsIoU）的不要。按分数从高到低（一样的按原来的先后）。
func regions(out infer.Tensor, w, h int, minScore float64) []Region {
	if len(out.Shape) != 2 || out.Shape[1] < boxCols {
		return nil
	}
	cols := int(out.Shape[1])
	clamp := func(v float32, hi int) float64 { return min(max(float64(v), 0), float64(hi)) }
	var all []Region
	for i := 0; i+cols <= len(out.Float32); i += cols {
		r := out.Float32[i : i+cols]
		cls, score := int(r[0]), float64(r[1])
		if !(score >= minScore) || cls < 0 || cls >= len(labels) || float32(cls) != r[0] {
			continue
		}
		reg := Region{Label: labels[cls], Score: score, X0: clamp(r[2], w), Y0: clamp(r[3], h), X1: clamp(r[4], w), Y1: clamp(r[5], h)}
		if reg.X1-reg.X0 < 1 || reg.Y1-reg.Y0 < 1 {
			continue
		}
		all = append(all, reg)
	}
	slices.SortStableFunc(all, func(a, b Region) int { return cmp.Compare(b.Score, a.Score) })
	var kept []Region
	for _, r := range all {
		if !slices.ContainsFunc(kept, func(k Region) bool { return k.Label == r.Label && iou(k, r) > nmsIoU }) {
			kept = append(kept, r)
		}
	}
	return kept
}

func iou(a, b Region) float64 {
	ix := min(a.X1, b.X1) - max(a.X0, b.X0)
	iy := min(a.Y1, b.Y1) - max(a.Y0, b.Y0)
	if ix <= 0 || iy <= 0 {
		return 0
	}
	inter := ix * iy
	return inter / ((a.X1-a.X0)*(a.Y1-a.Y0) + (b.X1-b.X0)*(b.Y1-b.Y0) - inter)
}
