package shell

// 修图的桥命令（imageedit_*、imageops_*；约定见 client/BRIDGE.md 的"修图""图像处理的操作""批量处理""版本对比"）：参数解出来
// 交给修图服务（internal/editsvc），结果原样交回。系统对话框（选本机图片、选输出文件夹）在这里调，服务只拿路径。

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"doclite/client/internal/bridge"
	"doclite/client/internal/editsvc"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
)

// observeSession 把会话代理看到的登录、退出交给修图服务：退出登录、换了用户（登录成功而用户和上次的不一样）时清掉本机图片、
// 输出文件夹，丢掉不存盘的批（换服务器地址在 applyServer 里）。
func observeSession(svc *editsvc.Service, req *proxy.Request, status int, body []byte) {
	if req.Method != http.MethodPost || (req.Path != serverapi.LogoutPath && req.Path != serverapi.LoginPath) {
		return
	}
	switch {
	case req.Path == serverapi.LogoutPath:
		svc.LoggedOut()
	case status >= 200 && status < 300:
		var me struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(body, &me)
		svc.LoggedIn(me.ID)
	}
}

// editCommands 是修图的桥命令。
type editCommands struct {
	svc *editsvc.Service
	log *slog.Logger
	// pickLocal、pickOutputDir 是系统对话框（选本机图片或一个文件夹、选输出文件夹）；取消时返回空。
	pickLocal     func(mode string) ([]string, error)
	pickOutputDir func() (string, error)
}

func (ec *editCommands) register(c commands) {
	handle(c, "imageedit_preview", ec.preview)
	handle(c, "imageedit_batch_status", ec.batchStatus)
	handle(c, "imageedit_batch_pause", ec.batchPause)
	handle(c, "imageedit_batch_resume", ec.batchResume)
	handle(c, "imageedit_batch_undo", ec.batchUndo)
	handle(c, "imageops_pick_local", ec.pickLocalImages)
	handle(c, "imageops_take_drop", ec.takeDrop)
	handle(c, "imageops_local_clear", ec.clearLocal)
	handle(c, "imageops_preview", ec.opsPreview)
	handle(c, "imageops_save", ec.opsSave)
	handle(c, "imageops_models", ec.models)
	handle(c, "imageops_seals", ec.seals)
	handle(c, "imageops_history", ec.history)
	handle(c, "imageops_compare", ec.compare)
	handle(c, "imageops_diff", ec.diff)
	handle(c, "imageops_pick_output_dir", ec.pickOutputDirectory)
	handle(c, "imageops_batch_start", ec.batchStart)
}

func (ec *editCommands) preview(ctx context.Context, a editsvc.PreviewRequest) (any, error) {
	return ec.svc.Preview(ctx, a)
}

// batchStatusArgs 是 imageedit_batch_status 的参数：pages 时带每一页；inplaceOnly 时只找去向是原位置的最近一批。
type batchStatusArgs struct {
	ProjectID   bridge.ID `json:"projectId"`
	Pages       bool      `json:"pages"`
	InplaceOnly bool      `json:"inplaceOnly"`
}

func (ec *editCommands) batchStatus(_ context.Context, a batchStatusArgs) (any, error) {
	ex, err := ec.svc.Batches()
	if err != nil {
		return nil, err
	}
	st, err := ex.Status(a.ProjectID, a.Pages, a.InplaceOnly)
	if err != nil || st == nil {
		return nil, err // 没有为 null
	}
	return st, nil
}

// batchArgs 是暂停、继续、撤销一批的参数。
type batchArgs struct {
	BatchID string `json:"batchId"`
	// RetryFailed（imageedit_batch_resume）：失败的页也重做。
	RetryFailed bool `json:"retryFailed"`
}

func (ec *editCommands) batchPause(_ context.Context, a batchArgs) (any, error) {
	ex, err := ec.svc.Batches()
	if err != nil {
		return nil, err
	}
	return ex.Pause(a.BatchID)
}

func (ec *editCommands) batchResume(_ context.Context, a batchArgs) (any, error) {
	ex, err := ec.svc.Batches()
	if err != nil {
		return nil, err
	}
	return ex.Resume(a.BatchID, a.RetryFailed)
}

func (ec *editCommands) batchUndo(_ context.Context, a batchArgs) (any, error) {
	ex, err := ec.svc.Batches()
	if err != nil {
		return nil, err
	}
	return ex.Undo(a.BatchID)
}

// pickModeArgs 是选文件的参数：files（可多选）或 folder（一个文件夹）。
type pickModeArgs struct {
	Mode string `json:"mode"`
}

func (ec *editCommands) pickLocalImages(_ context.Context, a pickModeArgs) (any, error) {
	if a.Mode != "files" && a.Mode != "folder" {
		return nil, bridge.InvalidRequest("mode 只能是 files 或 folder")
	}
	paths, err := ec.pickLocal(a.Mode)
	if err != nil {
		return nil, bridge.InternalDetail("打不开系统对话框", err)
	}
	if len(paths) == 0 {
		return editsvc.CancelledPick(), nil
	}
	res, err := ec.svc.PickLocal(paths, a.Mode == "folder")
	if err != nil {
		return nil, err
	}
	ec.log.Info("图像处理：选了本机图片", "mode", a.Mode, "items", len(res.Items), "skipped", len(res.Skipped))
	return res, nil
}

func (ec *editCommands) takeDrop(context.Context, noArgs) (any, error) { return ec.svc.TakeDrop(), nil }

func (ec *editCommands) clearLocal(context.Context, noArgs) (any, error) {
	ec.svc.ClearLocal()
	return nil, nil
}

func (ec *editCommands) opsPreview(ctx context.Context, a editsvc.OpsPreviewRequest) (any, error) {
	return ec.svc.OpsPreview(ctx, a)
}

// opsSave 不跟页面的调用一起取消（同重扫件）：服务端生成、存好，页面重载了也不丢。
func (ec *editCommands) opsSave(_ context.Context, a editsvc.OpsSaveRequest) (any, error) {
	return ec.svc.OpsSave(a)
}

func (ec *editCommands) models(ctx context.Context, _ noArgs) (any, error) {
	return ec.svc.Models(ctx), nil
}

func (ec *editCommands) seals(ctx context.Context, _ noArgs) (any, error) {
	return ec.svc.Seals(ctx), nil
}

// fileArgs 是只带一个文件 id 的参数。
type fileArgs struct {
	FileID bridge.ID `json:"fileId"`
}

func (ec *editCommands) history(ctx context.Context, a fileArgs) (any, error) {
	return ec.svc.History(ctx, a.FileID)
}

func (ec *editCommands) compare(ctx context.Context, a editsvc.VersionPair) (any, error) {
	return ec.svc.Compare(ctx, a)
}

func (ec *editCommands) diff(ctx context.Context, a editsvc.VersionPair) (any, error) {
	return ec.svc.Diff(ctx, a)
}

// outputDirPick 是 imageops_pick_output_dir 的结果：取消时 dir_token、path 为 null。
type outputDirPick struct {
	Cancelled bool    `json:"cancelled"`
	DirToken  *string `json:"dir_token"`
	Path      *string `json:"path"`
}

func (ec *editCommands) pickOutputDirectory(context.Context, noArgs) (any, error) {
	dir, err := ec.pickOutputDir()
	if err != nil {
		return nil, bridge.InternalDetail("打不开系统对话框", err)
	}
	if dir == "" {
		return outputDirPick{Cancelled: true}, nil
	}
	token := ec.svc.AddOutputDir(dir)
	return outputDirPick{DirToken: &token, Path: &dir}, nil
}

func (ec *editCommands) batchStart(_ context.Context, a editsvc.BatchStartRequest) (any, error) {
	return ec.svc.StartBatch(a)
}

// pickLocalDialog 是图像处理选本机图片的系统对话框（pickImagesOrFolder）。
func (s *Shell) pickLocalDialog(mode string) ([]string, error) {
	return s.pickImagesOrFolder(mode, "选择要处理的图片", "选择放图片的文件夹")
}

// pickOutputDirDialog 用系统对话框选输出文件夹（可以新建）。取消时返回空。
func (s *Shell) pickOutputDirDialog() (string, error) {
	return s.openDialog().SetTitle("选择保存处理结果的文件夹").CanChooseDirectories(true).CanChooseFiles(false).
		CanCreateDirectories(true).ShowHiddenFiles(false).ResolvesAliases(true).PromptForSingleSelection()
}
