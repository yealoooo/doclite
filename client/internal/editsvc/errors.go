package editsvc

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"doclite/client/internal/bridge"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/serverapi"
	"doclite/imaging/imageedit"
	"doclite/imaging/imageops"
	"doclite/imaging/versions"
)

// errSuperseded：有更新的预览请求，这一次的不要了。
var errSuperseded = errors.New("有更新的预览请求")

// errCanceled 是取消、超时（页面的调用取消了、引擎超时）。
var errCanceled = bridge.Invalid("canceled", "已取消或超时")

// editError 把预览、版本对比的错误换成给页面的错误（kind 加 code，见 BRIDGE.md）。
func editError(err error) error {
	var be *bridge.Error
	var ie *imageedit.Error
	var oe *imagecache.Error
	switch {
	case errors.As(err, &be):
		return be
	case errors.Is(err, errSuperseded):
		return bridge.Invalid("superseded", "有更新的预览请求，这一次的不要了")
	case errors.As(err, &ie):
		switch ie.Code {
		case "io":
			return bridge.InternalDetail("修图时读写本机文件出错", err)
		case imageedit.CodeCanceled:
			return errCanceled
		}
		return bridge.Invalid(ie.Code, engineMessage(ie))
	case errors.As(err, &oe):
		switch {
		case oe.Code == "too_large":
			return bridge.Invalid(imageedit.CodeTooLarge, oe.Message)
		case oe.Status == http.StatusBadGateway || oe.Status == http.StatusServiceUnavailable:
			return bridge.New(bridge.KindNetwork, "download_failed", "原图取不到："+oe.Message)
		}
		return bridge.InternalDetail("取原图时本机读写出错", err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return errCanceled
	}
	return bridge.InternalDetail("修图出错", err)
}

// engineMessage 是引擎的错误给人看的话：超过内存预算的 too_large 用客户端的说法（客户端的上限），其余照引擎的。M31 起客户端只在
// 版本对比时解码整张图，修图都在服务端。
func engineMessage(e *imageedit.Error) string {
	if e.Code == imageedit.CodeTooLarge && e.Need > 0 {
		return fmt.Sprintf("这张图太大（%d×%d），在客户端比较约要 %d MB 内存，超过客户端的上限 %d MB",
			e.Width, e.Height, e.Need>>20, e.Limit>>20)
	}
	return e.Msg
}

// opsError 把合成的错误换成给页面的（invalid_ops），其余同 editError。
func opsError(err error) error {
	var oe *imageops.Error
	if errors.As(err, &oe) {
		return bridge.Invalid(imageops.CodeInvalidOps, oe.Msg)
	}
	return editError(err)
}

// snapshotsError 把取 snapshots 的错误（单页预览、版本对比）换成给页面的错误：404 是 not_found，server 的其他拒绝带它的 code，
// 连不上是 network。
func snapshotsError(ctx context.Context, err error) error {
	var ae *serverapi.APIError
	var ne *serverapi.NetError
	switch {
	case ctx.Err() != nil:
		if errors.Is(context.Cause(ctx), errSuperseded) {
			return errSuperseded
		}
		return bridge.Invalid("canceled", "已取消")
	case serverapi.ServerChanged(err):
		return bridge.InvalidRequest("服务器地址换了")
	case errors.As(err, &ae) && ae.Status == 404:
		return bridge.Invalid("not_found", "这一页不存在或已删除")
	case errors.As(err, &ae):
		return bridge.Invalid(ae.Code, ae.Message)
	case errors.As(err, &ne):
		return bridge.Network(ne.Msg)
	}
	return bridge.InternalDetail("取这一页的版本出错", err)
}

// versionsError 把比参数的错误换成给页面的。
func versionsError(err error) error {
	var ie *imageedit.Error
	switch {
	case errors.Is(err, versions.ErrVersionNotFound):
		return bridge.Invalid("not_found", "left、right 要是这一页的版本")
	case errors.As(err, &ie):
		return bridge.Invalid(ie.Code, ie.Msg)
	}
	return bridge.InternalDetail("比版本出错", err)
}

// diffSourceError：取图的错误。取不到（存储连不上、地址过期、内容对不上）是 source_unavailable，太大是 too_large，其余同修图。
func diffSourceError(err error) error {
	var oe *imagecache.Error
	if errors.As(err, &oe) && (oe.Status == http.StatusBadGateway || oe.Status == http.StatusServiceUnavailable) {
		return bridge.Invalid("source_unavailable", "这一版的图取不到："+oe.Message)
	}
	return editError(err)
}

// batchUnavailable 是执行器建不了（记录目录用不了）时的错误。
func (s *Service) batchUnavailable() error {
	return bridge.InternalDetail("批量修图不可用", s.batchErr)
}
