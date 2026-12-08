package shell

// `--smoke` 自检（internal/shell/smoke）在壳里的接线：自检的命令（能力 smoke，只在自检进程里登记）、自检操作壳的接口
// （smokeHost）、把会碰到用户桌面的动作换成不弹窗的（installSmoke）。

import (
	"context"
	"encoding/json"

	"doclite/client/internal/shell/smoke"
	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
)

func registerSmokeCommands(c commands, r *smoke.Run) {
	handle(c, "smoke_config", func(context.Context, noArgs) (any, error) { return r.Config(), nil })
	handle(c, "smoke_report", func(_ context.Context, a smokeReportArgs) (any, error) { return r.Report(a.Report), nil })
	handle(c, "smoke_shell_view", func(_ context.Context, v smoke.PageView) (any, error) {
		r.PageReport(v)
		return nil, nil
	})
	handle(c, "smoke_flow_prepare", func(context.Context, noArgs) (any, error) { return r.FlowPrepare() })
	handle(c, "smoke_flow_drop", func(context.Context, noArgs) (any, error) { return r.FlowDrop() })
	handle(c, "smoke_external_check", func(ctx context.Context, a externalCheckArgs) (any, error) {
		return r.ExternalCheck(ctx, a.URL, a.FileName, a.Size)
	})
}

// smokeReportArgs 是 smoke_report 的参数：网页交回的结果。
type smokeReportArgs struct {
	Report json.RawMessage `json:"report"`
}

// externalCheckArgs 是 smoke_external_check 的参数：页面拿到的下载地址、应有的文件名和大小。
type externalCheckArgs struct {
	URL      string `json:"url"`
	FileName string `json:"fileName"`
	Size     int64  `json:"size"`
}

// installSmoke 把会碰到用户桌面的动作换成自检用的（Run 里建好自检后马上调）：系统对话框改用主流程准备好的文件和目录（还没准备
// 时照常弹）、重扫件用 DOCLITE_SMOKE_RESCAN_PATH，不打开系统浏览器（只记下地址，smoke_external_check 再核对）和文件管理器，
// 换服务器地址不弹确认框；图像处理的两个系统对话框当作用户取消了。
func (s *Shell) installSmoke() {
	r, d := s.smoke, &s.desk
	pickUpload, pickHotDir := d.pickUpload, d.pickHotDir
	d.pickUpload = func(mode string) ([]string, error) {
		if p, ok := r.FlowUploadPaths(mode); ok {
			return p, nil
		}
		return pickUpload(mode)
	}
	d.pickHotDir = func() (string, error) {
		if dir, ok := r.FlowHotDir(); ok {
			return dir, nil
		}
		return pickHotDir()
	}
	if path := smoke.RescanPath(); path != "" {
		d.pickRescan = func() (string, error) { return path, nil }
	}
	d.openURL = func(url string) error {
		r.RecordExternal(url)
		s.log.Info("自检：open_external 只记下地址")
		return nil
	}
	d.openDir = func(string) error {
		s.log.Info("自检：open_local_dir 不打开文件管理器")
		return nil
	}
	d.confirmServer = func(context.Context, string, string) (bool, error) { return true, nil }
	d.pickLocal = func(string) ([]string, error) { return nil, nil }
	d.pickOutputDir = func() (string, error) { return "", nil }
	d.onServerChanged = r.ServerChanged
	d.closeCheck = r.CloseCheck
}

// smokeHost 是自检操作壳的接口（smoke.Host）。
type smokeHost struct{ s *Shell }

func (h smokeHost) Server() string                  { return h.s.proxy.Server() }
func (h smokeHost) HasSession() bool                { return h.s.proxy.HasSession() }
func (h smokeHost) ApplyServer(server string) error { return h.s.applyServer(server) }
func (h smokeHost) ExecJS(js string)                { h.s.window.ExecJS(js) }
func (h smokeHost) ShowShellPage()                  { h.s.window.SetURL("/shell/") }
func (h smokeHost) CloseWindow()                    { h.s.window.Close() }
func (h smokeHost) PrepareWindow()                  { h.s.prepareSmokeWindow() }
func (h smokeHost) Quit()                           { h.s.Quit() }
func (h smokeHost) NavGuard() bool                  { return h.s.navGuard }

func (h smokeHost) WindowState() (exists, visible bool) {
	w := h.s.window
	if _, ok := h.s.app.Window.GetByID(w.ID()); !ok {
		return false, false
	}
	return true, w.IsVisible()
}

func (h smokeHost) EditEngine() (*docmodel.Models, *imageedit.Env) { return h.s.models, h.s.env }
