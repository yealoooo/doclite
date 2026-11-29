// 局部处理（M22-3b，requirements 5.12"局部处理"；Mockup doclite-version-compare.html 的"局部处理"）的截图和断言。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=<管理员密码> npm run screenshots -- --spec scripts/shots/m22-local.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式）。修图的桥命令照 m12 经 devshell 走客户端的真实现（框选的四种操作也是：合成、生成、预览的 boxes 都是
// 客户端的 Go 代码），只有改照片框、章框在页面里模拟（scripts/lib/wails-mock.mjs 的 installLocalOpsMock：photo_boxes、seal_boxes
// 不发给 devshell，结果里补上 photos、seals 和预览的 boxes 的那两项；几何当作不变，所以这里用到它们时前面不转角、不裁）。截图时的能力列表 ALL_CAPABILITIES 里有
// imageops6，最后一张用 BEFORE_IMAGEOPS6 看旧客户端。要先有 `npm run seed` 的 DEMO-A 和演示账号（demo_scanner，密码 demo123456）。
// 脚本在 DEMO-A 根下建「截图验证 M22-3 局部处理 <时间>」传 4 页：L_01 是端正的彩色页（红头、右下角有红章），模拟里当作当前版本已经有
// 两个照片框、一个章框；L_02 同样的页（没有预置的框）；L_03 同样的页、在页面之外用 devshell 的 imageops_save 存出 v2（去底色），
// 历史版本那一张在页面里模拟它的处理记录；L_04 是 1 位黑白的页。跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
//
// 截图（docs/screenshots/m22/，或 --out）：
// - m22-local-area：文字增强（文字检测模型用不了时换成去噪）那一行下面"整页 / 框选"，选框选进框选：顶上"文字增强 · 框选：在图上拖出范围，
//   可以画多个，只处理框里的字行"加"取消""好了"（还没画框时"好了"不能点）；拖两个框，框外压暗（m22-local-area-frame）；"好了"后行上
//   "2 处""改范围"，op 带两个框（全尺寸像素）、settings_after.areas 里两个；行上改重；"改范围"删一个、剩"1 处"；切回整页去掉框。
// - m22-local-adjust：亮度滑杆 +30 那一行切到框选、画一个框：变成"亮度对比度 · 框选"一行（亮度 30、对比度 0），整页的亮度滑杆回到 0；
//   行上把对比度改成 15、亮度改成 0；再把对比度改成 0 不让（提示，值不变）；整页的亮度滑杆另记一行。
// - m22-local-photos：L_01 去底色那一行"照片框 2 个 · 框里不拉白""改照片框"；框选里画出两个照片框（标签"照片 · 不拉白 ✕"，框外压暗；
//   m22-local-photos-frame），✕ 删一个、空白处画一个，"好了"记一行"照片框 加 1 个、删 1 个"（remove 是原图坐标原样），去底色那一行
//   变成"照片框 2 个"；工具里的"照片框…"不改就"好了"不记行。
// - m22-local-seals：L_01 工具里的"章框…"：一个章框（标签"章 ✕"），拖它的角改大小（删掉原来的、加一个新的）、再画一个，"好了"记一行
//   "章框 加 2 个、删 1 个"；印章增强能做时那一行写"章框 2 个""改章框"。
// - m22-local-bw：1 位黑白的页："照片框…""章框…"置灰、气泡写"黑白图做不了"，底下那一句照旧。
// - m22-local-history：历史版本（处理记录在页面里模拟）：v2 的几步写"照片框 加 1 个 · 去掉 1 个""文字增强 框选 2 处""章框 1 个"
//   "亮度对比度 框选 1 处""去噪 去掉框选 1 处"；指着照片框那一步在图上亮出加的、去掉的框，章框那一步是斜的框。
// - m22-local-old-client：客户端没有 imageops6：没有"照片框…""章框…"，去噪、亮度那一行没有"整页 / 框选"，去底色那一行没有照片框。

import {
  act,
  assert,
  BASE,
  baseContext,
  bwBytes,
  click,
  demoPassword,
  dragOnImage,
  hoverTip,
  IDLE,
  ONLY,
  OUT as OUT_ARG,
  opButtons,
  opRows,
  opsCalls,
  SCANNER,
  sealBytes,
  setSlider,
  shellInit,
  sleep,
  snapshotsOf,
  stamp,
  text,
  toasts,
  uploadPage,
  waitCanvas,
  waitToast,
} from '../lib/imageops-shots.mjs'
import { BEFORE_IMAGEOPS6, installLocalOpsMock, resetDevshellBridge } from '../lib/wails-mock.mjs'

const OUT = process.argv.includes('--out') ? OUT_ARG : '../docs/screenshots/m22'

/** 合成页的尺寸（scan-pages.mjs，A4 200 dpi）：章的圆心约 (1224, 2012)、半径约 165。 */
const PAGE = { w: 1654, h: 2339 }
/** L_01 当作已经有的框（原图坐标）。 */
const PRESET = {
  photos: [
    { x: 200, y: 700, w: 560, h: 420 },
    { x: 900, y: 1300, w: 560, h: 380 },
  ],
  seals: [{ x: 1040, y: 1828, w: 368, h: 368 }],
}

let ctxPromise = null
let temp = null

/** 页面之外调 devshell 的修图桥（用 call 那个账号的会话）。 */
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

function context() {
  ctxPromise ??= (async () => {
    await resetDevshellBridge(BASE)
    const ctx = await baseContext()
    const name = `截图验证 M22-3 局部处理 ${stamp()}`
    const top = await ctx.admin('POST', '/api/folders', { parent_id: ctx.project.root_folder_id, folder_name: name, remark: 'M22-3 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name }
    const seed = `M22-3 ${stamp()} ${Math.random()}`
    const files = {}
    const put = async (key, bytes) => {
      const res = await uploadPage(ctx.scanner, top.id, `${key}.${bytes.ext}`, bytes)
      files[key] = { file_id: res.file_id, file_name: res.file_name }
    }
    await put('L_01', sealBytes(`${seed}#1`, 1))
    await put('L_02', sealBytes(`${seed}#2`, 2))
    await put('L_03', sealBytes(`${seed}#3`, 3))
    await put('L_04', bwBytes(`${seed}#4`))
    // L_03：v2 去底色（历史版本那一张用）。
    const out = await devshell(ctx.scanner, 'imageops_save', { fileId: files.L_03.file_id, expectedVersionNo: 1, ops: [{ type: 'whiten', level: 'medium' }] })
    if (!out?.result) throw new Error(`L_03 没有存出 v2：${JSON.stringify(out)}`)
    const snaps = await snapshotsOf(ctx, files.L_03.file_id)
    assert(snaps.length === 2, `L_03 两版：${snaps.length}`)
    console.log(`  建了「${name}」：L_01（预置两个照片框、一个章框）、L_02、L_03（v2 去底色）、L_04（1 位黑白）`)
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

async function openEditor(page, key) {
  const ctx = await context()
  const origin = new URL(page.url()).origin
  const fid = ctx.F(key).file_id
  await page.goto(`${origin}/files?folder=${ctx.top.id}`, { waitUntil: IDLE })
  await page.waitForSelector(`[data-file-id="${fid}"]`, { timeout: 20000 })
  await sleep(300)
  await page.click(`[data-file-id="${fid}"]`, { button: 'right' })
  await click(page, '[data-testid=menu-edit-image]')
  await page.waitForFunction((f) => document.querySelector('[data-testid=image-editor]')?.dataset.fileId === f, { timeout: 15000, polling: 50 }, fid)
  await waitCanvas(page)
  return ctx
}

/** 等进编辑器时问的 imageops_models 回来：文字检测模型能不能用。 */
async function modelsOk(page) {
  await page.waitForFunction(() => (window.__shell?.opsCalls ?? []).some((c) => c.cmd === 'imageops_models' && ('result' in c || 'error' in c)), { timeout: 40000, polling: 100 })
  return (await opsCalls(page, 'imageops_models'))[0]?.result?.available === true
}

/** 最近一次预览（页面发的 ops 原样、补过的结果）。 */
async function lastPreview(page) {
  return (await opsCalls(page, 'imageops_preview')).at(-1)
}

/** 框选（局部处理）里的情况：顶上一条、画的框、现有的框和标签、压暗的那一层。 */
function frameData(page) {
  return page.evaluate(() => {
    const q = (s) => document.querySelector(s)
    const all = (s) => [...document.querySelectorAll(s)]
    return {
      kind: q('[data-testid=frame-bar]')?.dataset.kind ?? null,
      note: q('[data-testid=frame-note]')?.textContent.replace(/\s+/g, ' ').trim() ?? null,
      confirm: q('[data-testid=frame-confirm]')?.textContent.trim() ?? null,
      confirmOff: q('[data-testid=frame-confirm]')?.disabled ?? null,
      boxing: q('[data-testid=edit-stage]')?.dataset.boxing ?? null,
      boxes: all('[data-testid=frame-box]').map((b) => ({ index: b.dataset.index, x: +b.dataset.x, y: +b.dataset.y, w: +b.dataset.w, h: +b.dataset.h })),
      marks: all('[data-testid=frame-mark]').map((b) => ({ index: b.dataset.index, shape: b.dataset.shape, x: +b.dataset.x, y: +b.dataset.y, w: +b.dataset.w, h: +b.dataset.h })),
      labels: all('[data-testid=frame-label]').map((l) => l.textContent.replace(/\s+/g, ' ').trim()),
      dim: !!q('[data-testid=frame-dim]'),
    }
  })
}

/** "本次操作"里某一行的局部处理的部分。 */
function localRow(page, type) {
  return page.evaluate((t) => {
    const el = [...document.querySelectorAll('[data-testid=op-row]')].filter((r) => r.dataset.type === t).at(-1)
    if (!el) return null
    const q = (s) => el.querySelector(`[data-testid=${s}]`)
    return {
      label: el.querySelector('span').textContent.trim(),
      area: el.dataset.area === 'true',
      scope: [...el.querySelectorAll('[data-testid=op-scope]')].filter((b) => b.dataset.on === 'true').map((b) => b.dataset.scope),
      hasScope: !!q('op-scope'),
      count: q('op-area-count')?.textContent.trim() ?? null,
      edit: !!q('op-area-edit'),
      adjust: Object.fromEntries([...el.querySelectorAll('[data-testid=op-adjust-value]')].map((i) => [i.dataset.kind, Number(i.value)])),
      photos: q('op-photos')?.textContent.trim() ?? null,
      photosEdit: !!q('op-photos-edit'),
      seals: q('op-seals')?.textContent.trim() ?? null,
      sealsEdit: !!q('op-seals-edit'),
      value: q('op-value')?.textContent.trim() ?? null,
      level: el.querySelector('.ui-seg button.on')?.textContent.trim() ?? null,
    }
  }, type)
}

/** 预览像素 → 屏幕：某个元素（框、角柄）的中心。 */
async function centerOf(page, sel) {
  const el = await page.waitForSelector(sel, { visible: true, timeout: 5000 })
  const b = await el.boundingBox()
  return { x: b.x + b.width / 2, y: b.y + b.height / 2 }
}

/** 按住一处拖到另一处（屏幕坐标）。 */
async function dragScreen(page, from, to) {
  await page.mouse.move(from.x, from.y)
  await page.mouse.down()
  await page.mouse.move((from.x + to.x) / 2, (from.y + to.y) / 2, { steps: 4 })
  await page.mouse.move(to.x, to.y, { steps: 4 })
  await page.mouse.up()
  await sleep(150)
}

/** 点"好了"，等预览算完。 */
async function confirmFrame(page) {
  await click(page, '[data-testid=frame-confirm]')
  await sleep(100)
  await page.waitForFunction(() => !document.querySelector('[data-testid=frame-bar]'), { timeout: 5000 })
  await waitCanvas(page)
}

/** 在行上的数字框里填一个值（同真的输入后离开）。 */
async function setInput(page, sel, value) {
  await page.evaluate(
    (s, v) => {
      const el = document.querySelector(s)
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, String(v))
      el.dispatchEvent(new Event('change', { bubbles: true }))
    },
    sel,
    value,
  )
  await sleep(350)
  await waitCanvas(page)
}

const near = (a, b, d = 12) => Math.abs(a - b) <= d

const shell = (name, prepare, extra = {}) => ({
  name,
  path: '/files',
  shell: true,
  waitUntil: IDLE,
  init: async (page) => {
    const ctx = await context()
    await shellInit(page, ctx, SCANNER, extra.init)
    if (extra.local !== false) await installLocalOpsMock(page, { [ctx.F('L_01').file_id]: PRESET })
    if (extra.page) await extra.page(page, ctx)
  },
  prepare,
})

// ---------- 历史版本的处理记录（页面里模拟） ----------

/** L_03 的 v2 当作做了这几步（局部处理的几种）；位置是 v2 全尺寸图上的像素。 */
function historyFake(ctx) {
  const [v1, v2] = ctx.snaps
  const b = (x, y, w, h, removed = false) => ({ shape: 'box', removed, points: [[x, y], [x + w, y + h]] })
  const steps = [
    { type: 'photo_boxes', status: 'applied', change: 'changed', page: false, detail: { added: 1, removed: 1 }, extra: false, right: [b(200, 700, 560, 420), b(900, 1300, 560, 380, true)] },
    { type: 'text_enhance', status: 'applied', change: 'changed', page: false, detail: { added: 2 }, extra: false, right: [b(200, 500, 600, 120), b(200, 900, 600, 120)] },
    {
      type: 'seal_boxes',
      status: 'applied',
      change: 'added',
      page: false,
      detail: { added: 1 },
      extra: false,
      right: [{ shape: 'polygon', removed: false, points: [[1060, 1810], [1420, 1840], [1390, 2200], [1030, 2170]] }],
    },
    { type: 'adjust', status: 'applied', change: 'added', page: false, detail: { added: 1 }, extra: false, right: [b(300, 1500, 500, 300)] },
    { type: 'despeckle', status: 'applied', change: 'changed', page: false, detail: { removed: 1 }, extra: false, right: [b(900, 600, 400, 200, true)] },
  ]
  const version = (s, list) => ({
    snapshot_id: s.snapshot_id,
    version_no: s.version_no,
    snapshot_type: s.snapshot_type,
    base_snapshot_id: v1.snapshot_id,
    parent_version_no: s.version_no > 1 ? s.version_no - 1 : null,
    restored_from: null,
    inferred: false,
    steps: list,
  })
  return {
    fileId: ctx.F('L_03').file_id,
    history: { versions: [version(v1, []), version(v2, steps.map(({ right: _, ...st }) => st))] },
    compare: {
      left: { snapshot_id: v1.snapshot_id, version_no: 1, width: PAGE.w, height: PAGE.h },
      right: { snapshot_id: v2.snapshot_id, version_no: 2, width: PAGE.w, height: PAGE.h },
      aligned: true,
      transform: { a: 1, b: 0, c: 0, d: 1, e: 0, f: 0 },
      rotation: 0,
      approximate: false,
      versions: [version(v2, steps.map(({ right, ...st }) => ({ ...st, marks: { left: [], right } })))],
    },
  }
}

async function installHistoryFake(page, ctx) {
  await page.evaluateOnNewDocument((fake) => {
    const shell = window.__shell
    const record = (cmd, args, result) => {
      shell.opsCalls.push({ cmd, args, result })
      return result
    }
    const realHistory = shell.commands.imageops_history
    const realCompare = shell.commands.imageops_compare
    shell.commands.imageops_history = (args) => (args?.fileId === fake.fileId ? record('imageops_history', args, fake.history) : realHistory(args))
    shell.commands.imageops_compare = (args) => (args?.fileId === fake.fileId ? record('imageops_compare', args, fake.compare) : realCompare(args))
  }, historyFake(ctx))
}

// ---------- 截图 ----------

const shots = [
  shell('m22-local-area', async (page) => {
    await openEditor(page, 'L_02')
    const te = await modelsOk(page)
    const type = te ? 'text_enhance' : 'despeckle'
    const name = te ? '文字增强' : '去噪'
    await act(page, type)
    let row = await localRow(page, type)
    assert(row && row.hasScope && row.scope.join() === 'page' && !row.area && !row.count && row.level === '中', `${name}那一行有"整页 / 框选"、默认整页：${JSON.stringify(row)}`)
    // 切到框选：进框选，还没画框时"好了"不能点。
    await click(page, `[data-testid=op-row][data-type=${type}] [data-testid=op-scope][data-scope=area]`)
    await page.waitForSelector('[data-testid=frame-bar][data-kind=area]', { timeout: 5000 })
    let f = await frameData(page)
    const hint = te ? '只处理框里的字行' : '只去整个在框里的点'
    assert(f.note === `${name} · 框选：在图上拖出范围，可以画多个，${hint}` && f.confirm === '好了' && f.confirmOff && f.boxing === 'area', `框选的说明：${JSON.stringify(f)}`)
    assert((await page.$$eval('[data-testid=op-row] button', (bs) => bs.every((b) => b.disabled))), '框选时操作栏不能点')
    await dragOnImage(page, 0.12, 0.2, 0.5, 0.3)
    await dragOnImage(page, 0.12, 0.45, 0.6, 0.55)
    f = await frameData(page)
    assert(f.boxes.length === 2 && f.dim && !f.confirmOff, `画了两个框、框外压暗：${JSON.stringify(f)}`)
    await page.screenshot({ path: `${OUT}/m22-local-area-frame.png` })
    await confirmFrame(page)
    row = await localRow(page, type)
    let pv = await lastPreview(page)
    const op = pv.args.ops[0]
    assert(row.area && row.scope.join() === 'area' && row.count === '2 处' && row.edit && row.level === '中', `"好了"后行上"2 处""改范围"：${JSON.stringify(row)}`)
    assert(op.type === type && op.level === 'medium' && op.boxes?.length === 2, `这一行的 op 带两个框：${JSON.stringify(op)}`)
    const [b0, b1] = op.boxes
    assert(near(b0.x, PAGE.w * 0.12) && near(b0.y, PAGE.h * 0.2) && near(b0.w, PAGE.w * 0.38) && near(b0.h, PAGE.h * 0.1) && near(b1.y, PAGE.h * 0.45), `框是全尺寸像素：${JSON.stringify(op.boxes)}`)
    assert(pv.result.settings_after.areas?.[type]?.length === 2 && pv.result.boxes.areas.length === 2, `settings_after.areas：${JSON.stringify(pv.result.settings_after.areas)}`)
    assert(!pv.result.settings_after[type], `整页的${name}没开：${JSON.stringify(pv.result.settings_after)}`)
    // 行上改重：还是这一行的档。
    await click(page, `[data-testid=op-row][data-type=${type}] [data-testid=op-level][data-level=large]`)
    await waitCanvas(page)
    pv = await lastPreview(page)
    assert(pv.args.ops[0].level === 'large' && pv.args.ops[0].boxes.length === 2 && pv.result.settings_after.areas[type].every((a) => a.level === 'large'), `行上改重：${JSON.stringify(pv.args.ops[0])}`)
    await page.screenshot({ path: `${OUT}/m22-local-area.png` })
    // 改范围：带着两个框进来，删一个。
    await click(page, `[data-testid=op-row][data-type=${type}] [data-testid=op-area-edit]`)
    await page.waitForSelector('[data-testid=frame-bar][data-kind=area]', { timeout: 5000 })
    f = await frameData(page)
    assert(f.boxes.length === 2 && near(f.boxes[0].x / (await page.$eval('[data-testid=edit-preview-img]', (i) => i.naturalWidth)), 0.12, 0.01), `改范围带着原来的框：${JSON.stringify(f.boxes)}`)
    await click(page, '[data-testid=frame-box-remove][data-index="1"]')
    assert((await frameData(page)).boxes.length === 1, '删掉一个框')
    await confirmFrame(page)
    row = await localRow(page, type)
    pv = await lastPreview(page)
    assert(row.count === '1 处' && pv.args.ops[0].boxes.length === 1 && pv.result.settings_after.areas[type].length === 1, `改范围后"1 处"：${JSON.stringify(row)}`)
    // 切回整页：去掉框。
    await click(page, `[data-testid=op-row][data-type=${type}] [data-testid=op-scope][data-scope=page]`)
    await waitCanvas(page)
    row = await localRow(page, type)
    pv = await lastPreview(page)
    assert(!row.area && !row.count && row.scope.join() === 'page' && !('boxes' in pv.args.ops[0]) && pv.args.ops[0].level === 'large' && !pv.result.settings_after.areas, `切回整页：${JSON.stringify({ row, op: pv.args.ops[0] })}`)
    console.log(`  ✓ ${name}那一行"整页 / 框选"：框选画两个框（框外压暗），"好了"后行上"2 处""改范围"，op 带两个全尺寸的框；行上改重；改范围删一个剩"1 处"；切回整页去掉框`)
  }),

  shell('m22-local-adjust', async (page) => {
    await openEditor(page, 'L_02')
    await setSlider(page, 'brightness', 30)
    let row = await localRow(page, 'adjust')
    assert(row.label === '亮度' && row.value === '+30' && row.scope.join() === 'page', `亮度那一行有"整页 / 框选"：${JSON.stringify(row)}`)
    await click(page, '[data-testid=op-row][data-type=adjust] [data-testid=op-scope][data-scope=area]')
    await page.waitForSelector('[data-testid=frame-bar][data-kind=area]', { timeout: 5000 })
    let f = await frameData(page)
    assert(f.note === '亮度对比度 · 框选：在图上拖出范围，可以画多个，只调框里的，框边渐变过渡', `说明：${f.note}`)
    await dragOnImage(page, 0.15, 0.3, 0.55, 0.5)
    await confirmFrame(page)
    row = await localRow(page, 'adjust')
    let pv = await lastPreview(page)
    const slider = await text(page, '[data-testid=slider-value][data-kind=brightness]')
    assert(row.label === '亮度对比度 · 框选' && !row.hasScope && row.count === '1 处' && row.edit && row.adjust.brightness === 30 && row.adjust.contrast === 0, `变成"亮度对比度 · 框选"一行：${JSON.stringify(row)}`)
    assert(slider === '0' && pv.args.ops.length === 1, `整页的亮度滑杆回到 0：${slider} ${JSON.stringify(pv.args.ops)}`)
    const op = pv.args.ops[0]
    assert(op.type === 'adjust' && op.brightness === 30 && op.contrast === 0 && op.boxes.length === 1 && pv.result.settings_after.areas?.adjust?.[0]?.brightness === 30, `op：${JSON.stringify(op)}`)
    // 行上改两个值；都是 0 不让。
    await setInput(page, '[data-testid=op-adjust-value][data-kind=contrast]', 15)
    await setInput(page, '[data-testid=op-adjust-value][data-kind=brightness]', 0)
    pv = await lastPreview(page)
    assert(pv.args.ops[0].brightness === 0 && pv.args.ops[0].contrast === 15 && pv.args.ops[0].boxes.length === 1, `改成亮度 0、对比度 15：${JSON.stringify(pv.args.ops[0])}`)
    await setInput(page, '[data-testid=op-adjust-value][data-kind=contrast]', 0)
    await waitToast(page, '框选的亮度、对比度不能都是 0')
    row = await localRow(page, 'adjust')
    pv = await lastPreview(page)
    assert(row.adjust.contrast === 15 && pv.args.ops[0].contrast === 15, `两个都是 0 不让：${JSON.stringify(row.adjust)}`)
    // 整页的亮度滑杆另记一行。
    await setSlider(page, 'brightness', 10)
    const rows = await opRows(page)
    pv = await lastPreview(page)
    assert(rows.length === 2 && rows[1].label === '亮度' && rows[1].value === '+10' && pv.args.ops[1].brightness === 10 && !('boxes' in pv.args.ops[1]), `整页的亮度另一行：${JSON.stringify(rows)}`)
    await page.screenshot({ path: `${OUT}/m22-local-adjust.png` })
    console.log('  ✓ 亮度 +30 那一行切到框选、画一个框：变成"亮度对比度 · 框选"（30、0），滑杆回到 0；行上改成 0、15，都是 0 不让；整页的亮度另记一行')
  }),

  shell('m22-local-photos', async (page) => {
    const ctx = await openEditor(page, 'L_01')
    await act(page, 'whiten')
    let row = await localRow(page, 'whiten')
    assert(row.photos === '照片框 2 个 · 框里不拉白' && row.photosEdit, `去底色那一行写照片框：${JSON.stringify(row)}`)
    await click(page, '[data-testid=op-row][data-type=whiten] [data-testid=op-photos-edit]')
    await page.waitForSelector('[data-testid=frame-bar][data-kind=photos]', { timeout: 5000 })
    let f = await frameData(page)
    const iw = await page.$eval('[data-testid=edit-preview-img]', (i) => i.naturalWidth)
    const k = iw / PAGE.w
    assert(
      f.note === '照片框：框里不拉白，黑白时框里用网点。拖角改大小，空白处拖出新的框' && f.confirm === '好了' && !f.confirmOff && f.boxing === 'photos',
      `改照片框的说明：${JSON.stringify(f)}`,
    )
    assert(f.marks.length === 2 && f.dim && f.labels.join('|') === '照片 · 不拉白 ✕|照片 · 不拉白 ✕' && near(f.marks[0].x, 200 * k, 2) && near(f.marks[1].y, 1300 * k, 2), `两个照片框：${JSON.stringify(f)}`)
    await page.screenshot({ path: `${OUT}/m22-local-photos-frame.png` })
    // ✕ 删一个，空白处画一个。
    await click(page, '[data-testid=frame-mark-remove][data-index="0"]')
    await dragOnImage(page, 0.1, 0.76, 0.35, 0.86)
    f = await frameData(page)
    assert(f.marks.length === 1 && f.marks[0].index === '1' && f.boxes.length === 1 && f.labels.length === 2, `删一个、画一个：${JSON.stringify(f)}`)
    await confirmFrame(page)
    let rows = await opRows(page)
    let pv = await lastPreview(page)
    const op = pv.args.ops.at(-1)
    assert(rows.length === 2 && rows[1].type === 'photo_boxes' && rows[1].label === '照片框' && rows[1].value === '加 1 个、删 1 个', `记一行"照片框 加 1 个、删 1 个"：${JSON.stringify(rows)}`)
    assert(
      op.type === 'photo_boxes' && op.add?.length === 1 && JSON.stringify(op.remove) === JSON.stringify([PRESET.photos[0]]) && near(op.add[0].x, PAGE.w * 0.1) && near(op.add[0].y, PAGE.h * 0.76),
      `photo_boxes：${JSON.stringify(op)}`,
    )
    assert(pv.result.settings_after.photos.length === 2 && JSON.stringify(pv.result.settings_after.photos[0]) === JSON.stringify(PRESET.photos[1]), `照片框：${JSON.stringify(pv.result.settings_after.photos)}`)
    row = await localRow(page, 'whiten')
    assert(row.photos === '照片框 2 个 · 框里不拉白', `去底色那一行跟着变：${row.photos}`)
    await page.screenshot({ path: `${OUT}/m22-local-photos.png` })
    // 工具里的"照片框…"：不改就"好了"，不记行。
    const btn = await opButtons(page)
    assert(btn.photo_boxes && !btn.photo_boxes.disabled && btn.photo_boxes.label === '照片框…', `工具里有"照片框…"：${JSON.stringify(btn.photo_boxes)}`)
    const before = (await opsCalls(page, 'imageops_preview')).length
    await click(page, '[data-testid=op-btn][data-op=photo_boxes]')
    await page.waitForSelector('[data-testid=frame-bar][data-kind=photos]', { timeout: 5000 })
    assert((await frameData(page)).marks.length === 2, '"照片框…"里是现在的两个照片框')
    await click(page, '[data-testid=frame-confirm]')
    await sleep(300)
    rows = await opRows(page)
    assert(rows.length === 2 && (await opsCalls(page, 'imageops_preview')).length === before && !(await page.$('[data-testid=frame-bar]')), `没改就不记行：${JSON.stringify(rows)}`)
    console.log(`  ✓ 去底色那一行"照片框 2 个 · 框里不拉白"；改照片框（标签"照片 · 不拉白 ✕"、框外压暗）删一个画一个，记"照片框 加 1 个、删 1 个"（remove 原样 ${JSON.stringify(op.remove[0])}）；"照片框…"不改不记行（${ctx.F('L_01').file_name}）`)
  }),

  shell('m22-local-seals', async (page) => {
    await openEditor(page, 'L_01')
    const btn = await opButtons(page)
    assert(btn.seal_boxes && !btn.seal_boxes.disabled && btn.seal_boxes.label === '章框…', `工具里有"章框…"：${JSON.stringify(btn.seal_boxes)}`)
    await click(page, '[data-testid=op-btn][data-op=seal_boxes]')
    await page.waitForSelector('[data-testid=frame-bar][data-kind=seals]', { timeout: 5000 })
    let f = await frameData(page)
    assert(f.note === '章框：印章增强只加深框里的。找漏了拖出来，找错了点 ✕ 删掉' && f.marks.length === 1 && f.labels.join() === '章 ✕', `改章框：${JSON.stringify(f)}`)
    await page.screenshot({ path: `${OUT}/m22-local-seals-frame.png` })
    // 拖章框的右下角：删掉原来的、加一个新的横平竖直的框。
    const corner = await centerOf(page, '[data-testid=frame-mark][data-index="0"] [data-handle=se]')
    await dragScreen(page, corner, { x: corner.x + 24, y: corner.y + 18 })
    f = await frameData(page)
    assert(f.marks.length === 0 && f.boxes.length === 1 && f.labels.join() === '章 ✕', `拖角改大小 = 删掉原来的、加一个新的：${JSON.stringify(f)}`)
    await dragOnImage(page, 0.2, 0.86, 0.32, 0.93)
    assert((await frameData(page)).boxes.length === 2, '再画一个')
    await confirmFrame(page)
    let rows = await opRows(page)
    let pv = await lastPreview(page)
    const op = pv.args.ops.at(-1)
    assert(rows.length === 1 && rows[0].type === 'seal_boxes' && rows[0].label === '章框' && rows[0].value === '加 2 个、删 1 个', `记一行"章框 加 2 个、删 1 个"：${JSON.stringify(rows)}`)
    assert(op.add.length === 2 && JSON.stringify(op.remove) === JSON.stringify(PRESET.seals) && op.add[0].w > PRESET.seals[0].w && pv.result.settings_after.seals.length === 2, `seal_boxes：${JSON.stringify(op)}`)
    // 印章增强能做时，那一行写章框。
    const seal = (await opButtons(page)).seal
    if (seal && !seal.disabled) {
      await act(page, 'seal')
      const row = await localRow(page, 'seal')
      if (row) {
        assert(row.seals === '章框 2 个' && row.sealsEdit, `印章增强那一行写章框：${JSON.stringify(row)}`)
        await click(page, '[data-testid=op-row][data-type=seal] [data-testid=op-seals-edit]')
        await page.waitForSelector('[data-testid=frame-bar][data-kind=seals]', { timeout: 5000 })
        assert((await frameData(page)).marks.length === 2, '"改章框"里是现在的两个章框')
        await click(page, '[data-testid=frame-cancel]')
        console.log('  ✓ 印章增强那一行"章框 2 个""改章框"')
      } else {
        console.log(`  · 印章增强没记行（${(await toasts(page)).at(-1) ?? ''}），不看那一行`)
      }
    } else {
      console.log(`  · 印章增强做不了（${seal?.title ?? '没有这个按钮'}），不看那一行`)
    }
    await page.screenshot({ path: `${OUT}/m22-local-seals.png` })
    console.log('  ✓ "章框…"：一个章框（标签"章 ✕"），拖角改大小 = 删掉原来的加一个新的，再画一个，记"章框 加 2 个、删 1 个"')
  }),

  shell('m22-local-bw', async (page) => {
    await openEditor(page, 'L_04')
    const btn = await opButtons(page)
    const note = await text(page, '[data-testid=ops-color-note]')
    assert(btn.photo_boxes?.disabled && btn.photo_boxes.title === '黑白图做不了' && btn.seal_boxes?.disabled && btn.seal_boxes.title === '黑白图做不了', `黑白图："照片框…""章框…"置灰：${JSON.stringify([btn.photo_boxes, btn.seal_boxes])}`)
    assert(note === '黑白图：去书脊阴影、去底色、锐化、印章增强、文字增强做不了', `底下那一句照旧：${note}`)
    const tip = await hoverTip(page, '[data-testid=op-btn][data-op=photo_boxes]')
    assert(tip === '黑白图做不了', `"照片框…"的说明气泡：${tip}`)
    await page.screenshot({ path: `${OUT}/m22-local-bw.png` })
    console.log('  ✓ 1 位黑白的页："照片框…""章框…"置灰、气泡"黑白图做不了"，底下那一句照旧')
  }),

  shell(
    'm22-local-history',
    async (page) => {
      const ctx = await openEditor(page, 'L_03')
      await click(page, '[data-testid=ops-versions]:not([disabled])')
      await page.waitForSelector('[data-testid=edit-version][data-version="2"][data-expanded=true] [data-testid=edit-step]', { timeout: 10000 })
      const steps = await page.$$eval('[data-testid=edit-version][data-version="2"] [data-testid=edit-step]', (els) =>
        els.map((s) => ({ type: s.dataset.type, parts: [...s.querySelectorAll(':scope > span')].map((x) => x.textContent.trim()).slice(1) })),
      )
      const want = [
        ['photo_boxes', '照片框', '加 1 个 · 去掉 1 个'],
        ['text_enhance', '文字增强', '框选 2 处'],
        ['seal_boxes', '章框', '1 个'],
        ['adjust', '亮度对比度', '框选 1 处'],
        ['despeckle', '去噪', '去掉框选 1 处'],
      ]
      assert(JSON.stringify(steps.map((s) => [s.type, ...s.parts])) === JSON.stringify(want), `v2 的几步：${JSON.stringify(steps)}`)
      // 指着照片框那一步：加的、去掉的两个框；章框那一步是斜的。
      await page.hover('[data-testid=edit-version][data-version="2"] [data-testid=edit-step][data-index="0"]')
      await page.waitForFunction(() => document.querySelectorAll('[data-testid=edit-stage] [data-testid=mark-shape]').length === 2, { timeout: 10000 })
      const tones = await page.$$eval('[data-testid=edit-stage] [data-testid=mark-shape]', (els) => els.map((e) => e.dataset.tone))
      assert(tones.join() === 'blue,orange', `照片框那一步：加的蓝、去掉的橙：${tones}`)
      await page.screenshot({ path: `${OUT}/m22-local-history.png` })
      await page.hover('[data-testid=edit-version][data-version="2"] [data-testid=edit-step][data-index="2"]')
      await page.waitForFunction(() => document.querySelector('[data-testid=edit-stage] [data-testid=mark-shape]')?.dataset.kind === 'polygon', { timeout: 10000 })
      assert((await opsCalls(page, 'imageops_compare')).length === 1, '位置只问一次 imageops_compare')
      console.log(`  ✓ 历史版本的几步：${want.map((w) => `${w[1]} ${w[2]}`).join('、')}；指着照片框亮出加的、去掉的框，章框是斜的（${ctx.F('L_03').file_name}）`)
    },
    { page: installHistoryFake },
  ),

  shell(
    'm22-local-old-client',
    async (page) => {
      await openEditor(page, 'L_02')
      const btn = await opButtons(page)
      const labels = Object.values(btn).map((b) => b.label)
      assert(labels.length === 17 && !labels.includes('照片框…') && !labels.includes('章框…'), `没有 imageops6：${labels.join(' ')}`)
      await act(page, 'despeckle')
      await act(page, 'whiten')
      await setSlider(page, 'brightness', 20)
      const rows = await page.$$eval('[data-testid=op-row]', (els) =>
        els.map((el) => ({ type: el.dataset.type, local: !!el.querySelector('[data-testid=op-scope], [data-testid=op-photos], [data-testid=op-seals], [data-testid=op-area-count]') })),
      )
      assert(rows.length === 3 && rows.every((r) => !r.local), `行上没有"整页 / 框选"、照片框：${JSON.stringify(rows)}`)
      await page.screenshot({ path: `${OUT}/m22-local-old-client.png` })
      console.log('  ✓ 客户端没有 imageops6：没有"照片框…""章框…"，去噪、亮度那一行没有"整页 / 框选"，去底色那一行没有照片框')
    },
    { init: { capabilities: BEFORE_IMAGEOPS6 }, local: false },
  ),
]

// 临时文件夹在这次跑的最后一张（含 --only 选的）之后删掉：前面失败了也删。
const lastShot = shots.filter((s) => !ONLY || ONLY.has(s.name)).at(-1)
if (lastShot) lastShot.after = dropTemp

export default {
  out: OUT,
  accounts: { [SCANNER]: demoPassword },
  waitUntil: IDLE,
  shots,
}
