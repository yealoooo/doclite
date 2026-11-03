// M12-4 图像处理页、批量处理、修图窗口的"自动"的截图和断言（requirements 5.12"图像处理页""入口"；Mockup
// doclite-image-editor.html 第 2、4 节；client/BRIDGE.md"自动检测、批量处理"）。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=admin123456 npm run screenshots -- --spec scripts/shots/m12-image-batch.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式；/shell/img/ 取图用客户端的 Go 代码）。要先有 `npm run seed` 的 DEMO-A 和演示账号（demo_scanner、
// demo_manager、demo_reviewer，密码 demo123456）。脚本在 DEMO-A 根下建「截图验证 M12-4 批量 <时间>」，下面「盒 A」6 页、「盒 B」4 页
// （A_03 已驳回、A_05 页面之外修成 v2），跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
//
// 桥在页面里模拟（scripts/lib/wails-mock.mjs 的 installImageBatchMock；清理三项、亮度对比度、灰度用 window.__mockCleanup 粗略模拟）：
// 检测返回固定值（角度 −2.4°，几页按页指定测不出、0.2°、没有黑边；方向默认 0°、装订孔默认左边 2 个，M13；弯曲默认 17 × 9 的网格，M14），批量用定时器推进、发 imageedit:batch；处理完的页用 canvas 从原图按合并后的参数生成，真的发到 server 的 edit 接口
// （带 batch_id），撤销真的调 restore；几页按页指定跳过的原因、失败（A_04 图太大、B_03 原图取不到、B_04 第一次失败）。
// 批次记录在 sessionStorage：每张截图是新的浏览器上下文，所以每张自己开始自己的批次。
//
// 截图（docs/screenshots/m12/，或 --out）：
// - m12-batch-page：/image 没选文件夹（m12-batch-empty）→ 选临时文件夹：树带页数，中栏 10 页（两个盒），默认全选，版本号、"已修图"、
//   驳回；反选、全选；筛选"修过的 / 没修过的"；右栏"其中 1 页已驳回"、预览前 3 页（翻页、开右转后刷新）、只选不会变的一页时"这一页
//   不会变"（m12-batch-unchanged）。
// - m12-batch-run：开始处理 10 页 → 进度（m12-batch-running）→ 暂停（m12-batch-paused-user）→ 继续 → 做完：完成 5、跳过 4（参数没有
//   变化 2 页、图太大、原图取不到）、失败 1（m12-batch-result）；处理完的页封面、版本号更新，驳回的页回去待审；接口：edit 带 batch_id、
//   合并后的参数 → 重试失败的 → 页面之外再修一页 → 撤销（确认框 m12-batch-undo-confirm）→ 撤销后列出没动的、失败的
//   （m12-batch-undone；恢复成原图的页不再标"已修图"）→ 再撤销一次失败的。
// - m12-batch-paused：登录失效暂停（m12-batch-paused-auth）→ 继续；上一批暂停着时开始新的一批先确认（m12-batch-new-confirm）；
//   处理中重新加载页面（像关掉客户端）→"客户端关掉时处理停下了"（m12-batch-paused-closed）→ 继续做完。
// - m12-batch-from-files：/files 选两页 → 选择栏"批量处理…"（m12-batch-files-bar）→ /image 带着文件夹和这两页。
// - m12-edit-auto：/image 双击一页打开修图窗口 →"自动"测出 −2.4°（摘要"纠斜 −2.4°（自动）"）→ 手动拖就去掉"自动"→"自动去黑边"
//   （m12-edit-auto-crop）；测不出（m12-edit-auto-none）、0.2°"已经是正的"、没找到黑边。
// - m12-batch-cleanup（M12-5）：盒 B 只开清理一组：去噪点 中、背景白化 大、二值化自动阈值，预览（处理后的说明、预览这一页的阈值、
//   红章会变黑的提示，m12-batch-cleanup-on）→ 二值化手动 150（m12-batch-cleanup-manual）→ 开始处理 4 页：batch_start 的 ops 带这三项，
//   每页的 edit_ops 带上，批次卡片写"去噪点 中、背景白化 大、二值化（阈值 150）"。
// - m12-batch-cleanup-old：M12-4 的客户端（三项报 not_supported_yet）：打开去噪点后三项关掉、禁用，提示升级客户端，预览照常。
// - m12-batch-old-client：客户端有修图、没有批量的命令 → 右栏"请升级客户端"，修图窗口的"自动"也提示升级。
// - m13-batch-orient（M13）：旋转四选一（左转 / 右转 / 180° / 自动转正），自动转正发 orient、不发 rotate，预览 A_01 测出 180°
//   （m13-batch-orient-preview）→ 去装订孔（在自动纠斜和去黑边之间，预览写"擦除 2 处（装订孔 2 处）"，m13-batch-holes）→ 开始处理：
//   A_01 转 180°、带 2 个装订孔的框，测不出方向的 A_06 rotate 不变（做完的卡片 m13-batch-orient）。
// - m13-batch-color（M13）：盒 B 只开颜色一组：亮度 10、对比度 20、灰度，预览（m13-batch-color-preview）→ 两项都是 0 不能开始、灰度和
//   二值化都开提示以二值化为准（m13-batch-adjust-zero）→ 开始处理 4 页：彩色的 B_01 写 grayscale，灰度的 B_02 不写（m13-batch-color）。
// - m14-batch-more（M14）：盒 B 只开弯曲矫正、书脊阴影、锐化 小（各项按生效顺序，默认都关），预览 B_01 写"弯曲矫正、…书脊阴影、…
//   锐化 小"（m14-batch-preview）、测不出弯曲的 B_02 不写弯曲矫正 → 开始处理 4 页：batch_start 的 ops 是 {dewarp, spine, sharpen}，
//   B_01 写 17 × 9 的网格、B_02 不写，卡片写"弯曲矫正、书脊阴影、锐化 小"（m14-batch-more）。
// - m12-image-browser：浏览器里 /image 提示"请在客户端中使用"。

import { createHash } from 'node:crypto'
import { mkdirSync } from 'node:fs'

import { makeScanPage } from '../lib/scan-pages.mjs'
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

function pageBytes(seed, pageNo) {
  const p = makeScanPage({ seed, pageNo })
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

let ctxPromise = null
let temp = null

/**
 * 登录几个账号，在 DEMO-A 根下建临时文件夹：盒 A（A_01…A_06）、盒 B（B_01…B_04），只做一次。A_03 分给审核员后驳回；A_05 页面之外
 * 修成 v2（纠斜 1.5°）。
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
    const name = `截图验证 M12-4 批量 ${stamp()}`
    const top = await adminApi('POST', '/api/folders', { parent_id: project.root_folder_id, folder_name: name, remark: 'M12-4 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name }
    const boxA = await adminApi('POST', '/api/folders', { parent_id: top.id, folder_name: '盒 A' })
    const boxB = await adminApi('POST', '/api/folders', { parent_id: top.id, folder_name: '盒 B' })
    const seed = `M12-4 ${stamp()} ${Math.random()}`
    const files = {}
    let n = 0
    for (const [box, prefix, count] of [
      [boxA, 'A', 6],
      [boxB, 'B', 4],
    ]) {
      for (let i = 1; i <= count; i++) {
        const fname = `${prefix}_${String(i).padStart(2, '0')}.png`
        const res = await uploadPage(scanner, box.id, fname, pageBytes(seed, ++n))
        files[fname.slice(0, 4)] = { file_id: res.file_id, file_name: res.file_name, snapshot_id: res.snapshot_id, folder_id: box.id }
      }
    }
    await mgr('POST', `/api/projects/${project.id}/review-assignments`, { reviewer_id: r.id, file_ids: [files.A_03.file_id] })
    await rev('POST', `/api/files/${files.A_03.file_id}/review`, { result: 'rejected', reject_reasons: ['skew'] })
    await editPage(scanner, files.A_05.file_id, 1, { deskew: { angle: 1.5 } }, pageBytes(seed, 105))
    return { project, admin: adminApi, scanner, mgr, rev, top, boxA, boxB, files, F: (k) => files[k], seed }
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

/** 批量模拟的设置：按页指定检测结果和处理结果。 */
async function batchCfg(extra = {}) {
  const ctx = await context()
  const F = ctx.F
  return {
    stepMs: 450,
    deskew: -2.4,
    angles: { [F('A_06').file_id]: null, [F('A_02').file_id]: 0.2 },
    noCrop: [F('A_06').file_id, F('A_02').file_id],
    outcomes: {
      [F('A_04').file_id]: 'too_large',
      [F('B_03').file_id]: 'source_unavailable',
      [F('B_04').file_id]: 'fail_once',
    },
    undoOutcomes: { [F('B_02').file_id]: 'fail_once' },
    ...extra,
  }
}

/** 壳模式的页面：用 user 的会话，装上桥的模拟和批量的模拟。 */
async function shellInit(page, user, { cfg, extra } = {}) {
  const ctx = await context()
  await useShellSession(page, BASE, ctx[user].cookie())
  await installWailsMock(page, { serverUrl: SERVER })
  await installImageBatchMock(page, cfg ?? (await batchCfg()))
  if (extra) await page.evaluateOnNewDocument(extra)
}

// ---------- 页面上的操作 ----------

async function openImage(page, folderId) {
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/image${folderId ? `?folder=${folderId}` : ''}`, { waitUntil: IDLE })
  await waitList(page)
}

async function waitList(page) {
  await page.waitForFunction(
    () => {
      const el = document.querySelector('[data-testid=image-page]')
      return el && el.dataset.batchSupport !== 'checking' && (el.dataset.list === 'ready' || el.dataset.list === 'idle')
    },
    { timeout: 20000, polling: 100 },
  )
  await sleep(300)
}

/** 页面上的状态：选中数、每格、面板、卡片。 */
function imageData(page) {
  return page.evaluate(() => {
    const text = (sel) => document.querySelector(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    // 列表的每一项：页名和原因之间空一格。
    const items = (id) =>
      [...document.querySelectorAll(`[data-testid=${id}] [data-testid=batch-item]`)].map((el) =>
        (el.children.length ? [...el.children].map((c) => c.textContent.trim()).join(' ') : el.textContent).replace(/\s+/g, ' ').trim(),
      )
    const cells = {}
    for (const el of document.querySelectorAll('[data-testid=image-cell]')) {
      cells[el.dataset.fileId] = {
        selected: el.dataset.selected === 'true',
        version: Number(el.dataset.version),
        edited: el.dataset.edited === 'true',
        review: el.dataset.review,
        batch: el.dataset.batch ?? null,
        tag: el.querySelector('[data-testid=image-cell-version]')?.textContent.trim(),
      }
    }
    const card = document.querySelector('[data-testid=batch-card]')
    return {
      selected: text('[data-testid=image-selected-count]'),
      cells,
      rejected: text('[data-testid=batch-rejected]'),
      ops: document.querySelector('[data-testid=batch-panel]')?.dataset.ops ?? null,
      preview: { ...(document.querySelector('[data-testid=batch-preview]')?.dataset ?? {}) },
      previewPos: text('[data-testid=batch-preview-pos]'),
      startText: text('[data-testid=batch-start]'),
      startReason: document.querySelector('[data-testid=batch-start]')?.dataset.reason ?? null,
      card: card ? { ...card.dataset } : null,
      cardTitle: text('[data-testid=batch-card-title]'),
      counts: text('[data-testid=batch-counts]'),
      paused: text('[data-testid=batch-paused]'),
      skipped: items('batch-skipped'),
      failed: items('batch-failed'),
      undoSkipped: items('batch-undo-skipped'),
      undoFailed: items('batch-undo-failed'),
    }
  })
}

/** 等批次卡片到某个状态（pred 可以再看卡片上的字）。 */
async function waitCard(page, state, timeout = 30000) {
  await page.waitForSelector(`[data-testid=batch-card][data-state=${state}]`, { timeout })
  await sleep(200)
}

async function waitPreview(page) {
  await page.waitForSelector('[data-testid=batch-preview][data-state=ready]', { timeout: 15000 })
  await sleep(200)
}

async function click(page, sel) {
  await page.waitForSelector(sel, { visible: true, timeout: 10000 })
  await page.click(sel)
}

async function confirmAlert(page, text) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  const ok = await page.evaluateHandle(
    (t) => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === t),
    text,
  )
  assert(ok.asElement(), `确认框里没有按钮「${text}」`)
  await ok.asElement().click()
  await page.waitForFunction(() => !document.querySelector('[role=alertdialog]') && document.body.style.pointerEvents !== 'none', { timeout: 10000 })
  await sleep(150)
}

async function alertText(page) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  await sleep(250)
  return page.$eval('[role=alertdialog]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
}

/** 等修图窗口载入好这一页、预览出来。 */
async function waitEdit(page, fileId) {
  await page.waitForFunction(
    (fid) => {
      const el = document.querySelector('[data-testid=image-edit]')
      return el && el.dataset.fileId === fid && el.dataset.state === 'ready' && el.dataset.preview === 'ready'
    },
    { timeout: 15000, polling: 50 },
    fileId,
  )
  await sleep(250)
}

function editData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-edit]')
    const text = (sel) => el?.querySelector(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    return {
      deskew: text('[data-testid=edit-deskew-value]'),
      afterVersion: text('[data-testid=edit-after-version]'),
      deskewNote: text('[data-testid=edit-auto-note][data-item=deskew]'),
      deskewTone: el?.querySelector('[data-testid=edit-auto-note][data-item=deskew]')?.dataset.tone ?? null,
      cropNote: text('[data-testid=edit-auto-note][data-item=crop]'),
      cropTone: el?.querySelector('[data-testid=edit-auto-note][data-item=crop]')?.dataset.tone ?? null,
    }
  })
}

function calls(page, cmd) {
  return page.evaluate((c) => window.__shell.calls.filter((x) => x.cmd === c).map((x) => x.args), cmd)
}

async function setDeskew(page, angle) {
  await page.evaluate((a) => {
    const el = document.querySelector('[data-testid=edit-deskew]')
    const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set
    set.call(el, String(a))
    el.dispatchEvent(new Event('input', { bubbles: true }))
    el.dispatchEvent(new Event('change', { bubbles: true }))
  }, angle)
}

const cellSel = (fid) => `[data-testid=image-cell][data-file-id="${fid}"]`

/** 批量面板的清理三项（M12-5；二值化 M13 起在颜色一组里）。 */
function batchClean(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=batch-panel]')
    const text = (sel) => el?.querySelector(sel)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    const ops = {}
    for (const b of el?.querySelectorAll('[data-testid=batch-op]') ?? []) {
      if (['despeckle', 'whiten', 'binarize'].includes(b.dataset.op)) ops[b.dataset.op] = { on: b.dataset.on === 'true', disabled: b.disabled }
    }
    return {
      unsupported: el?.querySelector('[data-testid=batch-clean]')?.dataset.unsupported === 'true',
      ops,
      auto: text('[data-testid=batch-binarize-auto]'),
      warn: text('[data-testid=batch-binarize-warn]'),
      old: text('[data-testid=batch-clean-old]'),
      preview: document.querySelector('[data-testid=batch-preview]')?.textContent.replace(/\s+/g, ' ').trim() ?? '',
    }
  })
}

// ---------- 截图 ----------

const shots = [
  {
    name: 'm12-batch-page',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await waitList(page)
      await page.waitForSelector('[data-testid=image-pick-folder]', { timeout: 10000 })
      await page.screenshot({ path: `${OUT}/m12-batch-empty.png` })
      console.log('  ✓ /image 没选文件夹："在左边选一个文件夹"')

      await openImage(page, ctx.top.id)
      await page.waitForSelector(`[data-testid=tree-folder-count][data-folder-id="${ctx.boxA.id}"]`, { timeout: 10000 })
      const counts = await page.evaluate(() => Object.fromEntries([...document.querySelectorAll('[data-testid=tree-folder-count]')].map((el) => [el.dataset.folderId, el.textContent.trim()])))
      assert(counts[ctx.boxA.id] === '6 页' && counts[ctx.boxB.id] === '4 页' && counts[ctx.top.id] === '0 页', `树上的页数：${JSON.stringify(counts)}`)
      await page.waitForFunction((id) => document.querySelector(id)?.dataset.edited === 'true', { timeout: 10000 }, cellSel(F('A_05').file_id))
      let d = await imageData(page)
      assert(Object.keys(d.cells).length === 10 && d.selected === '已选 10 / 10 页', `中栏两个盒共 10 页、默认全选：${d.selected} ${Object.keys(d.cells).length}`)
      const a5 = d.cells[F('A_05').file_id]
      assert(a5.version === 2 && a5.tag === 'v2 已修图', `A_05：${JSON.stringify(a5)}`)
      assert(d.cells[F('A_03').file_id].review === 'rejected' && d.cells[F('A_01').file_id].tag === 'v1', 'A_03 驳回、A_01 v1')
      assert(d.rejected === '其中 1 页已驳回，处理后回去再审', `已驳回：${d.rejected}`)
      const label = await page.$eval('[data-testid=image-folder-path]', (el) => el.textContent.trim())
      assert(label === ctx.top.folder_name, `标题旁的文件夹：${label}`)
      console.log('  ✓ 选临时文件夹：树带页数（盒 A 6 页、盒 B 4 页），中栏两个盒 10 页、默认全选；A_05 "v2 已修图"、A_03 驳回；"其中 1 页已驳回"')

      // 反选、全选、单击、Shift 连选。
      await click(page, '[data-testid=image-invert]')
      assert((await imageData(page)).selected === '已选 0 / 10 页', '反选后 0 页')
      await click(page, cellSel(F('A_02').file_id))
      await page.keyboard.down('Shift')
      await page.click(cellSel(F('A_05').file_id))
      await page.keyboard.up('Shift')
      d = await imageData(page)
      assert(d.selected === '已选 4 / 10 页' && d.cells[F('A_03').file_id].selected && !d.cells[F('A_01').file_id].selected, `单击、Shift 连选：${d.selected}`)
      await click(page, '[data-testid=image-select-all]')
      assert((await imageData(page)).selected === '已选 10 / 10 页', '全选')
      console.log('  ✓ 反选、单击、Shift 连选、全选')

      // 筛选。
      await click(page, '[data-testid=image-filter][data-filter=edited]')
      await sleep(200)
      d = await imageData(page)
      assert(Object.keys(d.cells).length === 1 && d.cells[F('A_05').file_id] && d.selected === '已选 1 / 1 页', `修过的：${d.selected}`)
      await page.screenshot({ path: `${OUT}/m12-batch-filter-edited.png` })
      await click(page, '[data-testid=image-filter][data-filter=unedited]')
      await sleep(200)
      d = await imageData(page)
      assert(Object.keys(d.cells).length === 9 && !d.cells[F('A_05').file_id] && d.selected === '已选 0 / 9 页', `没修过的（选择只留看得见的）：${d.selected}`)
      await click(page, '[data-testid=image-filter][data-filter=all]')
      await click(page, '[data-testid=image-select-all]')
      console.log('  ✓ 筛选"修过的"1 页、"没修过的"9 页（看不见的不算选中）')

      // 预览前 3 页：A_01、A_02、A_03。
      await waitPreview(page)
      d = await imageData(page)
      assert(d.preview.fileId === F('A_01').file_id && d.previewPos === '1 / 3' && d.preview.changed === 'true', `预览第 1 页：${JSON.stringify(d.preview)}`)
      assert(JSON.parse(d.ops).deskew === true && JSON.parse(d.ops).crop?.mode === 'cut' && !JSON.parse(d.ops).rotate, `默认开自动纠斜、去黑边（裁掉）：${d.ops}`)
      // 只看 A_01 的：筛选"修过的"时 A_05 的预览可能已经发出去（换回全部后结果作废），不一定是最后一次调用。
      let pv = (await calls(page, 'imageedit_batch_preview')).filter((a) => a.fileId === F('A_01').file_id).at(-1)
      assert(pv && pv.ops.deskew === true && pv.ops.crop.mode === 'cut', `batch_preview 的参数：${JSON.stringify(pv)}`)
      const after = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(after.includes('纠斜 −2.4°（自动）') && after.includes('裁剪（自动）'), `处理后的说明：${after}`)
      await click(page, '[data-testid=batch-preview-next]')
      await waitPreview(page)
      d = await imageData(page)
      assert(d.preview.fileId === F('A_02').file_id && d.previewPos === '2 / 3', `翻到第 2 页：${d.preview.fileId}`)
      // A_02 测出 0.2°、没有黑边：不会变。
      assert(d.preview.changed === 'false', 'A_02 处理后参数不变')
      await page.waitForSelector('[data-testid=batch-preview-unchanged]', { timeout: 3000 })
      await click(page, '[data-testid=batch-rotate][data-value="90"]')
      await waitPreview(page)
      d = await imageData(page)
      assert(JSON.parse(d.ops).rotate === 90 && d.preview.changed === 'true', `开右转后刷新预览：${d.ops} ${d.preview.changed}`)
      pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      assert(pv.ops.rotate === 90 && pv.fileId === F('A_02').file_id, `右转的预览：${JSON.stringify(pv)}`)
      await click(page, '[data-testid=batch-op][data-op=rotate]')
      await waitPreview(page)
      await page.screenshot({ path: `${OUT}/m12-batch-unchanged.png` })
      const n = (await calls(page, 'imageedit_batch_preview')).length
      await click(page, '[data-testid=batch-preview-refresh]')
      await waitPreview(page)
      assert((await calls(page, 'imageedit_batch_preview')).length === n + 1, '刷新预览再取一次')
      await click(page, '[data-testid=batch-preview-prev]')
      await waitPreview(page)
      console.log('  ✓ 预览前 3 页：处理前后并排、可翻、可刷新；开右转后重取；测出 0.2°、没黑边的页"这一页不会变"')
      d = await imageData(page)
      assert(d.startText === '开始处理 10 页' && !d.startReason && !d.card, `开始按钮：${d.startText} ${d.startReason}`)
    },
  },
  {
    name: 'm12-batch-run',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.top.id)
      await waitPreview(page)
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'running')
      await page.waitForSelector('[data-testid=image-cell][data-batch=processing]', { timeout: 10000 })
      let d = await imageData(page)
      assert(d.cardTitle === '正在处理' && /还剩 \d+ 页/.test(d.counts), `处理中：${d.cardTitle} ${d.counts}`)
      assert(d.startReason === '正在处理上一批，等它做完（或暂停）再开始', `处理中不能再开始：${d.startReason}`)
      const start = (await calls(page, 'imageedit_batch_start')).at(-1)
      assert(start.label === ctx.top.folder_name && start.fileIds.length === 10 && start.fileIds[0] === F('A_01').file_id && start.ops.deskew === true, `batch_start：${JSON.stringify({ ...start, fileIds: start.fileIds.length })}`)
      await page.screenshot({ path: `${OUT}/m12-batch-running.png` })
      console.log(`  ✓ 开始处理 10 页：label「${start.label}」，按页的进度、处理中的页在网格上标出来`)

      // 暂停 → 继续。
      await click(page, '[data-testid=batch-pause]')
      await waitCard(page, 'paused')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-cell][data-batch=processing]'), { timeout: 15000 })
      d = await imageData(page)
      assert(d.paused === '已暂停，点"继续"接着做' && d.cardTitle === '已暂停', `暂停：${d.paused}`)
      await page.screenshot({ path: `${OUT}/m12-batch-paused-user.png` })
      await click(page, '[data-testid=batch-resume]')
      await waitCard(page, 'finished', 60000)
      console.log('  ✓ 暂停（正在处理的做完）→ 继续 → 做完')

      // 结果：完成 5、跳过 4（A_02 测出 0.2°、A_06 测不出，又都没黑边：参数没变）、失败 1。
      d = await imageData(page)
      assert(d.cardTitle === '上一次批量' && d.counts === '完成 5 页 · 跳过 4 页 · 失败 1 页', `结果：${d.counts}`)
      const skipped = d.skipped.join('|')
      assert(
        skipped.includes('盒 A/A_02.png 参数没有变化') &&
          skipped.includes('盒 A/A_06.png 参数没有变化') &&
          skipped.includes('盒 A/A_04.png 图太大，不能在本机修') &&
          skipped.includes('盒 B/B_03.png 原图取不到') &&
          d.skipped.length === 4,
        `跳过的：${skipped}`,
      )
      assert(d.failed.length === 1 && d.failed[0].includes('盒 B/B_04.png') && d.failed[0].includes('无法连接服务器'), `失败的：${d.failed.join('|')}`)
      // 处理完的页封面、版本号更新；驳回的页回去待审（SSE）。
      await page.waitForFunction(
        (a1, a5, a3) => {
          const c = (id) => document.querySelector(`[data-testid=image-cell][data-file-id="${id}"]`)?.dataset
          return c(a1)?.version === '2' && c(a1)?.edited === 'true' && c(a5)?.version === '3' && c(a3)?.review === 'pending'
        },
        { timeout: 15000 },
        F('A_01').file_id,
        F('A_05').file_id,
        F('A_03').file_id,
      )
      d = await imageData(page)
      assert(d.cells[F('A_04').file_id].version === 1 && d.cells[F('A_04').file_id].batch === 'skipped', 'A_04 跳过、还是 v1')
      await page.screenshot({ path: `${OUT}/m12-batch-result.png` })
      const batchId = d.card.batchId
      const s1 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1)
      assert(s1.snapshot_type === 'edit' && s1.edit_ops?.batch_id === batchId && s1.edit_ops.settings.deskew?.angle === -2.4 && s1.edit_ops.settings.deskew.auto === true && s1.edit_ops.settings.crop?.auto === true, `A_01 的 v2：${JSON.stringify(s1.edit_ops)}`)
      const s5 = (await snapshotsOf(ctx, F('A_05').file_id)).at(-1)
      assert(s5.version_no === 3 && s5.edit_ops.settings.deskew.angle === -2.4, `A_05 的 v3：${JSON.stringify(s5.edit_ops)}`)
      const r3 = await ctx.rev('GET', `/api/files/${F('A_03').file_id}/reviews`)
      assert(r3.review_status === 'pending' && r3.review_round === 2, `A_03 回去再审：${r3.review_status} ${r3.review_round}`)
      console.log(`  ✓ 结果：完成 5、跳过 4（参数没有变化 2 页、图太大、原图取不到）、失败 1；封面、版本号更新（A_01 v2、A_05 v3），A_03 回去待审；edit_ops 带 batch_id`)

      // 重试失败的。
      await click(page, '[data-testid=batch-retry]')
      await page.waitForFunction(() => document.querySelector('[data-testid=batch-counts]')?.textContent.includes('完成 6 页'), { timeout: 30000 })
      await waitCard(page, 'finished')
      d = await imageData(page)
      assert(d.counts === '完成 6 页 · 跳过 4 页' && !d.failed.length, `重试失败的：${d.counts}`)
      const retry = (await calls(page, 'imageedit_batch_resume')).at(-1)
      assert(retry.retryFailed === true, `resume retryFailed：${JSON.stringify(retry)}`)
      console.log('  ✓ 重试失败的：B_04 做完，完成 6 页')

      // 页面之外又修了 B_01 → 撤销时它不动。
      await editPage(ctx.scanner, F('B_01').file_id, 2, { rotate: 90 }, pageBytes(ctx.seed, 201))
      await click(page, '[data-testid=batch-undo]')
      const t = await alertText(page)
      assert(t.includes('每页恢复到批量之前的版本') && t.includes('之后又被人改过的页不动'), `撤销的确认框：${t}`)
      await page.screenshot({ path: `${OUT}/m12-batch-undo-confirm.png` })
      await confirmAlert(page, '撤销这次批量')
      await waitCard(page, 'undone', 60000)
      d = await imageData(page)
      assert(d.cardTitle === '上一次批量（已撤销）' && d.counts === '已撤销 4 页 · 没动 1 页 · 失败 1 页', `撤销后：${d.counts}`)
      assert(d.undoSkipped.length === 1 && d.undoSkipped[0] === '盒 B/B_01.png', `没撤销的：${d.undoSkipped.join('|')}`)
      assert(d.undoFailed.length === 1 && d.undoFailed[0].includes('盒 B/B_02.png'), `撤销失败的：${d.undoFailed.join('|')}`)
      // 撤销成原图的页（A_01、A_03、B_04 都是 v3）不再标"已修图"（内容回到原件，用户 2026-11-02）；A_05 恢复成批量之前的修图
      // 版本 v2（→ v4）、B_01 没动、B_02 撤销失败，都还标"已修图"。
      const undoneIds = ['A_01', 'A_03', 'B_04'].map((n) => F(n).file_id)
      await page.waitForFunction(
        (ids, a5) => {
          const c = (id) => document.querySelector(`[data-testid=image-cell][data-file-id="${id}"]`)?.dataset
          return ids.every((id) => c(id)?.version === '3' && c(id)?.edited !== 'true') && c(a5)?.version === '4'
        },
        { timeout: 15000 },
        undoneIds,
        F('A_05').file_id,
      )
      d = await imageData(page)
      const tags = Object.fromEntries(['A_01', 'A_03', 'B_04', 'A_05', 'B_01', 'B_02'].map((n) => [n, d.cells[F(n).file_id].tag]))
      assert(
        tags.A_01 === 'v3' && tags.A_03 === 'v3' && tags.B_04 === 'v3' && tags.A_05 === 'v4 已修图' && tags.B_01 === 'v3 已修图' && tags.B_02 === 'v2 已修图',
        `撤销后的"已修图"：${JSON.stringify(tags)}`,
      )
      await page.screenshot({ path: `${OUT}/m12-batch-undone.png` })
      const u1 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1)
      assert(u1.snapshot_type === 'restore' && u1.version_no === 3 && u1.edit_ops?.source_version_no === 1, `A_01 撤销成 v3 restore：${JSON.stringify(u1.edit_ops)}`)
      const b1 = (await snapshotsOf(ctx, F('B_01').file_id)).at(-1)
      assert(b1.version_no === 3 && b1.snapshot_type === 'edit', `B_01 之后被改过，没动：v${b1.version_no} ${b1.snapshot_type}`)
      console.log('  ✓ 撤销：确认框写明每页恢复到批量之前的版本、之后又被人改过的页不动；撤销后列出没动的 B_01、失败的 B_02；恢复成原图的 A_01、A_03、B_04 不再标"已修图"，A_05 恢复成修图版本 v4、仍标')

      // 再撤销一次失败的。
      await click(page, '[data-testid=batch-resume-undo]')
      await page.waitForFunction(() => document.querySelector('[data-testid=batch-counts]')?.textContent.startsWith('已撤销 5 页'), { timeout: 30000 })
      await waitCard(page, 'undone')
      d = await imageData(page)
      assert(d.counts === '已撤销 5 页 · 没动 1 页' && !d.undoFailed.length, `再撤销一次：${d.counts}`)
      console.log('  ✓ 再撤销一次失败的：B_02 也撤销了')
    },
  },
  {
    name: 'm12-batch-paused',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner', { cfg: { stepMs: 700 } })
    },
    async prepare(page) {
      const ctx = await context()
      await openImage(page, ctx.boxB.id)
      // 旋转 180°（每页都会变），不开纠斜、去黑边。
      await click(page, '[data-testid=batch-rotate][data-value="180"]')
      await click(page, '[data-testid=batch-op][data-op=deskew]')
      await click(page, '[data-testid=batch-op][data-op=crop]')
      await waitPreview(page)
      let d = await imageData(page)
      assert(JSON.stringify(JSON.parse(d.ops)) === '{"rotate":180}' && d.startText === '开始处理 4 页', `只开 180°：${d.ops} ${d.startText}`)

      // 登录失效：壳自己暂停。
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'running')
      await page.evaluate(() => window.__mockBatch.pause('auth_required'))
      await waitCard(page, 'paused')
      d = await imageData(page)
      assert(d.card.pausedReason === 'auth_required' && d.paused === '登录失效了，处理已暂停：重新登录后点"继续"', `登录失效：${d.paused}`)
      await page.screenshot({ path: `${OUT}/m12-batch-paused-auth.png` })
      await click(page, '[data-testid=batch-resume]')
      await waitCard(page, 'finished', 30000)
      console.log('  ✓ 登录失效暂停：写明原因，点"继续"做完')

      // 上一批暂停着时开始新的一批：先确认。
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'running')
      await click(page, '[data-testid=batch-pause]')
      await waitCard(page, 'paused')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-cell][data-batch=processing]'), { timeout: 15000 })
      await click(page, '[data-testid=batch-start]')
      const t = await alertText(page)
      assert(t.includes('开始新的一批？') && t.includes('暂停着') && t.includes('也不能再继续或撤销'), `开始新的一批的确认：${t}`)
      await page.screenshot({ path: `${OUT}/m12-batch-new-confirm.png` })
      await confirmAlert(page, '取消')
      assert((await calls(page, 'imageedit_batch_start')).length === 2, '取消了就没开始')
      console.log('  ✓ 上一批暂停着没做完时开始新的一批：先确认（取消就不开始）')

      // 处理中重新加载页面（像关掉客户端再打开）：暂停（closed），点"继续"接着做。
      await click(page, '[data-testid=batch-resume]')
      await waitCard(page, 'running')
      await page.reload({ waitUntil: IDLE })
      await waitList(page)
      await waitCard(page, 'paused')
      d = await imageData(page)
      assert(d.card.pausedReason === 'closed' && d.paused === '客户端关掉时处理停下了，点"继续"接着做没做完的页', `关掉客户端：${d.paused}`)
      await page.screenshot({ path: `${OUT}/m12-batch-paused-closed.png` })
      await click(page, '[data-testid=batch-resume]')
      await waitCard(page, 'finished', 30000)
      d = await imageData(page)
      assert(d.counts === '完成 4 页 · 跳过 0 页', `做完：${d.counts}`)
      console.log('  ✓ 处理中关掉客户端（重新加载）：暂停、原因"客户端关掉时处理停下了"，继续做完')
    },
  },
  {
    name: 'm12-batch-from-files',
    path: '/files',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      const origin = new URL(page.url()).origin
      await page.goto(`${origin}/files?folder=${ctx.boxA.id}`, { waitUntil: IDLE })
      await page.waitForSelector('[data-testid=files-page][data-list=ready]', { timeout: 15000 })
      await click(page, `[data-testid=file-cell][data-file-id="${F('A_02').file_id}"]`)
      // 加选：macOS 上是 ⌘（Ctrl+单击在 macOS 上是右键）。
      const mod = process.platform === 'darwin' ? 'Meta' : 'Control'
      await page.keyboard.down(mod)
      await page.click(`[data-testid=file-cell][data-file-id="${F('A_04').file_id}"]`)
      await page.keyboard.up(mod)
      await page.waitForSelector('[data-testid=selection-bar] [data-testid=bar-batch-image]', { timeout: 5000 })
      await page.screenshot({ path: `${OUT}/m12-batch-files-bar.png` })
      await click(page, '[data-testid=bar-batch-image]')
      await page.waitForFunction(() => location.pathname === '/image', { timeout: 10000 })
      await waitList(page)
      const url = new URL(page.url())
      assert(url.searchParams.get('folder') === ctx.boxA.id, `带上了文件夹：${url.search}`)
      const d = await imageData(page)
      assert(d.selected === '已选 2 / 6 页' && d.cells[F('A_02').file_id].selected && d.cells[F('A_04').file_id].selected, `预先选好两页：${d.selected}`)
      assert(d.startText === '开始处理 2 页', `开始按钮：${d.startText}`)
      await waitPreview(page)
      console.log('  ✓ /files 选两页 →"批量处理…"跳到 /image：带上盒 A 和这两页（已选 2 / 6 页）')
    },
  },
  {
    name: 'm12-edit-auto',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner')
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxA.id)
      // A_01：自动测出 −2.4°。
      await page.click(cellSel(F('A_01').file_id), { count: 2 })
      await waitEdit(page, F('A_01').file_id)
      // A_01 撤销后的参数是 {}：先看清楚。
      await click(page, '[data-testid=image-edit] [data-testid=edit-deskew-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=deskew]', { timeout: 5000 })
      await waitEdit(page, F('A_01').file_id)
      let d = await editData(page)
      assert(d.deskew === '−2.4°' && d.deskewNote === '自动测出 −2.4°，可以再拖' && d.afterVersion.endsWith('纠斜 −2.4°（自动）'), `自动纠斜：${d.deskew} ${d.deskewNote} ${d.afterVersion}`)
      const det = (await calls(page, 'imageedit_detect')).at(-1)
      assert(det.fileId === F('A_01').file_id && det.detect.join() === 'deskew' && !det.settings.deskew, `detect 的参数：${JSON.stringify(det)}`)
      await page.screenshot({ path: `${OUT}/m12-edit-auto-deskew.png` })
      // 手动拖：去掉"自动"。
      await setDeskew(page, -2)
      await waitEdit(page, F('A_01').file_id)
      d = await editData(page)
      assert(d.afterVersion.endsWith('纠斜 −2°') && !d.deskewNote, `手动拖去掉"自动"：${d.afterVersion}`)
      // 自动去黑边（方式用现在选的：涂白）。
      await click(page, '[data-testid=image-edit] [data-testid=edit-crop-mode][data-mode=fill]')
      await click(page, '[data-testid=image-edit] [data-testid=edit-crop-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=crop]', { timeout: 5000 })
      await waitEdit(page, F('A_01').file_id)
      d = await editData(page)
      assert(d.cropNote?.startsWith('自动框住纸面') && d.afterVersion.endsWith('纠斜 −2°、框外涂白（自动）'), `自动去黑边：${d.cropNote} ${d.afterVersion}`)
      const last = (await calls(page, 'imageedit_preview')).at(-1)
      assert(last.settings.crop?.mode === 'fill' && last.settings.crop.auto === true && last.settings.crop.w > 1000, `预览带上自动的框：${JSON.stringify(last.settings.crop)}`)
      await page.screenshot({ path: `${OUT}/m12-edit-auto-crop.png` })
      console.log('  ✓ "自动"测出 −2.4°（摘要写"（自动）"）；手动拖就去掉"自动"；"自动去黑边"用现在选的涂白，框带 auto')

      // A_06：测不出、没黑边。
      await click(page, '[data-testid=image-edit] [data-testid=edit-close]')
      await confirmAlert(page, '放弃修改')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      await page.click(cellSel(F('A_06').file_id), { count: 2 })
      await waitEdit(page, F('A_06').file_id)
      await click(page, '[data-testid=image-edit] [data-testid=edit-deskew-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=deskew]', { timeout: 5000 })
      await click(page, '[data-testid=image-edit] [data-testid=edit-crop-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=crop]', { timeout: 5000 })
      d = await editData(page)
      assert(d.deskewNote.startsWith('测不出倾斜角度') && d.deskewTone === 'warn' && d.deskew === '0°', `测不出：${d.deskewNote}`)
      assert(d.cropNote.startsWith('没找到黑边') && d.afterVersion.endsWith('没有调整'), `没找到黑边：${d.cropNote} ${d.afterVersion}`)
      await page.screenshot({ path: `${OUT}/m12-edit-auto-none.png` })
      // A_02（同一窗口翻页）：0.2° →"已经是正的"，纠斜清掉。
      await click(page, '[data-testid=image-edit] [data-testid=edit-rotate-right]')
      await setDeskew(page, 3)
      await waitEdit(page, F('A_06').file_id)
      await click(page, '[data-testid=image-edit] [data-testid=edit-close]')
      await confirmAlert(page, '放弃修改')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      await page.click(cellSel(F('A_02').file_id), { count: 2 })
      await waitEdit(page, F('A_02').file_id)
      await setDeskew(page, 1.5)
      await waitEdit(page, F('A_02').file_id)
      await click(page, '[data-testid=image-edit] [data-testid=edit-deskew-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=deskew]', { timeout: 5000 })
      await waitEdit(page, F('A_02').file_id)
      d = await editData(page)
      assert(d.deskewNote === '已经是正的（测出 0.2°），不用纠斜' && d.deskew === '0°', `已经是正的：${d.deskewNote} ${d.deskew}`)
      console.log('  ✓ 测不出"测不出倾斜角度"、没找到黑边"没找到黑边"；测出 0.2°"已经是正的"，纠斜清掉')
    },
  },
  {
    name: 'm12-batch-cleanup',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner', { cfg: { stepMs: 300 } })
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxB.id)
      await waitPreview(page)
      let c = await batchClean(page)
      assert(Object.keys(c.ops).join() === 'despeckle,whiten,binarize' && Object.values(c.ops).every((o) => !o.on && !o.disabled) && !c.warn, `清理三项默认关：${JSON.stringify(c)}`)
      // 只开清理：关掉自动纠斜、去黑边；去噪点 中（点档就打开）、背景白化 大、二值化（开关，默认自动阈值）。
      await click(page, '[data-testid=batch-op][data-op=deskew]')
      await click(page, '[data-testid=batch-op][data-op=crop]')
      await click(page, '[data-testid=batch-clean-level][data-op=despeckle][data-level=medium]')
      await click(page, '[data-testid=batch-clean-level][data-op=whiten][data-level=large]')
      await click(page, '[data-testid=batch-op][data-op=binarize]')
      await waitPreview(page)
      let d = await imageData(page)
      assert(d.ops === '{"despeckle":"medium","whiten":"large","binarize":{"threshold":0}}', `ops：${d.ops}`)
      let pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      assert(JSON.stringify(pv.ops) === d.ops && pv.fileId === F('B_01').file_id, `batch_preview 的参数：${JSON.stringify(pv)}`)
      c = await batchClean(page)
      assert(c.preview.includes('去噪点 中、背景白化 大、二值化（自动阈值）'), `处理后的说明：${c.preview}`)
      assert(/^每页自己算阈值（预览这一页 \d+）$/.test(c.auto ?? '') && c.warn === '转成纯黑白，红章会变黑，慎用', `自动阈值：${c.auto} ${c.warn}`)
      await page.screenshot({ path: `${OUT}/m12-batch-cleanup-on.png` })
      console.log(`  ✓ 清理一组：去噪点 中、背景白化 大、二值化"${c.auto}"，提示红章会变黑；预览的 ops 带这三项`)

      // 手动阈值 150（每页用同一个）。
      await click(page, '[data-testid=batch-binarize-mode][data-mode=manual]')
      await page.waitForSelector('[data-testid=batch-binarize-threshold]', { visible: true, timeout: 3000 })
      await page.click('[data-testid=batch-binarize-threshold]', { count: 3 })
      await page.type('[data-testid=batch-binarize-threshold]', '150')
      await page.keyboard.press('Tab')
      await page.waitForFunction(() => document.querySelector('[data-testid=batch-panel]')?.dataset.ops.includes('"threshold":150'), { timeout: 3000 })
      await waitPreview(page)
      d = await imageData(page)
      pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      c = await batchClean(page)
      assert(d.ops === '{"despeckle":"medium","whiten":"large","binarize":{"threshold":150}}' && pv.ops.binarize?.threshold === 150, `手动阈值：${d.ops}`)
      assert(c.preview.includes('二值化（阈值 150）'), `处理后的说明：${c.preview}`)
      await page.screenshot({ path: `${OUT}/m12-batch-cleanup-manual.png` })
      console.log('  ✓ 二值化手动：数字框 150，ops 的 binarize {threshold: 150}，重新预览')

      // 开始处理 4 页：ops 带这三项，每页的 edit_ops 带上。
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'finished', 60000)
      const start = (await calls(page, 'imageedit_batch_start')).at(-1)
      assert(JSON.stringify(start.ops) === d.ops && start.fileIds.length === 4, `batch_start 的 ops：${JSON.stringify(start.ops)}`)
      d = await imageData(page)
      const opsText = await page.$eval('[data-testid=batch-ops]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(d.counts === '完成 4 页 · 跳过 0 页' && opsText.startsWith('去噪点 中、背景白化 大、二值化（阈值 150）'), `做完：${d.counts} ${opsText}`)
      const s1 = (await snapshotsOf(ctx, F('B_01').file_id)).at(-1)
      const st = s1.edit_ops?.settings
      assert(s1.edit_ops?.batch_id === d.card.batchId && st?.despeckle === 'medium' && st.whiten === 'large' && st.binarize?.threshold === 150, `B_01 的 edit_ops：${JSON.stringify(s1.edit_ops)}`)
      console.log(`  ✓ 开始处理 4 页：batch_start 的 ops 带这三项，做完 4 页，B_01 的 edit_ops 带 despeckle、whiten、binarize；卡片写"${opsText}"`)
    },
  },
  {
    name: 'm12-batch-cleanup-old',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      // M12-4 的客户端：有批量，没有清理三项。
      await shellInit(page, 'scanner', { cfg: { ...(await batchCfg()), noCleanup: true } })
    },
    async prepare(page) {
      const ctx = await context()
      await openImage(page, ctx.boxA.id)
      await waitPreview(page)
      await click(page, '[data-testid=batch-op][data-op=despeckle]')
      await page.waitForSelector('[data-testid=batch-clean][data-unsupported=true]', { timeout: 10000 })
      await waitPreview(page)
      const c = await batchClean(page)
      const d = await imageData(page)
      assert(c.old === '这个版本的客户端还没有去噪点、背景白化、二值化，请升级客户端', `旧客户端：${c.old}`)
      assert(Object.values(c.ops).every((o) => !o.on && o.disabled), `三项关掉、禁用：${JSON.stringify(c.ops)}`)
      assert(d.ops === '{"deskew":true,"crop":{"mode":"cut"}}' && d.preview.state === 'ready', `其余照常：${d.ops} ${d.preview.state}`)
      console.log('  ✓ 旧客户端（三项报 not_supported_yet）：打开去噪点后三项关掉、禁用，提示"请升级客户端"，按剩下的开关预览')
    },
  },
  {
    name: 'm12-batch-old-client',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      // M12-2、M12-3 的客户端：有能力 imageedit，没有检测和批量的命令。
      await shellInit(page, 'scanner', {
        extra: () => {
          for (const k of Object.keys(window.__shell.commands)) {
            if (k === 'imageedit_detect' || k.startsWith('imageedit_batch_')) delete window.__shell.commands[k]
          }
        },
      })
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxA.id)
      await page.waitForSelector('[data-testid=image-batch-old]', { timeout: 10000 })
      const t = await page.$eval('[data-testid=image-batch-old]', (el) => el.textContent.trim())
      assert(t.startsWith('这个版本的客户端没有批量处理，请升级客户端'), `旧客户端：${t}`)
      await page.click(cellSel(F('A_03').file_id), { count: 2 })
      await waitEdit(page, F('A_03').file_id)
      await click(page, '[data-testid=image-edit] [data-testid=edit-deskew-auto]')
      await page.waitForSelector('[data-testid=edit-auto-note][data-item=deskew][data-tone=error]', { timeout: 5000 })
      const d = await editData(page)
      assert(d.deskewNote === '这个版本的客户端没有自动检测，请升级客户端', `修图窗口的"自动"：${d.deskewNote}`)
      await page.screenshot({ path: `${OUT}/m12-edit-auto-old-client.png` })
      await click(page, '[data-testid=image-edit] [data-testid=edit-close]')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-edit]'), { timeout: 5000 })
      console.log('  ✓ 客户端没有批量的命令：右栏"请升级客户端"，中栏照常；修图窗口的"自动"也提示升级')
    },
  },
  {
    name: 'm13-batch-orient',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      const ctx = await context()
      const F = ctx.F
      // 方向：A_01 测出 180°、A_02 90°、A_06 测不出，其余 0°（是正的）；装订孔默认每页左边 2 个。
      await shellInit(page, 'scanner', { cfg: await batchCfg({ orients: { [F('A_01').file_id]: 180, [F('A_02').file_id]: 90, [F('A_06').file_id]: null } }) })
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxA.id)
      await waitPreview(page)
      const values = await page.$$eval('[data-testid=batch-rotate]', (els) => els.map((e) => `${e.dataset.value}:${e.textContent.trim()}`))
      assert(values.join('|') === '270:左转|90:右转|180:180°|auto:自动转正', `旋转四选一：${values.join('|')}`)
      let d = await imageData(page)
      assert(!JSON.parse(d.ops).holes && !JSON.parse(d.ops).orient, `去装订孔、自动转正默认关：${d.ops}`)

      // 自动转正：发 orient，不发 rotate；和右转互斥。
      await click(page, '[data-testid=batch-rotate][data-value=auto]')
      await waitPreview(page)
      d = await imageData(page)
      let ops = JSON.parse(d.ops)
      assert(ops.orient === true && !('rotate' in ops) && d.ops.startsWith('{"orient":true,"deskew":true'), `自动转正的 ops：${d.ops}`)
      let pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      assert(pv.ops.orient === true && !('rotate' in pv.ops) && pv.fileId === F('A_01').file_id, `batch_preview 的参数：${JSON.stringify(pv)}`)
      let text = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(text.includes('处理后（旋转 180°'), `A_01 测出 180°：${text}`)
      await page.screenshot({ path: `${OUT}/m13-batch-orient-preview.png` })
      await click(page, '[data-testid=batch-rotate][data-value="90"]')
      ops = JSON.parse((await imageData(page)).ops)
      assert(ops.rotate === 90 && !('orient' in ops), `换成右转：${JSON.stringify(ops)}`)
      await click(page, '[data-testid=batch-rotate][data-value=auto]')
      console.log('  ✓ 旋转改成 左转 / 右转 / 180° / 自动转正 四选一：自动转正发 orient: true、不发 rotate；预览 A_01 测出 180°')

      // 去装订孔：放在自动纠斜和去黑边之间（生效顺序）。
      const order = await page.$$eval('[data-testid=batch-op]', (els) => els.map((e) => e.dataset.op).join(','))
      assert(order === 'rotate,deskew,dewarp,holes,crop,spine,despeckle,whiten,adjust,grayscale,sharpen,binarize', `各项按生效顺序：${order}`)
      await click(page, '[data-testid=batch-op][data-op=holes]')
      await waitPreview(page)
      d = await imageData(page)
      assert(d.ops === '{"orient":true,"deskew":true,"holes":true,"crop":{"mode":"cut"}}', `去装订孔的 ops：${d.ops}`)
      text = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(text.includes('擦除 2 处（装订孔 2 处）'), `处理后的说明带装订孔：${text}`)
      await page.screenshot({ path: `${OUT}/m13-batch-holes.png` })
      console.log('  ✓ "去装订孔"（holes: true）在自动纠斜和去黑边之间；预览写"擦除 2 处（装订孔 2 处）"')

      // 开始处理：ops 带 orient、holes；A_01 转 180°、带 2 个装订孔的框；A_06 测不出方向，rotate 不变。
      const before6 = (await snapshotsOf(ctx, F('A_06').file_id)).at(-1)
      const rot6 = before6.edit_ops?.settings?.rotate ?? 0
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'finished', 60000)
      const start = (await calls(page, 'imageedit_batch_start')).at(-1)
      assert(JSON.stringify(start.ops) === d.ops, `batch_start 的 ops：${JSON.stringify(start.ops)}`)
      const opsText = await page.$eval('[data-testid=batch-ops]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(opsText.startsWith('自动转正、自动纠斜、去装订孔、去黑边（裁掉）'), `卡片的参数摘要：${opsText}`)
      const s1 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1).edit_ops?.settings
      assert(s1?.rotate === 180 && s1.erase?.length === 2 && s1.erase.every((b) => b.auto === true), `A_01 的参数：${JSON.stringify(s1)}`)
      const s6 = (await snapshotsOf(ctx, F('A_06').file_id)).at(-1).edit_ops?.settings
      assert((s6?.rotate ?? 0) === rot6 && s6?.erase?.length === 2, `A_06 测不出方向，rotate 不变：${JSON.stringify(s6)}`)
      console.log(`  ✓ 开始处理：batch_start 的 ops 带 orient、holes，卡片写"${opsText}"；A_01 转 180°、2 个装订孔的框；A_06 方向不变`)
    },
  },
  {
    name: 'm13-batch-color',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      await shellInit(page, 'scanner', { cfg: { stepMs: 300 } })
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxB.id)
      await waitPreview(page)
      let d = await imageData(page)
      const ops0 = JSON.parse(d.ops)
      assert(!ops0.adjust && !ops0.grayscale && !ops0.binarize, `颜色一组默认关：${d.ops}`)
      // 只开颜色：关掉自动纠斜、去黑边；亮度 10、对比度 20（填数字就打开）、灰度。
      await click(page, '[data-testid=batch-op][data-op=deskew]')
      await click(page, '[data-testid=batch-op][data-op=crop]')
      for (const [op, v] of [
        ['brightness', '10'],
        ['contrast', '20'],
      ]) {
        await page.click(`[data-testid=batch-adjust][data-op=${op}]`, { count: 3 })
        await page.type(`[data-testid=batch-adjust][data-op=${op}]`, v)
        await page.keyboard.press('Tab')
      }
      await click(page, '[data-testid=batch-op][data-op=grayscale]')
      await waitPreview(page)
      d = await imageData(page)
      assert(d.ops === '{"adjust":{"brightness":10,"contrast":20},"grayscale":true}', `颜色一组的 ops：${d.ops}`)
      const pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      assert(JSON.stringify(pv.ops) === d.ops && pv.fileId === F('B_01').file_id, `batch_preview 的参数：${JSON.stringify(pv)}`)
      const text = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(text.includes('亮度 +10、对比度 +20、灰度'), `处理后的说明：${text}`)
      await page.screenshot({ path: `${OUT}/m13-batch-color-preview.png` })
      console.log('  ✓ 颜色一组：亮度 10、对比度 20（填数字就打开）、灰度，预览 B_01（彩色）"亮度 +10、对比度 +20、灰度"')

      // 两项都是 0：不能开始；灰度和二值化都开时提示以二值化为准。
      for (const op of ['brightness', 'contrast']) {
        await page.click(`[data-testid=batch-adjust][data-op=${op}]`, { count: 3 })
        await page.type(`[data-testid=batch-adjust][data-op=${op}]`, '0')
        await page.keyboard.press('Tab')
      }
      await page.waitForSelector('[data-testid=batch-adjust-zero]', { timeout: 3000 })
      d = await imageData(page)
      assert(d.startReason === '亮度、对比度不能都是 0（不调就关掉这一项）' && d.ops === '{"grayscale":true}', `两项都是 0：${d.startReason} ${d.ops}`)
      await click(page, '[data-testid=batch-op][data-op=binarize]')
      await page.waitForSelector('[data-testid=batch-gray-binarize]', { timeout: 3000 })
      const gb = await page.$eval('[data-testid=batch-gray-binarize]', (el) => el.textContent.trim())
      assert(gb === '灰度和二值化都开着：以二值化为准（结果是黑白）', `以二值化为准：${gb}`)
      await page.screenshot({ path: `${OUT}/m13-batch-adjust-zero.png` })
      await click(page, '[data-testid=batch-op][data-op=binarize]')
      for (const [op, v] of [
        ['brightness', '10'],
        ['contrast', '20'],
      ]) {
        await page.click(`[data-testid=batch-adjust][data-op=${op}]`, { count: 3 })
        await page.type(`[data-testid=batch-adjust][data-op=${op}]`, v)
        await page.keyboard.press('Tab')
      }
      await waitPreview(page)
      console.log('  ✓ 亮度对比度开着、两项都是 0："不能都是 0"、不能开始；灰度和二值化都开时提示"以二值化为准"')

      // 开始处理 4 页：每页写 adjust；彩色的 B_01 写 grayscale，灰度原图的 B_02 不写。
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'finished', 60000)
      const start = (await calls(page, 'imageedit_batch_start')).at(-1)
      assert(JSON.stringify(start.ops) === '{"adjust":{"brightness":10,"contrast":20},"grayscale":true}' && start.fileIds.length === 4, `batch_start 的 ops：${JSON.stringify(start.ops)}`)
      d = await imageData(page)
      const opsText = await page.$eval('[data-testid=batch-ops]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(d.counts === '完成 4 页 · 跳过 0 页' && opsText.startsWith('亮度 +10、对比度 +20、灰度'), `做完：${d.counts} ${opsText}`)
      const s1 = (await snapshotsOf(ctx, F('B_01').file_id)).at(-1).edit_ops?.settings
      const s2 = (await snapshotsOf(ctx, F('B_02').file_id)).at(-1).edit_ops?.settings
      assert(s1?.adjust?.brightness === 10 && s1.adjust.contrast === 20 && s1.grayscale === true, `B_01 的参数：${JSON.stringify(s1)}`)
      assert(s2?.adjust?.contrast === 20 && !s2.grayscale, `B_02（灰度原图）不写 grayscale：${JSON.stringify(s2)}`)
      console.log(`  ✓ 开始处理 4 页：ops 带 adjust、grayscale，做完 4 页；B_01（彩色）写 grayscale、B_02（灰度）不写；卡片写"${opsText}"`)
    },
  },
  {
    name: 'm14-batch-more',
    path: '/image',
    shell: true,
    waitUntil: IDLE,
    async init(page) {
      const ctx = await context()
      // 弯曲：默认每页 17 × 9 的网格，B_02 测不出。
      await shellInit(page, 'scanner', { cfg: { stepMs: 300, dewarps: { [ctx.F('B_02').file_id]: null } } })
    },
    async prepare(page) {
      const ctx = await context()
      const F = ctx.F
      await openImage(page, ctx.boxB.id)
      await waitPreview(page)
      let d = await imageData(page)
      const ops0 = JSON.parse(d.ops)
      assert(!ops0.dewarp && !ops0.spine && !ops0.sharpen, `弯曲矫正、书脊阴影、锐化默认关：${d.ops}`)
      const order = await page.$$eval('[data-testid=batch-op]', (els) => els.map((e) => e.dataset.op).join(','))
      assert(order === 'rotate,deskew,dewarp,holes,crop,spine,despeckle,whiten,adjust,grayscale,sharpen,binarize', `各项按生效顺序：${order}`)
      const note = await page.$eval('[data-testid=batch-only-on]', (el) => el.textContent.replace(/\s+/g, ''))
      assert(note.startsWith('只改打开的项') && note.includes('弯曲矫正测不出、本来就直的页不矫正'), `说明：${note}`)

      // 只开这三项：关掉自动纠斜、去黑边；锐化点"小"就打开。
      await click(page, '[data-testid=batch-op][data-op=deskew]')
      await click(page, '[data-testid=batch-op][data-op=crop]')
      await click(page, '[data-testid=batch-op][data-op=dewarp]')
      await click(page, '[data-testid=batch-op][data-op=spine]')
      await click(page, '[data-testid=batch-clean-level][data-op=sharpen][data-level=medium]')
      await click(page, '[data-testid=batch-clean-level][data-op=sharpen][data-level=small]')
      await waitPreview(page)
      d = await imageData(page)
      assert(d.ops === '{"dewarp":true,"spine":true,"sharpen":"small"}', `三项的 ops：${d.ops}`)
      const sharpenNote = await page.$eval('[data-testid=batch-sharpen-note]', (el) => el.textContent.trim())
      assert(sharpenNote === '字边更清楚，会改变原貌，需要时再开', `锐化的说明：${sharpenNote}`)
      let pv = (await calls(page, 'imageedit_batch_preview')).at(-1)
      assert(JSON.stringify(pv.ops) === d.ops && pv.fileId === F('B_01').file_id, `batch_preview 的参数：${JSON.stringify(pv)}`)
      let text = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(/处理后（.*弯曲矫正、.*书脊阴影、.*锐化 小/.test(text), `处理后的说明：${text}`)
      await page.screenshot({ path: `${OUT}/m14-batch-preview.png` })
      // B_02 测不出弯曲：不写弯曲矫正，书脊阴影、锐化照写。
      await click(page, '[data-testid=batch-preview-next]')
      await waitPreview(page)
      d = await imageData(page)
      text = await page.$eval('[data-testid=batch-preview]', (el) => el.textContent)
      assert(d.preview.fileId === F('B_02').file_id && !text.includes('弯曲矫正') && /书脊阴影.*锐化 小/.test(text), `B_02 测不出弯曲：${text}`)
      await click(page, '[data-testid=batch-preview-prev]')
      await waitPreview(page)
      console.log('  ✓ 弯曲矫正、书脊阴影、锐化（小）默认关、按生效顺序；只开这三项时 ops {dewarp, spine, sharpen: small}，预览 B_01 写"弯曲矫正、…书脊阴影、…锐化 小"，测不出弯曲的 B_02 不写弯曲矫正')

      // 开始处理 4 页：B_01 写网格，B_02 不写；都写 spine、sharpen。
      await click(page, '[data-testid=batch-start]')
      await waitCard(page, 'finished', 60000)
      const start = (await calls(page, 'imageedit_batch_start')).at(-1)
      assert(JSON.stringify(start.ops) === '{"dewarp":true,"spine":true,"sharpen":"small"}' && start.fileIds.length === 4, `batch_start 的 ops：${JSON.stringify(start.ops)}`)
      d = await imageData(page)
      const opsText = await page.$eval('[data-testid=batch-ops]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(d.counts === '完成 4 页 · 跳过 0 页' && opsText.startsWith('弯曲矫正、书脊阴影、锐化 小'), `做完：${d.counts} ${opsText}`)
      const s1 = (await snapshotsOf(ctx, F('B_01').file_id)).at(-1).edit_ops?.settings
      const s2 = (await snapshotsOf(ctx, F('B_02').file_id)).at(-1).edit_ops?.settings
      assert(s1?.dewarp?.cols === 17 && s1.dewarp.rows === 9 && s1.dewarp.dy.length === 153 && s1.spine === true && s1.sharpen === 'small', `B_01 的参数：${JSON.stringify(s1).slice(0, 300)}`)
      assert(s2 && !('dewarp' in s2) && s2.spine === true && s2.sharpen === 'small', `B_02（测不出弯曲）的参数：${JSON.stringify(s2)}`)
      console.log(`  ✓ 开始处理 4 页：ops 带 dewarp、spine、sharpen，做完 4 页；B_01 写 17 × 9 的网格，B_02 测不出不写；卡片写"${opsText}"`)
    },
  },
  {
    name: 'm12-image-browser',
    path: '/image',
    user: SCANNER,
    waitUntil: IDLE,
    async prepare(page) {
      await page.waitForSelector('[data-testid=image-browser-notice]', { timeout: 10000 })
      const t = await page.$eval('[data-testid=image-browser-notice]', (el) => el.textContent.trim())
      assert(t === '图像处理请在客户端中使用', `浏览器里：${t}`)
      console.log('  ✓ 浏览器里 /image："图像处理请在客户端中使用"')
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
  accounts: { [SCANNER]: demoPassword },
  waitUntil: IDLE,
  shots,
}
