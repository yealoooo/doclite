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
// <时间>」临时文件夹、用接口传 16 页、做好各页的审核状态，跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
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
// - M13：擦除框在纠斜之后、裁剪之前涂成浅色（wails-mock.mjs 的 window.__mockErase；beforeCrop 时不擦），亮度对比度、灰度用
//   __mockCleanup 里 canvas 的 filter，彩色原图开了灰度时 color_mode 是 gray；擦除框超过 30 个、出了图报 invalid_settings。
//   自动检测 imageedit_detect 用 wails-mock.mjs 的 installImageBatchMock（方向、装订孔运行中按页配置：
//   `window.__mockBatch.cfg.orients = {file_id: 180 | null}`、`cfg.holes = {file_id: [框…]}`，默认方向 0、左边两个孔）。
// - M14：弯曲矫正用 wails-mock.mjs 的 window.__mockDewarp（竖条上下挪）、detect 的 dewarp（默认 17 × 9 的网格，按方向、纠斜略有
//   不同；`cfg.dewarps = {file_id: null}` 测不出；`cfg.detectMs` 拉长检测的时间），书脊阴影提亮左边一条，锐化不模拟；开了二值化
//   （或原图是 1 位黑白）时预览的 format 是 tiff。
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
//   变黑、保存后"TIFF（G4 压缩，黑白 1 位）"（M14 起；m12-edit-binarize-auto）→ 手动从自动的阈值开始，拖到 160（m12-edit-binarize-manual）→ 保存，
//   edit_ops 带这三项，再显示上次的参数（m12-edit-cleanup-saved）。
// - m12-edit-cleanup-old：M12-4 的客户端（三项报 not_supported_yet）：打开去噪点后退回、三项禁用、提示升级客户端；
//   新客户端修过三项的页在旧客户端里预览报"请升级客户端"（m12-edit-cleanup-old-page）。
// - m13-edit-orient（M13）：旋转一行的"自动"：测出 180° →"已自动转正（转了 180°）"（m13-edit-orient）→ 再点"方向是正的"
//   （m13-edit-orient-ok）→ 拖一个擦除框后测出 90°："左转了 90°"，擦除框跟着转 → 测不出"测不出方向…"（m13-edit-orient-none）。
// - m13-edit-erase（M13）：擦除一直写明只擦污渍；"框选"进入擦除模式（预览停在擦除、裁剪之前），拖出 3 个框、删一个、拖动、拖角
//   调整（m13-edit-erase-drag）→ 退出后预览带 2 个框（m13-edit-erased）→"找装订孔"框出 2 个（auto）、再找不重复（m13-edit-holes）
//   → 框满 30 个的提示、再拖提示满了 → 清除 → 没找到装订孔 → 和框选裁剪互斥 → 保存：edit_ops 带擦除框，版本页签写"擦除 4 处
//   （装订孔 2 处）"，停在框选擦除上（m13-edit-erase）。
// - m13-edit-color（M13）：颜色一组：亮度 +20、对比度 −15（拖动停下后刷新），灰度打开：保存后写"灰度"（m13-edit-color-gray）→ 灰度和
//   二值化都开时提示以二值化为准（m13-edit-gray-binarize）→ 亮度归零、保存：edit_ops 带 adjust、grayscale；下一页（灰度原图）
//   灰度禁用"原图不是彩色的"（m13-edit-gray-disabled）→ 回到保存过的这一页（m13-edit-color）。
// - m14-edit-dewarp（M14）：弯曲矫正的"自动"拿到 17 × 9 的网格，写"已拉直（自动）"、摘要"弯曲矫正"（m14-edit-dewarp-auto）→ 右转：
//   等重测时显示"正在重测…"、不能保存，重测完换上新网格，预览没有按旧网格取（m14-edit-dewarp-redetect）→ 用鼠标拖纠斜滑块、中途
//   停下（重测开始）：面板不锁（滑块、旋转能用，焦点还在滑块上），接着拖滑块跟着走，重测时点 +0.1° 照样生效，测的时候参数又变了的
//   结果不要、按最后的角度再测（m14-edit-dewarp-drag）→ 拖纠斜停下后只重测一次 → 测不出时转方向："转了方向，弯曲矫正测不出，
//   已关掉"（m14-edit-dewarp-off）→"自动"测不出"没找到弯曲的文字行，不用矫正"（m14-edit-dewarp-none）→ 再自动、保存：edit_ops
//   带网格，再打开写"已拉直（自动）"→ 转了方向马上关窗（放弃修改）：关窗后不再有桥调用（不重测、不取预览）。
// - m14-edit-more（M14）：书脊阴影、锐化（小 / 中 / 大）打开，摘要"书脊阴影、锐化 小"（m14-edit-spine-sharpen）→ 二值化：保存后写
//   "TIFF（G4 压缩，黑白 1 位）"（m14-edit-tiff-g4）→ 擦除框按 Delete / Backspace 删选中的（最后拖出、点过的）；动过滑块（焦点停在
//   滑块上）再点框照样删（m14-edit-erase-delete）→ 保存：edit_ops 带 spine、sharpen → 下一页 P_19（1 位黑白原图）：书脊阴影、背景
//   白化、锐化和灰度一样不能开，写"原图是黑白的"（m14-edit-bw）。

import { createHash } from 'node:crypto'
import { mkdirSync } from 'node:fs'

import { makeScanPage } from '../lib/scan-pages.mjs'
import { sample } from '../lib/upload-samples.mjs'
import { installImageBatchMock, installWailsMock, useShellSession } from '../lib/wails-mock.mjs'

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
/** 角度的写法（同界面的 angleText）：−3.2°、6.8°。 */
const angleOf = (v) => `${v < 0 ? '−' : ''}${Math.abs(v).toFixed(1).replace(/\.0$/, '')}°`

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

/** P_01…P_16 各自的用途和准备好的状态（见 context）。 */
const PAGES = 18
const SETTINGS_V2 = { rotate: 90, deskew: { angle: -3.2 }, crop: { x: 120, y: 90, w: 2000, h: 1400, mode: 'cut' } }

let ctxPromise = null
let temp = null

/**
 * 登录几个账号，在 DEMO-A 根下建临时文件夹、传 11 页并做好状态（只做一次）：
 * P_01 修图主流程、P_02 看原图里修图、P_03 冲突（都待分配）；P_04 已驳回（/scan 修图）；P_05 待审（/review 修图后按 A）；
 * P_06 v1 通过后被修成 v2；P_07、P_08 待审（批量通过）；P_09 已驳回（重扫件对话框开着时被修图）；P_10 v2（修图）被驳回
 * （恢复旧版本要回去再审）；P_11 v2 修图（版本页签、恢复）；P_12 彩色带红章（清理三项）、P_13（旧客户端没有清理三项），都待分配。
 * M13：P_14 自动转正、P_16 擦除和找装订孔（灰度）、P_15 彩色（颜色一组），都待分配。
 * M14：P_17 弯曲矫正、P_18 书脊阴影、锐化、TIFF G4、键盘删擦除框，P_19 1 位黑白原图（scripts/samples/png-1bit.png，没有封面），都待分配。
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
      const res = await uploadPage(scanner, top.id, `P_${String(i).padStart(2, '0')}.png`, pageBytes(seed, i, i === 12 || i === 15 || undefined))
      files.push({ file_id: res.file_id, file_name: res.file_name, snapshot_id: res.snapshot_id })
    }
    {
      const form = new FormData()
      form.append('file_name', `P_${PAGES + 1}.png`)
      form.append('file', new Blob([await sample('png-1bit.png')], { type: 'image/png' }), 'page.png')
      const res = await scanner('POST', `/api/folders/${top.id}/files`, form)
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
  const LEVELS = ['small', 'medium', 'large']
  /** 弯曲矫正的网格（M14，同壳的校验）：cols、rows 2–25，点数 ≤ 200，dy 是 rows × cols 个 −1000～1000 的整数。 */
  const validGrid = (g) =>
    !!g &&
    [g.cols, g.rows].every((n) => Number.isInteger(n) && n >= 2 && n <= 25) &&
    g.cols * g.rows <= 200 &&
    Array.isArray(g.dy) &&
    g.dy.length === g.cols * g.rows &&
    g.dy.every((x) => Number.isInteger(x) && Math.abs(x) <= 1000)
  /**
   * 按参数画：旋转 → 纠斜（绕中心，补白）→ 弯曲矫正（M14）→ 擦除 → 裁掉 / 涂白（beforeCrop 时不擦、不裁），再缩放 scale。先画旋转、
   * 纠斜之后的整张（缩放后），弯曲矫正、擦除在它上面做，再裁。
   */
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
    const outside = (b) => b.x < 0 || b.y < 0 || b.w <= 0 || b.h <= 0 || b.x + b.w > FW || b.y + b.h > FH
    if (c0 && outside(c0)) {
      throw { kind: 'invalid_request', code: 'invalid_settings', message: '裁剪框超出了旋转、纠斜之后的图' }
    }
    // 擦除框（M13）：最多 30 个，在旋转、纠斜之后的图内（同壳的校验）。
    const erase = settings.erase
    if (erase != null && (!Array.isArray(erase) || erase.length > 30 || erase.some((b) => outside(b) || ![b.x, b.y, b.w, b.h].every(Number.isInteger)))) {
      throw { kind: 'invalid_request', code: 'invalid_settings', message: '擦除框不对（最多 30 个，整数，在旋转、纠斜之后的图内）' }
    }
    // M14 的三项：弯曲矫正的网格、书脊阴影、锐化（同壳的校验）。
    if (settings.dewarp != null && !validGrid(settings.dewarp)) {
      throw { kind: 'invalid_request', code: 'invalid_settings', message: '弯曲矫正的网格不对' }
    }
    if (settings.spine != null && typeof settings.spine !== 'boolean') throw { kind: 'invalid_request', code: 'invalid_settings', message: 'spine 只能是 true、false' }
    if (settings.sharpen != null && !LEVELS.includes(settings.sharpen)) throw { kind: 'invalid_request', code: 'invalid_settings', message: 'sharpen 只能是 small、medium、large' }
    const crop = beforeCrop ? null : c0
    const cut = crop && crop.mode === 'cut'
    const outW = cut ? crop.w : FW
    const outH = cut ? crop.h : FH
    const s = scaleFor(outW, outH)
    const full = document.createElement('canvas')
    full.width = Math.max(1, Math.round(FW * s))
    full.height = Math.max(1, Math.round(FH * s))
    const g = full.getContext('2d')
    g.fillStyle = '#fff'
    g.fillRect(0, 0, full.width, full.height)
    g.save()
    g.scale(s, s)
    g.translate(FW / 2, FH / 2)
    g.rotate(((rot + angle) * Math.PI) / 180)
    g.drawImage(im, -W0 / 2, -H0 / 2)
    g.restore()
    // 弯曲矫正在纠斜之后、擦除之前；beforeCrop 时也做（框选看的是矫正后的图，同壳）。
    if (settings.dewarp) window.__mockDewarp(full, settings.dewarp)
    // 擦除在弯曲矫正之后、裁剪之前；beforeCrop 时不擦（同壳）。
    if (!beforeCrop) {
      g.save()
      g.scale(s, s)
      window.__mockErase(g, erase)
      g.restore()
    }
    let canvas = full
    if (cut) {
      canvas = document.createElement('canvas')
      canvas.width = Math.max(1, Math.round(outW * s))
      canvas.height = Math.max(1, Math.round(outH * s))
      const c = canvas.getContext('2d')
      c.fillStyle = '#fff'
      c.fillRect(0, 0, canvas.width, canvas.height)
      c.drawImage(full, crop.x * s, crop.y * s, crop.w * s, crop.h * s, 0, 0, canvas.width, canvas.height)
    } else if (crop && crop.mode === 'fill') {
      g.fillStyle = '#fff'
      const [x, y, w, h] = [crop.x * s, crop.y * s, crop.w * s, crop.h * s]
      g.fillRect(0, 0, full.width, y)
      g.fillRect(0, y + h, full.width, full.height - y - h)
      g.fillRect(0, y, x, h)
      g.fillRect(x + w, y, full.width - x - w, h)
    }
    return { canvas, FW, FH, outW, outH }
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
      // 书脊阴影、清理三项在裁剪之后：框选时（beforeCrop）不做。开了二值化的结果是 1 位黑白，M14 起存 TIFF G4。
      const threshold = args.beforeCrop ? null : window.__mockCleanup(r.canvas, settings)
      const bw = !!settings.binarize || snap.color_mode === 'bw'
      // 彩色原图开了灰度：保存成灰度（M13；color_mode 说的是保存后的，框选时也一样）。
      const gray = !!settings.grayscale && snap.color_mode === 'color'
      return {
        url: r.canvas.toDataURL('image/jpeg', 0.85),
        width: r.canvas.width,
        height: r.canvas.height,
        full_width: r.FW,
        full_height: r.FH,
        output_width: full.outW,
        output_height: full.outH,
        format: bw ? 'tiff' : (FORMAT[snap.mime_type] ?? 'png'),
        color_mode: bw ? 'bw' : gray ? 'gray' : (snap.color_mode ?? 'color'),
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
          color_mode: args.settings?.binarize ? 'bw' : args.settings?.grayscale && snap.color_mode === 'color' ? 'gray' : (snap.color_mode ?? 'color'),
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
  // 清理、颜色的粗略模拟和自动检测（imageedit_detect）；预览、保存用上面 editMock 的。
  await installImageBatchMock(page, {})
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

/** 修图窗口的清理三项（M12-5；二值化 M13 起在颜色一组里）。 */
function cleanData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const q = (sel) => el?.querySelector(sel) ?? null
    const text = (sel) => q(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    const ops = {}
    for (const b of el?.querySelectorAll('[data-testid=edit-clean-op]') ?? []) ops[b.dataset.op] = { on: b.dataset.on === 'true', disabled: b.disabled }
    const levels = {}
    for (const b of el?.querySelectorAll('[data-testid=edit-clean-level].on') ?? []) levels[b.dataset.op] = b.dataset.level
    return {
      unsupported: q('[data-testid=edit-clean]')?.dataset.unsupported === 'true',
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

/** 自动检测的页面配置（M13）：方向、装订孔按页给。 */
async function setDetect(page, key, fileId, value) {
  await page.evaluate(
    (k, fid, v) => {
      const cfg = window.__mockBatch.cfg
      cfg[k] = { ...(cfg[k] ?? {}), [fid]: v }
    },
    key,
    fileId,
    value,
  )
}

/** 等某一项的"自动"提示出来（text 给了就等到这句话）。 */
async function waitNote(page, item, text) {
  await page.waitForFunction(
    (it, t) => {
      const el = document.querySelector(`[data-testid=image-edit] [data-testid=edit-auto-note][data-item=${it}]`)
      return !!el && (t == null || el.textContent.trim() === t)
    },
    { timeout: 8000, polling: 50 },
    item,
    text ?? null,
  )
}

function noteOf(page, item) {
  return page.evaluate((it) => {
    const el = document.querySelector(`[data-testid=image-edit] [data-testid=edit-auto-note][data-item=${it}]`)
    return el ? { text: el.textContent.trim(), tone: el.dataset.tone } : null
  }, item)
}

/** 擦除模式下的框（预览像素）和窗口里的擦除说明。 */
function eraseData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const text = (id) => el?.querySelector(`[data-testid=${id}]`)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    return {
      erasing: el?.querySelector('[data-testid=edit-stage]')?.dataset.erasing === 'true',
      cropping: el?.querySelector('[data-testid=edit-stage]')?.dataset.cropping === 'true',
      boxes: [...(el?.querySelectorAll('[data-testid=erase-box]') ?? [])].map((b) => ({
        index: b.dataset.index,
        auto: b.dataset.auto === 'true',
        selected: b.dataset.selected === 'true',
        x: Number(b.dataset.x),
        y: Number(b.dataset.y),
        w: Number(b.dataset.w),
        h: Number(b.dataset.h),
      })),
      hint: text('edit-erase-hint'),
      status: text('edit-erase-status'),
      note: text('edit-erase-note'),
    }
  })
}

/** 弯曲矫正一行（M14）。 */
function dewarpData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const q = (id) => el?.querySelector(`[data-testid=${id}]`) ?? null
    const note = el?.querySelector('[data-testid=edit-auto-note][data-item=dewarp]')
    return {
      status: q('edit-dewarp-status')?.textContent.trim() ?? null,
      state: q('edit-dewarp-status')?.dataset.state ?? null,
      desc: q('edit-dewarp-note')?.textContent.trim() ?? null,
      autoDisabled: q('edit-dewarp-auto')?.disabled ?? null,
      clearDisabled: q('edit-dewarp-clear')?.disabled ?? null,
      note: note?.textContent.trim() ?? null,
      noteTone: note?.dataset.tone ?? null,
    }
  })
}

/** 等点的"自动"测完（M14：修图窗口的 data-detecting）。 */
async function waitDetected(page) {
  await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]')?.dataset.detecting, { timeout: 8000, polling: 50 })
}

/** 书脊阴影、锐化（M14）。 */
function moreData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const q = (id) => el?.querySelector(`[data-testid=${id}]`) ?? null
    const sw = (id) => ({ on: q(id)?.dataset.on === 'true', disabled: q(id)?.disabled ?? null })
    return {
      spine: sw('edit-spine'),
      sharpen: sw('edit-sharpen'),
      sharpenLevel: el?.querySelector('[data-testid=edit-sharpen-level].on')?.dataset.level ?? null,
      spineNote: q('edit-spine-note')?.textContent.trim() ?? null,
      sharpenNote: q('edit-sharpen-note')?.textContent.trim() ?? null,
      bwNotes: Object.fromEntries([...(el?.querySelectorAll('[data-testid=edit-bw-note]') ?? [])].map((n) => [n.dataset.op, n.textContent.trim()])),
    }
  })
}

/** 预览像素的点 → 屏幕坐标。 */
async function stagePoint(page, px, py) {
  return page.evaluate(
    (x, y) => {
      const img = document.querySelector('[data-testid=edit-preview-img]')
      const r = img.getBoundingClientRect()
      return { x: r.left + (x / img.offsetWidth) * r.width, y: r.top + (y / img.offsetHeight) * r.height }
    },
    px,
    py,
  )
}

/** 从屏幕上的 a 拖到 b。 */
async function dragScreen(page, a, b) {
  await page.mouse.move(a.x, a.y)
  await page.mouse.down()
  for (let i = 1; i <= 8; i++) await page.mouse.move(a.x + ((b.x - a.x) * i) / 8, a.y + ((b.y - a.y) * i) / 8)
  await page.mouse.up()
}

/** 等擦除框的个数。 */
async function waitBoxes(page, n) {
  await page.waitForFunction((k) => document.querySelectorAll('[data-testid=image-edit] [data-testid=erase-box]').length === k, { timeout: 8000 }, n)
  await sleep(150)
}

/** 拖亮度、对比度的滑块（同 setRange）。 */
async function setAdjust(page, op, value) {
  await page.evaluate(
    (o, v) => {
      const el = document.querySelector(`[data-testid=image-edit] [data-testid=edit-adjust][data-op=${o}]`)
      const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
      const from = Number(el.value)
      for (let i = 1; i <= 6; i++) {
        set.call(el, String(Math.round(from + ((v - from) * i) / 6)))
        el.dispatchEvent(new Event('input', { bubbles: true }))
      }
      el.dispatchEvent(new Event('change', { bubbles: true }))
    },
    op,
    value,
  )
}

/** 颜色一组（M13）。 */
function colorData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit] [data-testid=edit-color]')
    const text = (sel) => el?.querySelector(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    const gray = el?.querySelector('[data-testid=edit-gray]')
    return {
      brightness: text('[data-testid=edit-adjust-value][data-op=brightness]'),
      contrast: text('[data-testid=edit-adjust-value][data-op=contrast]'),
      gray: gray ? { on: gray.dataset.on === 'true', disabled: gray.disabled } : null,
      grayNote: text('[data-testid=edit-gray-note]'),
      grayBinarize: text('[data-testid=edit-gray-binarize]'),
    }
  })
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
      assert(d.afterFormat.startsWith('格式：TIFF（G4 压缩，黑白 1 位） · DPI 保持 200'), `开了二值化是黑白 TIFF G4：${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m12-edit-binarize-auto.png` })
      console.log(`  ✓ 二值化自动：写"自动（阈值 ${autoT}）"、提示"转成纯黑白，红章会变黑，慎用"，保存后"TIFF（G4 压缩，黑白 1 位）"`)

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
  {
    name: 'm13-edit-orient',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p = ctx.P(14)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })

      // 测出 180°：按差值转，提示"已自动转正（转了 180°）"。
      await setDetect(page, 'orients', p.file_id, 180)
      await clickIn(page, 'edit-rotate-auto')
      await waitNote(page, 'orient', '已自动转正（转了 180°）')
      await waitEdit(page, p.file_id, { version: 1 })
      let d = await editData(page)
      let n = await noteOf(page, 'orient')
      assert(n.tone === 'info' && d.afterVersion === '新版本 v2（修图）：旋转 180°' && d.dirty === 'true', `自动转正：${n.text} ${d.afterVersion}`)
      const det = (await editCalls(page, 'imageedit_detect')).at(-1)
      assert(det.fileId === p.file_id && det.snapshotId === p.snapshot_id && det.detect.join() === 'orient', `detect 的参数：${JSON.stringify(det)}`)
      let last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(last.settings.rotate === 180, `预览按测出的方向转：${JSON.stringify(last.settings)}`)
      console.log('  ✓ 旋转的"自动"：测出 180°，转了 180°，提示"已自动转正（转了 180°）"，摘要"旋转 180°"')

      // 再点：测出的和现在的一样 →"方向是正的"。
      await clickIn(page, 'edit-rotate-auto')
      await waitNote(page, 'orient', '方向是正的，不用转')
      d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：旋转 180°', `方向是正的，不动：${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m13-edit-orient-ok.png` })
      console.log('  ✓ 再点"自动"：测出的就是现在的方向 →"方向是正的，不用转"')

      // 框跟着转：拖一个擦除框，测出 90°（现在 180°）→ 左转 90°，框按左转换算。
      await clickIn(page, 'edit-erase-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      await dragCrop(page, 0.1, 0.1, 0.3, 0.2)
      await waitBoxes(page, 1)
      await clickIn(page, 'edit-erase-toggle')
      await waitEdit(page, p.file_id, { version: 1 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      const box = last.settings.erase?.[0]
      assert(box && !last.beforeCrop && last.settings.erase.length === 1, `擦除框：${JSON.stringify(last.settings)}`)
      await setDetect(page, 'orients', p.file_id, 90)
      await clickIn(page, 'edit-rotate-auto')
      await waitNote(page, 'orient', '已自动转正（左转了 90°）')
      await waitEdit(page, p.file_id, { version: 1 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      // 转之前（180°）全尺寸 1654×2339；左转 = 再转 270°：x = y，y = W − (x + w)，宽高互换。
      const want = { x: box.y, y: 1654 - (box.x + box.w), w: box.h, h: box.w }
      const got = last.settings.erase?.[0]
      assert(last.settings.rotate === 90 && got && got.x === want.x && got.y === want.y && got.w === want.w && got.h === want.h, `擦除框跟着转：${JSON.stringify(got)} 应为 ${JSON.stringify(want)}`)
      d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：右转 90°、擦除 1 处', `摘要：${d.afterVersion}`)
      console.log(`  ✓ 测出 90°（现在 180°）：左转了 90°，擦除框跟着转 ${JSON.stringify(box)} → ${JSON.stringify(got)}`)

      // 测不出：方向不变，提示测不出。
      await setDetect(page, 'orients', p.file_id, null)
      await clickIn(page, 'edit-rotate-auto')
      await waitNote(page, 'orient', '测不出方向（空白页、照片、以表格为主、竖排的测不出），可以手动转')
      n = await noteOf(page, 'orient')
      d = await editData(page)
      assert(n.tone === 'warn' && d.afterVersion === '新版本 v2（修图）：右转 90°、擦除 1 处', `测不出：${n.tone} ${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m13-edit-orient-none.png` })
      console.log('  ✓ 测不出：方向不变，提示"测不出方向（空白页、照片、以表格为主、竖排的测不出）"')
      // 手动转就不再显示提示。
      await clickIn(page, 'edit-rotate-left')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit] [data-testid=edit-auto-note][data-item=orient]'), { timeout: 3000 })
      await clickIn(page, 'edit-close')
      await confirmAlert(page, '放弃修改')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      // 停在"转了 180°"上截图。
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })
      await setDetect(page, 'orients', p.file_id, 180)
      await clickIn(page, 'edit-rotate-auto')
      await waitNote(page, 'orient', '已自动转正（转了 180°）')
      await waitEdit(page, p.file_id, { version: 1 })
    },
  },
  {
    name: 'm13-edit-erase',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p = ctx.P(16)
      const NOTE = '框里会填成纸色。只擦污渍、黑线、装订孔；批注、印章和字不要擦（档案要保持原貌）'
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })
      let e = await eraseData(page)
      assert(e.note === NOTE && !e.erasing && !e.status, `擦除的说明一直显示：${JSON.stringify(e)}`)

      // 框选：预览停在擦除、裁剪之前，拖出 3 个框。
      await clickIn(page, 'edit-erase-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      let last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(last.beforeCrop === true && !('erase' in last.settings) && !('crop' in last.settings), `擦除模式的预览：${JSON.stringify(last)}`)
      await dragCrop(page, 0.15, 0.12, 0.4, 0.2)
      await waitBoxes(page, 1)
      await dragCrop(page, 0.55, 0.55, 0.8, 0.65)
      await waitBoxes(page, 2)
      await dragCrop(page, 0.2, 0.78, 0.32, 0.86)
      await waitBoxes(page, 3)
      e = await eraseData(page)
      let d = await editData(page)
      assert(e.erasing && e.hint.includes('已框 3 处（最多 30 处）') && d.afterVersion === '新版本 v2（修图）：擦除 3 处', `拖出 3 个框：${e.hint} ${d.afterVersion}`)
      const beforeCalls = (await editCalls(page, 'imageedit_preview')).length
      // 删第 2 个（框角上的 ×）。
      await page.click('[data-testid=image-edit] [data-testid=erase-remove][data-index="1"]')
      await waitBoxes(page, 2)
      // 拖动第 1 个：往右下挪。
      e = await eraseData(page)
      const b0 = e.boxes[0]
      await dragScreen(page, await stagePoint(page, b0.x + b0.w / 2, b0.y + b0.h / 2), await stagePoint(page, b0.x + b0.w / 2 + 60, b0.y + b0.h / 2 + 40))
      await page.waitForFunction((x) => Number(document.querySelector('[data-testid=erase-box][data-index="0"]')?.dataset.x) > x + 30, { timeout: 5000 }, b0.x)
      // 拖第 2 个的右下角：放大。
      e = await eraseData(page)
      const b1 = e.boxes[1]
      await dragScreen(page, await stagePoint(page, b1.x + b1.w, b1.y + b1.h), await stagePoint(page, b1.x + b1.w + 50, b1.y + b1.h + 30))
      await page.waitForFunction((w) => Number(document.querySelector('[data-testid=erase-box][data-index="1"]')?.dataset.w) > w + 30, { timeout: 5000 }, b1.w)
      await sleep(300)
      e = await eraseData(page)
      assert(e.boxes.length === 2 && e.boxes[0].x > b0.x + 30 && e.boxes[0].w === b0.w && e.boxes[1].w > b1.w + 30, `删一个、拖动、拖角：${JSON.stringify(e.boxes)}`)
      assert((await editCalls(page, 'imageedit_preview')).length === beforeCalls, '擦除模式里改框不重取预览')
      await page.screenshot({ path: `${OUT}/m13-edit-erase-drag.png` })
      console.log('  ✓ 擦除的"框选"：预览停在擦除、裁剪之前，连续拖出 3 个框，× 删一个，拖动、拖角调整（改框不重取预览）')

      // 退出擦除模式：预览带上 2 个框（全尺寸整数像素）。
      await clickIn(page, 'edit-erase-toggle')
      await waitEdit(page, p.file_id, { version: 1 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      const er = last.settings.erase
      assert(!last.beforeCrop && er?.length === 2 && er.every((b) => b.x >= 0 && b.y >= 0 && b.x + b.w <= 1654 && b.y + b.h <= 2339 && !b.auto), `预览的擦除框：${JSON.stringify(er)}`)
      e = await eraseData(page)
      assert(e.status === '擦除 2 处' && e.boxes.length === 0, `不在框选时写"擦除 2 处"：${e.status}`)
      await page.screenshot({ path: `${OUT}/m13-edit-erased.png` })
      console.log(`  ✓ 退出框选：预览带 2 个框（${er.map((b) => `${b.w}×${b.h}+${b.x}+${b.y}`).join('、')}），写"擦除 2 处"`)

      // 找装订孔：换掉 auto 的、手动的保留；进入擦除模式。
      await clickIn(page, 'edit-erase-holes')
      await waitNote(page, 'erase', '找到 2 个装订孔，已框出，不对的可以删掉')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      await waitBoxes(page, 4)
      const det = (await editCalls(page, 'imageedit_detect')).at(-1)
      assert(det.detect.join() === 'holes' && !det.settings.erase, `detect 的参数：${JSON.stringify(det)}`)
      e = await eraseData(page)
      assert(e.boxes.filter((b) => b.auto).length === 2 && e.boxes.filter((b) => !b.auto).length === 2, `2 个手动 + 2 个装订孔：${JSON.stringify(e.boxes)}`)
      await page.screenshot({ path: `${OUT}/m13-edit-holes.png` })
      await clickIn(page, 'edit-erase-holes')
      await waitDetected(page)
      await waitEdit(page, p.file_id, { version: 1 })
      await waitBoxes(page, 4)
      console.log('  ✓ "找装订孔"：框出 2 个（auto）、手动的 2 个保留，进入擦除模式；再找一次换掉 auto 的，不重复')
      // 删一个装订孔的框，退出：写"擦除 3 处（装订孔 1 处）"。
      e = await eraseData(page)
      const autoIdx = e.boxes.find((b) => b.auto).index
      await page.click(`[data-testid=image-edit] [data-testid=erase-remove][data-index="${autoIdx}"]`)
      await waitBoxes(page, 3)
      await clickIn(page, 'edit-erase-toggle')
      await waitEdit(page, p.file_id, { version: 1 })
      e = await eraseData(page)
      d = await editData(page)
      assert(e.status === '擦除 3 处（装订孔 1 处）' && d.afterVersion === '新版本 v2（修图）：擦除 3 处（装订孔 1 处）', `删掉一个装订孔：${e.status} ${d.afterVersion}`)

      // 框满 30 个：找到 29 个孔，只框得下 28 个；再拖提示满了。
      const many = Array.from({ length: 29 }, (_, i) => ({ x: 20, y: 40 + i * 75, w: 40, h: 40 }))
      await setDetect(page, 'holes', p.file_id, many)
      await clickIn(page, 'edit-erase-holes')
      await waitNote(page, 'erase', '找到 29 个装订孔：框满 30 个，多出的 1 个没框')
      await waitBoxes(page, 30)
      assert((await noteOf(page, 'erase')).tone === 'warn', '框满时是提醒')
      await dragCrop(page, 0.5, 0.3, 0.7, 0.4)
      await waitNote(page, 'erase', '最多 30 个框，已经满了：删掉几个再框')
      await waitBoxes(page, 30)
      console.log('  ✓ 最多 30 个：找到 29 个孔只框 28 个（"框满 30 个，多出的 1 个没框"），再拖提示"最多 30 个框，已经满了"')
      // 清除；没找到装订孔。
      await clickIn(page, 'edit-erase-clear')
      await waitBoxes(page, 0)
      await setDetect(page, 'holes', p.file_id, [])
      await clickIn(page, 'edit-erase-holes')
      await waitNote(page, 'erase', '没找到装订孔（靠近纸边、排成一排的圆孔），擦除不变')
      assert((await noteOf(page, 'erase')).tone === 'warn' && (await editData(page)).afterVersion === '新版本 v2（修图）：没有调整', '清除后没有擦除')
      console.log('  ✓ "清除"删掉全部；没找到装订孔提示"没找到装订孔"、擦除不变')

      // 和框选裁剪互斥。
      await clickIn(page, 'edit-crop-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-cropping=true]', { timeout: 5000 })
      e = await eraseData(page)
      assert(e.cropping && !e.erasing, '框选裁剪时退出擦除')
      await clickIn(page, 'edit-erase-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      e = await eraseData(page)
      assert(e.erasing && !e.cropping, '框选擦除时退出裁剪')
      console.log('  ✓ 擦除的框选和裁剪的框选互斥')

      // 拖 2 个、找装订孔（默认 2 个），保存：edit_ops 带 4 个框（2 个 auto）。
      await page.evaluate((fid) => delete window.__mockBatch.cfg.holes[fid], p.file_id)
      await dragCrop(page, 0.6, 0.1, 0.85, 0.16)
      await waitBoxes(page, 1)
      await dragCrop(page, 0.5, 0.9, 0.7, 0.95)
      await waitBoxes(page, 2)
      await clickIn(page, 'edit-erase-holes')
      await waitNote(page, 'erase', '找到 2 个装订孔，已框出，不对的可以删掉')
      await waitBoxes(page, 4)
      await clickIn(page, 'edit-erase-toggle')
      await waitEdit(page, p.file_id, { version: 1 })
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p.file_id, { version: 2 })
      const v2 = (await snapshotsOf(ctx, p.file_id)).at(-1)
      const se = v2.edit_ops?.settings?.erase
      assert(v2.snapshot_type === 'edit' && se?.length === 4 && se.filter((b) => b.auto === true).length === 2, `v2 的 edit_ops：${JSON.stringify(v2.edit_ops)}`)
      e = await eraseData(page)
      d = await editData(page)
      assert(e.status === '擦除 4 处（装订孔 2 处）' && d.saveDisabled === true && !d.dirty, `保存后显示上次的参数：${e.status}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      const top = await page.$eval('[data-testid=edit-version]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(top.includes('修图：擦除 4 处（装订孔 2 处）'), `版本页签的摘要：${top}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=adjust]')
      console.log('  ✓ 保存：v2 的 edit_ops 带 4 个擦除框（2 个 auto），再显示"擦除 4 处（装订孔 2 处）"，版本页签也写上')
      // 停在框选擦除上截图：上次保存的 4 个框（2 个手动、2 个装订孔）。
      await clickIn(page, 'edit-erase-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      await waitBoxes(page, 4)
    },
  },
  {
    name: 'm13-edit-color',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p = ctx.P(15)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })
      let c = await colorData(page)
      assert(c.brightness === '0' && c.contrast === '0' && c.gray && !c.gray.on && !c.gray.disabled && !c.grayNote, `颜色一组默认：${JSON.stringify(c)}`)
      let d = await editData(page)
      assert(d.afterFormat.startsWith('格式：PNG（和原图一样，无损） · DPI 保持 200'), `彩色原图：${d.afterFormat}`)

      // 亮度 +20、对比度 −15：拖动停下后刷新预览。
      let before = (await editCalls(page, 'imageedit_preview')).length
      await setAdjust(page, 'brightness', 20)
      await waitEdit(page, p.file_id, { version: 1 })
      await setAdjust(page, 'contrast', -15)
      await waitEdit(page, p.file_id, { version: 1 })
      let calls = await editCalls(page, 'imageedit_preview')
      let last = calls.at(-1)
      assert(JSON.stringify(last.settings.adjust) === '{"brightness":20,"contrast":-15}' && calls.length - before <= 3, `亮度对比度的预览（${calls.length - before} 次）：${JSON.stringify(last.settings)}`)
      c = await colorData(page)
      d = await editData(page)
      assert(c.brightness === '+20' && c.contrast === '−15' && d.afterVersion === '新版本 v2（修图）：亮度 +20、对比度 −15', `亮度对比度：${c.brightness} ${c.contrast} ${d.afterVersion}`)
      console.log('  ✓ 亮度 +20、对比度 −15：拖动停下后刷新预览，摘要"亮度 +20、对比度 −15"')

      // 灰度：预览给 gray，保存后写"灰度"。
      await page.click('[data-testid=image-edit] [data-testid=edit-gray]')
      await waitEdit(page, p.file_id, { version: 1 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      d = await editData(page)
      assert(last.settings.grayscale === true && d.afterVersion === '新版本 v2（修图）：亮度 +20、对比度 −15、灰度', `灰度：${JSON.stringify(last.settings)} ${d.afterVersion}`)
      assert(d.afterFormat.startsWith('格式：PNG（和原图一样，无损） · 灰度 · DPI 保持 200'), `保存后写灰度：${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m13-edit-color-gray.png` })
      console.log(`  ✓ 灰度打开：预览带 grayscale，保存后"${d.afterFormat}"`)

      // 灰度和二值化都开：提示以二值化为准；关掉二值化提示就没了。
      await page.click('[data-testid=image-edit] [data-testid=edit-clean-op][data-op=binarize]')
      await waitEdit(page, p.file_id, { version: 1 })
      c = await colorData(page)
      d = await editData(page)
      assert(c.grayBinarize === '灰度和二值化都开着：以二值化为准（结果是黑白）' && d.afterFormat.startsWith('格式：TIFF（G4 压缩，黑白 1 位）'), `以二值化为准：${c.grayBinarize} ${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m13-edit-gray-binarize.png` })
      await page.click('[data-testid=image-edit] [data-testid=edit-clean-op][data-op=binarize]')
      await waitEdit(page, p.file_id, { version: 1 })
      assert(!(await colorData(page)).grayBinarize, '关掉二值化后不再提示')
      console.log('  ✓ 灰度和二值化都开：提示"以二值化为准"，保存后是 TIFF G4（黑白 1 位）')

      // 亮度归零（对比度还在）→ 保存：edit_ops 带 adjust、grayscale。
      await page.click('[data-testid=image-edit] [data-testid=edit-adjust-reset][data-op=brightness]')
      await waitEdit(page, p.file_id, { version: 1 })
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(JSON.stringify(last.settings.adjust) === '{"brightness":0,"contrast":-15}', `亮度归零：${JSON.stringify(last.settings.adjust)}`)
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p.file_id, { version: 2 })
      const v2 = (await snapshotsOf(ctx, p.file_id)).at(-1)
      const st = v2.edit_ops?.settings
      assert(st?.adjust?.brightness === 0 && st.adjust.contrast === -15 && st.grayscale === true, `v2 的 edit_ops：${JSON.stringify(v2.edit_ops)}`)
      c = await colorData(page)
      d = await editData(page)
      assert(c.contrast === '−15' && c.brightness === '0' && c.gray.on && d.saveDisabled === true && d.afterVersion === '新版本 v3（修图）：对比度 −15、灰度', `再显示上次的参数：${JSON.stringify(c)} ${d.afterVersion}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      const top = await page.$eval('[data-testid=edit-version]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(top.includes('修图：对比度 −15、灰度'), `版本页签的摘要：${top}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=adjust]')
      console.log('  ✓ 保存：v2 的 edit_ops 带 adjust {0, −15}、grayscale，再显示上次的参数，版本页签写"对比度 −15、灰度"')

      // 下一页是灰度原图：灰度禁用，写"原图不是彩色的"。
      await clickIn(page, 'edit-next')
      await waitEdit(page, ctx.P(16).file_id)
      c = await colorData(page)
      assert(c.gray.disabled && !c.gray.on && c.grayNote === '原图不是彩色的', `灰度原图：${JSON.stringify(c)}`)
      await page.screenshot({ path: `${OUT}/m13-edit-gray-disabled.png` })
      console.log('  ✓ 原图不是彩色的：灰度禁用，写"原图不是彩色的"')
      await clickIn(page, 'edit-prev')
      await waitEdit(page, p.file_id, { version: 2 })
    },
  },
  {
    name: 'm14-edit-dewarp',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p = ctx.P(17)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })
      let w = await dewarpData(page)
      assert(w.desc === '书页靠书脊弯起来的文字行拉直' && !w.status && w.clearDisabled && !w.autoDisabled, `弯曲矫正一行：${JSON.stringify(w)}`)

      // "自动"：拿到网格就开上，写"已拉直（自动）"。
      await clickIn(page, 'edit-dewarp-auto')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-dewarp-status][data-state=on]', { timeout: 8000 })
      await waitEdit(page, p.file_id, { version: 1 })
      let det = (await editCalls(page, 'imageedit_detect')).at(-1)
      assert(det.detect.join() === 'dewarp' && det.snapshotId === p.snapshot_id && !det.settings.rotate && !det.settings.deskew, `detect 的参数：${JSON.stringify(det)}`)
      let last = (await editCalls(page, 'imageedit_preview')).at(-1)
      const grid0 = last.settings.dewarp
      assert(grid0?.cols === 17 && grid0.rows === 9 && grid0.dy.length === 153 && !last.beforeCrop, `预览带上网格：${JSON.stringify(last.settings).slice(0, 200)}`)
      w = await dewarpData(page)
      let d = await editData(page)
      assert(w.status === '已拉直（自动）' && !w.clearDisabled && d.afterVersion === '新版本 v2（修图）：弯曲矫正' && d.dirty === 'true', `已拉直：${w.status} ${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m14-edit-dewarp-auto.png` })
      console.log('  ✓ 弯曲矫正的"自动"：detect [dewarp] 拿到 17 × 9 的网格，预览带上，写"已拉直（自动）"，摘要"弯曲矫正"')

      // 右转：等重测时"正在重测…"、不能保存；重测完换上新网格，预览没有按旧网格（右转之后）取过。
      let nPreview = (await editCalls(page, 'imageedit_preview')).length
      let nDetect = (await editCalls(page, 'imageedit_detect')).length
      await clickIn(page, 'edit-rotate-right')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-dewarp-status][data-state=redetecting]', { timeout: 3000 })
      d = await editData(page)
      assert(d.saveDisabled === true && d.preview === 'loading', `重测时不能保存、预览在更新：${d.saveDisabled} ${d.preview}`)
      await waitNote(page, 'dewarp', '转了方向，弯曲矫正已重测')
      await waitEdit(page, p.file_id, { version: 1 })
      let dets = (await editCalls(page, 'imageedit_detect')).slice(nDetect)
      assert(dets.length === 1 && dets[0].detect.join() === 'dewarp' && dets[0].settings.rotate === 90, `右转后重测一次：${JSON.stringify(dets)}`)
      let pvs = (await editCalls(page, 'imageedit_preview')).slice(nPreview)
      const grid90 = pvs.at(-1)?.settings.dewarp
      assert(grid90 && JSON.stringify(grid90) !== JSON.stringify(grid0), '右转后换上了新网格')
      assert(pvs.length >= 1 && pvs.every((a) => a.settings.rotate === 90 && JSON.stringify(a.settings.dewarp) === JSON.stringify(grid90)), `右转后的预览都用新网格（${pvs.length} 次）`)
      assert((await dewarpData(page)).status === '已拉直（自动）' && (await editData(page)).afterVersion === '新版本 v2（修图）：右转 90°、弯曲矫正', '右转后仍开着')
      await page.screenshot({ path: `${OUT}/m14-edit-dewarp-redetect.png` })
      console.log(`  ✓ 右转：重测时"正在重测…"、不能保存，重测一次（rotate 90）换上新网格，之后 ${pvs.length} 次预览都用新网格（没用旧网格闪一下）`)

      // 用鼠标拖纠斜滑块，中途停下（300 毫秒后开始重测，检测拉长到 1.5 秒）：面板不锁、拖动不断。
      await page.evaluate(() => (window.__mockBatch.cfg.detectMs = 1500))
      nDetect = (await editCalls(page, 'imageedit_detect')).length
      const deskewSel = '[data-testid=image-edit] [data-testid=edit-deskew]'
      const slider = () =>
        page.$eval(deskewSel, (el) => ({ disabled: el.disabled, focused: document.activeElement === el, value: Number(el.value) }))
      const track = await page.$eval(deskewSel, (el) => {
        const r = el.getBoundingClientRect()
        return { x: r.left + r.width / 2, y: r.top + r.height / 2 }
      })
      await page.mouse.move(track.x, track.y)
      await page.mouse.down()
      for (let i = 1; i <= 4; i++) await page.mouse.move(track.x + i * 5, track.y)
      await page.waitForFunction((n) => window.__shell.calls.filter((c) => c.cmd === 'imageedit_detect').length > n, { timeout: 3000, polling: 50 }, nDetect)
      const mid = await slider()
      w = await dewarpData(page)
      d = await editData(page)
      const locked = await page.$$eval(
        '[data-testid=image-edit] :is([data-testid=edit-rotate-right], [data-testid=edit-deskew-nudge], [data-testid=edit-crop-auto], [data-testid=edit-erase-holes])',
        (els) => els.map((e) => `${e.dataset.testid}${e.dataset.step ?? ''}:${e.disabled}`).join(','),
      )
      assert(!mid.disabled && mid.focused && mid.value > 0, `重测时滑块不锁、焦点还在滑块上：${JSON.stringify(mid)}`)
      assert(w.state === 'redetecting' && w.autoDisabled && d.saveDisabled === true, `重测时不能保存、不能测弯曲：${JSON.stringify(w)} ${d.saveDisabled}`)
      assert(locked === 'edit-rotate-right:false,edit-deskew-nudge-0.1:false,edit-deskew-nudge0.1:false,edit-erase-holes:true,edit-crop-auto:true', `重测时只挡找装订孔、去黑边：${locked}`)
      await page.screenshot({ path: `${OUT}/m14-edit-dewarp-drag.png` })
      // 接着拖：滑块跟着走。
      for (let i = 5; i <= 8; i++) await page.mouse.move(track.x + i * 5, track.y)
      const moved = await slider()
      await page.mouse.up()
      assert(moved.value > mid.value && moved.focused, `重测时接着拖，滑块跟着走：${mid.value} → ${moved.value}`)
      // 停下后（还在测）点 +0.1°：照样生效。
      await page.waitForFunction((n) => window.__shell.calls.filter((c) => c.cmd === 'imageedit_detect').length > n + 1, { timeout: 5000, polling: 50 }, nDetect)
      assert((await dewarpData(page)).state === 'redetecting', '停下后又在重测')
      await page.click('[data-testid=image-edit] [data-testid=edit-deskew-nudge][data-step="0.1"]')
      const final = Math.round((moved.value + 0.1) * 10) / 10
      assert((await slider()).value === final, `重测时点 +0.1°：${(await slider()).value}，应为 ${final}`)
      await waitNote(page, 'dewarp', '改了纠斜，弯曲矫正已重测')
      await waitEdit(page, p.file_id, { version: 1 })
      dets = (await editCalls(page, 'imageedit_detect')).slice(nDetect)
      assert(
        dets.length >= 3 && dets[0].settings.deskew?.angle === mid.value && dets.at(-1).settings.deskew?.angle === final && dets.every((a) => a.settings.rotate === 90),
        `测的时候参数又变了的不要，按最后的角度再测：${JSON.stringify(dets.map((a) => a.settings.deskew?.angle))}`,
      )
      d = await editData(page)
      assert(d.deskew === angleOf(final) && (await dewarpData(page)).state === 'on' && d.saveDisabled === false, `重测完：${d.deskew} ${d.saveDisabled}`)
      await page.evaluate(() => delete window.__mockBatch.cfg.detectMs)
      console.log(`  ✓ 拖纠斜中途停下（重测开始）：滑块、旋转、±0.1° 不锁，焦点还在滑块上，接着拖滑块跟着走（${mid.value}° → ${moved.value}°）；重测时点 +0.1° 生效，参数又变了的结果不要，按最后的 ${final}° 再测（共 ${dets.length} 次）`)

      // 拖纠斜：停下后只重测一次（按拖到的角度）。
      nDetect = (await editCalls(page, 'imageedit_detect')).length
      await setDeskew(page, -2)
      await waitNote(page, 'dewarp', '改了纠斜，弯曲矫正已重测')
      await waitEdit(page, p.file_id, { version: 1 })
      dets = (await editCalls(page, 'imageedit_detect')).slice(nDetect)
      assert(dets.length === 1 && dets[0].settings.deskew?.angle === -2 && dets[0].settings.rotate === 90, `拖纠斜停下后重测一次：${JSON.stringify(dets)}`)
      d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：右转 90°、纠斜 −2°、弯曲矫正', `摘要：${d.afterVersion}`)
      console.log('  ✓ 拖纠斜到 −2°：停下后只重测一次，提示"改了纠斜，弯曲矫正已重测"')

      // 测不出时转方向：关掉，提示。
      await setDetect(page, 'dewarps', p.file_id, null)
      await clickIn(page, 'edit-rotate-left')
      await waitNote(page, 'dewarp', '转了方向，弯曲矫正测不出，已关掉')
      await waitEdit(page, p.file_id, { version: 1 })
      w = await dewarpData(page)
      d = await editData(page)
      last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(!w.status && w.clearDisabled && w.noteTone === 'warn' && !('dewarp' in last.settings) && !last.settings.rotate, `测不出就关掉：${JSON.stringify(w)} ${JSON.stringify(last.settings)}`)
      assert(d.afterVersion === '新版本 v2（修图）：纠斜 −2°', `关掉后的摘要：${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m14-edit-dewarp-off.png` })
      console.log('  ✓ 测不出时左转：弯曲矫正关掉，提示"转了方向，弯曲矫正测不出，已关掉"')

      // "自动"测不出：提示，不开。
      await clickIn(page, 'edit-dewarp-auto')
      await waitNote(page, 'dewarp', '没找到弯曲的文字行，不用矫正')
      w = await dewarpData(page)
      assert(!w.status && w.noteTone === 'warn' && (await editData(page)).afterVersion === '新版本 v2（修图）：纠斜 −2°', `测不出：${JSON.stringify(w)}`)
      await page.screenshot({ path: `${OUT}/m14-edit-dewarp-none.png` })
      console.log('  ✓ "自动"测不出：提示"没找到弯曲的文字行，不用矫正"，不开')

      // 再自动、保存：edit_ops 带网格；再打开显示"已拉直（自动）"，不能再存。
      await page.evaluate((fid) => delete window.__mockBatch.cfg.dewarps[fid], p.file_id)
      await clickIn(page, 'edit-dewarp-auto')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-dewarp-status][data-state=on]', { timeout: 8000 })
      await waitEdit(page, p.file_id, { version: 1 })
      const grid = (await editCalls(page, 'imageedit_preview')).at(-1).settings.dewarp
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p.file_id, { version: 2 })
      const v2 = (await snapshotsOf(ctx, p.file_id)).at(-1)
      const st = v2.edit_ops?.settings
      // server 存的是 jsonb（键的顺序会变）：按值比。
      const sameGrid = st?.dewarp?.cols === grid.cols && st.dewarp.rows === grid.rows && st.dewarp.dy.join() === grid.dy.join()
      assert(v2.snapshot_type === 'edit' && st?.deskew?.angle === -2 && sameGrid, `v2 的 edit_ops：${JSON.stringify(v2.edit_ops).slice(0, 300)}`)
      w = await dewarpData(page)
      d = await editData(page)
      assert(w.status === '已拉直（自动）' && w.state === 'on' && d.saveDisabled === true && !d.dirty, `再打开：${JSON.stringify(w)} ${d.saveDisabled}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=versions]')
      const top = await page.$eval('[data-testid=edit-version]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(top.includes('修图：纠斜 −2°、弯曲矫正'), `版本页签的摘要：${top}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-tab][data-tab=adjust]')
      console.log('  ✓ 再自动、保存：v2 的 edit_ops 带同一张网格，再打开写"已拉直（自动）"、参数没变不能保存，版本页签写"弯曲矫正"')
      // 清除：关掉，可以保存；放弃，停在保存过的这一页上截图。
      await clickIn(page, 'edit-dewarp-clear')
      await waitEdit(page, p.file_id, { version: 2 })
      d = await editData(page)
      assert(!(await dewarpData(page)).status && d.dirty === 'true' && d.afterVersion === '新版本 v3（修图）：纠斜 −2°', `清除：${d.afterVersion}`)
      await clickIn(page, 'edit-close')
      await confirmAlert(page, '放弃修改')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 2 })
      console.log('  ✓ "清除"关掉弯曲矫正（可以保存）')

      // 转了方向（300 毫秒后要重测）马上关窗、放弃修改：窗口卸载后不再有桥调用（不重测、不取预览）。
      const nCalls = await page.evaluate(() => window.__shell.calls.length)
      const closing = await page.evaluate(async () => {
        const t0 = performance.now()
        const frame = () => new Promise((r) => requestAnimationFrame(r))
        document.querySelector('[data-testid=image-edit] [data-testid=edit-rotate-right]').click()
        await frame()
        document.querySelector('[data-testid=image-edit] [data-testid=edit-close]').click()
        let ok = null
        for (let i = 0; i < 30 && !ok; i++) {
          await frame()
          ok = [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === '放弃修改')
        }
        ok?.click()
        for (let i = 0; i < 30 && document.querySelector('[data-testid=image-edit]'); i++) await frame()
        return { ms: Math.round(performance.now() - t0), closed: !document.querySelector('[data-testid=image-edit]') }
      })
      assert(closing.closed && closing.ms < 300, `转了方向后 300 毫秒内关掉窗口：${JSON.stringify(closing)}`)
      await sleep(1200)
      const late = await page.evaluate((n) => window.__shell.calls.slice(n).map((c) => c.cmd), nCalls)
      assert(!late.some((c) => c.startsWith('imageedit_')), `关窗后还有桥调用：${late.join('、')}`)
      console.log(`  ✓ 转了方向后 ${closing.ms} 毫秒关窗：卸载后不再重测、不再取预览（1.2 秒内没有 imageedit_* 调用）`)
    },
  },
  {
    name: 'm14-edit-more',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const p = ctx.P(18)
      await openFolder(page, ctx.folder.id)
      await rightClickFile(page, p.file_id)
      await page.click('[data-testid=context-menu] [data-testid=menu-edit-image]')
      await waitEdit(page, p.file_id, { version: 1 })
      let m = await moreData(page)
      assert(!m.spine.on && !m.sharpen.on && !m.sharpenLevel, `书脊阴影、锐化默认关：${JSON.stringify(m)}`)
      assert(m.spineNote === '书页靠书脊发暗的一条提亮；没有阴影的页不变' && m.sharpenNote === '字边更清楚，会改变原貌，需要时再开', `说明：${m.spineNote} / ${m.sharpenNote}`)
      const groups = await page.$$eval('[data-testid=image-edit] .grp', (els) => els.map((g) => [...g.querySelectorAll('[data-testid=edit-spine], [data-testid=edit-clean-op], [data-testid=edit-gray], [data-testid=edit-sharpen]')].map((e) => e.dataset.op ?? e.dataset.testid.replace('edit-', '')).join(',')))
      assert(groups.includes('spine,despeckle,whiten') && groups.includes('gray,sharpen,binarize'), `书脊阴影在去噪点上面、锐化在灰度和二值化之间：${JSON.stringify(groups)}`)

      // 书脊阴影、锐化（开关默认小，点档换）。
      await page.click('[data-testid=image-edit] [data-testid=edit-spine]')
      await waitEdit(page, p.file_id, { version: 1 })
      await page.click('[data-testid=image-edit] [data-testid=edit-sharpen]')
      await waitEdit(page, p.file_id, { version: 1 })
      let last = (await editCalls(page, 'imageedit_preview')).at(-1)
      assert(last.settings.spine === true && last.settings.sharpen === 'small', `预览的参数：${JSON.stringify(last.settings)}`)
      await page.click('[data-testid=image-edit] [data-testid=edit-sharpen-level][data-level=large]')
      await waitEdit(page, p.file_id, { version: 1 })
      assert((await editCalls(page, 'imageedit_preview')).at(-1).settings.sharpen === 'large', '锐化换成大')
      await page.click('[data-testid=image-edit] [data-testid=edit-sharpen-level][data-level=small]')
      await waitEdit(page, p.file_id, { version: 1 })
      m = await moreData(page)
      let d = await editData(page)
      assert(m.spine.on && m.sharpen.on && m.sharpenLevel === 'small' && d.afterVersion === '新版本 v2（修图）：书脊阴影、锐化 小', `书脊阴影、锐化：${JSON.stringify(m)} ${d.afterVersion}`)
      assert(d.afterFormat.startsWith('格式：PNG（和原图一样，无损） · DPI 保持 200'), `格式：${d.afterFormat}`)
      await page.screenshot({ path: `${OUT}/m14-edit-spine-sharpen.png` })
      console.log('  ✓ 书脊阴影（开关）、锐化（开关默认小，点档换大再换回小）：预览带 spine、sharpen，摘要"书脊阴影、锐化 小"')

      // 二值化：保存后写 TIFF G4。
      await page.click('[data-testid=image-edit] [data-testid=edit-clean-op][data-op=binarize]')
      await waitEdit(page, p.file_id, { version: 1 })
      d = await editData(page)
      assert(d.afterFormat.startsWith('格式：TIFF（G4 压缩，黑白 1 位） · DPI 保持 200'), `黑白存 TIFF G4：${d.afterFormat}`)
      assert(d.afterVersion === '新版本 v2（修图）：书脊阴影、锐化 小、二值化（自动阈值）', `摘要：${d.afterVersion}`)
      await page.$eval('[data-testid=image-edit] [data-testid=edit-after]', (el) => el.scrollIntoView({ block: 'end' }))
      await sleep(150)
      await page.screenshot({ path: `${OUT}/m14-edit-tiff-g4.png` })
      console.log(`  ✓ 二值化：保存后"${d.afterFormat}"`)

      // 擦除框键盘删：最后拖出的选中，Delete 删；点过的选中，Backspace 删；焦点在滑块里不删。
      await clickIn(page, 'edit-erase-toggle')
      await page.waitForSelector('[data-testid=image-edit] [data-testid=edit-stage][data-erasing=true]', { timeout: 5000 })
      await waitEdit(page, p.file_id, { version: 1 })
      await dragCrop(page, 0.15, 0.12, 0.4, 0.2)
      await waitBoxes(page, 1)
      await dragCrop(page, 0.55, 0.55, 0.8, 0.65)
      await waitBoxes(page, 2)
      await dragCrop(page, 0.2, 0.78, 0.32, 0.86)
      await waitBoxes(page, 3)
      let e = await eraseData(page)
      assert(e.boxes.map((b) => b.selected).join() === 'false,false,true', `刚拖出的框选中：${JSON.stringify(e.boxes)}`)
      const kept = e.boxes[1]
      await page.keyboard.press('Delete')
      await waitBoxes(page, 2)
      e = await eraseData(page)
      assert(e.boxes.every((b) => !b.selected) && e.hint.includes('已框 2 处'), `Delete 删掉选中的（第 3 个）：${JSON.stringify(e.boxes)}`)
      const b0 = e.boxes[0]
      const at = await stagePoint(page, b0.x + b0.w / 2, b0.y + b0.h / 2)
      await page.mouse.click(at.x, at.y)
      await page.waitForSelector('[data-testid=image-edit] [data-testid=erase-box][data-index="0"][data-selected=true]', { timeout: 3000 })
      await page.screenshot({ path: `${OUT}/m14-edit-erase-delete.png` })
      // 动过滑块（焦点停在滑块上），再点框：点图不转移焦点，Backspace 照样删点过的框。
      const brightSel = '[data-testid=image-edit] [data-testid=edit-adjust][data-op=brightness]'
      await page.focus(brightSel)
      await page.keyboard.press('ArrowRight')
      await page.keyboard.press('ArrowLeft')
      await page.mouse.click(at.x, at.y)
      await page.waitForSelector('[data-testid=image-edit] [data-testid=erase-box][data-index="0"][data-selected=true]', { timeout: 3000 })
      assert(await page.$eval(brightSel, (el) => document.activeElement === el), '点框后焦点还在滑块上')
      await page.keyboard.press('Backspace')
      await waitBoxes(page, 1)
      assert((await colorData(page)).brightness === '0', 'Backspace 不改滑块')
      e = await eraseData(page)
      assert(e.boxes[0].x === kept.x && e.boxes[0].y === kept.y && e.boxes[0].w === kept.w, `Backspace 删掉点过的（第 1 个），剩下第 2 个：${JSON.stringify(e.boxes)}`)
      // 删完同点 ×：没有选中的时按键不删。
      await page.keyboard.press('Delete')
      await sleep(300)
      assert((await eraseData(page)).boxes.length === 1, '没有选中的框时按 Delete 不删')
      d = await editData(page)
      assert(d.afterVersion === '新版本 v2（修图）：擦除 1 处、书脊阴影、锐化 小、二值化（自动阈值）', `摘要：${d.afterVersion}`)
      console.log('  ✓ 擦除框：刚拖出的选中，Delete 删；动过滑块（焦点在滑块上）再点框，Backspace 照样删；没有选中时不删；摘要"擦除 1 处"')

      // 保存：edit_ops 带 spine、sharpen、erase、binarize；再打开显示上次的参数。
      await clickIn(page, 'edit-erase-toggle')
      await waitEdit(page, p.file_id, { version: 1 })
      await clickIn(page, 'edit-save')
      await page.waitForSelector('[data-testid=image-edit][data-save=done]', { timeout: 15000 })
      await waitEdit(page, p.file_id, { version: 2 })
      const v2 = (await snapshotsOf(ctx, p.file_id)).at(-1)
      const st = v2.edit_ops?.settings
      assert(st?.spine === true && st.sharpen === 'small' && st.erase?.length === 1 && st.binarize?.threshold === 0 && !('dewarp' in st), `v2 的 edit_ops：${JSON.stringify(v2.edit_ops)}`)
      m = await moreData(page)
      d = await editData(page)
      assert(m.spine.on && m.sharpenLevel === 'small' && d.saveDisabled === true && d.afterVersion === '新版本 v3（修图）：擦除 1 处、书脊阴影、锐化 小、二值化（自动阈值）', `再显示上次的参数：${d.afterVersion}`)
      assert(!Object.keys(m.bwNotes).length && !m.spine.disabled && !m.sharpen.disabled, `灰度原图上书脊阴影、锐化照常：${JSON.stringify(m)}`)
      console.log('  ✓ 保存：v2 的 edit_ops 带 spine、sharpen small、1 个擦除框、二值化，再显示上次的参数')

      // 下一页 P_19 是 1 位黑白的原图：书脊阴影、背景白化、锐化和灰度一样不能开（行里写明），去噪点、二值化照常。
      const bw = ctx.P(19)
      await clickIn(page, 'edit-next')
      await waitEdit(page, bw.file_id, { version: 1 })
      m = await moreData(page)
      let cl = await cleanData(page)
      const c = await colorData(page)
      d = await editData(page)
      const BW = '原图是黑白的'
      assert(m.spine.disabled && m.sharpen.disabled && cl.ops.whiten.disabled && c.gray.disabled, `1 位黑白原图上不能开：${JSON.stringify({ m, ops: cl.ops, gray: c.gray })}`)
      assert(m.bwNotes.spine === BW && m.bwNotes.whiten === BW && m.bwNotes.sharpen === BW && c.grayNote === '原图不是彩色的', `行里写明：${JSON.stringify(m.bwNotes)} ${c.grayNote}`)
      assert(!cl.ops.despeckle.disabled && !cl.ops.binarize.disabled, `去噪点、二值化照常：${JSON.stringify(cl.ops)}`)
      assert(d.afterFormat.startsWith('格式：TIFF（G4 压缩，黑白 1 位）'), `黑白原图存 TIFF G4：${d.afterFormat}`)
      const nPv = (await editCalls(page, 'imageedit_preview')).length
      await page.click('[data-testid=image-edit] [data-testid=edit-spine]')
      await page.click('[data-testid=image-edit] [data-testid=edit-sharpen]')
      await page.click('[data-testid=image-edit] [data-testid=edit-clean-op][data-op=whiten]')
      await sleep(400)
      d = await editData(page)
      assert(!d.dirty && (await editCalls(page, 'imageedit_preview')).length === nPv, `点了也不开：${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m14-edit-bw.png` })
      console.log('  ✓ 1 位黑白原图（P_19）：书脊阴影、背景白化、锐化禁用，写"原图是黑白的"（灰度"原图不是彩色的"），点了不开；去噪点、二值化照常')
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
