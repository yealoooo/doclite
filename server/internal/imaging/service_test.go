package imaging

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doclite/imaging/imageedit"
	"doclite/imaging/layout"
)

// 不等待地占名额和内存：名额满了、预算不够是 ErrBusy，超过整个预算是 TooLargeError；还回去之后又能占；release 只算一次。
func TestAcquire(t *testing.T) {
	s := NewService(Options{Concurrency: 2, MemoryBytes: 100 << 20}, nil)
	r1, err := s.Acquire(10 << 20)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.Acquire(10 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Acquire(1); !errors.Is(err, ErrBusy) {
		t.Fatalf("名额满了：%v", err)
	}
	r2()
	r2()
	if _, err := s.Acquire(91 << 20); !errors.Is(err, ErrBusy) {
		t.Fatalf("预算不够：%v", err)
	}
	r3, err := s.Acquire(90 << 20)
	if err != nil {
		t.Fatalf("还回去之后：%v", err)
	}
	var tl *TooLargeError
	if _, err := s.Acquire(101 << 20); !errors.As(err, &tl) || tl.Limit != 100<<20 {
		t.Fatalf("超过整个预算：%v", err)
	}
	r1()
	r3()
	r4, err := s.Acquire(100 << 20)
	if err != nil {
		t.Fatal(err)
	}
	r4()
}

// 没配推理库目录：两项都不可用、写明原因；引擎照常能用，印章检测器报不可用。
func TestCapabilitiesNoRuntime(t *testing.T) {
	s := NewService(Options{}, nil)
	s.Start()
	caps := s.Capabilities(context.Background())
	if len(caps) != 2 {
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
	if _, ok, reason := (sealDetector{s}).DetectSeals(&imageedit.Raster{W: 2, H: 2, Ch: 3, Pix: make([]byte, 12)}); ok ||
		reason != ReasonNoRuntimeDir {
		t.Fatalf("印章检测：%v %s", ok, reason)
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
	if caps[1].Name != CapEditModels || !caps[1].Available {
		if strings.Contains(caps[1].Reason, "没有这个系统") {
			t.Skip(caps[1].Reason)
		}
		t.Fatalf("修图模型：%+v", caps[1])
	}
	if caps[0].Name != CapSeals || caps[0].Available || caps[0].Reason != layout.ReasonMissing || caps[0].Model != layout.ModelName {
		t.Fatalf("印章检测：%+v", caps[0])
	}
}
