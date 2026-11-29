// 截图脚本里的"壳模式"（M6-4）：让页面以为自己在 Wails 壳里，正式前端代码不用改。
//
// 1. 地址：页面靠地址判断自己在不在壳里（web/src/lib/client.ts 的 isShell：macOS 的壳是 wails://localhost，Windows 的
//    WebView2 是 http://wails.localhost）。脚本用 `shellOrigin(base)` = `http://wails.localhost:<端口>` 打开 devshell
//    （client/cmd/devshell；Chrome 把 *.localhost 解析到本机，不用改 hosts）。devshell 做打包的壳的资产服务器做的事，
//    只是界面从 vite 现取（截图测的是 web 的源码）：给这个地址的页面加 CSP、/shell/ 是客户端自带的页面（连接服务器、
//    连不上、需要升级）、/wails/runtime.js 是 Wails 的运行时、/api/ 转给 vite、/shell/img/（取图、本机缓存、切块）用
//    客户端的 Go 代码现场做——和打包的壳是同一份实现。所以 --base 要指向 devshell，不是 vite 本身
//    （见 README"跑截图脚本"）。
// 2. Wails 的桥在页面里模拟（`installWailsMock`，页面脚本运行前注入）。页面（web/src/lib/wails.ts）和客户端自带的页面
//    都用 devshell 给的 /wails/runtime.js：
//    - 命令：运行时的 Call.ByName 发 `POST /wails/runtime`，body `{object: 0, method: 0, args: {methodName, args: [命令, 参数]}}`。
//      这里包住 window.fetch 把它拦下，交给 `window.__shell.commands[命令](参数)`；抛出 `{kind, message}` 时像 Wails
//      一样回 500 `{message, cause: {kind, message}}`（页面的 invoke 从 cause 里取出 ShellError）。每次调用记在
//      `window.__shell.calls`（{cmd, args}）。没登记的命令回 `unsupported`（和客户端一样）。
//    - 事件：壳的 app.Event.Emit 到页面是 `_wails.dispatchWailsEvent({name, data})`；脚本用 `window.__shell.emit(名字, 数据)`。
//    - 流（api_stream，实时通道 SSE）：Wails 的 JSONStream。运行时留了 `window._wails.streamFactory`（Wails 的 server 构建
//      用它换成 WebSocket），这里给它一个模拟的连接：收到 `{req}` 后用同源 fetch 转给 devshell 的 /api，逐块发回
//      open、chunk、end（和壳的 handleAPIStream 一样）。`window.__shell.stream = async (req, send, signal) => …` 可以换掉。
//    - 默认的命令（脚本可以覆盖）：shell_info（含能力 capabilities，options.capabilities 可换）、check_server、
//      probe_server、set_server、api_fetch（同源 fetch，响应头按壳的白名单）、open_external（只记下）、tray_status、
//      上传队列和热文件夹的空状态；prepare_tiles、cache_stats、cache_clear 转给 devshell 的真实实现；设置页的
//      local_dirs（数据目录下的 logs、image-cache，大小是假的）、open_local_dir（和壳一样只认 data、logs、cache，
//      记在 `window.__shell.openedDirs`，不打开任何东西）。抛出的错误带 code 时一起交给页面（和壳的 cause.code 一样）。
//    - 修图（M17，能力 imageedit、imageops、imageops2、imageops3；M22-2 起 imageops5 的版本对比 imageops_history、imageops_compare、
//      imageops_diff；M22-3 起 imageops6 的局部处理）不在页面里模拟：`installImageOpsBridge(page)`（在 installWailsMock 之后）把
//      imageedit_*、imageops_* 全部转给 devshell 的真实现（`POST /__devshell/invoke`，client/internal/shell 的 DevBridge：
//      合成、检测、预览、保存、批量都是客户端的 Go 代码，上传真的发到 server）。系统对话框用 `setDevshellPicks(base, …)` 事先
//      给路径；事件 imageedit:batch、imageedit:progress 也是壳发的（devshell 把壳发事件的地方注入成发到 `GET /__devshell/events`，
//      这里收到后派给页面）。见文件末尾。
//      例外（M22-3）：`installLocalOpsMock(page, presets)`（在 installImageOpsBridge 之后）在页面里模拟局部处理的预览——带 boxes 的
//      四种操作和 photo_boxes、seal_boxes 不发给 devshell，其余的照常走真实现，结果里补上 areas、photos、seals 和 boxes（m22-local 用）。
// 3. 写法：
//      import { installWailsMock, shellOrigin } from '../lib/wails-mock.mjs'
//      init: (page) => installWailsMock(page, { serverUrl: 'http://192.168.1.10:9080' }, (scenario) => {
//        // 在页面里执行（会被序列化，不能引用外部变量）：覆盖或补充命令
//        Object.assign(window.__shell.commands, { upload_status: () => scenario.status })
//      }, scenario)
//    清单里的这一张写 `shell: true`，screenshots.mjs 就用 shellOrigin(base) 打开 path；脚本自己 goto 的地址也要用它。
//    页面之外登录拿到的 Cookie 要设在 shellOrigin(base) 上（`useShellSession`）。
// 以后 Windows 上（M8）照样能用：只要本机有 Chrome、node 和 devshell。

/**
 * 当前客户端的能力，见 client/BRIDGE.md（settings 是 M7-11 加的，imageedit 是 M12-2 加的，imageops2 是 M18 加的，imageops3 是 M19-6 加的，
 * imageops4 是 M21-3 加的，imageops5 是 M22-2 加的：版本对比的三个命令，imageops6 是 M22-3 加的：局部处理）。
 */
export const ALL_CAPABILITIES = ['api', 'server', 'pages', 'external', 'tray', 'upload', 'rescan', 'images', 'settings', 'imageedit', 'imageops', 'imageops2', 'imageops3', 'imageops4', 'imageops5', 'imageops6']

/** 没有局部处理的客户端（M22-3 之前）：编辑器里没有"整页 / 框选"、改照片框、改章框（m22-local 的旧客户端一张用）。 */
export const BEFORE_IMAGEOPS6 = ALL_CAPABILITIES.filter((c) => c !== 'imageops6')

/**
 * 没有版本对比的客户端（M22-2 之前）：对比只有并排和同位切换。M22-2 之前写的、断言老样子的对比的脚本（m2-viewer、m2-review、m2-accept
 * 的壳模式，经 viewer-shots.mjs 的 installShellMock）用它；要在没有 imageops5 时跑别的脚本，传 `capabilities: BEFORE_IMAGEOPS5`。
 */
export const BEFORE_IMAGEOPS5 = BEFORE_IMAGEOPS6.filter((c) => c !== 'imageops5')

/** 壳模式的地址：把 base 的主机换成 wails.localhost（端口不变）。 */
export function shellOrigin(base) {
  const u = new URL(base)
  u.hostname = 'wails.localhost'
  return u.origin
}

/** 把页面之外登录拿到的会话 Cookie（`name=value`）放进浏览器上下文，壳模式的地址用。 */
export async function useShellSession(page, base, cookie) {
  const i = cookie.indexOf('=')
  await page.setCookie({ name: cookie.slice(0, i), value: cookie.slice(i + 1), url: shellOrigin(base) })
}

/**
 * 在页面脚本运行前装上 Wails 桥的模拟。options：{serverUrl, dataDir, platform, arch, osVersion, version, webVersion,
 * capabilities}（shell_info 用；arch、osVersion 给 null 时 shell_info 里没有这两项，像 M7-11 之前的客户端）。
 * extra(arg) 在通用的模拟之后执行（同样在页面里、会被序列化），用来覆盖或补充 window.__shell.commands。
 */
export async function installWailsMock(page, options = {}, extra = null, arg = undefined) {
  await page.evaluateOnNewDocument(wailsBridgeMock, { capabilities: ALL_CAPABILITIES, ...options })
  if (extra) await page.evaluateOnNewDocument(extra, arg)
}

/** 在页面里执行（会被序列化，不能引用外部变量）。 */
function wailsBridgeMock(options) {
  const INVOKE = 'doclite/client/internal/shell.Bridge.Invoke'
  const API_STREAM = 'doclite.api_stream'
  const RESPONSE_HEADERS = ['content-type', 'content-disposition', 'etag', 'last-modified', 'cache-control', 'retry-after']
  const version = options.version ?? '0.2.0'
  // serverUrl 为 null 表示还没配置服务器（第一次启动）。set_server 改过的记在 sessionStorage 里：客户端自带的页面
  // 保存地址后会整页跳转，模拟随新页面重装，要接着用新地址（和壳的设置一样）。
  const SAVED = '__doclite_mock_server_url'
  const saved = (() => {
    try {
      return sessionStorage.getItem(SAVED)
    } catch {
      return null
    }
  })()
  const serverUrl = saved ?? (options.serverUrl === undefined ? 'http://127.0.0.1:9080' : options.serverUrl)
  const rawFetch = window.fetch.bind(window)
  window.__shellRawFetch = rawFetch

  const probe = (url, reachable = true) => ({
    server_url: url,
    reachable,
    error: reachable ? null : '无法连接服务器',
    server_version: reachable ? version : null,
    min_version: null,
    latest_version: null,
    download_url: null,
    client_version: version,
    upgrade_required: false,
  })
  const normalize = (url) => {
    const s = String(url).trim().replace(/\/+$/, '')
    return s.includes('://') ? s : `http://${s}`
  }
  const devshell = async (path, body) => {
    const res = await rawFetch(`/__devshell/${path}`, body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
    const data = await res.json()
    if (!res.ok) throw data
    return data
  }
  const emptyStats = { waiting: 0, queued: 0, uploading: 0, done: 0, duplicate: 0, failed: 0, retrying: 0, total: 0 }
  const dataDir = options.dataDir ?? 'C:\\Users\\scan01\\AppData\\Local\\Doclite'
  const sep = dataDir.includes('\\') ? '\\' : '/'
  const MB = 1024 * 1024

  const shell = {
    serverUrl,
    calls: [],
    externals: [],
    stream: null,
    emit(name, data) {
      const dispatch = window._wails?.dispatchWailsEvent
      if (dispatch) dispatch({ name, data: data ?? null })
    },
    commands: {
      shell_info: () => ({
        version,
        web_version: options.webVersion ?? '0.1.0',
        server_url: shell.serverUrl,
        data_dir: dataDir,
        platform: options.platform ?? 'windows',
        // null：没有这一项（M7-11 之前的客户端）。
        arch: options.arch === null ? undefined : (options.arch ?? 'amd64'),
        os_version: options.osVersion === null ? undefined : (options.osVersion ?? 'Windows 10 Pro 2009 (Build: 19045)'),
        smoke: false,
        capabilities: options.capabilities,
      }),
      check_server: () => {
        if (!shell.serverUrl) throw { kind: 'not_configured', message: '还没有设置服务器地址' }
        return probe(shell.serverUrl)
      },
      probe_server: (args) => probe(normalize(args.url)),
      set_server: (args) => {
        shell.serverUrl = normalize(args.url)
        try {
          sessionStorage.setItem(SAVED, shell.serverUrl)
        } catch {
          // 存不下就只在这一页有效。
        }
        return shell.serverUrl
      },
      async api_fetch(args) {
        const req = args.req
        const qs = new URLSearchParams(req.query).toString()
        const res = await rawFetch(qs ? `${req.path}?${qs}` : req.path, { method: req.method, headers: req.headers, body: req.body, cache: 'no-store' })
        const headers = {}
        for (const name of RESPONSE_HEADERS) {
          const v = res.headers.get(name)
          if (v) headers[name] = v
        }
        return { status: res.status, headers, body: await res.text() }
      },
      open_external: (args) => {
        shell.externals.push(args.url)
        return null
      },
      tray_status: () => ({
        created: true,
        error: null,
        close_to_tray: true,
        tooltip: 'Doclite',
        status_line: 'Doclite · 已登录',
        counts_line: '排队 0 · 上传中 0 · 已入库 0 · 重复 0 · 失败 0',
        toggle: 'unavailable',
        close_check: null,
      }),
      upload_status: () => ({ server_url: shell.serverUrl, paused: null, paused_sources: ['hotfolder'], stats: { ...emptyStats }, running: 0 }),
      upload_recent: () => [],
      hotfolder_status: () => ({ config: null, running: false, watching: false, error: null, last_scan_at: null, scans: 0 }),
      prepare_tiles: (args) => devshell('prepare_tiles', { fileId: args.fileId, snapshotId: args.snapshotId }),
      cache_stats: () => devshell('cache_stats'),
      cache_clear: (args) => devshell('cache_clear', { projectId: args.projectId ?? null }),
      local_dirs: () => ({
        data: { path: dataDir, size_bytes: Math.round(1342.6 * MB), file_count: 15262 },
        logs: { path: `${dataDir}${sep}logs`, size_bytes: Math.round(3.4 * MB), file_count: 14 },
        cache: { path: `${dataDir}${sep}image-cache`, size_bytes: Math.round(1331.2 * MB), file_count: 15230 },
      }),
      open_local_dir: (args) => {
        if (!['data', 'logs', 'cache'].includes(args.dir)) throw { kind: 'invalid_request', message: 'dir 只能是 data、logs、cache' }
        shell.openedDirs.push(args.dir)
        return null
      },
    },
  }
  shell.openedDirs = []
  window.__shell = shell

  async function invoke(cmd, args) {
    shell.calls.push({ cmd, args })
    const fn = shell.commands[cmd]
    if (!fn) throw { kind: 'unsupported', message: `这个版本的客户端没有命令 ${cmd}，请升级客户端（截图模拟）` }
    return fn(args ?? {})
  }

  const json = (status, body) =>
    new Response(JSON.stringify(body ?? null), { status, headers: { 'Content-Type': 'application/json' } })

  async function runtimeCall(init) {
    let body = {}
    try {
      body = JSON.parse(typeof init?.body === 'string' ? init.body : new TextDecoder().decode(init?.body))
    } catch {
      return json(400, { kind: 'TypeError', message: '截图模拟只认 JSON 的运行时调用' })
    }
    // object 0 = Call（绑定方法），其余（取消调用、窗口、右键菜单……）一律成功、什么都不做。
    if (body.object !== 0) return json(200, null)
    const call = body.args ?? {}
    if (call.methodName !== INVOKE) return json(500, { kind: 'ReferenceError', message: `没有绑定方法 ${call.methodName}` })
    const [cmd, args] = call.args ?? []
    try {
      return json(200, await invoke(cmd, args))
    } catch (e) {
      const cause =
        e && typeof e.kind === 'string'
          ? { kind: e.kind, message: String(e.message), ...(typeof e.code === 'string' ? { code: e.code } : {}) }
          : { kind: 'internal', message: String(e?.message ?? e) }
      return json(500, { kind: 'RuntimeError', message: cause.message, cause })
    }
  }

  window.fetch = (input, init) => {
    const url = new URL(typeof input === 'string' || input instanceof URL ? String(input) : input.url, location.href)
    if (url.origin === location.origin && url.pathname === '/wails/runtime') return runtimeCall(init)
    return rawFetch(input, init)
  }

  // ---- 流：JSONStream 的模拟连接 ----

  /** 默认：同源 fetch 转给 devshell 的 /api（真实 server），逐块发回（和壳的 handleAPIStream、proxy.Stream 一样）。 */
  async function proxyStream(req, send, signal) {
    const qs = new URLSearchParams(req.query).toString()
    let res
    try {
      res = await rawFetch(qs ? `${req.path}?${qs}` : req.path, { method: req.method, headers: req.headers, body: req.body, cache: 'no-store', signal })
    } catch {
      if (!signal.aborted) send({ event: 'error', kind: 'network', message: '连不上服务器' })
      return
    }
    const headers = {}
    for (const name of RESPONSE_HEADERS) {
      const v = res.headers.get(name)
      if (v) headers[name] = v
    }
    send({ event: 'open', status: res.status, headers })
    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        const text = decoder.decode(value, { stream: true })
        if (text) send({ event: 'chunk', data: text })
      }
      const tail = decoder.decode()
      if (tail) send({ event: 'chunk', data: tail })
      send({ event: 'end' })
    } catch {
      if (!signal.aborted) send({ event: 'error', kind: 'network', message: '和服务器的连接中断了' })
    }
  }

  class MockSocket extends EventTarget {
    constructor(name) {
      super()
      this.name = name
      this.url = `${location.origin}/wails/stream/poll#${encodeURIComponent(name)}`
      this.readyState = 0
      this.binaryType = 'arraybuffer'
      this.bufferedAmount = 0
      this.protocol = ''
      this.extensions = ''
      this.onopen = null
      this.onclose = null
      this.onerror = null
      this.onmessage = null
      this.abort = new AbortController()
      setTimeout(() => {
        if (this.readyState !== 0) return
        this.readyState = 1
        this.fire('open', new Event('open'))
      }, 0)
    }
    fire(type, ev) {
      const h = this[`on${type}`]
      // onmessage 由 JSONStream 改成了 addEventListener（解析 JSON 后再回调），其余的这里直接调。
      if (type !== 'message' && typeof h === 'function') h.call(this, ev)
      this.dispatchEvent(ev)
    }
    push(obj) {
      if (this.readyState !== 1) return
      this.fire('message', new MessageEvent('message', { data: JSON.stringify(obj) }))
    }
    send(data) {
      if (this.readyState !== 1) throw new Error('连接还没打开')
      if (this.name !== API_STREAM || this.started) return
      this.started = true
      let first
      try {
        first = JSON.parse(String(data))
      } catch {
        this.push({ event: 'error', kind: 'invalid_request', message: '缺少 req' })
        return
      }
      const run = shell.stream ?? proxyStream
      Promise.resolve(run(first.req, (ev) => this.push(ev), this.abort.signal)).catch((e) =>
        this.push({ event: 'error', kind: 'internal', message: String(e?.message ?? e) }),
      )
    }
    close(code = 1000, reason = '') {
      if (this.readyState >= 2) return
      this.readyState = 3
      this.abort.abort()
      this.fire('close', new CloseEvent('close', { code, reason, wasClean: true }))
    }
  }

  window._wails = window._wails || {}
  window._wails.streamFactory = (name) => new MockSocket(name)
}

// ---------- 修图（M17）：转给 devshell 的真实现 ----------

/** 页面之外调 devshell 的地址（设置"系统对话框"选到什么、换一个空的数据目录）。 */
async function devshellPost(base, path, body) {
  const res = await fetch(`${base}/__devshell/${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body ?? {}) })
  if (!res.ok) throw new Error(`devshell ${path} → ${res.status} ${await res.text()}`)
}

/**
 * 设置"系统对话框"下一次选到什么：local 是选本机图片时的路径（几个文件，或一个文件夹；[] 是取消），outputDir 是输出文件夹
 * （'' 是取消）。不给的那一项不变。
 */
export function setDevshellPicks(base, picks) {
  return devshellPost(base, 'picks', picks)
}

/** 模拟从系统把这些路径（文件、文件夹）拖进图像处理页（正式运行时是壳的文件拖放，M17-10）。 */
export function dropOnDevshell(base, paths) {
  return devshellPost(base, 'drop', { paths })
}

/** 修图桥换一个空的数据目录（批次记录清空）：每个脚本开头调一次，不受上一次跑剩下的批次影响。 */
export function resetDevshellBridge(base) {
  return devshellPost(base, 'bridge_reset')
}

/**
 * 修图的命令（imageedit_*、imageops_*）转给 devshell 的真实现；事件（imageedit:batch、imageedit:progress）也是壳发的：
 * 第一次调修图命令之前连上 devshell 的 `GET /__devshell/events`（SSE），收到的原样派给页面（`window.__shell.emit`）。
 * `window.__shell.opsCalls` 记下每次调用的 {cmd, args, result | error}，`window.__shell.opsEvents` 记下收到的事件
 * {name, data}（断言用）。`window.__shell.opsInvoke(cmd, args)` 是不记下的真调用（installLocalOpsMock 用）。
 */
export async function installImageOpsBridge(page) {
  await page.evaluateOnNewDocument(() => {
    const shell = window.__shell
    const post = async (path, body) => {
      const res = await window.__shellRawFetch(`/__devshell/${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
      const data = await res.json().catch(() => null)
      if (!res.ok) throw data ?? { kind: 'internal', message: `devshell ${path} → ${res.status}` }
      return data
    }

    // ---- 事件：devshell 推过来的（壳发事件的地方在 devshell 里注入成发到这条连接） ----
    shell.opsEvents = []
    let events = null
    /** 连上事件流；响应头到了（devshell 已经登记了这个页面）才算连上，之后发的命令的事件一条不少。 */
    const listen = () =>
      (events ??= (async () => {
        const res = await window.__shellRawFetch('/__devshell/events')
        if (!res.ok || !res.body) throw new Error(`devshell events → ${res.status}`)
        const reader = res.body.getReader()
        const dec = new TextDecoder()
        void (async () => {
          let buf = ''
          for (;;) {
            const { done, value } = await reader.read()
            if (done) break
            buf += dec.decode(value, { stream: true })
            for (let i; (i = buf.indexOf('\n\n')) >= 0; buf = buf.slice(i + 2)) {
              const line = buf.slice(0, i)
              if (!line.startsWith('data: ')) continue
              const ev = JSON.parse(line.slice(6))
              shell.opsEvents.push(ev)
              shell.emit(ev.name, ev.data)
            }
          }
        })().catch(() => {}) // 页面要走了
      })().catch((e) => console.error('[imageops] 事件流连不上', e)))

    shell.opsCalls = []
    shell.opsInvoke = async (cmd, args) => {
      await listen()
      return post('invoke', { cmd, args })
    }
    const real = async (cmd, args) => {
      const rec = { cmd, args }
      shell.opsCalls.push(rec)
      try {
        rec.result = await shell.opsInvoke(cmd, args)
        return rec.result
      } catch (e) {
        rec.error = e
        throw e
      }
    }

    for (const cmd of [
      'imageedit_preview', 'imageedit_save', 'imageedit_detect', 'imageops_pick_local', 'imageops_local_clear', 'imageops_preview', 'imageops_save',
      'imageops_pick_output_dir', 'imageops_take_drop', 'imageops_batch_start', 'imageedit_batch_status', 'imageedit_batch_pause', 'imageedit_batch_resume', 'imageedit_batch_undo',
      // M18-4b 之前的客户端没有这条命令（devshell 回 unsupported，界面当成模型用不了）。
      'imageops_models',
      // M19-6：能不能找印章（壳现问 server 的能力查询）。
      'imageops_seals',
      // M22-2：版本对比（能力 imageops5）。
      'imageops_history', 'imageops_compare', 'imageops_diff',
    ]) {
      shell.commands[cmd] = (args) => real(cmd, args)
    }
  })
}

/**
 * 局部处理的预览（M22-3，能力 imageops6）在页面里模拟（m22-local 用；在 installImageOpsBridge 之后装）：`imageops_preview` 的 ops 里
 * 带 boxes 的 text_enhance、despeckle、sharpen、adjust 和 photo_boxes、seal_boxes 不发给 devshell（客户端的真实现不一定已经认它们），
 * 其余的照常走真实现（预览图、别的操作的结果都是真的），再按 client/BRIDGE.md"局部处理"补上：
 * - results：这几种都是 applied（value null），和 ops 一一对应；
 * - settings_after：框选的框按先后加到 `areas` 那一组后面；photo_boxes、seal_boxes 先去掉 remove（x、y、w、h 一样的），再加上 add；
 *   照片框超过 10 个、章框超过 20 个、框选的框四种合起来超过 30 个、框出了图是 invalid_ops；
 * - boxes：settings_after 里的照片框、章框、框选的框在预览上的位置。**几何当作不变**（看到的图的像素 = 原图坐标，mark 都是 box），
 *   所以脚本里用到这几种时前面不要转角、纠斜、裁掉。
 * presets：{ [fileId]: { photos?: Box[], seals?: Box[] } }，这一页的当前版本当作已经有这些照片框、章框（settings_before 和起点都有，
 * 不管真实现找没找到）。调用照样记进 `window.__shell.opsCalls`（args 是页面发的原样，result 是补过的）。
 */
export async function installLocalOpsMock(page, presets = {}) {
  await page.evaluateOnNewDocument((presets) => {
    const shell = window.__shell
    const AREA = ['text_enhance', 'despeckle', 'sharpen', 'adjust']
    const isLocal = (op) => op.type === 'photo_boxes' || op.type === 'seal_boxes' || (AREA.includes(op.type) && Array.isArray(op.boxes))
    const invalid = (message) => {
      throw { kind: 'invalid_request', code: 'invalid_ops', message }
    }
    const box = (b) => ({ x: Math.round(b.x), y: Math.round(b.y), w: Math.round(b.w), h: Math.round(b.h) })
    const same = (a, b) => a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h
    const mark = (b) => ({ shape: 'box', removed: false, points: [[b.x, b.y], [b.x + b.w, b.y + b.h]] })

    async function preview(args) {
      const ops = args.ops ?? []
      const res = await shell.opsInvoke('imageops_preview', { ...args, ops: ops.filter((op) => !isLocal(op)) })
      const preset = presets[args.source?.fileId] ?? {}
      const before = { ...res.settings_before }
      const after = { ...res.settings_after }
      if (preset.photos) before.photos = preset.photos.map(box)
      if (preset.seals) before.seals = preset.seals.map(box)
      let photos = preset.photos ? preset.photos.map(box) : (after.photos ?? null)
      let seals = preset.seals ? preset.seals.map(box) : (after.seals ?? null)
      const areas = JSON.parse(JSON.stringify(after.areas ?? {}))
      const W = res.preview.output_width
      const H = res.preview.output_height
      const inside = (b) => b.w > 0 && b.h > 0 && b.x >= 0 && b.y >= 0 && b.x + b.w <= W && b.y + b.h <= H
      const results = []
      let j = 0
      for (const op of ops) {
        if (!isLocal(op)) {
          results.push(res.results[j++])
          continue
        }
        if (op.type === 'photo_boxes' || op.type === 'seal_boxes') {
          const add = (op.add ?? []).map(box)
          const remove = op.remove ?? []
          if (!add.length && !remove.length) invalid('photo_boxes、seal_boxes 至少要有一个框')
          if (!add.every(inside)) invalid('框出了看到的图')
          const cur = (op.type === 'photo_boxes' ? photos : seals) ?? []
          const next = [...cur.filter((b) => !remove.some((r) => same(r, b))), ...add]
          if (op.type === 'photo_boxes') {
            if (next.length > 10) invalid('照片框最多 10 个')
            photos = next
          } else {
            if (next.length > 20) invalid('章框最多 20 个')
            seals = next
          }
        } else {
          const list = op.boxes.map(box)
          if (!list.length || !list.every(inside)) invalid('框选的框出了看到的图')
          const extra = op.type === 'adjust' ? { brightness: op.brightness, contrast: op.contrast } : { level: op.level }
          areas[op.type] = [...(areas[op.type] ?? []), ...list.map((b) => ({ ...b, ...extra }))]
        }
        results.push({ status: 'applied', value: null })
      }
      for (const k of Object.keys(areas)) if (!areas[k]?.length) delete areas[k]
      if (Object.values(areas).reduce((n, v) => n + v.length, 0) > 30) invalid('框选的框四种合起来最多 30 个')
      if (Object.keys(areas).length) after.areas = areas
      else delete after.areas
      if (photos) after.photos = photos
      if (seals) after.seals = seals
      const pb = (b) => ({ box: { x: b.x, y: b.y, w: b.w, h: b.h }, mark: mark(b) })
      const boxes = {
        photos: (after.photos ?? []).map(pb),
        seals: (after.seals ?? []).map(pb),
        areas: AREA.flatMap((t) => (areas[t] ?? []).map((a) => ({ ...pb(a), type: t, ...(t === 'adjust' ? { brightness: a.brightness, contrast: a.contrast } : { level: a.level }) }))),
      }
      return { ...res, changed: res.changed || ops.some(isLocal), settings_before: before, settings_after: after, results, boxes }
    }

    shell.commands.imageops_preview = async (args) => {
      const rec = { cmd: 'imageops_preview', args }
      shell.opsCalls.push(rec)
      try {
        rec.result = await preview(args ?? {})
        return rec.result
      } catch (e) {
        rec.error = e
        throw e
      }
    }
  }, presets)
}
