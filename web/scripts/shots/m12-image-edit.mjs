// M12-3 修图窗口的截图和断言（requirements 5.12；Mockup doclite-image-editor.html 第 3、4 节）：从 /files（右键"修图…"、
// 看原图的"修图"）、/review（"修图"和键 E）、/scan（待重扫的"修图"）打开同一个修图窗口；调整、保存后的说明、保存成功、
// 409 conflict、版本页签、恢复旧版本；封面网格、详情的"已修图"和"审的是 v1，当前 v2"；批量通过带 snapshot_ids 的 409；
// 重扫 409 invalid_state 按当前版本类型区分。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=admin123456 npm run screenshots -- --spec scripts/shots/m12-image-edit.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式：页面认为自己在客户端里；/shell/img/ 取图用客户端的 Go 代码）。要先有 `npm run seed` 的 DEMO-A
// 和演示账号（demo_scanner、demo_manager、demo_reviewer，密码 demo123456）。脚本在 DEMO-A 根下建一个「截图验证 M12-3 修图
// <时间>」临时文件夹、用接口传 13 页、做好各页的审核状态，跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
//
// 壳的桥在页面里模拟（scripts/lib/wails-mock.mjs + 下面的 editMock）：
// - imageedit_preview：从 devshell 的 /shell/img/original/<file>/<snapshot> 取原图（PNG），用 canvas 按参数旋转、纠斜、裁剪 /
//   涂白，缩到长边 1200，返回 data: 的 JPEG 和壳一样的尺寸字段（full_*、output_*、format、color_mode、dpi）；
// - imageedit_save：同样用 canvas 生成全尺寸的 PNG（写 pHYs 的 DPI）和封面，按壳的字段顺序 multipart 发到真实 server 的
//   POST /api/files/{fid}/edit，发 imageedit:progress，原样交回 server 的结果或错误。`window.__mockEdit.fail = 'too_large'`
//   让下一次保存像壳一样报 too_large。
// - 清理三项（M12-5）：预览、保存都用 wails-mock.mjs 的 window.__mockCleanup 粗略模拟（二值化时 canvas 上做阈值、白化时提亮），
//   预览给 binarize_threshold，开了二值化时 format png、color_mode bw；`window.__mockEdit.oldClient = true` 像 M12-4 的客户端，
//   参数里有这三项时报 not_supported_yet。
//
// 截图（docs/screenshots/m12/，或 --out）：
// - m12-edit-files：/files 右键"修图…"（中途另存 m12-edit-files-menu）→ 修图窗口：右转、纠斜 −3.2°、框选裁剪（m12-edit-crop）、
//   按住空格看原图（m12-edit-hold-original）、"保存后"一栏（m12-edit-adjust）→ Ctrl+S 保存（m12-edit-saving、m12-edit-saved）
//   → 下一页、上一页回来显示上次的参数 → 改了参数再翻页要确认放弃（m12-edit-discard）→ 关窗后封面和详情标"已修图"；
//   看原图对话框工具栏的"修图"（m12-edit-from-viewer）。
// - m12-edit-conflict：打开后页面之外出了新版本，保存 409 conflict"这一页已经有新版本（v2），请重新打开再修"
//   （m12-edit-conflict-409），点"重新打开"换成 v2；壳报 too_large 时"这张图太大，不能在本机修"（m12-edit-too-large）。
// - m12-edit-versions：版本页签（点 v1 在预览里看它，m12-edit-versions-view）、恢复 v1（确认框 m12-edit-restore-confirm）→ v3 恢复；再恢复 v2 → v4，
//   调整页签显示 v2 的参数；在锁定的件里的页写"件上会标'锁定后有新版本'"（m12-edit-locked）。
// - m12-edit-review：/review 工具栏"修图 E"，按 E 打开（m12-edit-review-open，保存后"待审，不变"）→ 保存后关窗，审核台
//   换成 v2，按 A 审的是 v2；已通过后被修过的页写"审的是 v1，当前 v2"（m12-review-reviewed-version）；批量通过时有一页
//   刚被修过：409"有 1 页刚有了新版本，请看过再通过"（m12-review-batch-conflict），刷新后再批量通过成功。
// - m12-edit-scan：/scan 待重扫的"修图"和"上传重扫件"并排（m12-edit-scan-list）→ 保存后"会回到 演示审核员 那里重新审核
//   （第 2 轮）"（m12-edit-scan-dialog）→ 保存后留在这一页，列表里这一页离开；已驳回、有两版的页恢复旧版本先提示回去再审
//   （m12-edit-restore-rejected）；重扫件对话框开着时这一页被修图：选重扫件后"这一页刚被修图后回去审核了，不用再传"
//   （m12-rescan-after-edit）。
// - m12-edit-cleanup（M12-5）：清理一组：去噪点 大、背景白化 中（m12-edit-cleanup-on）→ 二值化自动，写预览算出的阈值、提示红章会
//   变黑、保存后"PNG（1 位黑白，无损）"（m12-edit-binarize-auto）→ 手动从自动的阈值开始，拖到 160（m12-edit-binarize-manual）→ 保存，
//   edit_ops 带这三项，再显示上次的参数（m12-edit-cleanup-saved）。
// - m12-edit-cleanup-old：M12-4 的客户端（三项报 not_supported_yet）：打开去噪点后退回、三项禁用、提示升级客户端；
//   新客户端修过三项的页在旧客户端里预览报"请升级客户端"（m12-edit-cleanup-old-page）。

import { createHash } from 'node:crypto'
import { mkdirSync } from 'node:fs'

import { makeScanPage } from '../lib/scan-pages.mjs'
import { installImageCleanupMock, installWailsMock, useShellSession } from '../lib/wails-mock.mjs'

const admin = process.env.INIT_ADMIN_USERNAME ?? 'admin'
const adminPassword = process.env.INIT_ADMIN_PASSWORD ?? 'change-me-now'
const demoPassword = process.env.DEMO_PASSWORD ?? 'demo123456'
const PROJECT = 'DEMO-A'
const SCANNER = 'demo_scanner'
const MANAGER = 'demo_manager'
const REV = 'demo_reviewer'
const IDLE = 'networkidle2'
const SERVER = 'http://127.0.0.1:9080'

const OUT = (() => {
  const i = process.argv.indexOf('--out')
  const dir = i > 0 ? process.argv[i + 1] : '../docs/screenshots/m12'
  mkdirSync(dir, { recursive: true })
  return dir
})()

const BASE = (() => {
  const i = process.argv.indexOf('--base')
  const v = i > 0 ? process.argv[i + 1] : (process.env.DOCLITE_WEB ?? 'http://127.0.0.1:5173')
  return v.replace(/\/$/, '')
})()

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

function assert(cond, message) {
  if (!cond) throw new Error(`断言失败：${message}`)
}

function stamp() {
  return new Date().toISOString().replace(/[-:T]/g, '').slice(0, 14)
}

// ---------- 页面之外调接口 ----------

async function login(username, password) {
  let cookie = ''
  const call = async (method, path, body, { allow = [] } = {}) => {
    const res = await fetch(BASE + path, {
      method,
      headers: {
        Accept: 'application/json',
        ...(body !== undefined && !(body instanceof FormData) ? { 'Content-Type': 'application/json' } : {}),
        ...(cookie ? { Cookie: cookie } : {}),
      },
      body: body === undefined ? undefined : body instanceof FormData ? body : JSON.stringify(body),
    })
    const sc = res.headers.get('set-cookie')
    if (sc) cookie = sc.split(';')[0]
    const text = await res.text()
    const data = text ? JSON.parse(text) : undefined
    if (!res.ok && !allow.includes(res.status)) throw new Error(`${username}: ${method} ${path} → ${res.status} ${data?.code}: ${data?.message}`)
    return data
  }
  await call('POST', '/api/auth/login', { username, password })
  call.cookie = () => cookie
  return call
}

function pageBytes(seed, pageNo, color) {
  const p = makeScanPage({ seed, pageNo, color })
  return { png: Buffer.from(p.png), cover: Buffer.from(p.cover) }
}

async function uploadPage(call, folderId, name, bytes) {
  const form = new FormData()
  form.append('file_name', name)
  form.append('cover', new Blob([bytes.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([bytes.png], { type: 'image/png' }), 'page.png')
  return call('POST', `/api/folders/${folderId}/files`, form)
}

/** 页面之外修一页（像另一台客户端）：发一张合成的图当修好的结果。 */
async function editPage(call, fileId, expected, settings, bytes) {
  const form = new FormData()
  form.append('expected_version_no', String(expected))
  form.append('edit_ops', JSON.stringify({ engine: 'doclite-client/1', settings }))
  form.append('content_sha256', createHash('sha256').update(bytes.png).digest('hex'))
  form.append('cover', new Blob([bytes.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([bytes.png], { type: 'image/png' }), 'v.png')
  return call('POST', `/api/files/${fileId}/edit`, form)
}

/** P_01…P_13 各自的用途和准备好的状态（见 context）。 */
const PAGES = 13
const SETTINGS_V2 = { rotate: 90, deskew: { angle: -3.2 }, crop: { x: 120, y: 90, w: 2000, h: 1400, mode: 'cut' } }

let ctxPromise = null
let temp = null

/**
 * 登录几个账号，在 DEMO-A 根下建临时文件夹、传 11 页并做好状态（只做一次）：
 * P_01 修图主流程、P_02 看原图里修图、P_03 冲突（都待分配）；P_04 已驳回（/scan 修图）；P_05 待审（/review 修图后按 A）；
 * P_06 v1 通过后被修成 v2；P_07、P_08 待审（批量通过）；P_09 已驳回（重扫件对话框开着时被修图）；P_10 v2（修图）被驳回
 * （恢复旧版本要回去再审）；P_11 v2 修图（版本页签、恢复）；P_12 彩色带红章（清理三项）、P_13（旧客户端没有清理三项），都待分配。
 */
function context() {
  ctxPromise ??= (async () => {
    const adminApi = await login(admin, adminPassword)
    const projects = await adminApi('GET', '/api/projects')
    const project = projects.find((p) => p.project_code === PROJECT)
    if (!project) throw new Error(`找不到项目 ${PROJECT}，先跑 npm run seed`)
    const scanner = await login(SCANNER, demoPassword)
    const mgr = await login(MANAGER, demoPassword)
    const rev = await login(REV, demoPassword)
    const reviewers = await mgr('GET', `/api/projects/${project.id}/reviewers`)
    const r = reviewers.reviewers.find((x) => x.username === REV)
    if (!r) throw new Error(`${REV} 不在 ${PROJECT} 的可分配审核人里`)
    const name = `截图验证 M12-3 修图 ${stamp()}`
    const top = await adminApi('POST', '/api/folders', { parent_id: project.root_folder_id, folder_name: name, remark: '库房 B 架 2 层（M12-3 截图脚本临时建的，做完会删掉）' })
    temp = { id: top.id, name }
    const seed = `M12-3 ${stamp()} ${Math.random()}`
    const files = []
    for (let i = 1; i <= PAGES; i++) {
      const res = await uploadPage(scanner, top.id, `P_${String(i).padStart(2, '0')}.png`, pageBytes(seed, i, i === 12 || undefined))
      files.push({ file_id: res.file_id, file_name: res.file_name, snapshot_id: res.snapshot_id })
    }
    const P = (n) => files[n - 1]
    const assign = (ns) => mgr('POST', `/api/projects/${project.id}/review-assignments`, { reviewer_id: r.id, file_ids: ns.map((n) => P(n).file_id) })
    const reject = (n, reasons) => rev('POST', `/api/files/${P(n).file_id}/review`, { result: 'rejected', reject_reasons: reasons })
    // P_10：先修成 v2，再分配、驳回 v2。P_11：修成 v2（待分配）。
    await editPage(scanner, P(10).file_id, 1, { rotate: 180 }, pageBytes(seed, 110))
    await editPage(scanner, P(11).file_id, 1, SETTINGS_V2, pageBytes(seed, 111))
    await assign([4, 5, 6, 7, 8, 9, 10])
    await reject(4, ['orient'])
    await reject(9, ['skew'])
    await reject(10, ['skew'])
    await rev('POST', `/api/files/${P(6).file_id}/review`, { result: 'approved' })
    await editPage(scanner, P(6).file_id, 1, { deskew: { angle: 1.5 } }, pageBytes(seed, 106))
    // 锁定的件里的一页（seed 的「Z001-WS·2025-Y-BGS-0001」）：用归类信息找。
    return { project, admin: adminApi, scanner, mgr, rev, revId: r.id, revName: r.display_name, folder: top, files, P, seed }
  })()
  return ctxPromise
}

async function dropTemp() {
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise
  await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  console.log(`  已删除临时文件夹「${temp.name}」`)
  temp = null
}

async function snapshotsOf(ctx, fileId) {
  return (await ctx.admin('GET', `/api/files/${fileId}/snapshots`)).snapshots
}

// ---------- 壳模式：修图命令的模拟 ----------

/** 页面里的模拟（会被序列化，不能引用外部变量）。 */
function editMock() {
  const shell = window.__shell
  // oldClient：像 M12-4 的客户端，参数里有清理三项时预览、保存报 not_supported_yet。
  const mock = { fail: null, busy: false, uploadHold: 600, oldClient: false }
  window.__mockEdit = mock
  const wait = (ms) => new Promise((r) => setTimeout(r, ms))
  const checkCleanup = (settings) => {
    if (mock.oldClient && ['despeckle', 'whiten', 'binarize'].some((k) => settings?.[k] != null)) {
      throw { kind: 'invalid_request', code: 'not_supported_yet', message: '去噪点、背景白化、二值化：这个版本的客户端还没有（截图模拟）' }
    }
  }
  const snaps = new Map()
  async function snapshotOf(fileId, sid) {
    if (!snaps.has(sid)) {
      const res = await fetch(`/api/files/${fileId}/snapshots`, { cache: 'no-store' })
      if (res.ok) for (const s of (await res.json()).snapshots) snaps.set(s.snapshot_id, s)
    }
    const s = snaps.get(sid)
    if (!s) throw { kind: 'invalid_request', code: 'not_found', message: '这一版不在客户端的来源记录里（截图模拟）' }
    return s
  }
  const images = new Map()
  function loadImage(fileId, sid) {
    if (!images.has(sid)) {
      images.set(
        sid,
        new Promise((resolve, reject) => {
          const im = new Image()
          im.onload = () => resolve(im)
          im.onerror = () => {
            images.delete(sid)
            reject({ kind: 'network', code: 'download_failed', message: '取不到原图（截图模拟）' })
          }
          im.src = `/shell/img/original/${fileId}/${sid}`
        }),
      )
    }
    return images.get(sid)
  }
  const FORMAT = { 'image/jpeg': 'jpeg', 'image/tiff': 'tiff' }
  /** 按参数画：旋转 → 纠斜（绕中心，补白）→ 裁掉 / 涂白（beforeCrop 时不裁），再缩放 scale。 */
  function render(im, settings, scaleFor, beforeCrop) {
    const W0 = im.naturalWidth
    const H0 = im.naturalHeight
    const rot = settings.rotate || 0
    const swap = rot === 90 || rot === 270
    const FW = swap ? H0 : W0
    const FH = swap ? W0 : H0
    const angle = settings.deskew ? settings.deskew.angle : 0
    if (Math.abs(angle) > 15) throw { kind: 'invalid_request', code: 'invalid_settings', message: '纠斜角度超出 ±15°' }
    const c0 = settings.crop
    if (c0 && (c0.x < 0 || c0.y < 0 || c0.w <= 0 || c0.h <= 0 || c0.x + c0.w > FW || c0.y + c0.h > FH)) {
      throw { kind: 'invalid_request', code: 'invalid_settings', message: '裁剪框超出了旋转、纠斜之后的图' }
    }
    const crop = beforeCrop ? null : c0
    const cut = crop && crop.mode === 'cut'
    const outW = cut ? crop.w : FW
    const outH = cut ? crop.h : FH
    const s = scaleFor(outW, outH)
    const cw = Math.max(1, Math.round(outW * s))
    const ch = Math.max(1, Math.round(outH * s))
    const canvas = document.createElement('canvas')
    canvas.width = cw
    canvas.height = ch
    const g = canvas.getContext('2d')
    g.fillStyle = '#fff'
    g.fillRect(0, 0, cw, ch)
    g.save()
    g.scale(s, s)
    if (cut) g.translate(-crop.x, -crop.y)
    g.translate(FW / 2, FH / 2)
    g.rotate(((rot + angle) * Math.PI) / 180)
    g.drawImage(im, -W0 / 2, -H0 / 2)
    g.restore()
    if (crop && crop.mode === 'fill') {
      g.fillStyle = '#fff'
      const [x, y, w, h] = [crop.x * s, crop.y * s, crop.w * s, crop.h * s]
      g.fillRect(0, 0, cw, y)
      g.fillRect(0, y + h, cw, ch - y - h)
      g.fillRect(0, y, x, h)
      g.fillRect(x + w, y, cw - x - w, h)
    }
    // 截图里看得出是模拟：右下角写一行小字。
    return { canvas, FW, FH, outW: crop && cut ? crop.w : FW, outH: crop && cut ? crop.h : FH }
  }
  const toBlob = (canvas, type, q) => new Promise((r) => canvas.toBlob(r, type, q))
  // PNG 加 pHYs（DPI）：插在 IHDR 后面。
  const CRC = (() => {
    const t = new Uint32Array(256)
    for (let n = 0; n < 256; n++) {
      let c = n
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
      t[n] = c >>> 0
    }
    return t
  })()
  const crc32 = (bytes) => {
    let c = 0xffffffff
    for (const b of bytes) c = CRC[(c ^ b) & 0xff] ^ (c >>> 8)
    return (c ^ 0xffffffff) >>> 0
  }
  function withDpi(png, dpi) {
    if (!dpi) return png
    const ppm = Math.round(dpi / 0.0254)
    const chunk = new Uint8Array(21)
    const v = new DataView(chunk.buffer)
    v.setUint32(0, 9)
    chunk.set([0x70, 0x48, 0x59, 0x73], 4)
    v.setUint32(8, ppm)
    v.setUint32(12, ppm)
    chunk[16] = 1
    v.setUint32(17, crc32(chunk.subarray(4, 17)))
    const out = new Uint8Array(png.length + 21)
    out.set(png.subarray(0, 33), 0)
    out.set(chunk, 33)
    out.set(png.subarray(33), 54)
    return out
  }
  const hex = (buf) => [...new Uint8Array(buf)].map((b) => b.toString(16).padStart(2, '0')).join('')

  Object.assign(shell.commands, {
    async imageedit_preview(args) {
      const started = performance.now()
      checkCleanup(args.settings)
      const snap = await snapshotOf(args.fileId, args.snapshotId)
      const im = await loadImage(args.fileId, args.snapshotId)
      const settings = args.settings || {}
      const r = render(im, settings, (w, h) => Math.min(1, 1200 / Math.max(w, h)), !!args.beforeCrop)
      const full = render(im, settings, () => 0.0001, !!args.beforeCrop)
      // 清理三项在裁剪之后：框选时（beforeCrop）不做。开了二值化的结果是 1 位黑白 PNG。
      const threshold = args.beforeCrop ? null : window.__mockCleanup(r.canvas, settings)
      const bw = !!settings.binarize || snap.color_mode === 'bw'
      return {
        url: r.canvas.toDataURL('image/jpeg', 0.85),
        width: r.canvas.width,
        height: r.canvas.height,
        full_width: r.FW,
        full_height: r.FH,
        output_width: full.outW,
        output_height: full.outH,
        format: bw ? 'png' : (FORMAT[snap.mime_type] ?? 'png'),
        color_mode: bw ? 'bw' : (snap.color_mode ?? 'color'),
        dpi: snap.dpi,
        binarize_threshold: settings.binarize ? threshold : null,
        cached: true,
        load_ms: 0,
        render_ms: Math.round(performance.now() - started),
        encode_ms: 0,
        elapsed_ms: Math.round(performance.now() - started),
      }
    },
    async imageedit_save(args) {
      if (mock.busy) throw { kind: 'invalid_request', code: 'busy', message: '正在保存另一页（截图模拟）' }
      checkCleanup(args.settings)
      if (mock.fail === 'too_large') {
        mock.fail = null
        throw { kind: 'invalid_request', code: 'too_large', message: '这张图太大，不能在本机修（截图模拟）' }
      }
      mock.busy = true
      const started = performance.now()
      try {
        const progress = (phase, sent = 0, size = 0) => shell.emit('imageedit:progress', { file_id: args.fileId, phase, sent, size })
        const snap = await snapshotOf(args.fileId, args.snapshotId)
        progress('downloading')
        const im = await loadImage(args.fileId, args.snapshotId)
        await wait(150)
        progress('decoding')
        await wait(150)
        progress('rendering')
        const r = render(im, args.settings || {}, () => 1, false)
        window.__mockCleanup(r.canvas, args.settings || {})
        await wait(150)
        progress('cover')
        const long = Math.max(r.canvas.width, r.canvas.height)
        const cs = Math.min(1, 400 / long)
        const cover = document.createElement('canvas')
        cover.width = r.canvas.width >= r.canvas.height ? Math.min(400, long) : Math.max(1, Math.round(r.canvas.width * cs))
        cover.height = r.canvas.width >= r.canvas.height ? Math.max(1, Math.round(r.canvas.height * cs)) : Math.min(400, long)
        cover.getContext('2d').drawImage(r.canvas, 0, 0, cover.width, cover.height)
        const coverBlob = await toBlob(cover, 'image/jpeg', 0.75)
        progress('encoding')
        const png = withDpi(new Uint8Array(await (await toBlob(r.canvas, 'image/png')).arrayBuffer()), snap.dpi)
        const sha = hex(await crypto.subtle.digest('SHA-256', png))
        const editOps = { engine: 'doclite-client/1', settings: args.settings || {} }
        const send = async (withCover) => {
          const form = new FormData()
          form.append('expected_version_no', String(args.expectedVersionNo))
          form.append('edit_ops', JSON.stringify(editOps))
          form.append('content_sha256', sha)
          if (withCover) form.append('cover', coverBlob, 'cover.jpg')
          form.append('file', new Blob([png], { type: 'application/octet-stream' }), 'v.png')
          progress('uploading', 0, png.length)
          await wait(100)
          progress('uploading', Math.floor(png.length / 2), png.length)
          await wait(mock.uploadHold)
          const res = await fetch(`/api/files/${args.fileId}/edit`, { method: 'POST', body: form })
          return { res, body: await res.json() }
        }
        let attempts = 1
        let coverStatus = 'included'
        let { res, body } = await send(true)
        if (res.status === 400 && body.code === 'invalid_cover') {
          attempts++
          coverStatus = 'rejected'
          ;({ res, body } = await send(false))
        }
        progress('uploading', png.length, png.length)
        const ok = res.status === 201
        return {
          result: ok ? body : null,
          error: ok ? null : { status: res.status, code: body.code, message: body.message, details: body.details ?? null },
          format: 'png',
          mime_type: 'image/png',
          color_mode: args.settings?.binarize ? 'bw' : (snap.color_mode ?? 'color'),
          width: r.canvas.width,
          height: r.canvas.height,
          dpi: snap.dpi,
          size: png.length,
          sha256: sha,
          cover: { status: coverStatus, reason: null, ms: 12 },
          attempts,
          edit_ops: editOps,
          timings: { download_ms: 0, decode_ms: 150, render_ms: 150, encode_ms: 50, cover_ms: 12, upload_ms: 700 },
          elapsed_ms: Math.round(performance.now() - started),
        }
      } finally {
        mock.busy = false
      }
    },
  })
}

/** 壳模式的页面：用 user 的会话，装上桥的模拟和修图命令。 */
async function shellInit(page, user, extra) {
  const ctx = await context()
  await useShellSession(page, BASE, ctx[user].cookie())
  await installWailsMock(page, { serverUrl: SERVER }, editMock)
  await installImageCleanupMock(page)
  if (extra) await page.evaluateOnNewDocument(extra.fn, extra.arg)
}

// ---------- 页面上的操作 ----------

async function openFolder(page, folderId) {
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/files?folder=${folderId}`, { waitUntil: IDLE })
  await page.waitForSelector('[data-testid=files-page][data-list=ready]', { timeout: 15000 })
}

async function rightClickFile(page, fileId) {
  const sel = `[data-testid=file-cell][data-file-id="${fileId}"], [data-testid=file-row][data-file-id="${fileId}"]`
  await page.waitForSelector(sel, { timeout: 10000 })
  await page.click(sel, { button: 'right' })
  await page.waitForSelector('[data-testid=context-menu] [data-testid=menu-edit-image]', { visible: true, timeout: 5000 })
  await sleep(150)
}

/** 等修图窗口载入好这一页、预览出来。 */
async function waitEdit(page, fileId, { version, preview = 'ready', timeout = 15000 } = {}) {
  await page.waitForFunction(
    (fid, v, pv) => {
      const el = document.querySelector('[data-testid=image-edit]')
      if (!el || el.dataset.fileId !== fid || el.dataset.state !== 'ready') return false
      if (v != null && el.dataset.version !== String(v)) return false
      return !pv || el.dataset.preview === pv
    },
    { timeout, polling: 50 },
    fileId,
    version ?? null,
    preview,
  )
  await sleep(250)
}

function editData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const text = (id) => el?.querySelector(`[data-testid=${id}]`)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    return {
      ...(el?.dataset ?? {}),
      title: text('edit-title'),
      subtitle: text('edit-subtitle'),
      afterVersion: text('edit-after-version'),
      afterFormat: text('edit-after-format'),
      afterReview: text('edit-after-review'),
      afterLock: text('edit-after-lock'),
      message: text('edit-message'),
      saveHint: text('edit-save-hint'),
      deskew: text('edit-deskew-value'),
      saveDisabled: el?.querySelector('[data-testid=edit-save]')?.disabled ?? null,
    }
  })
}

/** 页面调过的 imageedit_* 命令。 */
function editCalls(page, cmd) {
  return page.evaluate((c) => window.__shell.calls.filter((x) => x.cmd === c).map((x) => x.args), cmd)
}

/** 修图窗口的清理一组（M12-5）。 */
function cleanData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit] [data-testid=edit-clean]')
    const q = (sel) => el?.querySelector(sel) ?? null
    const text = (sel) => q(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    const ops = {}
    for (const b of el?.querySelectorAll('[data-testid=edit-clean-op]') ?? []) ops[b.dataset.op] = { on: b.dataset.on === 'true', disabled: b.disabled }
    const levels = {}
    for (const b of el?.querySelectorAll('[data-testid=edit-clean-level].on') ?? []) levels[b.dataset.op] = b.dataset.level
    return {
      unsupported: el?.dataset.unsupported === 'true',
      ops,
      levels,
      mode: q('[data-testid=edit-binarize-mode].on')?.dataset.mode ?? null,
      threshold: q('[data-testid=edit-binarize-threshold]')?.value ?? null,
      value: text('[data-testid=edit-binarize-value]'),
      auto: text('[data-testid=edit-binarize-auto]'),
      warn: text('[data-testid=edit-binarize-warn]'),
      old: text('[data-testid=edit-clean-old]'),
    }
  })
}

/** 拖一个滑块（同 setDeskew）。 */
async function setRange(page, testid, value) {
  await page.evaluate(
    (id, v) => {
      const el = document.querySelector(`[data-testid=image-edit] [data-testid=${id}]`)
      const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
      const from = Number(el.value)
      for (let i = 1; i <= 6; i++) {
        set.call(el, String(Math.round(from + ((v - from) * i) / 6)))
        el.dispatchEvent(new Event('input', { bubbles: true }))
      }
      el.dispatchEvent(new Event('change', { bubbles: true }))
    },
    testid,
    value,
  )
}

/** 拖动纠斜滑块到某个角度（像用户拖：一串 input 事件，最后一个 change）。 */
async function setDeskew(page, angle) {
  await page.evaluate((a) => {
    const el = document.querySelector('[data-testid=edit-deskew]')
    const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
    const steps = 6
    for (let i = 1; i <= steps; i++) {
      set.call(el, String(((a * i) / steps).toFixed(1)))
      el.dispatchEvent(new Event('input', { bubbles: true }))
    }
    el.dispatchEvent(new Event('change', { bubbles: true }))
  }, angle)
}

/** 在预览上拖一个框（fx0..fy1 是图上的相对位置）。 */
async function dragCrop(page, fx0, fy0, fx1, fy1) {
  const box = await page.$eval('[data-testid=edit-preview-img]', (el) => {
    const r = el.getBoundingClientRect()
    return { x: r.left, y: r.top, w: r.width, h: r.height }
  })
  await page.mouse.move(box.x + box.w * fx0, box.y + box.h * fy0)
  await page.mouse.down()
  for (let i = 1; i <= 8; i++) {
    await page.mouse.move(box.x + box.w * (fx0 + ((fx1 - fx0) * i) / 8), box.y + box.h * (fy0 + ((fy1 - fy0) * i) / 8))
  }
  await page.mouse.up()
}

async function clickRow(page, fileId, mods = []) {
  const sel = `[data-testid=review-row][data-file-id="${fileId}"]`
  await page.waitForSelector(sel, { timeout: 10000 })
  for (const m of mods) await page.keyboard.down(m)
  await page.click(sel)
  for (const m of [...mods].reverse()) await page.keyboard.up(m)
}

async function clickIn(page, testid) {
  await page.click(`[data-testid=image-edit] [data-testid=${testid}]`)
}

async function confirmAlert(page, text) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  const ok = await page.evaluateHandle(
    (t) => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === t),
    text,
  )
  assert(ok.asElement(), `确认框里没有按钮「${text}」`)
  await ok.asElement().click()
  await page.waitForFunction(() => !document.querySelector('[role=alertdialog][data-state=open]'), { timeout: 10000 })
}

async function alertText(page) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  await sleep(250)
  return page.$eval('[role=alertdialog]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
}

async function closeEdit(page) {
  await clickIn(page, 'edit-close')
  await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
}

// ---------- 截图 ----------

const shots = [
  {
    name: 'm12-edit-files',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p1 = ctx.P(1)
      const p2 = ctx.P(2)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p1.file_id)
      await page.screenshot({ path: `${OUT}/m12-edit-files-menu.png` })
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p1.file_id, { version: 1 })
      let d = await editData(page)
      assert(d.title === '第 1 页 · P_01.png', `标题：${d.title}`)
      assert(d.subtitle === '当前 v1 原始上传 · 待分配', `副标题：${d.subtitle}`)
      assert(d.saveDisabled === true && d.saveHint === '参数和当前版本一样，不用保存', `没改参数时不能保存：${d.saveDisabled} ${d.saveHint}`)
      assert(d.afterVersion === '新版本 v2（修图）：没有调整', `保存后：${d.afterVersion}`)
      assert(d.afterFormat?.startsWith('格式：PNG（和原图一样，无损） · DPI 保持 200 · 1654×2339'), `格式：${d.afterFormat}`)
      assert(d.afterReview === '审核状态：待分配，不变', `审核状态：${d.afterReview}`)
      const first = (await editCalls(page, 'imageedit_preview'))
      assert(first.every((a) => a.snapshotId === p1.snapshot_id && a.fileId === p1.file_id), '预览用的是原图（v1）')
      console.log('  ✓ 右键"修图…"打开修图窗口：v1 原始上传，参数没变时不能保存，保存后写 PNG、DPI 200、待分配不变')

      // 右转、纠斜 −3.2°、框选裁剪。
      await clickIn(page, 'edit-rotate-right')
      await setDeskew(page, -3.2)
      await waitEdit(page, p1.file_id, { version: 1 })
      d = await editData(page)
      assert(d.deskew === '−3.2°', `纠斜：${d.deskew}`)
      await clickIn(page, 'edit-crop-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-cropping=true]', { timeout: 5000 })
      await dragCrop(page, 0.08, 0.1, 0.9, 0.88)
      await page.waitForSelector('[data-testid=crop-box]', { timeout: 3000 })
      await sleep(300)
      const pv = await editCalls(page, 'imageedit_preview')
      const bc = pv.filter((a) => a.beforeCrop)
      assert(bc.length > 0 && bc.at(-1).settings.rotate === 90 && bc.at(-1).settings.deskew?.angle === -3.2 && !bc.at(-1).settings.crop, `框选时的预览停在裁剪之前：${JSON.stringify(bc.at(-1))}`)
      await page.screenshot({ path: `${OUT}/m12-edit-crop.png` })
      await clickIn(page, 'edit-crop-toggle')
      await waitEdit(page, p1.file_id, { version: 1 })
      const last = (await editCalls(page, 'imageedit_preview')).at(-1)
      const crop = last.settings.crop
      // 旋转 90 度后全尺寸是 2339×1654：框的坐标按 full_width/full_height 换算成全尺寸像素。
      assert(crop && crop.mode === 'cut' && crop.x > 150 && crop.x < 220 && crop.w > 1850 && crop.w < 1960 && crop.y > 130 && crop.h > 1200 && crop.y + crop.h <= 1654, `裁剪框（全尺寸像素）：${JSON.stringify(crop)}`)
      d = await editData(page)
      assert(d.dirty === 'true' && d.saveDisabled === false, '改了参数可以保存')
      assert(d.afterVersion === '新版本 v2（修图）：右转 90°、纠斜 −3.2°、裁剪', `保存后：${d.afterVersion}`)
      assert(d.afterFormat.includes(`${crop.w}×${crop.h}`), `尺寸：${d.afterFormat}`)
      console.log(`  ✓ 右转、纠斜 −3.2°、框选裁剪：框选时预览停在裁剪之前，框换算成全尺寸 ${crop.w}×${crop.h}+${crop.x}+${crop.y}`)

      // 按住空格看原图。
      await page.keyboard.down('Space')
      await page.waitForSelector('[data-testid=image-edit][data-showing=original][data-preview=ready]', { timeout: 5000 })
      await sleep(200)
      await page.screenshot({ path: `${OUT}/m12-edit-hold-original.png` })
      await page.keyboard.up('Space')
      await page.waitForSelector('[data-testid=image-edit][data-showing=adjust]', { timeout: 3000 })
      await page.screenshot({ path: `${OUT}/m12-edit-adjust.png` })
      console.log('  ✓ 按住空格看原图，松开回到调整后的效果')

      // Ctrl+S 保存：进度 → 成功，留在这一页。
      await page.keyboard.down('Control')
      await page.keyboard.press('KeyS')
      await page.keyboard.up('Control')
      await page.waitForSelector('[data-testid=image-edit][data-save=saving] [data-testid=edit-progress]', { timeout: 5000 })
      await page.waitForFunction(() => /正在上传 \d+%/.test(document.querySelector('[data-testid=image-edit]')?.textContent ?? ''), { timeout: 5000 })
      await page.screenshot({ path: `${OUT}/m12-edit-saving.png` })
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p1.file_id, { version: 2 })
      d = await editData(page)
      assert(d.message === '已保存为新版本 v2', `保存成功：${d.message}`)
      assert(d.subtitle === '当前 v2 修图 · 待分配' && d.saveDisabled === true && !d.dirty, `保存后：${d.subtitle} ${d.saveDisabled}`)
      assert(d.afterVersion === '新版本 v3（修图）：右转 90°、纠斜 −3.2°、裁剪', `再保存是 v3：${d.afterVersion}`)
      const snaps = await snapshotsOf(ctx, p1.file_id)
      const v2 = snaps.at(-1)
      assert(v2.version_no === 2 && v2.snapshot_type === 'edit' && v2.base_snapshot_id === p1.snapshot_id && v2.parent_snapshot_id === p1.snapshot_id, `v2：${JSON.stringify({ ...v2, cover_url: undefined, original_url: undefined })}`)
      const st = v2.edit_ops?.settings
      assert(st?.rotate === 90 && st.deskew?.angle === -3.2 && st.crop?.w === crop.w && st.crop?.mode === 'cut', `edit_ops：${JSON.stringify(v2.edit_ops)}`)
      assert(v2.dpi === 200 && v2.width_px === crop.w && v2.height_px === crop.h, `v2 规格：${v2.width_px}×${v2.height_px} ${v2.dpi} dpi`)
      await page.screenshot({ path: `${OUT}/m12-edit-saved.png` })
      console.log(`  ✓ Ctrl+S 保存：进度、"已保存为新版本 v2"，留在这一页；接口：v2 edit，base、parent 是 v1，edit_ops 一致，${v2.width_px}×${v2.height_px} 200 dpi`)

      // 下一页、上一页：回到 P_01 显示上次的参数，从原图（v1）算。
      await clickIn(page, 'edit-next')
      await waitEdit(page, p2.file_id, { version: 1 })
      assert((await editData(page)).title === '第 2 页 · P_02.png', '下一页是 P_02')
      await clickIn(page, 'edit-prev')
      await waitEdit(page, p1.file_id, { version: 2 })
      d = await editData(page)
      assert(d.deskew === '−3.2°' && d.saveDisabled === true && d.afterVersion === '新版本 v3（修图）：右转 90°、纠斜 −3.2°、裁剪', `再打开显示上次的参数：${d.deskew} ${d.afterVersion}`)
      const again = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(again.snapshotId === p1.snapshot_id && again.settings.rotate === 90, `再打开从原图（v1）按上次的参数算：${JSON.stringify(again)}`)
      console.log('  ✓ 下一页、上一页回来：显示上次的参数，从原图（v1）算，参数没变不能保存')

      // 改了参数再翻页：先确认放弃。
      await setDeskew(page, -2)
      await page.waitForSelector('[data-testid=image-edit][data-dirty=true]', { timeout: 3000 })
      await clickIn(page, 'edit-next')
      const t = await alertText(page)
      assert(t.includes('放弃没保存的修改'), `确认放弃：${t}`)
      await page.screenshot({ path: `${OUT}/m12-edit-discard.png` })
      await confirmAlert(page, '放弃修改')
      await waitEdit(page, p2.file_id, { version: 1 })
      console.log('  ✓ 有没保存的修改时翻页先确认放弃')
      await closeEdit(page)

      // 封面网格和详情标"已修图"。
      await page.waitForSelector(`[data-testid=file-cell][data-file-id="${p1.file_id}"] [data-testid=file-edited]`, { timeout: 10000 })
      await page.click(`[data-testid=file-cell][data-file-id="${p1.file_id}"]`)
      await page.waitForSelector('[data-testid=detail-edited]', { timeout: 10000 })
      console.log('  ✓ 封面网格和详情标"已修图"')

      // 看原图对话框工具栏的"修图"。
      await rightClickFile(page, p2.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-view-original]')
      await page.waitForSelector('[data-testid=original-viewer] [data-testid=viewer-edit]', { timeout: 10000 })
      await sleep(500)
      await page.click('[data-testid=original-viewer] [data-testid=viewer-edit]')
      await waitEdit(page, p2.file_id, { version: 1 })
      await clickIn(page, 'edit-rotate-180')
      await waitEdit(page, p2.file_id, { version: 1 })
      await page.screenshot({ path: `${OUT}/m12-edit-from-viewer.png` })
      await clickIn(page, 'edit-close')
      await confirmAlert(page, '放弃修改')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      await page.keyboard.press('Escape')
      await page.waitForFunction(() => !document.querySelector('[data-testid=original-viewer]'), { timeout: 5000 })
      console.log('  ✓ 看原图对话框工具栏的"修图"打开同一个修图窗口')
      await page.click(`[data-testid=file-cell][data-file-id="${p1.file_id}"]`)
      await sleep(600)
    },
  },
  {
    name: 'm12-edit-conflict',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p3 = ctx.P(3)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p3.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p3.file_id, { version: 1 })
      await clickIn(page, 'edit-rotate-left')
      await waitEdit(page, p3.file_id, { version: 1 })
      // 壳报 too_large。
      await page.evaluate(() => (window.__mockEdit.fail = 'too_large'))
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=failed]', { timeout: 5000 })
      let d = await editData(page)
      assert(d.message === '这张图太大，不能在本机修', `too_large：${d.message}`)
      await page.screenshot({ path: `${OUT}/m12-edit-too-large.png` })
      console.log('  ✓ 壳报 too_large："这张图太大，不能在本机修"')
      // 页面之外出了新版本（别的客户端修过）。
      await editPage(ctx.scanner, p3.file_id, 1, { deskew: { angle: 0.8 } }, pageBytes(ctx.seed, 103))
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=failed] [data-testid=edit-reopen]', { timeout: 15000 })
      d = await editData(page)
      assert(d.message === '这一页已经有新版本（v2），请重新打开再修 重新打开', `conflict：${d.message}`)
      assert(d.saveDisabled === true, '冲突后不能再存，要重新打开')
      const snaps = await snapshotsOf(ctx, p3.file_id)
      assert(snaps.length === 2, `冲突时什么都没存：${snaps.length} 个版本`)
      await page.screenshot({ path: `${OUT}/m12-edit-conflict-409.png` })
      await clickIn(page, 'edit-reopen')
      await waitEdit(page, p3.file_id, { version: 2 })
      d = await editData(page)
      assert(d.deskew === '0.8°' && d.save === 'idle' && d.subtitle === '当前 v2 修图 · 待分配', `重新打开换成 v2：${d.deskew} ${d.subtitle}`)
      console.log('  ✓ 打开后页面之外出了新版本：409"这一页已经有新版本（v2），请重新打开再修"，没存；重新打开换成 v2 的参数')
      await clickIn(page, 'edit-rotate-left')
      await waitEdit(page, p3.file_id, { version: 2 })
    },
  },
  {
    name: 'm12-edit-versions',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p11 = ctx.P(11)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p11.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p11.file_id, { version: 2 })
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      await page.waitForSelector('[data-testid=edit-version][data-version="1"]', { timeout: 5000 })
      const rows = await page.$$eval('[data-testid=edit-version]', (els) => els.map((e) => ({ v: e.dataset.version, cur: !!e.dataset.current, text: e.textContent.replace(/\s+/g, ' ').trim(), restore: !!e.querySelector('[data-testid=version-restore]') })))
      assert(rows.length === 2 && rows[0].v === '2' && rows[0].cur && !rows[0].restore, `v2 在上、是当前版本、没有恢复：${JSON.stringify(rows)}`)
      assert(rows[0].text.includes('修图：右转 90°、纠斜 −3.2°、裁剪') && rows[0].text.includes('演示扫描员') && rows[0].text.includes('当前版本'), `v2：${rows[0].text}`)
      assert(rows[1].v === '1' && rows[1].text.includes('原始上传') && rows[1].restore, `v1：${rows[1].text}`)
      // 点 v1：预览里看它。
      await page.click('[data-testid=edit-version][data-version="1"]')
      await page.waitForSelector('[data-testid=image-edit][data-showing=version][data-preview=ready]', { timeout: 5000 })
      await sleep(200)
      const vcall = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(vcall.snapshotId === p11.snapshot_id && Object.keys(vcall.settings).length === 0, `看 v1：${JSON.stringify(vcall)}`)
      await page.screenshot({ path: `${OUT}/m12-edit-versions-view.png` })
      console.log('  ✓ 版本页签：从新到旧，v2 修图（参数摘要、谁、当前版本），点 v1 在预览里看它')

      // 恢复 v1 → v3。
      await page.click('[data-testid=edit-version][data-version="1"] [data-testid=version-restore]')
      const t = await alertText(page)
      assert(t.includes('把 v1 恢复为当前？') && t.includes('新版本 v3') && !t.includes('重新审核'), `恢复的确认框：${t}`)
      await page.screenshot({ path: `${OUT}/m12-edit-restore-confirm.png` })
      await confirmAlert(page, '恢复为当前')
      await waitEdit(page, p11.file_id, { version: 3 })
      let d = await editData(page)
      assert(d.subtitle === '当前 v3 恢复 · 待分配', `恢复后：${d.subtitle}`)
      let snaps = await snapshotsOf(ctx, p11.file_id)
      let v3 = snaps.at(-1)
      assert(v3.snapshot_type === 'restore' && v3.base_snapshot_id === p11.snapshot_id && v3.edit_ops?.source_version_no === 1, `v3：${JSON.stringify(v3.edit_ops)} base ${v3.base_snapshot_id}`)
      const top = await page.$eval('[data-testid=edit-version]', (e) => e.textContent.replace(/\s+/g, ' ').trim())
      assert(top.includes('v3') && top.includes('恢复：恢复为 v1'), `版本列表的第一行：${top}`)
      console.log('  ✓ 恢复 v1：出 v3 restore（base 是 v1，edit_ops.source_version_no = 1），列表最上面是"恢复为 v1"')

      // 再恢复 v2 → v4：调整页签显示 v2 的参数。
      await page.click('[data-testid=edit-version][data-version="2"] [data-testid=version-restore]')
      await confirmAlert(page, '恢复为当前')
      await waitEdit(page, p11.file_id, { version: 4 })
      snaps = await snapshotsOf(ctx, p11.file_id)
      const v4 = snaps.at(-1)
      assert(v4.edit_ops?.source_version_no === 2 && v4.edit_ops?.settings?.rotate === 90, `v4：${JSON.stringify(v4.edit_ops)}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=adjust]')
      d = await editData(page)
      assert(d.deskew === '−3.2°' && d.afterVersion === '新版本 v5（修图）：右转 90°、纠斜 −3.2°、裁剪' && d.saveDisabled === true, `恢复 v2 后显示 v2 的参数：${d.deskew} ${d.afterVersion}`)
      console.log('  ✓ 再恢复 v2：v4 带 v2 的参数，调整页签显示右转、纠斜 −3.2°、裁剪')
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      await sleep(300)
      await closeEdit(page)

      // 锁定的件里的页（seed 的 Z001-WS·2025-Y-BGS-0001）。
      const root = await ctx.admin('GET', `/api/folders/${ctx.project.root_folder_id}/children`)
      const year = root.folders.find((f) => f.folder_name === '2025 文书档案')
      const box = (await ctx.admin('GET', `/api/folders/${year.id}/children`)).folders.find((f) => f.folder_name === '盒 WS-2025-001')
      const subs = (await ctx.admin('GET', `/api/folders/${box.id}/children`)).folders
      const locked = subs.find((f) => f.archive?.locked)
      assert(locked, 'seed 的盒 001 里应该有一个锁定的件')
      const lf = (await ctx.admin('GET', `/api/folders/${locked.id}/children`)).files[0]
      await openFolder(page, locked.id)
      await rightClickFile(page, lf.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, lf.file_id)
      await clickIn(page, 'edit-rotate-right')
      await waitEdit(page, lf.file_id)
      d = await editData(page)
      assert(d.afterLock === `在已锁定的件「${locked.archive.archive_no}」里：件上会标"锁定后有新版本"`, `锁定的件：${d.afterLock}`)
      await page.screenshot({ path: `${OUT}/m12-edit-locked.png` })
      await clickIn(page, 'edit-close')
      await confirmAlert(page, '放弃修改')
      console.log(`  ✓ 锁定的件「${locked.archive.archive_no}」里的页：保存后写"件上会标'锁定后有新版本'"（没保存）`)
      // 回到临时文件夹，停在 v4 的版本列表上截图。
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p11.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p11.file_id, { version: 4 })
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      await sleep(400)
    },
  },
  {
    name: 'm12-edit-review',
    path: '/review',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'rev')
    },
    async prepare(page) {
      const ctx = await context()
      const [p5, p6, p7, p8] = [ctx.P(5), ctx.P(6), ctx.P(7), ctx.P(8)]
      const origin = new URL(page.url()).origin
      await page.goto(`${origin}/review?folder=${ctx.folder.id}`, { waitUntil: IDLE })
      await page.waitForSelector('[data-testid=review-page][data-list=ready]', { timeout: 15000 })
      await clickRow(page, p5.file_id)
      await page.waitForSelector(`[data-testid=review-page][data-current="${p5.file_id}"][data-seen=original]`, { timeout: 20000 })
      await page.waitForSelector('[data-testid=review-edit]', { timeout: 5000 })
      await page.keyboard.press('e')
      await waitEdit(page, p5.file_id, { version: 1 })
      let d = await editData(page)
      assert(d.afterReview === '审核状态：待审，不变（正在审的人会看到新版本）', `审核台里打开：${d.afterReview}`)
      assert((await page.$$('[data-testid=image-edit] [data-testid=edit-next]:not([disabled])')).length === 0, '审核台只修这一页，没有下一页')
      await clickIn(page, 'edit-rotate-180')
      await setDeskew(page, 1.2)
      await waitEdit(page, p5.file_id, { version: 1 })
      await page.screenshot({ path: `${OUT}/m12-edit-review-open.png` })
      await clickIn(page, 'edit-save')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 15000 })
      // 审核台换成 v2：看到了才能按 A。
      await page.waitForFunction(
        (fid) => {
          const el = document.querySelector('[data-testid=review-page]')
          return el?.dataset.current === fid && el.dataset.seen === 'original' && [...document.querySelectorAll('[data-testid=snapshot-item]')].some((s) => s.dataset.version === '2' && s.dataset.current === 'true')
        },
        { timeout: 20000 },
        p5.file_id,
      )
      await page.screenshot({ path: `${OUT}/m12-edit-review-saved.png` })
      await page.keyboard.press('a')
      await sleep(1500)
      const reviews = await ctx.rev('GET', `/api/files/${p5.file_id}/reviews`)
      const done = reviews.reviews.filter((r) => r.status === 'done').at(-1)
      assert(done?.result === 'approved' && done.version_no === 2, `按 A 审的是 v2：${JSON.stringify(done)}`)
      console.log('  ✓ /review 按 E 修图、保存后关窗，审核台换成 v2，按 A 审的是 v2')

      // 已通过后被修过的页："审的是 v1，当前 v2"。
      await page.click('[data-testid=review-tab][data-state=all]')
      await page.waitForSelector(`[data-testid=review-row][data-file-id="${p6.file_id}"]`, { timeout: 10000 })
      await clickRow(page, p6.file_id)
      await page.waitForSelector('[data-testid=review-reviewed-version]', { timeout: 10000 })
      const note = await page.$eval('[data-testid=review-reviewed-version]', (el) => el.textContent.trim())
      assert(note === '审的是 v1，当前 v2', `审核信息：${note}`)
      await sleep(500)
      await page.screenshot({ path: `${OUT}/m12-review-reviewed-version.png` })
      console.log('  ✓ 已通过后被修过的页：审核信息写"审的是 v1，当前 v2"')

      // 批量通过 P_07、P_08，确认前 P_08 被修过：409 conflict。
      await page.click('[data-testid=review-tab][data-state=open]')
      await page.waitForSelector(`[data-testid=review-row][data-file-id="${p7.file_id}"]`, { timeout: 10000 })
      await clickRow(page, p7.file_id)
      await sleep(300)
      await clickRow(page, p8.file_id, ['Meta'])
      await page.waitForSelector('[data-testid=batch-bar][data-eligible="2"]', { timeout: 5000 })
      await sleep(800)
      await page.click('[data-testid=batch-approve]')
      await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
      await editPage(ctx.scanner, p8.file_id, 1, { rotate: 270 }, pageBytes(ctx.seed, 108))
      await confirmAlert(page, '通过 2 个')
      await page.waitForFunction(() => [...document.querySelectorAll('[data-sonner-toast]')].some((t) => t.textContent.includes('有 1 页刚有了新版本，请看过再通过')), { timeout: 10000 })
      await sleep(300)
      await page.screenshot({ path: `${OUT}/m12-review-batch-conflict.png` })
      const r7 = await ctx.rev('GET', `/api/files/${p7.file_id}/reviews`)
      assert(!r7.reviews.some((r) => r.status === 'done'), '409 时整批没有通过')
      console.log('  ✓ 批量通过时一页刚被修过：409"有 1 页刚有了新版本，请看过再通过"，整批没通过')
      // 刷新后再批量通过：审的是 P_08 的 v2。
      await page.waitForSelector(`[data-testid=review-row][data-file-id="${p8.file_id}"]`, { timeout: 10000 })
      await sleep(1500)
      await clickRow(page, p7.file_id)
      await sleep(300)
      await clickRow(page, p8.file_id, ['Meta'])
      await page.waitForSelector('[data-testid=batch-bar][data-eligible="2"]', { timeout: 5000 })
      await page.click('[data-testid=batch-approve]')
      await confirmAlert(page, '通过 2 个')
      await sleep(1500)
      const r8 = await ctx.rev('GET', `/api/files/${p8.file_id}/reviews`)
      const d8 = r8.reviews.filter((r) => r.status === 'done').at(-1)
      assert(d8?.result === 'approved' && d8.version_no === 2, `再批量通过审的是 P_08 的 v2：${JSON.stringify(d8)}`)
      console.log('  ✓ 刷新后再批量通过：P_08 审的是 v2')
      await page.click('[data-testid=review-tab][data-state=all]')
      await clickRow(page, p5.file_id)
      await sleep(1500)
    },
  },
  {
    name: 'm12-edit-scan',
    path: '/scan',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      // /scan 的上传队列、热文件夹用模拟的空状态。
      await shellInit(page, 'scanner', {
        fn: () => {
          window.__shell.commands.pick_and_rescan = async (args) => {
            // 像壳一样把选好的文件发到重扫接口（这里发一张新图，server 会因为这一页已经不是已驳回 409）。
            const c = document.createElement('canvas')
            c.width = 64
            c.height = 90
            const g = c.getContext('2d')
            g.fillStyle = '#fff'
            g.fillRect(0, 0, 64, 90)
            g.fillStyle = '#333'
            g.fillText(String(Date.now()), 4, 40)
            const png = await new Promise((r) => c.toBlob(r, 'image/png'))
            const form = new FormData()
            form.append('file_name', 'P_09 重扫.png')
            form.append('file', png, 'file')
            const res = await fetch(`/api/files/${args.fileId}/rescan`, { method: 'POST', body: form })
            const body = await res.json()
            const ok = res.status === 201
            return {
              cancelled: false,
              local_name: 'P_09 重扫.png',
              size: png.size,
              sha256: null,
              cover: { status: 'not_generated', reason: null, ms: null },
              attempts: 1,
              result: ok ? body : null,
              error: ok ? null : { status: res.status, code: body.code, message: body.message, details: body.details ?? null },
              elapsed_ms: 20,
            }
          }
        },
      })
    },
    async prepare(page) {
      const ctx = await context()
      const [p4, p9, p10] = [ctx.P(4), ctx.P(9), ctx.P(10)]
      await page.waitForSelector('[data-testid=rescan-list][data-state=ready]', { timeout: 15000 })
      const item = `[data-testid=rescan-item][data-file-id="${p4.file_id}"]`
      await page.waitForSelector(`${item} [data-testid=rescan-item-edit]`, { timeout: 10000 })
      const btns = await page.$eval(item, (el) => [...el.querySelectorAll('button')].map((b) => b.textContent.trim()))
      assert(btns.join('|').includes('修图|上传重扫件'), `"修图"和"上传重扫件"并排：${btns.join('|')}`)
      await sleep(800)
      await page.screenshot({ path: `${OUT}/m12-edit-scan-list.png` })
      await page.click(`${item} [data-testid=rescan-item-edit]`)
      await waitEdit(page, p4.file_id, { version: 1 })
      await clickIn(page, 'edit-rotate-180')
      await waitEdit(page, p4.file_id, { version: 1 })
      let d = await editData(page)
      assert(d.afterReview === `审核状态：保存后会回到 ${ctx.revName} 那里重新审核（第 2 轮）`, `已驳回：${d.afterReview}`)
      await page.screenshot({ path: `${OUT}/m12-edit-scan-dialog.png` })
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p4.file_id, { version: 2 })
      d = await editData(page)
      assert(d.subtitle === '当前 v2 修图 · 待审', `保存后留在这一页、回去再审：${d.subtitle}`)
      await page.waitForFunction((fid) => !document.querySelector(`[data-testid=rescan-item][data-file-id="${fid}"]`), { timeout: 10000 }, p4.file_id)
      const reviews = await ctx.rev('GET', `/api/files/${p4.file_id}/reviews`)
      const open = reviews.reviews.find((r) => r.status === 'open')
      assert(reviews.review_status === 'pending' && reviews.review_round === 2 && open?.reviewer_id === ctx.revId, `回到审核人那里（第 2 轮）：${reviews.review_status} ${reviews.review_round}`)
      console.log(`  ✓ /scan 待重扫的"修图"：保存后"会回到 ${ctx.revName} 那里重新审核（第 2 轮）"，留在这一页，列表里这一页离开`)

      // 已驳回、有两版的页（P_10）：恢复 v1 先提示回去再审。
      await page.waitForSelector(`[data-testid=rescan-item][data-file-id="${p10.file_id}"]`, { timeout: 5000 })
      await closeEdit(page)
      await page.click(`[data-testid=rescan-item][data-file-id="${p10.file_id}"] [data-testid=rescan-item-edit]`)
      await waitEdit(page, p10.file_id, { version: 2 })
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      const rv = await page.$eval('[data-testid=edit-version][data-version="2"] [data-testid=edit-version-review]', (el) => el.textContent.trim())
      assert(rv.startsWith('驳回：倾斜'), `v2 审过的结果：${rv}`)
      await page.click('[data-testid=edit-version][data-version="1"] [data-testid=version-restore]')
      const t = await alertText(page)
      assert(t.includes(`这一页已驳回：恢复后会回去重新审核（第 2 轮），回到 ${ctx.revName} 那里。`), `恢复已驳回的页：${t}`)
      await page.screenshot({ path: `${OUT}/m12-edit-restore-rejected.png` })
      await confirmAlert(page, '恢复为当前')
      await waitEdit(page, p10.file_id, { version: 3 })
      const r10 = await ctx.rev('GET', `/api/files/${p10.file_id}/reviews`)
      assert(r10.review_status === 'pending' && r10.review_round === 2, `恢复后回去再审：${r10.review_status} ${r10.review_round}`)
      console.log('  ✓ 已驳回的页恢复旧版本：先提示回去重新审核（第 2 轮），恢复后待审')
      await closeEdit(page)

      // 重扫件对话框开着时这一页被修图：选重扫件后提示"刚被修图后回去审核了"。
      await page.click(`[data-testid=rescan-item][data-file-id="${p9.file_id}"] [data-testid=rescan-item-upload]`)
      await page.waitForSelector(`[data-testid=rescan-dialog][data-file-id="${p9.file_id}"]`, { timeout: 5000 })
      await editPage(ctx.scanner, p9.file_id, 1, { rotate: 90 }, pageBytes(ctx.seed, 109))
      await sleep(500)
      await page.click('[data-testid=rescan-dialog] [data-testid=rescan-pick]')
      await page.waitForSelector('[data-testid=rescan-result][data-result=invalid_state]', { timeout: 10000 })
      const title = await page.$eval('[data-testid=rescan-result-title]', (el) => el.textContent.trim())
      assert(title === '这一页刚被修图后回去审核了，不用再传', `重扫 409 invalid_state（edit）：${title}`)
      await page.screenshot({ path: `${OUT}/m12-rescan-after-edit.png` })
      console.log('  ✓ 重扫 409 invalid_state 的当前版本是 edit："这一页刚被修图后回去审核了，不用再传"')
      await page.keyboard.press('Escape')
      await sleep(800)
    },
  },
  {
    name: 'm12-edit-cleanup',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p12 = ctx.P(12)
      const inEdit = (sel) => page.click(`[data-testid=image-edit] ${sel}`)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p12.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p12.file_id, { version: 1 })
      let c = await cleanData(page)
      assert(!c.unsupported && Object.keys(c.ops).join() === 'despeckle,whiten,binarize' && Object.values(c.ops).every((o) => !o.on && !o.disabled), `清理三项默认关：${JSON.stringify(c)}`)
      assert(!c.warn && !c.old, '没开二值化时没有提示')

      // 去噪点 大（点档就打开）、背景白化（开关，默认中）。
      await inEdit('[data-testid=edit-clean-level][data-op=despeckle][data-level=large]')
      await inEdit('[data-testid=edit-clean-op][data-op=whiten]')
      await waitEdit(page, p12.file_id, { version: 1 })
      let last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(last.settings.despeckle === 'large' && last.settings.whiten === 'medium' && !('binarize' in last.settings), `预览的参数：${JSON.stringify(last.settings)}`)
      c = await cleanData(page)
      assert(c.ops.despeckle.on && c.ops.whiten.on && !c.ops.binarize.on && c.levels.despeckle === 'large' && c.levels.whiten === 'medium', `开关和档：${JSON.stringify(c)}`)
      let d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：去噪点 大、背景白化 中' && d.dirty === 'true', `保存后：${d.afterVersion}`)
      assert(d.afterFormat.startsWith('格式：PNG（和原图一样，无损） · DPI 保持 200'), `格式：${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m12-edit-cleanup-on.png` })
      console.log('  ✓ 清理一组：点"大"打开去噪点、开关打开背景白化（默认中），预览带上 despeckle、whiten，摘要"去噪点 大、背景白化 中"')

      // 二值化：自动，写预览算出来的阈值。
      await inEdit('[data-testid=edit-clean-op][data-op=binarize]')
      await waitEdit(page, p12.file_id, { version: 1 })
      await page.waitForSelector('[data-testid=edit-binarize-auto]', { timeout: 3000 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(last.settings.binarize?.threshold === 0, `自动阈值的参数：${JSON.stringify(last.settings)}`)
      c = await cleanData(page)
      const m = /^自动（阈值 (\d+)）$/.exec(c.auto ?? '')
      assert(m && c.mode === 'auto' && c.warn === '转成纯黑白，红章会变黑，慎用', `自动阈值：${c.auto} ${c.mode} ${c.warn}`)
      const autoT = Number(m[1])
      d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：去噪点 大、背景白化 中、二值化（自动阈值）', `保存后：${d.afterVersion}`)
      assert(d.afterFormat.startsWith('格式：PNG（1 位黑白，无损） · DPI 保持 200'), `开了二值化是黑白 PNG：${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m12-edit-binarize-auto.png` })
      console.log(`  ✓ 二值化自动：写"自动（阈值 ${autoT}）"、提示"转成纯黑白，红章会变黑，慎用"，保存后"PNG（1 位黑白，无损）"`)

      // 手动：从自动算出来的阈值开始，拖到 160，停下后刷新预览。
      await inEdit('[data-testid=edit-binarize-mode][data-mode=manual]')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-binarize-threshold]', { timeout: 3000 })
      c = await cleanData(page)
      assert(c.mode === 'manual' && c.threshold === String(autoT) && c.value === String(autoT), `手动从自动的阈值开始：${c.threshold} ${c.value}`)
      const before = (await editCalls(page, 'imageedit_preview')).length
      await setRange(page, 'edit-binarize-threshold', 160)
      await waitEdit(page, p12.file_id, { version: 1 })
      const after = await editCalls(page, 'imageedit_preview')
      assert(after.at(-1).settings.binarize?.threshold === 160 && after.length - before <= 2, `拖动停下后刷新（${after.length - before} 次）：${JSON.stringify(after.at(-1).settings)}`)
      c = await cleanData(page)
      d = await editData(page)
      assert(c.value === '160' && d.afterVersion === '新版本 v2（修图）：去噪点 大、背景白化 中、二值化（阈值 160）', `手动阈值：${c.value} ${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m12-edit-binarize-manual.png` })
      console.log(`  ✓ 二值化手动：滑块从 ${autoT} 开始，拖到 160 停下后刷新预览，摘要"二值化（阈值 160）"`)

      // 保存：edit_ops 带这三项；留在这一页，显示上次的参数。
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p12.file_id, { version: 2 })
      const v2 = (await snapshotsOf(ctx, p12.file_id)).at(-1)
      const st = v2.edit_ops?.settings
      assert(v2.snapshot_type === 'edit' && st?.despeckle === 'large' && st.whiten === 'medium' && st.binarize?.threshold === 160, `v2 的 edit_ops：${JSON.stringify(v2.edit_ops)}`)
      c = await cleanData(page)
      d = await editData(page)
      assert(c.ops.despeckle.on && c.levels.despeckle === 'large' && c.levels.whiten === 'medium' && c.mode === 'manual' && c.value === '160', `再显示上次的参数：${JSON.stringify(c)}`)
      assert(d.saveDisabled === true && d.afterVersion === '新版本 v3（修图）：去噪点 大、背景白化 中、二值化（阈值 160）', `保存后：${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m12-edit-cleanup-saved.png` })
      console.log('  ✓ 保存：v2 的 edit_ops 带 despeckle large、whiten medium、binarize {threshold: 160}，留在这一页显示上次的参数')
      // 停在自动阈值上截图。
      await inEdit('[data-testid=edit-binarize-mode][data-mode=auto]')
      await waitEdit(page, p12.file_id, { version: 2 })
    },
  },
  {
    name: 'm12-edit-cleanup-old',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner', { fn: () => (window.__mockEdit.oldClient = true) })
    },
    async prepare(page) {
      const ctx = await context()
      const p13 = ctx.P(13)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p13.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p13.file_id, { version: 1 })
      await page.click('[data-testid=image-edit] [data-testid=edit-clean-op][data-op=despeckle]')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-clean][data-unsupported=true]', { timeout: 5000 })
      await waitEdit(page, p13.file_id, { version: 1 })
      const c = await cleanData(page)
      assert(c.old === '这个版本的客户端还没有去噪点、背景白化、二值化，请升级客户端', `旧客户端：${c.old}`)
      assert(Object.values(c.ops).every((o) => !o.on && o.disabled), `三项关掉、禁用：${JSON.stringify(c.ops)}`)
      const d = await editData(page)
      assert(!d.dirty && d.afterVersion === '新版本 v2（修图）：没有调整' && d.preview === 'ready', `退回原来的参数：${d.afterVersion} ${d.preview}`)
      console.log('  ✓ 旧客户端（三项报 not_supported_yet）：打开去噪点后退回、三项禁用，提示"请升级客户端"')
      // 新客户端修过三项的页（P_12，m12-edit-cleanup 保存的；只跑这一张时没有，跳过）。
      const v = (await snapshotsOf(ctx, ctx.P(12).file_id)).at(-1)
      if (v.edit_ops?.settings?.despeckle) {
        await clickIn(page, 'edit-prev')
        await waitEdit(page, ctx.P(12).file_id, { preview: 'error' })
        const t = await page.$eval('[data-testid=image-edit] [data-testid=edit-preview-state]', (el) => el.textContent.trim())
        assert(t === '这一页用了这个版本的客户端还没有的处理项（去噪点、背景白化、二值化），请升级客户端', `修过三项的页：${t}`)
        await page.screenshot({ path: `${OUT}/m12-edit-cleanup-old-page.png` })
        console.log('  ✓ 新客户端修过三项的页：预览提示"请升级客户端"')
        await clickIn(page, 'edit-next')
        await waitEdit(page, p13.file_id, { version: 1 })
      }
    },
  },
]

// 临时文件夹在这次跑的最后一张（含 --only 选的）之后删掉：前面失败了也删。
const ONLY = (() => {
  const i = process.argv.indexOf('--only')
  return i > 0 ? new Set(process.argv[i + 1].split(',')) : null
})()
const lastShot = shots.filter((s) => !ONLY || ONLY.has(s.name)).at(-1)
if (lastShot) lastShot.after = dropTemp

export default {
  out: OUT,
  accounts: {},
  waitUntil: IDLE,
  shots,
}
