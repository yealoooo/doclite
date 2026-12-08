// Command devshell 是冒烟脚本（web/scripts/shots，`npm run smoke` 自己起它）用的开发服务器，不打包进客户端。它在一个端口上做打包的壳的
// 资产服务器做的事，只是界面从 -web 指定的 web 入口（vite）现取（截图测的是 web 的源码，不是嵌入的产物包），
// 桥（/wails/runtime 的命令、事件、流）由截图脚本在页面里模拟（web/scripts/lib/wails-mock.mjs）。用法：
//
//	cd web && DOCLITE_SERVER=http://127.0.0.1:9080 npm run dev -- --port 5173 --strictPort
//	cd client && go run ./cmd/devshell -web http://127.0.0.1:5173 -listen 127.0.0.1:24173 -cache <临时目录>
//	cd web && npm run smoke -- --base http://127.0.0.1:24173 --only scan
//
// 地址：
//   - 界面和 /api/：转给 -web（vite 的 dev 或 preview，/api 由它转给 server）。用 `http://wails.localhost:<端口>` 打开时
//     页面认为自己在壳里（web/src/lib/client.ts 的 isShell，Windows 上 WebView2 的写法；Chrome 把 *.localhost 解析到
//     本机），这时和壳一样给页面加 CSP（internal/webcsp）；用 127.0.0.1 打开就是普通的浏览器页面，不加。/api/ 里
//     batch、snapshots 的 200 响应交给本机图片缓存记来源，和壳的会话代理一样（登录、退出不清空记录：几个浏览器上下文共用）；
//   - /shell/：客户端自带的页面（internal/shellpages：连接服务器、连不上、需要升级）；
//   - /wails/runtime.js：Wails 的前端运行时（和壳里的同一个版本）；/wails/ 下的其他地址回 404（命令调用等由页面里的
//     模拟拦下）；
//   - /shell/img/：壳的取图协议、本机缓存和切块（internal/imagecache、internal/tiles，和壳同一份代码）；
//   - /shell/img/edit/、/shell/img/local/：修图的预览图、本机图片的缩略图（internal/shell 的修图桥 DevBridge，实现在 internal/editsvc）；
//   - /__devshell/：给页面里的桥模拟用真实实现的命令：POST prepare_tiles {fileId, snapshotId}、GET cache_stats、
//     POST cache_clear {projectId}；修图：POST invoke {cmd, args} 调真的 imageedit_*、imageops_* 命令（用页面这次
//     请求带的会话；失败时回 422 和 {kind, message, code}），POST picks {local?: [路径], outputDir?: 路径} 设置"系统对话框"
//     下一次选到什么（没设过就是取消），POST bridge_reset 换一个空的数据目录重来（批次记录清空）；GET events 是修图的事件
//     （imageedit:batch、imageedit:progress；SSE，每条 `data: {"name", "data"}`，连上后先发一行注释）：壳这边发事件的地方
//     注入成发到这里（shell.DevBridgeOptions 的 Emit），页面里的桥（web/scripts/lib/wails-mock.mjs 的 installImageOpsBridge）
//     收到后当 Wails 的事件派给页面。连上之前的事件不补。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing/fstest"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doclite/client/internal/editenv"
	"doclite/client/internal/imagecache"
	"doclite/client/internal/proxy"
	"doclite/client/internal/shell"
	"doclite/client/internal/shellpages"
	"doclite/client/internal/webcsp"
	"doclite/imaging/membudget"
)

// shellHost 是"壳模式"页面的主机名（Windows 上 WebView2 里页面的地址 http://wails.localhost）。
const shellHost = "wails.localhost"

// maxObserved 是记来源时最多读多大的响应（batch 最多 500 项，远小于它）。
const maxObserved = 32 << 20

func main() {
	listen := flag.String("listen", "127.0.0.1:24173", "监听地址")
	web := flag.String("web", "http://127.0.0.1:5173", "web 的入口（vite 的地址；界面和 /api/ 都转给它）")
	cacheDir := flag.String("cache", "", "本机图片缓存的目录（必填，用临时目录）")
	csp := flag.Bool("csp", true, "壳模式的页面加 CSP（和壳一样）")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if *cacheDir == "" {
		log.Error("要用 -cache 指定缓存目录")
		os.Exit(2)
	}
	origin, err := proxy.NormalizeServerURL(*web)
	if err != nil {
		log.Error("-web 不是 http(s) 地址", "web", *web, "err", err)
		os.Exit(2)
	}
	d := newDevshell(log, origin, *cacheDir)
	defer d.close()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Error("监听失败", "addr", *listen, "err", err)
		os.Exit(1)
	}
	log.Info("devshell 已启动", "listen", *listen, "web", origin, "cache", *cacheDir,
		"shell_url", "http://"+shellHost+":"+portOf(*listen))
	if err := http.Serve(ln, d.routes(*csp)); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("服务出错", "err", err)
		os.Exit(1)
	}
}

// devshell 是开发服务器的状态：web 入口、图片缓存、修图桥（每次 bridge_reset 换一个新的数据目录，批次记录从头开始；事件都发到
// hub，换了桥，页面的连接不用重连）。
type devshell struct {
	log      *slog.Logger
	origin   string
	cacheDir string
	// memory 是进程共用的内存预算（切块、修图共用，同打包的壳）。
	memory *membudget.Budget
	images *imagecache.Service
	hub    *eventHub

	mu       sync.Mutex
	bridge   *shell.DevBridge
	bridgeNo int
}

func newDevshell(log *slog.Logger, origin, cacheDir string) *devshell {
	memory := membudget.New(editenv.MemoryLimit())
	d := &devshell{log: log, origin: origin, cacheDir: cacheDir, memory: memory,
		images: imagecache.New(imagecache.Config{Dir: cacheDir, Log: log, Server: func() string { return origin },
			Memory: memory}),
		hub: &eventHub{log: log, subs: map[chan []byte]struct{}{}}}
	d.resetBridge()
	return d
}

func (d *devshell) close() {
	d.currentBridge().Close()
	d.images.Close()
}

// resetBridge 换一个新的修图桥（新的数据目录）。
func (d *devshell) resetBridge() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.bridge != nil {
		d.bridge.Close()
	}
	d.bridgeNo++
	dir := filepath.Join(d.cacheDir, "devshell-data", "run-"+itoa(d.bridgeNo)+"-"+itoa(os.Getpid()))
	d.bridge = shell.NewDevBridge(shell.DevBridgeOptions{Version: clientVersion, Server: d.origin, DataDir: dir,
		Images: d.images, Memory: d.memory, Log: d.log, Emit: d.hub.emit})
}

func (d *devshell) currentBridge() *shell.DevBridge {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.bridge
}

// routes 是全部地址（见包的说明）。csp：壳模式的页面加 CSP。
func (d *devshell) routes(csp bool) http.Handler {
	target, _ := url.Parse(d.origin)
	mux := http.NewServeMux()
	mux.Handle(imagecache.Prefix, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !d.currentBridge().ServeImage(w, r) {
			d.images.ServeHTTP(w, r)
		}
	}))
	mux.Handle("POST /__devshell/invoke", localOnly(d.invoke))
	mux.Handle("GET /__devshell/events", localOnly(d.hub.serve))
	mux.Handle("POST /__devshell/picks", localOnly(d.picks))
	mux.Handle("POST /__devshell/drop", localOnly(d.drop))
	mux.Handle("POST /__devshell/bridge_reset", localOnly(func(w http.ResponseWriter, _ *http.Request) {
		d.resetBridge()
		writeJSON(w, http.StatusOK, nil)
	}))
	mux.HandleFunc("POST /__devshell/prepare_tiles", d.prepareTiles)
	mux.HandleFunc("GET /__devshell/cache_stats", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, d.images.Stats())
	})
	mux.HandleFunc("POST /__devshell/cache_clear", d.cacheClear)
	upstream := webProxy(target, d.origin, d.images, d.log)
	mux.Handle("/api/", upstream)
	// Wails 的前端运行时（打包的壳由 Wails 自己在 /wails/runtime.js 提供）。
	mux.Handle("GET /wails/runtime.js", application.BundledAssetFileServer(fstest.MapFS{}))
	// 其余 /wails/ 下的地址（命令调用、流、custom.js……）在打包的壳里由 Wails 处理，这里由页面里的模拟拦下；
	// 漏到这里的回 404，不转给 web 入口（和壳一样）。
	mux.Handle("/wails/", http.NotFoundHandler())
	shellPages := http.HandlerFunc(shellpages.ServeHTTP)
	mux.Handle("/", withCSP(csp, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/shell" || strings.HasPrefix(r.URL.Path, shellpages.Prefix) {
			shellPages.ServeHTTP(w, r)
			return
		}
		upstream.ServeHTTP(w, r)
	})))
	return mux
}

// invoke 是 POST /__devshell/invoke {cmd, args}：调真的修图命令（用页面这次请求带的会话；失败时回 422 和 {kind, message, code}）。
func (d *devshell) invoke(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Cmd  string          `json:"cmd"`
		Args json.RawMessage `json:"args"`
	}
	if json.NewDecoder(r.Body).Decode(&a) != nil || a.Cmd == "" {
		http.Error(w, "参数不对", http.StatusBadRequest)
		return
	}
	res, err := d.currentBridge().Invoke(r.Context(), r.Header.Get("Cookie"), a.Cmd, a.Args)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// picks 是 POST /__devshell/picks {local?, outputDir?}：设置"系统对话框"下一次选到什么。
func (d *devshell) picks(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Local     *[]string `json:"local"`
		OutputDir *string   `json:"outputDir"`
	}
	if json.NewDecoder(r.Body).Decode(&a) != nil {
		http.Error(w, "参数不对", http.StatusBadRequest)
		return
	}
	d.currentBridge().SetPicks(a.Local, a.OutputDir)
	writeJSON(w, http.StatusOK, nil)
}

// drop 是 POST /__devshell/drop {paths}：模拟把这些路径拖进图像处理页。
func (d *devshell) drop(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Paths []string `json:"paths"`
	}
	if json.NewDecoder(r.Body).Decode(&a) != nil {
		http.Error(w, "参数不对", http.StatusBadRequest)
		return
	}
	d.currentBridge().Drop(a.Paths)
	writeJSON(w, http.StatusOK, nil)
}

// prepareTiles 是 POST /__devshell/prepare_tiles {fileId, snapshotId}（同壳的 prepare_tiles）。
func (d *devshell) prepareTiles(w http.ResponseWriter, r *http.Request) {
	var a struct {
		FileID     string `json:"fileId"`
		SnapshotID string `json:"snapshotId"`
	}
	if json.NewDecoder(r.Body).Decode(&a) != nil {
		http.Error(w, "参数不对", http.StatusBadRequest)
		return
	}
	res, ok := d.images.PrepareTiles(a.FileID, a.SnapshotID)
	if !ok {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"kind": "invalid_request",
			"message": "这张图不在客户端的来源记录里（图片信息要先经 batch 或 snapshots 接口取得）"})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// cacheClear 是 POST /__devshell/cache_clear {projectId}（同壳的 cache_clear）。
func (d *devshell) cacheClear(w http.ResponseWriter, r *http.Request) {
	var a struct {
		ProjectID *string `json:"projectId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&a)
	pid := ""
	if a.ProjectID != nil {
		pid = strings.ToLower(*a.ProjectID)
	}
	writeJSON(w, http.StatusOK, d.images.Clear(pid))
}

// eventHub 把修图桥发的事件推给连着 /__devshell/events 的页面（SSE）。
type eventHub struct {
	log  *slog.Logger
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

// eventBacklog：一个页面最多积压多少条没取走的事件（再多的丢掉、记日志；不能让发事件的协程等页面）。
const eventBacklog = 4096

// emit 是注入给壳的事件钩子：同一个协程里先后发的事件，每个页面按同样的先后收到。
func (h *eventHub) emit(name string, data any) {
	msg, err := json.Marshal(map[string]any{"name": name, "data": data})
	if err != nil {
		h.log.Warn("事件编不成 JSON", "name", name, "err", err)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- msg:
		default:
			h.log.Warn("页面取事件太慢，丢了一条", "name", name)
		}
	}
}

func (h *eventHub) serve(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "不支持流", http.StatusInternalServerError)
		return
	}
	ch := make(chan []byte, eventBacklog)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// 先登记再回响应头：页面看到响应头之后发的命令，它的事件一条不少。
	_, _ = io.WriteString(w, ": ready\n\n")
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			if _, err := w.Write(append(append([]byte("data: "), msg...), '\n', '\n')); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// clientVersion 是修图桥发请求时报的客户端版本（server 只看够不够新）。
const clientVersion = "99.0.0"

func itoa(n int) string { return strconv.Itoa(n) }

// localOnly：会动本机文件的几个地址只给 devshell 自己的页面和脚本（没有 Sec-Fetch-Site 的是脚本）用，别的网页调不了。
func localOnly(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "same-origin", "none":
			h(w, r)
		default:
			http.Error(w, "只给本页面用", http.StatusForbidden)
		}
	})
}

// withCSP：壳模式的地址（wails.localhost）上的页面和壳一样加 CSP。
func withCSP(on bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if on && hostname(r.Host) == shellHost {
			w.Header().Set("Content-Security-Policy", webcsp.Policy)
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		next.ServeHTTP(w, r)
	})
}

// webProxy 把界面和 /api/ 转给 web 入口；batch、snapshots 的 200 响应交给缓存记来源。SSE（text/event-stream）逐块转发。
// 上游的 CSP 不给页面（壳模式的页面用壳的 CSP，见 withCSP）。
func webProxy(target *url.URL, origin string, images *imagecache.Service, log *slog.Logger) http.Handler {
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = target.Host
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Content-Security-Policy")
			req := res.Request
			if res.StatusCode != http.StatusOK || !imagecache.IsSourceRequest(req.Method, req.URL.Path) {
				return nil
			}
			body, err := io.ReadAll(io.LimitReader(res.Body, maxObserved))
			res.Body.Close()
			if err != nil {
				return err
			}
			images.Observe(origin, req.Method, req.URL.Path, res.StatusCode, body)
			res.Body = io.NopCloser(bytes.NewReader(body))
			return nil
		},
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return strings.ToLower(h)
	}
	return strings.ToLower(hostport)
}

func portOf(addr string) string {
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return p
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
