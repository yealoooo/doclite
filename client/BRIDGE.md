# 界面（web）和客户端的约定（桥）

web（界面）和 client（桌面客户端，壳）是两个独立的模块（requirements 1.3），代码上互不依赖。客户端打包时嵌入某个版本的 web 产物包（[界面从哪来](#界面从哪来)），两边之间只有两样约定：

- **HTTP 接口**：界面经壳调 server 的 `/api`（requirements 第 8 节），壳只代理，不改内容；
- **这份文档**：界面能调壳的哪些命令、收哪些事件、用哪些地址，以及双方各自要遵守的规则。

改了这里的任何一项，两边要一起看。新增功能按[兼容规则](#兼容规则)加能力，不要改已有命令的意思。

## 目录

1. [界面从哪来](#界面从哪来)
2. [界面要遵守的](#界面要遵守的)
3. [调用方式](#调用方式)
4. [桥的白名单](#桥的白名单)
5. [能力](#能力)
6. [命令](#命令)
7. [事件](#事件)
8. [流](#流)
9. [取图地址](#取图地址)
10. [客户端自带的页面](#客户端自带的页面)
11. [兼容规则](#兼容规则)
12. [信任边界](#信任边界)
13. [自检用的命令](#自检用的命令)

## 界面从哪来

**界面随客户端打包，版本跟客户端走**（requirements 1.3，参照 Element）。web 构建出带版本号的产物包（`npm run release` → `web/release/doclite-web-<版本>.tar.gz`，包里是 `manifest.json` 和 `dist/`）；客户端用 `client/WEB_VERSION` 记要用的 web 版本，打包时取这个产物包（`DOCLITE_WEB_ARTIFACT` 指定的文件，没给就找 `../web/release/doclite-web-<WEB_VERSION>.tar.gz`），核对清单里的版本后嵌进可执行文件（`cmd/webartifact`）。客户端不读 web 的源码；拆仓库以后改成从发布地址下载这个包。改界面要升级客户端。

客户端里配置的"服务器地址"是 **server 的接口地址**（本地开发是 `http://127.0.0.1:9080`）：客户端只经它访问 `/api`，不依赖网页服务。

WebView 里页面的地址是壳的资产服务器（macOS `wails://localhost`，Windows `http://wails.localhost`），按路径分：

| 路径 | 谁处理 |
|---|---|
| `/wails/` | Wails 自己：运行时 `/wails/runtime.js`、命令调用 `/wails/runtime`（先过[白名单](#桥的白名单)）、流、事件。其余 `/wails/` 地址 404 |
| `/shell/img/` | 取图、本机图片缓存、切块（[取图地址](#取图地址)） |
| `/shell/` | [客户端自带的页面](#客户端自带的页面)：启动关口、连接服务器、连不上、需要升级、不能打开界面 |
| `/api/` | 404。界面的接口请求一律走命令 `api_fetch` 和流 `doclite.api_stream`，由壳的会话代理带上 Cookie 和客户端头 |
| 其余 | 嵌入的界面（web 产物的 `dist/`）；没有扩展名的路径回退到 `index.html` |

启动时窗口先打开 `/shell/`（客户端的关口页）：没配置地址就停在连接页；探测（`check_server`）连不上、版本过低就停在对应的页；都没问题才 `location.replace('/')` 进界面。

**开发构建**（不带 production 标签，`wails3 task build:dev`）设了 `FRONTEND_DEVSERVER_URL` 时，"其余"由 Wails 转给 vite 的开发服务器（热更新，页面地址带 vite 的端口，CSP 另外放行本机的 WebSocket）。正式构建（`wails3 package`）只用嵌入的产物，不认这个环境变量。

## 界面要遵守的

- **入口**：`dist/index.html`；前端路由（没有扩展名的路径）由壳回退到它；
- **CSP**（壳加，界面不能放宽）：`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-src 'none'`。所以：没有内联脚本和 `eval`，不引用外部资源，不能直连 server 或存储，不能用 iframe；
- **不能离开资产服务器**：导航到别的地址会被拦下（macOS 已有，Windows 在 M8）。下载、外部链接用命令 `open_external` 交给系统浏览器；
- **判断在不在壳里**：`location.protocol === 'wails:'` 或 `location.hostname === 'wails.localhost'`；在壳里用到本机功能一律按[能力](#能力)判断；
- **运行时**：在壳里用 `import('/wails/runtime.js')`（壳给的，和壳里的 Wails 同一个版本），web 不打包 Wails 的运行时；浏览器里不加载。只用 `Call.ByName`（以及它自带的取消）、`Events.On`、`JSONStream`，运行时的其他对象在壳里被拦下；
- 界面不改壳的设置，换服务器地址要去客户端自带的页面（`/shell/?edit`）。

## 调用方式

壳只绑定了一个方法，按命令名分发：

```js
const rt = await import('/wails/runtime.js')
const result = await rt.Call.ByName('doclite/client/internal/shell.Bridge.Invoke', '命令名', { /* 参数 */ })
```

- 参数是 JSON 对象，键名照下面的表；没有参数的传 `{}`；
- 没有结果的命令交回 JSON 的 `null`（不是 `{}`：Wails 会把 Go 的 nil 写成 `{}`，`Bridge.Invoke` 在出口换成 `null`，M17-8）；
- **命名：参数 camelCase，结果和事件的数据 snake_case**（沿用上一版，新命令照此）；
- 失败时运行时抛出 `RuntimeError`，壳给的错误在它的 `cause` 里：`{kind, message}`。`message` 是给人看的中文，可以直接提示；
  有的命令另给 `code`（更细的错误码，界面按它给特定的提示，见各命令；没有时不带。M12-2 起，目前只有修图的命令）；
- `kind`：

| kind | 意思 |
|---|---|
| `invalid_request` | 参数不对、不允许（例如路径不在 `/api/` 下、地址格式不对、用户在确认框里取消了） |
| `not_configured` | 还没配置服务器地址 |
| `network` | 连不上 server、超时、连接中断 |
| `internal` | 壳内部出错（本机文件读写、队列库打不开等）。`message` 只有一句概括，带本机路径的细节只写进客户端日志 |
| `unsupported` | **这个客户端没有这个命令**（比界面旧），界面隐藏相应功能或提示升级客户端 |

## 桥的白名单

Wails 的运行时在 `POST /wails/runtime` 上不只有绑定方法，还有 Browser.OpenURL、Clipboard、Dialog、Window、Application.Quit 等对象，而且 Wails 不看请求方法、请求体为空时从查询串取参数。壳在 Wails 之前收紧（`internal/shell/runtimeguard.go`）：

- 只许 `POST`、`Content-Type: application/json`、不带查询串、请求体非空；
- 请求体按 Wails 自己的结构解析（同样的 Go 结构体和 `encoding/json`：重复的键以最后一个为准，键名不分大小写，和 Wails 看到的一致），只放行：
  - `Call`（object 0）的 CallBinding（method 0），`methodName` 是 `doclite/client/internal/shell.Bridge.Invoke`——所有命令都走它；
  - `CancelCall`（object 10，method 0）——运行时取消一个还在进行的调用；
  - `Window`（object 6）的 `FilesDropped`（method 50，M17-10）——文件拖进窗口时运行时把路径和落点交回壳；
- 运行时把超过 512 KB 的请求体分块发（`x-wails-chunk-id`、`-index`、`-total`）：壳先把各块收齐拼好再按上面校验，放行时当作一个普通请求交给 Wails；
- 其余一律 403（日志里记一条"拦下了不在白名单里的运行时调用"）。`--smoke` 的 `runtime_guard` 一步在打包的客户端里核对（页面自己发带查询串的 GET、text/plain、System.Environment、别的绑定方法，都要 403）。

运行时另有一条不经 HTTP 的消息通道（macOS 的 `webkit.messageHandlers`、Windows 的 `chrome.webview.postMessage`），Wails 只认窗口拖动、改大小、`wails:runtime:ready` 几种消息（壳没有打开 `AllowSimpleEventEmit`），碰不到命令和本机功能。

## 能力

`shell_info` 的 `capabilities` 列出这个客户端有哪些功能。同一份 web 代码在浏览器里、在嵌入它的不同版本的客户端里都要能跑，所以界面按能力决定显示哪些本机功能：没有的隐藏，或者在用到时提示"请升级客户端"，不报错。界面已经知道没有的能力，对应的命令不发出去（web 的 `lib/wails.ts` 直接当 `unsupported` 处理）。

| 能力 | 命令 | 事件、流、地址 |
|---|---|---|
| `api` | `api_fetch` | 流 `doclite.api_stream` |
| `server` | `probe_server`、`check_server`、`set_server` | |
| `pages` | | 客户端自带的页面 `/shell/`、`/shell/?edit`、`/shell/?upgrade` |
| `external` | `open_external` | |
| `tray` | `tray_status` | `tray:error` |
| `upload` | `upload_status`、`upload_recent`、`upload_retry_failed`、`upload_resume`、`pick_and_enqueue_upload`、`hotfolder_status`、`hotfolder_pick_dir`、`hotfolder_set`、`hotfolder_start`、`hotfolder_pause` | `upload:*`、`hotfolder:state` |
| `rescan` | `pick_and_rescan` | `rescan:progress` |
| `images` | `cache_stats`、`cache_clear`、`cache_set_limit`、`prepare_tiles` | 取图地址 `/shell/img/…` |
| `settings` | `local_dirs`、`open_local_dir` | `tray:open-settings` |
| `imageops` | `imageops_*`（M17：操作列表、本机图片、存成新文件、写到本机） | 沿用 `imageedit` 的两个事件，缩略图地址 `/shell/img/local/` |
| `imageops2` | `imageops_models`；`imageops` 的操作和 settings 多了 `seal`（印章增强）、`text_enhance`（文字增强）（M18） | |
| `imageops3` | `imageops_seals`；印章增强、文字增强用服务端找的章框（M19-6：预览结果有 `unavailable`、`BatchPage` 有 `unavailable`，见"图像处理的操作"） | |
| `imageops4` | 没有新命令：认 settings 的 `photos`（照片框，背景白化、去噪点保住照片，二值化在框里用误差扩散的点（M21-4），框由服务端找）；合成时去书脊阴影找不到给 `nothing`（M21-3，见"图像处理的操作"的"合成""找照片"） | |
| `imageops5` | `imageops_history`、`imageops_compare`、`imageops_diff`：版本对比（M22-2，见"版本对比"） | |
| `imageops6` | 没有新命令：局部处理（M22-3）——认 settings 的 `areas`（框选的框）、最多 10 个 `photos`；`despeckle`、`text_enhance`、`sharpen`、`adjust` 可以带 `boxes`（框选），新操作 `photo_boxes`、`seal_boxes`（手画、删照片框和章框）；预览结果带 `boxes`（现有的框在图上的位置），见"图像处理的操作"的"局部处理" | |
| `imageedit` | `imageedit_preview`、`imageedit_save`、`imageedit_detect`、`imageedit_batch_*` | `imageedit:progress`、`imageedit:batch`，预览图地址 `/shell/img/edit/<n>.jpg` |
| `smoke` | `smoke_*`（只在 `--smoke` 时有） | |

0.2.0（第一个按能力协商的客户端）有上面除 `settings`、`imageedit`、`smoke` 以外的全部能力；`settings` 是 M7-11（客户端的设置页）加的，
`imageedit` 是 M12-2（修图）加的，M12-4 加了自动检测和批量的命令，M13、M14 加了 settings、检测、BatchOps 的几项（同一项能力；M12、M13、M14 之间的客户端没发出去过，界面不为它们做兼容）。`imageops2` 是 M18 加的：没有这项能力的客户端不认 `seal`、`text_enhance`（`invalid_ops` / `invalid_settings`），界面不显示这两个按钮。`imageops3` 是 M19-6 加的：有它的客户端找印章要连服务端（印章增强只加深服务端找到的章框里的），界面按 `imageops_seals` 和来源决定印章增强能不能点；没有它的客户端（M18、M19-1～M19-5）印章增强照 M18 按颜色，界面照 M18 显示。`imageops4` 是 M21-3 加的：有它的客户端合成背景白化（M21-4 起还有二值化）时找照片框（记进 `photos`），
去书脊阴影在这一页上找不到时结果是 `nothing`（界面提示"这一页没找到书脊阴影"）；没有它的客户端去书脊阴影总是 `applied`，界面不用为它另做什么（`nothing` 的提示按操作的种类给，
旧客户端不给出就不会出现）。`imageops5` 是 M22-2 加的（版本对比的三个命令），没有它界面的对比照旧只有并排和同位切换。`imageops6` 是 M22-3 加的（局部处理）：没有它的客户端不认 `areas`、多于 4 个的 `photos`、带 `boxes` 的那四种操作和 `photo_boxes`、`seal_boxes`（`invalid_settings` / `invalid_ops`），界面不显示"整页 / 框选"、改照片框、改章框。`shell_info` 本身不属于任何能力，总是有。

## 命令

### 基础

| 命令 | 参数 | 结果 | 说明 |
|---|---|---|---|
| `shell_info` | 无 | `ShellInfo` | 见下 |
| `probe_server` | `{url}` | `ProbeResult` | 探测一个还没保存的地址（规整成 origin：没写协议按 http，只许 http、https，不能带用户名、路径、查询串）。格式不对 `invalid_request` |
| `check_server` | 无 | `ProbeResult` | 探测已配置的地址；没配置 `not_configured` |
| `set_server` | `{url}` | 规整后的地址（字符串） | 保存地址。**已经配置过、要改成别的地址时，壳先弹系统确认框**（"从 A 改为 B"，默认按钮是"取消"），用户取消时 `invalid_request`"已取消，服务器地址没有改"；首次配置、地址没变、`--smoke` 时不弹。地址变了：清空会话（Cookie 罐），图片缓存的来源记录、上传队列按服务器隔离各自重来 |
| `open_external` | `{url}` | `null` | 用系统浏览器打开：只许 http、https，不能带用户名密码，≤ 16 KB，没有空白和控制字符 |

`ShellInfo`：

```ts
{
  version: string              // 客户端的版本（client/VERSION），也就是 X-Client-Version
  web_version: string | null   // 嵌入的界面的版本（web 产物包的清单，client/WEB_VERSION），没嵌入界面时 null
  server_url: string | null    // 已配置的地址（server 的接口地址），没配置时 null
  data_dir: string             // 本机数据目录（只用来显示）
  platform: string             // macos、windows……
  arch?: string                // 处理器架构 amd64、arm64……（M7-11 起有）
  os_version?: string | null   // 系统的名字和版本，例如 "Windows 10 Pro 2009 (Build: 19045)"、"MacOS 15.6"；取不到时 null（M7-11 起有）
  smoke: boolean               // 在跑 --smoke
  capabilities: string[]       // 见"能力"；不认识的忽略
}
```

`ProbeResult`：`GET /api/health` 要 200 和 `{status, version}`（只要它通就算连得上）；再查 `GET /api/shell/latest`（最低、最新版本和下载地址，server 没有这个接口时 404，跳过）；最后用**不带会话**的 `GET /api/me` 问 server 收不收这个客户端版本——server 的版本检查在所有 `/api`（health、shell 除外）最外层、鉴权之前，版本过低回 426 `client_upgrade_required`（details 带最低版本、最新版本、下载地址），收的话是 401。

```ts
{
  server_url: string
  reachable: boolean           // /api/health 通
  error: string | null         // 连不上时给人看的原因
  server_version: string | null
  min_version: string | null   // 来自 /api/shell/latest，没有时用 426 的 details
  latest_version: string | null
  download_url: string | null
  client_version: string
  upgrade_required: boolean    // 客户端版本低于 min_version，或 /api/me 回 426
}
```

### 会话代理

`api_fetch {req}` → `{status, headers, body}`：

```ts
req = {
  method: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  path: string                 // 以 /api/ 开头，不带查询串；不能有 .、..、空段、%2e、%2f、%5c、%00
  query: [string, string][]    // 查询参数，顺序保留
  headers: Record<string, string>  // 只能是 accept、content-type、if-match、if-none-match、last-event-id
  body?: string                // ≤ 16 MB（上传原图走上传队列，不经这里）
}
// 响应：status 照常（4xx、5xx 不算命令失败）；headers 只有 content-type、content-disposition、etag、
// last-modified、cache-control、retry-after（名字小写）；body 是文本，≤ 64 MB。不跟随跳转。
```

只能访问已配置地址上 `/api/` 下的路径。壳加 `X-Client-Type: desktop`、`X-Client-Version` 和会话 Cookie；页面拿不到 `Set-Cookie`。`POST /api/auth/logout`（不论结果）清空 Cookie 罐。连不上、超时是 `network`。

### 上传队列、热文件夹（能力 `upload`）

| 命令 | 参数 | 结果 |
|---|---|---|
| `upload_status` | 无 | `QueueStatus` |
| `upload_recent` | `{limit, status: ItemStatus[] \| null}` | `QueueItem[]`（最近的，新的在前） |
| `upload_retry_failed` | `{ids: number[] \| null}`（null 表示全部失败的） | 重试了几个（number） |
| `upload_resume` | 无 | `QueueStatus`（401、426 暂停后手动再试） |
| `pick_and_enqueue_upload` | `{folderId, mode: 'files' \| 'folder'}` | `{cancelled, added: number[], skipped: {path, reason}[]}` |
| `hotfolder_status` | 无 | `HotFolderStatus` |
| `hotfolder_pick_dir` | 无 | 选的目录（字符串），取消时 `null` |
| `hotfolder_set` | `{watchDir, targetFolderId}` | `HotFolderStatus` |
| `hotfolder_start`、`hotfolder_pause` | 无 | `HotFolderStatus` |

- 本机的文件和目录**只能由用户在系统对话框里选**：`pick_and_enqueue_upload` 自己弹对话框，页面给不了路径；`hotfolder_set` 的 `watchDir` 只接受 `hotfolder_pick_dir` 选过的目录或者现有配置里的目录；
- `folderId`、`targetFolderId` 是服务器上的文件夹 id（UUID），传到已配置的服务器；
- 类型（字段和 web 的 `web/src/lib/scan-queue.ts` 一致）：
  - `ItemStatus`：`waiting`、`queued`、`uploading`、`done`、`duplicate`、`failed`；
  - `QueueStatus`：`{server_url, paused: {reason: 'auth_required' | 'upgrade_required', message, details, since} | null, paused_sources: string[], stats: {waiting, queued, uploading, done, duplicate, failed, retrying, total}, running}`；
  - `QueueItem`：`{id, source, server_url, local_path, file_name, rel_dir, target_folder_id, folder_id, size, mtime_ns, sha256, status, attempts, next_attempt_at, file_id, server_file_name, sort_no, cover_status: 'included' | 'not_generated' | 'rejected' | null, cover_reason, error_code, error_message, warnings: string[], duplicate_of: {file_id?, folder_path?, file_name?} | null, created_at, updated_at, finished_at}`（时间是 Unix 毫秒）；
  - `HotFolderStatus`：`{config: {watch_dir, target_folder_id, server_url, scan_interval_secs, running} | null, running, watching, error, last_scan_at, scans}`。`config.running` 是"壳重启后自动开始"（Go 里叫 `AutoStart`，JSON 沿用旧名）；外面的 `running` 是现在在不在运行。`config.scan_interval_secs` 总是 15：目录事件不可用（`watching` 为 false）时每 15 秒全量扫描一次（有目录事件时只重新列出有变化的目录，另外每 60 秒全量扫描兜底）。

### 重扫件（能力 `rescan`）

`pick_and_rescan {fileId}` → `RescanOutcome`：系统对话框选一个文件 → 查文件尾 → 算 sha → 封面 → `POST /api/files/{fileId}/rescan`，同步返回；同时只做一个。

```ts
{
  cancelled: boolean
  local_name: string | null
  size: number | null
  sha256: string | null
  cover: { status: 'included' | 'not_generated' | 'rejected', reason: string | null, ms: number | null } | null
  attempts: number
  result: object | null        // server 的重扫响应
  error: { status, code, message, details } | null   // server 拒绝时
  elapsed_ms: number
}
```

### 托盘（能力 `tray`）

`tray_status` → `{created, error, close_to_tray, tooltip, status_line, counts_line, toggle: 'pause' | 'start' | 'unavailable', close_check: {ok, error} | null}`。

### 图片缓存和切块（能力 `images`）

| 命令 | 参数 | 结果 |
|---|---|---|
| `cache_stats` | 无 | `{dir, available, error, total_bytes, file_count, limit_bytes, projects: [{project_id, total_bytes, file_count, cover_count, original_count, tiles_count}], counters: {hits, misses, downloads, download_bytes, rejected, errors, tilings, tiling_failures}}` |
| `cache_clear` | `{projectId: string \| null}`（null 表示全部） | `{removed_files, removed_bytes, failed_files}` |
| `cache_set_limit` | `{limitBytes}`（100 MB 到 1 TB） | 同 `cache_stats` |
| `prepare_tiles` | `{fileId, snapshotId}` | `{status: 'ready' \| 'generating' \| 'queued' \| 'failed', code, message}`；不在来源记录里 `invalid_request` |

### 修图（能力 `imageedit`）

requirements 5.12：壳用 Go 解码原图、按参数处理、编码，作为这一页的新版本上传；页面只给参数、看预览。算法在
`imaging/imageedit`（共用模块 imaging，纯 Go，不加依赖；M19-1 从 `client/internal/` 挪过去），解码和封面、切块同一套
（`imaging/imgdecode`、`internal/tiles`）。

| 命令 | 参数 | 结果 |
|---|---|---|
| `imageedit_preview` | `{fileId, snapshotId, settings, beforeCrop?}` | `EditPreview` |
| `imageedit_save` | `{fileId, snapshotId, expectedVersionNo, settings, batchId?}` | `EditSaveOutcome` |

- `snapshotId` 是**原图**的快照（当前版本的 `base_snapshot_id`；为空时就是当前版本自己）。每次都从原图按全部参数生成，
  不在上一版修过的图上叠加。快照要在来源记录里（同[取图地址](#取图地址)：图片信息先经 batch 或 snapshots 取得），否则
  `invalid_request`、code `not_found`；
- `settings` 是 edit_ops 的 settings，按固定顺序生效：旋转 → 纠斜 → 弯曲矫正 → 擦除 → 裁剪 / 涂白 → 书脊阴影 → 去噪点 → 背景白化 →
  印章增强 → 文字增强 → 亮度对比度 → 灰度 → 锐化 → 二值化（去噪点、背景白化、二值化是 M12-5 加的，擦除、亮度对比度、灰度是 M13 加的，弯曲矫正、
  书脊阴影、锐化是 M14 加的，印章增强是 M18-4a 加的，文字增强是 M18-4b 加的；章框 `seals` 是 M19-3 加的，不是一步，是印章增强、文字增强用的数据；
  照片框 `photos` 是 M21-3 加的，同样不是一步，是背景白化、去噪点、二值化（M21-4）用的数据）：

  ```ts
  settings = {
    rotate?: 0 | 90 | 180 | 270                       // 顺时针，不写是 0
    deskew?: { angle: number, auto?: boolean } | null  // −15～15 度，正数顺时针（同 CSS 的 rotate）；绕画布中心转（双线性），
                                                       // 画布尺寸不变，转出去的角补白
    dewarp?: { cols: number, rows: number, dy: number[] } | null
                                                       // 弯曲矫正（M14）：把弯的文字行拉直。只上下挪像素、不左右挪，画布尺寸
                                                       // 不变，挪出图的地方补白。cols × rows 个网格点（cols 2–25、rows 2–25、
                                                       // cols × rows ≤ 200）均匀铺满旋转、纠斜之后的图（第一个点在左上角，最后
                                                       // 一个在右下角），dy 按行排（rows × cols 个整数，−1000～1000），是这个点上
                                                       // 下挪的距离，单位是图高的万分之一：生成的图上 (x, y) 取纠斜后的图上
                                                       // (x, y + D(x, y) × 图高 / 10000) 的像素（正数是从下面取，内容往上挪），
                                                       // D 在网格点之间平滑插值（方法见实现说明）。只由自动检测给出（detect 的
                                                       // dewarp），界面不改网格；dy 全是 0 同 null
    erase?: { x, y, w, h: number, auto?: boolean }[] | null
                                                       // 擦除（M13）：最多 30 个框，坐标系同 crop（全尺寸原图旋转、纠斜、弯曲矫正之后），
                                                       // 整数像素，要在图内、w、h > 0；可以重叠，可以在裁剪框外（裁掉后没影响）。
                                                       // 框里填成周围的纸色（不是纯白）。auto: true 是"找装订孔"找到的（只用来
                                                       // 显示；批量"去装订孔"只换掉 auto 的框）。空数组同 null
    crop?: { x, y, w, h: number, mode: 'cut' | 'fill', auto?: boolean } | null
                                                       // 整数像素，是全尺寸原图旋转、纠斜（、弯曲矫正）之后的坐标（full_width×full_height 里），
                                                       // 要在图内、w、h > 0；cut 裁掉框外，fill 框外涂白、尺寸不变
    spine?: boolean | null                             // 书脊阴影（M14）：靠近书脊发暗的一条（纸的一条边上，或两页摊开扫时的
                                                       // 中间、折页图纸中间的折缝）提亮到旁边纸面，字按同一比例提亮（不变浅成灰）；
                                                       // 阴影在哪儿、多宽每次从图上找（不记数值），找不到就不变；false 同 null；
                                                       // 1 位黑白的原图不做（开不开一样）。M21-3 起的找法、提亮见下面"书脊阴影"；
                                                       // M21-3（能力 imageops4）起合成时在预览上找一次，找不到的操作记 nothing、不写进参数
    despeckle?: 'small' | 'medium' | 'large' | null    // 去噪点：去掉孤立的小黑点，不碰文字笔画；点的大小按原图 DPI 换算
                                                       // （没有 DPI 按 300），各档的尺寸见下面"清理"；彩色图另去孤立的
                                                       // 黄褐色小斑（霉斑、锈斑，M21-3）
    whiten?: 'small' | 'medium' | 'large' | null       // 背景白化：发黄、发灰的纸面变白，字和红章（有颜色的）保持原色；纸色按局部
                                                       // 估计，阴影、一边亮一边暗、书脊旁变暗的也跟着变白（M18-4a）；
                                                       // 1 位黑白的原图不白化（开不开一样）
    seal?: 'small' | 'medium' | 'large' | null         // 印章增强（M18-4a）：比周围的纸更偏红（或蓝、紫）的像素提高饱和度、压暗，
                                                       // 淡章也加深；黑字、深灰、章压在字上的地方不动，不补画章的线条；没有 seals 时
                                                       // 红色的标题、蓝色的签字、照片里红蓝紫的部分也会加深，有 seals 时只加深框里的。
                                                       // 会改变原貌。只对彩色原图有效果
                                                       // （灰度、1 位黑白的原图开不开一样；开了二值化时也不起作用），各档见下面"印章增强"
    text_enhance?: 'small' | 'medium' | 'large' | null // 文字增强（M18-4b）：文字检测模型找到的文字行里，深色的笔画加深（淡字变清楚）；
                                                       // 文字行外、行里的纸面一个字节都不变，不加粗、不补画笔画。会改变原貌。
                                                       // 1 位黑白的原图开不开一样；要文字检测模型（这台电脑上推理库用不了时生成报
                                                       // model_unavailable，见"错误"），各档见下面"文字增强"
    seals?: { x, y, w, h: number }[] | null            // 章框（M19-3）：印章在哪，印章增强、文字增强共用（不放进 seal：只开文字增强也要用）。
                                                       // 坐标是原图按文件里的方向转正后的全尺寸像素（rotate 为 0 时的 full_width×
                                                       // full_height；不受 rotate、deskew、dewarp、crop 影响），整数，w、h > 0，
                                                       // 最多 20 个，超出图的部分不算。不写或 null = 没测过：照 M18 按颜色（印章增强
                                                       // 全图按颜色加深，文字增强印章色都不加深；M18 存的版本重放结果不变）；[] = 测过、
                                                       // 没有章：印章增强什么都不加深，文字增强把红字当普通的字加深；有框 = 印章增强只
                                                       // 加深框里的（背景白化"淡章不拉白"也只在框里），文字增强只有框里的印章色不加深、
                                                       // 框外的红字照常加深（色相不变）。和 erase 不同，[] 和 null 意思不一样。框由合成
                                                       // 操作时的印章检测找（见"图像处理的操作"的"合成"），界面不改框
    photos?: { x, y, w, h: number }[] | null           // 照片框（M21-3，能力 imageops4）：照片在哪，背景白化、去噪点、二值化用。坐标系、换算（旋转、
                                                       // 纠斜、弯曲矫正、裁剪）、校验同 seals，最多 4 个（能力 imageops6 起 10 个）。不写或 null = 没测过、[] = 测过没有照片：
                                                       // 两种结果一样（背景白化、去噪点、二值化照旧，和没有这一项时逐字节一样）；有框 = 背景白化在框里
                                                       // 不按框里的像素估纸色（用框外四周的纸色），框里只按这个纸色去掉发黄、深浅和颜色不变（不拉白；
                                                       // 和纸一样亮的照常白化，框里夹着的纸和框外一样白），
                                                       // 框外约 1 mm 逐渐过渡到照常白化；去噪点不改框里的像素；二值化（M21-4，自动、手动都是）在框里
                                                       // 用误差扩散的点表现深浅（不按阈值切成大块的黑白），框外照常。[] 照写（同 seals）。框由合成时
                                                       // 背景白化、二值化找照片得来（见"图像处理的操作"的"合成""找照片"）；能力 imageops6 起
                                                       // 界面可以手画、删（photo_boxes，见"局部处理"）。章框同样（seal_boxes）。
                                                       // 只有能力 imageops4 起的客户端认它：更早的客户端读到带 photos 的版本报 invalid_settings
                                                       // （这一页修不了），见"兼容规则"
    areas?: {                                          // 局部处理的框（M22-3，能力 imageops6）：这四种操作只处理框里的（见下面"局部处理"）。
      text_enhance?: { x, y, w, h: number, level: 'small' | 'medium' | 'large' }[]
      despeckle?:    { x, y, w, h: number, level: 'small' | 'medium' | 'large' }[]
      sharpen?:      { x, y, w, h: number, level: 'small' | 'medium' | 'large' }[]
      adjust?:       { x, y, w, h: number, brightness: number, contrast: number }[]
    } | null                                           // 坐标系、换算、超出图的部分不算同 seals（原图按文件里的方向转正后的全尺寸像素，不受
                                                       // rotate、deskew、dewarp、crop 影响）；整数，w、h > 0；四种合起来最多 30 个；
                                                       // brightness、contrast 各 −100～100、不能都是 0。空的组、{} 同 null（规整时去掉）。
                                                       // 不写时和没有这一项逐字节一样
    adjust?: { brightness: number, contrast: number } | null
                                                       // 亮度、对比度（M13）：各 −100～100 的整数，两项都是 0 同 null；整张
                                                       // 统一查表调，彩色的三个通道用同一张表
    grayscale?: boolean | null                         // 灰度（M13）：true 时彩色转灰度（0.299/0.587/0.114，红章变灰），保存成
                                                       // 灰度图；false 同 null；原图是灰度、1 位黑白时开不开一样
    sharpen?: 'small' | 'medium' | 'large' | null      // 锐化（M14）：字的边缘更清楚；只调亮度（彩色不出彩边），半径按原图 DPI 换算
                                                       // （低于 200 的按 200），各档见实现说明；1 位黑白的原图不锐化（开不开一样，
                                                       // 开不开二值化都是）
    binarize?: { threshold: number } | null            // 二值化：threshold 0 = 自动（M21-4 起按局部定），1–255 = 手动（整页一个阈值，
                                                       // 亮度低于阈值的算黑）；有照片框时框里是误差扩散的点；结果是 1 位黑白，红章会变黑
  }
  ```

  `auto` 只用来在界面上显示"自动"（角度、框记成具体数值）。不认识的键、取值不对是 `invalid_request`、code `invalid_settings`。
  壳组 edit_ops 时写规整后的 settings：没开的项不写（`erase: []`、`adjust` 两项都是 0、`grayscale: false`、`spine: false`、`dy` 全是 0 的 `dewarp`
  都不写；`seals: []`、`photos: []` 照写，它们和不写意思不一样；`areas` 里空的组去掉，全空的 `areas` 不写）。edit_ops 整个不超过 32 KiB（server 的上限，M22-1 起；原来 4 KiB）：30 个擦除框
  加 200 个点的网格、20 个章框、4 个照片框都写满（坐标 4 位数、带 batch_id）是 4095 字节，再带 50 项处理记录约 6.6 KB（照片框的个数上限 4 是
  按原来的 4 KiB 定的，M21-3）；M22-3 起照片框 10 个、再加 30 个局部处理的框都写满（最长的写法：30 个亮度对比度的框）是 6504 字节（约 6.5 KB），带 50 项处理记录约 9.0 KB
（9014 字节，M22-3a 实测，`imaging/imageedit/seals_test.go` 的 `TestEditOpsSize`）。

**预览** `imageedit_preview`：

- 壳取原图（本机缓存，没有就下载）、解码一次，转正后缩到长边 2400 留在内存里（最近两张原图）。同一张原图再调只在缩小图上
  按同一套算法算（几十毫秒），结果里 `cached: true`；
- `beforeCrop: true` 停在擦除、裁剪之前：框选裁剪、擦除时看的图（旋转、纠斜、弯曲矫正之后，没擦、没裁，不清理）；
- 预览图是 JPEG（质量 85；黑白的原图没开二值化时预览里是灰度，保存时才重新阈值；开了二值化的预览就是黑白的结果），`url` 是同源地址（`/shell/img/edit/<n>.jpg`），
  `<img>` 直接用。壳只留最近 4 张，取晚了 404；
- **连续请求时只保证最后一个**：新请求一到，还没做完的旧请求返回 code `superseded`（界面忽略它）；解码不会因此重来。

```ts
EditPreview = {
  url: string
  width: number, height: number              // 预览图的尺寸
  full_width: number, full_height: number    // 全尺寸原图旋转、纠斜之后的尺寸（弯曲矫正不改尺寸）= 裁剪框的坐标系。beforeCrop 时预览图就是它按
                                             // width/full_width、height/full_height 缩小的（两个方向的比例可能差一点，分开算）
  output_width: number, output_height: number  // 保存时生成的图的尺寸（裁掉时是框的大小）
  format: 'jpeg' | 'png' | 'tiff'            // 保存时的格式（见下面的"输出"）
  color_mode: 'bw' | 'gray' | 'color'        // 保存后 server 读出的颜色（彩色原图开了灰度是 gray）
  dpi: number | null                         // 保存时写进去的 DPI（照抄原图；原图没写为 null）
  binarize_threshold: number | null          // 开了二值化时这次预览的阈值：手动是设的；自动是算出来的整页一个阈值的等价值
                                             // （M21-4 起实际按局部定，这个数是界面切到手动时的起点；保存时在全尺寸上
                                             // 重新算，可能差一两档）；没开为 null
  cached: boolean
  load_ms: number                            // 取原图、解码、缩小（cached 时 0）
  render_ms: number
  encode_ms: number
  elapsed_ms: number
}
```

**保存** `imageedit_save`：

- 壳从原图全尺寸解码 → 生成 → 编码 → sha256 → 封面（同上传的规则，生成不了就不带）→ 带会话 multipart
  `POST /api/files/{fileId}/edit`，字段按序：`expected_version_no`（就是 `expectedVersionNo`，打开时的当前版本号）、`edit_ops`
  （壳组：`{"engine":"doclite-client/3","settings":<校验、规整后的 settings>,"steps"?,"batch_id"?}`，没开的项不写；engine 是算法版本，
  M18-4a 改了背景白化、去噪点的纸色，从 `doclite-client/1` 换成 `/2`；M21-3 改了书脊阴影、文字增强、去噪点，换成 `/3`；界面和
  server 都不解释它；`steps` 是处理记录，只有 `imageops_save` 和按操作列表的批量写，见"图像处理的操作"的"处理记录"）、`content_sha256`、
  `cover`（可选）、`file`（文件名 `v.<jpg|png|tif>`）；
- server 不收封面（400 `invalid_cover`）时去掉封面重传一次；server 的其他拒绝不重试，原样放进 `error`（例如 409 `conflict`
  "这一页已经有新版本（v3），请重新打开再修"），什么都没存；
- 同时只做一个，正在保存时再调是 `invalid_request`、code `busy`。不跟页面的调用一起取消（页面重载了也做完）；
- 进度：事件 `imageedit:progress {file_id, phase, sent, size}`，phase 依次是 `downloading`（取原图）、`decoding`、`rendering`、
  `cover`、`encoding`、`uploading`；只有 `uploading` 带 `sent`、`size`（约每 200 毫秒一次，最后一次 sent = size），其余是 0。

```ts
EditSaveOutcome = {
  result: object | null        // server 的 201 响应（原样；同重扫：图片信息 + folder_id、review_status、review_round、reviewer_id）
  error: { status, code, message, details } | null   // server 拒绝时（原样）；连不上 status 0、code network
  format: 'jpeg' | 'png' | 'tiff'
  mime_type: string
  color_mode: 'bw' | 'gray' | 'color'
  width: number
  height: number
  dpi: number | null
  size: number                 // 字节
  sha256: string
  cover: { status: 'included' | 'not_generated' | 'rejected', reason: string | null, ms: number | null }
  attempts: number             // 发了几次请求（去掉封面重传算一次）
  edit_ops: object             // 发给 server 的 edit_ops
  timings: { download_ms, decode_ms, render_ms, encode_ms, cover_ms, upload_ms }
  elapsed_ms: number
}
```

**清理**（M12-5）：三项都在裁剪之后、按 去噪点 → 背景白化 → 二值化 的顺序做，自动纠斜、自动去黑边的检测在清理之前的图上做，不受影响。
预览在缩小图上按同一套算法算，点的大小、窗口按缩小的比例换算。各档的具体尺寸、强度由客户端定，写在下面（M12-5a，
`imaging/imageedit/cleanup.go`；参数是在合成的公文扫描件上调的，拿到真实扫描件后可能重调）：

- **尺寸**都按毫米定：原图的 DPI（没写按 300）× 缩小的比例换算成像素；`beforeCrop` 的预览不清理。
- **纸色**（去噪点、背景白化、自动二值化共用）：图分成约 3 mm 的格子，每格取亮度 90% 分位以上的像素的平均颜色；3×3 格取最亮的（压在
  粗笔画上的格子）；比周围 24 mm 内最亮的格子暗 25% 以上的格子（照片、大块深色）不算，用相邻的格子补；再平滑，每个像素按
  格子插值。所以纸色是局部的，发黄、发灰、光照不匀、斑驳都跟着走。差不多全白（≥ 253）的像素过半的格子：这种格子不到全图
  一半时是纠斜补的角、涂白的框外，不算；过半时纸本来就是白的（过曝、1 位黑白），算 255。
  **M18-4a 起（engine `doclite-client/2`）跟得上阴影**：原来书脊旁、上下边、一边暗的页上暗得深的地方被当成"大块深色"不算、
  用旁边亮的纸色补，处理后留一条灰；现在 ① 纸色平的、直线渐变的、颜色像整页的纸的格子用自己的值，不取 3×3 里最亮的（取最亮
  的会抬高一格的落差），角上用往里两格的直线外推判断；② 比整页的纸（格子亮度的 90% 分位）暗 25% 以上的也先不算（大照片的
  中间）；③ 从像整页的纸的格子一圈圈往外，逐渐暗下去（每一步暗下去的不超过前一步的 1.5 倍加纸色的 4%）、颜色不变的格子
  接回来算纸，照片、大块深色的边是一下子暗下去的，接不进去，照片里浅色的部分（人脸、浅色的底）也不从它往外接；④ 平滑时图外
  按直线外推一圈，像纸的格子取平滑前后暗的那个（窄的暗带不被抬高）；⑤ 图边上最外的格子中心以外按直线外推。原来均匀的页
  结果基本不变（逐像素差平均不到 1 级）。两边都有很陡的阴影的角上（3 mm 左右）仍可能留一点灰。
- **去噪点** `despeckle`：比纸色暗 20% 以上的像素算墨，按 8 连通分块；块的"芯"（比纸色和块里最暗的中间还暗的部分，
  大致是肉眼看到的点，不受扫描模糊的影响）的长边不超过这一档的尺寸才是候选：

  | 档 | 点的大小（长边） | 300 dpi 约 |
  |---|---|---|
  | `small` | ≤ 0.3 mm | 4 像素 |
  | `medium` | ≤ 0.6 mm | 8 像素 |
  | `large` | ≤ 1.0 mm | 12 像素 |
  **黄褐色的斑**（M21-3，只对彩色图，在去小黑点之前做）：真实件上约 1 mm 的霉斑、锈斑颜色浅，大部分比纸色暗不到 20%，算墨的
  只有中间几个像素、还碎成几块，上面的规则去不掉。另把按纸色归一后偏黄褐（G − B、R − B 都 ≥ 16）、比纸色暗 8% 以上（又不暗过
  一半）的像素分块：外接框长边不超过这一档尺寸的 2.5 倍（中档 1.5 mm）、最暗处比纸色暗 15% 以上、四周 max(1 mm, 3 × 长边)
  以内没有别的墨（字、线、印章）和大的斑、周围是平的纸（不在页边的灰带、阴影边上）的整块连同淡的一圈填成周围的颜色。黑、灰、蓝、
  红的字和标点不是黄褐色，碰不到；靠着字的斑留着。

  候选同时满足三条才去掉（保守，宁可留下）：① 孤立：四周 max(0.5 mm, 6 × 它的长边) 以内没有不是候选的墨（字、表格线、
  红章）——标点、笔画的点离旁边的字不超过它自己的 6 倍；② 不成对：2.5 倍长边以内没有另一个候选、和它合起来超过这一档
  的尺寸（"；"的点和逗号、"："的两个点）；③ 不成串：同一行（列）上中心 10 倍长边以内、大小相差不到 2 倍的候选不到 2 个
  （省略号、点线、虚线）。去掉的点连同外面一圈像素填成它周围的平均颜色（外接框外第 3 圈、不是墨的像素），就是纸色，
  发黄的纸上不留白点。离字太近的点（上面 ① 的距离以内）留下。1 位黑白的原图一样做。
  **有照片框时**（`photos`，M21-3）：要填的点、斑碰到照片框（连同填色时带上的一圈）就不填，框里的像素一个都不改（照片里的痣、斑、颗粒都
  留着）；纸色同下面"背景白化"的照片框。
- **背景白化** `whiten`：每个像素各通道除以纸色（纸面变成 255，同时去掉发黄、发灰、光照不匀），再按这一档的曲线把浅色拉到
  白（归一后的值；拐点以下乘一个系数，字更黑一点；拐点到白点之间平滑过渡）：

  | 档 | 白点（≥ 它变 255） | 拐点 | 拐点以下 |
  |---|---|---|---|
  | `small` | 242（纸色的 95%） | 190 | 不变 |
  | `medium` | 230（90%） | 165 | × 0.92 |
  | `large` | 218（85%，透印、浅污渍也白） | 150 | × 0.84 |

  **有颜色的像素**（归一后各通道最大减最小 ≥ 56；24–56 之间按比例混合）不走曲线：三个通道按纸色的亮度同一个比例拉亮，
  **色相、饱和度不变**——红章、红头、蓝色签字不变灰、不变粉、不变黑（发黄、发灰的纸上会亮一些，因为纸亮了）；归一后接近、
  超过白点的很浅的颜色（纸上的黄斑）照样变白——很淡的章也会被拉白；**同时开了印章增强时**（M18-4a）色相像印章的淡的红、蓝、
  紫（色度见下面"印章增强"，6 起、22 算满）不拉白，按纸色各通道归一（去掉纸的黄）留给印章增强加深（有 `seals` 时只在章框里，M19-3）；
  没开印章增强时和原来一样。
  灰度原图只有曲线；1 位黑白的原图不白化。
  **照片框**（`photos`，M21-3，`imaging/imageedit/photos.go`）：上面按约 3 mm 的格子估纸色，照片里浅的部分（人脸、浅色的底）被当成纸，
  照片整块被拉白（真实件上证件照的脸发白，整页照片拉成灰白）。有照片框时：框换到这一步的图上（同章框：旋转精确换，纠斜取外接框，弯曲矫正
  上下加高，按比例、减去裁掉的偏移）；纸色格子里和框有重叠的当作"不知道"，由框外四周的格子一圈圈补上（同纠斜补的角）、再平滑，所以框里的
  纸色就是框外的纸；框里的像素只按这个纸色各通道归一（去掉纸的发黄、跟着整页一起变亮一点），不走曲线、不按颜色另算——照片的深浅、颜色比例
  不变；但归一后亮度 ≥ 248（和纸一样亮：照片框比照片大一圈，框里夹着的纸、照片的白领子和高光）的照常白化，232 以下的只归一，之间按亮度
  逐渐过渡（结果跟着亮度连续变，不出台阶）——不然框里的纸只归一（约 250）比框外的纸（255）暗，整页白纸上显出一个淡淡的方框。框外 1 mm
  以内（按原图 DPI 换算）从"只归一"逐渐过渡到照常白化（版面模型的框常比照片小一点，露在框外的照片边也逐渐保住）。没有框、`[]`、框都在
  图外时和没有照片框逐字节一样。真实件 20 页（服务端的处理流程，白化中档）上：照片里和原图各通道的平均差 0.2～1.6 级（没有照片框时 7～104 级），
  框里夹着的纸 254.5～254.8、框外的纸 254.9（改之前框里只归一时 252.6～253.6），离框 10 mm 以外的像素一个不变。
- **二值化** `binarize`（`imaging/imageedit/binarize.go`）：在前面几步之后的亮度上（彩色按 0.299/0.587/0.114 转灰度，红章会变黑），
  结果只有黑白。`threshold` 1–255 手动：整页一个阈值，亮度 < 阈值的黑、其余白。
  `threshold: 0` 自动（M21-4 起按局部定）：M12-5 是整页一个阈值（Otsu，但不低于纸面亮度——全图亮度的中位数——的 3/4），真实扫描件上
  灰底的地图、折缝阴影、灰色复印的图纸、照片变成大块黑。现在先按纸色归一（同上面的"纸色"：阴影、灰底、发黄都跟着走，纸面变成 255），
  每个像素和两个阈值比：整页的（归一后的亮度上按 M12-5 的算法算）和局部的（以它为中心约 2 mm 的窗口里的 Sauvola 阈值，k = 0.2、R = 128，
  窗口里越平越严：比周围明显暗的才算字）。低于两个阈值、而且 3×3 的平均也足够暗（孤立一个像素的黑点不要，细笔画不断、不加粗）的黑；
  窗口平均很暗（归一后 < 110）、自己也暗（< 150）的成片深色也是黑的（图表的深色柱子、黑边不被掏空）。所以阴影、灰底变白，上面的字照样黑。
  预览的 `binarize_threshold` 仍是整页一个阈值的等价值（界面切到手动时从它开始），在缩小图上算的，保存时在全尺寸上重新算，通常差几档。
  **有照片框时**（`photos`，自动、手动都是）：框里按纸色归一后用误差扩散（Floyd–Steinberg，蛇形扫描）的点表现深浅；归一后 ≥ 236 的当白
  （框里夹着的纸和框外一样白）；框的面积大于约 150 cm²（大于约 A6）的照片点是 1/150 英寸见方（300 dpi 时 2×2 像素，预览上 1 像素）：
  整页照片逐像素扩散的 G4 文件比原 JPEG 大约 3 倍，2×2 的点和原 JPEG 差不多大。框外不受影响。
  **1 位黑白的原图**：自动也是整页一个阈值、照片框里不加点（结果和原图一样；按局部定会去掉孤立的点）。
- **同一组参数结果一样**：逐像素的运算全是整数（查表、定点数），多线程只按行分工。
- **耗时**（M3 Pro，A4 300 dpi）：预览刷新 50–75 ms（含编码预览图，三项都开约 45 ms，因为二值化后是单通道）；全尺寸生成
  多 20–50 ms（去噪点最慢；M21-4 的自动二值化 A4 约 40 ms）。**内存**：开了任何一项，整张处理的估算多一份图（清理在自己的副本上做），
  去噪点另加每像素 4 字节（块号），二值化另加每像素 1 字节（按纸色归一后的亮度，M21-4），超了照旧 `too_large`。

**擦除、亮度对比度、灰度**（M13）：擦除在纠斜之后、裁剪之前，每个框里的像素换成周围的纸色（框外一圈不是墨的像素的颜色，
大框按位置过渡，发黄的纸上不留白块；具体做法由客户端定，写在实现说明里）；亮度对比度在背景白化之后，灰度在亮度对比度之后、
二值化之前。预览在缩小图上按同一套算法算（框按比例换算）。同一组参数结果一样（整数运算、查表）。

**印章增强** `seal`（M18-4a，`imaging/imageedit/seal.go`）：在背景白化之后、亮度对比度之前，只对 RGB 图（彩色原图；开了二值化的
彩色原图一开始就按灰度解码，不做）。没有固定的颜色门槛，都相对这一页的纸：

- 纸色同上（在这一步的输入上重新估；照片里浅色的部分不当纸，照片里每处都按周围的纸归一）。每个像素各通道除以纸色（归一）；
- **色度**：归一后三个通道的最大减最小，和原像素的最大减最小取小的（发黄的纸上不透明的灰按纸色归一后会偏蓝，原像素上是灰的）。
  起点跟着这一页的杂色走：归一后亮度 ≥ 200 的像素色度的 80% 分位 × 2 + 4，限制在 8～24；起点往上 24 算满。淡章（发粉，色度
  二三十）也分得出；
- **色相**：红、品红、紫、蓝（210°～360°～8°）算满，190°～210°、8°～16° 逐渐减到 0；橙、黄、绿、青（黄斑、锈斑、肤色）不算；
- **深浅**：归一后最大的通道 ≤ 90 的（黑字、深灰、章压在字上的地方）不算，到 140 算满；
- 三项相乘是"是印章"的程度。增强：吸的墨（255 − 归一后的值）三个通道按同一个倍数加重（色相不变），倍数按最深的通道吸的墨 a 定：
  a → 255·(1 − (1 − a/255)^k)，`small` k = 2、`medium` 3、`large` 4——淡章约放大 k 倍，本来就深的章主要是更饱和，不压成黑红；
  按程度和原来混合，改的量按纸色换算回原像素，不是印章的像素一个字节都不变。只改已经有颜色的像素，不往外扩，不补画章的线条；
- 按颜色分的必然结果：没有 `seals` 时红头文件的红色标题、蓝色的签字、照片里红蓝紫的部分也会加深（M19-6 起的客户端合成时找章框，
  找到了就只加深框里的，见下一条和"图像处理的操作"的"找印章"）；
- **章框**（M19-3，`imaging/imageedit/seals.go`）：有 `seals` 时只改框里的像素（纸色、色度起点仍在整张上估，所以框里的结果和按颜色时
  一模一样），框外一个字节都不变（红头、红笔字不动）；`seals: []` 时什么都不改。框从原图坐标换到这一步的图上：旋转精确换；纠斜取
  绕画布中心转过的矩形的外接框（四边多 1 像素，插值往外带的半个像素）；弯曲矫正按网格里最大的上下位移上下各加高（多 1 像素）；
  再按比例换到这张图上（同裁剪框：左上取下整、右下取上整），减去裁掉的偏移，超出图的不要。全是整数（纠斜的三角函数换成定点数）；
- 预览在缩小图上按同一套算法算；同一组参数结果一样（整数、查表、按行多线程）。耗时（M3 Pro）：A4 300 dpi 全尺寸约 40 ms，预览约 25 ms。

**文字增强** `text_enhance`（M18-4b）：在印章增强之后、亮度对比度之前。生成时在这一步的输入上用文字检测模型（`imaging/docmodel`）
找文字行（模型在长边 960 上跑，框按比例换到这张图上），只改落在文字行里、比这一行周围的纸暗的像素：按这一档把它们往更深的方向拉
（`small`、`medium`、`large` 一档比一档深；彩色的三个通道按同一个比例，色相不变），文字行外的像素、行里的纸面一个字节都不变，
不加粗、不补画笔画。预览在缩小图上按同一套算法算。同一台电脑上同一组参数结果一样（模型在不同 CPU 上的结果可能有极细微的差别，
requirements 5.14）。具体的曲线、门槛由客户端定，写在实现说明里。

**实现说明**（M18-4b，客户端；不改上面的约定。参数是在合成的扫描件上调的，常量在 `imaging/imageedit/textenhance.go`，拿到真实的
淡字扫描件后重调）：

- **文字行**：模型在这一步的输入上跑一次。全尺寸生成时先把这张图按预览的比例缩小一份给模型（按面积取平均，和预览时模型看到的图
  一样大，所以预览、保存找到的行基本一样；模型自己再缩到长边 960）。每行的旋转矩形按比例换到这张图上；差不多是正方形的框（长边
  不到短边的 1.5 倍：一两个字、几个数字，模型可能给斜 45° 的框）换成它的外接矩形；长、宽各往外放宽短边的约 10%；像素中心落在
  矩形里的算这一行（坐标按 1/16 像素的整数算），几行重叠的只算一次。最近 8 张图的框按像素的散列留着（预览时拖后面几步的滑块
  不重跑模型）；
- **纸色**同背景白化（在这一步的输入上重新估，跟得上阴影、发黄）。吸墨 a = 255 − 亮度按纸的亮度归一后的值（纸面 0）；
  **M21-3**：背景白化的纸色是 3 mm 的格子、平滑过的，跟不上折缝这种又深又窄的阴影，阴影里的纸面被当成墨，整个文字行的框压暗成
  深色方块。文字行里另看局部纸面：1 mm 的格子取亮度的中位数，再取 3×3 格里最大的（自己和上下左右都只有纸、又不太暗的格子用自己的；
  比 7×7 格里最亮的暗到六成以下的是粗笔画，用最亮的）；它加纸色的 6% 还比纸色暗时，纸色按这个比例压低，阴影就不算墨了；
- **门槛**：a ≤ 20（比纸暗不到约 8%：纸面的杂色、JPEG 的色斑）一个字节都不改；20～40 之间按比例逐渐加到全量（笔画边上不出硬边）；
  纸色压低了的地方（M21-3）门槛按压低的比例抬高（暗一半时 50），还跟着纸面的颗粒抬高；局部纸面暗到纸色的 85%～55% 时加深的量逐渐
  减到 0（深的阴影里加深的多是颗粒）。纸色跟得上的地方（正常的纸）和原来一样；
- **印章色不加深**：红、品红、紫（色相 285°～360°～8° 全算，260°～285°、8°～20° 逐渐减到 0）、色度（同印章增强的算法）过了 8
  （再多 16 全算）的像素按程度不加深，离这样的像素 0.5 mm 以内的也按它的程度不加深（章的笔画边上颜色淡、JPEG 色度被平均掉的一圈）。
  原因：印章几乎总是盖在落款的文字行上，环、星、章上的字一部分落在文字行的矩形里，加深了会在章上出一块块方的深色（对比页里有
  旧做法的图）。所以红章、红头、红笔的字文字增强不动（要加深用印章增强），压在章上、挨着章的笔画也不动；蓝、黑、灰、铅笔的字
  照常加深，仍按"色相不变"的规则。**有 `seals` 时**（M19-3）只有章框里（框的换算同"印章增强"）的印章色这样不加深（挨着它们 0.5 mm
  的一圈照旧，可以伸出框一点），框外的红、紫笔画（红头、红笔字）当普通的字加深、色相不变；`seals: []` 时哪里都不算印章色；
- **一笔有多深** D：这个像素周围 0.5 mm（半径，方形窗口）内、文字行里比门槛深的像素的 a 的最大值。同一笔的边缘和中间 D 一样，
  整笔乘同一个倍数，轮廓不变、只是更深（不加粗）；深字旁边的淡边跟着深字的 D，倍数小，不会被拉成黑边；
- **倍数**：把 D 拉到 D + (255 − D)·t（剩下的白去掉 t），倍数 = 拉过的 D ÷ D，有上限：

  | 档 | t | 倍数上限 | 黑字（D ≈ 230） | 灰字（D ≈ 150） | 淡字（D ≈ 60） |
  |---|---|---|---|---|---|
  | `small` | 0.3 | 2 | × 1.03 | × 1.21 | × 1.98 |
  | `medium` | 0.5 | 3 | × 1.05 | × 1.35 | × 2.62 |
  | `large` | 0.7 | 4 | × 1.07 | × 1.49 | × 3.27 |

  正常的黑字基本不变，复印件变淡的字、铅笔字明显变深；
- **加深**：每个通道按纸色各自归一，或者三个通道都按纸的亮度归一——取让这个像素更接近灰的那种（半透明的墨按纸色归一是灰的；
  发黄的纸上不透明的灰（墨粉、铅笔）按纸色归一会偏蓝，按亮度归一才是灰的）；吸的墨（255 − 归一后的值）三个通道乘这个像素的倍数
  （色相不变：灰的还是灰的，蓝字更饱和、更深，不变黑；到 255 封顶），多吸的按同一个纸色换算回去从原像素里减掉。灰度图只有一个
  通道；开了二值化的彩色原图一开始就转了灰度，在灰度上做（淡字加深后二值化不容易断）；
- **模型用不了**：没装模型、`Available` 说用不了（推理库没解出来、加载失败、模型加载失败）、模型对这张图出错时生成报
  `model_unavailable`，message 写原因（推理库的原因由 `imaging/infer` 给，不带路径；详情只写日志）。批量里这一页 `failed`，
  `error.code` 是 `model_unavailable`。1 位黑白的原图不做、也不要模型；短边不到 32 像素的图模型测不了，不做；
- 同一台电脑上同样的输入结果逐字节一样（逐像素全是整数、查表、按行多线程；模型对同样的输入给同样的框）。**内存**：整张处理的估算多
  每像素 2 字节（每一笔的深浅、挨着印章色）和给模型的缩小图（最多约 17 MB），模型跑一次另算约 80 MB（推理库的内存，不乘 2）；
- **耗时**（M3 Pro，A4 300 dpi）：全尺寸这一步约 145～170 ms（模型约 100 ms，纸色和两遍逐像素约 45 ms），整页生成（解码、处理、编码）
  约 240～300 ms；预览第一次约 120～150 ms，之后（框在缓存里）约 15～20 ms；
- 已知的局限：模型找不到的字不加深（压在印章下面的字、很淡的大面积字可能找不到）；按颜色分的结果：红笔写的字不加深，蓝章不算印章色
  （蓝色的笔迹更常见），落在文字行里的部分会加深；穿过文字行矩形的淡的线（下划线、表格线）在矩形里的一段会加深；纸面上落在文字行里、
  比纸暗 8% 以上的污点、颗粒也按同一个倍数加深。

**书脊阴影、弯曲矫正、锐化**（M14）：弯曲矫正在纠斜之后、擦除之前（擦除框、裁剪框都在矫正后的图上）；书脊阴影在裁剪之后、去噪点之前
（阴影提亮了，纸色、去噪点、背景白化才准）；锐化在灰度之后、二值化之前。预览在缩小图上按同一套算法算（网格按比例、半径按缩小的比例
换算）。同一组参数结果一样（整数运算、查表；弯曲矫正的位移按网格算，网格本身是记下的数值）。

**输出**（requirements 5.12"输出格式"）：开了二值化，或原图是 1 位黑白 → 1 位 TIFF，CCITT G4 压缩（M14 起；纠斜后边上的灰色重新阈值成黑白；
一个条带、不分块、不用非压缩模式，server 上传时收、导出 PDF 时原样嵌入；M14 之前是 1 位灰度 PNG）；否则原图 JPEG →
JPEG 质量 95（灰度的仍是灰度，彩色开了灰度也存灰度），TIFF → TIFF（Deflate、水平差分预测，无损），PNG、BMP、GIF、WebP → PNG。都是每通道 8 位、
方向写进像素（不带 EXIF 方向）、透明铺白；DPI 照抄原图（JPEG 写 JFIF、PNG 写 pHYs、TIFF 写 XResolution / YResolution /
ResolutionUnit），原图没写就不写。

**ICC 和 EXIF**（M14）：从原图（JPEG 的 APP1、APP2，PNG 的 iCCP、eXIf，TIFF 的标签，WebP 的 ICCP、EXIF 块；BMP、GIF 不读）取：
- ICC 颜色配置文件：结果和原图颜色一样（彩色 → 彩色、灰度 → 灰度）时原样写进结果（JPEG 的 APP2 `ICC_PROFILE`，太大时分段；PNG 的
  iCCP；TIFF 的 34675）；彩色开了灰度、黑白的结果不带；
- EXIF 里的设备和时间：Make、Model、DateTime、DateTimeOriginal、DateTimeDigitized、Artist、Copyright、ImageDescription，有哪个写哪个，
  写成新的一段（JPEG 的 APP1 `Exif`，PNG 的 eXIf，TIFF 写在第一个 IFD 里，两个拍摄时间放在 Exif 子 IFD）；方向、缩略图、GPS、厂商
  私有的和其余的都不带。原图读不出、写法不认识的就不带，不报错；黑白的结果也带 EXIF。

**错误**（两条命令都一样：`cause` 是 `{kind, message, code?}`，`message` 可以直接提示）：

| kind | code | 意思 |
|---|---|---|
| `invalid_request` | （不带） | `fileId`、`snapshotId`、`expectedVersionNo`、`batchId` 的格式不对 |
| `invalid_request` | `not_found` | 快照不在来源记录里 |
| `invalid_request` | `invalid_settings` | settings 不对（见上），包括裁剪框超出旋转、纠斜之后的图 |
| `invalid_request` | `not_supported_yet` | 去噪点、背景白化、二值化：M12-4 及以前的客户端还没有（界面提示升级客户端）；M12-5 起不再报 |
| `invalid_request` | `too_large` | **这张图太大，不能在本机修**：整张处理要的内存超过客户端的预算（和封面、切块共用：这台电脑内存的四分之一，至少 1.5 GB），或像素超过 3 亿、原图超过 512 MB |
| `invalid_request` | `model_unavailable` | settings 里有 `text_enhance`，但这台电脑上文字检测模型用不了（推理库加载失败，M18-4b）：这一页生成不了，`message` 写原因（不带路径）。界面在 `imageops_models` 说用不了时不让点文字增强 |
| `invalid_request` | `unsupported_format`、`unsupported`、`corrupt` | 原图解不了（格式、写法不支持，文件坏了） |
| `invalid_request` | `canceled` | 超时（解码、生成超过 3 分钟）或页面取消了调用 |
| `invalid_request` | `superseded` | 只有预览：有更新的预览请求，这一次的不要了（界面忽略） |
| `invalid_request` | `busy` | 只有保存：正在保存另一页 |
| `network` | `download_failed` | 原图取不到：存储连不上、地址过期、下载到的内容和记录对不上 |
| `not_configured` | （不带） | 还没配置服务器地址 |
| `internal` | （不带） | 本机读写出错等 |

#### 自动检测、批量处理（M12-4）

requirements 5.12"图像处理页"。自动纠斜、自动去黑边在修图窗口的"自动"按钮和批量里用同一个函数，都在**缩小图**（同预览，长边约
2400）上测，结果换算到全尺寸：同一张原图、同一组参数，窗口里点"自动"和批量里测出来的一样。测出来的记成具体数值（角度、框），
`auto: true` 只用来显示。

| 命令 | 参数 | 结果 |
|---|---|---|
| `imageedit_detect` | `{fileId, snapshotId, settings, detect: ('orient' \| 'deskew' \| 'dewarp' \| 'crop' \| 'holes')[]}` | `EditDetect` |
| `imageedit_batch_preview` | `{fileId, ops}` | `BatchPreview` |
| `imageedit_batch_start` | `{projectId, label, fileIds, ops}` | `BatchStatus` |
| `imageedit_batch_status` | `{projectId, pages?: boolean, inplaceOnly?: boolean}`（`projectId` 可以是 null、`inplaceOnly` 见 imageops，M17） | `BatchStatus \| null` |
| `imageedit_batch_pause` | `{batchId}` | `BatchStatus` |
| `imageedit_batch_resume` | `{batchId, retryFailed?: boolean}` | `BatchStatus` |
| `imageedit_batch_undo` | `{batchId}` | `BatchStatus` |

**自动检测** `imageedit_detect`（修图窗口的"自动""自动去黑边""找装订孔"，弯曲矫正的"自动"）：`fileId`、`snapshotId` 同预览（原图的快照）；`settings` 是
窗口里现在的参数，只用其中的 `rotate`、`deskew`、`dewarp`；`detect` 至少一项，不重复，按 orient → deskew → dewarp → crop、holes 的顺序测。

- `orient`（M13）：在原图（只按文件里的方向转正，不按 settings 转、不纠斜）上测文字的方向。`rotate` 是这一页应该用的
  `settings.rotate`（相对原图的角度，不是在现在的基础上再转）；测不出（空白页、照片、以表格为主、竖排、证据不够）为 `null`。
  `detect` 里还有别的项时，它们按测出的 `rotate`（`null` 时按 `settings.rotate`）来测；
- `deskew`：在按 `settings.rotate`（或这次测出的方向）转过、**没纠斜**的图上测文字行的倾斜。`angle` 是要纠正的角度（正数顺时针，0.1 度一档，
  −15～15，同 settings.deskew.angle）；测不出（空白页、照片、没有成行的字）为 `null`。界面拿到 |angle| < 0.3 时当作"已经是正的"；
- `crop`：在按 `settings.rotate`、`settings.deskew`（`detect` 里也有 `deskew` 时用这次测出的角度，|angle| < 0.3 或测不出当 0）
  转过的图上找纸面：纸边外有明显的深色边（黑边、扫描仪底板）才给框，框住纸面、不切到字；没有黑边、找不到纸边为 `null`；
- `holes`（M13）：在和 `crop` 同样转过的图上找装订孔：靠近纸边、大小相近、排成一排的圆形深色孔（黑底板透过来的黑孔、灰色的
  孔影）。每个孔一个框（全尺寸、旋转纠斜之后的整数坐标，比孔大一圈、盖住孔边的阴影）；没找到为 `[]`；
- `dewarp`（M14）：在按 `settings.rotate`（或这次测出的方向）、`settings.deskew`（`detect` 里也有 `deskew` 时用这次测出的角度；
  |angle| < 0.3 或测不出当 0）转过的图上测文字行的弯曲。`grid` 是这一页该用的 `settings.dewarp`；测不出（没有成行的横排字：空白页、
  照片、以表格为主、竖排）或行本来就直（最大位移很小，标准见实现说明）为 `null`。宁可测不出，不把没弯的页拉坏；
- `crop`、`holes` 在弯曲矫正之后的图上找（`detect` 里有 `dewarp` 时用这次测出的网格，否则用 `settings.dewarp`；这次的 `orient`、`deskew`
  测出了和 `settings` 不一样的方向、角度而 `settings.dewarp` 有网格的，网格对不上了，同批量的合并按新的图重测一次再用——M14-4a，
  结果里的 `dewarp` 仍按上面，没要就是 null）；
- 原图解不了、取不到、太大，错误同预览。连续请求不互相取消。

```ts
EditDetect = {
  orient: { rotate: 0 | 90 | 180 | 270 | null } | null   // detect 里没有 'orient' 时为 null（M13）
  deskew: { angle: number | null } | null          // detect 里没有 'deskew' 时为 null
  dewarp: { grid: { cols: number, rows: number, dy: number[] } | null } | null
                                                   // detect 里没有 'dewarp' 时为 null；grid 同 settings.dewarp（M14）
  crop: { x, y, w, h: number } | null              // 全尺寸、旋转纠斜之后的整数坐标（同 settings.crop，不带 mode）
  holes: { x, y, w, h: number }[] | null           // detect 里没有 'holes' 时为 null，没找到是 []；坐标同 crop（M13）
  full_width: number, full_height: number          // 测 crop、holes 用的那张图的全尺寸
  elapsed_ms: number
}
```

**批量的参数** `BatchOps`（只改打开的项，每页原来的其他参数保留；至少开一项，否则 `invalid_settings`）：

```ts
BatchOps = {
  rotate?: 90 | 180 | 270              // 在每页原来的角度上再顺时针转（左转 = 270）；原来有裁剪框、擦除框的，框跟着转
  orient?: true                        // 自动转正（M13）：每页在原图上测方向（同 detect 的 orient），rotate 写成测出的角度，框跟着
                                       // 转（同上）；测不出 → 这一页的 rotate 不变。不能和 rotate 同时开（invalid_settings）
  deskew?: true                        // 自动纠斜：每页在转过、没纠斜的图上测。|角度| < 0.3 → 不纠斜（deskew 写 null）；
                                       // 测不出 → 这一页的 deskew 不变
  dewarp?: true                        // 弯曲矫正（M14）：每页在转过、纠斜之后的图上测（同 detect 的 dewarp），写成测出的网格；
                                       // 测不出、行本来就直 → 这一页不矫正（dewarp 写 null）
  crop?: { mode: 'cut' | 'fill' }      // 自动去黑边：每页在转过、纠斜、弯曲矫正之后的图上测（同 detect）。找不到 → 这一页的 crop 不变
  holes?: true                         // 去装订孔（M13）：每页在转过、纠斜、弯曲矫正之后的图上找（同 detect 的 holes），找到的写成
                                       // auto: true 的擦除框，换掉这一页原来 auto 的框，手动的框保留（合起来超过 30 个时多出的
                                       // auto 框不要）；没找到 → 这一页的 erase 不变
  spine?: true                               // 每页开书脊阴影（M14）；1 位黑白的原图不写（对它没有效果，不算变化）；M21-3 起在这一页
                                             // 书脊阴影那一步的输入（转过、纠斜、矫正、去黑边之后）上找不到时也不写（保持原来的）
  despeckle?: 'small' | 'medium' | 'large'   // 每页的 despeckle 写成这一档（M12-5）
  whiten?: 'small' | 'medium' | 'large'      // 同上（M12-5）；1 位黑白的原图不写（同 spine）；M21-3 起原来没有 photos 的页同时找一次
                                             // 照片框（同"图像处理的操作"的"合成"，测不了照常写 whiten、不写 photos）
  adjust?: { brightness: number, contrast: number }   // 每页的 adjust 写成这个（M13；两项不能都是 0）
  grayscale?: true                           // 每页开灰度（M13）；原图不是彩色的页不写（不算变化）
  sharpen?: 'small' | 'medium' | 'large'     // 每页的 sharpen 写成这一档（M14）；1 位黑白的原图不写（同 spine）
  binarize?: { threshold: number }           // 每页的 binarize 写成这个（0 = 自动，每页自己算阈值）（M12-5）；M21-4 起原来没有
                                             // photos、不是 1 位黑白的页同时找一次照片框（同 whiten）
}
```

每页的合并：取这一页的当前版本（`GET /api/files/{fid}/snapshots`，壳自己发、带会话，同时记来源）→ 原图 = 当前版本的
`base_snapshot_id`，为空就是当前版本自己 → settings = 当前版本 `edit_ops.settings`（当前版本是 original、rescan、copy 的为空）→
按上面依次改 rotate（或自动转正）、deskew、dewarp、crop、erase（去装订孔）、spine、despeckle、whiten、adjust、grayscale、sharpen、
binarize → 和原来的比较（不看 `auto`，擦除框不看先后）一样就跳过（`unchanged`）。这一页原来有 `dewarp`、这次没开 `dewarp`，而
rotate 或 deskew 的角度变了的，原来的网格对不上了，按新的图重测一次（同开了 `dewarp`）。纠斜的角度或弯曲矫正的网格变了的（M14-4a），
原来自动测出的框框的是挪动之前的内容：`crop` 是 `auto` 的，这次没开 `crop` 也按新的图重测（同开了 `crop`，方式不变；找不到 → 不变）；
`erase` 里有 `auto` 的框，这次没开 `holes` 也重测（同开了 `holes`；没找到 → 不变）。手画的框（没有 `auto`）不动。

**批量预览** `imageedit_batch_preview`（面板里"预览前 3 页"）：按上面合并一页、自动测，画出处理前（当前的 settings）、处理后两张预览，
不保存。连续请求时只保证最后一个（旧的 `superseded`，同预览）；和 `imageedit_preview` 共用缩小图和"最近 4 张"的预览图。

```ts
BatchPreview = {
  file_id: string
  version_no: number                    // 读到的当前版本号
  changed: boolean                      // false = 处理后参数没变，执行时会跳过
  settings_before: object               // 当前版本的 settings（没有为 {}）
  settings_after: object                // 合并、自动测之后的
  before: EditPreview, after: EditPreview
  elapsed_ms: number
}
```

**执行** `imageedit_batch_start`：

- `projectId` 是当前项目（UUID），`label` 是界面给的说明（文件夹路径，1–200 字，只用来显示），`fileIds` 1–2000 个、不重复、按界面
  显示的顺序；壳生成 `batch_id`（UUIDv7），记录存客户端数据目录，立即返回，在后台按顺序处理，**同时最多 2 页**；
- 同一时间只跑一批：有一批在处理或撤销中（不分项目）时 `busy`。上一批暂停着也可以开新的（旧的不再显示，记录保留到被清理）；
- 每页：合并（同上）→ 自动测 → 从原图生成、编码、封面 → `POST /api/files/{fid}/edit`（`expected_version_no` 是这一页开始时读到的
  版本号，`edit_ops.batch_id` 是这一批的 id）。和修图窗口的保存互不占用（窗口保存照常，内存按预算排队）；
- 结果：成功 `done`；跳过 `skipped`，带原因：`unchanged`（参数没有变化）、`changed`（处理期间这一页出了新版本：409 `conflict`）、
  `deleted`（文件已删除：404）、`too_large`、`unsupported`（原图解不了：`unsupported_format`、`unsupported`、`corrupt`）、
  `source_unavailable`（原图取不到）；其余（连不上、server 5xx、其他拒绝）是 `failed`，带 `{code, message}`，可以重试；
- 暂停：`imageedit_batch_pause` 不再开始新的页，正在处理的做完；401（会话过期、退出登录）、换服务器地址时壳自己暂停
  （`paused_reason` 为 `auth_required`、`server_changed`）；关掉客户端会停，下次启动时这一批是 `paused`（`closed`），没做完的页回到
  `pending`；
- 继续：`imageedit_batch_resume` 接着做 `pending` 的页，`retryFailed: true` 时 `failed` 的也重做（重新读当前版本、重新合并）。

**撤销** `imageedit_batch_undo`：只在这一批没在处理时（`paused`、`finished`、`undo_paused`）；`done` 的页按顺序（同时最多 2 页）
`POST /api/files/{fid}/restore {snapshot_id: before.snapshot_id, expected_version_no: after.version_no}`：201 → `undo: 'done'`；
409 `conflict`（之后又被改过）、404（删了）→ `undo: 'skipped'`，不动；其余 → `undo: 'failed'`，再调一次撤销只重做这些。撤销后
`pending` 的页不再处理。暂停、401、关掉客户端同执行（`undo_paused`）。

**状态** `imageedit_batch_status`：这个服务器地址上 `projectId` 这个项目最近开始的一批，没有为 `null`；`pages: true` 时带每页。
处理、撤销中每页的状态变了发事件 `imageedit:batch {batch: BatchStatus（不带 pages）, page: BatchPage | null}`（批次本身变了时
`page` 为 `null`）。记录只在这台电脑上，最多留最近 20 批。

```ts
BatchStatus = {
  batch_id: string
  project_id: string
  server_url: string
  label: string
  ops: BatchOps
  state: 'running' | 'paused' | 'finished' | 'undoing' | 'undo_paused' | 'undone'
  paused_reason: 'user' | 'closed' | 'auth_required' | 'server_changed' | null
  counts: { total, pending, processing, done, skipped, failed, undo_done, undo_skipped, undo_failed: number }
  created_at: number, finished_at: number | null, undone_at: number | null      // Unix 毫秒
  pages?: BatchPage[]                   // 按 fileIds 的顺序
}
BatchPage = {
  file_id: string
  state: 'pending' | 'processing' | 'done' | 'skipped' | 'failed'
  before: { snapshot_id: string, version_no: number } | null   // 开始处理这一页时的当前版本
  after: { snapshot_id: string, version_no: number } | null    // 这一批生成的版本（done）
  settings: object | null              // 这一页保存的 settings（done）
  reason: 'unchanged' | 'changed' | 'deleted' | 'too_large' | 'unsupported' | 'source_unavailable' | null   // skipped
  error: { code: string, message: string } | null              // failed；undo 是 failed 时是撤销的错误
  undo: 'done' | 'skipped' | 'failed' | null
  updated_at: number
}
```

**错误**（同上面的表，另有）：

| kind | code | 意思 |
|---|---|---|
| `invalid_request` | `invalid_settings` | `ops` 不对、一项都没开 |
| `invalid_request` | `busy` | 已经有一批在处理或撤销 |
| `invalid_request` | `not_found` | `batchId` 不在本机记录里（或不是这个服务器的） |
| `invalid_request` | `invalid_state` | 这一批现在不能这样做（例如处理中撤销、撤销后继续） |

**实现说明**（M12-4a，客户端；不改上面的约定）：

- **检测的算法**（`imaging/imageedit/detect.go`，都在长边 2400 的缩小图上）：
  - 纠斜：灰度 → 阈值（Otsu，且至少比纸面暗 40）→ 去掉和图边连着的深色（黑边、底板）、红色（印章、红头）→ 只留字大小的连通块
    （外接框高 ≤ 图高的 1/25：照片、大片深色、表格框线不算）→ −15°～15° 上做投影（相邻两行像素数之差的平方和），0.5° 粗找、
    0.1° 细找、抛物线插值后按 0.1° 取整。测不出：字太少（空白页）、最好的分数不到各角度中位数的 2 倍（照片、没有成行的字），
    或峰顶在 ±15° 的边上（|角度| > 14.75°：真正的峰多半在范围外，歪得超出 ±15°、照片和图案的纹路，M21-2）。有文字检测
    模型时和模型的文字行互相印证（requirements 5.14）：没把握的文字行（至少 3 行）和投影法差 2° 以上时测不出（M21-2）。
    `imageedit_detect` 给的是测出的原值（含 |angle| < 0.3 的），"< 0.3 不纠"只在批量的合并里做；
  - 去黑边：纸面亮度 P（中间一块的 75% 分位）；比 0.75P 暗（或纠斜后补白的角）的算纸外。每行（列）从图边往里先跳过一圈不暗的
    边（扫描软件补的白框、盖板的白边，最宽长边的 2.5%，M21-2），再往里连着的纸外就是这一行的黑边。一条边算"有黑边"要：
    至少 4 成的行（列）上纸外的深色 ≥ 长边的 0.3%（缩小图上约 7 像素，300 dpi 原图约 1 mm）、纸边是陡的（离纸边 3% 以内有比 0.5P
    还暗的像素：书脊、折痕慢慢变暗的阴影不算）、纸边排成一条直线（稳健拟合的残差中位数 ≤ 长度的 0.5%：照片、图案不算）；
    和图边隔着白框的还要真的黑：每行（列）黑边里最暗的像素，中位数 ≤ 0.28P（复印件底边的灰条、书口不算，灰条上可能印着页码，M21-2）。
    框的这条边取纸边位置的 90% 分位（偏里），再往里跳过纸边的阴影（亮度回到 0.9P，最多 2%），但不越过字（比 0.7P 暗、不和图边
    或黑边连着的像素，留 2 像素；孤立的一个像素是噪点、黑边外面白框里的不算，M21-2）；框边切过和黑边连着的字（压在黑条上的
    页码：伸进纸面 ≥ 长边的 0.3%、横着 ≥ 3 像素、长宽不超过长边的 1/25、至少 5 个比 0.5P 暗的像素）时这条边不裁（M21-2）；没黑边的边
    就是图边，四条边都不裁时为 null。换算到全尺寸时左上取下整、右下取上整。
- **批量预览**取 snapshots 失败时：404 是 `invalid_request`、code `not_found`；server 的其他拒绝是 `invalid_request`，code、message
  是 server 的；连不上是 `network`。`settings_after` 是规整后的写法（同 edit_ops 的 settings：`rotate` 总写，没开的项不写）。
- **ops**：`rotate: 0`、`deskew: false` 和 null 都当没开；`BatchStatus.ops` 是规整后的（没开的项不写）。
- **记录**：`<数据目录>/imageedit/batches/<batch_id>.json`（一批一个，写临时文件再改名），开始、暂停、继续、撤销、做完、退出时
  立即写，页的变化最多每 0.5 秒写一次；写不了时每 0.5 秒重试，开始一批时第一次就写不了是 `internal`（不开始）。最多留最近
  20 批，开新的一批时删最早的。
- **server 上已经有这一批的 edit、记录却不是 done 的页**（退出时取消了、被杀或断电没写盘、响应丢了记成 `failed`、重试时上一次
  请求晚一步提交）靠 server 补回：
  - 派出去处理的页在记录里标"派出去过"（只在记录里，`BatchPage` 不带），发 edit 之前一定写盘；
  - 处理（含继续、重做）时这一页已经有这一批生成的 edit（`edit_ops.batch_id` 相同）就直接算 done（before 取它的上一版），
    不再上传；上传收到 409 `conflict` 时重读一次，是这一批的 edit 也算 done，不是才 `skipped`（`changed`）；上传成功就是 done，
    哪怕同时在退出；
  - 撤销时，派出去过、记录却不是 done 的页先查一次：有这一批的 edit 就补成 done（before 取它的上一版），是当前版本时照常恢复，
    之后又被人改过时 `undo: 'skipped'`；没有就不用撤销（`undo` 仍是 null）；查的时候 401 暂停，连不上等是 `undo: 'failed'`；
  - 撤销时 409 `conflict` 而当前版本正好是 `after.version_no + 1`、恢复到 `before` 的 restore，算撤销成功；重读出错时 401 暂停，
    其余 `undo: 'failed'`（可以再撤销）。
- **原图取不到**：只有原图本身没有下载地址（snapshots 里 `original_url` 为 null，存储停用等）才算 `skipped`
  （`source_unavailable`）；处理期间换了服务器、退出登录时暂停（`server_changed`、`auth_required`），重新登录（来源记录清空了）
  是 `failed`（`source_lost`，可以重试）。
- **命令的细节**：
  - `finished` 而有 `failed` 的页时，`imageedit_batch_resume {retryFailed: true}` 重做这些页（running → 做完再 finished）；
    `finished` 下不带 `retryFailed`、或没有 `failed` 的页是 `invalid_state`；
  - 撤销做完时有 `undo` 为 `failed` 的页，状态仍是 `undone`（`counts.undo_failed > 0`），这时可以再调 `imageedit_batch_undo`，
    只重做这些页（undoing → undone）；`undo_failed` 为 0 的 `undone` 再撤销是 `invalid_state`；
  - 暂停已经停着、做完的批次原样返回状态（不报错）；暂停后还有页在处理（`counts.processing > 0`）时撤销是 `invalid_state`，
    继续可以；这时开始新的一批是 `busy`（等那几页做完，通常几秒）；
  - 退出时最多等 3 秒让正在处理的页做完，之后取消，处理中的页回到 `pending`；
  - `BatchPage` 不带页名（界面自己记）。
- **failed 的 `error.code`**：server 的错误码原样（如 409 `storage_changed`、426 `client_upgrade_required`、5xx），另有壳的：
  `network`（连不上）、`canceled`（处理超过 3 分钟）、`invalid_settings`（这一页现在的参数这个客户端认不了）、`project_mismatch`
  （这一页不在这一批的项目里）、`source_lost`（见上）、`invalid_response`、`io`、`shell_internal`。
- **批量预览**的 `settings_before`：当前版本没有参数（原始上传、重扫、复制，或恢复成没修过的那一版）时是 `{}`。

**实现说明**（M13-2a，客户端；不改上面的约定。参数是在合成的公文扫描件上调的，常量在 `imaging/imageedit` 的 `orient.go`、
`holes.go`、`erase.go`、`adjust.go`，拿到真实扫描件后和 M12 的一起重调）：

- **自动转正**（`orient`，长边 2400 的缩小图上，约 60 ms）：宁可测不出，不转错。
  - 取字同自动纠斜（阈值、去掉贴边的深色和红色），只留宽、高都不超过长边 1/25 的连通块；字太少、太多测不出。
  - 不转、转 90° 两个方向各用投影找倾斜（±15°），把字转正后按行切开，在每一行里数标点：中文横排的全角标点（，。、）在字格
    左下——比字小得多（长边 ≤ 0.42 行高）、同一行里没有别的块和它横向重叠、一边紧挨着字（空隙 ≤ 0.4 行高）、另一边空着
    （≥ 0.45 行高，行末也算）。在行的下部（中心 ≥ 0.6）贴左边的是"正"的一票，上部（≤ 0.4）贴右边的是"倒"的一票，下部
    贴右边、上部贴左边的是"不像横排"的一票。同时量笔画：短的横向连续墨 / 竖向的平均长度（宋体、仿宋竖笔粗，字正着或倒着
    时 > 1，横躺着时 < 1）。
  - 定方向：笔画比 ≥ 1.05 的那个方向（另一个 ≤ 1/1.05）上，相邻两行的空隙中位数 ≥ 0.3 行高（有行距：竖排的页在字正着的
    方向上只有字距），"正"的票 ≥ 5 且 ≥ 3 倍（"倒" + "不像横排"）、另一个方向的票合计不超过它的 1/3 → 这个方向；"倒"同理
    → 再加 180°。测不出：空白页、照片、以表格为主、字很少（标点不到 5 个）、竖排（有没有标点都是）、标点居中的字体（苹果的
    黑体）、很小很浅的字。
  - `imageedit_detect` 里 orient 测出时，`full_width`、`full_height` 是按测出的方向算的（测不出时按 `settings.rotate`）；
    批量里测出的方向和这一页现在的 `rotate` 一样时 rotate 不变。
- **找装订孔**（`holes`，同去黑边的图上，约 35 ms）：
  - 纸外同去黑边（比纸面暗、和图边或纠斜补白的角连着）；每行、每列的纸边是纸外以内的第一个像素。墨 = 比局部纸色（约 10 mm
    的格子里亮度的 90% 分位、3×3 格取最大）暗 max(14, 7%) 以上的像素，按 8 连通分块。
  - 像孔的块：直径 3.5–11.5 mm（按 DPI 换算，没写按 300）、宽高比 ≤ 1.2、面积是内切椭圆的 0.88–1.10（实心的圆：○〇◎、
    字都不是）、边上的点到中心距离的变异系数 ≤ 0.12、有颜色的像素不到 1 成（红章不是）、中心离最近的纸边 ≤ 25 mm、周围
    一圈（离中心 1.25 倍半径起、宽 max(1.5 mm, 0.6 倍半径)）在纸上的部分至少 4 成且其中的墨不到 3%（周围是空白的纸）。
  - 排成一排：同一条纸边旁边、离边的距离差 ≤ max(2 mm, 0.25 倍直径)、直径差 ≤ 1.25 倍、亮度差 ≤ 60 的分成一组，2–6 个、
    沿边相邻至少相距 max(20 mm, 3 倍直径)、整排的中心离这条边的中点不超过边长的 20%；同一排的位置上还有大小形状一样、
    但周围有字或离边稍远的圆块（列表的 ●、表格里的一列 ●）时整组不算。一个孔不算。
  - 框是孔的外接框往外扩 max(0.8 mm, 0.2 倍直径)，换算到全尺寸（左上取下整、右下取上整），所以盖住孔边的阴影和模糊。
  - 找不到的：只剩一道月牙阴影、颜色很浅的孔影（比纸色暗不到 7%），贴到纸边、和底板连上的孔，单个的孔。
- **擦除的填色**：每个框外一圈（离框 0.3 mm 起、宽 1 mm 的环，出图的部分不算）里亮度不低于"环上亮度的 90% 分位 −
  max(12, 15%)"的像素算纸（字、黑线、黑底板、孔的阴影不算）；四条边各按 2 mm 一段取纸的平均颜色（没有纸的段用同一条边上
  最近的段），段之间线性过渡；框里每个像素按 Coons 曲面（四条边的线性混合减四个角的双线性）过渡。贴着图边、那一边没有环时
  用对边的颜色。1 位黑白的原图填白。整数运算。
- **亮度、对比度**：一张表，彩色三个通道共用：`out = clamp(round((v − 128) × k) + 128 + round(1.28 × b), 0, 255)`，
  对比度 c ≥ 0 时 k = (100 + 2c)/100（最大 3 倍），c < 0 时 k = (100 + 0.8c)/100（最小 0.2 倍）；亮度 b 最多 ±128。
  纸面（约 240）在 128 上面，加对比度时纸更白、字更黑。
- **灰度**：开了灰度的彩色原图按彩色解码、做到亮度对比度为止（背景白化保住的红章颜色、亮度对比度都在彩色上），再按
  0.299/0.587/0.114 转灰度，编码成灰度（JPEG、PNG、TIFF）；预览也一样（`color_mode` 是 gray）。开了二值化时同 M12-5：一开始
  就转灰度，之后几步（含亮度对比度）在灰度上做。灰度、1 位黑白的原图开不开一样。
- **批量**：合并的顺序同上面的约定（转正或旋转 → 纠斜 → 去黑边 → 去装订孔 → 清理几项 → 亮度对比度 → 灰度 → 二值化）。灰度、
  亮度对比度和二值化一样会改输出格式或内存估算，所以先合进初始参数（这时还不知道原图是不是彩色，先按彩色写上灰度；原图
  不是彩色时合并的结果里不写，输出一样）。M14 起背景白化、锐化同样先写上，原图是 1 位黑白时合并的结果里不写（书脊阴影
  也不写）：这几项对它没有效果，不写才和原来的参数一样、算"没有变化"跳过，不出一个像素不变的新版本、不把驳回的页送回重审。
- **内存**：开了灰度的彩色原图整张处理按 3 个通道估算（输出按 1 个）；擦除在没转过的图上先复制一份（同旋转、纠斜的 2 倍）；
  批量里自动检测另占的从 64 MB 改成 96 MB（转正一步分配约 66 MB）。
- **耗时**（M3 Pro，A4 300 dpi 彩色 JPEG）：缩小图上转正约 60 ms、找装订孔约 35 ms；批量一页（解码 + 转正、纠斜、找装订孔
  + 擦除 + 亮度对比度 + 灰度 + 编码，不含上传）约 0.3 秒。

**实现说明**（M14-2c，客户端；不改上面的约定。参数是在合成的公文扫描件上调的，常量在 `imaging/imageedit` 的 `sharpen.go`、
`orient.go`，拿到真实扫描件后和 M12、M13 的一起重调）：

- **锐化**（`sharpen.go`）：USM，只做在亮度上。Y 是亮度（灰度图就是像素，彩色按 0.299/0.587/0.114），B 是 Y 的高斯模糊，
  d = Y − B：|d| ≤ 阈值的不动（纸面的颗粒、JPEG 的噪点），阈值到 2 倍阈值之间按 (|d| − 阈值) / 阈值 逐渐加上，≥ 2 倍的整个加上：
  Y' = Y + 强度 × d。再限制过冲：Y' 不超过 Y 的 3×3 邻域里最亮的（不比旁边的纸白，不出白边）；比 3×3 里最暗的（lo）还暗的
  部分按 3×3 的反差留：lo 不到 3×3 最亮的 60% 时留一半（模糊成灰的细笔画能加深，粗笔画、红章的边上不起明显的黑圈），超过
  75% 时不留，之间按比例（M14-4b：纸挨着涂白的框边、纠斜和弯曲矫正补白的地方，纸比白的暗不到四分之一，原来留一半时纸那一侧
  起一条暗线：合成的纸 200 挨着涂白、600 dpi、大，紧挨的三列平均 −22.5 / −16.6 / −10.9，现在 −2.5 / −2.5 / −2.6，剩下的是纸面
  ±3 的颗粒被拉到 3×3 最暗的那一级）。灰度图写 Y'；彩色三个通道各加同一个 Y' − Y（碰到 0、255 截断），色相不变、不出彩边。

  | 档 | σ | 300 dpi 约 | 强度 | 阈值（亮度级） |
  |---|---|---|---|---|
  | `small` | 0.08 mm | 0.9 像素 | 0.75 | 4 |
  | `medium` | 0.10 mm | 1.2 像素 | 1.2 | 4 |
  | `large` | 0.13 mm | 1.5 像素 | 1.8 | 5 |

  σ 按原图 DPI（没写按 300；低于 200 的按 200——标成 72、96 dpi 的扫描件多半是软件的默认值，按它换算 σ 只有零点几像素，
  锐化不起作用：scan-blur 标成 72 dpi 时三档都一个像素不变，现在改动 8.1% / 10.4% / 10.9% 的像素；200 dpi 时各档约 0.63、
  0.79、1.02 像素）× 缩小的比例换算，取到 1/16 像素，不到 0.25 像素（缩得很小的预览）不锐化；核半径 ceil(3σ)，权重换成和为
  4096 的整数，横、纵两遍整数卷积（对称的两个抽头一起乘），增量查表；多线程按行分段（每段 64 行，都读同一份不变的亮度），
  同一组参数结果一样。1 位黑白的原图不锐化（M14-4b 起开不开二值化都是）。内存：读上一步的图、写新图（灰度直接读像素，彩色
  另算一份亮度，每像素 1 字节）。耗时（M3 Pro，A4 300 dpi）：全尺寸约 15–25 ms，预览（长边 2400）约 6–9 ms；A3 600 dpi 灰度
  83 / 108 / 130 ms、彩色 103 / 128 / 149 ms。效果（合成的公文，先按 σ 1.0–1.6 像素模糊）：σ 1.0 的那页字边 10%–90% 的过渡
  从 2.67 像素到 2.31 / 2.05 / 1.66，纸面亮度的标准差不变（2.82），字边 3 像素内比纸白的像素 0（M14-4b 改暗边的规则后，在
  对比页的局部上另一种量法：改前 2.39 / 2.17 / 1.91，改后 2.39 / 2.17 / 1.90）。
- **黑白存 TIFF G4**（`g4.go`、`encode.go`）：自己写的 T.6 编码器：每行记下变化点，和上一行（第一行对假想的全白行）按通过、
  垂直（|a1 − b1| ≤ 3）、水平三种模式编码，游程码是 T.4 的表 2、表 3（超过 2560 的先写若干个 2560 的扩展组合码），不用扩展码
  （非压缩模式）；高位在前，最后写 EOFB（两个 EOL）、补齐到整字节；像素 < 128 算黑。文件是小端的经典 TIFF：文件头、一个条带
  （从偏移 8 起）、IFD0：ImageWidth、ImageLength（LONG）、BitsPerSample 1、Compression 4、PhotometricInterpretation 0
  （WhiteIsZero：G4 的黑游程就是黑，x/image/tiff、libtiff、server 导出 PDF 的 CCITTFaxDecode 不写 BlackIs1 都这样理解）、
  FillOrder 1、StripOffsets、SamplesPerPixel 1、RowsPerStrip = 高、StripByteCounts、XResolution / YResolution（dpi/1，原图有 DPI
  时）、T6Options 0、ResolutionUnit 2（英寸），再加 EXIF 的几项（见下）。用 `golang.org/x/image/ccitt` 的解码器做往返测试（随机、
  全白、全黑、细线、棋盘、宽 1、奇数宽、0–5200 的游程），客户端的 imgdecode、切块解得了。server 的上传检查收，导出 PDF 时原样
  嵌入（CCITTFaxDecode，`/K -1 /Columns 宽 /Rows 高`，不写 BlackIs1）。
  大小和编码耗时（A4 300 dpi，M3 Pro；1 位 PNG 是 M14 之前的写法）：公文正文 104 KB → 53 KB（29 ms → 7 ms），以表格为主的页
  57 → 27 KB，彩色公文二值化 110 → 56 KB（libtiff 写的同一页 G4 是 54 KB）；抖动的照片（1 位、误差扩散）G4 是 2.7 MB，PNG 681 KB
  （G4 按行编游程，不擅长这种）。
- **ICC 和 EXIF**（`meta.go`，保存时从原图文件读，`encode.go` 写）：
  - 读：JPEG 在 SOS 之前的段里第一个 APP1 `Exif\0\0`、所有 APP2 `ICC_PROFILE\0`（按序号拼，缺段、重复、段数前后不一致就不要）；
    PNG 逐块读到 IEND：IDAT 之前的第一个 iCCP（zlib 解开）、第一个 eXIf，块的 CRC 要对；TIFF 第一个 IFD 的 34675（UNDEFINED 或
    BYTE）和文字标签、34665 指向的 Exif 子 IFD；WebP 的 ICCP 块、EXIF 块（前面多写了 `Exif\0\0` 的也认）。EXIF 大端、小端都认，
    只取 8 项、类型要是 ASCII（到第一个 NUL 为止，全是空白、超过 4 KiB 的不要）。ICC 要像个配置文件：≥ 132 字节、头里的长度不超过
    实际长度（多出的截掉）、`acsp`、设备类是 mntr / scnr / prtr / spac、颜色空间是 RGB 或 GRAY（CMYK、Lab 的不认），最大 8 MiB。
    防坏数据：偏移、长度越界的不读，段和块最多看 65536 个，一个 IFD 最多 1024 个条目；读不出的部分当没有。
  - 写 ICC：结果是彩色而配置文件是 RGB、或结果是灰度而配置文件是 GRAY 时原样写（彩色开了灰度、黑白、CMYK 原图都不写）：JPEG 的
    APP2（每段最多 65519 字节，最多 255 段）、PNG 的 iCCP（名字 `ICC Profile`）、TIFF 的 34675（UNDEFINED）。
  - 写 EXIF：新写一段小端的 TIFF 结构：IFD0 里有的文字标签（ImageDescription、Make、Model、DateTime、Artist、Copyright），有拍摄
    时间时加 34665 指向 Exif 子 IFD（ExifVersion `0230`——子 IFD 必有的一项——和 DateTimeOriginal、DateTimeDigitized），没有 IFD1
    （缩略图）；JPEG 写成 APP1（放不进一段时不写），PNG 写成 eXIf（在 IDAT 之前），TIFF 直接写在自己的 IFD0 和 Exif 子 IFD 里。
    方向、缩略图、GPS、Software、厂商私有的都不带，server 读出的方向是 1。
  - 位置：JPEG 是 SOI、APP0（JFIF，有 DPI 时）、APP1、APP2…，之后是 Go 编码器写的内容；PNG 是 IHDR、iCCP、pHYs、eXIf、IDAT。
    预览图、封面不带。
- **仿宋、楷体的自动转正**：仿宋的横竖笔画差不多粗，字正着时笔画比只有 1.00～1.09，`orientStroke` 从 1.05 降到 1.02（转错仍靠
  行距和标点的票挡住）。合成公文（直接读华文仿宋、楷体的字体文件，三号、四号字，转 0 / 90 / 180 / 270，歪 −8°～8°）：楷体
  横排 40 页都测出、都对（改前改后一样）；仿宋横排 40 页测出 32 页、都对（原来 19 页）；竖排的仿宋、楷体 32 页都测不出。M13 的
  全部样本重跑：转错仍是 0，原来测得出的都还测得出（M12-5 的样本多测出 1 页）。

**实现说明**（M14-2a，M14-4a 审查后修改；客户端，不改上面的约定。参数是在合成的书页扫描件上调的，常量在 `imaging/imageedit` 的
`dewarp.go`、`spine.go`，拿到真实扫描件后和 M12、M13 的一起重调）：

- **弯曲矫正的网格和插值**（`dewarp.go`）：检测给出的网格是 25 × 8（200 个点；横着密——书脊旁弯得急，竖着疏——行的弯法沿书脊
  方向变得慢），网格点 i 在像素坐标 x = i / (cols − 1) × 宽 − ½（第 x 列在网格上的坐标是 (x + ½) / 宽 × (cols − 1)，竖着同理）。
  D 在网格点之间用 Catmull-Rom 三次样条插值，先竖着、再横着；两端外面各补一个按直线延长的点（p(−1) = 2p(0) − p(1)），所以没有
  折角、只有两个点时就是直线、直线（倾斜）能原样还原。全是整数：权重是 2^14 的定点数（和正好是 2^14），位移换成 2^16 的定点
  像素，取像素在竖直方向上按 1/256 像素线性插值，图外（含上下边外的半个像素）算白。预览和保存同一套，网格按比例。
- **检测**（长边 2400 的缩小图上）：
  1. 取字同自动纠斜（Otsu 且比纸面暗 40 以上、去掉贴边的深色和红色、只留宽高不超过长边 1/25 的连通块），字高 em 取块高的 80%
     分位；小于 0.2 em 的块（噪点、阴影里的斑）不要。块少于 50 个、墨超过 3 成、em 不到 8 像素（字太小，行中心量不准；M21-2
     从 5 提高：超长折页缩到长边 2400 后字高 7 像素，误测）测不出。
  2. 连成行：每行像素里相隔不超过 1.5 em 的墨连起来，8 连通分块；每列厚度的中位数超过 1.8 em 的块（几行连在一起、竖排、图）
     不算。每块按 1 em 一段，取各列上沿、下沿的中位数（厚度不到 0.5 em 的列——标点、一横——不算），中点是这一段的行中心。
     被标点隔开的几段（相隔 ≤ 4 em、接口处中心差 ≤ 0.45 em）连成一行；每段用前后各 2 段的直线拟合平滑（偏离 > 0.12 em 的先
     去掉，最多去两个；行末弯得急的地方不被拉平）。短于 8 em、或不到最长那行 3 成的行不用。
  3. 去掉整页的倾斜：各行相隔 2 段的局部斜率按 0.001 一格做直方图，±3 格三角平滑后的峰、再取峰两边 0.004 以内的平均（弯的地方
     斜率散开，不影响峰）。每行中心减去 斜率 ×（x − 图宽/2），目标高度 T 取中位数，位移 = 中心 − T。
  4. 拟合：网格值用最小二乘拟合各行各段的位移（基函数就是上面的插值），加惩罚：横向二阶差分 0.005、竖向二阶差分 0.05、一阶
     差分 0.0005（都乘每个网格点平均的观测数；没有字的地方——书脊旁、两页之间——平滑地延续）；有字的范围（最左、最右的段，
     最上、最下的行）外面的相邻网格点之间一阶差分的惩罚是 0.3，拉平、不外推（M21-2：原来顺着弯往外延，平扫的页上页边被挪
     1～2 mm、表格页的角被拉起 2% 图高）；稳健：残差超过
     max(3 倍均方根, 0.15 em) 的去掉再拟合，共三遍。最后把第 3 步的倾斜加回网格，所以矫正后的行是水平的（批量里纠斜后剩下的
     不到 0.3° 也一起拉平；纯粹的倾斜不会单独测出网格，见下）——只在倾斜不超过 0.3° 时（M14-4a）：更歪的（没纠斜的页）加回去是
     竖直方向的错切，竖笔画跟着斜、字成斜体，所以不加，倾斜估得不准而拟合进网格的一点（拟合值的平面里随 x 变的部分）也去掉，
     只拉弯、不拉斜（歪 1°、3°、6° 的弯页网格里的错切 ≤ 0.04°，原来约 0.9°、2.8°、5.9°）。位移取整、限制在 ±1000。
  5. **测不出（null）**，满足任何一条：行不到 5 行；相邻行（横向重叠、按 T 排）的间距中位数不在 1.3–3.0 em（竖排的字排整齐了
     也连成"行"，但只隔一个字距；表格一行行的格子、照片的纹路隔得远）；有上下邻行的行不到 6 成；离群的观测超过 1 成；用上下
     邻行插值预测每段位移，误差的均方根 > 0.8 × 位移的均方根（相邻行弯得不一样：手写、图案、照片）；拟合残差的均方根 > 0.35 ×
     弯曲幅度；**行本来就直**：弯曲幅度 < 12（图高的万分之一，即 0.12%，A4 300 dpi 约 4 像素），或不到 0.25 个字高（M21-2：
     真实的平扫页上行中心有 0.1～0.15 em 的起伏，原来一卷 202 页里 12 页被当成弯的）。弯曲幅度 = 拟合值（在有字的
     地方）去掉平面 a + b·x + c·y（倾斜、整体挪动和缩放不算弯）之后的 99% 分位。位移全是 0 时也是 null。测不出时内部记下是
     哪一条挡的（`dewarpDetail`，测试用）。
  6. 检测用浮点（最小二乘、Cholesky 分解）：arm64 上编译器会把乘加融合成一条指令（FMA），x86 上不会，所以不同 CPU 上临界的页
     可能差一点（测得出、测不出，或网格差 1）；保存时按记下的网格生成（整数），是确定的。
- **生效和检测的图**：`beforeCrop` 的预览、擦除框、裁剪框都在矫正之后；`imageedit_detect` 的 `crop`、`holes` 在矫正之后的图上找，
  纸外的起点除了纠斜补白的角还有矫正挪出图补的白（同一套变换转一张全黑的图，变白的就是）。网格的去留只在合并里定：没开
  `dewarp`、原来有网格而 rotate 或纠斜角度变了的按新的图重测（测不出就去掉），其余情况原来的网格原样留着；`imageedit_detect`
  同一次里测出新的方向、角度时同样重测再给 `crop`、`holes` 用。合并、检测命令里转过、纠斜、矫正之后的缩小图和图外掩码按
  （方向, 角度, 网格）留着上一次的（`Preview.Detector`），测纠斜、测弯曲、去黑边、找装订孔不重复转。
- **书脊阴影**（`spine.go`，在裁剪之后的图上，预览和保存同一套，尺寸按毫米换算，全是整数）：
  1. 纸面亮度：1.5 mm 的格子，和背景白化的纸色格子同一套（M14-4a 起共用一个函数）：全白（≥ 253）的像素占一半以上的格子不到
     全图一半时不算、过半时算 255，其余格子取不全白的像素亮度的 90% 分位。
  2. 两个方向各做一遍：沿书脊分 8 段，每段每格取这一列（行）上各格的 75% 分位，得到每段一条纸面亮度曲线；各段的中位数是整页的。
  3. 找带，都是从书脊那头往纸面走：贴边的从图边起，先跳过贴着边、暗到纸面 50% 以下（M21-3，原来 35%）的黑边（不动）；两页摊开的在 30%–70% 里找
     最暗的一格，从它分成两半，每一半当作书脊在这一头的一页，和贴边的同一套判断（书脊那头不跳黑边），两半都成立才算（M14-4a：
     原来中间的每侧 ≤ 15%、参考窗口 1/5、带外 1/6 和贴边的不一致，同一条阴影贴边找得到、放在两页摊开的中间找不到）。往纸面走到
     亮度连着 3 格回到旁边纸面的 97%（旁边纸面取带外紧挨着的 max(4 格, 这一页长的 1/4) 的中位数，迭代三次；判断、提亮都用这同
     一个窗口）。成立要：最暗处比旁边纸面暗 ≥ 6%；宽 ≥ 4 mm、≤ 这一页（一半）长的 30%；带里相邻两格的亮度差 ≤ 阴影深度的 45%
     （逐渐变暗；陡的是黑边、底板、照片和表格的边）；带外的纸面至少有这一页（一半）长的 1/3、是平的（5%–95% 分位差 ≤ 8%）；
     有数据的段至少一半，其中 ≥ 70% 的段上这条带的深度不小于整条的一半。左、右、中间、上、下、横着的中间六处里取深度 × 宽度最大
     的一条；另有一条也成立、深度不小于它一半的（几条边都暗：纸边阴影、暗角），一条都不算。
     **M21-3**（真实件 202 页上调）：贴边的只找沿纸的长边的（竖版的页找左右，横版的页找上下；差不多是方的两个方向都找）——沿
     短边贴着上下页边的暗带是页边的阴影；整条找不到时再试只在一头的阴影：从图的一头起连着的 7、6……2 段的曲线，同样的判断，
     这几段每段都要有、深度不小于整条的一半，取最长的（折页图纸中间的折缝只在下面 2～4 段）。分数是深度 × 宽度 × 段数。
  4. 提亮（M21-3 起，按格子算）：提亮的段是整条，或只在一头的那几段再往另一头延长到这条带不到 6% 深为止（头尾 6 格里逐渐减到
     不提亮）；提亮的格子是带里，再往纸面那边多带宽的一半。每格的纸面值是格子里像素的中位数（彩色图 R、G、B 各自；压着字、线
     的格子不算），沿书脊 ±3 格取中位数，垂直书脊按 1:2:1 平均（书脊那头的一格不平均）；系数 = 同一行旁边纸面 / 纸面值，1–4 倍；
     每个像素的系数在格子中心之间双线性插值；乘上去以后跟纸面差得不多的颗粒离纸面的差缩回约 1 倍（按亮度定，各通道同一个比例，
     颜色不变）。M21-3 以前的做法：每段平滑（段间 3 段的中位数，格间 3 格的平均，每一页——两页摊开的每一半——两头的格子不平均）；带里每格的系数 =
     这一段旁边纸面（同上的参考窗口的中位数；两页摊开的两半各用自己那边的）/ 这一段的纸面亮度，1–4 倍（256 的定点数），带外 1；每个像素的系数在格子中心之间、段中心之间线性插值（图边上在最外的
     格子中心外按直线延长），各通道乘同一个系数（超过 255 的取 255）。找不到时原样返回，输出逐像素和没开一样。1 位黑白的原图不做。
  5. 合成时的"没找到"（M21-3，能力 `imageops4`）：`imageops` 的合成里记下了 `spine` 时，在预览的缩小图上按最后的参数生成到这一步的
     输入（同 `Render`：转、纠斜、矫正、擦除、裁剪）用同一个找法（1–3）找一次，找不到记 `nothing`、不写进参数；批量（`BatchOps.spine`、
     `imageops_batch_start` 里的 `spine`）每页一样。保存时在全尺寸上照旧再找，挨着门槛的页预览、保存可能不一样。
- **内存**：生成时每一步只同时留两张图（上一步的做完就不再引用，转正后的原图也是），几何一段按 2P 估，开不开弯曲矫正一样
  （M14-4a；原来转正后的图整个生成期间都留着，开了弯曲矫正按 3P 估，批量一律按开着估）。A3 600 dpi 彩色（7000 × 9900）纠斜 +
  弯曲矫正 + 书脊阴影，做弯曲矫正时活着的数据 595 MB → 397 MB。书脊阴影在自己的副本上提亮（上一步的图不能改时复制一份，2P）。
  缩小图上测弯曲一共分配约 35 MB（原来约 60 MB：取字的连通块只打一遍标签，每列上下沿在打标签时累计），在批量自动检测另占的
  96 MB 里（各项检测依次做，上一次的几何留着，约一张缩小图加一张掩码）。
- **耗时**（M3 Pro）：缩小图上测弯曲约 51 ms（原来约 60 ms）；批量合并（纠斜 + 弯曲矫正 + 去黑边 + 找装订孔，缩小图上）约 136 ms
  （原来约 160 ms，分配 183 → 134 MB）；弯曲矫正的生成每行先算各列的位移、横向的权重和下标预先展平（结果逐字节不变）：A3 600 dpi
  彩色 98 → 63 ms，纠斜 + 弯曲矫正 + 书脊阴影整段 200 → 165 ms。
- **合成样本上的结果**（书页弯曲按平板扫描仪的透视模型生成，见对比页 `doclite-project/doclite-m14-compare/a/`）：弯的 12 页都测出，
  行中心线的起伏（每行峰谷差，300 dpi）平均 16.3 → 1.9 像素、最弯的一行平均 37.5 → 4.6 像素；没弯的 26 页（公文、书页、表格、
  竖排、照片、空白、黑边、深色块、偏暗、光照不匀、手写样、只有阴影的）和 M12、M13 的 158 页（转正纠斜后、不转不纠斜各测一次）
  一页都没测出网格。阴影 15 页都找到，阴影带纸面和旁边的差平均 −59 → −4，带里字的对比度（(纸 − 字)/纸）0.61 → 0.61；没阴影的
  23 页和 M12、M13 的 144 页（1 位黑白的 14 页不做）开了书脊阴影逐像素不变。M14-4a 改完重跑（原样本已清掉，按测试的画法重建：
  弯的书页放大到 A4 300 dpi、阴影页、M12/M13 的合成页和各对比页里的图，共 347 张）：弯的 12 页都测出，行起伏平均 16.5 → 2.4、
  最弯的一行 30.0 → 4.2 像素（和改前一样）；没弯的页误测 0；阴影 5 种 × 左右上下和两页摊开（竖、横）共 30 处都找到（改前两页
  摊开的有一种找不到），带里纸面和旁边的差 −64 → −8，字的对比度不变；两页摊开时书脊正中 4 像素处提亮后和旁边纸面还差 18（改前
  同样几种差 22）；更宽的（超过一页的 30%）改前改后都不做。没阴影的页
  逐像素不变；纠斜、去黑边、装订孔、转正、清理的结果和改前逐项相同。
- **做不到的**：书脊旁被压窄的字不展宽、透视造成的字变斜不改（只上下挪）；弯的地方要有成段的横排正文（每页 5 行以上、行长、
  行距正常），以表格为主、竖排、手写、字少的页测不出；没有字的地方（页边、两页之间）按拟合平着延续，不一定贴合纸的真实形状；
  两页摊开时书脊正中最暗的一两毫米（阴影的尖）提不满，留一条细的灰线（M14-4a 起两半各自不跨中间平滑，细了一些）；阴影只处理一条，整页另有渐暗、几条边都暗的页不做。

### 图像处理的操作（能力 `imageops`，M17）

requirements 5.12"编辑器""图像处理页 /image"（M17 改版）：界面不再给一整组 settings，只给**一串操作**（用户在这张图上依次点的动作），
壳把它们叠到这一页当前的参数上、自动的自己测、仍然从原图生成。单页预览、单页保存、批量用**同一份合成代码**（`imaging/imageops`）。
来源除了项目里的页，还可以是用户选的本机图片；结果除了存成原位置的新版本，还可以当新文件传到一个文件夹、或写到本机文件夹。
`imageedit` 的命令都留着（旧界面用的），新界面只用到其中的 `imageedit_batch_status / pause / resume / undo` 和两个事件。

| 命令 | 参数 | 结果 |
|---|---|---|
| `imageops_pick_local` | `{mode: 'files' \| 'folder'}` | `LocalPick` |
| `imageops_take_drop` | 无 | `LocalPick`（M17-10）：取走拖进图像处理页的文件、文件夹，登记成这一组本机图片；没有时 `cancelled: true` |
| `imageops_local_clear` | 无 | `null` |
| `imageops_preview` | `{source: Source, ops: Op[], fresh?: boolean}` | `OpsPreview` |
| `imageops_save` | `{fileId, expectedVersionNo, ops}` | `EditSaveOutcome`（同 `imageedit_save`，另带 `changed: boolean`） |
| `imageops_pick_output_dir` | 无 | `{cancelled: boolean, dir_token: string \| null, path: string \| null}` |
| `imageops_batch_start` | `{projectId, label, sources: BatchSource[], ops, current: number \| null, dest: Dest}` | `BatchStatus` |
| `imageops_models` | 无 | `{available: boolean, reason: string \| null}`（能力 `imageops2`，M18-4b）：修图用的模型（推理库、方向和文字检测模型）在这台电脑上能不能用。第一次调用时等模型加载完（第一次启动要把推理库解到数据目录，可能要一两秒），之后马上返回。`available: false` 时 `reason` 是给人看的原因（不带路径）；这时自动类的检测用规则法，文字增强用不了 |
| `imageops_seals` | 无 | `{available: boolean, reason: string \| null}`（能力 `imageops3`，M19-6）：现在能不能找印章（印章增强要服务端的检测接口找章框）。只管服务端这一头，**每次调用都现问**已配置的服务器（不在整个运行期记死），见下面"找印章" |

```ts
Source      = { fileId: string } | { localId: string }
BatchSource = { fileId: string, name: string } | { localId: string }   // name：这一页的文件名（存成新文件时用；界面自己知道）
Dest        = { type: 'inplace' }                       // 原位置：每页一个 edit 新版本（来源必须全是 fileId）
            | { type: 'folder', folderId: string }      // 当新文件传到这个文件夹（走普通上传）
            | { type: 'local', dirToken: string }       // 写到本机文件夹（来源必须全是 localId；dirToken 来自 imageops_pick_output_dir）
```

**本机图片** `imageops_pick_local`：壳自己弹系统对话框（选多个文件，或选一个文件夹——只取直接放在里面的），页面给不了路径。
**拖进来**（M17-10）：窗口打开了 Wails 的文件拖放（`EnableFileDrop`）。页面在图像处理页的根元素上写 `data-file-drop-target="image-local"`；从系统把文件、文件夹拖到它上面松开，壳记下路径、发事件 `imageops:drop`（`{count}`），页面确认（有没保存的操作、批量进行中）后调 `imageops_take_drop` 取走：文件夹换成直接放在里面的文件，之后同 `imageops_pick_local`（排序、上限、读不了的进 `skipped`）。落点不是这个元素的拖放不理。拖动悬在上面时运行时给元素加类 `file-drop-target-active`。路径经运行时的 `Window.FilesDropped` 交回壳（白名单放行了这一个方法，见"运行时白名单"），页面自己也能发这个调用——等于页面能把任意路径登记成本机图片（只读图片、只在图像处理页用；每次写日志），这是"页面给不了路径"的一个例外。devshell 用 `POST /__devshell/drop {paths}` 模拟。

选出来的是"这一组本机图片"，同一时间只有一组：再选一次换掉上一组，`imageops_local_clear`、换服务器地址、退出登录时清掉。
格式和读不读得了按上传的规则（文件头 + 壳解码的内存预算）；按文件名自然排序；最多 2000 张，多的不要并在 `truncated` 里写总数。

```ts
LocalPick = {
  cancelled: boolean
  items: { local_id: string, name: string, size: number, width: number, height: number, dpi: number | null,
           color_mode: 'bw' | 'gray' | 'color', mime_type: string }[]
  skipped: { name: string, reason: 'unsupported' | 'corrupt' | 'too_large' | 'not_image' }[]
  truncated: number | null          // 选中的超过 2000 张时是总数
}
```

`local_id` 是壳给的不透明编号，只在这一组里有效。缩略图 `/shell/img/local/<local_id>.jpg`（按封面的规则现做，长边 360）。

**操作** `Op`（最多 50 个，按用户做的先后排）。框的坐标都是**做这个操作时用户看到的那张图**（前面的操作都做完之后的全尺寸输出）上的整数像素：

```ts
Op =
  | { type: 'rotate', by: 90 | 270 }                    // 右转 = 90，左转 = 270
  | { type: 'orient' }                                  // 自动摆正
  | { type: 'deskew' }                                  // 自动纠斜
  | { type: 'deskew_by', angle: number }                // 角度滑杆：在原来的角度上再加，0.1 一档          【手动】
  | { type: 'crop_auto', mode: 'cut' | 'fill' }         // 去黑边
  | { type: 'crop', x, y, w, h: number, mode: 'cut' | 'fill' }   // 裁剪框                                【手动】
  | { type: 'dewarp' }                                  // 展平书页
  | { type: 'spine' }                                   // 去书脊阴影
  | { type: 'holes' }                                   // 去装订孔
  | { type: 'erase', boxes: { x, y, w, h: number }[] }  // 擦除框                                          【手动】
  | { type: 'despeckle' | 'whiten' | 'seal' | 'text_enhance' | 'sharpen', level: 'small' | 'medium' | 'large' }
                                                        // seal：印章增强（M18-4a），text_enhance：文字增强（M18-4b）；这两个要能力 imageops2
  | { type: 'despeckle' | 'text_enhance' | 'sharpen', level: 'small' | 'medium' | 'large', boxes: Box[] }
                                                        // 框选（M22-3，能力 imageops6）：只处理框里的，1–30 个框            【手动】
  | { type: 'grayscale' }
  | { type: 'binarize', threshold: number }             // 0 = 自动，1–255
  | { type: 'adjust', brightness: number, contrast: number }     // 在原来的值上再加
  | { type: 'adjust', brightness: number, contrast: number, boxes: Box[] }
                                                        // 框选（M22-3）：框里的亮度、对比度就是这两个数（各 −100～100，不能都是 0；
                                                        // 不是"再加"），1–30 个框                                          【手动】
  | { type: 'photo_boxes' | 'seal_boxes', add?: Box[], remove?: Box[] }
                                                        // 手画、删照片框 / 章框（M22-3）：add 是这次画的（看到的图上的像素），remove 是
                                                        // 要删的（预览结果 boxes 里的 box 原样给，原图坐标）；两样至少有一个框      【手动】
Box = { x, y, w, h: number }
```

**合成**（一页）：起点是这一页当前版本的 `edit_ops.settings`（没有就是空；本机图片总是空），原图是当前版本的 `base_snapshot_id`
（为空就是它自己；本机图片就是那个文件）。依次叠每个操作，结果是一组普通的 settings（写法、校验、固定的生效顺序都同 `imageedit`）：

- `rotate`、`orient`：同 `BatchOps.rotate` / `orient`（转角叠加或写成测出的角度，已有的裁剪框、擦除框跟着转；网格重测）；
- `deskew`：测出的角度写进 `deskew`；|角度| < 0.3 → `deskew` 写成 null（同 `BatchOps.deskew`；原来就没有纠斜的记 `nothing`，原来有的记
  `applied`）；测不出 → 不变；`deskew_by`：原来的角度（没有当 0）加上它，限制在 −15～15；
- `crop_auto`、`crop`：换算到 settings 的坐标系（已有 `cut` 的裁剪框时加上它的左上角），再和已有的框**取交集**（`mode` 用这次的）；
  手画的 `crop` 交集为空是 `invalid_ops`；`crop_auto` 测出的框和已有的框没有交集时这个操作记 `nothing`、裁剪不变（自动的操作不让整页失败）；
- `erase`、`holes`：换算坐标后加进 `erase`（`holes` 的带 `auto: true`，换掉原来 auto 的）。合起来最多 30 个：手画的 `erase` 多了是
  `invalid_ops`；`holes` 多出的 auto 框不要（同批量的合并）；
- `dewarp`：重测网格（**有这个操作时，合成的最后按最终的方向、角度再测一次**（M17-7）：后面的操作转到测不出的方向网格会被清掉，
  再转回来要找得回来；最后测不出时这个操作记 `nothing`、不矫正）；`spine`：置为开（M21-3 起合成的最后再看找不找得到，见下面"书脊阴影"）；`grayscale`：只对彩色的原图置为开，灰度、1 位黑白的原图是 `not_applicable`（同 `BatchOps.grayscale`）；
- `despeckle`、`whiten`、`seal`、`text_enhance`、`sharpen`：原来的档和这次的档取大的；`seal` 只对彩色的原图，灰度、1 位黑白的原图是
  `not_applicable`、不写（批量里同样）；`text_enhance` 对 1 位黑白的原图是 `not_applicable`、不写（模型用不了时照样写，生成时报
  `model_unavailable`）；`binarize`：写成这次的；
- `adjust`：两项各自相加，限制在 −100～100；
- **章框 `seals`**（M19-3）：叠完之后，记下了（`applied`）`seal` 或 `text_enhance`、参数里还没有 `seals`（起点没带）、原图是彩色时，在
  预览的缩小图按最后的 `rotate` 转正（没纠斜）的图上找一次印章，框换回原图转正后的全尺寸坐标、按分数留前 20 个：
  - 壳没有印章检测器 → 不找、不写 `seals`（照 M18 按颜色）。没有能力 `imageops3` 的客户端都是这样；
  - 测不了（本机图片、没登录、服务端没有这个能力、连不上……，见下面"找印章"）→ `seal` 记 `unavailable`、带 `reason`，不写进参数（`seal`
    保持起点的档）；`text_enhance` 照 M18 做（印章色都不加深）、不写 `seals`，不报错；
  - 找到了 → 写进 `seals`；
  - 测了、没有章 → `seal` 记 `nothing`（界面提示"这一页没找到章"）、不写进参数；记下了 `text_enhance` 时写 `seals: []`，否则不写；
  - 起点已经有 `seals` 时不再找；那是 `[]` 时 `seal` 同样记 `nothing`、不写进参数；
  - 以前存的印章增强（M18 的版本，参数里有 `seal`、没有 `seals`）：这次没记下 `seal`、`text_enhance` 时不找，重放照旧按颜色，存下的结果
    不变；这次又记下了其中一个时会找、写进 `seals`，之后那一档印章增强也只在框里（`[]` 时不加深）；
- **书脊阴影**（M21-3，能力 `imageops4`）：记下了（`applied`）`spine` 时，合成的最后在预览的缩小图上、按最后的参数生成到书脊阴影这一步的输入
  （旋转、纠斜、弯曲矫正、擦除、裁剪之后，同生成时）找一次书脊阴影（同生成时的找法）：找到了 → 照旧 `applied`、置为开；找不到 → 这些 `spine`
  操作记 `nothing`（界面提示"这一页没找到书脊阴影"）、不写进参数（`spine` 保持起点的值）。起点已经开着、这次又点了的同样找：找不到同样记
  `nothing`，参数里照旧开着（保持起点的值，存过的结果不变）；找得到记 `applied`（参数没变，界面按"已经是这样了"处理）。1 位黑白的原图照旧
  `not_applicable`、不找。保存时在全尺寸上重新找，挨着门槛的页预览和保存可能不一样（M21-3a 的遗留，没变）；
- **照片框 `photos`**（M21-3，能力 `imageops4`）：叠完之后，记下了（`applied`）`whiten` 或 `binarize`（M21-4）、参数里还没有 `photos`（起点没带）、
  原图不是 1 位黑白时，
  在找章的同一张图（预览的缩小图按最后的 `rotate` 转正、没纠斜）上找一次照片，框换回原图转正后的全尺寸坐标、按分数留前 4 个（M22-3 起 10 个）：
  - 找到了 → 写进 `photos`；测了、没有照片 → 写 `photos: []`；
  - 测不了（本机图片、没登录、没配置服务器、服务端能力里没有 `photos` 或不能用、连不上……，见下面"找照片"）或壳没有检测器 → 背景白化、
    二值化照常做，结果仍是 `applied`、不带 `reason`、不报错，不写 `photos`；
  - 起点已经有 `photos`（框或 `[]`）时不再找；起点开着背景白化或二值化、这次两样都没点时不找（重放照旧，已经存下的结果不变）；
  - 同时要找章（见上一条）时**一起找**：一个请求 `what=seals,photos`，服务端只跑一次版面模型；
- **局部处理**（M22-3，能力 `imageops6`）：带 `boxes` 的 `despeckle`、`text_enhance`、`sharpen`、`adjust`，和 `photo_boxes`、`seal_boxes`，见下面"局部处理"；
- 纠斜角度、弯曲网格变了之后原来 `auto` 的裁剪框、装订孔框重测（同批量的合并，M14-4a）；1 位黑白的原图不写 `whiten`、`spine`、`sharpen`、`text_enhance`，灰度、1 位黑白的原图不写 `grayscale`、`seal`。
- 同一个来源、同样的前几个操作，自动测的结果要稳定：壳缓存检测结果（按来源 + 测之前的几何参数），界面每次都发完整的 `ops`，不自己记测出来的值。

**找印章**（能力 `imageops3`，M19-6；requirements 5.12、5.14，`docs/design-models-ocr.md` 5.6）：只靠颜色分不开印章和红头、红笔字，印章在哪由
服务端的检测接口（`POST /api/imaging/detect`，`what=seals`；requirements 5.14"服务端图像接口"）找，结果记进参数的 `seals`，以后重新生成不再
连服务端。客户端的预览、生成仍在本机算。

- **谁能找**：只有项目里的页，在配置了服务器、登录了、服务端有这个能力（能力查询 `GET /api/imaging/capabilities` 的 `detectors` 里 `seals`
  能用）时。**本机图片**（`localId` 的来源：本机传入、写到本机）不连服务端，找印章一律测不了（原因"本机图片不连服务器找印章"）。
- **`imageops_seals`**：壳带会话问一次能力查询，回答服务端这一头现在能不能找：
  - 能 → `{available: true, reason: null}`；
  - 不能 → `available: false`，`reason` 是给人看的原因（不带路径、令牌）：还没配置服务器、没登录（没有会话，或能力查询回 401）、服务器的版本
    太旧（能力查询 404：旧服务端没有这个接口 = 都不能用）、服务器上找印章用不了（能力里 `seals` 不能用，带服务端给的原因，比如没有版面模型
    文件、模型还在加载）、连不上服务器；
  - 不报错（命令本身总是成功；后台还在加载时服务端最多等 30 秒才回答）。界面在打开编辑器、进 /image 时调（不在整个运行期记死；登录、换服务器
    之后再进来就是新的回答）。
- **界面**：印章增强（`seal`）按钮在这几种情况置灰、说明气泡写原因（文字增强照常能点，测不了时照 M18 做）：
  - 原图不是彩色（灰度、1 位黑白，同 M18）；
  - 来源是本机图片："本机图片不连服务器找印章"；
  - `imageops_seals` 还没回答（"正在问服务器能不能找印章…"）、说不能（写它给的 `reason`）、调不通（当成不能）。
  点了以后：预览的结果是 `nothing` → 提示"这一页没找到章"、不记行（/image 里同别的自动的按钮：记一行、行上标"这一页没找到章"）；
  `unavailable` → 提示它的 `reason`、不记行（/image 里换到别的页时已有的这一行上标"这一页测不了：原因"）。
- **测不了**的情况（合成时 `seal` 记 `unavailable`、`reason` 如下；`text_enhance` 照 M18 做，不报错）：本机图片；没配置服务器；没登录（没有
  会话、401）；能力查询说不能（同上）；旧服务端（404）；服务端这张图那一项 `status: unavailable`（带服务端的原因）；服务器正忙（503 `busy`）；
  服务器不收这张图（400、413、415）、其他错误；连不上；超时。测不了的结果**不自动重试**；按来源记 30 秒（M21-3 审查：服务器卡住、模型出错时
  拖滑块、换档、撤销不用每次都等到超时、重新上传），过了 30 秒的下一次预览（或用户再点一次）再问，登录、退出、换服务器时作废；连不上、超时另外
  按服务器记 30 秒，期间别的页也不再发请求、直接测不了。
- **批量**：某页测不了不让这页失败（自动类一向如此）：这一页照常处理（印章增强那一步跳过、不写进参数，文字增强照 M18 做），`BatchPage.unavailable`
  记下是哪个操作、原因；不自动重试（"重试失败的"只重做 `failed` 的页，这样的页是 `done` 或没有变化的 `skipped`）。
- **以前存的印章增强**（M18，参数里有 `seal`、没有 `seals`）重放照旧按颜色，已经存下的结果不变（见上面"合成"）。
- `imageops_models` 只管本机的模型（文字增强等），和找印章无关。

**找照片**（能力 `imageops4`，M21-3；requirements 5.12、5.14）：背景白化按约 3 mm 的格子估纸色，照片里的灰被当成纸、照片被拉白；二值化按阈值把
照片切成大块的黑白（M21-4 起框里用误差扩散的点）。照片在哪由服务端的
检测接口找（`what=photos`，同一个版面模型），结果记进参数的 `photos`，以后重新生成不再连服务端。做法同"找印章"（同一个检测器、同一份能力查询的
回答、同一个缓存），差别：

- **只在能力查询的 `detectors` 里列着 `photos`、而且能用时才问**（`what` 里带 `photos`）：旧服务端不认识 `photos`，问了整个请求 400，连带印章也找
  不了。没列着、不能用时只问印章（要找的话），照片当测不了；
- 章和照片都要找时**一个请求**：`what=seals,photos`（服务端只跑一次版面模型），结果各给各的（一项 `unavailable` 不影响另一项）；只要照片时
  `what=photos`；
- **测不了不给人看**：背景白化、二值化照常做、照常 `applied`，不写 `photos`、不带 `reason`，批量的 `BatchPage.unavailable` 也不记；壳的日志记一条；
- 缓存同章框（来源 + 送去的图的转角，只记测成了的，有照片、没有照片都记）；本机图片不连服务端，一律测不了；
- 界面不用改：没有按钮、不置灰（找不到照片和照片保护都在壳里）。

**局部处理**（能力 `imageops6`，M22-3；requirements 5.12"局部处理"）：文字增强、去噪点、锐化、亮度对比度可以只处理框里的（框选）；去底色、
黑白不框选，要保住的地方用照片框；印章增强只加深章框里的。照片框、章框可以手画、删。

- **框选的框** `settings.areas`（写法见上面 settings）：
  - **效果**：框里的效果是整页的加上框的——档取两个里大的；亮度、对比度两个相加（限制在 −100～100）；整页没开就只有框里。同一种的框
    叠住的地方：档取大的；亮度对比度按 `areas.adjust` 里靠后的那个（不叠加）。在整页那一步的同一个位置做（固定的生效顺序不变），
    不多一步；
  - **框边**：锐化、亮度对比度从框边往里在 min(2 mm, 框的短边 / 4) 里逐渐加到全强度（框外一个字节都不变，看不出方块）；文字增强只改
    文字检测找到的字行里的笔画（同整页的规则，字行跨出框的，框外那段不变），框边往里 min(1 mm, 短边 / 4) 过渡；去噪点只去整个在框里
    的点和斑，不用过渡。毫米按原图的 DPI 换算（没有按 300）；
  - **范围**：框是原图坐标上的横平竖直的矩形，这一步的图上每个像素按生成时取像素的同一套换算（转角、纠斜、展平、裁剪）换回原图，落在框里
    的才算（纠斜过的图上框是斜的，不取外接矩形）；距离也在原图上量。全是整数（定点数），同一组参数结果逐字节一样；
  - 其余照整页的规则：照片框里去噪点不改像素；章框里的印章色文字增强不加深；1 位黑白的原图文字增强、锐化不做；文字增强要文字检测模型
    （有 `areas.text_enhance` 时同开了文字增强：模型用不了生成报 `model_unavailable`）。
- **合成**：
  - 带 `boxes` 的 `despeckle`、`text_enhance`、`sharpen`、`adjust`：框（看到的图上的像素，"看到的图"同 `erase`）的四个角按这时的参数换回
    原图转正后的坐标，取外接矩形（往外取整、截到图内；纠斜过的会稍大一点），带上这次的档（或亮度、对比度）加到 `areas` 的那一组后面。
    整页的那一项不变。框出了看到的图、四种合起来超过 30 个是 `invalid_ops`；`text_enhance`、`sharpen` 对 1 位黑白的原图是
    `not_applicable`、不写；
  - `photo_boxes`（不是 1 位黑白的原图，否则 `not_applicable`）、`seal_boxes`（彩色原图，否则 `not_applicable`）：`add` 的框同上换回原图、
    取外接矩形；`remove` 的框是原图坐标，按 x、y、w、h 一样的去掉（没有一样的就算了）。都在叠完、找完照片和章（见上面"合成"的"章框"
    "照片框"）之后按先后做：参数里还没有 `photos` / `seals` 时先照常找一次（有 `photo_boxes` 同记下了背景白化、有 `seal_boxes` 同记下了
    印章增强，同一个请求），找不了的当作没有框，再加上画的、去掉删的；结果是空的写 `[]`（测过、没有，以后不再找）。照片框超过 10 个、
    章框超过 20 个是 `invalid_ops`。找照片按分数留前 10 个（M22-3 起；原来 4 个）；
  - 有 `seal_boxes` 时，`seal` 的 `nothing` / `unavailable` 不在找章时判，改完章框之后按最后的 `seals` 判（M22-3a 补充，同"找漏了画上"）：
    有框 → `seal` 照常 `applied`、写进参数（找章测不了但画了框的也是，不带 `reason`）；是 `[]` → `nothing`、不写进参数。没有 `seal_boxes`
    时同上面"合成"的"章框"。`photo_boxes` 不影响背景白化、二值化的结果（它们本来就不记 `nothing`），文字增强照旧；
  - 一个 `photo_boxes` / `seal_boxes` 里先去掉 `remove` 的（x、y、w、h 一样的都去掉），再加上 `add` 的（拖角 = 删旧的加新的，拖回原处也不丢）；
  - 结果：都是 `applied`（`value` null）；合成后的参数没变时界面按"已经是这样了"处理（同别的操作）。
- **批量**：这几种都是【手动】，只对 `current` 那一页生效；别的页上同一种整页的操作照常（照片框、章框每页自己找）。整页的操作不动原来的
  `areas`。
- **处理记录**：`steps` 的 `type` 照写 `Op.type`（带 `boxes` 的和整页的同一种，合成一项）；`photo_boxes`、`seal_boxes` 各是一种。
- **预览结果**的 `boxes`（见下面 `OpsPreview`）：合成后的参数里的照片框、章框、局部处理的框，换到这张预览对应的全尺寸输出上（同"版本对比"的
  `Mark`），界面画框、删框用。

**预览** `imageops_preview`：合成 + 画预览（同 `imageedit_preview`：缩小图、最近 4 张、连续请求只保证最后一个，旧的 `superseded`）。
`ops: []` 就是"打开时的样子"（界面的"原图"按钮）。可选 `fresh: true`（M17-3b）：重读这一页的当前版本再预览（壳平时把读到的当前版本
留 10 秒，见实现说明）——界面自己调接口给这一页出了新版本（恢复旧版本 `POST restore`）之后的第一次预览带上它；本机图片带不带一样。

```ts
OpsPreview = {
  version_no: number | null         // 读到的当前版本号（本机图片为 null）
  snapshot_id: string | null
  changed: boolean                  // 合成的参数和原来的不一样
  settings_before: object, settings_after: object
  results: { status: 'applied' | 'nothing' | 'not_applicable' | 'unavailable', value: number | null, reason?: string }[]
                                    // 和 ops 一一对应。nothing：自动的没测出东西（已经是正的、没有黑边、没有装订孔、没有成行的字、
                                    // 印章增强没找到章；M21-3（能力 imageops4）起去书脊阴影没找到书脊阴影）；
                                    // orient、deskew 的 nothing 按 value 分：不为 null 是测出来了、和现在一样（已经是正的），null 是测不出；
                                    // not_applicable：对这张图没有意义（1 位黑白的去底色、灰度图的印章增强等）；
                                    // unavailable（M19-3）：要的检测这张图测不了（找不了印章时的 seal，见"找印章"），这一步跳过、不写进
                                    // 参数，只有它带 reason（给人看的原因）；M19-6（能力 imageops3）起的客户端才给出；
                                    // value：测出的角度（orient、deskew）、阈值（binarize：手动是设的，自动是整页一个阈值的等价值，
                                    // M21-4 起实际按局部定），其余 null
  preview: EditPreview
  boxes: PreviewBoxes             // M22-3（能力 imageops6）：settings_after 里的框在图上哪里；更早的客户端没有这个字段
  elapsed_ms: number
}
PreviewBoxes = {
  photos: PreviewBox[]            // 和 settings_after.photos 一一对应（没有为 []）
  seals: PreviewBox[]             // 和 settings_after.seals 一一对应
  areas: (PreviewBox & { type: 'text_enhance' | 'despeckle' | 'sharpen' | 'adjust',
                         level?: 'small' | 'medium' | 'large', brightness?: number, contrast?: number })[]
                                  // settings_after.areas 按 text_enhance、despeckle、sharpen、adjust 的顺序、各组里的先后
}
PreviewBox = {
  box: { x, y, w, h: number }     // 参数里的原图坐标（删框时原样放进 photo_boxes / seal_boxes 的 remove）
  mark: Mark | null               // 在预览对应的全尺寸输出（output_width × output_height）上的位置：box 或 polygon（同"版本对比"的 Mark，
                                  // removed 总是 false）；整个换到图外（裁掉了）的为 null
}
```

**保存一页** `imageops_save`：合成（重读当前版本；版本号不是 `expectedVersionNo` 时不合成，返回 `error` 409 `conflict` 的样子，同 server 的）
→ 同 `imageedit_save`，edit_ops 另带处理记录 `steps`（见下）。`changed: false` 时什么都不传，`result`、`error` 都是 null（`edit_ops` 照样是
合成出来的那份）。进度事件同 `imageedit:progress`。

**处理记录**（M22-1，requirements 5.12"处理记录和版本对比"）：存成 edit 新版本时（`imageops_save`、批量的 `inplace`）edit_ops 里写
`steps: [{type, status, undetected?}]`——这一次按先后做了哪几步、每步的结果：`type` 是操作的种类（`Op.type`），`status` 是合成给的结果（`applied`、
`nothing`、`not_applicable`、`unavailable`，不带原因和值）；`undetected: true` 只在 orient、deskew 的 `nothing` 且没有测出值（`value` 为 null，
测不出）时写（M22-5），以前存的没有。同一种操作合成一项（位置按第一次、结果按最后一次）；这一页跳过的【手动】操作
（批量里不是 `current` 的页）不记；没有一项时不写。不带坐标：位置从这一版和它的上一版（`parent_snapshot_id`）的 settings 比出来。
`folder`、`local` 的去向不写（新文件的 v1 是 original，没有 edit_ops）；旧的 `imageedit_save`、`imageedit_batch_start` 不写。
读 edit_ops 的一方只认自己要的键（settings、batch_id），多出 `steps` 照常。

**批量** `imageops_batch_start`：`sources` 1–2000 个；`current` 是 `sources` 里的下标——**带【手动】的操作只对它生效**，其他页跳过这些操作
（`current` 为 null 时所有页都跳过）。同一时间只跑一批（和 `imageedit_batch_start` 共用一个执行器、同一个 `busy`），同时最多 2 页。

- `inplace`：同 `imageedit_batch_start` 的做法（合成换成上面的），记录存盘、能继续、能撤销；
- `folder`：每页合成 → 生成、编码、封面 → 走上传的接口传进 `folderId`（文件名 = 原文件名去掉扩展名 + 输出格式的扩展名；不进上传队列）。
  server 说内容重复（项目里别处已有）→ `skipped`（`duplicate`）；同名同内容已经在这个文件夹里（`already_uploaded`：上一次其实传上去了，
  或重新跑了一遍）→ `done`，`output.file_id` 接口给了就带、拿不到为 null；连不上、5xx 自动重试最多 2 次；其他拒绝（409 `folder_archived`、文件名不合规等）→ `failed`，带 server 的 code、message。
  `fileId` 的来源没有变化（`changed: false`）也照样传（等于复制当前这一版的图）。**新文件按 `sources` 的顺序一个一个传**（M17-3b：
  前一页传完、跳过或失败了才传下一页，文件夹里的页序和来源一致；生成、编码仍然同时最多 2 页）；
- `local`：写进选好的文件夹，文件名同上；已有同名文件时写成 `名字 (1).ext`、`名字 (2).ext`……，不覆盖任何已有文件；不连 server
  （`projectId` 可以是 null）。先写临时文件再改名；
- `folder`、`local` 的批次不存盘：关掉客户端就没了，不能 `resume` 之外地"继续"（没关客户端时暂停、继续、重试失败的照常），不能撤销
  （`imageedit_batch_undo` 是 `invalid_state`）。退出登录、换了用户时这些批取消并丢弃（正在处理的页做完手上这一步就停，之后查不到），
  `dirToken` 一并失效；`local` 的批不连 server，换服务器地址不暂停、照样查得到、能继续。

状态、暂停、继续、撤销、事件都用 `imageedit_batch_status / pause / resume / undo` 和 `imageedit:batch`。`imageedit_batch_status` 的参数
（M17）：`projectId` 可以是 null（不属于项目的最近一批：本机图片写到本机、开始时没给项目的）；可选 `inplaceOnly: true` 只找去向是原位置的
最近一批（界面的"最近一次批量"和撤销用），不带时照旧。`BatchStatus`、`BatchPage` 加字段：

```ts
BatchStatus += { dest: {type:'inplace'} | {type:'folder', folder_id} | {type:'local', path},   // 结果里是 snake_case（参数的 Dest 是 camelCase）
                 op_list: Op[] | null }   // 用 imageops 开的批 ops 为 {}、op_list 不为 null
BatchPage   += { local_id: string | null,          // file_id 在本机来源时为 ''
                 name: string | null,
                 output: { file_id: string | null, path: string | null } | null,   // folder：新文件的 id；local：写出的路径
                 unavailable: { type: string, reason: string }[] | null }
                                                   // M19-6（能力 imageops3）：这一页上测不了、跳过的操作（现在只有 seal，见"找印章"），
                                                   // 每种操作一项；只在 done、skipped 的页上有，没有为 null（旧记录、旧客户端也是 null）
// reason 另有 'duplicate'
```

**错误**（kind `invalid_request`）：`invalid_ops`（操作不对、太多、框出了图、交集为空）、`not_found`（`localId`、`dirToken` 不认识）、
`invalid_dest`（来源和去向对不上）、`busy`，其余同 `imageedit`。

**实现说明**（M17-2，客户端；不改上面的约定）：

- **合成**（`imaging/imageops`：`Parse`、`Compose`、`Prelim`；检测结果的缓存 `Cache` 在 `internal/detectcache`）：
  - 操作的校验：每种操作的字段不多不少，不认识的操作、键是 `invalid_ops`。`deskew_by.angle` −30～30，`adjust` 每次加的量各 −200～200，
    `erase.boxes` 1–30 个，框的 x、y ≥ 0、w、h > 0；框在不在"看到的图"里合成时才查。`ops: []` 可以（批量里也可以：存成新文件、写到
    本机时等于按现在的参数重新生成一份）；
  - "看到的图"：这一页现在有 `cut` 的裁剪框时是那个框，否则是旋转、纠斜之后的整张；`crop`、`erase` 的框出了它是 `invalid_ops`。
    `crop_auto`、`holes` 测出的框本来就在 settings 的坐标系里，不用换算；
  - `orient`：测不出、测出的方向和现在一样都是 `nothing`（后一种 `value` 是测出的角度）；`deskew`：测不出是 `nothing`（`value` null），
    |角度| < 0.3 时 `value` 是测出的角度；`deskew_by` 加完限制在 ±15、按 0.1 取整，正好是 0 时不写 `deskew`，不带 `auto`；
  - `rotate`、`orient`、`deskew`、`deskew_by`、`dewarp` 之后跟着做批量合并的同一段（`imageedit.Resettle`，从 `Merge` 里抽出来的）：
    原来的网格对不上了重测，角度或网格变了原来 `auto` 的裁剪框、装订孔框重测（找不到不变）；
  - 裁剪框的 `auto`：`crop_auto` 的结果在原来没有框、或原来的框也是 `auto` 时带 `auto`；`crop`（手画）的不带。`holes` 丢掉多出的 auto 框后仍记 `applied`；
  - `spine`、`whiten`、`text_enhance`、`sharpen` 对 1 位黑白的原图是 `not_applicable`，`grayscale`、`seal` 对灰度和 1 位黑白的原图是
    `not_applicable`；`adjust` 加回两项都是 0 时不写；
  - `results`：`binarize` 的 `value` 是这次预览的阈值（同 `binarize_threshold`；有几个 `binarize` 都填同一个）；批量里跳过的【手动】操作记
    `not_applicable`（只在壳里，批量不给 `results`）；
  - 检测结果的缓存：按来源（项目里的页是 文件 id + 原图快照 id，本机图片是 `local_id`）+ 检测种类 + 测之前的方向、角度、网格记，
    留最近 64 个来源的，单页预览、保存、批量共用。检测本身是确定的（同一张缩小图、同样的参数结果一样），缓存只是不重测。找印章
    （M19-6）、找照片（M21-3）同样按来源（原图）+ 转角记，测成了的（有、没有）一直记着，`unavailable` 记 30 秒（见下面"找印章"的实现说明）。
    BatchOps 的批量（`imageedit_batch_preview`、`imageedit_batch_start`）也经过它（M21-3 审查：批量预览时找到的照片框，执行时直接用）。
- **预览、保存**：`imageops_preview` 读到的一页的当前版本留 10 秒（同一个 fileId 连续预览不每次都发 `GET snapshots`；最多留 64 页的）：
  `imageops_save`、`imageedit_save` 传完（含 409）、批量处理或撤销完这一页、换服务器、退出登录时作废，原图不在来源记录里了也重读；
  `imageops_save` 保存前总是重读，`imageops_preview` 带 `fresh: true` 时也重读（读到的记回去，接着的预览用它）。所以别人在这 10 秒里
  改了这一页，预览里的 `version_no` 可能还是旧的，保存时会得到 conflict。缩小图和 `imageedit_preview` 共用（最近两张）；
  本机图片不连 server（没配置服务器地址也能预览）。`imageops_save` 和 `imageedit_save` 共用"同时只做一个"（`busy`）；版本号对不上、
  没有变化时结果里 `format`、`sha256` 等是空的，`cover.status` 是 `not_generated`，`edit_ops` 是 `{}`（没有变化时是合成后的）。
- **本机图片**：
  - 选文件夹时只列直接放在里面的普通文件，隐藏、系统、临时文件（`.` 开头、`~$` 开头、`.tmp`、Thumbs.db、desktop.ini）和符号链接
    不看；扩展名不是图片的进 `skipped`（`not_image`）；
  - `skipped.reason`：`not_image`（扩展名、文件头不是支持的格式）、`unsupported`（多页 TIFF、动图、上传不收的编码、壳解不了的写法）、
    `too_large`（像素超过上限，或整张处理要的内存超过预算）、`corrupt`（读不了、文件头读不出、文件尾不完整）；
  - 超过 2000 张时按文件名自然排序留前 2000 张再逐个检查，所以 `items` + `skipped` 最多 2000；
  - `local_id` 是 32 位十六进制的随机数，每次选都是新的；缩略图做好的留在内存里（这一组一共最多 96 MB，多了每次现做），
    失败时同取图地址：404 `not_found`（编号不认识、文件不在了或读不了）、422 `unsupported`（做不了），说明是固定的文字、不带路径；
  - 批量开始时把这一批用到的路径记下，之后再换掉、清掉这一组不影响正在跑的批（暂停后继续也可以）。
- **输出文件夹**：`dir_token` 留最近 16 个，重启客户端、退出登录、换了用户后失效（`not_found`）。
- **批量**：
  - 参数：`dest.type` 是 `local` 时 `projectId` 可以是 null，其余要是项目 id；`name` 1–255 字，`inplace` 时可以不给；来源重复是
    `invalid_request`；`local` 以外的去向要求配置了服务器地址（`not_configured`）；
  - `imageedit_batch_start` 开的批 `dest` 是 `{type: 'inplace'}`、`op_list: null`；
  - "换了用户"的判断：登录成功（`POST /api/auth/login` 2xx）而响应里的用户 id 和上一次登录的不一样；同一个用户会话过期后重新登录不算
    （暂停着的 `folder` 批可以继续）。退出登录不论结果都算；
  - 每页先按 `Prelim`（这一页现在的参数加上不用看图的几项，按彩色写上）定输出格式和内存预算，解码后在缩小图上 `Compose`；
    合成出错（只有带【手动】的操作会：框出了图、交集为空、擦除框太多，也就是 `current` 那一页）这一页是 `failed`、code `invalid_ops`；
  - `folder`：文件名是 `name` 去掉最后一个扩展名加输出格式的（`jpg`、`png`、`tif`），不改写不合规的名字（同上传队列，server 拒绝就是
    `failed`）。先发预检 `files:check`：`already_uploaded` → `done`、不上传（预检不给文件 id，`output` 是
    `{file_id: null, path: null}`）；`duplicate` → `skipped`（`duplicate`）、不上传；上传时 409 `duplicate_content` 同样是 `skipped`；上传得到
    200（同名同内容已在）照常 `done`、带 `file_id`。连不上（先问一次 `/api/me`，不是会话的问题才重试）、5xx 隔 0.5 秒、1.5 秒各重试一次，
    还不行是 `failed`（可以"重试失败的"）；server 不收封面时去掉封面重传一次；401 暂停（`auth_required`）；目标文件夹不在了（404）
    是 `failed`。来源是项目里的页时仍核对它在这一批的项目里（`project_mismatch`），`before` 是处理时读到的当前版本，`after` 为 null；
  - `folder` 的顺序（M17-3b）：一页生成、编码好之后，等这一批里排在它前面的页都有了结果（`done`、`skipped`、`failed`）才发预检和上传，
    所以同一时间只有一页在传，server 收到的先后就是 `sources` 的顺序（等的时候这一页仍是 `processing`，编好的图留在内存里，最多 2 页）。
    失败的页不挡后面的；"重试失败的"时已经传完的页不动，重试的页排在它们后面（晚到）。暂停时正在处理的页照常按顺序做完；
    前面的页因为暂停（401、换服务器）回到 `pending` 时，后面已经生成好、还没传的页也回到 `pending`，继续后按顺序重新生成再传。
    `inplace`、`local` 不排队；
  - `local`：先写临时文件（`.doclite-<随机>.tmp`，在输出文件夹里），再用排他创建（`O_CREATE|O_EXCL`）占名字——已经有了（文件、文件夹都算）
    就换 `(1)`、`(2)`……，和别的页、别的程序同时写也不会覆盖——占到后把临时文件改名到它上面；出错时临时文件和占的名字都删掉。同一批里
    两页重名时后做完的那页带 `(1)`。开批时删掉输出文件夹里以前留下的 `.doclite-*.tmp`（客户端被杀时没删的）。写不了是 `failed`、code `io`（不带路径）；本机图片读不了也是 `io`；
  - `folder`、`local` 的批留在内存里（和存盘的一起最多 20 批：超了先淘汰不存盘且做完的，再是不存盘且停着的，最后才删最早的 `inplace`
    记录），关掉客户端就没了；`inplace` 的记录里多了 `dest`、`op_list`、`current`，
    旧记录读出来当 `inplace`。
- **`imageops_models`**（M18-4b）：调 `docmodel.Models.Available`（等 `Warm` 做完：第一次把推理库解到数据目录 `runtime/`、加载推理库和
  两个模型）。`reason` 由 `imaging/infer` 的错误给（"没有这个系统的推理库""推理库没能解到数据目录（磁盘满了或没有写权限）"
  "推理库加载不了（要 macOS 14 以上 / 可能缺 VC++ 2015–2022 运行库）""推理库初始化失败"），模型加载失败是"修图用的模型加载不了
  （详情见客户端日志）"，都不带路径；加载失败的结果一直留着（同一次运行里不重试）。devshell 里同样能用。
- **shell 侧**：系统对话框经 `Shell.pickLocal`、`Shell.pickOutputDir`（`--smoke` 时不弹，当作取消）；退出登录（`POST /api/auth/logout`）、
  换了用户、换服务器地址时清掉这一组本机图片。连真 server 的集成测试：`DOCLITE_IT_SERVER=http://127.0.0.1:29081 go test ./internal/shell/ -run IntegrationImageOps -v`。

**实现说明**（M19-6"找印章"，客户端；不改上面的约定）：

- **检测器**（`internal/layoutdetect`，M21-3 以前叫 `internal/sealdetect`；实现 `imageedit.LayoutDetector`（M21-3 起同一个检测器也找照片），装在进程级的引擎环境里：`editenv.NewEnvWithLayout`；`editenv.NewEnv` 照旧不装，
  不装时结果和以前逐字节一样）。引擎环境是启动时建的，服务器地址和会话会变：检测器每次调用时取会话代理（`internal/proxy`）当前的服务器和
  Cookie 罐，请求头同页面（`X-Client-Type`、`X-Client-Version`、会话 Cookie），响应的 Set-Cookie 照样记。
- **送什么**：交给它的图（预览的缩小图按最后的 `rotate` 转过、没纠斜，长边 ≤ 2400）编码成 JPEG 质量 90（Go 标准库的编码器，4:2:0，同一张图
  字节一样；A4 的预览约 0.4～1 MB，比 PNG 小几倍），multipart 依次 `what`（`seals`；M21-3 起要找照片、服务端能找时 `seals,photos` 或 `photos`）、
  `image`（文件名 `seals.jpg`，照片也用这个名字），带会话
  `POST /api/imaging/detect`。不带 EXIF，服务端读到的宽高就是这张图的，返回的框是这张图的像素（宽高对不上时按比例换），分数照抄；之后由引擎
  换回原图坐标（`imageedit` 的 `sealsToOriginal`）。
- **时限**：检测器接口没有 ctx，壳自己控制：一次最多 15 秒（连上、传图、排队、找；连上最多 5 秒；服务端一页约 0.6～2 秒，版面模型一次跑一个、
  同时处理的满了直接 503，排几页也在 10 秒以内。M21-3 审查从 30 秒改成 15 秒：背景白化的预览也要等它）。预览被新的请求顶掉时这一次的检测照样
  等它回来（结果进缓存）。**连不上、超时**之后同一个服务器 30 秒以内不再发请求，直接测不了、原因同上一次（换页、批量的下一页不用每次再等一个
  超时）；`imageops_seals`（界面现问）不看它，问通了就清掉；登录、退出、换服务器时清掉。
- **先看能力**：每次找之前看最近一次能力查询的结果（同一个服务器，5 分钟内；登录、退出、换服务器时作废）：说不能、旧服务端（404）时直接测不了，
  不传图（只开文字增强、服务器上没有模型时，拖滑块不会每次都传一张图）；没有就先问一次。`imageops_seals` 总是现问，问到的同样记下。
- **原因**（给人看，不带路径、令牌）：
  - 没配置服务器："还没有配置服务器，不能找印章"；没有会话、401："没有登录（或登录已过期），不能找印章"；
  - 能力查询 404 或检测接口 404："服务器的版本太旧，不能找印章"；能力里没有 `seals`："服务器没有找印章的功能"；`seals` 不能用：
    "服务器上找印章用不了：<服务端的原因>"；
  - 这一项 `status: unavailable`："服务器上找印章用不了：<服务端的原因>"；503 `busy`："服务器正忙，这次没找印章（稍后再试）"；
  - 400、413、415："服务器不收这张图：<服务端的说明>"；其他 HTTP 错误："服务器没能找印章（HTTP <状态>）"；
  - 连不上（同会话代理的说法）："连不上服务器，不能找印章：<原因>"；超过 15 秒："找印章超时（15 秒），这次没找"；
  - 本机图片（不问检测器，`detectcache` 直接给）："本机图片不连服务器找印章"。
  测不了时壳的日志记一条（原因、HTTP 状态），不带图、令牌。照片（M21-3）测不了的原因只写日志（能力里没有 `photos`："服务器没有找照片的功能"，
  不能用："服务器上找照片用不了：<服务端的原因>"，请求本身出错时同印章的原因）。
- **缓存**（`internal/detectcache`，单页预览、保存、批量共用）：键是来源（项目里的页是 文件 id + 原图快照 id）+ 送去的图的转角（`rotate`）。
  版面模型要正的图，同一张原图按不同的转角送过去结果可能略有不同，所以改了方向（左转、右转、自动摆正）之后按新的方向再找一次（每张原图最多 4 次），
  之后都在缓存里：改角度滑杆、裁剪、撤销、换档、保存、批量里同一页都不再连服务端。测成了的（有章、没有章）一直记着；`unavailable` 记 30 秒
  （M21-3 审查，登录、退出、换服务器时作废），"没有检测器"不记。照片（M21-3）同样按来源 + 转角各自记；章和照片一起要时，记着的那样不再问，
  没记着的几样一次问。问服务端时不占着这个来源的锁（同一页别的检测照常做），同时要同一样的等这一次的结果、不再问一次（M21-3 审查）。合成时找书脊阴影（M21-3）按来源 + 生成到
  书脊阴影之前的参数（旋转、纠斜、弯曲矫正、擦除、裁剪）记。来源是本机图片、壳装了检测器时直接给 `unavailable`（不问检测器）；没装检测器时照旧问它（得到"没有检测器"，照 M18）。
- **批量**：每页合成的 `results` 里 `unavailable` 的操作记进 `BatchPage.unavailable`（同一种操作记一次），页照常 `done` 或（没有变化）`skipped`；
  存盘的记录里也有（旧记录读出来是 null）。

**实现说明**（M22-3a"局部处理"，共用模块 imaging；不改上面的约定）：

- **引擎**（`imaging/imageedit/areas.go`）：`areas` 在各自整页那一步的同一个位置做，没有 `areas` 时走原来的路（结果逐字节不变，引擎版本不变）。
  这一步的图上每个像素的中心按生成时取像素的同一套定点数换回原图（加上裁掉的偏移 → 展平取 y + D → 纠斜的逆 → 旋转的逆 → 按比例放大到全尺寸，
  2^16 的定点数），框先截到图内；只在框的外接范围（同章框的换算，展平按网格最大位移的 3 倍加高，各边多 2 像素）里逐像素算。权重 0～256：
  离框边（原图上，横竖取近的）d、过渡宽 R = min(过渡的毫米 × 原图 DPI / 25.4, 短边 / 4) 时是 min(256, 256·d / R)，框外 0。
  - 锐化：框的外接范围加上模糊的半径裁出这一步的输入，每一档（和整页的取大的，从小到大）锐化一份，按权重和整页那一档的结果混（同一档的框
    权重取大的）；亮度对比度：整页按表查完，框按 `areas.adjust` 的先后一个个混（每个框的表是整页的加框的，从这一步的输入查）；
  - 文字增强：同整页的找字行、算笔画深浅（不看档），加深的倍数从整页那一档的按权重往框那一档的混；整页没开时只算框附近的字行；
  - 去噪点：整页那一档去完以后，框里的每一档（和整页的取大的，从小到大）在框的外接范围加上判断孤立、成串、斑要看的余量（按纸色格子对齐）
    裁出来的一块上按这一档再去一遍，只去要改的像素（点连同外面一圈、斑连同带上的一圈）都落在这一档及更大档的框里的；纸色用整张的。
  - 内存估算另加框选裁出来的几块（去噪点每像素 4 字节的块号、1 字节的掩码，锐化的输入和一档的结果）；`imageops.Prelim` 把框选的框原样
    占位进 `areas`（只用来估内存、定生成时能开哪几组）。
- **合成**（`imaging/imageops/areas.go`）：看到的图上的框四个角按这时的参数（`imageedit.Geometry`，浮点）换回原图，差 10⁻⁶ 以内的当整数，
  再往外取整。`photo_boxes`、`seal_boxes` 先删后加、有 `seal_boxes` 时 `seal` 按改完的章框判，见上面"局部处理"的"合成"。
- **预览的 `boxes`**：`imageops.BoxesOn`，换算同"版本对比"的 `Mark`（`imageedit.Geometry`）。
- 实测（Apple M 系列，A4 300 dpi 彩色 2480×3508，整页去噪点、去底色、文字增强、锐化、亮度对比度、纠斜 1.5°，文字行已在缓存里）：不带框
  生成约 120 ms、预览约 58 ms；再加 4 种 7 个框约 175 ms、83 ms；4 种 6 个整页大小的框约 245 ms、118 ms。

### 版本对比（能力 `imageops5`，M22-2）

requirements 5.12"处理记录和版本对比"：每版做了哪几步、在图上哪里，两版怎么对齐，差异在哪里。三个命令都只读、不改版本。
没有 `imageops5` 的客户端：界面照旧只有并排和同位切换，不显示几步、位置、差异。

| 命令 | 参数 | 结果 |
|---|---|---|
| `imageops_history` | `{fileId}` | `VersionHistory`：这个文件每一版做了哪几步（不带位置，只看参数，不取图） |
| `imageops_compare` | `{fileId, left, right}`（两个 snapshot_id） | `CompareInfo`：两版怎么对齐，中间每一版的几步和位置（只看参数，不取图） |
| `imageops_diff` | `{fileId, left, right}` | `CompareDiff`：两版的差异（取两版的图在本机算） |

壳每次现读 `GET /api/files/{fileId}/snapshots`（带会话；读到的各版本记进来源记录，`imageops_diff` 按它取图）。left、right 不是这个文件的
版本 → `invalid_request`、code `not_found`；两个一样也可以（没有中间的版本、没有差异）。left 比 right 新也可以（"中间的版本"按版本号取两者之间的）。

**坐标**：位置都是**那一版的全尺寸图**（snapshots 里的 `width_px × height_px`，看图控件显示的就是它）上的像素，x 向右、y 向下，连续坐标
（像素 (x, y) 占 [x, x+1) × [y, y+1)）。

**每一版的几何**：这一版的图 = 原图（`base_snapshot_id`；original、rescan、copy 是它自己）按 `edit_ops.settings`（restore 照抄被恢复那一版的；
没有就是空的）做：转正 → 旋转 → 纠斜（绕画布中心）→ 展平（只上下挪）→ 裁掉（`crop.mode` 是 cut 时减去框的左上角；fill 不变尺寸）。
同一张原图的两版之间按这个换算，不用图像配准。

```ts
VersionHistory = { versions: VersionSteps[] }       // 按 version_no 从小到大，每一版一项

VersionSteps = {
  snapshot_id: string
  version_no: number
  snapshot_type: 'original' | 'rescan' | 'copy' | 'edit' | 'restore'
  base_snapshot_id: string        // 这一版的原图（original、rescan、copy 是自己）
  parent_version_no: number | null   // parent_snapshot_id 的版本号；没有为 null
  restored_from: number | null    // restore：恢复成了哪一版（edit_ops.source_version_no）
  inferred: boolean               // edit_ops 里没有 steps（以前存的版本）：几步是和上一版的参数比出来的，按固定的生效顺序，status 都是 null
  steps: StepInfo[]               // original、rescan、copy：空的；restore：被恢复那一版的几步（它和它的上一版比），见下
}

StepInfo = {
  type: string                    // Op.type（rotate、orient、deskew、deskew_by、crop_auto、crop、dewarp、spine、holes、erase、despeckle、
                                  // whiten、seal、text_enhance、sharpen、grayscale、binarize、adjust；M22-3 起还有 photo_boxes、seal_boxes）
  status: 'applied' | 'nothing' | 'not_applicable' | 'unavailable' | null   // 记下的结果（edit_ops.steps）；按参数推出的是 null
  change: 'added' | 'changed' | 'removed' | 'none'   // 和上一版的参数比，这一种参数是新开的、改了的、去掉的、没变（nothing 等）
  page: boolean                   // 改整页的（去底色、黑白、文字增强、去噪、锐化、亮度对比度、灰度、去书脊阴影）；几何的、框的是 false；
                                  // 文字增强、去噪、锐化、亮度对比度只改了 areas 的那一组（整页那一项没变）也是 false（M22-3）
  detail: StepDetail
  extra: boolean                  // 记下的几步里没有、和上一版的参数比出来多了的（例如批量换掉了自动找的装订孔框）；按参数推出的版本都是 false
  undetected?: true               // M22-5：记下的这一步测不出（orient、deskew 的 nothing 且没有测出值，界面写"测不出方向""测不出倾斜"）；
                                  // nothing 而没有这个键的是测出了、已经是正的。其余不写；以前存的版本没有这个键，照旧
}

StepDetail = {                    // 只写和这一种有关的，没有的不写
  rotate?: number                 // rotate、orient：这一版比上一版多转了多少（0、90、180、270，顺时针）
  angle?: number                  // deskew、deskew_by：这一版的纠斜角度（度，正数顺时针，0 是不纠斜）
  level?: 'small' | 'medium' | 'large'   // despeckle、whiten、seal、text_enhance、sharpen：这一版的档
  mode?: 'cut' | 'fill'           // crop、crop_auto
  threshold?: number              // binarize：0 自动
  brightness?: number             // adjust：这一版的值
  contrast?: number
  added?: number                  // holes、erase：加的框数；seal：章框数；whiten、binarize：照片框数；
                                  // M22-3：despeckle、text_enhance、sharpen、adjust 是 areas 那一组加的框数，photo_boxes、seal_boxes 是加的框数
  removed?: number                // 去掉的框数（擦除框、章框、照片框、局部处理的框）
}
```

同一种操作的参数怎么比（`change`、`detail`、位置都从这里来）：rotate、orient 看 `rotate`；deskew、deskew_by 看 `deskew`；crop、crop_auto 看 `crop`；
dewarp 看 `dewarp`；holes 看 `erase` 里 `auto` 的框、erase 看不是 `auto` 的框；seal 看 `seal` 和 `seals`；whiten、binarize 看各自的键和 `photos`；
despeckle、text_enhance、sharpen、adjust 看同名的键和 `areas` 里同名的那一组（M22-3）；记下的几步里有 `photo_boxes`（`seal_boxes`）时，`photos`
（`seals`）的变化算在它上面，whiten、binarize（seal）只看各自的键；其余看同名的键。记下的几步里同一种参数有两步（rotate 和 orient、deskew 和 deskew_by、crop 和 crop_auto）时，参数的变化算在最后那一步上，
前面的 `change` 是 `none`。

```ts
CompareInfo = {
  left: CompareSide
  right: CompareSide
  aligned: boolean                // 两版是同一张原图修出来的（base_snapshot_id 相同）：transform 有值、能算差异
  transform: Affine | null        // 左边那版的像素 → 右边那版的像素：只有转角和平移（修图不缩放）；不算展平的位移
  rotation: number | null         // transform 的转角（度，顺时针为正，同 CSS rotate；−180～180）
  approximate: boolean            // 两版有一版展平过：transform 只能大致对上（差异照样按网格算准）
  versions: CompareVersion[]      // 版本号在两者之间（不含小的、含大的）的每一版，从小到大；两个一样时是空的
}
CompareSide = { snapshot_id: string, version_no: number, width: number, height: number }
Affine = { a: number, b: number, c: number, d: number, e: number, f: number }   // x' = a·x + c·y + e，y' = b·x + d·y + f

CompareVersion = VersionSteps & { steps: (StepInfo & { marks: StepMarks })[] }
StepMarks = { left: Mark[], right: Mark[] }   // 这一步的位置画在左边那版、右边那版上；换不过去的一边（不是同一张原图）是空的
Mark = {
  shape: 'box' | 'polygon' | 'keep' | 'grid'
  removed: boolean                // 去掉的（上一版有、这一版没有的框，界面用橙色）
  points: [number, number][]      // box：[[x0, y0], [x1, y1]]；polygon：四个角（纠斜过的框换到另一版上是斜的）；
                                  // keep：裁剪留下的部分（四个角），界面在它外面画斜线（裁掉的部分），整张都留下的不给；
                                  // grid：展平的网格点，cols × rows 个、按行
  cols?: number                   // grid
  rows?: number
}
```

- 画什么：holes、erase、seal（章框）、whiten 和 binarize 的照片框、局部处理的框（M22-3：despeckle、text_enhance、sharpen、adjust 的 `areas`，
  photo_boxes、seal_boxes）→ box 或 polygon（`removed` 的也给）；crop、crop_auto → keep；
  dewarp → grid；rotate、orient、deskew、deskew_by 和整页的 → 没有位置（marks 两边都是空的）。框整个换到图外的不给。
- restore 的版本：steps、marks 是被恢复那一版的（它和它的上一版比），`restored_from` 写恢复成了哪一版。

```ts
CompareDiff = {
  regions: DiffRegion[]           // 从上到下、再从左到右
  more: number                    // 右边多了的几处
  less: number                    // 右边少了的几处
  truncated: boolean              // 超过 50 处：只留面积大的 50 处
  quiet: StepRef[]                // 不在图上标的几步：整页的、摆正裁边的（rotate、orient、deskew、deskew_by、crop、crop_auto、dewarp 和 page 的），按版本号、先后
  elapsed_ms: number
  cached: boolean                 // 这次运行里算过的两版，直接给
}
DiffRegion = {
  x: number, y: number, w: number, h: number   // 右边那版的像素（整数，包住这一处）
  kind: 'more' | 'less'           // 右边比左边多了墨 / 少了墨
  cause: StepRef | null           // 可能是哪一步：位置和这一处重叠的那一步（重叠的有几步取最后一版的最后一步），没有就取整页的那一步，都没有为 null（"没有记录的改动"）
  cause_page: boolean             // cause 是按整页的那一步推的（没有位置重叠的）
  faint: boolean                  // 少了的、左边原来是淡字迹（比纸暗得不多）："看看有没有丢字"
}
StepRef = { version_no: number, type: string }
```

- 只有 `aligned` 的两版能算；不是同一张原图 → `invalid_request`、code `not_aligned`。
- 做法：两版都按总像素缩到约 400 万像素（宽高同比例；长折页也看得清）；把左边那版的每个点按两版的几何（含展平的网格：右边的点先按右边的网格挪回去，
  换到原图，再换到左边，左边的网格按列反解）取到右边的坐标上；两边都按"黑白"的自动做法（`binarize.threshold` 0 的那一套：纸色归一 + 局部阈值）
  转成黑白；一边有墨、一边没有的像素就是差异（多了的要左边那里是白纸：左边看得见的淡线、淡字被加深了不算，M22-4）。挨着的（约 1 mm 以内）并成一处，差异的像素合起来不到约 1 mm² 的不要。毫米按右边那版的 DPI 换算
  （没有 DPI 按 300）。只比两版都有的部分（裁掉的、转出去补白的不算）。
- 原图解码超过内存预算时用切块里合适的一层（`prepare_tiles` 做过的；没做过的先做）；取不到图 → `invalid_request`、code `source_unavailable`；
  太大 → code `too_large`（同 `imageedit_preview`）。
- 算过的两版（left、right 的 snapshot_id）在这次运行里记住最近 16 对，再问直接给（`cached: true`）；换服务器、退出登录时清掉。
- 和 `imageops_preview`、保存共用内存预算（按预算排队），不占"同时只做一个"（`busy`）。

**错误**（三个命令；`cause` 同"修图"的写法）：`fileId`、`left`、`right` 的格式不对 → `invalid_request`（不带 code）；不是这一页的版本 →
`not_found`；某一版的 settings 这个客户端读不了（更新的客户端存的写法）→ `invalid_settings`；只有 `imageops_diff`：`not_aligned`、
`source_unavailable`、`too_large`、`canceled`（超过 3 分钟、页面取消了调用：算的照样算完、记下）和原图解不了的 `unsupported_format`、
`unsupported`、`corrupt`。读 snapshots 时的错误同 `imageops_preview`（`not_configured`、`network`、404 → `not_found`）。

**实现说明**（M22-2a，客户端；不改上面的约定）：

- **代码**：几何（每一版的点 ↔ 原图，`transform`）在 `imaging/imageedit/align.go`（`Geometry`、`Align`），按像素比在
  `imaging/imageedit/diff.go`（`Diff`），几步、位置、差异的 cause 在 `imaging/imageops/history.go`、`compare.go`（`History`、`Compare`、
  `Explain`），壳在 `client/internal/shell/versions.go`。生成修图结果的算法没动。
- **几步**：
  - 每步的 `change`、`detail` 只写在带着这一种参数变化的那一步上（同一种参数有两步时是最后那一步）；前面的那步 `change: none`、
    `detail: {}`。`detail.rotate`、`detail.angle` 在带着变化的 rotate/orient、deskew/deskew_by 上总是写（没变是 0 和现在的角度）；
    holes、erase 的 `added`、`removed` 都写（可以是 0）；seal 的 `added` 是这一版的章框数，whiten、binarize 的是这一版的照片框数，
    0 不写；`removed` 是去掉的框数，0 不写。
  - 擦除框、裁剪框按 rotate 0 的坐标系比（同 `RotateSettings` 的换算）：只转了方向、框跟着转的不算变。章框、照片框是原图坐标，直接比
    （不看先后）。
  - 按参数补出来的一步（`inferred` 的、`extra` 的）：纠斜按 `auto` 写 `deskew` 或 `deskew_by`，裁剪按 `auto` 写 `crop_auto` 或
    `crop`，转角写 `rotate`；`extra` 的排在记下的几步后面，按固定的生效顺序。
- **位置**（`change` 是 `none` 的没有位置）：holes、erase 画这一版加的框和去掉的框（没变的框不画）；seal、whiten、binarize 画这一版
  开着时的全部章框、照片框，加上去掉的（`removed`）；despeckle、text_enhance、sharpen、adjust 画 `areas` 那一组加的框和去掉的框，只改了整页
  那一项的没有位置；photo_boxes、seal_boxes 画加的框和去掉的框（M22-3）；crop、crop_auto 画这一版的裁剪框（去掉了裁剪画上一版的，`removed`）；dewarp 的
  网格点在展平过的那一版上是均匀的（铺满旋转、纠斜之后的图，同 settings.dewarp 的网格点），换到没展平的一版上按网格挪回去（弯的）。
  点按 0.01 像素取整；四个角换过去还是横平竖直的给 `box`，否则 `polygon`。
- **差异**：两版按同一个比例缩小（大的那版约 400 万像素，小的不另放大），按灰度读；右边每个像素中心换到左边、双线性取值，换不过去的
  两边都当白，两版都有的部分边上再往里收 1.5 mm（图边上扫描黑边的渐变带里，两版编码的细微差别会在阈值附近翻来翻去）；墨的位置差 0.25 mm 以内不算差异；
  多了的还要左边 0.25 mm 以内是白纸（不算墨、按纸色归一后也不暗于 216，约纸色的 85%：真实的长折页框选锐化后表格里浅灰的细线变黑，原来报了
  50 多处）；少了的不这样放宽（淡字被拉浅到纸色的约 80%、还隐约看得见也报）；"约 1 mm 以内并成一处"是相隔不到 1 mm 的
  （所以擦掉几行字时每行一处：行距大于 1 mm）；`faint` 是这一处少了的墨里最暗的 1/10 按纸色归一后不暗于 140（纸是 255），看的是
  缩小时每个像素覆盖的原图区域里最暗的那个（大图纸上细的深线缩小后按面积平均会变浅，不算淡字迹）。`more`、`less` 是 `regions` 里
  两种各几处（截断之后的）。`left` 和 `right` 是同一版时不取图，没有差异。
- **已知的局限**：按自动黑白比，比纸色的约 75% 还淡的笔画两边都不算墨，被拉白了也比不出来（大档背景白化拉白的、比得出来的淡字是纸色
  的约 70%～75%）；亮度调高、手动阈值、去噪点弄没的淡字比得出来。
- **大图**：整张解码（灰度）的估算超过内存预算时，用切块里宽高都不小于比的尺寸的最小一层（`imagecache.WithTileLevel`，没切过的先切）。
  切块本身也要整张解码、估算比这里大，所以超过预算的图一般也切不了（`too_large`）；只有切块的估算比这里小的（例如只有一个条带的
  8 位灰度 TIFF）才走得到这一条。
- **缓存**：键是 `left`、`right` 的 snapshot_id（有先后）；同一对同时只算一次（后来的等它）。再问时照样现读 snapshots（检查是不是这一页
  的版本），`elapsed_ms` 是这一次调用的耗时。退出登录、换了用户、换服务器时清掉。
- **耗时**（M3 Pro，壳里整个调用：现读 snapshots、本机缓存里的两版解码、比）：A4 300 dpi 彩色 JPEG 一对（纠斜、去底色、擦除、裁掉）
  约 0.2 秒（仓库里最大的样本 `jpeg-rgb.jpg` 也是 A4 300 dpi，同样约 0.2 秒），A1 300 dpi（7016×9933）彩色一对约 0.85 秒。

### 设置页（能力 `settings`）

客户端的设置页（web 的 `/settings`，只在客户端里出现）用：

| 命令 | 参数 | 结果 |
|---|---|---|
| `local_dirs` | 无 | `{data, logs, cache}`，每项 `{path, size_bytes, file_count}` |
| `open_local_dir` | `{dir: 'data' \| 'logs' \| 'cache'}` | `null` |

- `local_dirs`：`data` 是整个数据目录（同 `shell_info.data_dir`，大小含日志、图片缓存、上传队列库），`logs` 是日志目录（按天滚动，留 14 天），`cache` 是本机图片缓存的目录（大小取缓存自己的统计，同 `cache_stats`）。路径只用来显示；
- `open_local_dir`：用系统的文件管理器（macOS 访达、Windows 资源管理器）打开其中一个目录。**`dir` 只能是这三个名字**（区分大小写，不能带空白、斜杠、`..`），其余一律 `invalid_request`；**页面给不了路径**，路径由壳按名字算（都在数据目录里）。目录不在、打不开时 `internal`（不带路径）。`--smoke` 时不打开（不抢焦点），照常校验参数、返回 `null`；
- 托盘菜单的"设置…"：壳显示主窗口，再发事件 `tray:open-settings`（没有数据），页面收到后跳到 `/settings`（没登录时先到登录页，登录后回来）。页面停在客户端自带的页面上时没人订阅，只是显示窗口。

## 事件

页面用运行时的 `Events.On(名字, ev => …)` 订阅，数据在 `ev.data`。

| 事件 | 数据 | 能力 |
|---|---|---|
| `upload:item` | `QueueItem` | `upload` |
| `upload:item-removed` | `{id}` | `upload` |
| `upload:progress` | `{id, sent, size}`（上传中约每 250 毫秒一次） | `upload` |
| `upload:state` | `QueueStatus` | `upload` |
| `upload:auth-required` | 无 | `upload` |
| `upload:upgrade-required` | `{details}`（426 的 details） | `upload` |
| `hotfolder:state` | `HotFolderStatus` | `upload` |
| `rescan:progress` | `{file_id, phase: 'hashing' \| 'cover' \| 'uploading', sent, size}` | `rescan` |
| `tray:error` | `{message}`（托盘上"继续热文件夹"失败） | `tray` |
| `tray:open-settings` | 无（托盘菜单的"设置…"，页面跳到设置页） | `settings` |
| `imageedit:progress` | `{file_id, phase: 'downloading' \| 'decoding' \| 'rendering' \| 'cover' \| 'encoding' \| 'uploading', sent, size}`（修图保存的进度，见[修图](#修图能力-imageedit)） | `imageedit` |
| `imageedit:batch` | `{batch: BatchStatus, page: BatchPage \| null}`（批量处理、撤销的进度，见[自动检测、批量处理](#自动检测批量处理m12-4)） | `imageedit` |

## 流

`doclite.api_stream`（能力 `api`）：SSE 等流式接口。页面用运行时的 `JSONStream('doclite.api_stream')` 打开，连上后先发一帧 `{req}`（同 `api_fetch` 的 `req`），壳逐条发回：

```ts
{ event: 'open', status: number, headers: Record<string, string> }
{ event: 'chunk', data: string }        // 按 UTF-8 字符边界切好的文本
{ event: 'end' }
{ event: 'error', kind: string, message: string }
```

`end`、`error` 之后壳关掉流。页面关流、页面重载、壳退出时壳断开到 server 的连接。4xx、5xx 也是 `open` → `chunk`（错误体）→ `end`。

## 取图地址

能力 `images`。和页面同源，`<img>`、`fetch`、OpenSeadragon 直接用；**只认来源记录**：图片信息要先经 `POST /api/files/batch` 或 `GET /api/files/{fid}/snapshots`（经 `api_fetch`）取得，壳记下其中的预签名地址，登录、退出、换服务器清空。

| 地址 | 内容 |
|---|---|
| `/shell/img/cover/<file_id>/<snapshot_id>` | 封面（JPEG） |
| `/shell/img/original/<file_id>/<snapshot_id>` | 原图（核对大小和 sha256） |
| `/shell/img/dzi/<file_id>/<snapshot_id>` | 分块描述（DZI 的 JSON 写法，块地址在 `Image.Url`） |
| `/shell/img/tile/<file_id>/<snapshot_id>/<级>/<x>_<y>.<jpg\|png>` | 一块（512×512、重叠 1） |
| `/shell/img/test/probe.png` | 自检的测试图（64×64） |
| `/shell/img/edit/<n>.jpg` | 修图的预览图（能力 `imageedit`，地址由 `imageedit_preview` 给出，壳只留最近 4 张，不在了 404 `not_found`） |
| `/shell/img/local/<local_id>.jpg` | 本机图片的缩略图（能力 `imageops`，JPEG、长边 360；不认来源记录，只认 `imageops_pick_local` 给的编号，不在了 404 `not_found`，做不了 422 `unsupported`） |

响应带 `Cache-Control: no-store`；封面、原图、分块描述带 `X-Doclite-Cache: hit|miss`。失败时是 JSON `{code, message}` 并带 `X-Doclite-Error: <code>`：404 `bad_path`、`not_found`（不在来源记录里）、`no_url`、`out_of_range`；422 切不了（`too_large`、`timeout`、`unsupported_format`、`unsupported`、`corrupt`），页面只显示封面；502 下载失败（`upstream`、`integrity`）；503 `unavailable`（可以重试）；500 `io`。

## 客户端自带的页面

能力 `pages`。简单的 HTML、CSS、JS，embed 在客户端里（`internal/shellpages`），不依赖 web，也用这份约定里的命令。

| 地址 | 用途 | 界面什么时候跳过来 |
|---|---|---|
| `/shell/` | 启动时的关口：没配置 → 连接页；连不上 → 连不上页（重试、修改地址）；版本过低 → 升级页；都没问题 → `location.replace('/')` | 不用跳（壳启动时自己打开） |
| `/shell/?edit` | 修改服务器地址（带上原地址；"取消"回 `/`）。已经配置过地址时壳会弹系统确认框 | 设置页、登录页里的"修改服务器地址"：`location.assign('/shell/?edit')` |
| `/shell/?upgrade` | 需要升级：**只信探测的结果**——`check_server` 确认 `upgrade_required` 才显示升级页，版本和下载地址只用探测到的（查询串里的一概不用）；探测说不用升级就回 `/`（一分钟里被带过来 3 次以上时停在"连不上"页说明，不来回跳） | 任何请求返回 426（`client_upgrade_required`）：`location.replace('/shell/?upgrade')` |

连接页先 `probe_server`，连得上才 `set_server`，再回 `/shell/`。macOS 上导航保护装不上时，资产服务器不给界面，在界面的地址上给出这一页的"客户端不能打开界面"（失败就关闭）。客户端没有 `pages` 能力时，界面隐藏"修改服务器地址"，426 时只提示。

## 兼容规则

- **server 和客户端**：server 的接口只增不改，兼容旧一版客户端；页面离不开的变化（例如 `api_fetch` 的约定变了、界面要用新接口而旧客户端嵌入的界面不会用）靠 server 的 `MIN_CLIENT_VERSION` 强制升级（低于它的客户端整页提示升级，自动更新在 M8）；
- **界面和客户端**：客户端嵌入哪个版本的 web 由 `client/WEB_VERSION` 定，打包时就配好。界面仍按能力判断本机功能：用到新命令前先看 `capabilities`，没有就隐藏或提示升级客户端；万一发出去了，客户端回 `unsupported`，界面照常提示，不报错；
- **客户端**不删、不改已有命令的参数和结果的意思；加字段可以（界面忽略不认识的字段）；
- **settings 加键**：旧客户端不认识的键报 `invalid_settings`，读不了带这个键的版本（打不开这一页的修图、批量里这一页失败）。`seals`（M19-3，
  能力 `imageops3` 起认）、`photos`（M21-3，能力 `imageops4` 起认）、`areas` 和多于 4 个的 `photos`（M22-3，能力 `imageops6` 起认）都是这样：M19-6 及以前的客户端读不了带 `photos` 的版本，M18 的客户端读不了
  带 `seals` 的版本（M19-3 当时没写，这里补上）。所以带新键的版本发出去时，server 的 `MIN_CLIENT_VERSION` 要提到认它的客户端版本（`photos`：
  带 `imageops4` 的那一版），旧客户端整页提示升级；
- **加功能**：新命令归进已有的一项能力（这项能力的含义没变时），或者加一项新能力；同时更新这份文档；
- 客户端的版本号在 `client/VERSION`，嵌入的界面的版本在 `client/WEB_VERSION`（来自 `web/package.json`），各自独立，设置页的"关于"里都显示。

## 信任边界

**谁能调桥**：只有资产服务器给出的同源页面——也就是**随客户端发布的界面**（嵌入的 web 产物）和**客户端自带的页面**（`/shell/`）。页面不来自网络（开发构建接 vite 时除外），所以信任它们就是信任客户端的发布包本身。

- 页面离不开资产服务器：macOS 的导航保护只许 `wails://localhost` 和 `about:`；**装不上时失败就关闭**（不给界面，只显示说明页）。Windows 的导航保护在 M8；CSP `frame-src 'none'`，没有 iframe；
- 资产服务器最外层的中间件拦下主机不对、`Origin` 不是资产服务器自己的（协议和主机不对；端口不管）、`Sec-Fetch-Site` 是 cross-site 或 same-site 的请求（包括桥的 `/wails/runtime`）。实测 macOS 的 WebKit 对自定义协议的 fetch 不带 `Origin`，这一道主要在 Windows（WebView2）上起作用；
- 桥的入口只放行 `Bridge.Invoke` 和取消调用（[桥的白名单](#桥的白名单)），Wails 运行时的其他对象（打开任意地址、剪贴板、系统对话框、窗口、退出）页面一概调不到；
- 界面调 server 只经会话代理：页面拿不到会话 Cookie，只能访问已配置地址上 `/api/` 下的路径。

**页面通过桥能做什么**（都限在已配置的服务器和用户自己的操作上）：

| 能力 | 能做的 | 限制 |
|---|---|---|
| `api` | 以当前登录的用户调已配置服务器的 `/api/` | 只许 `/api/` 下的路径和少数请求头；拿不到会话 Cookie；server 照常按菜单、项目授权检查 |
| `server` | 探测地址、换服务器地址 | 已经配置过地址时换地址要用户在系统确认框里点"改为新地址"；换了清空会话 |
| `external` | 用系统浏览器打开 http、https 地址 | 不能是 file:、自定义协议，不能带用户名密码 |
| `upload`、`rescan` | 把本机文件传到已配置服务器的某个文件夹 | 文件、监控目录只能由用户在系统对话框里选，页面给不了本机路径 |
| `images` | 读、清空本机图片缓存，切块 | 只认来源记录里的图；上限 100 MB–1 TB |
| `tray` | 读托盘状态 | |
| `settings` | 读数据、日志、图片缓存三个目录的路径和大小；用系统的文件管理器打开其中一个 | 只认 `data`、`logs`、`cache` 三个名字，路径由壳算，页面给不了路径 |
| `imageedit` | 按参数修一张图、预览，把修好的图作为新版本传到已配置的服务器；批量修、撤销一批（恢复到批量之前的版本） | 只认来源记录里的原图；上传的是壳自己生成的图，页面给不了本机文件和图片内容；批量只接受 file id，壳自己取当前版本；server 照常查权限和版本号 |
| `imageops` | 同 `imageedit`，另外：读用户选的本机图片、把处理结果当新文件传到已配置服务器的某个文件夹、把处理结果写到用户选的本机文件夹；找印章、照片时（`imageops3`、`imageops4`）把项目里那一页的预览缩小图带会话传给已配置服务器的检测接口 | 本机图片和输出文件夹只能由用户在系统对话框里选，页面只拿到不透明的编号（和用来显示的文件名、路径）；写本机不覆盖已有文件；本机图片不传给服务器找印章、照片 |
| `smoke` | 自检用的命令 | 只在 `--smoke` 进程里登记，正常启动时调了是 `unsupported` |

**会把本机路径告诉页面的**（都是为了显示）：`shell_info.data_dir`、`local_dirs` 的三个 `path`（设置页）；`cache_stats.dir`，缓存不可用时 `cache_stats.error` 也可能带路径（设置页的"本机图片缓存"）；`hotfolder_pick_dir` 的结果、`hotfolder_status.config.watch_dir`、`upload_recent` 的 `local_path`、`pick_and_enqueue_upload` 的 `skipped[].path`、`pick_and_rescan` 的 `local_name`（扫描上传页、上传结果）；`upload_status`、热文件夹的 `error` 和上传失败的 `error_message` 可能带用户选的目录；`imageops_pick_output_dir` 的 `path`、`BatchStatus.dest.path`、`BatchPage.output.path`（图像处理写到本机，M17）。imageops 的错误 message、缩略图的错误体不带本机路径（原因只写日志）。`internal` 错误不带：原始错误只写进客户端日志。

## 自检用的命令

只在 `--smoke` 时有（能力 `smoke`），说明见 `internal/shell/smoke.go`、`smokeflow.go`：`smoke_config`（`stage: 'main' | 'page'`）、`smoke_report {report}`（完整的自检交回后回 `{next: 'edit_server'}`，界面随即去 `/shell/?edit`）、`smoke_shell_view`（客户端自带的页面报告状态）、`smoke_flow_prepare`、`smoke_flow_drop`、`smoke_external_check {url, fileName, size}`。自检里 `open_external`、两个系统对话框不弹出，改走自检准备好的文件和目录；`open_local_dir` 不打开文件管理器。
