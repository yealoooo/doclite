// Package imageapi 是服务端的图像接口（requirements 5.14，docs/design-models-ocr.md 5.0、5.2、5.4、5.5）：检测接口、处理
// 接口共用的 service（处理流程也调它）和 handler。不碰表，不存图、不建版本、不缓存图片（硬性规则 11、12）。
//
// service：启动时在后台加载推理库（ONNX Runtime，解到 RUNTIME_DIR）、修图用的模型（imaging/docmodel：方向、文字检测
// tiny，和客户端同一组）、版面模型（imaging/layout，找印章、照片；文件不在仓库里，路径是 LAYOUT_MODEL_PATH），建引擎的运行环境
// （像素上限、内存预算来自配置，版面检测器是版面模型）；报每项能力能不能用（[Service.Capabilities]）；同时处理
// 几张、内存预算（检测不等待，[Service.Acquire]：排不上是 [ErrBusy]，接口回 503 busy；处理、预览和处理流程的后台任务等着占，
// [Service.AcquireWait]）；检测（[Service.Detect]，印章、照片）；
// 按操作列表生成（[Service.Process]）；文字识别（M27-2，ocr.go：导出双层 PDF 调 [Service.Recognize]，同时识别几页、识别的内存预算另算）。
// 加载不了只记日志，那一项不可用，server 照常启动。
//
// 图像上的事（解码、转正、缩小、调检测器、框换回全尺寸）都在共用模块 imaging 里；这里只管接口、权限、上限、准入、临时文件
// （设计 5.0）。
package imageapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"sync"
	"time"

	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/infer"
	"doclite/imaging/layout"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// Options 是图像接口的配置（config.Imaging 和 MAX_IMAGE_PIXELS；测试里直接给）。零值：不加载推理库和模型（各项能力都不可用），
// 同时处理的个数、内存预算用默认值。
type Options struct {
	// RuntimeDir 是推理库解到的目录；空的时候不加载推理库（修图模型、印章和照片检测都不可用）。
	RuntimeDir string
	// LayoutModel 是版面模型文件的路径；空的时候印章、照片检测不可用。
	LayoutModel string
	// Concurrency 是同时处理几张（<= 0：CPU 核数的一半，至少 1）。
	Concurrency int
	// MemoryBytes 是内存预算（<= 0：defaultMemoryBytes）。
	MemoryBytes int64
	// MaxPixels 是原图像素总数的上限（MAX_IMAGE_PIXELS；<= 0 不限）。
	MaxPixels int64
	// ProcessTimeout 是处理一张图的时限（<= 0：defaultProcessTimeout）。测试里改短。
	ProcessTimeout time.Duration
	// WriteIdle 是处理接口写响应时多久写不出去就断开（<= 0：defaultWriteIdle；客户端连着不读，名额和内存预约一直占着）。
	// 测试里改短。
	WriteIdle time.Duration
	// Layout 只给测试用（nil：版面模型）：装上它就不加载版面模型，印章、照片检测直接调它，能力查询报能用（model 照样写版面模型的
	// 名字）。接口的测试用假的检测器测检测接口"找到了"的响应、数跑了几次，不用 130 MB 的模型。
	Layout imageedit.LayoutDetector
	// OCR 是文字识别（导出双层 PDF 用）的配置。
	OCR OCROptions
	// Recognizer 只给测试用（nil：按 OCR 加载识别模型）：装上它就不加载识别模型，识别直接调它，能力查询报能用。
	Recognizer Recognizer
}

// defaultWriteIdle 是 [Options.WriteIdle] 的默认值（同上传的请求体空闲超时）。
const defaultWriteIdle = 60 * time.Second

// defaultMemoryBytes 是默认的内存预算（同客户端的修图预算，客户端能修的图服务端也能处理）。
const defaultMemoryBytes = 1536 << 20

// 能力的名字（[Capability.Name]）。
const (
	// capSeals 是印章检测（版面模型；能力查询里的 detectors 用这个名字）。
	capSeals = "seals"
	// capPhotos 是照片检测（同一个版面模型）：背景白化、去噪点保住照片用，二值化在框里用误差扩散的点。
	capPhotos = "photos"
	// capEditModels 是修图用的模型（方向、文字检测）：自动摆正、纠斜、去黑边用它们更准，文字增强要它们。
	capEditModels = "edit_models"
)

// 不可用的原因（给人看，不带路径）。
const (
	reasonLoading      = "模型还在加载"
	reasonNoRuntimeDir = "没有配置推理库目录"
	// reasonNoRuntime：推理库加载不了（版面模型、文字识别都用它）。
	reasonNoRuntime = "推理库不可用"
	reasonNoLayout  = "没有配置版面模型"
	// 版面模型加载不了的原因（按 layout.Error 的 Code，[layoutReason]）。
	reasonLayoutMissing  = "没有版面模型文件"
	reasonLayoutMismatch = "版面模型文件不对（大小或校验值和记录的不一样）"
	reasonLayoutLoad     = "版面模型加载不了（详情见日志）"
)

// layoutReason 是 layout.Open 的错误给人看的原因。
func layoutReason(err error) string {
	var le *layout.Error
	if errors.As(err, &le) {
		switch le.Code {
		case layout.CodeMissing:
			return reasonLayoutMissing
		case layout.CodeMismatch:
			return reasonLayoutMismatch
		case layout.CodeNoRuntime:
			return reasonNoRuntime
		}
	}
	return reasonLayoutLoad
}

// editModelNames 是修图模型的名字（能力查询用）。
const editModelNames = "PP-LCNet_x1_0_doc_ori + PP-OCRv6_tiny_det"

// ErrBusy：同时处理的个数满了，或者内存预算现在预留不到（不等待；接口回 503 busy，调用方稍后重试）。
var ErrBusy = errors.New("服务器正忙，请稍后重试")

// TooLargeError：要的内存超过整个预算，这张图处理不了（接口回 413）。
type TooLargeError struct {
	Need, Limit int64
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("这张图太大，处理约要 %d MB 内存，超过上限 %d MB", e.Need>>20, e.Limit>>20)
}

// Capability 是一项能力能不能用（能力查询的 detectors 里一项就是它）。
type Capability struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	// Reason 是不可用的原因（给人看，不带路径）。
	Reason string `json:"reason,omitempty"`
	// Model 是用的模型（名字）。
	Model string `json:"model,omitempty"`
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
	layout *layout.Model
	// editReason、layoutReason：修图模型、版面模型（印章、照片检测）不可用的原因（空的是能用）。
	editReason, layoutReason string
	// layoutMu：版面模型一次只跑一个（跑一次另占约 0.5 GB，推理库内部多线程）。
	layoutMu sync.Mutex

	// ocr 是文字识别（后台加载结束后才读；用不了时是 nil，原因在 ocrReason）。ocrSlots 限同时识别几页，ocrBudget 是识别的内存预算
	// （ocr 按每页的估算在里面等着占）。
	ocr       Recognizer
	ocrReason string
	ocrSlots  chan struct{}
	ocrBudget *membudget.Budget
	// ocrSuffix 是降级时识别版本的后缀（[suffixNoOrient]、[suffixNoSeal]）。
	ocrSuffix string
}

// NewService 建 service（不加载：[Service.Start] 在后台加载，app 建好就调）。
func NewService(opts Options, log *slog.Logger) *Service {
	if opts.Concurrency <= 0 {
		opts.Concurrency = max(1, runtime.NumCPU()/2)
	}
	if opts.MemoryBytes <= 0 {
		opts.MemoryBytes = defaultMemoryBytes
	}
	if opts.WriteIdle <= 0 {
		opts.WriteIdle = defaultWriteIdle
	}
	if opts.ProcessTimeout <= 0 {
		opts.ProcessTimeout = defaultProcessTimeout
	}
	if opts.OCR.Threads <= 0 {
		opts.OCR.Threads = defaultOCRThreads
	}
	if opts.OCR.Concurrency <= 0 {
		opts.OCR.Concurrency = defaultOCRConcurrency
	}
	if opts.OCR.MemoryBytes <= 0 {
		opts.OCR.MemoryBytes = defaultOCRMemoryBytes
	}
	s := &Service{
		opts:      opts,
		log:       log,
		budget:    membudget.New(opts.MemoryBytes),
		slots:     make(chan struct{}, opts.Concurrency),
		loaded:    make(chan struct{}),
		ocrSlots:  make(chan struct{}, opts.OCR.Concurrency),
		ocrBudget: membudget.New(opts.OCR.MemoryBytes),
	}
	cfg := imageedit.EnvConfig{Layout: layoutDetector{s}, Log: log, Memory: membudget.New(opts.MemoryBytes), MaxPixels: opts.MaxPixels}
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
		s.editReason, s.layoutReason = reasonNoRuntimeDir, reasonNoRuntimeDir
		if s.opts.Layout != nil {
			s.layoutReason = ""
		}
		s.loadOCR(nil, reasonNoRuntimeDir)
		s.log.Warn("图像接口：没有配置推理库目录，修图模型、印章和照片检测、文字识别都不可用")
		return
	}
	// 修图模型：docmodel 自己加载推理库（一个进程只加载一次）、记日志。
	if ok, reason := s.edit.Available(); !ok {
		s.editReason = reason
	}
	rt, err := infer.Open(s.opts.RuntimeDir)
	rtReason := ""
	if err != nil {
		var ie *infer.Error
		rtReason = reasonNoRuntime
		if errors.As(err, &ie) {
			rtReason = ie.Reason
		}
	}
	switch {
	case s.opts.Layout != nil: // 测试装的检测器：不加载版面模型
	case err != nil:
		s.layoutReason = rtReason
	case s.opts.LayoutModel == "":
		s.layoutReason = reasonNoLayout
		s.log.Warn("图像接口：没有配置版面模型（LAYOUT_MODEL_PATH），印章、照片检测不可用")
	default:
		// 照片候选里数文字行用修图的文字检测模型（满是字的地图不算照片）；它用不了时只按像素判断（imaging/layout 的 photoclass.go）。
		det, err := layout.Open(rt, s.opts.LayoutModel, layout.Options{Threads: max(1, runtime.NumCPU()/2), Log: s.log, Text: s.edit})
		if err != nil {
			s.layoutReason = layoutReason(err)
			s.log.Warn("图像接口：版面模型不可用，印章、照片检测不可用（见 server/models/README.md）", "path", s.opts.LayoutModel, "err", err)
			break
		}
		s.layout = det
		s.log.Info("图像接口：版面模型已加载", "model", layout.ModelName, "path", s.opts.LayoutModel)
	}
	// 文字识别在版面模型之后加载（去章要用它）。
	s.loadOCR(rt, rtReason)
	s.log.Info("图像接口：加载完", "edit_models", s.editReason == "", "edit_models_reason", s.editReason,
		"layout", s.layoutReason == "", "layout_reason", s.layoutReason, "ocr", s.ocr != nil, "ocr_reason", s.ocrReason,
		"ms", time.Since(t).Milliseconds())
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

// Capabilities 是各项能力（[capSeals]、[capPhotos]、[capEditModels]）能不能用：等后台加载结束（最多等到 ctx 结束，那时还没加载完
// 的报 [reasonLoading]）。印章、照片都用版面模型，能不能用一样。
func (s *Service) Capabilities(ctx context.Context) []Capability {
	caps := []Capability{{Name: capSeals, Model: layout.ModelName}, {Name: capPhotos, Model: layout.ModelName},
		{Name: capEditModels, Model: editModelNames}}
	if !s.wait(ctx) {
		for i := range caps {
			caps[i].Reason = reasonLoading
		}
		return caps
	}
	for i := range caps {
		reason := s.layoutReason
		if caps[i].Name == capEditModels {
			reason = s.editReason
		}
		caps[i].Available, caps[i].Reason = reason == "", reason
	}
	return caps
}

// Acquire 不等待地占一个处理名额和 need 字节的内存预算（need 用引擎的估算，比如 imageedit.Source.GenerateMemory、PreviewMemory）：
// 名额满了或预算现在不够是 [ErrBusy]，need 超过整个预算是 [*TooLargeError]。成功时用完调 [Lease.Release]；大图解码完、只剩小图
// 要处理时可以先 [Lease.Shrink] 还掉用不着的内存（名额留着），别的请求就不用为它 503。
func (s *Service) Acquire(need int64) (*Lease, error) {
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
	return &Lease{s: s, mem: need}, nil
}

// AcquireWait 同 [Service.Acquire]，但名额满了、预算不够时等着，不是 [ErrBusy]（处理、预览接口和后台任务用；检测用不等待的 Acquire）：
// 先等名额，再等预算；ctx 先结束时返回 ctx 的错误，什么也不占。need 超过整个预算是 [*TooLargeError]。
func (s *Service) AcquireWait(ctx context.Context, need int64) (*Lease, error) {
	if need > s.budget.Limit() {
		return nil, &TooLargeError{Need: need, Limit: s.budget.Limit()}
	}
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := s.budget.Acquire(ctx, need); err != nil {
		<-s.slots
		return nil, err
	}
	return &Lease{s: s, mem: need}, nil
}

// ProcessOptions 是 [Service.Process] 的选项；零值是不等待、不出封面。
type ProcessOptions struct {
	// Wait：名额满了、预算不够时等着（[Service.AcquireWait]），不报 [ErrBusy]（处理接口、服务端生成修图、处理流程的后台任务都等）。
	Wait bool
	// Cover：顺带从生成的图做封面（imageops.Processed 的 Cover，规则同客户端的封面；处理流程存新版本用）。
	Cover bool
}

// Lease 是 [Service.Acquire] 占到的一个处理名额和一份内存预算。可以并发用；Shrink、Release 可以多次调。
type Lease struct {
	s    *Service
	mu   sync.Mutex
	mem  int64 // 还占着的内存预算
	done bool  // 已经 Release
}

// Shrink 把占着的内存预算减到 keep 字节（不比现在的多；多出来的马上还给预算），名额留着。已经 Release 的不做事。
func (l *Lease) Shrink(keep int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done || keep >= l.mem {
		return
	}
	keep = max(keep, 0)
	l.s.budget.Release(l.mem - keep)
	l.mem = keep
}

// Grow 不等待地把占着的内存预算加到 total 字节（不比现在的少时不动）：预算现在不够是 [ErrBusy]（占着的不变），已经 Release 的
// 也是。超过整个预算的调用方先查（[TooLargeError]）。
func (l *Lease) Grow(total int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.done:
		return ErrBusy
	case total <= l.mem:
		return nil
	case !l.s.budget.TryAcquire(total - l.mem):
		return ErrBusy
	}
	l.mem = total
	return nil
}

// Release 还掉剩下的内存预算和名额（只还一次）。
func (l *Lease) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done {
		return
	}
	l.done = true
	l.s.budget.Release(l.mem)
	l.mem = 0
	<-l.s.slots
}

// Detectors 是检测接口认得的检测（POST imaging/detect 的 what；能力查询的 detectors 也按这个顺序列）。
var Detectors = []string{capSeals, capPhotos}

// Detection 是 [Service.Detect] 的结果。
type Detection struct {
	// Width、Height 是传进来的这张图按文件里的方向转正后的尺寸（结果里的坐标都在这个坐标系里；传的是原图时就是参数 seals 的
	// 坐标系，传缩小的预览时调用方自己按比例换回原图）。
	Width, Height int
	// Seals、Photos 是印章、照片检测的结果（问了 capSeals、capPhotos 才有）：框是这张图转正后的全尺寸像素、带分数，分数高的在前，
	// 印章最多 imageedit.MaxSeals 个、照片最多 imageedit.MaxPhotos 个；版面模型用不了时 Status 是 imageedit.FindUnavailable、Reason
	// 是原因。两样都问时版面模型只跑一次。
	Seals, Photos *imageedit.FindResult
}

// Detect 在 path 这张图上做 what 里的检测（名字见 [Detectors]，不认识的不做）：读文件头（像素上限）→ 按读预览的内存估算不等待地
// 占名额和预算（[Service.Acquire]）→ 解码、按文件里的方向转正、缩到预览的大小（长边 imageedit.PreviewLongEdge）→ 各项检测。
// 错误：读图、解码不了是 *imageedit.Error（码见 imageedit 的 Code*，解码的是 imgdecode 的 Kind；ctx 结束是 canceled）；排不上是
// [ErrBusy]；太大是 [*TooLargeError]。一项检测用不了不算错误（那一项写不可用和原因）。检测器本身取消不了（一次约 0.6～2 秒）。
func (s *Service) Detect(ctx context.Context, path string, what []string) (*Detection, error) {
	src, err := s.env.Open(path)
	if err != nil {
		return nil, err
	}
	lease, err := s.Acquire(src.PreviewMemory())
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	pv, err := s.env.LoadPreview(ctx, path, imageedit.PreviewLongEdge)
	if err != nil {
		return nil, err
	}
	// 解码、缩小完了：只留预览图那么多的内存预约，名额留到检测完（版面模型一次跑一个，排队时不占着大图的预约）。
	lease.Shrink(int64(len(pv.Img.Pix)))
	want := raster.LayoutWant{Seals: slices.Contains(what, capSeals), Photos: slices.Contains(what, capPhotos)}
	r := pv.DetectLayout(want)
	d := &Detection{Width: pv.Info.Width, Height: pv.Info.Height}
	if want.Seals {
		d.Seals = &r.Seals
	}
	if want.Photos {
		d.Photos = &r.Photos
	}
	return d, nil
}

// defaultProcessTimeout 是处理一张图（[Service.Process]）的默认时限（[Options.ProcessTimeout]），同客户端批量处理的 generateTimeout。
const defaultProcessTimeout = 3 * time.Minute

// ErrTimeout：处理超过时限没做完（[Options.ProcessTimeout]；接口回 503 busy，同"忙"：多半是服务器太忙）。
var ErrTimeout = errors.New("处理超时")

// Process 按操作列表从 path 这张原图生成（处理接口；处理流程也调它）：cur 是原图现在的参数（ParseSettings 过的），
// ops 是要做的操作（imageops.Parse 过的）。读文件头（像素上限）、定初始参数（imageops.NewJob）→ 按生成要的内存不等待地占
// 名额和预算（[Service.Acquire]，和 Generate 自己占的是同一个数）→ 生成（带【手动】的操作都做，自动的这张图自己测，印章、照片用版面
// 模型；模型用不了的那一步记 unavailable、照常出图，见 imageops.NewJob），最多 [Options.ProcessTimeout] → 内存预约减到生成的图那么大
// （名额留着）→ deliver（写响应；它返回之后才还名额，所以 deliver 不能无限期地等客户端）。
//
// 合成时要版面检测（找印章、照片，imageops.Job.NeedsLayout）的：版面模型一次跑一个，排队时不该占着整张的预约。所以
// 先只按读缩小图加检测要的内存不等待地占名额和预约（[Job.PreviewMemory]）→ 读缩小图（和生成时合成用的一样）→ 预约减到缩小图加检测的临时
// 数据（imageedit.PreviewWorkExtra）→ 在缩小图上把合成里的检测做完（这时排队等版面模型）→ 再不等待地把预约加到整张生成要的
// （[Lease.Grow]，预算不够是 [ErrBusy]）→ 生成（用记下的检测结果，不再等模型；结果和不先检测的逐字节一样）。整张要的超过整个预算
// 时一开始就是 [*TooLargeError]。
//
// 错误：读图、解码不了、参数不对、cur 里有文字增强而模型用不了是 *imageedit.Error；合成出错（手画的框出了图……）是
// *imageops.Error；排不上是 [ErrBusy]，太大是 [*TooLargeError]，超时是 [ErrTimeout]；deliver 的错误原样返回。解码、转正时随时
// 能停，合成（自动检测、找印章和照片）和之后的生成、编码中途不停（客户端断开也做完这一步）。
//
// opt 是零值时不等待（只剩单元测试这样调）；处理接口、服务端生成修图、处理流程用 [ProcessOptions] 的 Wait（存新版本的另加 Cover）。
func (s *Service) Process(ctx context.Context, path string, cur imageedit.Settings, ops []imageops.Op, opt ProcessOptions,
	deliver func(*imageops.Processed) error) error {
	job, err := imageops.NewJob(s.env, path, cur, ops)
	if err != nil {
		return err
	}
	if opt.Cover {
		job.WithCover()
	}
	need := job.Memory()
	if need > s.budget.Limit() {
		return &TooLargeError{Need: need, Limit: s.budget.Limit()}
	}
	var lease *Lease
	if opt.Wait {
		// 后台任务：等到整张要的名额和预约（不先在缩小图上检测：那样要分两次占预约，两个都在等加预约的任务会互相等死）；
		// 等的时间不算进处理时限。
		if lease, err = s.AcquireWait(ctx, need); err != nil {
			return err
		}
		defer lease.Release()
	}
	runCtx, cancel := context.WithTimeout(ctx, s.opts.ProcessTimeout)
	defer cancel()
	// 超时：这一张的时限到了，或者调用方的时限（等名额加处理，[RequestTimeout]）到了；调用方取消（客户端断开、退出）不算。
	timeout := func(err error) error {
		var ee *imageedit.Error
		if errors.As(err, &ee) && ee.Code == imageedit.CodeCanceled && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return ErrTimeout
		}
		return err
	}
	switch {
	case lease != nil: // 已经等到了
	case job.NeedsLayout():
		if lease, err = s.Acquire(job.PreviewMemory()); err != nil {
			return err
		}
		defer lease.Release()
		pv, err := s.env.LoadWorkPreview(runCtx, path, job.Initial())
		if err != nil {
			return timeout(err)
		}
		lease.Shrink(int64(len(pv.Img.Pix)) + imageedit.PreviewWorkExtra)
		job.PreDetect(pv)
		if err := lease.Grow(need); err != nil {
			return err
		}
	default:
		if lease, err = s.Acquire(need); err != nil {
			return err
		}
		defer lease.Release()
	}
	p, err := job.Run(runCtx)
	if err != nil {
		return timeout(err)
	}
	// 生成完了：只留生成的图那么多的内存预约（按 cap：编码时先按估计的大小分配），名额留到写完响应（deliver 自己要有写超时，
	// 见 Handler 的 writeProcessed）。
	lease.Shrink(int64(cap(p.Data)))
	return deliver(p)
}

// layoutDetector 是 Env 里的版面检测器（印章、照片）：等后台加载结束，版面模型能用就用它（一次跑一个；两样一起问只跑一次），不能用
// 时问了的都报不可用和原因。
type layoutDetector struct{ s *Service }

var _ imageedit.LayoutDetector = layoutDetector{}

// loadWait 是能力查询、版面检测最多等后台加载多久（启动后马上来的请求）。
const loadWait = 30 * time.Second

func (d layoutDetector) DetectLayout(img *raster.Raster, want raster.LayoutWant) raster.LayoutFound {
	s := d.s
	down := func(reason string) raster.LayoutFound {
		var out raster.LayoutFound
		if want.Seals {
			out.Seals.Reason = reason
		}
		if want.Photos {
			out.Photos.Reason = reason
		}
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), loadWait)
	defer cancel()
	if !s.wait(ctx) {
		return down(reasonLoading)
	}
	if s.opts.Layout != nil {
		return s.opts.Layout.DetectLayout(img, want)
	}
	if s.layout == nil {
		return down(s.layoutReason)
	}
	s.layoutMu.Lock()
	defer s.layoutMu.Unlock()
	return s.layout.DetectLayout(img, want)
}
