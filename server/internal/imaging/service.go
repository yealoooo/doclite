// Package imaging 是服务端的图像接口（requirements 5.14，docs/design-models-ocr.md 5.0、5.2；M19-2 起）：检测接口、处理接口
// 共用的 service（M19-4、M19-5 加 handler 和接口；M20 的处理流程也调它）。不碰表，不存图、不建版本、不缓存图片（硬性规则 11、12）。
//
// M19-2 只有骨架：启动时在后台加载推理库（ONNX Runtime，解到 RUNTIME_DIR）、修图用的模型（imaging/docmodel：方向、文字检测
// tiny，和客户端同一组）、版面模型（imaging/layout，找印章；文件不在仓库里，路径是 LAYOUT_MODEL_PATH），建引擎的运行环境
// （[Service.Env]：像素上限、内存预算来自配置，印章检测器是版面模型）；报每项能力能不能用（[Service.Capabilities]）；同时处理
// 几张、内存预算不等待（[Service.Acquire]：排不上是 [ErrBusy]，以后的接口回 503 busy）。加载不了只记日志，那一项不可用，
// server 照常启动。
package imaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"

	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/infer"
	"doclite/imaging/layout"
	"doclite/imaging/membudget"
)

// Options 是图像接口的配置（config.Imaging 和 MAX_IMAGE_PIXELS；测试里直接给）。零值：不加载推理库和模型（各项能力都不可用），
// 同时处理的个数、内存预算用默认值。
type Options struct {
	// RuntimeDir 是推理库解到的目录；空的时候不加载推理库（修图模型、印章检测都不可用）。
	RuntimeDir string
	// LayoutModel 是版面模型文件的路径；空的时候印章检测不可用。
	LayoutModel string
	// Concurrency 是同时处理几张（<= 0：CPU 核数的一半，至少 1）。
	Concurrency int
	// MemoryBytes 是内存预算（<= 0：DefaultMemoryBytes）。
	MemoryBytes int64
	// MaxPixels 是原图像素总数的上限（MAX_IMAGE_PIXELS；<= 0 不限）。
	MaxPixels int64
}

// DefaultMemoryBytes 是默认的内存预算（同客户端的修图预算，客户端能修的图服务端也能处理）。
const DefaultMemoryBytes = 1536 << 20

// 能力的名字（[Capability.Name]）。
const (
	// CapSeals 是印章检测（版面模型；M19-4 的能力查询里的 detectors 用这个名字）。
	CapSeals = "seals"
	// CapEditModels 是修图用的模型（方向、文字检测）：自动摆正、纠斜、去黑边用它们更准，文字增强要它们。
	CapEditModels = "edit_models"
)

// 不可用的原因（给人看，不带路径）。
const (
	ReasonLoading      = "模型还在加载"
	ReasonNoRuntimeDir = "没有配置推理库目录"
	ReasonNoLayout     = "没有配置版面模型"
)

// editModelNames 是修图模型的名字（能力查询用）。
const editModelNames = "PP-LCNet_x1_0_doc_ori + PP-OCRv6_tiny_det"

// ErrBusy：同时处理的个数满了，或者内存预算现在预留不到（不等待；以后的接口回 503 busy，调用方稍后重试）。
var ErrBusy = errors.New("服务器正忙，请稍后重试")

// TooLargeError：要的内存超过整个预算，这张图处理不了（以后的接口回 413）。
type TooLargeError struct {
	Need, Limit int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("这张图太大，处理约要 %d MB 内存，超过上限 %d MB", e.Need>>20, e.Limit>>20)
}

// Capability 是一项能力能不能用。
type Capability struct {
	Name      string
	Available bool
	// Reason 是不可用的原因（给人看，不带路径）。
	Reason string
	// Model 是用的模型（名字）。
	Model string
}

// Service 是图像接口的 service。可以并发用。
type Service struct {
	opts Options
	log  *slog.Logger
	env  *imageedit.Env
	// edit 是修图模型（docmodel；没有推理库目录时是 nil，自动类只用规则法）。
	edit *docmodel.Models
	// budget 是接口的内存预算（[Service.Acquire] 不等待地预留）。env 另有一份同样上限的预算（引擎里整张解码时等着占）：每次用
	// env 之前都先在 budget 里按同样的估算占好，所以 env 那份不会真的等；两份分开是为了不重复占同一份（重复占会自己等自己）。
	budget *membudget.Budget
	slots  chan struct{}

	start  sync.Once
	loaded chan struct{} // 后台加载结束（成功或失败）时关闭；关闭之前不读下面几项
	layout *layout.Detector
	// editReason、sealReason：不可用的原因（空的是能用）。
	editReason, sealReason string
	// layoutMu：版面模型一次只跑一个（跑一次另占约 0.5 GB，推理库内部多线程）。
	layoutMu sync.Mutex
}

// NewService 建 service（不加载：[Service.Start] 在后台加载，app 建好就调）。log 可为 nil。
func NewService(opts Options, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = max(1, runtime.NumCPU()/2)
	}
	if opts.MemoryBytes <= 0 {
		opts.MemoryBytes = DefaultMemoryBytes
	}
	s := &Service{
		opts:   opts,
		log:    log,
		budget: membudget.New(opts.MemoryBytes),
		slots:  make(chan struct{}, opts.Concurrency),
		loaded: make(chan struct{}),
	}
	cfg := imageedit.EnvConfig{Seals: sealDetector{s}, Log: log, Memory: membudget.New(opts.MemoryBytes), MaxPixels: opts.MaxPixels}
	if opts.RuntimeDir != "" {
		s.edit = docmodel.New(opts.RuntimeDir, log)
		cfg.Models = s.edit
	}
	s.env = imageedit.NewEnv(cfg)
	return s
}

// Start 在后台加载推理库和模型（只做一次）：加载不了只记日志，那一项不可用。
func (s *Service) Start() {
	s.start.Do(func() { go s.load() })
}

func (s *Service) load() {
	defer close(s.loaded)
	t := time.Now()
	if s.opts.RuntimeDir == "" {
		s.editReason, s.sealReason = ReasonNoRuntimeDir, ReasonNoRuntimeDir
		s.log.Warn("图像接口：没有配置推理库目录，修图模型、印章检测都不可用")
		return
	}
	// 修图模型：docmodel 自己加载推理库（一个进程只加载一次）、记日志。
	if ok, reason := s.edit.Available(); !ok {
		s.editReason = reason
	}
	rt, err := infer.Open(s.opts.RuntimeDir)
	switch {
	case err != nil:
		var ie *infer.Error
		s.sealReason = layout.ReasonNoRuntime
		if errors.As(err, &ie) {
			s.sealReason = ie.Reason
		}
	case s.opts.LayoutModel == "":
		s.sealReason = ReasonNoLayout
		s.log.Warn("图像接口：没有配置版面模型（LAYOUT_MODEL_PATH），印章检测不可用")
	default:
		det, err := layout.Open(rt, s.opts.LayoutModel, layout.Options{Threads: max(1, runtime.NumCPU()/2), Log: s.log})
		if err != nil {
			var le *layout.Error
			s.sealReason = layout.ReasonLoad
			if errors.As(err, &le) {
				s.sealReason = le.Reason
			}
			s.log.Warn("图像接口：版面模型不可用，印章检测不可用（见 server/models/README.md）", "path", s.opts.LayoutModel, "err", err)
			break
		}
		s.layout = det
		s.log.Info("图像接口：版面模型已加载", "model", layout.ModelName, "path", s.opts.LayoutModel)
	}
	s.log.Info("图像接口：加载完", "edit_models", s.editReason == "", "edit_models_reason", s.editReason,
		"seals", s.sealReason == "", "seals_reason", s.sealReason, "ms", time.Since(t).Milliseconds())
}

// wait 等后台加载结束（或 ctx 结束）：结束了返回 true。没调过 [Service.Start] 时不会结束。
func (s *Service) wait(ctx context.Context) bool {
	select {
	case <-s.loaded:
		return true
	case <-ctx.Done():
		return false
	}
}

// Capabilities 是各项能力（[CapSeals]、[CapEditModels]）能不能用：等后台加载结束（最多等到 ctx 结束，那时还没加载完的报
// [ReasonLoading]）。
func (s *Service) Capabilities(ctx context.Context) []Capability {
	caps := []Capability{{Name: CapSeals, Model: layout.ModelName}, {Name: CapEditModels, Model: editModelNames}}
	if !s.wait(ctx) {
		for i := range caps {
			caps[i].Reason = ReasonLoading
		}
		return caps
	}
	caps[0].Available, caps[0].Reason = s.sealReason == "", s.sealReason
	caps[1].Available, caps[1].Reason = s.editReason == "", s.editReason
	return caps
}

// Env 是引擎的运行环境：修图模型（没有推理库目录时没有，自动类只用规则法）、印章检测器（版面模型；用不了时报不可用和原因，
// 合成时印章增强记 unavailable）、内存预算、像素上限。用它之前先 [Service.Acquire]。
func (s *Service) Env() *imageedit.Env { return s.env }

// Acquire 不等待地占一个处理名额和 need 字节的内存预算（need 用引擎的估算，比如 imageedit.Source.Estimate）：名额满了或预算
// 现在不够是 [ErrBusy]，need 超过整个预算是 [*TooLargeError]。成功时用完调 release（只调一次）。
func (s *Service) Acquire(need int64) (release func(), err error) {
	if need > s.budget.Limit() {
		return nil, &TooLargeError{Need: need, Limit: s.budget.Limit()}
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return nil, ErrBusy
	}
	if !s.budget.TryAcquire(need) {
		<-s.slots
		return nil, ErrBusy
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			s.budget.Release(need)
			<-s.slots
		})
	}, nil
}

// sealDetector 是 Env 里的印章检测器：等后台加载结束，版面模型能用就用它（一次跑一个），不能用时报不可用和原因。
type sealDetector struct{ s *Service }

var _ imageedit.SealDetector = sealDetector{}

// sealWait 是印章检测最多等后台加载多久（启动后马上来的请求）。
const sealWait = 30 * time.Second

func (d sealDetector) DetectSeals(img *imageedit.Raster) ([]imageedit.FoundSeal, bool, string) {
	s := d.s
	ctx, cancel := context.WithTimeout(context.Background(), sealWait)
	defer cancel()
	if !s.wait(ctx) {
		return nil, false, ReasonLoading
	}
	if s.layout == nil {
		return nil, false, s.sealReason
	}
	s.layoutMu.Lock()
	defer s.layoutMu.Unlock()
	return s.layout.DetectSeals(img)
}
