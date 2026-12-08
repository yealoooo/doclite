// Package shell 是 Wails 应用本身：主窗口、单实例、托盘、资产服务器（assets.go：嵌入的界面、客户端自带的页面、取图）、
// 桥的白名单（runtimeguard.go）、给页面的命令（bridge.go 和各功能的 *cmds.go、upload.go……）、流式请求（stream.go）、
// 导航保护（navguard_*.go）。业务在别的包里：上传队列 internal/upload，取图和切块 internal/imagecache，修图 internal/editsvc，
// `--smoke` 自检 internal/shell/smoke；这里只把它们接到 Wails 上。
//
// 页面和壳之间的约定写在 client/BRIDGE.md（web 和 client 之间唯一的约定）：页面调 `invoke(命令, 参数)`，失败时 reject
// `{kind, message}`。Wails 下是一个绑定方法 `Bridge.Invoke(cmd, args)` 按命令名分发。
package shell

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"doclite/client/internal/appdata"
	"doclite/client/internal/editenv"
	"doclite/client/internal/editsvc"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/client/internal/shell/smoke"
	"doclite/imaging/docmodel"
	"doclite/imaging/imageedit"
	"doclite/imaging/membudget"
)

// Identifier、ProductName 是用户定的标识（requirements 第 6 节"标识"，不再改）。
const (
	Identifier  = "com.doclite.desktop"
	ProductName = "Doclite"
)

// Config 是启动参数（main.go 准备好）。
type Config struct {
	Version string
	DataDir string
	// Smoke 不为 nil 表示以 --smoke 启动。
	Smoke *smoke.Options
	// Background 为 true 时不抢焦点、不打扰用户：不激活应用，窗口透明且在最后面（同自检，见 prepareSmokeWindow），
	// 再启动、点托盘的"打开"都不显示窗口。只给开发和自动测试用（DOCLITE_BACKGROUND=1）。
	Background bool
	// Assets 是嵌入的界面（web 产物包里的 dist，见 cmd/webartifact）；WebVersion 是它的版本（产物包的清单），
	// 没有嵌入界面时为空。
	Assets     fs.FS
	WebVersion string
	// AppIcon、TrayIcon、TrayTemplate 是图标（PNG）。
	AppIcon      []byte
	TrayIcon     []byte
	TrayTemplate []byte
	Log          *slog.Logger
	// WailsLog 是给 Wails 自己用的日志（默认只记警告以上：它每个静态文件都记一条）。
	WailsLog *slog.Logger
	Proxy    *proxy.Proxy
}

// desktop 是会碰到用户桌面的几个动作（系统对话框、确认框、浏览器、文件管理器）：Run 里填上真的实现，`--smoke` 时换成不弹窗的
// （smokecmds.go），测试里直接换掉。命令的实现里没有自检的分支。
type desktop struct {
	confirmServer func(ctx context.Context, from, to string) (bool, error) // 换服务器地址前问用户（bridge.go）
	openDir       func(path string) error                                  // 用文件管理器打开目录（settings.go）
	openURL       func(url string) error                                   // 用系统浏览器打开地址（bridge.go）
	pickUpload    func(mode string) ([]string, error)                      // 上传按钮选文件或文件夹（upload.go）
	pickHotDir    func() (string, error)                                   // 选热文件夹的监控目录（hotfolder.go）
	pickRescan    func() (string, error)                                   // 选重扫件（rescan.go）
	pickLocal     func(mode string) ([]string, error)                      // 图像处理选本机图片（editcmds.go）
	pickOutputDir func() (string, error)                                   // 图像处理选本机的输出文件夹（editcmds.go）
	// onServerChanged、closeCheck 只在自检时有：换了服务器地址的通知、模拟关窗的结果（tray_status 的 close_check）。
	onServerChanged func(server string)
	closeCheck      func() *smoke.CloseCheck
}

// Shell 是运行中的壳。
type Shell struct {
	cfg    Config
	log    *slog.Logger
	proxy  *proxy.Proxy
	app    *application.App
	window *application.WebviewWindow
	tray   *tray
	smoke  *smoke.Run
	desk   desktop

	// api 是壳自己发给 server 的请求（上传、修图；和页面共用会话）。
	api *serverapi.Client
	// memory 是进程共用的内存预算（封面、切块、修图）；models、env 是修图用的模型和引擎的环境。
	memory *membudget.Budget
	models *docmodel.Models
	env    *imageedit.Env
	// uploads 是上传队列、热文件夹、重扫件（upload.go）；images 是取图协议、本机图片缓存和切块（images.go）；
	// edit 是修图（editcmds.go）。
	uploads *uploadState
	images  *imagecache.Service
	edit    *editsvc.Service

	// navGuard：导航保护装上了（macOS）。navBlocked：这个平台必须有导航保护却没装上，界面不开（assets.go）。
	navGuard   bool
	navBlocked bool
	// osVersion 是系统的名字和版本（shell_info 的 os_version，第一次用到时问 Wails，之后不变）。
	osVersionOnce sync.Once
	osVersion     *string

	// quitting：正在退出（托盘的"退出"、Cmd+Q、自检结束），这时关窗不再缩到托盘。
	quitting atomic.Bool

	// commands 是桥命令（建壳时登记完，之后只读）。
	commands commands
	mu       sync.Mutex
	// 托盘显示的会话状态（由代理的响应推断）。
	authRequired    bool
	upgradeRequired bool
}

// Run 建应用、窗口和托盘，运行到退出。返回退出码（自检用；正常退出是 0）。
func Run(cfg Config) (int, error) {
	s := newShell(cfg)
	s.logFrontendSource()
	if cfg.Smoke != nil {
		s.smoke = smoke.New(smokeHost{s}, cfg.Smoke, smoke.Info{Version: cfg.Version, DataDir: cfg.DataDir, Log: s.log})
		s.installSmoke()
	}
	s.openServices(membudget.New(editenv.MemoryLimit()))
	s.registerCommands()
	go s.models.Warm() // 后台先加载修图用的模型（第一次要把推理库解到数据目录）；加载不了时只记日志，自动类的检测用规则法
	s.proxy.Observe(s.observeResponse)
	s.installNavGuard()

	s.app = application.New(s.appOptions())
	s.app.HandleStream(apiStreamName, s.handleAPIStream)
	s.app.OnShutdown(s.images.Close)
	s.openMainWindow()
	s.tray = newTray(s)
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { s.started() })

	if err := s.app.Run(); err != nil {
		return 1, err
	}
	if s.smoke != nil {
		return s.smoke.ExitCode(), nil
	}
	return 0, nil
}

// newShell 建壳，会碰到用户桌面的动作用真的实现。
func newShell(cfg Config) *Shell {
	s := &Shell{cfg: cfg, log: cfg.Log, proxy: cfg.Proxy}
	s.desk = desktop{
		confirmServer: s.confirmServerDialog, openDir: s.openDirInFileManager, openURL: s.openURLInBrowser,
		pickUpload: s.pickForUpload, pickHotDir: s.pickHotDirDialog, pickRescan: s.pickRescanDialog,
		pickLocal: s.pickLocalDialog, pickOutputDir: s.pickOutputDirDialog,
	}
	return s
}

// logFrontendSource 记下界面从哪里来（开发构建可以转给 vite 的开发服务器）。
func (s *Shell) logFrontendSource() {
	switch {
	case devServerURL() != "":
		s.log.Info("开发构建：界面转给 vite 的开发服务器", "url", devServerURL())
	case os.Getenv("FRONTEND_DEVSERVER_URL") != "":
		s.log.Warn("正式构建不认 FRONTEND_DEVSERVER_URL，只用嵌入的界面")
	}
}

// openServices 建壳里的业务：memory 是整个进程共用的内存预算（封面、切块、修图）。会话代理的观察者按顺序登记：上传队列、
// 图片缓存（记来源）、修图（登录、退出）。
func (s *Shell) openServices(memory *membudget.Budget) {
	s.memory = memory
	s.api = serverapi.New(s.proxy)
	rt := newEditRuntime(s.cfg.DataDir, s.proxy, memory, s.log)
	s.models, s.env = rt.models, rt.env
	s.openUploads()
	s.openImages()
	s.edit = editsvc.New(editsvc.Config{DataDir: s.cfg.DataDir, Log: s.log, API: s.api, Images: s.images, Memory: memory,
		Env: rt.env, Models: rt.models, Layout: rt.layout, Emit: s.emit})
	s.proxy.Observe(func(req *proxy.Request, status int, body []byte) { observeSession(s.edit, req, status, body) })
}

// installNavGuard 装导航保护。这个平台上是必需的却没装上：失败就关闭，只开客户端自带的页面（assets.go）。
func (s *Shell) installNavGuard() {
	s.navGuard = installNavigationGuard(s.log)
	s.navBlocked = navGuardRequired && !s.navGuard
	if s.navBlocked {
		s.log.Error("导航保护没装上：不打开界面，只显示客户端自带的说明页")
	}
}

// appOptions 是 Wails 应用的设置。
func (s *Shell) appOptions() application.Options {
	cfg := s.cfg
	opts := application.Options{
		Name:        ProductName,
		Description: "纸质档案数字化",
		Icon:        cfg.AppIcon,
		Logger:      cfg.WailsLog,
		Services:    []application.Service{application.NewService(&Bridge{commands: s.commands, log: s.log})},
		Assets: application.AssetOptions{
			// 嵌入的界面、客户端自带的页面、取图（assets.go）；最外层核对主机和来源，再核对桥的调用在不在白名单里
			// （runtimeguard.go）。中间件在 Wails 自己的 /wails/ 处理之前。
			Handler: s.assetHandler(),
			Middleware: func(next http.Handler) http.Handler {
				return assetGuard(s.log)(newRuntimeGuard(s.log).wrap(next))
			},
		},
		Mac: application.MacOptions{
			// 关掉窗口（缩到托盘）后应用继续运行。
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
		},
		ShouldQuit: func() bool {
			// Cmd+Q、系统注销：照常退出。
			s.quitting.Store(true)
			return true
		},
		OnShutdown: func() {
			s.quitting.Store(true)
			s.edit.Shutdown()
			s.stopUploads()
			s.log.Info("壳退出")
		},
		PostShutdown: func() {
			// macOS 上退出时 NSApplication 直接 exit(0)，app.Run 不会返回：自检的退出码只能在这里交出去
			// （窗口、托盘图标这时已经清理完）。
			if s.smoke != nil {
				os.Exit(s.smoke.ExitCode())
			}
		},
	}
	if cfg.Smoke != nil || cfg.Background {
		// 不出现在 Dock、启动时不激活，不抢用户的焦点。
		opts.Mac.ActivationPolicy = application.ActivationPolicyAccessory
	}
	if cfg.Smoke == nil {
		opts.SingleInstance = &application.SingleInstanceOptions{
			UniqueID:               singleInstanceID(cfg.DataDir),
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { s.secondInstance() },
		}
	}
	return opts
}

// openMainWindow 建主窗口：先到客户端自带的关口页（没配置地址、连不上、要升级时就停在那里），没问题再进界面（shellpages）。
func (s *Shell) openMainWindow() {
	s.window = s.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            ProductName,
		Width:            1360,
		Height:           860,
		MinWidth:         1024,
		MinHeight:        640,
		URL:              "/shell/",
		Hidden:           s.cfg.Smoke != nil || s.cfg.Background,
		InitialPosition:  application.WindowCentered,
		BackgroundColour: application.NewRGB(255, 255, 255),
		// 文件拖放：只接从系统拖进来的文件，而且只在页面标了 data-file-drop-target 的地方（图像处理页）；
		// 页面里的 HTML5 拖放（归类页拖文件夹）不受影响。往壳里传文件上传仍走热文件夹和上传按钮。
		EnableFileDrop: true,
	})
	s.window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		ctx := e.Context()
		if t := ctx.DropTargetDetails(); t == nil || t.Attributes[dropTargetAttr] != dropTargetImage {
			return
		}
		s.edit.Drop(ctx.DroppedFiles())
	})
	s.window.RegisterHook(events.Common.WindowClosing, s.onWindowClosing)
	s.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		// 点 Dock 图标：显示隐藏的窗口。
		s.showWindow(true)
	})
}

// 文件拖放的落点：页面在图像处理页的根元素上写 data-file-drop-target="image-local"。
const (
	dropTargetAttr  = "data-file-drop-target"
	dropTargetImage = "image-local"
)

// started：应用起来了。托盘、自检、上传队列开始。
func (s *Shell) started() {
	cfg := s.cfg
	s.tray.started()
	s.log.Info("壳已启动", "version", cfg.Version, "data_dir", cfg.DataDir, "server", s.proxy.Server(),
		"smoke", cfg.Smoke != nil)
	if cfg.Smoke != nil || cfg.Background {
		s.prepareSmokeWindow()
	}
	if s.smoke != nil {
		s.smoke.Start()
	}
	s.startUploads()
}

// onWindowClosing：关窗缩到托盘（托盘建好了、不是在退出时）；否则照常关闭。托盘没建起来时关窗就退出
// （否则既看不到窗口也退不出去）。
func (s *Shell) onWindowClosing(e *application.WindowEvent) {
	if s.quitting.Load() {
		return
	}
	if !s.tray.isCreated() {
		s.log.Warn("托盘没建起来，关窗即退出")
		go s.Quit()
		return
	}
	e.Cancel()
	s.window.Hide()
	s.log.Debug("关窗：缩到托盘")
}

// showWindow 显示主窗口；focus 时同时激活应用（用户点了"打开"、Dock 图标、再启动一次）。
// DOCLITE_BACKGROUND=1 时什么都不做（窗口保持透明，不打扰用户）。
func (s *Shell) showWindow(focus bool) {
	if s.window == nil || s.cfg.Background {
		return
	}
	s.window.Show()
	if focus {
		s.window.Focus()
	}
}

// secondInstance：再启动一次时聚焦已有的窗口（单实例）。
func (s *Shell) secondInstance() {
	s.log.Info("又启动了一次：显示已有的窗口")
	s.showWindow(true)
}

// Quit 真正退出（托盘的"退出"）。
func (s *Shell) Quit() {
	s.quitting.Store(true)
	s.app.Quit()
}

// singleInstanceID：正式的数据目录用 identifier；DOCLITE_DATA_DIR 指定的目录另算一个，开发时可以和正式的同时开。
func singleInstanceID(dataDir string) string {
	def, err := appdata.Dir(false)
	if err == nil && def == dataDir {
		return Identifier
	}
	var h uint32 = 2166136261
	for i := 0; i < len(dataDir); i++ {
		h ^= uint32(dataDir[i])
		h *= 16777619
	}
	const hex = "0123456789abcdef"
	var b [8]byte
	for i := range b {
		b[i] = hex[(h>>(28-4*i))&0xf]
	}
	return Identifier + "." + string(b[:])
}

// platformName 是 shell_info 的 platform：windows、macos、linux。
func platformName() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// emit 把事件发给页面（Wails 的事件；应用还没起来时不发）。
func (s *Shell) emit(name string, data any) {
	if app := s.app; app != nil {
		app.Event.Emit(name, data)
	}
}
