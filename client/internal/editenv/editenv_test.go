package editenv

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// 引擎中性的说明换成客户端一直用的话：超过内存预算的 too_large（带宽高、要的和上限）；别的原样。
func TestMessage(t *testing.T) {
	env := NewEnv(membudget.New(32 << 20))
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

	other := &imageedit.Error{Code: imageedit.CodeInvalidSettings, Msg: "参数不对"}
	if got := Message(other); got != "参数不对" {
		t.Errorf("别的错误应原样：%q", got)
	}
}

// 内存预算是电脑内存的四分之一，至少 1.5 GiB；macOS、Windows 上读得出内存（别的系统按读不出来）。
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
