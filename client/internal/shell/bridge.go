package shell

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"runtime"
	"strings"

	"doclite/client/internal/appdata"
	"doclite/client/internal/bridge"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
)

// Bridge 是绑定给页面的服务，只有一个方法 Invoke。页面用壳的运行时（/wails/runtime.js）
// `Call.ByName("doclite/client/internal/shell.Bridge.Invoke", 命令, 参数)` 调用（约定见 client/BRIDGE.md）。
type Bridge struct {
	commands commands
	log      *slog.Logger
}

// Invoke 按命令名分发。args 是 JSON 对象（键和上一版 Tauri 的 invoke 参数一样，例如 `{url}`、`{req}`）。
// 失败时返回 *bridge.Error，页面收到的是 `{kind, message}`。这个客户端没有的命令（页面比客户端新）返回
// `unsupported`，页面据此提示升级客户端。
func (b *Bridge) Invoke(ctx context.Context, cmd string, args json.RawMessage) (any, error) {
	fn, ok := b.commands[cmd] // 启动时登记完，之后只读，不用锁
	if !ok {
		return nil, &bridge.Error{Kind: bridge.KindUnsupported, Message: "这个版本的客户端没有命令 " + cmd + "，请升级客户端"}
	}
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	res, err := fn(ctx, args)
	if err != nil {
		var be *bridge.Error
		if !errors.As(err, &be) {
			// 原始错误可能带本机路径：只写日志，页面看到一句概括。
			b.log.Error("命令出错", "cmd", cmd, "err", err)
			return nil, bridge.Internal("客户端内部出错（详情见客户端日志）")
		}
		if be.Detail != "" {
			b.log.Warn("命令出错", "cmd", cmd, "message", be.Message, "detail", be.Detail)
		}
		return nil, be
	}
	if res == nil {
		// 没有结果的要明确交回 JSON 的 null：Wails 把 nil 写成 `{}`，页面会把它当成一个什么字段都没有的对象
		// （"没有批次"被当成一批，图像处理页整页出不来）。
		return jsonNull, nil
	}
	return res, nil
}

// jsonNull 是命令没有结果时交回的值，见 Invoke。
var jsonNull = json.RawMessage("null")

// command 是一个命令的实现。
type command func(ctx context.Context, args json.RawMessage) (any, error)

// commands 是桥命令（命令名 → 实现）。建壳时登记完，之后只读。
type commands map[string]command

// handle 登记一个命令（参数解成 A）。各功能在自己的文件里调用它登记命令；都在页面能调用之前（建壳时）登记完。同一个名字
// 登记两次是写错了：panic。
func handle[A any](c commands, name string, fn func(ctx context.Context, args A) (any, error)) {
	if _, dup := c[name]; dup {
		panic("桥命令重复登记：" + name)
	}
	c[name] = func(ctx context.Context, raw json.RawMessage) (any, error) {
		var a A
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, bridge.InvalidRequest("命令 " + name + " 的参数格式不对")
		}
		return fn(ctx, a)
	}
}

// noArgs 是不带参数的命令的参数类型。
type noArgs struct{}

// capabilities 是这个客户端的能力（shell_info 的 capabilities），页面按它决定显示哪些本机功能。每一项对应哪些命令、
// 事件、地址见 client/BRIDGE.md。界面嵌在客户端里、跟客户端一起发版，所以能力只分大类、不分档（原来的 imageops2…6 在
// 2026-12-09 并进 imageops）；加命令时归进已有的一项，或者是新的一类本机功能时加一项。
var capabilities = []string{"api", "server", "pages", "external", "tray", "upload", "rescan", "images", "settings",
	"imageedit", "imageops"}

// registerCommands 登记全部桥命令（建壳时、页面能调用之前）。
func (s *Shell) registerCommands() {
	c := commands{}
	s.commands = c
	handle(c, "shell_info", func(context.Context, noArgs) (any, error) { return s.info(), nil })
	handle(c, "probe_server", s.probeServer)
	handle(c, "check_server", s.checkServer)
	handle(c, "set_server", s.setServer)
	handle(c, "api_fetch", s.apiFetch)
	handle(c, "open_external", s.openExternal)
	handle(c, "tray_status", func(context.Context, noArgs) (any, error) { return s.tray.status(), nil })
	s.registerUploadCommands(c)
	s.registerHotfolderCommands(c)
	s.registerRescanCommands(c)
	s.registerImageCommands(c)
	(&editCommands{svc: s.edit, log: s.log,
		pickLocal:     func(mode string) ([]string, error) { return s.desk.pickLocal(mode) },
		pickOutputDir: func() (string, error) { return s.desk.pickOutputDir() },
	}).register(c)
	s.registerSettingsCommands(c)
	// 自检用的命令（能力 smoke）只在 --smoke 进程里登记：正常启动时页面调它们得到 unsupported。
	if s.smoke != nil {
		registerSmokeCommands(c, s.smoke)
	}
}

// urlArgs 是只带一个地址的参数。
type urlArgs struct {
	URL string `json:"url"`
}

func (s *Shell) probeServer(ctx context.Context, a urlArgs) (any, error) {
	server, err := proxy.NormalizeServerURL(a.URL)
	if err != nil {
		return nil, err
	}
	return s.proxy.Probe(ctx, server), nil
}

func (s *Shell) checkServer(ctx context.Context, _ noArgs) (any, error) {
	server := s.proxy.Server()
	if server == "" {
		return nil, bridge.NotConfigured()
	}
	res := s.proxy.Probe(ctx, server)
	if res.Reachable {
		s.setSessionState(func() { s.upgradeRequired = res.UpgradeRequired })
	}
	return res, nil
}

func (s *Shell) setServer(ctx context.Context, a urlArgs) (any, error) {
	server, err := proxy.NormalizeServerURL(a.URL)
	if err != nil {
		return nil, err
	}
	if err := s.changeServer(ctx, server); err != nil {
		return nil, err
	}
	return server, nil
}

// apiFetchArgs 是 api_fetch 的参数。
type apiFetchArgs struct {
	Req *proxy.Request `json:"req"`
}

func (s *Shell) apiFetch(ctx context.Context, a apiFetchArgs) (any, error) {
	if a.Req == nil {
		return nil, bridge.InvalidRequest("缺少 req")
	}
	return s.proxy.Fetch(ctx, a.Req)
}

func (s *Shell) openExternal(_ context.Context, a urlArgs) (any, error) {
	u, err := checkExternalURL(a.URL)
	if err != nil {
		return nil, err
	}
	if err := s.desk.openURL(u.String()); err != nil {
		return nil, bridge.InternalDetail("打开系统浏览器失败", err)
	}
	return nil, nil
}

// Info 是 shell_info 的结果（client/BRIDGE.md）。
type Info struct {
	// Version 是客户端的版本（client/VERSION），也就是 X-Client-Version。
	Version string `json:"version"`
	// WebVersion 是嵌入的界面的版本（web 产物包的清单，client/WEB_VERSION）；没有嵌入界面时为 null。
	WebVersion *string `json:"web_version"`
	// ServerURL 是已配置的服务器地址（server 的接口地址）；还没配置时为 null。
	ServerURL *string `json:"server_url"`
	DataDir   string  `json:"data_dir"`
	Platform  string  `json:"platform"`
	// Arch 是处理器架构（amd64、arm64），OSVersion 是系统的名字和版本（Wails 给的，例如
	// "Windows 10 Pro 2009 (Build: 19045)"、"MacOS 15.6"；取不到时为 null）。设置页的"关于"和诊断信息用。
	Arch      string  `json:"arch"`
	OSVersion *string `json:"os_version"`
	Smoke     bool    `json:"smoke"`
	// Capabilities 是这个客户端的能力（见 capabilities）。
	Capabilities []string `json:"capabilities"`
}

func (s *Shell) info() Info {
	info := Info{Version: s.cfg.Version, DataDir: s.cfg.DataDir, Platform: platformName(), Arch: runtime.GOARCH,
		OSVersion: s.osVersionText(), Smoke: s.smoke != nil}
	if v := s.cfg.WebVersion; v != "" {
		info.WebVersion = &v
	}
	if server := s.proxy.Server(); server != "" {
		info.ServerURL = &server
	}
	info.Capabilities = append([]string(nil), capabilities...)
	if s.smoke != nil {
		info.Capabilities = append(info.Capabilities, "smoke")
	}
	return info
}

// osVersionText 是 shell_info 的 os_version：第一次用到时问 Wails（macOS 跑一次 sysctl，Windows 读注册表），之后不变。
// 应用还没起来（测试）时为 null。
func (s *Shell) osVersionText() *string {
	if s.app == nil {
		return nil
	}
	s.osVersionOnce.Do(func() {
		sys := s.app.Env.Info().OSInfo
		if sys == nil {
			return
		}
		text := strings.TrimSpace(sys.Name)
		if v := strings.TrimSpace(sys.Version); v != "" && v != "Unknown" && !strings.Contains(text, v) {
			text = strings.TrimSpace(text + " " + v)
		}
		if text != "" {
			s.osVersion = &text
		}
	})
	return s.osVersion
}

// changeServer 是页面要换服务器地址（set_server）。页面证明不了是用户在操作（页面和客户端自带的页面同源，区分不出
// 是谁调的），所以已经配置过地址、又要改成别的地址时，由壳弹系统确认框（"从 A 改为 B"），用户点了才改。首次配置、
// 地址没变时不弹；--smoke 时不弹（自检自己换地址，见 installSmoke）。
func (s *Shell) changeServer(ctx context.Context, server string) error {
	current := s.proxy.Server()
	if current != "" && current != server {
		ok, err := s.desk.confirmServer(ctx, current, server)
		if err != nil {
			return bridge.InternalDetail("没能弹出确认框", err)
		}
		if !ok {
			s.log.Info("用户取消了修改服务器地址", "from", current, "to", server)
			return bridge.InvalidRequest("已取消，服务器地址没有改")
		}
	}
	return s.applyServer(server)
}

// confirmServerDialog 弹系统确认框问用户要不要把服务器地址从 from 改为 to（默认按钮是"取消"）。
func (s *Shell) confirmServerDialog(ctx context.Context, from, to string) (bool, error) {
	if s.app == nil {
		return false, errors.New("应用还没起来")
	}
	answer := make(chan bool, 1)
	d := s.app.Dialog.Question().SetTitle("修改服务器地址").
		SetMessage("把服务器地址\n从 " + from + "\n改为 " + to + "？\n\n改了之后要重新登录。如果不是你自己在改，请点「取消」。")
	yes := d.AddButton("改为新地址")
	yes.OnClick(func() { answer <- true })
	no := d.AddButton("取消")
	no.OnClick(func() { answer <- false })
	d.SetDefaultButton(no)
	d.SetCancelButton(no)
	if s.window != nil && s.window.IsVisible() && !s.cfg.Background {
		d.AttachToWindow(s.window)
	}
	d.Show()
	select {
	case ok := <-answer:
		return ok, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// applyServer 保存服务器地址并换过去：地址变了时清空会话（Cookie 罐），托盘的会话状态回到初始（图片缓存的来源记录、
// 上传队列按服务器隔离，各自发现换了服务器）。
func (s *Shell) applyServer(server string) error {
	if err := appdata.SaveSettings(s.cfg.DataDir, appdata.Settings{ServerURL: server}); err != nil {
		return bridge.InternalDetail("保存设置失败", err)
	}
	if !s.proxy.SetServer(server) {
		return nil
	}
	s.log.Info("换了服务器，会话已清空", "server", server)
	s.setSessionState(func() { s.authRequired, s.upgradeRequired = false, false })
	if s.edit != nil {
		s.edit.ServerChanged(server) // 正在跑的一批暂停，本机图片、读到的版本、检测和差异的记录都是原来那个服务器的
	}
	if s.desk.onServerChanged != nil {
		s.desk.onServerChanged(server)
	}
	return nil
}

// openURLInBrowser 用系统浏览器打开地址（open_external）。
func (s *Shell) openURLInBrowser(url string) error {
	if s.app == nil {
		return errors.New("应用还没起来")
	}
	return s.app.Browser.OpenURL(url)
}

// checkExternalURL：open_external 只打开 http、https 的地址（导出物、原图的预签名下载地址，升级的下载地址），
// 不带用户名密码，不超过 16 KB，没有空白和控制字符。地址由页面给，所以这里只限制种类。
func checkExternalURL(raw string) (*url.URL, error) {
	bad := bridge.InvalidRequest("只能用系统浏览器打开 http 或 https 地址")
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 16<<10 {
		return nil, bad
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f {
			return nil, bad
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Opaque != "" {
		return nil, bad
	}
	return u, nil
}

// observeResponse：按代理的响应更新托盘的会话状态（401 需要重新登录、登录成功、426 需要升级）。
func (s *Shell) observeResponse(req *proxy.Request, status int, _ []byte) {
	switch {
	case status == http.StatusUpgradeRequired:
		s.setSessionState(func() { s.upgradeRequired = true })
	case loginSucceeded(req, status):
		s.setSessionState(func() { s.authRequired = false })
	case status == http.StatusUnauthorized && req.Path != serverapi.LoginPath:
		s.setSessionState(func() { s.authRequired = true })
	}
}

// loginSucceeded：会话代理看到的是登录成功（POST /api/auth/login 回 2xx）。
func loginSucceeded(req *proxy.Request, status int) bool {
	return req.Method == http.MethodPost && req.Path == serverapi.LoginPath && status >= 200 && status < 300
}

func (s *Shell) setSessionState(change func()) {
	s.mu.Lock()
	change()
	s.mu.Unlock()
	if s.tray != nil {
		s.tray.refresh()
	}
}
