// 处理记录和版本对比（M22-2，requirements 5.12"处理记录和版本对比"、5.8"对比"；Mockup doclite-version-compare.html 第 2 版）的截图和断言。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=<管理员密码> npm run screenshots -- --spec scripts/shots/m22-compare.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式）。修图和版本对比的桥命令不在页面里模拟：经 devshell 走客户端的真实现（scripts/lib/wails-mock.mjs 的
// installImageOpsBridge → POST /__devshell/invoke；imageops_history、imageops_compare、imageops_diff 是 M22-2a 的客户端代码），截图时的
// 能力列表里有 imageops5（最后一张关掉它，看旧客户端的样子）。要先有 `npm run seed` 的 DEMO-A 和演示账号（demo_scanner、demo_manager、
// demo_reviewer，密码 demo123456）。脚本在 DEMO-A 根下建「截图验证 M22-2 对比 <时间>」传 3 页（scripts/lib/skewed-page.mjs 扫歪了、
// 带黑边的彩色页，自动纠斜、去黑边测得出东西），修出版本都用 devshell 的 imageops_save（和编辑器"完成"同一条路，edit_ops 里有 steps）：
// - A：v1 上传；v2 自动纠斜 + 去黑边 + 擦除 2 处（擦在字上）；v3 去底色；v4 恢复成 v2。编辑器的历史版本、对比、差异、看原图用它。
// - B：分给审核员；v2 自动纠斜 + 去黑边 + 擦除（待审，修过的页）。
// - C：分给审核员，驳回（倾斜），重扫一张（另一次扫描，不是同一张原图）。
// 跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
//
// 截图（docs/screenshots/m22/，或 --out）：
// - m22-history：编辑器的历史版本：每版下面写那一次的几步（v4"恢复为 v2"列的是 v2 的几步，v3 去底色，v1 上传的扫描件）；指着"擦除"
//   在中间的图上亮出两个框（m22-history-hover），点一下放大过去；点 v3 看它；v2 的"对比"在编辑器里打开对比（v1 → v2），返回"‹ 编辑器"。
// - m22-compare-modes：对比的四种看法里的三种：并排（两边同步，中心按换算对上，1 个原图像素一样大；右边画擦除框、左边画裁掉的斜线、
//   虚线的擦除框；指着一步亮出、点一下放大；"显示位置"开关）、滑动（拖中间的线，左边那版按 transform 转角对齐）、洋葱皮（滑杆、V 切换；
//   滚轮放大后仍按换算叠准）。
// - m22-diff：差异：算的时候"正在算差异…"；图例"多了 n · 少了 n"、编号的框；"下一处 / 上一处"一处处放大过去，上面一行写"第 i 处 · 少了 ·
//   可能是：擦除（v2）"；"整页的、摆正裁边的不标"列自动纠斜、去黑边；同一对只算一次；换成 v2 → v3（去底色）列在"不标"里。
// - m22-review-edited：审核台修过的页（B）：小条"修过 比上一版：…"；按 C 是 v1 → v2 的对比（并排）；在洋葱皮里按 A 先切回并排、
//   提示"当前版完整显示时才能通过，再按一次 A"，没有提交；再按一次 A 通过的是 v2。
// - m22-review-rescan：第 2 轮的重扫页（C）：按 C 默认并排，处理记录写不是同一张原图；差异置灰（"两次扫描对不齐，不能算差异"）；
//   洋葱皮里拖动图、转角度手动对齐（换算跟着变），"还原"回去；Esc 退出对比。
// - m22-files-compare：文件目录"看原图"的工具栏"版本历史"（m22-files-viewer，M22-6 前叫"对比上一版"）是同一个对比（v3 → v4，v4 写
//   "恢复为 v2"）；上面一行换成 v1 → v4（m22-files-compare-v1-v4），时间线从 v1（对比起点）到 v4（当前）；工具栏只有"退出对比"。
// - m22-files-detail（M22-6）：文件目录 ⓘ 详情栏：C 的"版本和审核"（v2 待审、v1 驳回 · 倾斜，m22-files-detail-rescan）；A 的 4 版、
//   "技术信息 ▸"展开（file_id、存储 key，m22-files-detail-tech）、"各版本的存储信息"打开快照对话框；v1 的"和当前对比"在看原图里打开 v1 → v4，
//   "版本历史 ›"打开 v3 → v4。
// M22-6 起处理记录是小卡片加时间线：几张对比都核对时间线的版本（第一个"对比起点"、最后一个"当前"）、"人 · 时间"写短的（今年的不写年份），
// 小卡片"改了 n 步"、重扫的"重扫"和灰底小条；审核台的重扫页进对比时详情栏自动收起、ⓘ 能打开、退出恢复（m22-review-rescan-compare、
// m22-review-rescan-detail）；修过的页的对比另存 m22-review-edited-compare。
// - m22-old-client：客户端没有 imageops5：看原图的对比照旧是"左右并排 / 同位切换"，不问 imageops_compare；历史版本不写几步、没有"对比"。

import {
  assert,
  BASE,
  baseContext,
  click,
  IDLE,
  ONLY,
  OUT as OUT_ARG,
  REV,
  SCANNER,
  shellInit,
  skewedBytes,
  sleep,
  snapshotsOf,
  stamp,
  text,
  uploadPage,
  waitCanvas,
  waitToast,
  opsCalls,
  demoPassword,
} from '../lib/imageops-shots.mjs'
import { BEFORE_IMAGEOPS5, resetDevshellBridge } from '../lib/wails-mock.mjs'

const OUT = process.argv.includes('--out') ? OUT_ARG : '../docs/screenshots/m22'

let ctxPromise = null
let temp = null

/** 页面之外调 devshell 的修图桥（用 call 那个账号的会话；和页面里的桥是同一个实现）。 */
async function devshell(call, cmd, args) {
  const res = await fetch(`${BASE}/__devshell/invoke`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: call.cookie() },
    body: JSON.stringify({ cmd, args }),
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(`devshell ${cmd} → ${res.status} ${data?.code ?? ''} ${data?.message ?? ''}`)
  return data
}

/** 像编辑器的"完成"一样存一版（imageops_save：合成、生成、上传，edit_ops 里有 steps）。 */
async function save(call, fileId, expectedVersionNo, ops) {
  const out = await devshell(call, 'imageops_save', { fileId, expectedVersionNo, ops })
  if (out?.error) throw new Error(`imageops_save v${expectedVersionNo}：${out.error.status} ${out.error.code} ${out.error.message}`)
  if (!out?.changed || !out.result) throw new Error(`imageops_save v${expectedVersionNo} 没有出新版本：${JSON.stringify(out)}`)
  return out.result
}

/** 擦在字上的两个框（纠斜、去黑边之后的图上的全尺寸像素；合成页约 1066 × 1508）。 */
const ERASE = [
  { x: 300, y: 420, w: 240, h: 60 },
  { x: 560, y: 980, w: 200, h: 60 },
]
const FIX = [{ type: 'deskew' }, { type: 'crop_auto', mode: 'cut' }, { type: 'erase', boxes: ERASE }]

function context() {
  ctxPromise ??= (async () => {
    await resetDevshellBridge(BASE)
    const ctx = await baseContext()
    const name = `截图验证 M22-2 对比 ${stamp()}`
    const top = await ctx.admin('POST', '/api/folders', { parent_id: ctx.project.root_folder_id, folder_name: name, remark: 'M22-2 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name }
    const seed = `M22-2 ${stamp()} ${Math.random()}`
    const files = {}
    for (const [key, angle] of [
      ['A', -3],
      ['B', 2],
      ['C', -2],
    ]) {
      const res = await uploadPage(ctx.scanner, top.id, `${key}.jpg`, skewedBytes(`${seed}#${key}`, angle))
      files[key] = { file_id: res.file_id, file_name: res.file_name }
    }
    const A = files.A.file_id
    const B = files.B.file_id
    const C = files.C.file_id
    // A：v2 纠斜 + 去黑边 + 擦除，v3 去底色，v4 恢复成 v2。
    await save(ctx.scanner, A, 1, FIX)
    await save(ctx.scanner, A, 2, [{ type: 'whiten', level: 'medium' }])
    const a = await snapshotsOf(ctx, A)
    await ctx.scanner('POST', `/api/files/${A}/restore`, { snapshot_id: a[1].snapshot_id, expected_version_no: 3 })
    // B、C 分给审核员；B 修过（待审）；C 驳回后重扫。
    await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.reviewer.id, file_ids: [B, C] })
    await save(ctx.scanner, B, 1, FIX)
    await ctx.rev('POST', `/api/files/${C}/review`, { result: 'rejected', reject_reasons: ['skew'] })
    const re = skewedBytes(`${seed}#C2`, 1)
    const form = new FormData()
    form.append('file_name', 'C.jpg')
    form.append('cover', new Blob([re.cover], { type: 'image/jpeg' }), 'cover.jpg')
    form.append('file', new Blob([re.data], { type: re.type }), 'page.jpg')
    await ctx.scanner('POST', `/api/files/${C}/rescan`, form)
    const c = (await ctx.admin('GET', `/api/folders/${top.id}/children`)).files.find((x) => x.file_id === C)
    if (c.review_status === 'unassigned') {
      await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.reviewer.id, file_ids: [C] })
    }
    const snaps = { A: await snapshotsOf(ctx, A), B: await snapshotsOf(ctx, B), C: await snapshotsOf(ctx, C) }
    assert(snaps.A.length === 4 && snaps.B.length === 2 && snaps.C.length === 2, `版本数：A ${snaps.A.length}、B ${snaps.B.length}、C ${snaps.C.length}`)
    assert(Array.isArray(snaps.A[1].edit_ops?.steps), `v2 的 edit_ops 里有 steps：${JSON.stringify(snaps.A[1].edit_ops)}`)
    console.log(`  建了「${name}」：A 4 版（纠斜去黑边擦除、去底色、恢复成 v2），B 修过待审，C 驳回后重扫`)
    return { ...ctx, top, files, F: (k) => files[k], snaps }
  })()
  return ctxPromise
}

async function dropTemp() {
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise.catch(() => null)
  if (ctx) await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  console.log(`  已删除临时文件夹「${temp.name}」`)
  temp = null
}

// ---------- 页面上的操作 ----------

async function openFiles(page) {
  const ctx = await context()
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/files?folder=${ctx.top.id}`, { waitUntil: IDLE })
  await page.waitForSelector(`[data-file-id="${ctx.F('A').file_id}"]`, { timeout: 20000 })
  await sleep(300)
  return ctx
}

/** /files 右键 A →"修图…"，进历史版本。 */
async function openVersions(page) {
  const ctx = await openFiles(page)
  const fid = ctx.F('A').file_id
  await page.click(`[data-file-id="${fid}"]`, { button: 'right' })
  await click(page, '[data-testid=menu-edit-image]')
  await page.waitForFunction((f) => document.querySelector('[data-testid=image-editor]')?.dataset.fileId === f, { timeout: 15000, polling: 50 }, fid)
  await waitCanvas(page)
  // 各版本取回来之前"历史版本"是灰的（点了没反应）。
  await click(page, '[data-testid=ops-versions]:not([disabled])')
  await page.waitForSelector('[data-testid=ops-panel][data-pane=versions] [data-testid=edit-version]', { timeout: 10000 })
  return ctx
}

/** 历史版本里的各版：{v, expanded, head, summary, steps: [{type, text}]}。 */
function versionsData(page) {
  return page.$$eval('[data-testid=edit-version]', (els) =>
    els.map((el) => ({
      v: el.dataset.version,
      expanded: el.dataset.expanded === 'true',
      head: el.querySelector('span')?.textContent.trim(),
      summary: el.querySelector('[data-testid=edit-version-steps]')?.textContent.trim() ?? null,
      steps: [...el.querySelectorAll('[data-testid=edit-step]')].map((s) => ({ type: s.dataset.type, text: s.textContent.replace(/\s+/g, ' ').trim() })),
    })),
  )
}

/** 编辑器的历史版本里点第 n 版的"对比"，等对齐信息到。 */
async function compareInEditor(page, versionNo) {
  await click(page, `[data-testid=edit-version][data-version="${versionNo}"] [data-testid=edit-version-compare]`)
  await page.waitForSelector('[data-testid=edit-compare] [data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
  await waitPanes(page)
}

/** 等对比的两侧原图都画出来。 */
async function waitPanes(page, timeout = 60000) {
  await page.waitForFunction(
    () => {
      const v = [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')]
      return v.length === 2 && v.every((x) => x.dataset.state === 'ready')
    },
    { timeout, polling: 100 },
  )
  await sleep(700)
}

function compareData(page) {
  return page.evaluate(() => {
    const vc = document.querySelector('[data-testid=version-compare]')
    const root = document.querySelector('[data-testid=compare-viewer]')
    const pane = (side) => document.querySelector(`[data-testid=compare-pane][data-side=${side}] [data-testid=image-viewer]`)
    const side = (el) =>
      el && {
        center: el.dataset.viewCenter.split(',').map(Number),
        zoom: Number(el.dataset.viewZoom),
        rotation: Number(el.dataset.rotation),
        width: el.getBoundingClientRect().width,
        sid: el.dataset.snapshotId,
      }
    return {
      ...(vc?.dataset ?? {}),
      viewerMode: root?.dataset.mode,
      align: root?.dataset.aligned ? root.dataset.aligned.split(',').map(Number) : null,
      swipe: root?.dataset.swipe ?? null,
      opacity: root?.dataset.opacity ?? null,
      left: side(pane('left')),
      right: side(pane('right')),
      tag: document.querySelector('[data-testid=compare-tag]')?.textContent.replace(/\s+/g, ' ').trim() ?? null,
      bar: document.querySelector('[data-testid=compare-bar]')?.textContent.replace(/\s+/g, ' ').trim() ?? null,
      caption: document.querySelector('[data-testid=compare-steps-caption]')?.textContent.trim() ?? null,
      summary: document.querySelector('[data-testid=compare-summary]')?.textContent.replace(/\s+/g, ' ').trim() ?? null,
      pill: document.querySelector('[data-testid=compare-summary]')?.dataset.pill ?? null,
      labels: [...document.querySelectorAll('[data-testid=compare-pane]')].map((p) => ({
        side: p.dataset.side,
        text: p.querySelector('[data-testid=compare-label]')?.textContent.replace(/\s+/g, ' ').trim() ?? '',
      })),
      back: document.querySelector('[data-testid=compare-back]')?.textContent.trim() ?? null,
      versions: [...document.querySelectorAll('[data-testid=compare-version]')].map((el) => ({
        v: el.dataset.version,
        text: el.textContent.replace(/\s+/g, ' ').trim(),
        start: el.dataset.start === 'true',
        current: !!el.querySelector('[data-testid=compare-current]'),
        who: el.querySelector('[data-testid=compare-who]')?.textContent.trim() ?? null,
        whoTitle: el.querySelector('[data-testid=compare-who]')?.getAttribute('title') ?? null,
        noSteps: el.querySelector('[data-testid=compare-no-steps]')?.textContent.trim() ?? null,
        steps: [...el.querySelectorAll('[data-testid=compare-step]')].map((s) => ({ key: s.dataset.key, type: s.dataset.type, marks: Number(s.dataset.marks) })),
      })),
      marks: Object.fromEntries(
        ['left', 'right'].map((s) => [
          s,
          [...document.querySelectorAll(`[data-testid=compare-pane][data-side=${s}] [data-testid=mark-shape]`)].map((m) => ({ kind: m.dataset.kind, tone: m.dataset.tone, emphasis: m.dataset.emphasis })),
        ]),
      ),
    }
  })
}

/** 今年的时间写 MM-DD HH:mm（M22-6），悬停提示里是带年份的完整时间。 */
const SHORT_TIME = /\d{2}-\d{2} \d{2}:\d{2}$/
const FULL_TIME = /\d{4}-\d{2}-\d{2} \d{2}:\d{2}/

/** 处理记录的时间线（M22-6）：版本号依次是 want，第一个是对比起点，最后一个标"当前"（lastCurrent 时），人 · 时间写短的。 */
function checkTimeline(d, want, label, lastCurrent = true) {
  const vs = d.versions
  assert(vs.map((v) => v.v).join() === want, `${label}：时间线的版本 ${vs.map((v) => v.v).join()}，应为 ${want}`)
  assert(vs[0].start && vs.slice(1).every((v) => !v.start), `${label}：只有第一版标"对比起点"：${JSON.stringify(vs.map((v) => [v.v, v.start]))}`)
  if (lastCurrent) assert(vs.at(-1).current && vs.slice(0, -1).every((v) => !v.current), `${label}：最后一版标"当前"`)
  for (const v of vs) {
    assert(SHORT_TIME.test(v.who ?? '') && FULL_TIME.test(v.whoTitle ?? ''), `${label}：v${v.v} 的"人 · 时间"写短的、悬停看完整的：${v.who} / ${v.whoTitle}`)
  }
}

/**
 * 两侧按换算联动（放大到原图像素也叠得准）：左边中心换过去 = 右边中心（差不到 1 个像素）；1 个左边像素在屏幕上 = scale 个右边像素；
 * 叠着时左边多转 transform 的转角，并排时两边转角一样。wl、wr 是两版全尺寸的宽。
 */
function checkLinked(d, wl, wr, label) {
  const [a, b, c, dd, e, f] = d.align
  const xl = d.left.center[0] * wl
  const yl = d.left.center[1] * wl
  const xr = d.right.center[0] * wr
  const yr = d.right.center[1] * wr
  const ex = a * xl + c * yl + e
  const ey = b * xl + dd * yl + f
  const k = Math.hypot(a, b)
  const sl = (d.left.zoom * d.left.width) / wl
  const sr = (d.right.zoom * d.right.width) / wr
  assert(Math.hypot(ex - xr, ey - yr) < 1.5, `${label}：左边中心换过去 (${ex.toFixed(1)}, ${ey.toFixed(1)})，右边中心 (${xr.toFixed(1)}, ${yr.toFixed(1)})`)
  assert(Math.abs(sl / (k * sr) - 1) < 0.005, `${label}：1 个像素的长度 左 ${sl.toFixed(4)}、右 ${sr.toFixed(4)}、scale ${k.toFixed(4)}`)
  const theta = (Math.atan2(b, a) * 180) / Math.PI
  const norm = (x) => ((Math.round(x) % 360) + 360) % 360
  const want = d.viewerMode === 'side' ? norm(d.right.rotation) : norm(d.right.rotation + theta)
  const diff = Math.abs(norm(d.left.rotation) - want)
  assert(diff <= 1 || diff >= 359, `${label}：转角 左 ${d.left.rotation}、右 ${d.right.rotation}、transform ${theta.toFixed(2)}°（${d.viewerMode}）`)
  return { dx: ex - xr, dy: ey - yr, theta }
}

/** 对比上面一行选一版（side：left、right），等那一侧换成它、对齐信息到、两侧画出来。 */
async function pick(page, side, sid) {
  await page.select(`[data-testid=compare-pick-${side}]`, sid)
  await page.waitForFunction(
    (s, id) => document.querySelector(`[data-testid=compare-pane][data-side=${s}] [data-testid=image-viewer]`)?.dataset.snapshotId === id,
    { timeout: 15000 },
    side,
    sid,
  )
  await page.waitForSelector('[data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
  await waitPanes(page)
}

async function setMode(page, mode) {
  await click(page, `[data-testid=compare-mode-${mode}]`)
  await page.waitForSelector(`[data-testid=version-compare][data-mode=${mode}]`, { timeout: 5000 })
  await sleep(800)
}

/** 在一块地方的中间滚轮放大几下。 */
async function wheelZoom(page, sel, times = 4) {
  const r = await page.$eval(sel, (el) => {
    const b = el.getBoundingClientRect()
    return { x: b.left + b.width / 2, y: b.top + b.height / 2 }
  })
  await page.mouse.move(r.x, r.y)
  for (let i = 0; i < times; i++) {
    await page.mouse.wheel({ deltaY: -240 })
    await sleep(120)
  }
  await sleep(900)
}

const key = async (page, k) => {
  await page.keyboard.press(k)
  await sleep(200)
}

const shell = (name, user, prepare, extra = {}) => ({
  name,
  path: extra.path ?? '/files',
  shell: true,
  waitUntil: IDLE,
  init: async (page) => shellInit(page, await context(), user, extra.init),
  prepare,
})

// ---------- 审核台 ----------

async function openReview(page) {
  const ctx = await context()
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/review?folder=${ctx.top.id}`, { waitUntil: IDLE })
  await page.waitForSelector('[data-testid=review-page][data-list=ready]', { timeout: 20000 })
  return ctx
}

async function reviewGo(page, fileId) {
  if ((await page.$eval('[data-testid=review-page]', (e) => e.dataset.current)) !== fileId) {
    await click(page, `[data-testid=review-row][data-file-id="${fileId}"]`)
  }
  await page.waitForFunction((f) => document.querySelector('[data-testid=review-page]')?.dataset.current === f, { timeout: 10000 }, fileId)
  await page.waitForSelector('[data-testid=review-page][data-seen=original]', { timeout: 60000 })
  await sleep(500)
}

async function reviewStatus(ctx, fileId) {
  return (await ctx.mgr('GET', `/api/files/${fileId}/reviews`)).review_status
}

const shots = [
  shell('m22-history', SCANNER, async (page) => {
    const ctx = await openVersions(page)
    await page.waitForSelector('[data-testid=edit-version][data-version="4"][data-expanded=true] [data-testid=edit-step]', { timeout: 15000 })
    let list = await versionsData(page)
    const byV = Object.fromEntries(list.map((x) => [x.v, x]))
    assert(byV['4'].head.includes('恢复为 v2') && byV['4'].steps.map((s) => s.type).join() === 'deskew,crop_auto,erase', `v4 恢复成 v2，列的是 v2 的几步：${JSON.stringify(byV['4'])}`)
    assert(/自动纠斜[−-]?\d+\.\d°/.test(byV['4'].steps[0].text.replace(/\s/g, '')), `纠斜写角度（一位小数）：${byV['4'].steps[0].text}`)
    assert(byV['4'].steps[2].text.includes('擦除') && byV['4'].steps[2].text.includes('2 处'), `擦除 2 处：${byV['4'].steps[2].text}`)
    assert(byV['3'].summary?.includes('去底色') && byV['2'].summary?.includes('擦除') && byV['1'].summary === '上传的扫描件', `没展开的写一句：${JSON.stringify(list.map((x) => [x.v, x.summary]))}`)
    // 页面会再问（换版本、保存后），最后一次可能还没回来：取最后一次回来了的。
    const h = (await opsCalls(page, 'imageops_history')).filter((x) => x.result).at(-1)
    assert(h?.result?.versions?.length === 4 && h.result.versions[1].inferred === false, `imageops_history：${JSON.stringify(h?.result ?? h?.error)}`)
    console.log(`  ✓ 历史版本：每版写几步（v4「${byV['4'].steps.map((s) => s.text).join(' / ')}」，v3「${byV['3'].summary}」，v1「${byV['1'].summary}」）`)

    // 指着"擦除"：中间的图上亮出两个框（imageops_compare(v3, v4) 的 right marks）。
    const step = '[data-testid=edit-version][data-version="4"] [data-testid=edit-step][data-type=erase]'
    await page.hover(step)
    await page.waitForSelector('[data-testid=edit-marks] [data-testid=mark-shape]', { timeout: 10000 })
    const shapes = await page.$$eval('[data-testid=edit-marks] [data-testid=mark-shape]', (els) => els.map((e) => ({ kind: e.dataset.kind, tone: e.dataset.tone, emphasis: e.dataset.emphasis })))
    assert(shapes.length === 2 && shapes.every((s) => s.kind === 'box' && s.tone === 'blue' && s.emphasis === 'strong'), `擦除的两个框：${JSON.stringify(shapes)}`)
    const cmp = (await opsCalls(page, 'imageops_compare')).at(-1)
    assert(cmp?.args.left === ctx.snaps.A[2].snapshot_id && cmp.args.right === ctx.snaps.A[3].snapshot_id, `位置是这一版和它的上一版比的：${JSON.stringify(cmp?.args)}`)
    await page.screenshot({ path: `${OUT}/m22-history-hover.png` })
    const before = Number(await page.$eval('[data-testid=edit-stage]', (e) => e.dataset.scale))
    await page.click(step)
    await page.waitForFunction((s0) => Number(document.querySelector('[data-testid=edit-stage]')?.dataset.scale) > s0 * 1.4, { timeout: 5000, polling: 50 }, before)
    console.log('  ✓ 指着"擦除"在图上亮出两个框（蓝色），点一下放大过去')

    // 点 v3 在中间看它：展开换成 v3（去底色是整页的，没有位置）。
    await click(page, '[data-testid=edit-version][data-version="3"]')
    await page.waitForSelector('[data-testid=edit-version][data-version="3"][data-expanded=true] [data-testid=edit-step][data-type=whiten]', { timeout: 10000 })
    await page.hover('[data-testid=edit-version][data-version="3"] [data-testid=edit-step][data-type=whiten]')
    await sleep(800)
    assert(!(await page.$('[data-testid=edit-marks]')), '去底色（整页）没有位置')
    list = await versionsData(page)
    assert(list.find((x) => x.v === '3').steps[0].text.includes('中'), `去底色写档：${JSON.stringify(list.find((x) => x.v === '3'))}`)

    // v2 的"对比"：编辑器里打开 v1 → v2 的对比，返回"‹ 编辑器"。
    await compareInEditor(page, 2)
    const d = await compareData(page)
    assert(d.back === '编辑器' && d.mode === 'side' && d.geo === 'ready', `编辑器里的对比：${JSON.stringify({ back: d.back, mode: d.mode, geo: d.geo })}`)
    assert(d.left.sid === ctx.snaps.A[0].snapshot_id && d.right.sid === ctx.snaps.A[1].snapshot_id, '默认是它和它的上一版')
    checkTimeline(d, '1,2', '编辑器里的对比', false)
    assert(d.versions[1].steps.map((s) => s.type).join() === 'deskew,crop_auto,erase' && d.versions[0].steps.length === 0 && !d.versions[0].noSteps, `处理记录：${JSON.stringify(d.versions)}`)
    assert(/^v1 ?→ ?v2/.test(d.summary ?? '') && /^改了 \d+ 步$/.test(d.pill ?? '') && d.caption === '指着一步看它在图上哪里，点一下放大过去。', `小卡片：${d.summary}（${d.pill}）`)
    await page.screenshot({ path: `${OUT}/m22-history-compare.png` })
    await click(page, '[data-testid=compare-back]')
    await page.waitForFunction(() => !document.querySelector('[data-testid=edit-compare]') && document.querySelector('[data-testid=ops-panel]')?.dataset.pane === 'versions', { timeout: 5000 })
    console.log('  ✓ 点 v3 在中间看它（去底色是整页的，没有位置）；v2 的"对比"在编辑器里打开 v1 → v2，"‹ 编辑器"回到历史版本')
  }),

  shell('m22-compare-modes', SCANNER, async (page) => {
    const ctx = await openVersions(page)
    await compareInEditor(page, 2)
    const wl = ctx.snaps.A[0].width_px
    const wr = ctx.snaps.A[1].width_px
    let d = await compareData(page)
    assert(d.aligned === 'true' && d.align, `同一张原图修出来的，有换算：${JSON.stringify({ aligned: d.aligned, align: d.align })}`)
    const t = checkLinked(d, wl, wr, '并排')
    // 位置：右边 v2 上两个擦除框；左边 v1 上裁掉的部分（keep，斜线）和虚线的擦除框。
    assert(d.marks.right.filter((m) => m.kind === 'box').length === 2, `右边的擦除框：${JSON.stringify(d.marks.right)}`)
    assert(d.marks.left.some((m) => m.kind === 'keep'), `左边画裁掉的部分：${JSON.stringify(d.marks.left)}`)
    await page.screenshot({ path: `${OUT}/m22-compare-side.png` })
    console.log(`  ✓ 并排：按换算联动（转角 ${t.theta.toFixed(2)}°，中心差 ${Math.hypot(t.dx, t.dy).toFixed(2)} 像素），右边擦除框、左边裁掉的斜线`)

    // 指着一步亮出（别的变淡），点一下放大过去；"显示位置"关掉、打开。
    const erase = '[data-testid=compare-step][data-type=erase]'
    await page.hover(erase)
    await sleep(300)
    d = await compareData(page)
    assert(d.marks.right.some((m) => m.emphasis === 'strong') && d.marks.left.some((m) => m.emphasis === 'dim'), `指着擦除：${JSON.stringify(d.marks)}`)
    const z0 = d.right.zoom
    await page.click(erase)
    await sleep(1200)
    d = await compareData(page)
    assert(d.right.zoom > z0 * 1.4, `点一下放大过去：${z0} → ${d.right.zoom}`)
    checkLinked(d, wl, wr, '并排放大后')
    await page.screenshot({ path: `${OUT}/m22-compare-focus.png` })
    await click(page, '[data-testid=compare-show-marks]')
    await sleep(200)
    assert(!(await page.$('[data-testid=compare-pane] [data-testid=marks-layer]')), '关掉"显示位置"不画')
    await click(page, '[data-testid=compare-show-marks]')
    await page.waitForSelector('[data-testid=compare-pane] [data-testid=marks-layer]', { timeout: 3000 })
    await click(page, '[data-testid=compare-fit]')
    await sleep(900)
    console.log('  ✓ 指着一步亮出、别的变淡，点一下放大过去（两边一起）；"显示位置"可以关')

    // 滑动：拖中间的线；左边那版按转角叠在下面。
    await setMode(page, 'swipe')
    d = await compareData(page)
    checkLinked(d, wl, wr, '滑动')
    assert(d.tag?.includes('拖动') && d.marks.left.length === 0 && d.marks.right.length > 0, `滑动：${JSON.stringify({ tag: d.tag, marks: d.marks })}`)
    const hb = await (await page.$('[data-testid=compare-swipe-handle]')).boundingBox()
    const vb = await (await page.$('[data-testid=compare-viewer]')).boundingBox()
    await page.mouse.move(hb.x + hb.width / 2, hb.y + hb.height / 2)
    await page.mouse.down()
    await page.mouse.move(vb.x + vb.width * 0.3, hb.y + hb.height / 2, { steps: 6 })
    await page.mouse.up()
    await sleep(300)
    d = await compareData(page)
    assert(Math.abs(Number(d.swipe) - 0.3) < 0.02, `拖到 3 成：${d.swipe}`)
    await page.screenshot({ path: `${OUT}/m22-compare-swipe.png` })
    console.log(`  ✓ 滑动：拖中间的线（${d.swipe}），左边那版转 ${t.theta.toFixed(2)}° 叠在下面`)

    // 洋葱皮：滑杆、V 切换；滚轮放大后仍按换算叠准。
    await setMode(page, 'onion')
    d = await compareData(page)
    assert(d.opacity === '0.50' && d.bar?.includes('按 V 切换'), `洋葱皮：${JSON.stringify({ opacity: d.opacity, bar: d.bar })}`)
    await key(page, 'v')
    assert((await compareData(page)).opacity === '0.00', 'V：看左边那版')
    await key(page, 'v')
    assert((await compareData(page)).opacity === '1.00', 'V：看右边那版')
    await page.evaluate(() => {
      const el = document.querySelector('[data-testid=compare-opacity]')
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, '40')
      el.dispatchEvent(new Event('input', { bubbles: true }))
    })
    await sleep(200)
    assert((await compareData(page)).opacity === '0.40', '滑杆调透明度')
    await wheelZoom(page, '[data-testid=compare-viewer]', 6)
    d = await compareData(page)
    const z = checkLinked(d, wl, wr, '洋葱皮放大后')
    await page.screenshot({ path: `${OUT}/m22-compare-onion.png` })
    console.log(`  ✓ 洋葱皮：V 在两版之间切换、滑杆调透明度；放大后左右中心差 ${Math.hypot(z.dx, z.dy).toFixed(2)} 像素`)
  }),

  shell('m22-diff', SCANNER, async (page) => {
    const ctx = await openVersions(page)
    await compareInEditor(page, 2)
    await click(page, '[data-testid=compare-mode-diff]')
    await page.waitForSelector('[data-testid=version-compare][data-diff=ready], [data-testid=version-compare][data-diff=error]', { timeout: 90000 })
    const err = await text(page, '[data-testid=compare-diff-error]')
    assert(!err, `差异算不了：${err}`)
    const legend = await page.$eval('[data-testid=compare-diff-legend]', (e) => ({ more: Number(e.dataset.more), less: Number(e.dataset.less), text: e.textContent.replace(/\s+/g, ' ').trim() }))
    const boxes = await page.$$eval('[data-testid=diff-box]', (els) => els.map((e) => ({ i: e.dataset.index, tone: e.dataset.tone })))
    assert(legend.less >= 1 && boxes.length === legend.more + legend.less, `图例和框：${JSON.stringify({ legend, boxes })}`)
    const quiet = await text(page, '[data-testid=compare-quiet]')
    assert(quiet?.includes('整页的、摆正裁边的不标') && /自动纠斜|去黑边/.test(quiet), `不标的几步：${quiet}`)
    await page.screenshot({ path: `${OUT}/m22-diff.png` })
    // 一处处看：找到"少了 · 可能是：擦除（v2）"。
    const seen = []
    for (let i = 0; i < Math.min(boxes.length, 12); i++) {
      await click(page, '[data-testid=compare-diff-next]')
      await sleep(500)
      seen.push(await text(page, '[data-testid=compare-tag]'))
    }
    const hit = seen.find((s) => /少了 · 可能是：擦除（v2）/.test(s ?? ''))
    assert(hit, `有一处是"少了 · 可能是：擦除（v2）"：${seen.join(' | ')}`)
    const pos = await text(page, '[data-testid=compare-diff-pos]')
    assert(/^\d+ \/ \d+$/.test(pos), `第几处：${pos}`)
    await click(page, '[data-testid=compare-diff-prev]')
    await sleep(500)
    const cur = await page.$$eval('[data-testid=diff-box][data-current=true]', (els) => els.length)
    assert(cur === 1, '亮着当前这一处')
    await page.screenshot({ path: `${OUT}/m22-diff-region.png` })
    console.log(`  ✓ 差异：${legend.text}；一处处放大过去，「${hit}」；${quiet}`)
    // 同一对只算一次。
    await setMode(page, 'side')
    await setMode(page, 'diff')
    assert((await opsCalls(page, 'imageops_diff')).length === 1, '同一对只算一次')
    // v2 → v3（去底色）：整页的不在图上标，写在"不标"里。
    await pick(page, 'right', ctx.snaps.A[2].snapshot_id)
    await pick(page, 'left', ctx.snaps.A[1].snapshot_id)
    await click(page, '[data-testid=compare-mode-diff]')
    await page.waitForSelector('[data-testid=version-compare][data-diff=ready]', { timeout: 90000 })
    const q2 = await text(page, '[data-testid=compare-quiet]')
    const l2 = await page.$eval('[data-testid=compare-diff-legend]', (e) => e.textContent.replace(/\s+/g, ' ').trim())
    assert(q2?.includes('去底色（v3）'), `去底色写在不标的里：${q2}`)
    console.log(`  ✓ v2 → v3（去底色）：${l2}；${q2}`)
  }),

  shell(
    'm22-review-edited',
    REV,
    async (page) => {
      const ctx = await openReview(page)
      const B = ctx.F('B').file_id
      await reviewGo(page, B)
      await page.waitForSelector('[data-testid=review-hint] [data-testid=review-edited-steps]', { timeout: 15000 })
      const hint = await text(page, '[data-testid=review-hint] [data-testid=review-edited]')
      assert(hint.startsWith('修过') && hint.includes('比上一版：') && hint.includes('擦除'), `小条：${hint}`)
      assert(await page.$('[data-testid=review-hint] [data-testid=review-compare]'), '小条上有"对比"')
      await page.screenshot({ path: `${OUT}/m22-review-edited.png` })
      // C：v1 → v2（修过的默认上一版和当前版）。
      await key(page, 'c')
      await page.waitForSelector('[data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
      await waitPanes(page)
      const d = await compareData(page)
      assert(d.mode === 'side' && d.back === '审核' && d.left.sid === ctx.snaps.B[0].snapshot_id && d.right.sid === ctx.snaps.B[1].snapshot_id, `按 C：${JSON.stringify({ mode: d.mode, back: d.back })}`)
      // M22-6：小卡片"v1 → v2 · 改了 n 步"，时间线 v1（对比起点）、v2（当前，几步）；图上角标"v1 · 原始上传""v2 · 修图 · 当前"。
      checkTimeline(d, '1,2', '修过的页')
      assert(/^改了 \d+ 步$/.test(d.pill ?? '') && d.versions[1].steps.length === 3, `修过的页的小卡片：${d.summary}（${d.pill}）`)
      const lb = Object.fromEntries(d.labels.map((l) => [l.side, l.text]))
      assert(lb.left === 'v1 · 原始上传' && lb.right === 'v2 · 修图 · 当前', `角标：${JSON.stringify(lb)}`)
      await page.screenshot({ path: `${OUT}/m22-review-edited-compare.png` })
      await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 10000 })
      // 洋葱皮里按 A：先切回并排，不提交。
      await setMode(page, 'onion')
      await key(page, 'a')
      await waitToast(page, '当前版完整显示时才能通过，再按一次 A')
      await page.waitForSelector('[data-testid=version-compare][data-mode=side]', { timeout: 3000 })
      await sleep(600)
      assert((await reviewStatus(ctx, B)) === 'pending', '洋葱皮里按 A 不提交')
      await page.screenshot({ path: `${OUT}/m22-review-approve-guard.png` })
      // 再按一次 A：通过的是 v2。
      await key(page, 'a')
      let r = null
      for (let i = 0; i < 30 && r?.review_status !== 'approved'; i++) {
        await sleep(200)
        r = await ctx.mgr('GET', `/api/files/${B}/reviews`)
      }
      assert(r.review_status === 'approved' && r.reviews.at(-1).snapshot_id === ctx.snaps.B[1].snapshot_id, `再按一次 A：${r.review_status}`)
      console.log(`  ✓ 修过的页：小条「${hint}」；C 打开 v1 → v2；洋葱皮里按 A 先切回并排（"再按一次 A"），再按一次通过的是 v2`)
    },
    { path: '/review' },
  ),

  shell(
    'm22-review-rescan',
    REV,
    async (page) => {
      const ctx = await openReview(page)
      const C = ctx.F('C').file_id
      await reviewGo(page, C)
      await page.waitForSelector('[data-testid=review-hint] [data-testid=viewer-prev-reject]', { timeout: 10000 })
      // 详情栏开着进对比（M22-6）：进对比时自动收起，ⓘ 还能打开，退出对比恢复开着。
      await click(page, '[data-testid=review-info-toggle]')
      await page.waitForSelector('[data-testid=review-right] [data-testid=version-timeline]', { timeout: 10000 })
      await key(page, 'c')
      await page.waitForSelector('[data-testid=version-compare][data-geo=ready]', { timeout: 20000 })
      await waitPanes(page)
      assert(!(await page.$('[data-testid=review-right]')), '进对比时详情栏自动收起')
      let d = await compareData(page)
      assert(d.aligned === 'false' && d.mode === 'side', `重扫的：不是同一张原图，默认并排：${JSON.stringify({ aligned: d.aligned, mode: d.mode })}`)
      assert(d.pill === '重扫' && d.caption?.includes('换了一张新扫描件，和 v1 不是同一张图') && d.caption.includes('拖动图来对齐'), `处理记录的小卡片：${d.summary}`)
      checkTimeline(d, '1,2', '重扫的页')
      assert(d.versions[1].noSteps === '换了新扫描件，没做处理', `重扫的版本写灰底小条：${JSON.stringify(d.versions[1])}`)
      const lb = Object.fromEntries(d.labels.map((l) => [l.side, l.text]))
      assert(lb.left.replace(/\s/g, '') === 'v1·原始上传驳回·倾斜' && lb.right === 'v2 · 重扫 · 当前', `角标：${JSON.stringify(lb)}`)
      await page.screenshot({ path: `${OUT}/m22-review-rescan-compare.png` })
      await click(page, '[data-testid=review-info-toggle]')
      await page.waitForSelector('[data-testid=review-right] [data-testid=snapshot-item][data-version="1"][data-comparing=true]', { timeout: 10000 })
      const cmpNode = await text(page, '[data-testid=review-right] [data-testid=snapshot-item][data-version="1"]')
      assert(cmpNode.includes('正在和当前对比') && cmpNode.includes('驳回 · 倾斜'), `详情栏里 v1：${cmpNode}`)
      await sleep(300)
      await page.screenshot({ path: `${OUT}/m22-review-rescan-detail.png` })
      await click(page, '[data-testid=review-info-toggle]')
      await page.waitForSelector('[data-testid=review-right]', { hidden: true, timeout: 3000 })
      const diffBtn = await page.$eval('[data-testid=compare-mode-diff]', (b) => ({ disabled: b.disabled, title: b.getAttribute('title') }))
      assert(diffBtn.disabled && diffBtn.title?.includes('两次扫描对不齐，不能算差异'), `差异置灰：${JSON.stringify(diffBtn)}`)
      assert((await opsCalls(page, 'imageops_diff')).length === 0, '不算差异')
      // 洋葱皮里拖动图、转角度手动对齐。
      await setMode(page, 'onion')
      d = await compareData(page)
      assert(d.tag?.includes('拖动图') && d.bar?.includes('还原'), `手动对齐：${JSON.stringify({ tag: d.tag, bar: d.bar })}`)
      const m0 = d.align
      const vb = await (await page.$('[data-testid=compare-viewer]')).boundingBox()
      await page.mouse.move(vb.x + vb.width / 2, vb.y + vb.height / 2)
      await page.mouse.down()
      await page.mouse.move(vb.x + vb.width / 2 + 60, vb.y + vb.height / 2 + 30, { steps: 8 })
      await page.mouse.up()
      await sleep(500)
      d = await compareData(page)
      assert(d.align[4] > m0[4] + 5 && d.align[5] > m0[5] + 2, `拖动后左边那版挪了：${m0.slice(4)} → ${d.align.slice(4)}`)
      await page.evaluate(() => {
        const el = document.querySelector('[data-testid=compare-angle]')
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, '2.5')
        el.dispatchEvent(new Event('input', { bubbles: true }))
      })
      await sleep(500)
      d = await compareData(page)
      const ang = await text(page, '[data-testid=compare-angle-value]')
      assert(ang === '+2.5°' && Math.abs(Math.atan2(d.align[1], d.align[0]) * (180 / Math.PI) - 2.5) < 0.05, `转 2.5°：${ang} ${d.align}`)
      await page.screenshot({ path: `${OUT}/m22-review-rescan-onion.png` })
      await click(page, '[data-testid=compare-reset]')
      await sleep(300)
      d = await compareData(page)
      assert((await text(page, '[data-testid=compare-angle-value]')) === '0.0°' && d.align.every((v, i) => Math.abs(v - m0[i]) < 0.01), `还原：${d.align}`)
      await key(page, 'Escape')
      await page.waitForSelector('[data-testid=review-page][data-compare=off]', { timeout: 3000 })
      await page.waitForSelector('[data-testid=review-right] [data-testid=version-timeline]', { timeout: 3000 })
      console.log('  ✓ 重扫的页：进对比时详情栏收起、ⓘ 能打开（v1"正在和当前对比"）、退出恢复；默认并排、小卡片"重扫"、v2 灰底小条、差异置灰；洋葱皮里拖动、转 2.5° 手动对齐，"还原"回去')
    },
    { path: '/review' },
  ),

  shell('m22-files-compare', SCANNER, async (page) => {
    const ctx = await openFiles(page)
    const A = ctx.F('A').file_id
    await page.click(`[data-file-id="${A}"]`, { button: 'right' })
    await click(page, '[data-testid=menu-view-original]')
    await page.waitForSelector('[data-testid=original-viewer] [data-testid=image-viewer][data-state=ready]', { timeout: 30000 })
    const btn = await page.$eval('[data-testid=viewer-compare]', (b) => ({ text: b.textContent.trim(), title: b.getAttribute('title') }))
    assert(btn.text === '版本历史' && btn.title?.startsWith('版本历史'), `工具栏的按钮：${JSON.stringify(btn)}`)
    await page.screenshot({ path: `${OUT}/m22-files-viewer.png` })
    await click(page, '[data-testid=viewer-compare]')
    await page.waitForSelector('[data-testid=original-viewer][data-compare=on] [data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
    await waitPanes(page)
    let d = await compareData(page)
    assert(d.left.sid === ctx.snaps.A[2].snapshot_id && d.right.sid === ctx.snaps.A[3].snapshot_id, '看原图的"版本历史"：v3 → v4')
    checkTimeline(d, '3,4', '看原图 v3 → v4')
    assert(d.versions[1].text.includes('恢复为 v2'), `v4 写"恢复为 v2"：${JSON.stringify(d.versions)}`)
    assert(await page.$('[data-testid=original-viewer] [data-testid=compare-close]'), '工具栏有"退出对比"')
    assert(!(await page.$('[data-testid=original-viewer] [data-testid=compare-mode-toggle]')), '没有老样子的"同位切换"')
    // 换成 v1 → v4：中间三版按版本分组。
    await pick(page, 'left', ctx.snaps.A[0].snapshot_id)
    d = await compareData(page)
    checkTimeline(d, '1,2,3,4', '看原图 v1 → v4')
    assert(/^v1 ?→ ?v4/.test(d.summary ?? '') && /^改了 \d+ 步$/.test(d.pill ?? ''), `v1 → v4 的小卡片：${d.summary}`)
    await page.screenshot({ path: `${OUT}/m22-files-compare-v1-v4.png` })
    await click(page, '[data-testid=original-viewer] [data-testid=compare-close]')
    await page.waitForSelector('[data-testid=original-viewer][data-compare=off]', { timeout: 3000 })
    console.log(`  ✓ 看原图工具栏"版本历史"，对比是同一个（v3 → v4，"恢复为 v2"）；换成 v1 → v4，时间线 1~4（${d.summary}）`)
  }),

  shell('m22-files-detail', SCANNER, async (page) => {
    // 文件目录 ⓘ 详情栏（M22-6）：小封面、名字、"文件夹 · 第 n 页"、状态小标签；规格小标签；"版本和审核"时间线（新的在上）；
    // 旧版本"和当前对比"、标题旁"版本历史 ›"打开看原图的版本对比；技术信息默认收起，"各版本的存储信息"打开快照对话框。
    const ctx = await openFiles(page)
    const detail = async (fid) => {
      await page.click(`[data-file-id="${fid}"]`)
      if (!(await page.$('[data-testid=detail-panel]'))) await click(page, '[data-testid=toggle-inspector]')
      await page.waitForFunction(
        (n) => document.querySelector('[data-testid=detail-file-name]')?.textContent.trim() === n && document.querySelector('[data-testid=detail-panel] [data-testid=version-timeline]'),
        { timeout: 10000 },
        ctx.files[Object.keys(ctx.files).find((k) => ctx.files[k].file_id === fid)].file_name,
      )
      await sleep(400)
      return page.evaluate(() => ({
        where: document.querySelector('[data-testid=detail-file-where]')?.textContent.trim(),
        review: document.querySelector('[data-testid=detail-review]')?.textContent.replace(/\s+/g, ' ').trim(),
        chips: [...document.querySelectorAll('[data-testid=detail-panel] [data-testid=spec-chips] span')].map((e) => e.textContent.trim()),
        nodes: [...document.querySelectorAll('[data-testid=detail-panel] [data-testid=snapshot-item]')].map((e) => ({
          v: e.dataset.version,
          current: e.dataset.current === 'true',
          result: e.dataset.result ?? null,
          text: e.textContent.replace(/\s+/g, ' ').trim(),
          compare: !!e.querySelector('[data-testid=snapshot-compare]'),
        })),
        tech: !!document.querySelector('[data-testid=detail-tech]'),
        oldButton: [...document.querySelectorAll('[data-testid=detail-panel] button')].some((b) => b.textContent.includes('查看快照历史')),
      }))
    }

    // C：v1 驳回（倾斜），v2 重扫待审。
    const C = ctx.F('C').file_id
    let d = await detail(C)
    assert(d.where?.startsWith('截图验证 M22-2 对比') && d.where.endsWith(' · 第 3 页') && d.review === '待审 · 第 2 轮', `C 的名字下面：${d.where}；${d.review}`)
    assert(d.chips.length === 4 && /dpi|DPI/.test(d.chips[1]), `规格小标签：${JSON.stringify(d.chips)}`)
    assert(d.nodes.map((n) => n.v).join() === '2,1' && d.nodes[0].current && d.nodes[0].result === 'pending' && d.nodes[1].result === 'rejected', `C 的时间线：${JSON.stringify(d.nodes)}`)
    assert(d.nodes[1].text.includes('驳回 · 倾斜') && d.nodes[1].compare && !d.nodes[0].compare && /\d{2}-\d{2} \d{2}:\d{2}/.test(d.nodes[1].text), `C 的 v1：${d.nodes[1].text}`)
    assert(!d.tech && !d.oldButton, '技术信息默认收起，没有"查看快照历史"按钮')
    await page.screenshot({ path: `${OUT}/m22-files-detail-rescan.png` })
    const cReview = d.review

    // A：4 版，技术信息展开。
    const A = ctx.F('A').file_id
    d = await detail(A)
    assert(d.nodes.map((n) => n.v).join() === '4,3,2,1' && d.nodes[0].text.includes('恢复为 v2') && d.nodes.filter((n) => n.compare).length === 3, `A 的时间线：${JSON.stringify(d.nodes)}`)
    await click(page, '[data-testid=detail-tech-toggle]')
    await page.waitForSelector('[data-testid=detail-tech] [data-testid=detail-file-id]', { timeout: 3000 })
    const tech = await page.evaluate(() => ({
      id: document.querySelector('[data-testid=detail-file-id]')?.textContent.trim(),
      key: document.querySelector('[data-testid=detail-storage-key]')?.textContent.trim(),
      link: document.querySelector('[data-testid=open-snapshots]')?.textContent.trim(),
    }))
    assert(tech.id === A && tech.key === ctx.snaps.A[3].storage_key && tech.link === '各版本的存储信息', `技术信息：${JSON.stringify(tech)}`)
    await page.evaluate(() => document.querySelector('[data-testid=detail-tech]')?.scrollIntoView({ block: 'end' }))
    await sleep(300)
    await page.screenshot({ path: `${OUT}/m22-files-detail-tech.png` })

    // "各版本的存储信息"打开原来的快照对话框（改了标题）。
    await click(page, '[data-testid=open-snapshots]')
    await page.waitForSelector('[data-testid=snapshot-dialog] [data-testid=snapshot-item]', { timeout: 10000 })
    const title = await text(page, '[data-testid=snapshot-dialog] h2')
    assert(title === '各版本的存储信息', `对话框标题：${title}`)
    await page.keyboard.press('Escape')
    await page.waitForFunction(() => !document.querySelector('[data-testid=snapshot-dialog]'), { timeout: 5000 })

    // v1 的"和当前对比"：看原图里直接打开 v1 → v4。
    await page.evaluate(() => document.querySelector('[data-testid=detail-panel] [data-testid=version-timeline]')?.scrollIntoView())
    await click(page, '[data-testid=detail-panel] [data-testid=snapshot-item][data-version="1"] [data-testid=snapshot-compare]')
    await page.waitForSelector('[data-testid=original-viewer][data-compare=on] [data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
    await waitPanes(page)
    let c = await compareData(page)
    assert(c.left.sid === ctx.snaps.A[0].snapshot_id && c.right.sid === ctx.snaps.A[3].snapshot_id, `"和当前对比"：${c.left.sid} → ${c.right.sid}`)
    await page.keyboard.press('Escape')
    await page.waitForFunction(() => !document.querySelector('[data-testid=original-viewer]'), { timeout: 5000 })
    // "版本历史 ›"：默认的两版（v3 → v4）。
    await click(page, '[data-testid=detail-open-history]')
    await page.waitForSelector('[data-testid=original-viewer][data-compare=on] [data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
    await waitPanes(page)
    c = await compareData(page)
    assert(c.left.sid === ctx.snaps.A[2].snapshot_id && c.right.sid === ctx.snaps.A[3].snapshot_id, `"版本历史 ›"：${c.left.sid} → ${c.right.sid}`)
    await page.keyboard.press('Escape')
    await page.waitForFunction(() => !document.querySelector('[data-testid=original-viewer]'), { timeout: 5000 })
    console.log(`  ✓ 详情栏：C「${cReview}」时间线 v2 待审 / v1 驳回 · 倾斜；A 4 版、技术信息收起后展开（file_id、key），"各版本的存储信息"；"和当前对比" v1 → v4、"版本历史 ›" v3 → v4`)
  }),

  shell(
    'm22-old-client',
    SCANNER,
    async (page) => {
      const ctx = await openFiles(page)
      const A = ctx.F('A').file_id
      await page.click(`[data-file-id="${A}"]`, { button: 'right' })
      await click(page, '[data-testid=menu-view-original]')
      await click(page, '[data-testid=viewer-compare]')
      await page.waitForSelector('[data-testid=original-viewer] [data-testid=compare-viewer][data-mode=side]', { timeout: 20000 })
      assert(!(await page.$('[data-testid=version-compare]')), '没有 imageops5：不是新的对比')
      await click(page, '[data-testid=compare-mode-toggle]')
      await page.waitForSelector('[data-testid=compare-viewer][data-mode=toggle][data-showing=right]', { timeout: 3000 })
      assert((await opsCalls(page, 'imageops_compare')).length === 0, '不问 imageops_compare')
      await page.screenshot({ path: `${OUT}/m22-old-client.png` })
      await page.keyboard.press('Escape')
      await page.waitForFunction(() => !document.querySelector('[data-testid=original-viewer]'), { timeout: 5000 })
      // 历史版本：不写几步、没有"对比"。
      await page.click(`[data-file-id="${A}"]`, { button: 'right' })
      await click(page, '[data-testid=menu-edit-image]')
      await page.waitForFunction((f) => document.querySelector('[data-testid=image-editor]')?.dataset.fileId === f, { timeout: 15000 }, A)
      await waitCanvas(page)
      await click(page, '[data-testid=ops-versions]')
      await page.waitForSelector('[data-testid=edit-version]', { timeout: 10000 })
      await sleep(500)
      assert(!(await page.$('[data-testid=edit-step], [data-testid=edit-version-steps], [data-testid=edit-version-compare]')), '历史版本照旧')
      assert((await opsCalls(page, 'imageops_history')).length === 0, '不问 imageops_history')
      console.log('  ✓ 客户端没有 imageops5：看原图的对比照旧（左右并排 / 同位切换），历史版本不写几步、没有"对比"')
    },
    { init: { capabilities: BEFORE_IMAGEOPS5 } },
  ),
]

// 临时文件夹在这次跑的最后一张（含 --only 选的）之后删掉：前面失败了也删。
const lastShot = shots.filter((s) => !ONLY || ONLY.has(s.name)).at(-1)
if (lastShot) lastShot.after = dropTemp

export default {
  out: OUT,
  accounts: { [SCANNER]: demoPassword, [REV]: demoPassword },
  waitUntil: IDLE,
  shots,
}
