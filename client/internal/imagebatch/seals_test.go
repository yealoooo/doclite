package imagebatch

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"doclite/client/internal/detectcache"
	"doclite/client/internal/editenv"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// unavailableSeals 是测不了的版面检测器（像服务器正忙）：记下被问了几次。
type unavailableSeals struct{ calls atomic.Int32 }

func (u *unavailableSeals) DetectLayout(*imageedit.Raster, imageedit.LayoutWant) imageedit.LayoutFound {
	u.calls.Add(1)
	down := imageedit.FoundSet{Reason: "服务器正忙，这次没找印章（稍后再试）"}
	return imageedit.LayoutFound{Seals: down, Photos: down}
}

// colorPage 是一张彩色的页（几行黑字、一个红圈），JPEG。
func colorPage(seed int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 600, 800))
	for i := range img.Pix {
		img.Pix[i] = 245
	}
	for y := 100 + seed; y < 600; y += 40 {
		for x := 80; x < 520; x++ {
			for yy := y; yy < y+12; yy++ {
				img.Set(x, yy, color.RGBA{30, 30, 30, 255})
			}
		}
	}
	for y := 600; y < 760; y++ {
		for x := 380; x < 540; x++ {
			if d := (x-460)*(x-460) + (y-680)*(y-680); d < 80*80 && d > 70*70 {
				img.Set(x, y, color.RGBA{200, 60, 60, 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// 找不了印章（M19-6）：这一页照常处理（印章增强那一步跳过、不写进参数），BatchPage.unavailable 记下操作和原因；只有印章增强、
// 别的没变时是"没有变化"跳过，同样记下。本机图片不问检测器（detectcache 直接给"本机图片不连服务器找印章"）。
func TestOpsSealsUnavailable(t *testing.T) {
	f := newFakeServer(t)
	a, b := fileID(1), fileID(2)
	f.add(a, colorPage(0))
	f.add(b, colorPage(5))
	dir := t.TempDir()
	e := newExecutor(t, f, dir, nil, nil)
	defer e.Shutdown()
	seals := &unavailableSeals{}
	log := slog.New(slog.DiscardHandler)
	e.cfg.Engine = editenv.NewEnvWithLayout(membudget.New(editenv.MemoryLimit()), nil, log, seals)
	e.cfg.Detect = detectcache.NewCache(8)
	e.cfg.Detect.SetLocal("本机图片不连服务器找印章", "本机图片不连服务器找照片")

	if _, err := e.StartOps(OpsStart{ProjectID: projectID, Label: "盒 001", Sources: []Source{{FileID: a}},
		Ops: opList(t, `[{"type":"seal","level":"medium"},{"type":"despeckle","level":"small"}]`), Dest: Dest{Type: DestInplace}}); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
	want := []OpNote{{Type: "seal", Reason: "服务器正忙，这次没找印章（稍后再试）"}}
	if p := pageOf(st, a); p.State != PageDone || !slices.Equal(p.Unavailable, want) || p.Settings.Seal != nil || p.Settings.Seals != nil ||
		p.Settings.Despeckle == nil {
		t.Fatalf("测不了的页照常做完：%+v %+v", p, p.Settings)
	}
	if _, err := e.StartOps(OpsStart{ProjectID: projectID, Label: "盒 001", Sources: []Source{{FileID: b}},
		Ops: opList(t, `[{"type":"seal","level":"large"}]`), Dest: Dest{Type: DestInplace}}); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if p := pageOf(st, b); p.State != PageSkipped || *p.Reason != ReasonUnchanged || !slices.Equal(p.Unavailable, want) {
		t.Fatalf("只有印章增强、测不了：%+v", p)
	}
	if n := seals.calls.Load(); n != 2 {
		t.Fatalf("测不了的不缓存，每页问一次：%d 次", n)
	}

	// 本机图片写到本机：不问检测器。
	src, out := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "l.jpg")
	if err := os.WriteFile(path, colorPage(3), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.StartOps(OpsStart{Label: "本机", Sources: []Source{{LocalID: "l1", Name: "l.jpg", LocalPath: path}},
		Ops: opList(t, `[{"type":"seal","level":"medium"},{"type":"grayscale"}]`), Dest: Dest{Type: DestLocal, Path: out}}); err != nil {
		t.Fatal(err)
	}
	for {
		st, err := e.Status("", true)
		if err != nil {
			t.Fatal(err)
		}
		e.mu.Lock()
		idle := e.run == nil
		e.mu.Unlock()
		if idle && st.State != StateRunning {
			p := st.Pages[0]
			if p.State != PageDone || !slices.Equal(p.Unavailable, []OpNote{{Type: "seal", Reason: "本机图片不连服务器找印章"}}) {
				t.Fatalf("本机图片：%+v", p)
			}
			break
		}
	}
	if n := seals.calls.Load(); n != 2 {
		t.Fatalf("本机图片不该问检测器：%d 次", n)
	}
}

// countLayout 是数调用次数的版面检测器：照片框是左上角一块，没有章。
type countLayout struct{ calls atomic.Int32 }

func (c *countLayout) DetectLayout(img *imageedit.Raster, want imageedit.LayoutWant) imageedit.LayoutFound {
	c.calls.Add(1)
	out := imageedit.LayoutFound{Seals: imageedit.FoundSet{OK: want.Seals}, Photos: imageedit.FoundSet{OK: want.Photos}}
	if want.Photos {
		out.Photos.Boxes = []imageedit.FoundBox{{X: 10, Y: 10, W: float64(img.W) / 4, H: float64(img.H) / 4, Score: 0.9}}
	}
	return out
}

// 批量的 BatchOps（imageedit_batch_*，走 Merge）也经过共用的缓存（M21-3 审查）：找照片按来源只问一次服务端，同一页再批量一次（或
// 批量预览之后再执行）直接用记着的结果，照片框一样。
func TestBatchOpsPhotosCached(t *testing.T) {
	f := newFakeServer(t)
	a := fileID(1)
	f.add(a, colorPage(0))
	e := newExecutor(t, f, t.TempDir(), nil, nil)
	defer e.Shutdown()
	lay := &countLayout{}
	e.cfg.Engine = editenv.NewEnvWithLayout(membudget.New(editenv.MemoryLimit()), nil, slog.New(slog.DiscardHandler), lay)
	e.cfg.Detect = detectcache.NewCache(8)
	if _, err := e.Start(projectID, "白化", []string{a}, json.RawMessage(`{"whiten":"medium"}`)); err != nil {
		t.Fatal(err)
	}
	st := wait(t, e)
	p := pageOf(st, a)
	if p.State != PageDone || len(p.Settings.Photos) != 1 || lay.calls.Load() != 1 {
		t.Fatalf("第一次：%+v %+v，问了 %d 次", p, p.Settings, lay.calls.Load())
	}
	first := p.Settings.Photos
	if _, err := e.Start(projectID, "白化 2", []string{a}, json.RawMessage(`{"whiten":"large"}`)); err != nil {
		t.Fatal(err)
	}
	st = wait(t, e)
	if p := pageOf(st, a); p.State != PageDone || !slices.Equal(p.Settings.Photos, first) || lay.calls.Load() != 1 {
		t.Fatalf("第二次应当用记着的：%+v %+v，问了 %d 次", p, p.Settings, lay.calls.Load())
	}
}
