package editenv

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/imagehdr"
	"doclite/imaging/membudget"
	"doclite/imaging/raster"
)

// 引擎中性的说明换成客户端一直用的话：超过内存预算的 too_large（带宽高、要的和上限）、没有模型的 model_unavailable；
// 别的原样。
func TestMessage(t *testing.T) {
	env := NewEnv(membudget.New(32<<20), nil, nil)
	_, err := env.Generate(context.Background(), "../../testdata/samples/jpeg-rgb.jpg", imageedit.Settings{},
		imageedit.GenerateOptions{})
	var ie *imageedit.Error
	if !errors.As(err, &ie) || ie.Code != imageedit.CodeTooLarge || ie.Need <= 32<<20 || ie.Limit != 32<<20 {
		t.Fatalf("预算 32 MB 时应 too_large：%v", err)
	}
	want := fmt.Sprintf("这张图太大（2480×3508），在本机处理约要 %d MB 内存，超过客户端的上限 32 MB，不能在本机修", ie.Need>>20)
	if got := Message(ie); got != want {
		t.Errorf("too_large：%q，应为 %q", got, want)
	}

	level := "medium"
	page := &raster.Raster{W: 64, H: 64, Ch: 1, Pix: make([]byte, 64*64)}
	_, _, err = env.Render(page, imageedit.Settings{TextEnhance: &level},
		imagehdr.Info{Width: 64, Height: 64, ColorMode: imagehdr.ColorGray}, false)
	if !errors.As(err, &ie) || ie.Code != imageedit.CodeModelUnavailable {
		t.Fatalf("没有模型时文字增强应 model_unavailable：%v", err)
	}
	if got := Message(ie); got != "这台电脑上没有文字检测模型，不能做文字增强" {
		t.Errorf("model_unavailable：%q", got)
	}
	other := &imageedit.Error{Code: imageedit.CodeInvalidSettings, Msg: "参数不对"}
	if got := Message(other); got != "参数不对" {
		t.Errorf("别的错误应原样：%q", got)
	}
	if ok, reason := Available(nil); ok || reason != "这个客户端没有装修图用的模型" {
		t.Errorf("没装模型：%v %q", ok, reason)
	}
}

// 内存预算是电脑内存的四分之一，至少 1.5 GiB（M21）；macOS、Windows 上读得出内存（别的系统按读不出来）。
func TestMemoryLimit(t *testing.T) {
	for ram, want := range map[uint64]int64{0: 3 << 29, 4 << 30: 3 << 29, 8 << 30: 2 << 30, 16 << 30: 4 << 30, 1 << 63: 1 << 60} {
		if got := memoryLimit(ram); got != want {
			t.Errorf("内存 %d：预算 %d，应为 %d", ram, got, want)
		}
	}
	if ram := totalRAM(); ram == 0 && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") {
		t.Error("读不出这台电脑的内存")
	}
	t.Logf("内存 %d MB，预算 %d MB", totalRAM()>>20, MemoryLimit()>>20)
}
