package imaging

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/layout"
)

// 不等待地占名额和内存：名额满了、预算不够是 ErrBusy，超过整个预算是 TooLargeError；还回去之后又能占；Release 只算一次；
// Shrink 先还内存、名额留着（M19-4：检测排队等版面模型时不占着大图的预约）。
func TestAcquire(t *testing.T) {
	s := NewService(Options{Concurrency: 2, MemoryBytes: 100 << 20}, nil)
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

// 没配推理库目录：三项（印章、照片、修图模型）都不可用、写明原因；引擎照常能用，版面检测器问了的都报不可用。
func TestCapabilitiesNoRuntime(t *testing.T) {
	s := NewService(Options{}, nil)
	s.Start()
	caps := s.Capabilities(context.Background())
	if len(caps) != 3 || caps[0].Name != CapSeals || caps[1].Name != CapPhotos || caps[2].Name != CapEditModels {
		t.Fatalf("%+v", caps)
	}
	for _, c := range caps {
		if c.Available || c.Reason != ReasonNoRuntimeDir {
			t.Errorf("%+v", c)
		}
	}
	if s.Env() == nil {
		t.Fatal("没有 Env")
	}
	img := &imageedit.Raster{W: 2, H: 2, Ch: 3, Pix: make([]byte, 12)}
	if f := (layoutDetector{s}).DetectLayout(img, imageedit.LayoutWant{Seals: true, Photos: true}); f.Seals.OK || f.Photos.OK ||
		f.Seals.Reason != ReasonNoRuntimeDir || f.Photos.Reason != ReasonNoRuntimeDir {
		t.Fatalf("版面检测：%+v", f)
	}
	if f := (layoutDetector{s}).DetectLayout(img, imageedit.LayoutWant{Photos: true}); f.Seals.Reason != "" || f.Photos.Reason == "" {
		t.Fatalf("只问照片：%+v", f)
	}
}

// 有推理库、没有版面模型文件：修图模型能用，印章检测不可用（原因不带路径）。没加载完时报"还在加载"。
func TestCapabilitiesNoLayoutModel(t *testing.T) {
	dir := t.TempDir()
	s := NewService(Options{RuntimeDir: filepath.Join(dir, "runtime"), LayoutModel: filepath.Join(dir, "none.onnx")}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if caps := s.Capabilities(ctx); caps[0].Available || caps[0].Reason != ReasonLoading {
		t.Fatalf("没开始加载：%+v", caps)
	}
	s.Start()
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Minute)
	defer cancel2()
	caps := s.Capabilities(ctx2)
	if caps[2].Name != CapEditModels || !caps[2].Available {
		if strings.Contains(caps[2].Reason, "没有这个系统") {
			t.Skip(caps[2].Reason)
		}
		t.Fatalf("修图模型：%+v", caps[2])
	}
	for _, c := range caps[:2] {
		if c.Available || c.Reason != layout.ReasonMissing || c.Model != layout.ModelName {
			t.Fatalf("印章、照片检测：%+v", c)
		}
	}
}

// countLayout 是假的版面检测器（Options.Layout）：数被调了几次、记下问了什么，印章、照片各给一个框。
type countLayout struct {
	calls []imageedit.LayoutWant
}

func (c *countLayout) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	c.calls = append(c.calls, want)
	box := []imageedit.FoundBox{{X: 1, Y: 1, W: float64(img.W) / 2, H: float64(img.H) / 2, Score: 0.8}}
	var out imageedit.LayoutFound
	if want.Seals {
		out.Seals = imageedit.FoundSet{OK: true, Boxes: box}
	}
	if want.Photos {
		out.Photos = imageedit.FoundSet{OK: true, Boxes: box}
	}
	return out
}

// 检测（M21-3）：what 里印章、照片都有时版面检测器只调一次（两样一起问），只问一样时只给那一样；能力里照片和印章一样能用。
func TestDetectOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 300, 400))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	fake := &countLayout{}
	s := NewService(Options{Layout: fake}, nil)
	s.Start()
	for _, c := range s.Capabilities(context.Background()) {
		if c.Name != CapEditModels && (!c.Available || c.Reason != "") {
			t.Errorf("装了检测器：%+v", c)
		}
	}
	d, err := s.Detect(context.Background(), path, []string{CapPhotos, CapSeals})
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != 1 || fake.calls[0] != (imageedit.LayoutWant{Seals: true, Photos: true}) || d.Seals == nil || d.Photos == nil ||
		len(d.Seals.Items) != 1 || len(d.Photos.Items) != 1 || d.Photos.Items[0].W != 150 {
		t.Fatalf("两样一起：%v %+v", fake.calls, d)
	}
	if d, err = s.Detect(context.Background(), path, []string{CapPhotos}); err != nil || d.Seals != nil || d.Photos == nil ||
		len(fake.calls) != 2 || fake.calls[1] != (imageedit.LayoutWant{Photos: true}) {
		t.Fatalf("只问照片：%v %+v %v", err, d, fake.calls)
	}
}

// 处理的时限（Options.ProcessTimeout）：到了是 ErrTimeout（接口回 503 busy），名额和预算还回去；客户端断开（ctx 取消）不是超时。
// 能做完的照常交给 deliver，deliver 返回之前名额一直占着。
func TestProcessTimeout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, 300, 400))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ops := []imageops.Op{}
	s := NewService(Options{Concurrency: 1, ProcessTimeout: time.Nanosecond}, nil)
	s.Start()
	if err := s.Process(context.Background(), path, imageedit.Settings{}, ops, func(*imageops.Processed) error { return nil }); !errors.Is(err, ErrTimeout) {
		t.Fatalf("超时：%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var ee *imageedit.Error
	if err := s.Process(ctx, path, imageedit.Settings{}, ops, func(*imageops.Processed) error { return nil }); errors.Is(err, ErrTimeout) ||
		!errors.As(err, &ee) || ee.Code != imageedit.CodeCanceled {
		t.Fatalf("客户端断开：%v", err)
	}
	s = NewService(Options{Concurrency: 1}, nil)
	s.Start()
	err = s.Process(context.Background(), path, imageedit.Settings{}, ops, func(p *imageops.Processed) error {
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
