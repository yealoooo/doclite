package imageapi

import (
	"context"
	"errors"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/layout"
	"doclite/imaging/ocr"
	"doclite/imaging/raster"
)

// discardLog 是测试里不要的日志。
var discardLog = slog.New(slog.DiscardHandler)

// 不等待地占名额和内存：名额满了、预算不够是 ErrBusy，超过整个预算是 TooLargeError；还回去之后又能占；Release 只算一次；
// Shrink 先还内存、名额留着（检测排队等版面模型时不占着大图的预约）。
func TestAcquire(t *testing.T) {
	s := NewService(Options{Concurrency: 2, MemoryBytes: 100 << 20}, discardLog)
	l1, err := s.Acquire(10 << 20)
	if err != nil {
		t.Fatal(err)
	}
	l2, err := s.Acquire(10 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Acquire(1); !errors.Is(err, ErrBusy) {
		t.Fatalf("名额满了：%v", err)
	}
	l2.Release()
	l2.Release()
	if _, err := s.Acquire(91 << 20); !errors.Is(err, ErrBusy) {
		t.Fatalf("预算不够：%v", err)
	}
	l3, err := s.Acquire(90 << 20)
	if err != nil {
		t.Fatalf("还回去之后：%v", err)
	}
	var tl *TooLargeError
	if _, err := s.Acquire(101 << 20); !errors.As(err, &tl) || tl.Limit != 100<<20 {
		t.Fatalf("超过整个预算：%v", err)
	}
	// l1 10 MB、l3 90 MB：预算满了。l3 缩到 5 MB 后内存够了，但名额还是满的；l1 还掉以后才能占。
	l3.Shrink(5 << 20)
	l3.Shrink(50 << 20) // 不会变多
	if _, err := s.Acquire(80 << 20); !errors.Is(err, ErrBusy) {
		t.Fatalf("名额还占着：%v", err)
	}
	l1.Release()
	l4, err := s.Acquire(95 << 20)
	if err != nil {
		t.Fatalf("Shrink 还掉的内存：%v", err)
	}
	l3.Release()
	l3.Shrink(0)
	l4.Release()
	l5, err := s.Acquire(100 << 20)
	if err != nil {
		t.Fatal(err)
	}
	l5.Release()
}

// AcquireWait（后台任务用）：名额满了时等着、不是 ErrBusy，名额还回来就占到；等的时候 ctx 结束返回 ctx 的错误，什么也不占。
func TestAcquireWait(t *testing.T) {
	s := NewService(Options{Concurrency: 1, MemoryBytes: 100 << 20}, discardLog)
	held, err := s.Acquire(0)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() {
		l, err := s.AcquireWait(context.Background(), 10<<20)
		if err == nil {
			l.Release()
		}
		got <- err
	}()
	held.Release()
	if err := <-got; err != nil {
		t.Fatalf("名额还回来以后：%v", err)
	}
	held, _ = s.Acquire(0)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _, err := s.AcquireWait(ctx, 0); got <- err }()
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx 结束：%v", err)
	}
	held.Release()
	if l, err := s.Acquire(100 << 20); err != nil {
		t.Fatalf("取消的那次不该占着：%v", err)
	} else {
		l.Release()
	}
}

// 没配推理库目录：三项（印章、照片、修图模型）都不可用、写明原因；引擎照常能用，版面检测器问了的都报不可用。
func TestCapabilitiesNoRuntime(t *testing.T) {
	s := NewService(Options{}, discardLog)
	s.Start()
	caps := s.Capabilities(context.Background())
	if len(caps) != 3 || caps[0].Name != capSeals || caps[1].Name != capPhotos || caps[2].Name != capEditModels {
		t.Fatalf("%+v", caps)
	}
	for _, c := range caps {
		if c.Available || c.Reason != reasonNoRuntimeDir {
			t.Errorf("%+v", c)
		}
	}
	if o := s.ocrCapability(context.Background()); o.Available || o.Reason != reasonNoRuntimeDir {
		t.Errorf("识别：%+v", o)
	}
	if s.env == nil {
		t.Fatal("没有 Env")
	}
	img := &raster.Raster{W: 2, H: 2, Ch: 3, Pix: make([]byte, 12)}
	if f := (layoutDetector{s}).DetectLayout(img, raster.LayoutWant{Seals: true, Photos: true}); f.Seals.OK || f.Photos.OK ||
		f.Seals.Reason != reasonNoRuntimeDir || f.Photos.Reason != reasonNoRuntimeDir {
		t.Fatalf("版面检测：%+v", f)
	}
	if f := (layoutDetector{s}).DetectLayout(img, raster.LayoutWant{Photos: true}); f.Seals.Reason != "" || f.Photos.Reason == "" {
		t.Fatalf("只问照片：%+v", f)
	}
}

// 有推理库、没有版面模型、识别模型文件：修图模型能用，印章检测、识别不可用（原因不带路径）。没加载完时报"还在加载"。
func TestCapabilitiesNoLayoutModel(t *testing.T) {
	dir := t.TempDir()
	s := NewService(Options{RuntimeDir: filepath.Join(dir, "runtime"), LayoutModel: filepath.Join(dir, "none.onnx"),
		OCR: OCROptions{DetModel: filepath.Join(dir, "det.onnx"), RecModel: filepath.Join(dir, "rec.onnx")}}, discardLog)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if caps := s.Capabilities(ctx); caps[0].Available || caps[0].Reason != reasonLoading {
		t.Fatalf("没开始加载：%+v", caps)
	}
	s.Start()
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Minute)
	defer cancel2()
	caps := s.Capabilities(ctx2)
	if caps[2].Name != capEditModels || !caps[2].Available {
		if strings.Contains(caps[2].Reason, "没有这个系统") {
			t.Skip(caps[2].Reason)
		}
		t.Fatalf("修图模型：%+v", caps[2])
	}
	for _, c := range caps[:2] {
		if c.Available || c.Reason != reasonLayoutMissing || c.Model != layout.ModelName {
			t.Fatalf("印章、照片检测：%+v", c)
		}
	}
	if o := s.ocrCapability(ctx2); o.Available || o.Reason != reasonOCRMissing {
		t.Fatalf("识别：%+v", o)
	}
}

// 处理的时限（Options.ProcessTimeout）：到了是 ErrTimeout（接口回 503 busy），名额和预算还回去；客户端断开（ctx 取消）不是超时。
// 能做完的照常交给 deliver，deliver 返回之前名额一直占着。
func TestProcessTimeout(t *testing.T) {
	path := tempImage(t, pngBytes(t, image.NewGray(image.Rect(0, 0, 300, 400)), 0))
	ops := []imageops.Op{}
	s := NewService(Options{Concurrency: 1, ProcessTimeout: time.Nanosecond}, discardLog)
	s.Start()
	if err := s.Process(context.Background(), path, imageedit.Settings{}, ops, ProcessOptions{}, func(*imageops.Processed) error { return nil }); !errors.Is(err, ErrTimeout) {
		t.Fatalf("超时：%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ee *imageedit.Error
	if err := s.Process(ctx, path, imageedit.Settings{}, ops, ProcessOptions{}, func(*imageops.Processed) error { return nil }); errors.Is(err, ErrTimeout) ||
		!errors.As(err, &ee) || ee.Code != imageedit.CodeCanceled {
		t.Fatalf("客户端断开：%v", err)
	}
	s = NewService(Options{Concurrency: 1}, discardLog)
	s.Start()
	err := s.Process(context.Background(), path, imageedit.Settings{}, ops, ProcessOptions{}, func(p *imageops.Processed) error {
		if _, err := s.Acquire(0); !errors.Is(err, ErrBusy) {
			t.Errorf("deliver 时名额应当还占着：%v", err)
		}
		if p.Width != 300 || p.Height != 400 || len(p.Data) == 0 {
			t.Errorf("结果：%d×%d", p.Width, p.Height)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.Acquire(0)
	if err != nil {
		t.Fatalf("做完之后名额应当还回来：%v", err)
	}
	l.Release()
}

// blockLayout 是等着放行的假版面检测器：每次被调先报一声（started），等 release 关了再回答（没有章、没有照片）。
type blockLayout struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockLayout) DetectLayout(_ *raster.Raster, want raster.LayoutWant) raster.LayoutFound {
	b.calls.Add(1)
	b.started <- struct{}{}
	<-b.release
	return raster.LayoutFound{Seals: raster.FoundSet{OK: want.Seals}, Photos: raster.FoundSet{OK: want.Photos}}
}

// 处理接口要版面检测时：先在缩小图上把检测做完，排队等版面模型时只占着缩小图那么多的预约（另一张整张的图照样排得上）；
// 等完再把预约加到整张要的，生成照常；整张要的现在排不上时 503 busy。不要版面检测的照旧一开始就按整张占。
func TestProcessLayoutWaitsSmall(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 6000, 4000))
	for i := range img.Pix {
		img.Pix[i] = 220
	}
	path := tempImage(t, pngBytes(t, img, 0))
	whiten := []imageops.Op{{Type: imageops.TypeWhiten, Level: "medium"}}
	fake := &blockLayout{started: make(chan struct{}, 1), release: make(chan struct{})}
	probe := NewService(Options{}, discardLog)
	job, err := imageops.NewJob(probe.env, path, imageedit.Settings{}, whiten)
	if err != nil || !job.NeedsLayout() {
		t.Fatalf("%v", err)
	}
	need := job.Memory()
	// 预算是整张要的再加 200 MB：缩小图（2400×1600 灰度）加检测的临时数据约 116 MB，放得下第二张整张的图要的就说明第一张没占着整张的。
	s := NewService(Options{Layout: fake, Concurrency: 3, MemoryBytes: need + 200<<20}, discardLog)
	s.Start()
	done := make(chan error, 1)
	go func() {
		done <- s.Process(context.Background(), path, imageedit.Settings{}, whiten, ProcessOptions{}, func(*imageops.Processed) error { return nil })
	}()
	<-fake.started
	other, err := s.Acquire(need)
	if err != nil {
		t.Fatalf("等版面模型时应当只占着缩小图那么多：%v", err)
	}
	// 这时放行：整张要的排不上（另一张占着），503 busy。
	close(fake.release)
	if err := <-done; !errors.Is(err, ErrBusy) {
		t.Fatalf("整张的预约排不上：%v", err)
	}
	other.Release()
	// 再来一次：排得上，照常生成；检测只在缩小图上问一次。
	fake.calls.Store(0)
	go func() {
		done <- s.Process(context.Background(), path, imageedit.Settings{}, whiten, ProcessOptions{}, func(p *imageops.Processed) error {
			if p.Width != 6000 || p.Height != 4000 || p.Settings.Photos == nil {
				t.Errorf("结果：%d×%d %+v", p.Width, p.Height, p.Settings)
			}
			return nil
		})
	}()
	<-fake.started
	if err := <-done; err != nil || fake.calls.Load() != 1 {
		t.Fatalf("生成：%v，问了 %d 次", err, fake.calls.Load())
	}
	l, err := s.Acquire(need + 200<<20)
	if err != nil {
		t.Fatalf("做完之后预约都还回来：%v", err)
	}
	l.Release()
}

// fakeRecognizer 记同时在认几页。
type fakeRecognizer struct {
	mu        sync.Mutex
	now, peak int
	release   chan struct{}
	entered   chan struct{}
}

func (f *fakeRecognizer) Version() string { return "fake/1" }

func (f *fakeRecognizer) RecognizeFile(ctx context.Context, path string) (*ocr.Result, error) {
	f.mu.Lock()
	f.now++
	f.peak = max(f.peak, f.now)
	f.mu.Unlock()
	f.entered <- struct{}{}
	<-f.release
	f.mu.Lock()
	f.now--
	f.mu.Unlock()
	return &ocr.Result{Engine: "fake/1", Width: 1, Height: 1}, nil
}

// 识别：能力查询报能用和版本；同时只认 OCR.Concurrency 页，排队的可以取消。没开始加载时报还在加载（可以重试）。
func TestRecognizeConcurrency(t *testing.T) {
	fake := &fakeRecognizer{release: make(chan struct{}), entered: make(chan struct{}, 2)}
	s := NewService(Options{Recognizer: fake, OCR: OCROptions{Concurrency: 1}}, discardLog)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ue *OCRUnavailableError
	if _, err := s.OCRVersion(ctx); !errors.As(err, &ue) || !ue.Loading {
		t.Fatalf("没开始加载：%v", err)
	}
	s.Start()
	if o := s.ocrCapability(context.Background()); !o.Available || o.Version != "fake/1" || s.OCRConcurrency() != 1 {
		t.Fatalf("能力：%+v", o)
	}
	done := make(chan error, 2)
	recognize := func() { _, err := s.Recognize(context.Background(), "x"); done <- err }
	go recognize()
	<-fake.entered // 第一页占着唯一的名额
	waitCtx, cancelWait := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelWait()
	if _, err := s.Recognize(waitCtx, "y"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("排队的取消：%v", err)
	}
	go recognize()
	close(fake.release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if fake.peak != 1 {
		t.Fatalf("同时认了 %d 页", fake.peak)
	}
}

// 降级时识别版本带后缀、识别一页占识别的预算：没有版面模型（不去章）时是 "+noseal"，模型装好后版本变了、这些页会重认。要真的识别模型
// （OCR_MODELS_DIR 指向放模型的目录，没设时跳过）。
func TestOCRVersionSuffix(t *testing.T) {
	dir := os.Getenv("OCR_MODELS_DIR")
	if dir == "" {
		t.Skip("没设 OCR_MODELS_DIR（识别模型不在仓库里）")
	}
	s := NewService(Options{RuntimeDir: filepath.Join(t.TempDir(), "runtime"), OCR: OCROptions{
		DetModel: filepath.Join(dir, "PP-OCRv6_medium_det.onnx"), RecModel: filepath.Join(dir, "PP-OCRv6_medium_rec.onnx")}}, discardLog)
	s.Start()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	v, err := s.OCRVersion(ctx)
	if err != nil {
		if strings.Contains(err.Error(), "没有这个系统") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if v != "pp-ocrv6-medium/1"+suffixNoSeal {
		t.Fatalf("版本 %q", v)
	}
	// 识别一页：按估算在识别的预算里占，认完还回去。
	res, err := s.Recognize(ctx, filepath.Join("..", "..", "testdata", "samples", "scans", "scan-stamp.jpg"))
	if err != nil || len(res.Lines) < 10 {
		t.Fatalf("识别：%v", err)
	}
	if !s.ocrBudget.TryAcquire(s.ocrBudget.Limit()) {
		t.Fatal("识别完预算没还回去")
	}
}
