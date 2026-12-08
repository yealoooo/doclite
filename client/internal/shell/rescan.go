package shell

// 重扫件上传 `pick_and_rescan {fileId}`（requirements 第 6 节"重扫件上传"，web/src/lib/rescan.ts）：
// 系统对话框选一个文件 → 查文件尾 → 算 sha → 封面 → 上传到 POST /api/files/{fid}/rescan，同步返回结果；不进上传队列，
// 同时只做一个。期间发 `rescan:progress {file_id, phase, sent, size}`（上传中最多每 200 毫秒一次）。
// `--smoke` 时用环境变量 DOCLITE_SMOKE_RESCAN_PATH 的文件代替对话框（installSmoke），自检多一步 rescan。

import (
	"context"

	"github.com/google/uuid"

	"doclite/client/internal/bridge"
	"doclite/client/internal/upload"
)

// pickRescanDialog 用系统对话框选一张重扫件。取消时返回空。
func (s *Shell) pickRescanDialog() (string, error) {
	return s.openDialog().SetTitle("选择重扫件（一张）").CanChooseFiles(true).CanChooseDirectories(false).
		ShowHiddenFiles(false).ResolvesAliases(true).AddFilter("图片（JPEG、PNG、TIFF、BMP、GIF、WebP）", imageFilter).
		PromptForSingleSelection()
}

func (s *Shell) registerRescanCommands(c commands) {
	handle(c, "pick_and_rescan", s.pickAndRescan)
}

func (s *Shell) pickAndRescan(_ context.Context, a fileIDArgs) (any, error) {
	u := s.uploads
	server := s.proxy.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	if _, err := uuid.Parse(a.FileID); err != nil {
		return nil, bridge.InvalidRequest("文件 id 不对")
	}
	if !u.rescanBusy.CompareAndSwap(false, true) {
		return nil, bridge.InvalidRequest("正在上传另一张重扫件，请等它传完")
	}
	defer u.rescanBusy.Store(false)

	path, err := s.desk.pickRescan()
	if err != nil {
		return nil, bridge.InternalDetail("打不开系统对话框", err)
	}
	if path == "" {
		return upload.RescanOutcome{Cancelled: true}, nil
	}
	progress := func(phase string, sent, size int64) {
		s.emit("rescan:progress", map[string]any{"file_id": a.FileID, "phase": phase, "sent": sent, "size": size})
	}
	// 不跟页面的调用一起取消：请求发出去以后 server 照样会处理，页面重载了也让它传完。
	out, err := upload.Rescan(context.Background(), s.api, s.memory,
		upload.RescanRequest{Server: server, FileID: a.FileID, Path: path, Progress: progress})
	if err != nil {
		s.log.Info("重扫件没有上传", "file_id", a.FileID, "reason", err)
		return nil, shellError(err)
	}
	if out.Error != nil {
		s.log.Info("重扫件上传失败", "file_id", a.FileID, "status", out.Error.Status, "code", out.Error.Code)
	} else {
		s.log.Info("重扫件已上传", "file_id", a.FileID, "attempts", out.Attempts, "ms", out.ElapsedMS)
	}
	return out, nil
}

// fileIDArgs 是只带一个文件 id 的参数（原样，不转小写）。
type fileIDArgs struct {
	FileID string `json:"fileId"`
}
