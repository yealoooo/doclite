package editsvc

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// 引擎中性的说明换成客户端的话：超过内存预算的 too_large（带宽高、要的和上限）；别的原样。
func TestEngineMessage(t *testing.T) {
	env := imageedit.NewEnv(imageedit.EnvConfig{Memory: membudget.New(32 << 20)})
	_, err := env.Generate(context.Background(), "../../testdata/samples/jpeg-rgb.jpg", imageedit.Settings{},
		imageedit.GenerateOptions{})
	var ie *imageedit.Error
	if !errors.As(err, &ie) || ie.Code != imageedit.CodeTooLarge || ie.Need <= 32<<20 || ie.Limit != 32<<20 {
		t.Fatalf("预算 32 MB 时应 too_large：%v", err)
	}
	want := fmt.Sprintf("这张图太大（2480×3508），在客户端比较约要 %d MB 内存，超过客户端的上限 32 MB", ie.Need>>20)
	if got := engineMessage(ie); got != want {
		t.Errorf("too_large：%q，应为 %q", got, want)
	}
	if got := engineMessage(&imageedit.Error{Code: imageedit.CodeInvalidSettings, Msg: "参数不对"}); got != "参数不对" {
		t.Errorf("别的错误应原样：%q", got)
	}
}
