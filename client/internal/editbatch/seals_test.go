package editbatch

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"doclite/client/internal/detectcache"
	"doclite/client/internal/editenv"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// unavailableSeals 是测不了的版面检测器（像服务器正忙）：记下被问了几次。
type unavailableSeals struct{ calls atomic.Int32 }

func (u *unavailableSeals) DetectLayout(*raster.Raster, raster.LayoutWant) raster.LayoutFound {
	u.calls.Add(1)
	down := raster.FoundSet{Reason: "服务器正忙，这次没找印章（稍后再试）"}
	return raster.LayoutFound{Seals: down, Photos: down}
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

// withLayout 让执行器用版面检测器 layout、经一个检测缓存（同壳）。
func withLayout(layout imageedit.LayoutDetector) func(*Config) {
	return func(c *Config) {
		c.Env = editenv.NewEnvWithLayout(membudget.New(editenv.MemoryLimit()), nil, c.Log, layout)
		c.Detect = detectcache.New(8)
		c.Detect.SetLocal("本机图片不连服务器找印章", "本机图片不连服务器找照片")
	}
}

// 找不了印章：本机图片（M30-3 起只有本机图片在客户端合成；项目里的页在服务端）不问检测器（detectcache 直接给"本机图片不连服务器
// 找印章"），这一页照常处理，BatchPage.unavailable 记下操作和原因。
func TestBatchSealsUnavailable(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	dir := t.TempDir()
	seals := &unavailableSeals{}
	e := newExecutor(t, f, dir, nil, withLayout(seals))
	defer e.Shutdown()

	// 本机图片写到本机：不问检测器。
	src, out := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "l.jpg")
	if err := os.WriteFile(path, colorPage(3), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Start(StartRequest{Label: "本机", Sources: []Source{{LocalID: "l1", Name: "l.jpg", LocalPath: path}},
		Ops: opList(t, `[{"type":"seal","level":"medium"},{"type":"grayscale"}]`), Dest: DestInput{Type: DestLocal, Path: out}}); err != nil {
		t.Fatal(err)
	}
	if p := wait(t, e).Pages[0]; p.State != PageDone ||
		!slices.Equal(p.Unavailable, []OpNote{{Type: "seal", Reason: "本机图片不连服务器找印章"}}) {
		t.Fatalf("本机图片：%+v", p)
	}
	if n := seals.calls.Load(); n != 0 {
		t.Fatalf("本机图片不该问检测器：%d 次", n)
	}
}
