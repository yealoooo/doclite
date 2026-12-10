package editbatch

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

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

// 本机图片在服务端处理（处理接口，图随请求传）：生成的图写进本机文件夹；服务端出错时这一页失败（用户自己重试）。
func TestBatchLocalOnServer(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	e := newExecutor(t, f, t.TempDir(), nil)
	defer e.Shutdown()

	src, out := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "l.jpg")
	if err := os.WriteFile(path, colorPage(3), 0o644); err != nil {
		t.Fatal(err)
	}
	start := func() {
		t.Helper()
		if _, err := e.Start(StartRequest{Label: "本机", Sources: []Source{{LocalID: "l1", Name: "l.jpg", LocalPath: path}},
			Ops: opList(t, `[{"type":"seal","level":"medium"},{"type":"grayscale"}]`), Dest: DestInput{Type: DestLocal, Path: out}}); err != nil {
			t.Fatal(err)
		}
	}
	start()
	p := wait(t, e).Pages[0]
	if p.State != PageDone || p.Output == nil || p.Output.Path == nil {
		t.Fatalf("本机图片：%+v", p)
	}
	if _, err := os.Stat(*p.Output.Path); err != nil || f.processed != 1 {
		t.Fatalf("写出的文件：%v，处理了 %d 次", err, f.processed)
	}

	f.mu.Lock()
	f.processFail = http.StatusServiceUnavailable
	f.mu.Unlock()
	start()
	if p := wait(t, e).Pages[0]; p.State != PageFailed {
		t.Fatalf("服务端出错应当失败：%+v", p)
	}
}
