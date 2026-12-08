package shell

// 批量处理的状态、暂停、继续、撤销（requirements 5.12"图像处理页"；约定见 client/BRIDGE.md 的"批量处理"）：imageedit_batch_*，
// 执行器在 internal/imagebatch（记录在数据目录的 imageedit/batches），事件 imageedit:batch。开始一批是 imageops_batch_start
// （imageops.go）。

import (
	"context"
	"errors"
	"path/filepath"

	"doclite/client/internal/imagebatch"
	"doclite/client/internal/proxy"
	"doclite/client/internal/upload"
)

// batchesDir 是批次记录的目录。
func batchesDir(dataDir string) string { return filepath.Join(dataDir, "imageedit", "batches") }

func (s *Shell) registerImageBatchCommands() {
	e := s.edit
	e.batch, e.batchErr = imagebatch.New(imagebatch.Config{
		Dir: batchesDir(s.cfg.DataDir), Log: s.log, API: s.uploads.api, Images: s.images, Server: s.proxy.Server,
		Detect: s.ops.detect, Changed: s.ops.forgetCurrent, Engine: s.engine,
		Emit: func(ev imagebatch.Event) { s.emitEdit("imageedit:batch", ev) },
	})
	if e.batchErr != nil {
		s.log.Error("批量修图的记录目录用不了", "err", e.batchErr)
	}
	executor := func() (*imagebatch.Executor, error) {
		if e.batch == nil {
			return nil, proxy.InternalDetail("批量修图不可用", e.batchErr)
		}
		return e.batch, nil
	}

	handle(s, "imageedit_batch_status", func(_ context.Context, a struct {
		ProjectID string `json:"projectId"`
		Pages     bool   `json:"pages"`
		// InplaceOnly（M17-2）：只找去向是原位置的最近一批。
		InplaceOnly bool `json:"inplaceOnly"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		st, err := ex.StatusOf(a.ProjectID, a.Pages, a.InplaceOnly)
		if err != nil || st == nil {
			return nil, err // 没有为 null
		}
		return st, nil
	})

	handle(s, "imageedit_batch_pause", func(_ context.Context, a struct {
		BatchID string `json:"batchId"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Pause(a.BatchID)
	})

	handle(s, "imageedit_batch_resume", func(_ context.Context, a struct {
		BatchID     string `json:"batchId"`
		RetryFailed bool   `json:"retryFailed"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Resume(a.BatchID, a.RetryFailed)
	})

	handle(s, "imageedit_batch_undo", func(_ context.Context, a struct {
		BatchID string `json:"batchId"`
	}) (any, error) {
		ex, err := executor()
		if err != nil {
			return nil, err
		}
		return ex.Undo(a.BatchID)
	})
}

// stopImageBatch：壳退出时暂停正在跑的一批、写好记录。
func (s *Shell) stopImageBatch() {
	if s.edit != nil && s.edit.batch != nil {
		s.edit.batch.Shutdown()
	}
}

// snapshotsError 把取 snapshots 的错误（单页预览、版本对比）换成给页面的错误：404 是 not_found，server 的其他拒绝带它的 code，
// 连不上是 network。
func snapshotsError(ctx context.Context, err error) error {
	var ae *upload.APIError
	var ne *upload.NetError
	switch {
	case ctx.Err() != nil:
		if errors.Is(context.Cause(ctx), errSuperseded) {
			return errSuperseded
		}
		return editErr(proxy.KindInvalidRequest, "canceled", "已取消")
	case upload.ServerChanged(err):
		return proxy.InvalidRequest("服务器地址换了")
	case errors.As(err, &ae) && ae.Status == 404:
		return editErr(proxy.KindInvalidRequest, "not_found", "这一页不存在或已删除")
	case errors.As(err, &ae):
		return editErr(proxy.KindInvalidRequest, ae.Code, ae.Message)
	case errors.As(err, &ne):
		return proxy.Network(ne.Msg)
	}
	return proxy.InternalDetail("取这一页的版本出错", err)
}
