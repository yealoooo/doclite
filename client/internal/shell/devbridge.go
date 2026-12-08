//go:build !production

package shell

// 给 cmd/devshell（截图脚本的开发服务器，不打包；正式构建不编进来）用的修图桥：不开窗口、不起 Wails，只把修图那几组命令
// （imageedit_*、imageops_*，同一份实现）和它们的两个取图地址（/shell/img/edit/、/shell/img/local/）搭起来，
// 截图脚本的页面经 devshell 调到真的实现，不用在页面里另写一套模拟。和打包的壳不一样的地方：
//   - 会话：页面的接口请求不走这里的会话代理（devshell 把 /api/ 直接转给 web 入口），所以每次调命令时把页面带来的会话
//     Cookie 放进这里的罐，壳这边发的请求（读版本、上传）用的就是页面的会话；
//   - 系统对话框（选本机图片、选输出文件夹）换成脚本事先给的路径（SetPicks），没给就当取消；
//   - 事件（imageedit:batch、imageedit:progress）不是 Wails 的事件（没有 Wails 的应用）：交给 DevBridgeOptions.Emit，
//     devshell 经 /__devshell/events 推给页面。

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"doclite/client/internal/editsvc"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/serverapi"
	"doclite/imaging/membudget"
)

// DevBridge 是 devshell 里的修图桥。
type DevBridge struct {
	svc    *editsvc.Service
	bridge *Bridge
	jar    *proxy.Jar
	server string

	mu     sync.Mutex
	local  []string
	outDir string
}

// DevBridgeOptions 是 [NewDevBridge] 的参数。
type DevBridgeOptions struct {
	// Version 是发请求时报的客户端版本；Server 是接口的入口（devshell 的 -web）；DataDir 放批次记录和推理库。
	Version string
	Server  string
	DataDir string
	// Images 是 devshell 的图片缓存（和页面取图用的同一个，来源记录共用）；Memory 是 devshell 进程共用的内存预算（切块和
	// 修图共用，同打包的壳）。
	Images *imagecache.Service
	Memory *membudget.Budget
	Log    *slog.Logger
	// Emit 收修图的事件（名字、数据；可为 nil），可能在别的协程里调用。
	Emit func(name string, data any)
}

// NewDevBridge 搭一个只有修图命令的桥（同一份修图服务和命令，和打包的壳一样用模型）。
func NewDevBridge(o DevBridgeOptions) *DevBridge {
	jar := proxy.OpenJar("", o.Server)
	sess := proxy.New(o.Version, jar, o.Log)
	images := o.Images
	// 壳这边读到的 batch、snapshots 也记来源（原图才取得到）。
	sess.Observe(func(req *proxy.Request, status int, body []byte) {
		images.Observe(sess.Server(), req.Method, req.Path, status, body)
	})
	rt := newEditRuntime(o.DataDir, sess, o.Memory, o.Log)
	svc := editsvc.New(editsvc.Config{DataDir: o.DataDir, Log: o.Log, API: serverapi.New(sess), Images: images,
		Memory: o.Memory, Env: rt.env, Models: rt.models, Layout: rt.layout, Emit: o.Emit})
	d := &DevBridge{svc: svc, jar: jar, server: o.Server}
	cmds := commands{}
	(&editCommands{svc: svc, log: o.Log,
		pickLocal: func(string) ([]string, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.local, nil
		},
		pickOutputDir: func() (string, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			return d.outDir, nil
		},
	}).register(cmds)
	d.bridge = &Bridge{commands: cmds, log: o.Log}
	go rt.models.Warm()
	return d
}

// SetPicks 设置"系统对话框"下一次选到什么：local 是选本机图片时的路径（文件，或一个文件夹），outDir 是输出文件夹。
// nil 表示这一项不变；空的表示取消。
func (d *DevBridge) SetPicks(local *[]string, outDir *string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if local != nil {
		d.local = *local
	}
	if outDir != nil {
		d.outDir = *outDir
	}
}

// Drop 模拟把这些路径拖进图像处理页（正式运行时是 Wails 的 WindowFilesDropped）。
func (d *DevBridge) Drop(paths []string) { d.svc.Drop(paths) }

// Invoke 调一个命令。cookie 是页面这次请求带的 Cookie 头：其中的会话 Cookie 放进罐里。
func (d *DevBridge) Invoke(ctx context.Context, cookie, cmd string, args json.RawMessage) (any, error) {
	for _, part := range strings.Split(cookie, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && name == "doclite_session" {
			d.jar.Apply(d.server, []string{name + "=" + value + "; Path=/"}, time.Now())
		}
	}
	return d.bridge.Invoke(ctx, cmd, args)
}

// ServeImage 给出修图的预览图、本机图片的缩略图；不是这两种地址时返回 false。
func (d *DevBridge) ServeImage(w http.ResponseWriter, r *http.Request) bool {
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, editsvc.PreviewPrefix):
		d.svc.ServePreview(w, r)
	case strings.HasPrefix(p, editsvc.LocalThumbPrefix):
		d.svc.ServeLocalThumb(w, r)
	default:
		return false
	}
	return true
}

// Close 停下正在跑的批。
func (d *DevBridge) Close() { d.svc.Shutdown() }
