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
	if p := wait(t, e).Pages[0]; p.State != PageFailed || p.Error == nil || p.Error.Code != "busy" {
		t.Fatalf("服务端出错（万一还回 503 busy）应当失败、可以重试：%+v", p)
	}
}

// 写到本机的批换了服务器地址时暂停（server_changed），继续时换到现在的服务器接着做（服务器上不留东西）；没配置服务器不能开始。
func TestBatchLocalResumesOnNewServer(t *testing.T) {
	t.Parallel()
	f := newFakeServer(t)
	e := newExecutor(t, f, t.TempDir(), nil)
	defer e.Shutdown()
	src, out := t.TempDir(), t.TempDir()
	path := filepath.Join(src, "l.jpg")
	if err := os.WriteFile(path, page(0, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	start := StartRequest{Label: "本机", Sources: []Source{{LocalID: "l1", Name: "l.jpg", LocalPath: path}},
		Ops: opList(t, `[{"type":"rotate","by":90}]`), Dest: DestInput{Type: DestLocal, Path: out}}

	f.current.Store("")
	if _, err := e.Start(start); err == nil {
		t.Fatal("没配置服务器时不能开始")
	}
	f.current.Store("http://127.0.0.1:1") // 开始时的服务器；处理第一页时会话已经换到了别的服务器
	st, err := e.Start(start)
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e); got.State != StatePaused || *got.PausedReason != PauseServerChanged || got.Pages[0].State != PagePending {
		t.Fatalf("换了服务器应暂停：%s %+v", got.State, got.Pages[0])
	}
	f.current.Store(f.srv.URL)
	e.ServerChanged(f.server())
	if _, err := e.Resume(st.BatchID, false); err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e); got.State != StateFinished || got.Counts.Done != 1 || got.ServerURL != f.srv.URL {
		t.Fatalf("继续后应在新的服务器上做完：%s %+v %s", got.State, got.Counts, got.ServerURL)
	}
}
