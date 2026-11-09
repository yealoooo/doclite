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
//      记在 `window.__shell.openedDirs`，不打开任何东西）。修图的两条命令（imageedit_preview、imageedit_save）没有默认的，
//      由脚本自己给（scripts/shots/m12-image-edit.mjs）；抛出的错误带 code 时一起交给页面（和壳的 cause.code 一样）。
//      自动检测和批量（M12-4，imageedit_detect、imageedit_batch_*、事件 imageedit:batch）另外装：`installImageBatchMock(page, cfg)`
//      （在 installWailsMock 之后；见文件末尾，scripts/shots/m12-image-batch.mjs 用）。三个清理项（M12-5）的粗略模拟
//      `installImageCleanupMock(page)`：`window.__mockCleanup(canvas, settings)` 在 canvas 上按 despeckle、whiten、adjust、grayscale、
//      binarize 改像素（亮度对比度、灰度是 M13 加的，用 canvas 的 filter），返回二值化用的阈值（installImageBatchMock 自己装；
//      m12-image-edit.mjs 的修图模拟也用它）。擦除框（M13）由两边的 render 在纠斜之后、裁剪之前涂成浅色（`window.__mockErase`）。
//      M14：弯曲矫正由两边的 render 在纠斜之后、擦除之前按网格把竖条上下挪（`window.__mockDewarp`），书脊阴影在 __mockCleanup 里
//      最先做（左边一条提亮），锐化不模拟（像素不变）；开了二值化（或黑白原图）时预览的 format 是 tiff（黑白存 TIFF G4）。
// 3. 写法：
//      import { installWailsMock, shellOrigin } from '../lib/wails-mock.mjs'
//      init: (page) => installWailsMock(page, { serverUrl: 'http://192.168.1.10:9080' }, (scenario) => {
//        // 在页面里执行（会被序列化，不能引用外部变量）：覆盖或补充命令
//        Object.assign(window.__shell.commands, { upload_status: () => scenario.status })
//      }, scenario)
//    清单里的这一张写 `shell: true`，screenshots.mjs 就用 shellOrigin(base) 打开 path；脚本自己 goto 的地址也要用它。
//    页面之外登录拿到的 Cookie 要设在 shellOrigin(base) 上（`useShellSession`）。
// 以后 Windows 上（M8）照样能用：只要本机有 Chrome、node 和 devshell。

/** 当前客户端的能力，见 client/BRIDGE.md（settings 是 M7-11 加的，imageedit 是 M12-2 加的）。 */
export const ALL_CAPABILITIES = ['api', 'server', 'pages', 'external', 'tray', 'upload', 'rescan', 'images', 'settings', 'imageedit']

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

// ---------- 修图的清理三项（M12-5）：截图用的粗略模拟 ----------

/** 装上 window.__mockCleanup（见文件开头）。 */
export async function installImageCleanupMock(page) {
  await page.evaluateOnNewDocument(imageCleanupMock)
}

/**
 * 在页面里执行（会被序列化，不能引用外部变量）。不是客户端的算法，只要截图里看得出效果：按 书脊阴影 → 去噪点 → 背景白化 → 亮度对比度
 * → 灰度 →（锐化）→ 二值化 的顺序（同 BRIDGE.md）改 canvas 的像素。
 * - 弯曲矫正（M14）：`window.__mockDewarp(canvas, grid)` 把旋转、纠斜之后的整张图切成竖条，每条按网格在这一列上的平均位移上下挪
 *   （正数往上挪，同壳的方向），挪出去的地方补白。
 * - 擦除（M13）：`window.__mockErase(g, erase)` 在已经按全尺寸坐标缩放好的 g 上把每个框涂成浅色（不是纸色，截图里看得出来）。
 * - 书脊阴影（M14）：左边 18% 宽的一条从左往右渐弱地提亮（screen 白色）。锐化（M14）不模拟。
 * - 亮度对比度、灰度（M13）：canvas 的 filter（brightness(1 + b/100) contrast(1 + c/100) grayscale(1)）。
 * - 去噪点：比 128 暗的像素，周围 r 圈以内的深色连成一小块、外面一圈没有深色（孤立的小点）就涂白；r 小 1、中 2、大 3。
 * - 背景白化：不怎么带颜色、偏亮的像素往白里推（小 35%、中 60%、大 85%）；有颜色的（红章）、深色的（字）不动。
 * - 二值化：亮度低于阈值的涂黑，其余涂白；threshold 0 时用大津法算阈值。返回用的阈值（没开二值化为 null）。
 */
function imageCleanupMock() {
  const LEVEL = { small: 0, medium: 1, large: 2 }
  const lumAt = (d, i) => 0.299 * d[i] + 0.587 * d[i + 1] + 0.114 * d[i + 2]
  function otsu(hist, total) {
    let sum = 0
    for (let t = 0; t < 256; t++) sum += t * hist[t]
    let sumB = 0
    let wB = 0
    let best = 0
    let at = 128
    for (let t = 0; t < 256; t++) {
      wB += hist[t]
      if (!wB) continue
      const wF = total - wB
      if (!wF) break
      sumB += t * hist[t]
      const mB = sumB / wB
      const mF = (sum - sumB) / wF
      const between = wB * wF * (mB - mF) * (mB - mF)
      if (between > best) {
        best = between
        at = t + 1
      }
    }
    return Math.max(1, Math.min(255, at))
  }
  window.__mockDewarp = (canvas, grid) => {
    if (!grid || !Array.isArray(grid.dy) || grid.cols < 2 || grid.rows < 2) return
    const w = canvas.width
    const h = canvas.height
    const tmp = document.createElement('canvas')
    tmp.width = w
    tmp.height = h
    tmp.getContext('2d').drawImage(canvas, 0, 0)
    const g = canvas.getContext('2d')
    g.fillStyle = '#fff'
    g.fillRect(0, 0, w, h)
    // 每一列网格点上下挪的平均值（图高的万分之一），列之间线性插值。
    const colAvg = []
    for (let c = 0; c < grid.cols; c++) {
      let sum = 0
      for (let r = 0; r < grid.rows; r++) sum += grid.dy[r * grid.cols + c]
      colAvg.push(sum / grid.rows)
    }
    const strip = Math.max(1, Math.round(w / 96))
    for (let x = 0; x < w; x += strip) {
      const f = ((x + strip / 2) / w) * (grid.cols - 1)
      const i = Math.min(grid.cols - 2, Math.floor(f))
      const d = colAvg[i] + (colAvg[i + 1] - colAvg[i]) * (f - i)
      const shift = Math.round((d * h) / 10000)
      const sw = Math.min(strip, w - x)
      g.drawImage(tmp, x, 0, sw, h, x, -shift, sw, h)
    }
  }
  window.__mockErase = (g, erase) => {
    if (!Array.isArray(erase)) return
    g.save()
    g.fillStyle = '#f6eedd'
    for (const e of erase) g.fillRect(e.x, e.y, e.w, e.h)
    g.restore()
  }
  window.__mockCleanup = (canvas, s) => {
    const spine = s?.spine === true
    const des = s?.despeckle
    const wh = s?.whiten
    const bin = s?.binarize
    const adj = s?.adjust
    const gray = s?.grayscale
    if (!spine && !des && !wh && !bin && !adj && !gray) return null
    const w = canvas.width
    const h = canvas.height
    const g = canvas.getContext('2d', { willReadFrequently: true })
    // 书脊阴影（M14）：裁剪之后、去噪点之前；左边一条提亮。
    if (spine) {
      const band = Math.max(1, Math.round(w * 0.18))
      const grad = g.createLinearGradient(0, 0, band, 0)
      grad.addColorStop(0, 'rgba(255, 255, 255, 0.6)')
      grad.addColorStop(1, 'rgba(255, 255, 255, 0)')
      g.save()
      g.globalCompositeOperation = 'screen'
      g.fillStyle = grad
      g.fillRect(0, 0, band, h)
      g.restore()
    }
    if (!des && !wh) {
      filter()
      return binarize()
    }
    const img = g.getImageData(0, 0, w, h)
    const d = img.data
    if (des) {
      const r = [1, 2, 3][LEVEL[des] ?? 1]
      // 深色像素的积分图：数一个方框里有几个深色像素。
      const W = w + 1
      const S = new Uint32Array(W * (h + 1))
      for (let y = 0; y < h; y++) {
        let row = 0
        for (let x = 0; x < w; x++) {
          row += lumAt(d, (y * w + x) * 4) < 128 ? 1 : 0
          S[(y + 1) * W + x + 1] = S[y * W + x + 1] + row
        }
      }
      const box = (x0, y0, x1, y1) => {
        x0 = Math.max(0, x0)
        y0 = Math.max(0, y0)
        x1 = Math.min(w - 1, x1)
        y1 = Math.min(h - 1, y1)
        return S[(y1 + 1) * W + x1 + 1] - S[y0 * W + x1 + 1] - S[(y1 + 1) * W + x0] + S[y0 * W + x0]
      }
      for (let y = 0; y < h; y++) {
        for (let x = 0; x < w; x++) {
          const i = (y * w + x) * 4
          if (lumAt(d, i) >= 128) continue
          const inner = box(x - r, y - r, x + r, y + r)
          if (inner <= (r + 1) * (r + 1) && box(x - r - 1, y - r - 1, x + r + 1, y + r + 1) === inner) d[i] = d[i + 1] = d[i + 2] = 255
        }
      }
    }
    if (wh) {
      const f = [0.35, 0.6, 0.85][LEVEL[wh] ?? 1]
      for (let i = 0; i < d.length; i += 4) {
        const mx = Math.max(d[i], d[i + 1], d[i + 2])
        const mn = Math.min(d[i], d[i + 1], d[i + 2])
        if (mx - mn > 50 || mx < 150) continue
        for (let k = 0; k < 3; k++) d[i + k] += (255 - d[i + k]) * f
      }
    }
    g.putImageData(img, 0, 0)
    filter()
    return binarize()

    /** 亮度对比度、灰度：canvas 的 filter，画回自己。 */
    function filter() {
      const f = []
      if (adj?.brightness) f.push(`brightness(${Math.max(0, 1 + adj.brightness / 100)})`)
      if (adj?.contrast) f.push(`contrast(${Math.max(0, 1 + adj.contrast / 100)})`)
      if (gray) f.push('grayscale(1)')
      if (!f.length) return
      const tmp = document.createElement('canvas')
      tmp.width = w
      tmp.height = h
      tmp.getContext('2d').drawImage(canvas, 0, 0)
      g.save()
      g.filter = f.join(' ')
      g.drawImage(tmp, 0, 0)
      g.restore()
    }
    function binarize() {
      if (!bin) return null
      const img2 = g.getImageData(0, 0, w, h)
      const d2 = img2.data
      let t
      if (bin.threshold > 0) t = bin.threshold
      else {
        const hist = new Uint32Array(256)
        for (let i = 0; i < d2.length; i += 4) hist[Math.round(lumAt(d2, i))]++
        t = otsu(hist, w * h)
      }
      for (let i = 0; i < d2.length; i += 4) d2[i] = d2[i + 1] = d2[i + 2] = lumAt(d2, i) < t ? 0 : 255
      g.putImageData(img2, 0, 0)
      return t
    }
  }
}

// ---------- 修图的自动检测、批量处理（M12-4，client/BRIDGE.md"自动检测、批量处理"） ----------

/**
 * 在 installWailsMock 之后装上：imageedit_detect、imageedit_batch_*、事件 imageedit:batch，以及没有时的 imageedit_preview。
 * cfg（都可选）：
 * - stepMs：每页"处理"多久（毫秒，定时器推进），默认 400；同时最多 2 页（同壳）。
 * - deskew：检测出的角度（默认 −2.4）；angles：{file_id: 角度 | null}（null = 测不出），按页覆盖。
 * - cropInset：黑边的框 = 旋转、纠斜之后的全尺寸四周各缩这么多（比例，默认 0.04）；noCrop：[file_id]（没找到黑边）。
 * - 方向（M13）：orient 是测出的 rotate（默认 0）；orients：{file_id: 0 | 90 | 180 | 270 | null}（null = 测不出），按页覆盖。
 * - 装订孔（M13）：默认每页 holeCount（默认 2）个，在旋转、纠斜之后的全尺寸左边一排；holes：{file_id: [{x, y, w, h}]}（[] = 没找到）
 *   按页覆盖。这几项运行中可以改：`window.__mockBatch.cfg.orients = {...}`。
 * - outcomes：{file_id: 'unchanged' | 'changed' | 'deleted' | 'too_large' | 'unsupported' | 'source_unavailable' | 'fail' | 'fail_once'}，
 *   按页指定结果（跳过的原因、失败；fail_once 第一次失败、重试成功）；不写的按真实情况：合并参数，和原来一样就 unchanged，否则
 *   用 canvas 按参数从原图生成（devshell 的 /shell/img/original/…）、带封面，真的发到 server 的 POST /api/files/{fid}/edit
 *   （edit_ops 带 batch_id；409 conflict → 跳过 changed，404 → 跳过 deleted，其他拒绝 → 失败）。
 * - 撤销真的调 server 的 POST /api/files/{fid}/restore（201 → done，409、404 → skipped，其他 → failed）；undoOutcomes：
 *   {file_id: 'fail' | 'fail_once'} 让撤销失败（fail_once 再撤销一次就成功）。
 * - 清理三项（M12-5）：合并时 ops 的 despeckle、whiten、binarize 直接写进每页的参数；预览、生成用 window.__mockCleanup 粗略模拟，
 *   预览给 binarize_threshold，开了二值化时 format png、color_mode bw。
 * - M13：ops 的 orient（每页 rotate 换成测出的，框跟着转；测不出不变）、holes（找到的换掉 auto 的擦除框，手动的保留，最多 30；
 *   没找到不变）、adjust（照写）、grayscale（彩色原图的页才写）；彩色原图开了灰度时预览的 color_mode 是 gray。noCleanup: true 像 M12-4 的客户端：参数、ops 里有这三项时
 *   预览、批量预览、开始处理都报 code not_supported_yet。
 * - M14：弯曲矫正的检测（detect 的 dewarp、ops 的 dewarp）默认每页给一张 17 × 9 的网格（靠左边弯得多，按测的方向、纠斜略有不同）；
 *   dewarps：{file_id: 网格 | null}（null = 测不出、行本来就直）按页覆盖，运行中可以改。ops 的 dewarp 每页写成测出的（测不出写 null），
 *   没开 dewarp 而这一页原来有网格、方向或纠斜变了的重测一次（同壳）；spine、sharpen 照写，但 1 位黑白原图的页不写 spine、whiten、
 *   sharpen（开不开一样，同壳）。开了二值化（或黑白原图）时预览的 format 是 tiff。detectMs：imageedit_detect 要多久（默认 250，
 *   运行中可以改：`window.__mockBatch.cfg.detectMs = 1500`，测重测时面板不锁用）。
 * 批次记录存在 sessionStorage（同一个标签页里换页、刷新都还在）：页面重新加载时，处理中的一批变成 paused（closed）、处理中的页回到
 * pending，像关掉客户端再打开。window.__mockBatch：{cfg, batches, pause(reason)（把最近一批停下，原因可以是 auth_required、
 * server_changed）, reset()}。
 */
export async function installImageBatchMock(page, cfg = {}) {
  await installImageCleanupMock(page)
  await page.evaluateOnNewDocument(imageBatchMock, cfg)
}

/** 在页面里执行（会被序列化，不能引用外部变量）。 */
function imageBatchMock(cfg) {
  const shell = window.__shell
  const STORE = '__doclite_mock_imagebatch'
  const STEP = cfg.stepMs ?? 400
  const wait = (ms) => new Promise((r) => setTimeout(r, ms))
  const err = (kind, code, message) => ({ kind, code, message: `${message}（截图模拟）` })
  const CLEAN = ['despeckle', 'whiten', 'binarize']
  /** 像 M12-4 的客户端：参数、ops 里有清理三项时报 not_supported_yet。 */
  const checkCleanup = (o) => {
    if (cfg.noCleanup && o && CLEAN.some((k) => o[k] != null)) throw err('invalid_request', 'not_supported_yet', '去噪点、背景白化、二值化：这个版本的客户端还没有')
  }

  let batches = []
  try {
    batches = JSON.parse(sessionStorage.getItem(STORE) ?? '[]')
  } catch {
    batches = []
  }
  // 重新打开（页面重新加载）：处理中的停下，像关掉客户端。
  for (const b of batches) {
    if (b.state === 'running' || b.state === 'undoing') {
      b.state = b.state === 'running' ? 'paused' : 'undo_paused'
      b.paused_reason = 'closed'
      for (const p of b.pages) if (p.state === 'processing') p.state = 'pending'
    }
  }
  const save = () => {
    try {
      sessionStorage.setItem(STORE, JSON.stringify(batches))
    } catch {
      // 存不下就算了。
    }
  }
  save()
  const mock = {
    cfg,
    get batches() {
      return batches
    },
    pause(reason) {
      const b = batches.at(-1)
      if (!b) return
      if (b.state === 'running') b.state = 'paused'
      else if (b.state === 'undoing') b.state = 'undo_paused'
      b.paused_reason = reason
      emit(b, null)
    },
    reset() {
      batches = []
      save()
    },
    attempts: {},
    undoAttempts: {},
  }
  window.__mockBatch = mock

  function counts(b) {
    const c = { total: b.pages.length, pending: 0, processing: 0, done: 0, skipped: 0, failed: 0, undo_done: 0, undo_skipped: 0, undo_failed: 0 }
    for (const p of b.pages) {
      c[p.state]++
      if (p.undo) c[`undo_${p.undo}`]++
    }
    return c
  }
  function view(b, withPages) {
    const { pages, ...rest } = b
    const out = { ...JSON.parse(JSON.stringify(rest)), counts: counts(b) }
    if (withPages) out.pages = JSON.parse(JSON.stringify(pages))
    return out
  }
  function emit(b, page) {
    save()
    shell.emit('imageedit:batch', { batch: view(b, false), page: page ? JSON.parse(JSON.stringify(page)) : null })
  }
  function find(batchId) {
    const b = batches.find((x) => x.batch_id === batchId && x.server_url === shell.serverUrl)
    if (!b) throw err('invalid_request', 'not_found', '本机没有这一批的记录')
    return b
  }

  // ---- 参数和图 ----

  const snapsCache = new Map()
  async function snapshots(fileId) {
    const res = await fetch(`/api/files/${fileId}/snapshots`, { cache: 'no-store' })
    if (res.status === 404) return null
    if (!res.ok) throw err('network', 'download_failed', `取不到这一页的版本（${res.status}）`)
    const list = (await res.json()).snapshots
    for (const s of list) snapsCache.set(s.snapshot_id, s)
    return list
  }
  function baseOf(list) {
    const cur = list.at(-1)
    const sid = cur.base_snapshot_id ?? cur.snapshot_id
    return { cur, base: list.find((s) => s.snapshot_id === sid) ?? cur }
  }
  const settingsOf = (snap) => {
    const s = snap.edit_ops && typeof snap.edit_ops.settings === 'object' ? snap.edit_ops.settings : null
    return s ? JSON.parse(JSON.stringify(s)) : {}
  }
  const rotSize = (w, h, rot) => (rot === 90 || rot === 270 ? { w: h, h: w } : { w, h })
  function rotateCrop(c, w, h, d) {
    if (d === 90) return { ...c, x: h - (c.y + c.h), y: c.x, w: c.h, h: c.w }
    if (d === 180) return { ...c, x: w - (c.x + c.w), y: h - (c.y + c.h) }
    if (d === 270) return { ...c, x: c.y, y: w - (c.x + c.w), w: c.h, h: c.w }
    return { ...c }
  }
  /** 转 delta 度：裁剪框、擦除框跟着转（w × h 是转之前的全尺寸）。 */
  function turn(s, base, delta) {
    const d = ((delta % 360) + 360) % 360
    if (!d) return
    const old = s.rotate || 0
    const { w, h } = rotSize(base.width_px, base.height_px, old)
    if (s.crop) s.crop = rotateCrop(s.crop, w, h, d)
    if (Array.isArray(s.erase)) s.erase = s.erase.map((b) => rotateCrop(b, w, h, d))
    const next = (old + d) % 360
    if (next) s.rotate = next
    else delete s.rotate
  }
  const angleFor = (fileId) => (cfg.angles && fileId in cfg.angles ? cfg.angles[fileId] : (cfg.deskew ?? -2.4))
  const orientFor = (fileId) => (cfg.orients && fileId in cfg.orients ? cfg.orients[fileId] : (cfg.orient ?? 0))
  /** 装订孔：左边一排（旋转、纠斜之后的全尺寸）。 */
  function holesFor(fileId, base, rot) {
    if (cfg.holes && fileId in cfg.holes) return JSON.parse(JSON.stringify(cfg.holes[fileId]))
    const { w, h } = rotSize(base.width_px, base.height_px, rot)
    const n = cfg.holeCount ?? 2
    const size = Math.round(Math.min(w, h) * 0.045)
    const x = Math.round(w * 0.025)
    return Array.from({ length: n }, (_, i) => ({ x, y: Math.round((h * (i + 1)) / (n + 1) - size / 2), w: size, h: size }))
  }
  function cropFor(fileId, base, rot) {
    if ((cfg.noCrop ?? []).includes(fileId)) return null
    const { w, h } = rotSize(base.width_px, base.height_px, rot)
    const k = cfg.cropInset ?? 0.04
    const x = Math.round(w * k)
    const y = Math.round(h * k)
    return { x, y, w: w - 2 * x, h: h - 2 * y }
  }
  /** 弯曲矫正的网格（M14）：默认 17 × 9，靠左边（书脊）弯得多；按方向、纠斜略有不同（重测后看得出换了网格）。 */
  function dewarpFor(fileId, rot, angle) {
    if (cfg.dewarps && fileId in cfg.dewarps) return cfg.dewarps[fileId] === null ? null : JSON.parse(JSON.stringify(cfg.dewarps[fileId]))
    const cols = 17
    const rows = 9
    const amp = 150 + (rot || 0) / 9 + Math.round((angle || 0) * 2)
    const dy = []
    for (let r = 0; r < rows; r++) {
      for (let c = 0; c < cols; c++) dy.push(Math.round(amp * (1 - c / (cols - 1)) ** 2 * (0.7 + (0.3 * r) / (rows - 1))))
    }
    return { cols, rows, dy }
  }
  const strip = (v) => JSON.stringify(v, (k, x) => (k === 'auto' ? undefined : x))
  function clean(s) {
    const out = {}
    if (s.rotate) out.rotate = s.rotate
    if (s.deskew && s.deskew.angle) out.deskew = s.deskew
    if (s.dewarp && Array.isArray(s.dewarp.dy) && s.dewarp.dy.some((x) => x)) out.dewarp = s.dewarp
    if (Array.isArray(s.erase) && s.erase.length) out.erase = s.erase
    if (s.crop) out.crop = s.crop
    if (s.spine) out.spine = true
    if (s.adjust && (s.adjust.brightness || s.adjust.contrast)) out.adjust = s.adjust
    if (s.grayscale) out.grayscale = true
    for (const [k, v] of Object.entries(s)) if (!['rotate', 'deskew', 'dewarp', 'erase', 'crop', 'spine', 'adjust', 'grayscale'].includes(k) && v != null) out[k] = v
    return out
  }
  /**
   * 合并一页（同壳）：旋转加上去或自动转正（框跟着转）→ 自动纠斜 → 弯曲矫正（开了就测；没开而原来有网格、方向或纠斜变了就重测）
   * → 去装订孔 → 自动去黑边 → 书脊阴影、清理、颜色、锐化照写（1 位黑白原图不写书脊阴影、背景白化、锐化，彩色原图才写灰度）。
   */
  function merge(fileId, base, before, ops) {
    const s = JSON.parse(JSON.stringify(before))
    const geom = (x) => JSON.stringify([x.rotate || 0, x.deskew?.angle || 0])
    if (ops.rotate) turn(s, base, ops.rotate)
    if (ops.orient) {
      const want = orientFor(fileId)
      if (want !== null) turn(s, base, want - (s.rotate || 0))
    }
    if (ops.deskew) {
      const a = angleFor(fileId)
      if (a !== null) s.deskew = Math.abs(a) < 0.3 ? null : { angle: a, auto: true }
    }
    if (ops.dewarp || (s.dewarp && geom(s) !== geom(before))) {
      const grid = dewarpFor(fileId, s.rotate || 0, s.deskew?.angle || 0)
      if (grid) s.dewarp = grid
      else delete s.dewarp
    }
    if (ops.holes) {
      const found = holesFor(fileId, base, s.rotate || 0)
      if (found.length) {
        const manual = (s.erase ?? []).filter((b) => !b.auto)
        s.erase = [...manual, ...found.slice(0, Math.max(0, 30 - manual.length)).map((b) => ({ ...b, auto: true }))]
      }
    }
    if (ops.crop) {
      const box = cropFor(fileId, base, s.rotate || 0)
      if (box) s.crop = { ...box, mode: ops.crop.mode, auto: true }
    }
    const bw = base.color_mode === 'bw'
    if (ops.spine && !bw) s.spine = true
    for (const k of CLEAN) if (ops[k] && !(bw && k === 'whiten')) s[k] = JSON.parse(JSON.stringify(ops[k]))
    if (ops.adjust) s.adjust = { ...ops.adjust }
    if (ops.grayscale && base.color_mode === 'color') s.grayscale = true
    if (ops.sharpen && !bw) s.sharpen = ops.sharpen
    const after = clean(s)
    return { after, changed: strip(clean(before)) !== strip(after) }
  }

  const imgs = new Map()
  function loadImage(fileId, sid) {
    if (!imgs.has(sid)) {
      imgs.set(
        sid,
        new Promise((resolve, reject) => {
          const im = new Image()
          im.onload = () => resolve(im)
          im.onerror = () => {
            imgs.delete(sid)
            reject(err('network', 'download_failed', '取不到原图'))
          }
          im.src = `/shell/img/original/${fileId}/${sid}`
        }),
      )
    }
    return imgs.get(sid)
  }
  /**
   * 按参数画：旋转 → 纠斜（绕中心，补白）→ 弯曲矫正（M14）→ 擦除 → 裁掉 / 涂白，缩放到 scaleFor(输出宽, 高)。先画旋转、纠斜之后的
   * 整张（缩放后），弯曲矫正、擦除在它上面做，再裁。
   */
  function render(im, s, scaleFor) {
    const W0 = im.naturalWidth
    const H0 = im.naturalHeight
    const rot = s.rotate || 0
    const { w: FW, h: FH } = rotSize(W0, H0, rot)
    const angle = s.deskew ? s.deskew.angle : 0
    const crop = s.crop
    const cut = crop && crop.mode === 'cut'
    const outW = cut ? crop.w : FW
    const outH = cut ? crop.h : FH
    const k = scaleFor(outW, outH)
    const full = document.createElement('canvas')
    full.width = Math.max(1, Math.round(FW * k))
    full.height = Math.max(1, Math.round(FH * k))
    const g = full.getContext('2d')
    g.fillStyle = '#fff'
    g.fillRect(0, 0, full.width, full.height)
    g.save()
    g.scale(k, k)
    g.translate(FW / 2, FH / 2)
    g.rotate(((rot + angle) * Math.PI) / 180)
    g.drawImage(im, -W0 / 2, -H0 / 2)
    g.restore()
    if (s.dewarp) window.__mockDewarp(full, s.dewarp)
    g.save()
    g.scale(k, k)
    window.__mockErase(g, s.erase)
    g.restore()
    if (!cut) {
      if (crop && crop.mode === 'fill') {
        g.fillStyle = '#fff'
        const [x, y, w, h] = [crop.x * k, crop.y * k, crop.w * k, crop.h * k]
        g.fillRect(0, 0, full.width, y)
        g.fillRect(0, y + h, full.width, full.height - y - h)
        g.fillRect(0, y, x, h)
        g.fillRect(x + w, y, full.width - x - w, h)
      }
      return { canvas: full, FW, FH, outW, outH }
    }
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(outW * k))
    canvas.height = Math.max(1, Math.round(outH * k))
    const c = canvas.getContext('2d')
    c.fillStyle = '#fff'
    c.fillRect(0, 0, canvas.width, canvas.height)
    c.drawImage(full, crop.x * k, crop.y * k, crop.w * k, crop.h * k, 0, 0, canvas.width, canvas.height)
    return { canvas, FW, FH, outW, outH }
  }
  async function previewOf(fileId, base, s, beforeCrop = false) {
    const im = await loadImage(fileId, base.snapshot_id)
    const r = render(im, s, (w, h) => Math.min(1, 900 / Math.max(w, h)))
    const t = beforeCrop ? null : window.__mockCleanup(r.canvas, s)
    const bw = !!s.binarize || base.color_mode === 'bw'
    const gray = !!s.grayscale && base.color_mode === 'color'
    return {
      url: r.canvas.toDataURL('image/jpeg', 0.8),
      width: r.canvas.width,
      height: r.canvas.height,
      full_width: r.FW,
      full_height: r.FH,
      output_width: r.outW,
      output_height: r.outH,
      // 黑白的结果存 TIFF G4（M14）。
      format: bw ? 'tiff' : base.mime_type === 'image/jpeg' ? 'jpeg' : base.mime_type === 'image/tiff' ? 'tiff' : 'png',
      color_mode: bw ? 'bw' : gray ? 'gray' : (base.color_mode ?? 'color'),
      dpi: base.dpi,
      binarize_threshold: s.binarize ? t : null,
      cached: true,
      load_ms: 0,
      render_ms: 20,
      encode_ms: 5,
      elapsed_ms: 25,
    }
  }
  const toBlob = (canvas, type, q) => new Promise((r) => canvas.toBlob(r, type, q))
  const hex = (buf) => [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, '0')).join('')

  /** 生成、上传 edit：返回 server 的 {status, body}。 */
  async function upload(fileId, base, cur, s, batchId) {
    const im = await loadImage(fileId, base.snapshot_id)
    const r = render(im, s, () => 1)
    window.__mockCleanup(r.canvas, s)
    const png = new Uint8Array(await (await toBlob(r.canvas, 'image/png')).arrayBuffer())
    const cover = document.createElement('canvas')
    const ck = Math.min(1, 400 / Math.max(r.canvas.width, r.canvas.height))
    cover.width = Math.max(1, Math.round(r.canvas.width * ck))
    cover.height = Math.max(1, Math.round(r.canvas.height * ck))
    cover.getContext('2d').drawImage(r.canvas, 0, 0, cover.width, cover.height)
    const coverBlob = await toBlob(cover, 'image/jpeg', 0.75)
    const form = new FormData()
    form.append('expected_version_no', String(cur.version_no))
    form.append('edit_ops', JSON.stringify({ engine: 'doclite-client/1', settings: s, batch_id: batchId }))
    form.append('content_sha256', hex(await crypto.subtle.digest('SHA-256', png)))
    form.append('cover', coverBlob, 'cover.jpg')
    form.append('file', new Blob([png], { type: 'application/octet-stream' }), 'v.png')
    const res = await fetch(`/api/files/${fileId}/edit`, { method: 'POST', body: form })
    return { status: res.status, body: await res.json().catch(() => ({})) }
  }

  // ---- 执行和撤销（定时器推进，同时最多 2 页） ----

  const active = new Set()
  function pump(b) {
    if (b !== batches.at(-1)) return
    if (b.state === 'running') {
      while (active.size < 2) {
        const p = b.pages.find((x) => x.state === 'pending')
        if (!p) break
        active.add(p.file_id)
        p.state = 'processing'
        p.updated_at = Date.now()
        emit(b, p)
        void processPage(b, p)
      }
      if (!active.size && !b.pages.some((x) => x.state === 'pending')) {
        b.state = 'finished'
        b.finished_at = Date.now()
        emit(b, null)
      }
    } else if (b.state === 'undoing') {
      while (active.size < 2) {
        const p = b.pages.find((x) => x.state === 'done' && (x.undo === null || x.undo === 'failed') && !x._undoTried)
        if (!p) break
        active.add(p.file_id)
        p._undoTried = true
        void undoPage(b, p)
      }
      if (!active.size && !b.pages.some((x) => x.state === 'done' && (x.undo === null || (x.undo === 'failed' && !x._undoTried)))) {
        b.state = 'undone'
        b.undone_at = Date.now()
        for (const x of b.pages) delete x._undoTried
        emit(b, null)
      }
    }
  }

  async function processPage(b, p) {
    await wait(STEP)
    try {
      const outcome = (cfg.outcomes ?? {})[p.file_id]
      mock.attempts[p.file_id] = (mock.attempts[p.file_id] ?? 0) + 1
      const list = await snapshots(p.file_id)
      if (!list) Object.assign(p, { state: 'skipped', reason: 'deleted' })
      else {
        const { cur, base } = baseOf(list)
        p.before = { snapshot_id: cur.snapshot_id, version_no: cur.version_no }
        const failNow = outcome === 'fail' || (outcome === 'fail_once' && mock.attempts[p.file_id] === 1)
        if (failNow) Object.assign(p, { state: 'failed', error: { code: 'network', message: '无法连接服务器（截图模拟）' } })
        else if (outcome && outcome !== 'fail_once') Object.assign(p, { state: 'skipped', reason: outcome })
        else {
          const m = merge(p.file_id, base, settingsOf(cur), b.ops)
          if (!m.changed) Object.assign(p, { state: 'skipped', reason: 'unchanged' })
          else {
            const res = await upload(p.file_id, base, cur, m.after, b.batch_id)
            if (res.status === 201) Object.assign(p, { state: 'done', after: { snapshot_id: res.body.snapshot_id, version_no: res.body.version_no }, settings: m.after, error: null })
            else if (res.status === 409 && res.body.code === 'conflict') Object.assign(p, { state: 'skipped', reason: 'changed' })
            else if (res.status === 404) Object.assign(p, { state: 'skipped', reason: 'deleted' })
            else Object.assign(p, { state: 'failed', error: { code: res.body.code ?? 'internal', message: res.body.message ?? `HTTP ${res.status}` } })
          }
        }
      }
    } catch (e) {
      Object.assign(p, { state: 'failed', error: { code: e?.code ?? 'internal', message: String(e?.message ?? e) } })
    }
    p.updated_at = Date.now()
    active.delete(p.file_id)
    emit(b, p)
    pump(b)
  }

  async function undoPage(b, p) {
    await wait(STEP / 2)
    try {
      const outcome = (cfg.undoOutcomes ?? {})[p.file_id]
      mock.undoAttempts[p.file_id] = (mock.undoAttempts[p.file_id] ?? 0) + 1
      if (outcome === 'fail' || (outcome === 'fail_once' && mock.undoAttempts[p.file_id] === 1)) p.undo = 'failed'
      else {
        const res = await fetch(`/api/files/${p.file_id}/restore`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ snapshot_id: p.before.snapshot_id, expected_version_no: p.after.version_no }),
        })
        const body = await res.json().catch(() => ({}))
        if (res.status === 201) Object.assign(p, { undo: 'done', error: null })
        else if (res.status === 404 || (res.status === 409 && body.code === 'conflict')) p.undo = 'skipped'
        else Object.assign(p, { undo: 'failed', error: { code: body.code ?? 'internal', message: body.message ?? `HTTP ${res.status}` } })
      }
      if (p.undo === 'failed' && !p.error) p.error = { code: 'network', message: '无法连接服务器（截图模拟）' }
    } catch (e) {
      Object.assign(p, { undo: 'failed', error: { code: 'internal', message: String(e?.message ?? e) } })
    }
    p.updated_at = Date.now()
    active.delete(p.file_id)
    emit(b, p)
    pump(b)
  }

  let previewSeq = 0
  const commands = {
    async imageedit_detect(args) {
      if (!Array.isArray(args.detect) || !args.detect.length) throw err('invalid_request', 'invalid_settings', 'detect 至少一项')
      const list = await snapshots(args.fileId)
      const snap = list && snapsCache.get(args.snapshotId)
      if (!snap) throw err('invalid_request', 'not_found', '这一版不在客户端的来源记录里')
      await wait(cfg.detectMs ?? 250)
      // 测出方向时别的项按测出的方向测（同壳）。
      const orient = args.detect.includes('orient') ? { rotate: orientFor(args.fileId) } : null
      const rot = orient?.rotate ?? (args.settings?.rotate || 0)
      const { w, h } = rotSize(snap.width_px, snap.height_px, rot)
      const angle = args.detect.includes('deskew') ? angleFor(args.fileId) : null
      // 弯曲按测出的（或 settings 里的）方向、纠斜测（同壳；|角度| < 0.3 当 0）。
      const useAngle = angle !== null && Math.abs(angle) >= 0.3 ? angle : args.detect.includes('deskew') ? 0 : (args.settings?.deskew?.angle ?? 0)
      return {
        orient,
        deskew: args.detect.includes('deskew') ? { angle } : null,
        dewarp: args.detect.includes('dewarp') ? { grid: dewarpFor(args.fileId, rot, useAngle) } : null,
        crop: args.detect.includes('crop') ? cropFor(args.fileId, snap, rot) : null,
        holes: args.detect.includes('holes') ? holesFor(args.fileId, snap, rot) : null,
        full_width: w,
        full_height: h,
        elapsed_ms: 250,
      }
    },
    async imageedit_batch_preview(args) {
      const my = ++previewSeq
      const ops = args.ops ?? {}
      if (!Object.keys(ops).length) throw err('invalid_request', 'invalid_settings', '至少开一项')
      checkCleanup(ops)
      const list = await snapshots(args.fileId)
      if (!list) throw err('invalid_request', 'not_found', '这一页已不存在')
      const { cur, base } = baseOf(list)
      const before = settingsOf(cur)
      const m = merge(args.fileId, base, before, ops)
      await wait(200)
      const [pb, pa] = [await previewOf(args.fileId, base, before), await previewOf(args.fileId, base, m.after)]
      if (my !== previewSeq) throw err('invalid_request', 'superseded', '有更新的预览请求')
      return { file_id: args.fileId, version_no: cur.version_no, changed: m.changed, settings_before: before, settings_after: m.after, before: pb, after: pa, elapsed_ms: 200 }
    },
    imageedit_batch_start(args) {
      const ops = args.ops ?? {}
      if (!Object.keys(ops).length) throw err('invalid_request', 'invalid_settings', '至少开一项')
      checkCleanup(ops)
      const ids = args.fileIds ?? []
      if (!ids.length || ids.length > 2000 || new Set(ids).size !== ids.length) throw err('invalid_request', undefined, 'fileIds 要 1–2000 个、不重复')
      if (batches.some((b) => b.state === 'running' || b.state === 'undoing')) throw err('invalid_request', 'busy', '已经有一批在处理')
      const now = Date.now()
      const b = {
        batch_id: crypto.randomUUID(),
        project_id: args.projectId,
        server_url: shell.serverUrl,
        label: args.label,
        ops,
        state: 'running',
        paused_reason: null,
        created_at: now,
        finished_at: null,
        undone_at: null,
        pages: ids.map((id) => ({ file_id: id, state: 'pending', before: null, after: null, settings: null, reason: null, error: null, undo: null, updated_at: now })),
      }
      batches.push(b)
      if (batches.length > 20) batches.shift()
      save()
      setTimeout(() => {
        emit(b, null)
        pump(b)
      }, 0)
      return view(b, false)
    },
    imageedit_batch_status(args) {
      const list = batches.filter((b) => b.project_id === args.projectId && b.server_url === shell.serverUrl)
      const b = list.at(-1)
      return b ? view(b, !!args.pages) : null
    },
    imageedit_batch_pause(args) {
      const b = find(args.batchId)
      if (b.state === 'running') b.state = 'paused'
      else if (b.state === 'undoing') b.state = 'undo_paused'
      else throw err('invalid_request', 'invalid_state', '这一批没在处理')
      b.paused_reason = 'user'
      emit(b, null)
      return view(b, false)
    },
    imageedit_batch_resume(args) {
      const b = find(args.batchId)
      if (b.state === 'undo_paused' || b.state === 'undoing' || b.state === 'undone') throw err('invalid_request', 'invalid_state', '撤销以后不能继续处理')
      if (b.state === 'running') return view(b, false)
      if (b.state === 'finished' && !args.retryFailed) throw err('invalid_request', 'invalid_state', '这一批已经做完了')
      if (args.retryFailed) {
        for (const p of b.pages) {
          if (p.state === 'failed') {
            Object.assign(p, { state: 'pending', error: null, updated_at: Date.now() })
            emit(b, p)
          }
        }
      }
      b.state = 'running'
      b.paused_reason = null
      b.finished_at = null
      setTimeout(() => {
        emit(b, null)
        pump(b)
      }, 0)
      return view(b, false)
    },
    imageedit_batch_undo(args) {
      const b = find(args.batchId)
      if (!['paused', 'finished', 'undo_paused', 'undone'].includes(b.state)) throw err('invalid_request', 'invalid_state', '这一批正在处理，先暂停再撤销')
      if (b.state === 'undone' && !b.pages.some((p) => p.undo === 'failed')) throw err('invalid_request', 'invalid_state', '已经撤销过了')
      b.state = 'undoing'
      b.paused_reason = null
      setTimeout(() => {
        emit(b, null)
        pump(b)
      }, 0)
      return view(b, false)
    },
  }
  // 修图窗口的预览：脚本没给时用这里的（canvas 按参数画）。
  commands.imageedit_preview = async (args) => {
    const list = await snapshots(args.fileId)
    const snap = list && snapsCache.get(args.snapshotId)
    if (!snap) throw err('invalid_request', 'not_found', '这一版不在客户端的来源记录里')
    const s = { ...(args.settings ?? {}) }
    checkCleanup(s)
    if (args.beforeCrop) {
      delete s.crop
      delete s.erase
    }
    return previewOf(args.fileId, snap, s, !!args.beforeCrop)
  }
  for (const [name, fn] of Object.entries(commands)) {
    if (name === 'imageedit_preview' && shell.commands[name]) continue
    shell.commands[name] = fn
  }
}
