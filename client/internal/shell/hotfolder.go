package shell

// 热文件夹的命令（web/src/lib/scan-queue.ts）：hotfolder_status、hotfolder_pick_dir、hotfolder_set、
// hotfolder_start、hotfolder_pause。监控目录只能用系统对话框选（页面不能随便指定本机路径）：hotfolder_set 只接受
// hotfolder_pick_dir 选过的目录或现有配置里的目录。托盘的"暂停 / 继续热文件夹"在 upload_tray.go。

import (
	"context"
	"errors"
	"path/filepath"

	"doclite/client/internal/bridge"
	"doclite/client/internal/upload"
)

func (s *Shell) registerHotfolderCommands(c commands) {
	handle(c, "hotfolder_status", s.hotfolderStatus)
	handle(c, "hotfolder_pick_dir", s.hotfolderPickDir)
	handle(c, "hotfolder_set", s.hotfolderSet)
	handle(c, "hotfolder_start", s.hotfolderStart)
	handle(c, "hotfolder_pause", s.hotfolderPause)
}

// hotFolder 是热文件夹；上传队列打不开时返回给页面的错误。
func (u *uploadState) hotFolder() (*upload.HotFolder, error) {
	if u.hot == nil {
		return nil, bridge.InternalDetail("热文件夹不可用（上传队列打不开）", errors.New(u.openErr))
	}
	return u.hot, nil
}

func (s *Shell) hotfolderStatus(context.Context, noArgs) (any, error) {
	h, err := s.uploads.hotFolder()
	if err != nil {
		return nil, err
	}
	return h.Status(), nil
}

func (s *Shell) hotfolderPickDir(context.Context, noArgs) (any, error) {
	if _, err := s.uploads.hotFolder(); err != nil {
		return nil, err
	}
	dir, err := s.desk.pickHotDir()
	if err != nil {
		return nil, bridge.InternalDetail("打不开系统对话框", err)
	}
	if dir == "" {
		return nil, nil
	}
	dir = filepath.Clean(dir)
	u := s.uploads
	u.mu.Lock()
	u.picked[upload.PathKey(dir)] = true
	u.mu.Unlock()
	return dir, nil
}

// hotfolderSetArgs 是 hotfolder_set 的参数：监控目录（只能是用系统对话框选过的，或现有配置里的）、目标文件夹。
type hotfolderSetArgs struct {
	WatchDir       string `json:"watchDir"`
	TargetFolderID string `json:"targetFolderId"`
}

func (s *Shell) hotfolderSet(_ context.Context, a hotfolderSetArgs) (any, error) {
	u := s.uploads
	h, err := u.hotFolder()
	if err != nil {
		return nil, err
	}
	dir := filepath.Clean(a.WatchDir)
	u.mu.Lock()
	allowed := u.picked[upload.PathKey(dir)]
	u.mu.Unlock()
	if cur := h.Status().Config; cur != nil && upload.PathKey(cur.WatchDir) == upload.PathKey(dir) {
		allowed = true
	}
	if !allowed {
		return nil, bridge.InvalidRequest("监控目录只能用系统对话框选择")
	}
	st, err := h.Set(dir, a.TargetFolderID)
	if err != nil {
		return nil, shellError(err)
	}
	return st, nil
}

func (s *Shell) hotfolderStart(context.Context, noArgs) (any, error) {
	h, err := s.uploads.hotFolder()
	if err != nil {
		return nil, err
	}
	st, err := h.Start()
	if err != nil {
		return nil, shellError(err)
	}
	return st, nil
}

func (s *Shell) hotfolderPause(context.Context, noArgs) (any, error) {
	h, err := s.uploads.hotFolder()
	if err != nil {
		return nil, err
	}
	st, err := h.Pause()
	if err != nil {
		return nil, shellError(err)
	}
	return st, nil
}

// pickHotDirDialog 用系统对话框选监控目录。取消时返回空。
func (s *Shell) pickHotDirDialog() (string, error) {
	return s.openDialog().SetTitle("选择扫描软件保存文件的文件夹").CanChooseDirectories(true).CanChooseFiles(false).
		CanCreateDirectories(true).ShowHiddenFiles(false).ResolvesAliases(true).PromptForSingleSelection()
}
