// 图像处理页 /image（M17-3，requirements 5.12"图像处理页 /image"；Mockup doclite-image-review-redesign.html）的截图和断言。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=admin123456 [SHOTS_TMP=<临时目录>] npm run screenshots -- --spec scripts/shots/m12-image-batch.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式）。修图的桥命令不在页面里模拟：经 devshell 走客户端的真实现（scripts/lib/wails-mock.mjs 的
// installImageOpsBridge）——合成、检测、预览、批量（原位置、传到文件夹、写到本机）都是客户端的 Go 代码，上传真的发到 server，
// 写本机真的写文件。两处和打包的客户端不一样：系统对话框（选本机图片、选输出文件夹）用 devshell 的替身，脚本事先给路径
// （setDevshellPicks）；事件 imageedit:batch 是壳发的，经 devshell 的 /__devshell/events 推给页面。
// 要先有 `npm run seed` 的 DEMO-A 和演示账号。脚本在 DEMO-A 根下建「截图验证 M17-3 图像处理 <时间>」：「盒 A」6 页（A_01…A_06 是
// 扫歪了带黑边的彩色页，其中 A_01 右下角盖着红章（M19-6，服务端找得到）、A_04 是端正的灰度页、A_03 已驳回）、「盒 B」4 页、空的「另存」「本机传来的」「要删的」；本机图片放在
// SHOTS_TMP（默认系统临时目录）下的 m17-local-<时间>（4 张 JPEG 和一个 .txt），下载到 m17-out-<时间>。跑完最后一张（含 --only
// 选的）后删掉文件夹（软删除）和本机的两个目录，可以反复跑。
//
// 截图（docs/screenshots/m17/，或 --out；每一张 m17-image-* 是这一步做完后的画面，步骤中间的另存成 m17-img-*）：
// - m17-image-page：没选文件夹（m17-img-empty）→ 点树上的文件夹：下面一排是整个子树的 10 页，中间是第一页，右边是编辑器的
//   操作栏；工具栏"图像处理 · 文件夹 · 10 页"；收起、展开来源栏；点一页看它，Ctrl 点加选、Shift 点选一段、"全选"。
// - m17-image-inplace：盒 A，在第一页上自动纠斜 + 去黑边 → 换到第二页（操作留着，在它上面预览）→"保存…"落下面板
//   （m17-img-save-sheet：范围、原位置 / 其他文件夹、"其中 1 页已驳回，保存后回去再审"）→ 全部 6 页、原位置 → 进度"n / 6"、
//   可以暂停、继续 → 做完：完成 5、跳过 1（端正的 A_04 没有变化，"详情"里写原因，m17-img-details），缩略图打 ✓，驳回的回去
//   待审，edit 带 batch_id → 来源栏底部"最近一次批量"→ 撤销（确认）→ 已撤销 5 页，恢复成原图。手画的框：范围不止一页时面板
//   写明只用于当前这一页；换页前先确认去掉。
// - m17-image-folder：盒 B，灰度 → 保存… → 其他文件夹 → 选「另存」→ 全部 4 页：新文件传进「另存」，原页不动。
// - m17-image-local：来源切到本机 →"选择文件夹…"（4 张，.txt 列在"没放进来"里写原因）→ 自动纠斜 → 保存… → 项目文件夹
//   「本机传来的」→ 4 个新文件；再保存… → 下载到本机 → 输出文件夹里 4 个文件（m17-img-local-saved）。
// - m17-image-failed：保存到一个刚被删掉的文件夹 → 全部失败，缩略图标红，"重试失败的"、"详情"列出错误。
// - m18-image-seal（M18-4c）：盒 A，在 A_01 上印章增强（行上改重；imageops_models 说能用时再加文字增强）→ 换到灰度的 A_04：
//   印章增强那一行标"这一页用不上"、按钮置灰 → 保存… → 全部 6 页、原位置：A_04 没有变化跳过（文字增强能用时 A_04 也处理），
//   其余的新版本 edit_ops 里有 seal。M19-6：章框是服务端找的，只有盖着章的 A_01 记 seal 和一个章框；换到没有章的 A_02 时这一行标
//   "这一页没找到章"，批量里没有章的页不记 seal（文字增强能用时记 seals: []，不能用时没有变化跳过）；最后在页面里模拟一条
//   "某页找不了印章"的批量事件，看结果里写"印章增强没做 1 页"、"详情"里写原因（m19-img-seal-unavailable）。
// - m17-image-local 里另看（M19-6）：本机图片的印章增强置灰、气泡"本机图片不连服务器找印章"（m19-img-seal-local）。
// - m23-image-clean（M23-2）：盒 B，在 B_01 上点"清理背景"：7 步都记（这一页测不出的自动摆正等也记行、行上标"这一页没有"），
//   提示"清理背景：加了 7 步"（出在大图区域底部中间、缩略图条上面），只取一次预览（m23-img-clean）；窗口 1024 宽时大图区域
//   比提示窄，再点一次"已经是这样了"，提示收窄在区域里（m23-img-clean-narrow）；撤销一次回到空的、重做回来；换到 B_02 行留着、每页自己测 → 保存… →
//   全部 4 页、原位置：4 页都出新版本，参数里有纠斜、去黑边（裁掉）、去噪、去底色，处理记录里测不出的几步记"没测出"（m23-img-clean-done）。
//   放在 m17-image-folder、m17-image-failed 之后（那两张要盒 B 的原页还是 v1）。
// - m20-image-flows（M20-1，admin 有"管理处理流程"）：在临时文件夹下另建「流程」传一页，流程按钮按服务器的（预置的清理背景在前，m20-img-flow-buttons）；"···"→
//   没有操作时"把本次操作存为流程…"置灰；自动纠斜、去黑边、裁剪…、灰度、去底色 → 存的面板分"先校正（按点的先后）""再清理和调颜色"
//   （引擎的固定顺序：去底色在灰度前），写明裁剪不存，"显示为按钮"默认开；重名写在面板里（m20-img-flow-save）→ 存好后按钮出现；
//   全部还原后点它加上 4 行。管理：预置的没有删除（接口删也是 409 invalid_state），开关关掉按钮消失、再打开（m20-img-flow-manage）。
//   改：顶上一条"改流程 · 名字"、"保存…"不能点；点右转加一行（排在校正几步里），按住 ⋮⋮ 拖到最前（m20-img-flow-drag），预览跟着变；
//   改名、保存流程 → 服务器上的步骤是新的先后，回到进来之前的操作（m20-img-flow-edit）；再进去改了点取消回到原来的；页面之外改过
//   之后保存提示被别人改过、没保存；删除先确认。建的流程做完删掉。
// - m20-image-flows-scanner：扫描员没有"管理处理流程"：只有流程按钮、没有"···"。
// - m20-image-old-server：旧服务器（流程接口 404，页面里模拟）：admin 也只有内置的清理背景、没有"···"，点了照常（m20-img-old-server）。
// - m17-image-from-files：/files 选两页 → 选择栏"修图"→ /image 带着文件夹，预先选好这两页。
// - m17-image-browser：浏览器里"图像处理请在客户端中使用"；m17-image-old-client：客户端没有 imageops 时"请升级客户端"。

import { existsSync, mkdirSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'

import {
  act,
  alertText,
  assert,
  BASE,
  baseContext,
  canvasData,
  childrenOf,
  CLEAN_STEPS,
  cleanBytes,
  click,
  clickClean,
  clickFlow,
  dropFlows,
  flowButtons,
  noteInCanvas,
  confirmAlert,
  demoPassword,
  dragOnImage,
  hoverTip,
  IDLE,
  ONLY,
  opRows,
  opsCalls,
  opsEvents,
  OUT,
  SCANNER,
  shellInit,
  skewedBytes,
  sleep,
  snapshotsOf,
  stamp,
  text,
  toasts,
  uploadPage,
  waitCanvas,
  waitToast,
} from '../lib/imageops-shots.mjs'
import { ALL_CAPABILITIES, dropOnDevshell, resetDevshellBridge, setDevshellPicks } from '../lib/wails-mock.mjs'

const TMP = process.env.SHOTS_TMP ?? tmpdir()
// 加选的键：Mac 上 Ctrl 点是右键菜单，用 ⌘。
const MOD = process.platform === 'darwin' ? 'Meta' : 'Control'

let ctxPromise = null
let temp = null
let localDirs = []

function context() {
  ctxPromise ??= (async () => {
    await resetDevshellBridge(BASE)
    const ctx = await baseContext()
    const t = stamp()
    const name = `截图验证 M17-3 图像处理 ${t}`
    const top = await ctx.admin('POST', '/api/folders', { parent_id: ctx.project.root_folder_id, folder_name: name, remark: 'M17-3 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name }
    const mk = (folderName) => ctx.admin('POST', '/api/folders', { parent_id: top.id, folder_name: folderName })
    const boxA = await mk('盒 A')
    const boxB = await mk('盒 B')
    const copies = await mk('另存')
    const fromLocal = await mk('本机传来的')
    const doomed = await mk('要删的')
    const seed = `M17-3 ${t} ${Math.random()}`
    const files = {}
    let n = 0
    for (const [box, prefix, count] of [
      [boxA, 'A', 6],
      [boxB, 'B', 4],
    ]) {
      for (let i = 1; i <= count; i++) {
        const k = `${prefix}_${String(i).padStart(2, '0')}`
        n++
        const clean = k === 'A_04'
        const bytes = clean ? cleanBytes(seed, n) : skewedBytes(`${seed}#${n}`, [-3, 2, -2, 0, 3, -1.5, 2.5, -2.5, 1.5, 3][n - 1], { seal: k === 'A_01' })
        const res = await uploadPage(ctx.scanner, box.id, `${k}.${bytes.ext}`, bytes)
        files[k] = { file_id: res.file_id, file_name: res.file_name, folder_id: box.id }
      }
    }
    await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.reviewer.id, file_ids: [files.A_03.file_id] })
    await ctx.rev('POST', `/api/files/${files.A_03.file_id}/review`, { result: 'rejected', reject_reasons: ['skew'] })
    // 本机图片和输出文件夹。
    const localDir = path.join(TMP, `m17-local-${t}`)
    const outDir = path.join(TMP, `m17-out-${t}`)
    mkdirSync(localDir, { recursive: true })
    mkdirSync(outDir, { recursive: true })
    localDirs = [localDir, outDir]
    for (let i = 1; i <= 4; i++) writeFileSync(path.join(localDir, `扫描_${String(i).padStart(3, '0')}.jpg`), skewedBytes(`${seed}#local${i}`, [-3, 2, -2, 3][i - 1]).data)
    writeFileSync(path.join(localDir, '说明.txt'), '不是图片')
    return { ...ctx, top, boxA, boxB, copies, fromLocal, doomed, files, F: (k) => files[k], seed, localDir, outDir }
  })()
  return ctxPromise
}

async function dropTemp() {
  for (const d of localDirs) rmSync(d, { recursive: true, force: true })
  localDirs = []
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise.catch(() => null)
  if (ctx) await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  console.log(`  已删除临时文件夹「${temp.name}」和本机的临时目录`)
  temp = null
}

// ---------- 页面上的操作 ----------

async function waitList(page, count) {
  await page.waitForFunction(
    (n) => {
      const el = document.querySelector('[data-testid=image-page]')
      return el && (el.dataset.list === 'ready' || el.dataset.list === 'idle') && (n === undefined || Number(el.dataset.count) === n)
    },
    { timeout: 30000, polling: 100 },
    count,
  )
  await sleep(300)
}

/** 打开 /image（带文件夹时等那一排页列出来、第一页的预览出来）。 */
async function openImage(page, folderId, count) {
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/image${folderId ? `?folder=${folderId}` : ''}`, { waitUntil: IDLE })
  await waitList(page, count)
  if (folderId) await waitCanvas(page)
}

function pageData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-page]')
    const t = (id) => document.querySelector(`[data-testid=${id}]`)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    const thumbs = [...document.querySelectorAll('[data-testid=film-thumb]')]
    const result = document.querySelector('[data-testid=image-result]')
    return {
      ...el.dataset,
      path: t('image-path'),
      count: t('film-count'),
      names: thumbs.map((x) => x.dataset.name),
      current: thumbs.find((x) => x.dataset.current === 'true')?.dataset.name ?? null,
      selected: thumbs.filter((x) => x.dataset.selected === 'true').map((x) => x.dataset.name),
      marks: Object.fromEntries(thumbs.filter((x) => x.dataset.mark).map((x) => [x.dataset.name, x.dataset.mark])),
      result: result ? { text: result.textContent.replace(/\s+/g, ' ').trim(), ...result.dataset } : null,
      save: t('image-save'),
      progress: t('image-progress'),
      recent: t('image-recent'),
      recentState: document.querySelector('[data-testid=image-recent]')?.dataset.state ?? null,
    }
  })
}

const thumb = (name) => `[data-testid=film-thumb][data-name="${name}"]`

async function waitBatch(page, state, timeout = 60000) {
  await page.waitForSelector(`[data-testid=image-page][data-batch=${state}]`, { timeout })
  await sleep(400)
}

/** 面板里的范围、去向和几句说明。 */
function sheetData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=save-sheet]')
    const t = (id) => el.querySelector(`[data-testid=${id}]`)?.textContent.replace(/\s+/g, ' ').trim() ?? null
    return {
      scope: el.dataset.scope,
      dest: el.dataset.dest,
      scopes: [...el.querySelectorAll('[data-testid=save-scope]')].map((b) => b.textContent.trim()),
      dests: [...el.querySelectorAll('[data-testid=save-dest]')].map((b) => b.textContent.replace(/\s+/g, ' ').trim()),
      manual: t('save-manual-note'),
      rejected: t('save-rejected-note'),
      nothing: t('save-nothing-note'),
      canSave: !el.querySelector('[data-testid=save-confirm]').disabled,
    }
  })
}

async function openSheet(page) {
  await click(page, '[data-testid=image-save]')
  await page.waitForSelector('[data-testid=save-sheet]', { visible: true, timeout: 5000 })
  await sleep(350)
}

/** 面板里选"项目里的文件夹"：打开选择框、沿着 ids 一层层点下去（点一个文件夹会展开它）、确认。 */
async function pickFolder(page, ids) {
  await click(page, '[data-testid=save-pick-folder]')
  for (const id of ids) {
    await click(page, `[data-testid=folder-picker] [data-testid=tree-folder][data-folder-id="${id}"]`)
    await sleep(400)
  }
  await click(page, '[data-testid=folder-picker-confirm]')
  await page.waitForFunction(() => !document.querySelector('[data-testid=folder-picker]'), { timeout: 5000 })
  await sleep(200)
}

const shell = (name, prepare, extra = {}) => ({
  name,
  path: '/image',
  shell: true,
  waitUntil: IDLE,
  init: async (page) => shellInit(page, await context(), SCANNER, extra.init),
  prepare,
  ...extra.shot,
})

const shellAs = (name, user, prepare, extra = {}) => ({ ...shell(name, prepare, extra), init: async (page) => shellInit(page, await context(), user, extra.init) })

/** 清空输入框再打字（同用户全选后重打）。 */
async function fillInput(page, sel, value) {
  await page.$eval(sel, (el) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, '')
    el.dispatchEvent(new Event('input', { bubbles: true }))
  })
  await page.type(sel, value)
}

/** "···"菜单里点一项。 */
async function flowMenu(page, item) {
  await click(page, '[data-testid=ops-flow-more]')
  await click(page, `[data-testid=${item}]`)
}
async function openFlowSave(page) {
  await flowMenu(page, 'flow-menu-save')
  await page.waitForSelector('[data-testid=flow-save-sheet]', { visible: true, timeout: 5000 })
  await sleep(350)
}
async function openFlowManage(page) {
  await flowMenu(page, 'flow-menu-manage')
  await page.waitForSelector('[data-testid=flow-manage-sheet]', { visible: true, timeout: 5000 })
  await sleep(350)
}

/** 改流程的状态：正在改哪个、顶上的名字、"保存…"能不能点、行的先后、能拖的行。 */
function editState(page) {
  return page.evaluate(() => ({
    editing: document.querySelector('[data-testid=ops-panel]')?.dataset.flowEdit ?? null,
    name: document.querySelector('[data-testid=flow-edit-name]')?.value ?? null,
    saveDisabled: !!document.querySelector('[data-testid=image-save]')?.disabled,
    types: [...document.querySelectorAll('[data-testid=op-row]')].map((el) => el.dataset.type),
    drag: [...document.querySelectorAll('[data-testid=op-row]')].filter((el) => el.querySelector('[data-testid=op-drag]')).map((el) => el.dataset.type),
  }))
}

/** 按住 type 那一行的 ⋮⋮ 拖到 target 那一行的上半（放在它前面）；松手前调 during（截图）。 */
async function dragRow(page, type, target, during) {
  const box = async (sel) => (await page.waitForSelector(sel, { visible: true, timeout: 5000 })).boundingBox()
  const h = await box(`[data-testid=op-row][data-type=${type}] [data-testid=op-drag]`)
  const t = await box(`[data-testid=op-row][data-type=${target}]`)
  await page.mouse.move(h.x + h.width / 2, h.y + h.height / 2)
  await page.mouse.down()
  await page.mouse.move(h.x + h.width / 2, t.y + 4, { steps: 8 })
  await sleep(150)
  if (during) await during()
  await page.mouse.up()
  await sleep(200)
}

const shots = [
  shell('m17-image-page', async (page) => {
    const ctx = await context()
    await waitList(page)
    let d = await pageData(page)
    assert(d.mode === 'shell' && d.source === 'project' && d.list === 'idle' && (await text(page, '[data-testid=image-empty]')) === '还没有选文件夹', `没选文件夹：${JSON.stringify(d)}`)
    await page.screenshot({ path: `${OUT}/m17-img-empty.png` })
    // 树上点临时文件夹：整个子树的 10 页。
    const origin = new URL(page.url()).origin
    await page.goto(`${origin}/image?folder=${ctx.top.id}`, { waitUntil: IDLE })
    await waitList(page, 10)
    await waitCanvas(page)
    d = await pageData(page)
    assert(d.path === `${temp.name} · 10 页` && d.names.join() === 'A_01.jpg,A_02.jpg,A_03.jpg,A_04.png,A_05.jpg,A_06.jpg,B_01.jpg,B_02.jpg,B_03.jpg,B_04.jpg', `子树的页：${JSON.stringify(d)}`)
    assert(d.current === 'A_01.jpg' && d.selected.join() === 'A_01.jpg' && d.count === '选中 1 页' && d.save === '保存…', `默认看第一页：${JSON.stringify(d)}`)
    const counts = await page.$$eval('[data-testid=tree-folder-count]', (els) => els.map((e) => e.textContent.trim()))
    assert(counts.includes('6') && counts.includes('4'), `树上的页数：${counts.join()}`)
    // 右边就是编辑器的操作栏；没有筛选、没有批量面板。
    const shape = await page.evaluate(() => ({
      buttons: document.querySelectorAll('[data-testid=ops-panel] [data-testid=op-btn]').length,
      old: !!document.querySelector('[data-testid=batch-panel], [data-testid=batch-card], [data-testid=image-filter], [data-testid=image-cell]'),
      versions: !!document.querySelector('[data-testid=ops-versions]'),
    }))
    // 19 个动作按钮：M22-3 起（能力 imageops6）多了照片框…、章框…。
    assert(shape.buttons === 19 && !shape.old && shape.versions, `操作栏：${JSON.stringify(shape)}`)
    // 点树上的盒 B：换成它的 4 页。
    await click(page, `[data-testid=image-source-panel] [data-testid=tree-folder][data-folder-id="${ctx.boxB.id}"]`)
    await waitList(page, 4)
    await waitCanvas(page)
    d = await pageData(page)
    assert(d.path === '盒 B · 4 页' && d.current === 'B_01.jpg', `点树上的文件夹：${JSON.stringify(d)}`)
    await page.goBack({ waitUntil: IDLE })
    await waitList(page, 10)
    await waitCanvas(page)
    // 点一页看它；Ctrl 点加选；Shift 点选一段；全选。
    const before = await canvasData(page)
    await click(page, thumb('A_02.jpg'))
    await page.waitForFunction((s) => document.querySelector('[data-testid=edit-preview-img]')?.getAttribute('src') !== s, { timeout: 10000 }, before.src)
    await waitCanvas(page)
    await page.keyboard.down(MOD)
    await click(page, thumb('A_05.jpg'))
    await page.keyboard.up(MOD)
    d = await pageData(page)
    assert(d.current === 'A_02.jpg' && d.selected.join() === 'A_02.jpg,A_05.jpg' && d.count === '选中 2 页', `Ctrl 点加选：${JSON.stringify(d)}`)
    await page.keyboard.down('Shift')
    await click(page, thumb('B_01.jpg'))
    await page.keyboard.up('Shift')
    d = await pageData(page)
    assert(d.selected.join() === 'A_02.jpg,A_05.jpg,A_06.jpg,B_01.jpg', `Shift 点选一段：${JSON.stringify(d.selected)}`)
    await click(page, '[data-testid=film-select-all]')
    d = await pageData(page)
    assert(d.count === '选中 10 页' && d.current === 'A_02.jpg', `全选：${JSON.stringify(d)}`)
    // 收起、展开来源栏。
    await click(page, '[data-testid=image-source-toggle]')
    await sleep(200)
    assert(await page.$eval('[data-testid=image-source-panel]', (el) => el.offsetParent === null), '来源栏收起')
    await page.screenshot({ path: `${OUT}/m17-img-source-collapsed.png` })
    await click(page, '[data-testid=image-source-toggle]')
    await sleep(200)
    console.log('  ✓ /image：没选文件夹的空状态；选文件夹后下面一排是子树的 10 页、中间是第一页、右边是编辑器的操作栏；点树换文件夹；点一页看它，Ctrl、Shift 多选，全选；来源栏可以收起')
  }),

  shell('m17-image-inplace', async (page) => {
    const ctx = await context()
    const F = ctx.F
    await openImage(page, ctx.boxA.id, 6)
    await act(page, 'deskew')
    await act(page, 'crop_auto')
    // 手画的框：换页前先确认去掉；其余的操作留着。
    await click(page, '[data-testid=op-btn][data-op=crop]')
    await dragOnImage(page, 0.1, 0.1, 0.9, 0.9)
    await click(page, '[data-testid=frame-confirm]')
    await sleep(100)
    await waitCanvas(page)
    assert((await opRows(page)).map((r) => r.label).join() === '自动纠斜,去黑边,裁剪', '三步操作')
    await openSheet(page)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    let sh = await sheetData(page)
    assert(sh.manual === '手画的框（裁剪、擦除、框选、照片框、章框）和手拖的角度只用于当前这一页', `范围不止一页、有手画的框：${JSON.stringify(sh)}`)
    await click(page, '[data-testid=save-cancel]')
    await sleep(300)
    await click(page, thumb('A_02.jpg'))
    const t = await alertText(page)
    assert(t.includes('换一页会去掉手画的框和手拖的角度'), `换页的确认：${t}`)
    await confirmAlert(page, '换页')
    await waitCanvas(page)
    let rows = await opRows(page)
    let d = await pageData(page)
    assert(d.current === 'A_02.jpg' && rows.map((r) => r.label).join() === '自动纠斜,去黑边' && rows.every((r) => r.status === 'applied'), `换页后操作留着、在这一页上预览：${JSON.stringify(rows)}`)
    let pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.args.source.fileId === F('A_02').file_id && pv.args.ops.length === 2 && Math.abs(pv.result.results[0].value + 2) < 0.6, `在 A_02 上测：${JSON.stringify(pv.result.results)}`)
    // 端正的 A_04：两步都没有可做的，行上标"这一页没有"。
    await click(page, thumb('A_04.png'))
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.length === 2 && rows.every((r) => r.status === 'nothing'), `A_04 上没有可做的：${JSON.stringify(rows)}`)
    // 当前页测不出的自动项也记一行（M17-7：要对别的页批量做），行上标"这一页没有"，不 toast；撤销去掉。
    await act(page, 'holes')
    rows = await opRows(page)
    assert(rows.length === 3 && rows[2].label === '去装订孔' && rows[2].status === 'nothing' && rows[2].note === '这一页没有', `A_04 没有装订孔也记一行：${JSON.stringify(rows)}`)
    assert(!(await toasts(page)).some((t) => t.includes('去装订孔')), `记了行就不 toast：${(await toasts(page)).join(' | ')}`)
    await page.screenshot({ path: `${OUT}/m17-img-nothing.png` })
    await click(page, '[data-testid=image-undo]')
    await waitCanvas(page)
    assert((await opRows(page)).length === 2, '撤销去掉这一行')
    await click(page, thumb('A_02.jpg'))
    await waitCanvas(page)
    console.log('  ✓ 操作只在当前页预览；换页时操作留着（每页自己测），手画的框先确认去掉；端正的页行上标"这一页没有"')

    // 保存… → 全部 6 页、原位置。
    await openSheet(page)
    sh = await sheetData(page)
    assert(sh.scopes.join() === '这一页,全部 6 页' && sh.scope === 'one' && sh.dest === 'inplace' && sh.dests.join('|') === '原位置成为新版本，旧版本可恢复|其他文件夹原页不动选择…', `面板：${JSON.stringify(sh)}`)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    sh = await sheetData(page)
    assert(sh.rejected === '其中 1 页已驳回，保存后回去再审' && !sh.manual && sh.canSave, `全部 6 页：${JSON.stringify(sh)}`)
    await page.screenshot({ path: `${OUT}/m17-img-save-sheet.png` })
    // 进度：按钮变成"n / 6"，可以暂停、继续。真的在处理，一页不到一秒：在页面里等"暂停"一出现就点。
    await page.evaluate(
      () =>
        new Promise((resolve, reject) => {
          document.querySelector('[data-testid=save-confirm]').click()
          const started = Date.now()
          const tick = () => {
            const b = document.querySelector('[data-testid=image-pause]')
            if (b) {
              b.click()
              resolve()
            } else if (Date.now() - started > 10000) reject(new Error('没等到"暂停"按钮'))
            else requestAnimationFrame(tick)
          }
          tick()
        }),
    )
    await waitBatch(page, 'paused')
    d = await pageData(page)
    assert(/^\d \/ 6$/.test(d.progress) && (await text(page, '[data-testid=image-paused-reason]')) === '已暂停', `暂停：${JSON.stringify(d.progress)}`)
    const pausedAt = d.progress
    await page.screenshot({ path: `${OUT}/m17-img-paused.png` })
    await click(page, '[data-testid=image-resume]')
    await waitBatch(page, 'finished')
    d = await pageData(page)
    assert(d.result?.done === '5' && d.result.skipped === '1' && d.result.failed === '0' && d.result.text.startsWith('完成 5 · 跳过 1'), `做完：${JSON.stringify(d.result)}`)
    assert(d.marks['A_01.jpg'] === 'done' && d.marks['A_04.png'] === 'skipped' && d.save === '保存…', `缩略图的标记：${JSON.stringify(d.marks)}`)
    const start = (await opsCalls(page, 'imageops_batch_start')).at(-1)
    assert(start.args.dest.type === 'inplace' && start.args.sources.length === 6 && start.args.current === 1 && start.args.ops.map((o) => o.type).join() === 'deskew,crop_auto', `batch_start：${JSON.stringify(start.args).slice(0, 300)}`)
    // 做完后操作清空，当前页是新版本。
    await waitCanvas(page)
    assert((await opRows(page)).length === 0, '保存到原位置后操作清空')
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.args.ops.length === 0 && pv.result.version_no === 2, `当前页重新读成 v2：${JSON.stringify({ ops: pv.args.ops, v: pv.result.version_no })}`)
    // 接口：edit 带 batch_id；驳回的回去待审；端正的没动。
    const s1 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1)
    assert(s1.snapshot_type === 'edit' && s1.edit_ops.batch_id === start.result.batch_id && s1.edit_ops.settings.deskew?.auto && s1.edit_ops.settings.crop?.auto, `A_01 的新版本：${JSON.stringify(s1.edit_ops)}`)
    const kids = (await childrenOf(ctx, ctx.boxA.id)).files
    const st = Object.fromEntries(kids.map((f) => [f.file_name, `${f.review_status} v${f.version_no}`]))
    assert(st['A_03.jpg'] === 'pending v2' && st['A_04.png'] === 'unassigned v1', `审核状态和版本：${JSON.stringify(st)}`)
    await click(page, '[data-testid=image-details]')
    await page.waitForSelector('[data-testid=batch-details] [data-testid=batch-detail-row]', { timeout: 5000 })
    const detail = await page.$$eval('[data-testid=batch-detail-row]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()))
    assert(detail.join() === 'A_04.png没有变化' || detail.join() === 'A_04.png 没有变化', `详情：${detail.join('|')}`)
    await sleep(300)
    await page.screenshot({ path: `${OUT}/m17-img-details.png` })
    await page.keyboard.press('Escape')
    await sleep(400)
    await page.screenshot({ path: `${OUT}/m17-img-inplace-done.png` })
    console.log(`  ✓ 保存… → 全部 6 页 → 原位置：进度"${pausedAt}"时暂停、继续；完成 5、跳过 1（A_04 没有变化）；缩略图打 ✓；edit 带 batch_id；驳回的 A_03 回去待审`)

    // 重新进页面（M17-7）：刚做完的这一批、页在现在这一排里 → 标记和详情接上。
    await openImage(page, ctx.boxA.id, 6)
    await page.waitForSelector('[data-testid=image-result]', { timeout: 5000 })
    d = await pageData(page)
    assert(d.result?.done === '5' && d.result.skipped === '1' && d.marks['A_01.jpg'] === 'done' && d.marks['A_04.png'] === 'skipped', `重新进页面后的标记：${JSON.stringify({ result: d.result, marks: d.marks })}`)
    assert(await page.$('[data-testid=image-details]'), '重新进页面后还能看详情')
    // 换到别的文件夹：这一批的页不在那里，不显示。
    await openImage(page, ctx.boxB.id, 4)
    await sleep(500)
    d = await pageData(page)
    assert(!d.result && Object.keys(d.marks).length === 0, `别的文件夹里不显示这一批：${JSON.stringify({ result: d.result, marks: d.marks })}`)
    await openImage(page, ctx.boxA.id, 6)
    console.log('  ✓ 重新进页面：刚做完的一批在它的文件夹里接上 ✓ 和详情，别的文件夹里不显示')

    // 最近一次批量 → 撤销。
    d = await pageData(page)
    assert(d.recentState === 'finished' && d.recent.includes('盒 A') && d.recent.includes('完成 5 · 跳过 1'), `最近一次批量：${d.recent}`)
    await click(page, '[data-testid=recent-undo]')
    assert((await alertText(page)).includes('撤销最近一次批量'), '撤销先确认')
    await confirmAlert(page, '撤销')
    await page.waitForSelector('[data-testid=image-recent][data-state=undone]', { timeout: 60000 })
    await sleep(1200)
    d = await pageData(page)
    assert(d.recent.includes('已撤销 5 页'), `撤销后：${d.recent}`)
    const s2 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1)
    assert(s2.snapshot_type === 'restore' && s2.version_no === 3 && s2.edit_ops.source_version_no === 1, `A_01 恢复成处理之前的那一版：${JSON.stringify(s2.edit_ops)}`)
    await waitCanvas(page)
    console.log(`  ✓ 来源栏底部"最近一次批量"→ 撤销（确认）：「${d.recent}」，A_01 的 v3 是恢复成 v1`)
  }),

  shell('m17-image-folder', async (page) => {
    const ctx = await context()
    await openImage(page, ctx.boxB.id, 4)
    await act(page, 'grayscale')
    await act(page, 'rotate-right')
    await click(page, '[data-testid=film-select-all]')
    await openSheet(page)
    let sh = await sheetData(page)
    assert(sh.scopes.join() === '这一页,选中的 4 页,全部 4 页' && sh.scope === 'selected', `选了多页时默认"选中的"：${JSON.stringify(sh)}`)
    await click(page, '[data-testid=save-dest][data-dest=folder]')
    // 第一次选"其他文件夹"直接打开选择框。
    await page.waitForSelector('[data-testid=folder-picker]', { visible: true, timeout: 5000 })
    await click(page, `[data-testid=folder-picker] [data-testid=tree-folder][data-folder-id="${ctx.copies.id}"]`)
    await sleep(300)
    await page.screenshot({ path: `${OUT}/m17-img-folder-picker.png` })
    await click(page, '[data-testid=folder-picker-confirm]')
    await sleep(400)
    sh = await sheetData(page)
    assert(sh.dest === 'folder' && sh.dests[1].includes('/另存') && sh.canSave, `选好文件夹：${JSON.stringify(sh)}`)
    await page.screenshot({ path: `${OUT}/m17-img-save-folder.png` })
    await click(page, '[data-testid=save-confirm]')
    await waitBatch(page, 'finished')
    const d = await pageData(page)
    assert(d.result?.done === '4' && d.result.text.includes('已存到项目文件夹'), `做完：${JSON.stringify(d.result)}`)
    // 操作留着（原页没变）。
    assert((await opRows(page)).length === 2, '存到其他文件夹后操作留着')
    const start = (await opsCalls(page, 'imageops_batch_start')).at(-1)
    assert(start.args.dest.type === 'folder' && start.args.dest.folderId === ctx.copies.id && start.args.sources.every((s) => s.fileId && s.name), `batch_start：${JSON.stringify(start.args.dest)}`)
    const made = (await childrenOf(ctx, ctx.copies.id)).files
    const orig = (await childrenOf(ctx, ctx.boxB.id)).files
    // 新文件按来源的顺序一个一个传（M17-3b）：文件夹里的页序（接口给的顺序；sort_no 是传到时文件夹里的 max + 1）和来源一致。
    const srcNames = start.args.sources.map((s) => s.name)
    const madeNames = made.map((f) => f.file_name)
    const bySort = [...made].sort((a, b) => a.sort_no - b.sort_no).map((f) => f.file_name)
    assert(srcNames.join() === 'B_01.jpg,B_02.jpg,B_03.jpg,B_04.jpg' && madeNames.join() === srcNames.join() && bySort.join() === srcNames.join() && made.every((f) => f.review_status === 'unassigned'), `另存里的新文件要和来源同序：${JSON.stringify(made.map((f) => [f.file_name, f.sort_no]))}`)
    // 进度是壳发的事件（每页 processing、done 各一条，加批次本身的）。
    const evs = await opsEvents(page, 'imageedit:batch')
    assert(evs.filter((e) => e.batch.batch_id === start.result.batch_id && e.page?.state === 'done').length === 4 && evs.some((e) => !e.page && e.batch.state === 'finished'), `imageedit:batch 事件：${evs.length} 条`)
    assert(orig.every((f) => f.version_no === 1), '原页不动')
    console.log('  ✓ 保存… → 选中的 4 页 → 其他文件夹「另存」（FolderPicker）：4 个新文件（待分配），原页还是 v1，操作留着')
  }),

  shell('m17-image-local', async (page) => {
    const ctx = await context()
    await waitList(page)
    await click(page, '[data-testid=image-source-kind][data-kind=local]')
    await sleep(200)
    assert((await text(page, '[data-testid=image-empty]')) === '还没有选图片', '本机：还没有选图片')
    // 系统对话框取消：什么都不变。
    await setDevshellPicks(BASE, { local: [] })
    await click(page, '[data-testid=local-pick-files]')
    await sleep(500)
    assert((await pageData(page)).list === 'idle', '取消选择')
    await setDevshellPicks(BASE, { local: [ctx.localDir] })
    await click(page, '[data-testid=local-pick-folder]')
    await waitList(page, 4)
    await waitCanvas(page)
    let d = await pageData(page)
    assert(d.source === 'local' && d.path === '本机 · 4 张' && d.names.join() === '扫描_001.jpg,扫描_002.jpg,扫描_003.jpg,扫描_004.jpg' && d.count === '选中 1 张', `本机的图：${JSON.stringify(d)}`)
    const skipped = await page.$$eval('[data-testid=local-skipped-item]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()))
    assert(skipped.length === 1 && skipped[0].includes('说明.txt') && skipped[0].includes('不是图片'), `没放进来的：${skipped.join('|')}`)
    assert(!(await page.$('[data-testid=ops-versions]')), '本机图片没有历史版本')
    // 缩略图是壳现做的。
    await page.waitForFunction(() => [...document.querySelectorAll('[data-testid=film-thumb] img')].every((i) => i.complete && i.naturalWidth > 0), { timeout: 10000 })
    const src = await page.$eval('[data-testid=film-thumb] img', (i) => i.getAttribute('src'))
    assert(/^\/shell\/img\/local\/[0-9a-f]{32}\.jpg$/.test(src), `缩略图地址：${src}`)
    // 本机图片不连服务器找印章（M19-6）：印章增强置灰、气泡写原因。
    const sealBtn = await page.$eval('[data-testid=op-btn][data-op=seal]', (b) => ({ disabled: b.disabled, title: b.getAttribute('title') }))
    assert(sealBtn.disabled && sealBtn.title === '本机图片不连服务器找印章', `本机图片的印章增强：${JSON.stringify(sealBtn)}`)
    const sealTip = await hoverTip(page, '[data-testid=op-btn][data-op=seal]')
    assert(sealTip === '本机图片不连服务器找印章', `本机图片印章增强的气泡：${sealTip}`)
    await page.hover('[data-testid=op-btn][data-op=seal]')
    await sleep(500)
    await page.screenshot({ path: `${OUT}/m19-img-seal-local.png` })
    await page.mouse.move(2, 2)
    await act(page, 'deskew')
    await act(page, 'crop_auto')
    await page.screenshot({ path: `${OUT}/m17-img-local.png` })
    console.log('  ✓ 本机来源："选择文件夹…"放进 4 张，.txt 列出来写"不是图片"；缩略图 /shell/img/local/…；印章增强置灰「本机图片不连服务器找印章」；在第一张上自动纠斜、去黑边')

    // 保存到项目文件夹。
    await openSheet(page)
    let sh = await sheetData(page)
    assert(sh.scopes.join() === '这一张,全部 4 张' && sh.dests.join('|') === '项目文件夹选择…|下载到本机选择…' && !sh.canSave, `本机来源的面板：${JSON.stringify(sh)}`)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    await pickFolder(page, [ctx.top.id, ctx.fromLocal.id])
    sh = await sheetData(page)
    assert(sh.dest === 'folder' && sh.dests[0].includes('/本机传来的') && sh.canSave, `选好项目文件夹：${JSON.stringify(sh)}`)
    await page.screenshot({ path: `${OUT}/m17-img-save-local.png` })
    await click(page, '[data-testid=save-confirm]')
    await waitBatch(page, 'finished')
    d = await pageData(page)
    assert(d.result?.done === '4' && Object.values(d.marks).every((m) => m === 'done'), `传到项目文件夹：${JSON.stringify(d.result)}`)
    const made = (await childrenOf(ctx, ctx.fromLocal.id)).files
    // 同样按来源的顺序传（sort_no 从小到大就是本机图片的顺序）。
    assert([...made].sort((a, b) => a.sort_no - b.sort_no).map((f) => f.file_name).join() === '扫描_001.jpg,扫描_002.jpg,扫描_003.jpg,扫描_004.jpg', `项目里的新文件要和来源同序：${JSON.stringify(made.map((f) => [f.file_name, f.sort_no]))}`)
    console.log('  ✓ 保存… → 全部 4 张 → 项目文件夹「本机传来的」：4 个新文件，文件名用本机的')

    // 下载到本机。
    await setDevshellPicks(BASE, { outputDir: ctx.outDir })
    await openSheet(page)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    await click(page, '[data-testid=save-dest][data-dest=local]')
    await page.waitForFunction((p) => [...document.querySelectorAll('[data-testid=save-dest-detail]')].some((e) => e.textContent.trim() === p), { timeout: 5000 }, ctx.outDir)
    sh = await sheetData(page)
    assert(sh.dest === 'local' && sh.canSave, `选好输出文件夹：${JSON.stringify(sh)}`)
    await click(page, '[data-testid=save-confirm]')
    await page.waitForFunction(() => document.querySelector('[data-testid=image-result]')?.textContent.includes('已存到 '), { timeout: 60000 })
    await sleep(300)
    d = await pageData(page)
    const out = readdirSync(ctx.outDir).filter((f) => !f.startsWith('.')).sort()
    assert(d.result.done === '4' && d.result.text.includes(ctx.outDir) && out.join() === '扫描_001.jpg,扫描_002.jpg,扫描_003.jpg,扫描_004.jpg', `下载到本机：${JSON.stringify(d.result)} ${out.join()}`)
    const start = (await opsCalls(page, 'imageops_batch_start')).at(-1)
    assert(start.args.dest.type === 'local' && start.args.sources.every((s) => s.localId) && existsSync(path.join(ctx.outDir, '扫描_001.jpg')), `batch_start：${JSON.stringify(start.args.dest)}`)
    await page.screenshot({ path: `${OUT}/m17-img-local-saved.png` })
    console.log(`  ✓ 保存… → 下载到本机：输出文件夹里 ${out.length} 个文件（${out[0]} …），不进项目`)

    // 从系统拖进来（M17-10）：两个文件 → 换成这两张；在项目来源时拖一个文件夹 → 切到本机、放进里面的 4 张。
    await dropOnDevshell(BASE, [path.join(ctx.localDir, '扫描_002.jpg'), path.join(ctx.localDir, '扫描_003.jpg')])
    // 这一串操作还在：先确认放弃（同点"选择文件…"）。
    await page.waitForFunction(() => [...document.querySelectorAll('[role=dialog],[role=alertdialog]')].some((e) => e.textContent.includes('放弃这次的操作')), { timeout: 5000 })
    await page.evaluate(() => {
      const dlg = [...document.querySelectorAll('[role=dialog],[role=alertdialog]')].find((e) => e.textContent.includes('放弃这次的操作'))
      ;[...dlg.querySelectorAll('button')].find((b) => b.textContent.trim() === '放弃').click()
    })
    await waitList(page, 2)
    await waitCanvas(page)
    d = await pageData(page)
    assert(d.source === 'local' && d.names.join() === '扫描_002.jpg,扫描_003.jpg', `拖进两个文件：${JSON.stringify(d)}`)
    await click(page, '[data-testid=image-source-kind][data-kind=project]')
    await page.waitForSelector('[data-testid=image-page][data-source=project]', { timeout: 5000 })
    await dropOnDevshell(BASE, [ctx.localDir])
    await page.waitForSelector('[data-testid=image-page][data-source=local]', { timeout: 5000 })
    await waitList(page, 4)
    await waitCanvas(page)
    d = await pageData(page)
    assert(d.path === '本机 · 4 张' && d.names[0] === '扫描_001.jpg', `在项目来源时拖进一个文件夹：${JSON.stringify(d)}`)
    assert((await opsCalls(page, 'imageops_take_drop')).length === 2, '每次拖放取一次')
    console.log('  ✓ 拖进来：两个文件换成这两张；项目来源时拖一个文件夹，切到本机、放进 4 张')
  }),

  shell('m17-image-failed', async (page) => {
    const ctx = await context()
    await openImage(page, ctx.boxB.id, 4)
    await act(page, 'rotate-left')
    await click(page, '[data-testid=film-select-all]')
    await openSheet(page)
    await click(page, '[data-testid=save-dest][data-dest=folder]')
    await page.waitForSelector('[data-testid=folder-picker]', { visible: true, timeout: 5000 })
    await click(page, `[data-testid=folder-picker] [data-testid=tree-folder][data-folder-id="${ctx.doomed.id}"]`)
    await sleep(300)
    await click(page, '[data-testid=folder-picker-confirm]')
    await sleep(300)
    // 选好之后文件夹被别人删了。
    await ctx.admin('DELETE', `/api/folders/${ctx.doomed.id}`)
    await click(page, '[data-testid=save-confirm]')
    await waitBatch(page, 'finished')
    let d = await pageData(page)
    assert(d.result?.failed === '4' && d.result.done === '0' && Object.values(d.marks).every((m) => m === 'failed'), `全部失败：${JSON.stringify(d.result)} ${JSON.stringify(d.marks)}`)
    await click(page, '[data-testid=image-details]')
    await page.waitForSelector('[data-testid=batch-detail-row][data-kind=failed]', { timeout: 5000 })
    const rows = await page.$$eval('[data-testid=batch-detail-row]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()))
    assert(rows.length === 4, `详情里 4 页：${rows.join('|')}`)
    await sleep(300)
    await page.screenshot({ path: `${OUT}/m17-img-failed.png` })
    await page.keyboard.press('Escape')
    await sleep(300)
    // 重试失败的：文件夹还是不在，再失败一次。
    await click(page, '[data-testid=image-retry]')
    await sleep(600)
    await waitBatch(page, 'finished')
    d = await pageData(page)
    assert(d.result?.failed === '4', `重试后：${JSON.stringify(d.result)}`)
    assert((await opsCalls(page, 'imageedit_batch_resume')).at(-1)?.args.retryFailed === true, '重试失败的：resume 带 retryFailed')
    console.log(`  ✓ 存到刚被删掉的文件夹：4 页都失败（${rows[0]}），缩略图标红；"重试失败的"再做一遍`)
  }),

  shell('m18-image-seal', async (page) => {
    const ctx = await context()
    const F = ctx.F
    await openImage(page, ctx.boxA.id, 6)
    const models = await opsCalls(page, 'imageops_models')
    assert(models.length === 1, `进 /image 时问一次 imageops_models：${models.length} 次`)
    const teOk = models[0].result?.available === true
    // M19-6：进来时问一次能不能找印章（devshell 连的 server 要带版面模型）。
    await page.waitForFunction(() => document.querySelector('[data-testid=op-btn][data-op=seal]')?.getAttribute('title') === '只加深印章', { timeout: 40000 })
    assert((await opsCalls(page, 'imageops_seals')).length === 1, '进 /image 时问一次 imageops_seals')
    await act(page, 'seal')
    await click(page, '[data-testid=op-row][data-type=seal] [data-testid=op-level][data-level=large]')
    await waitCanvas(page)
    const box = (await opsCalls(page, 'imageops_preview')).at(-1).result.settings_after.seals
    if (teOk) await act(page, 'text_enhance')
    let rows = await opRows(page)
    assert(rows[0].label === '印章增强' && rows[0].on.join() === '重' && rows[0].caution === '会改变原貌' && rows[0].status === 'applied' && rows.length === (teOk ? 2 : 1), `印章增强（重）：${JSON.stringify(rows)}`)
    assert(box?.length === 1, `A_01 上找到一个章：${JSON.stringify(box)}`)
    // 没有章的 A_02：这一行标"这一页没找到章"（M19-6）。
    await click(page, thumb('A_02.jpg'))
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows[0].status === 'nothing' && rows[0].note === '这一页没找到章', `A_02 上：${JSON.stringify(rows)}`)
    await page.screenshot({ path: `${OUT}/m19-img-seal-none.png` })
    // 灰度的 A_04：这一行在这一页上用不上，按钮置灰。
    await click(page, thumb('A_04.png'))
    await waitCanvas(page)
    rows = await opRows(page)
    const sealBtn = await page.$eval('[data-testid=op-btn][data-op=seal]', (b) => ({ disabled: b.disabled, title: b.getAttribute('title') }))
    assert(rows[0].status === 'not_applicable' && rows[0].note === '这一页用不上' && sealBtn.disabled && sealBtn.title === '灰度图做不了', `A_04 上：${JSON.stringify({ rows, sealBtn })}`)
    await page.screenshot({ path: `${OUT}/m18-img-seal-gray.png` })
    await click(page, thumb('A_01.jpg'))
    await waitCanvas(page)
    // 保存… → 全部 6 页、原位置。
    await openSheet(page)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    await click(page, '[data-testid=save-confirm]')
    await waitBatch(page, 'finished')
    let d = await pageData(page)
    const start = (await opsCalls(page, 'imageops_batch_start')).at(-1)
    assert(start.args.ops.map((o) => `${o.type}:${o.level}`).join() === (teOk ? 'seal:large,text_enhance:medium' : 'seal:large'), `batch_start 的操作：${JSON.stringify(start.args.ops)}`)
    // 文字增强能用时 6 页都做；不能用时只有盖着章的 A_01 有变化，别的没有变化跳过。
    assert(d.result?.done === (teOk ? '6' : '1') && d.result.skipped === (teOk ? '0' : '5') && d.result.failed === '0', `做完：${JSON.stringify(d.result)}`)
    const s1 = (await snapshotsOf(ctx, F('A_01').file_id)).at(-1)
    const s2 = (await snapshotsOf(ctx, F('A_02').file_id)).at(-1)
    const s4 = (await snapshotsOf(ctx, F('A_04').file_id)).at(-1)
    assert(s1.edit_ops?.batch_id === start.result.batch_id && s1.edit_ops.settings.seal === 'large' && s1.edit_ops.settings.seals?.length === 1, `A_01 的新版本：${JSON.stringify(s1.edit_ops)}`)
    assert(teOk ? s2.edit_ops?.settings.text_enhance === 'medium' && !s2.edit_ops.settings.seal && s2.edit_ops.settings.seals?.length === 0 : s2.edit_ops?.batch_id !== start.result.batch_id, `A_02（没有章）：${JSON.stringify(s2.edit_ops)}`)
    assert(teOk ? s4.edit_ops?.settings.text_enhance === 'medium' && !s4.edit_ops.settings.seal : s4.edit_ops?.batch_id !== start.result.batch_id, `A_04（灰度）：${JSON.stringify(s4.edit_ops)}`)
    await page.screenshot({ path: `${OUT}/m18-img-seal-done.png` })
    console.log(`  ✓ /image：问了一次 imageops_seals；印章增强（重）${teOk ? '、文字增强' : ''}，A_01 上找到一个章；没有章的 A_02 行上标"这一页没找到章"；灰度的 A_04 标"这一页用不上"、按钮置灰；保存到原位置 ${d.result.done} 页，只有 A_01 记 seal 和章框${teOk ? '，没有章的页记 seals: []' : ''}`)

    // 某页找不了印章（服务器正忙、模型用不了……）：这一页照常做完，结果里写"印章增强没做 1 页"，"详情"里写原因。真的服务端
    // 这时找得到，这里在页面里模拟壳发的一条批量事件（同壳的 imageedit:batch；壳那边的记法有 Go 的测试）。
    const target = F(teOk ? 'A_02' : 'A_01').file_id
    await page.evaluate((fid, reason) => {
      const events = [...window.__shell.opsEvents].filter((e) => e.name === 'imageedit:batch').reverse()
      const last = events[0].data.batch // 批次现在的样子（做完了）
      const ev = events.find((e) => e.data.page?.file_id === fid)
      const pageEv = { ...ev.data.page, unavailable: [{ type: 'seal', reason }], updated_at: Date.now() + 1000 }
      window.__shell.emit('imageedit:batch', { batch: last, page: pageEv })
    }, target, '服务器正忙，这次没找印章（稍后再试）')
    await page.waitForSelector('[data-testid=image-unavailable]', { timeout: 5000 })
    d = await pageData(page)
    assert((await text(page, '[data-testid=image-unavailable]')) === '印章增强没做 1 页', `结果里写没做的：${d.result?.text}`)
    await click(page, '[data-testid=image-details]')
    await page.waitForSelector('[data-testid=batch-detail-row][data-kind=unavailable]', { timeout: 5000 })
    const detail = await page.$$eval('[data-testid=batch-detail-row][data-kind=unavailable]', (els) => els.map((e) => e.textContent.replace(/\s+/g, ' ').trim()))
    assert(detail.length === 1 && detail[0].includes('印章增强没做：服务器正忙，这次没找印章（稍后再试）'), `详情：${detail.join('|')}`)
    await sleep(300)
    await page.screenshot({ path: `${OUT}/m19-img-seal-unavailable.png` })
    await page.keyboard.press('Escape')
    await sleep(300)
    console.log(`  ✓ 某页找不了印章（模拟的批量事件）：结果「${d.result.text}」，详情「${detail[0]}」`)
  }),

  shell('m23-image-clean', async (page) => {
    const ctx = await context()
    const F = ctx.F
    await openImage(page, ctx.boxB.id, 4)
    const types = CLEAN_STEPS.map(([t]) => t)
    const n0 = (await opsCalls(page, 'imageops_preview')).length
    const t1 = await clickClean(page)
    const calls = (await opsCalls(page, 'imageops_preview')).slice(n0)
    const res = calls[0].result.results
    assert(calls[0].args.source.fileId === F('B_01').file_id && calls[0].args.ops.map((o) => o.type).join() === types.join(), `一次预览带上 7 步：${JSON.stringify(calls[0].args)}`)
    // /image 里测不出的也记行（别的页保存时各自测）；这几张页上没有用不上、测不了的。
    assert(res.every((r) => r.status === 'applied' || r.status === 'nothing') && res[0].status === 'nothing', `B_01 上的结果：${JSON.stringify(res)}`)
    assert(t1 === '清理背景：加了 7 步' && calls.length === 1, `提示：${t1}；预览 ${calls.length} 次`)
    const where = await noteInCanvas(page, '清理背景：')
    assert(where.ok, `提示出在大图区域里、缩略图条上面：${JSON.stringify(where)}`)
    let rows = await opRows(page)
    const notes = rows.map((r, i) => (res[i].status === 'nothing' ? (r.type === 'spine' ? '这一页没找到书脊阴影' : '这一页没有') : null))
    assert(rows.map((r) => r.type).join() === types.join() && rows.every((r, i) => r.status === res[i].status && r.note === notes[i]), `记下的行：${JSON.stringify(rows)}`)
    await page.screenshot({ path: `${OUT}/m23-img-clean.png` })
    // 窗口最窄（1024）、两边面板都开着时大图区域比提示窄：提示收窄在区域里（M23-4）。再点一次是"已经是这样了"，不加行、不进撤销。
    const vp = page.viewport()
    await page.setViewport({ ...vp, width: 1024, height: 700 })
    await sleep(200)
    const t1b = await clickClean(page)
    const narrow = await noteInCanvas(page, '清理背景：已经是这样了')
    assert(t1b === '清理背景：已经是这样了' && narrow.ok && narrow.canvas.r - narrow.canvas.l < 356, `1024 宽时的提示：${t1b}；${JSON.stringify(narrow)}`)
    await page.screenshot({ path: `${OUT}/m23-img-clean-narrow.png` })
    await page.setViewport(vp)
    await sleep(200)
    assert((await opRows(page)).length === types.length, `再点一次不加行：${JSON.stringify(await opRows(page))}`)
    const nothingTypes = types.filter((_, i) => res[i].status === 'nothing')
    console.log(`  ✓ /image 清理背景：7 步都记，${nothingTypes.join('、')} 这一页测不出、行上标出来；提示「${t1}」`)

    // 一步撤销、重做。
    await click(page, '[data-testid=image-undo]')
    await waitCanvas(page)
    assert((await opRows(page)).length === 0, '撤销一次回到空的')
    await click(page, '[data-testid=image-redo]')
    await waitCanvas(page)
    assert((await opRows(page)).length === 7, '重做回来')
    // 换到 B_02：行留着，在这一页上各自测。
    await click(page, thumb('B_02.jpg'))
    await waitCanvas(page)
    rows = await opRows(page)
    const pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.args.source.fileId === F('B_02').file_id && rows.length === 7 && ['deskew', 'crop_auto', 'despeckle', 'whiten'].every((t) => rows.find((r) => r.type === t)?.status === 'applied'), `B_02 上：${JSON.stringify(rows)}`)

    // 保存… → 全部 4 页、原位置。
    await openSheet(page)
    await click(page, '[data-testid=save-scope][data-scope=all]')
    await click(page, '[data-testid=save-confirm]')
    await waitBatch(page, 'finished')
    const d = await pageData(page)
    const start = (await opsCalls(page, 'imageops_batch_start')).at(-1)
    assert(start.args.ops.map((o) => o.type).join() === types.join() && start.args.sources.length === 4, `batch_start：${JSON.stringify(start.args.ops)}`)
    assert(d.result?.done === '4' && d.result.skipped === '0' && d.result.failed === '0', `做完：${JSON.stringify(d.result)}`)
    for (const k of ['B_01', 'B_02', 'B_03', 'B_04']) {
      const snap = (await snapshotsOf(ctx, F(k).file_id)).at(-1)
      const s = snap.edit_ops?.settings
      const steps = Object.fromEntries((snap.edit_ops?.steps ?? []).map((x) => [x.type, x.status]))
      assert(
        snap.edit_ops?.batch_id === start.result.batch_id && s?.deskew?.auto && s.crop?.auto && s.crop.mode === 'cut' && s.despeckle === 'medium' && s.whiten === 'medium' && !s.rotate && steps.orient === 'nothing' && steps.whiten === 'applied',
        `${k} 的新版本：${JSON.stringify(snap.edit_ops)}`,
      )
    }
    await page.screenshot({ path: `${OUT}/m23-img-clean-done.png` })
    console.log(`  ✓ 换页行留着、每页自己测；保存… → 全部 4 页 → 原位置：完成 4，每页纠斜、去黑边、去噪、去底色，处理记录里自动摆正记"没测出"`)
  }),

  // ---------- 处理流程（M20-1）：admin 有 image.flows ----------
  shellAs('m20-image-flows', 'admin', async (page) => {
    const ctx = await context()
    const t = stamp()
    const name = `截图验证流程 ${t}`
    const name2 = `截图验证流程改 ${t}`
    try {
      // 自己的一页（扫歪了、带黑边的彩色页；盒 A、盒 B 前面几张存过新版本，自动纠斜等会是"已经是这样了"）。
      const box = await ctx.admin('POST', '/api/folders', { parent_id: ctx.top.id, folder_name: '流程' })
      await uploadPage(ctx.scanner, box.id, 'F_01.jpg', skewedBytes(`${ctx.seed}#flow`, -2.5))
      await uploadPage(ctx.scanner, box.id, 'F_02.jpg', skewedBytes(`${ctx.seed}#flow2`, 2))
      await openImage(page, box.id, 2)
      await page.waitForSelector('[data-testid=ops-flow-more]', { visible: true, timeout: 10000 })
      const server = (await ctx.admin('GET', '/api/image-flows')).items
      let btns = await flowButtons(page)
      assert(btns.map((b) => b.name).join() === server.filter((f) => f.show_button).map((f) => f.flow_name).join() && btns[0].preset && btns[0].name === '清理背景', `流程按钮按服务器的：${JSON.stringify(btns)}`)
      await page.screenshot({ path: `${OUT}/m20-img-flow-buttons.png` })

      // 存为流程：没有操作时置灰。
      await click(page, '[data-testid=ops-flow-more]')
      await page.waitForSelector('[data-testid=flow-menu-save]', { visible: true, timeout: 5000 })
      assert(await page.$eval('[data-testid=flow-menu-save]', (el) => el.hasAttribute('data-disabled')), '没有操作时"把本次操作存为流程…"置灰')
      await page.keyboard.press('Escape')
      await sleep(300)
      await act(page, 'deskew')
      await act(page, 'crop_auto')
      await click(page, '[data-testid=op-btn][data-op=crop]')
      await dragOnImage(page, 0.1, 0.1, 0.9, 0.9)
      await click(page, '[data-testid=frame-confirm]')
      await sleep(100)
      await waitCanvas(page)
      await act(page, 'grayscale')
      await act(page, 'whiten')
      assert((await opRows(page)).map((r) => r.type).join() === 'deskew,crop_auto,crop,grayscale,whiten', `五步：${JSON.stringify(await opRows(page))}`)
      await openFlowSave(page)
      const sum = await page.evaluate(() => {
        const q = (id) => [...document.querySelectorAll(`[data-testid=${id}] [data-testid=flow-save-step]`)].map((el) => el.dataset.type)
        return { geo: q('flow-save-geo'), color: q('flow-save-color'), skip: document.querySelector('[data-testid=flow-save-skip]')?.textContent.trim() ?? null, on: document.querySelector('[data-testid=flow-save-button]')?.dataset.state }
      })
      assert(sum.geo.join() === 'deskew,crop_auto' && sum.color.join() === 'whiten,grayscale' && sum.skip === '裁剪要在每页上画，不存进流程' && sum.on === 'checked', `存的面板：${JSON.stringify(sum)}`)
      // 重名：写在面板里。
      await page.type('[data-testid=flow-save-name]', '清理背景')
      await click(page, '[data-testid=flow-save-confirm]')
      await page.waitForSelector('[data-testid=flow-save-error][data-field=flow_name]', { visible: true, timeout: 5000 })
      const dup = await text(page, '[data-testid=flow-save-error]')
      assert(dup.includes('清理背景'), `重名：${dup}`)
      await fillInput(page, '[data-testid=flow-save-name]', name)
      assert(!(await page.$('[data-testid=flow-save-error]')), '改了名字，重名的提示消失')
      await page.screenshot({ path: `${OUT}/m20-img-flow-save.png` })
      await click(page, '[data-testid=flow-save-confirm]')
      await waitToast(page, `已存为流程"${name}"`)
      await page.waitForSelector(`[data-testid=ops-flow][data-name="${name}"]`, { visible: true, timeout: 5000 })
      let mine = (await ctx.admin('GET', '/api/image-flows')).items.find((f) => f.flow_name === name)
      assert(mine && mine.show_button && mine.steps.map((x) => x.type).join() === 'deskew,crop_auto,whiten,grayscale', `存下的：${JSON.stringify(mine)}`)
      console.log(`  ✓ 存为流程：没有操作时置灰；面板分"先校正""再清理和调颜色"，裁剪写明不存；重名写在面板里「${dup}」；存好后按钮出现，步骤 ${mine.steps.map((x) => x.type).join('、')}`)

      // 点它：全部还原后点，加上 4 行。
      await click(page, '[data-testid=ops-reset]')
      await waitCanvas(page)
      const t1 = await clickFlow(page, name)
      let rows = await opRows(page)
      assert(t1.startsWith(`${name}：加了 4 步`) && rows.map((r) => r.type).join() === 'deskew,crop_auto,whiten,grayscale', `点新流程：${t1} ${JSON.stringify(rows)}`)

      // 管理：不显示为按钮、再显示；预置的没有删除。
      await openFlowManage(page)
      const mg = await page.$$eval('[data-testid=flow-row]', (els) => els.map((el) => ({ name: el.dataset.name, preset: el.dataset.preset === 'true', del: !!el.querySelector('[data-testid=flow-delete]') })))
      assert(mg[0].preset && mg[0].name === '清理背景' && !mg[0].del && mg.find((x) => x.name === name)?.del, `管理面板：${JSON.stringify(mg)}`)
      const row = `[data-testid=flow-row][data-name="${name}"]`
      await click(page, `${row} [data-testid=flow-switch]`)
      await page.waitForFunction((n) => !document.querySelector(`[data-testid=ops-flow][data-name="${n}"]`), { timeout: 5000 }, name)
      mine = (await ctx.admin('GET', '/api/image-flows')).items.find((f) => f.flow_name === name)
      assert(!mine.show_button, '关掉显示为按钮')
      await page.screenshot({ path: `${OUT}/m20-img-flow-manage.png` })
      await click(page, `${row} [data-testid=flow-switch]`)
      await page.waitForSelector(`[data-testid=ops-flow][data-name="${name}"]`, { timeout: 5000 })
      const pre = await ctx.admin('DELETE', `/api/image-flows/${server.find((f) => f.is_preset).id}`, undefined, { allow: [409] })
      assert(pre?.code === 'invalid_state', `预置的不能删：${JSON.stringify(pre)}`)
      console.log('  ✓ 管理：预置的没有删除（接口 409 invalid_state）；开关关掉按钮消失、打开又出现')

      // 改：在这一页上，加右转，拖到最前，改名，保存流程。
      await click(page, `${row} [data-testid=flow-edit]`)
      await page.waitForSelector('[data-testid=flow-edit-banner]', { visible: true, timeout: 5000 })
      await sleep(300)
      await waitCanvas(page)
      let st = await editState(page)
      assert(st.editing === name && st.saveDisabled && st.name === name && st.types.join() === 'deskew,crop_auto,whiten,grayscale' && st.drag.join() === 'deskew,crop_auto', `进改流程：${JSON.stringify(st)}`)
      await act(page, 'rotate-right')
      st = await editState(page)
      assert(st.types.join() === 'deskew,crop_auto,rotate,whiten,grayscale', `加右转（校正几步在前）：${JSON.stringify(st)}`)
      await dragRow(page, 'rotate', 'deskew', async () => page.screenshot({ path: `${OUT}/m20-img-flow-drag.png` }))
      await waitCanvas(page)
      st = await editState(page)
      const pv = (await opsCalls(page, 'imageops_preview')).at(-1)
      assert(st.types.join() === 'rotate,deskew,crop_auto,whiten,grayscale' && pv.args.ops[0].type === 'rotate', `拖到最前：${JSON.stringify(st)}；预览 ${JSON.stringify(pv.args.ops.map((o) => o.type))}`)
      // 键盘：把手上按 ↓ 下移一格，再按 ↑ 回来（焦点留在把手上）。
      await page.focus('[data-testid=op-row][data-type=rotate] [data-testid=op-drag]')
      await page.keyboard.press('ArrowDown')
      await sleep(100)
      await waitCanvas(page)
      const down = (await editState(page)).types.join()
      await page.keyboard.press('ArrowUp')
      await sleep(100)
      await waitCanvas(page)
      st = await editState(page)
      assert(down === 'deskew,rotate,crop_auto,whiten,grayscale' && st.types.join() === 'rotate,deskew,crop_auto,whiten,grayscale', `键盘上移下移：${down} → ${st.types.join()}`)
      await fillInput(page, '[data-testid=flow-edit-name]', name2)
      await page.screenshot({ path: `${OUT}/m20-img-flow-edit.png` })
      await click(page, '[data-testid=flow-edit-save]')
      await waitToast(page, `流程"${name2}"已保存`)
      await page.waitForFunction(() => !document.querySelector('[data-testid=flow-edit-banner]'), { timeout: 5000 })
      await waitCanvas(page)
      mine = (await ctx.admin('GET', '/api/image-flows')).items.find((f) => f.id === mine.id)
      st = await editState(page)
      assert(mine.flow_name === name2 && mine.steps.map((x) => x.type).join() === 'rotate,deskew,crop_auto,whiten,grayscale' && mine.steps[0].by === 90, `PATCH 后：${JSON.stringify(mine)}`)
      assert(!st.editing && !st.saveDisabled && st.types.join() === 'deskew,crop_auto,whiten,grayscale', `保存后回到原来的操作：${JSON.stringify(st)}`)
      await page.waitForSelector(`[data-testid=ops-flow][data-name="${name2}"]`, { timeout: 5000 })
      console.log(`  ✓ 改：顶上一条、"保存…"不能点；加右转排在校正几步里，拖到最前、预览跟着变；改名保存 → 服务器上 ${mine.steps.map((x) => x.type).join('、')}；回到原来的 4 行`)

      // 取消：回到原来的操作。
      await openFlowManage(page)
      await click(page, `[data-testid=flow-row][data-name="${name2}"] [data-testid=flow-edit]`)
      await page.waitForSelector('[data-testid=flow-edit-banner]', { visible: true, timeout: 5000 })
      await waitCanvas(page)
      await click(page, `[data-testid=op-row][data-type=rotate] [data-testid=op-remove]`)
      await waitCanvas(page)
      await click(page, '[data-testid=flow-edit-cancel]')
      await waitCanvas(page)
      st = await editState(page)
      mine = (await ctx.admin('GET', '/api/image-flows')).items.find((f) => f.id === mine.id)
      assert(!st.editing && st.types.join() === 'deskew,crop_auto,whiten,grayscale' && mine.steps.length === 5, `取消：${JSON.stringify(st)}`)
      // 改流程时"管理流程…""存为流程…"不能点；离开（点别的文件夹）先确认；原来的操作里手画的框换页时一起去掉，不会回到别的页上。
      await click(page, '[data-testid=op-btn][data-op=crop]')
      await dragOnImage(page, 0.1, 0.1, 0.9, 0.9)
      await click(page, '[data-testid=frame-confirm]')
      await sleep(100)
      await waitCanvas(page)
      assert((await editState(page)).types.includes('crop'), '原来的操作里有裁剪')
      await openFlowManage(page)
      await click(page, `[data-testid=flow-row][data-name="${name2}"] [data-testid=flow-edit]`)
      await page.waitForSelector('[data-testid=flow-edit-banner]', { visible: true, timeout: 5000 })
      await waitCanvas(page)
      await click(page, '[data-testid=ops-flow-more]')
      await page.waitForSelector('[data-testid=flow-menu-manage]', { visible: true, timeout: 5000 })
      const menuOff = await page.evaluate(() => ['flow-menu-manage', 'flow-menu-save'].map((id) => document.querySelector(`[data-testid=${id}]`).hasAttribute('data-disabled')))
      assert(menuOff.every(Boolean), `改流程时"管理流程…""存为流程…"置灰：${menuOff}`)
      await page.keyboard.press('Escape')
      await sleep(300)
      await click(page, `[data-testid=image-source-panel] [data-testid=tree-folder][data-folder-id="${ctx.boxA.id}"]`)
      const leave = await alertText(page)
      assert(leave.includes('放弃正在改的流程？'), `改流程时离开先确认：${leave}`)
      await confirmAlert(page, '取消')
      assert((await editState(page)).editing === name2, '不放弃：还在改')
      await click(page, thumb('F_02.jpg'))
      const sw = await alertText(page)
      assert(sw.includes('换一页会去掉手画的框'), `原来的操作里有手画的框，换页先确认：${sw}`)
      await confirmAlert(page, '换页')
      await waitCanvas(page)
      await click(page, '[data-testid=flow-edit-cancel]')
      await waitCanvas(page)
      st = await editState(page)
      assert(!st.editing && st.types.join() === 'deskew,crop_auto,whiten,grayscale', `换到 F_02 后取消：F_01 的裁剪不回来：${JSON.stringify(st)}`)
      console.log(`  ✓ 改流程时"管理流程…"不能点；点别的文件夹先确认「${leave}」；原来的操作里 F_01 的裁剪换页时去掉，取消后不回到 F_02 上`)

      // 别人刚改过：没保存，提示、退出改流程。
      await openFlowManage(page)
      await click(page, `[data-testid=flow-row][data-name="${name2}"] [data-testid=flow-edit]`)
      await page.waitForSelector('[data-testid=flow-edit-banner]', { visible: true, timeout: 5000 })
      await waitCanvas(page)
      await ctx.admin('PATCH', `/api/image-flows/${mine.id}`, { show_button: false, expected_updated_at: mine.updated_at })
      await click(page, `[data-testid=op-row][data-type=grayscale] [data-testid=op-remove]`)
      await waitCanvas(page)
      await click(page, '[data-testid=flow-edit-save]')
      await waitToast(page, '被别人改过')
      await page.waitForFunction(() => !document.querySelector('[data-testid=flow-edit-banner]'), { timeout: 5000 })
      mine = (await ctx.admin('GET', '/api/image-flows')).items.find((f) => f.id === mine.id)
      assert(mine.steps.length === 5 && !(await page.$(`[data-testid=ops-flow][data-name="${name2}"]`)), `别人改过：没保存，按钮跟着服务器（不显示）：${JSON.stringify(mine)}`)
      console.log('  ✓ 取消回到原来的操作；别人刚改过时提示没保存、退出改流程、重新载入')

      // 删除：先确认（应用里的确认框）。
      await openFlowManage(page)
      await click(page, `[data-testid=flow-row][data-name="${name2}"] [data-testid=flow-delete]`)
      const ask = await alertText(page)
      assert(ask.includes(name2), `删除的确认：${ask}`)
      // 确认框开在管理面板上（面板还开着，body 的 pointer-events 不会恢复，不用 confirmAlert）。
      await page.evaluate(() => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === '删除').click())
      await page.waitForFunction((n) => !document.querySelector('[role=alertdialog]') && !document.querySelector(`[data-testid=flow-row][data-name="${n}"]`), { timeout: 5000 }, name2)
      assert(!(await ctx.admin('GET', '/api/image-flows')).items.some((f) => f.id === mine.id), '服务器上删掉了')
      await click(page, '[data-testid=flow-manage-done]')
      console.log(`  ✓ 删除：先确认「${ask}」，删掉后列表、服务器上都没有了`)
    } finally {
      await dropFlows(ctx, '截图验证流程')
    }
  }),

  shell('m20-image-flows-scanner', async (page) => {
    const ctx = await context()
    await openImage(page, ctx.boxA.id, 6)
    const btns = await flowButtons(page)
    assert(btns.length >= 1 && btns[0].name === '清理背景' && !(await page.$('[data-testid=ops-flow-more]')), `没有 image.flows：${JSON.stringify(btns)}`)
    console.log('  ✓ 扫描员（没有"管理处理流程"）：/image 只有流程按钮，没有"···"')
  }),

  shellAs(
    'm20-image-old-server',
    'admin',
    async (page) => {
      const ctx = await context()
      await openImage(page, ctx.boxA.id, 6)
      await sleep(500)
      const btns = await flowButtons(page)
      assert(btns.length === 1 && btns[0].name === '清理背景' && btns[0].wide && !(await page.$('[data-testid=ops-flow-more]')), `旧服务器：${JSON.stringify(btns)}`)
      const t1 = await clickClean(page)
      assert(t1.startsWith('清理背景：加了'), `内置的清理背景照常：${t1}`)
      await page.screenshot({ path: `${OUT}/m20-img-old-server.png` })
      console.log(`  ✓ 旧服务器（流程接口 404）：admin 也只有内置的"清理背景"、没有"···"；点了照常「${t1}」`)
    },
    { init: { noFlows: true } },
  ),

  shell(
    'm17-image-from-files',
    async (page) => {
      const ctx = await context()
      const F = ctx.F
      const origin = new URL(page.url()).origin
      await page.goto(`${origin}/files?folder=${ctx.boxA.id}`, { waitUntil: IDLE })
      await page.waitForSelector(`[data-file-id="${F('A_02').file_id}"]`, { timeout: 20000 })
      await page.click(`[data-file-id="${F('A_02').file_id}"]`)
      await page.keyboard.down(MOD)
      await page.click(`[data-file-id="${F('A_05').file_id}"]`)
      await page.keyboard.up(MOD)
      await sleep(200)
      await page.screenshot({ path: `${OUT}/m17-img-files-bar.png` })
      await click(page, '[data-testid=bar-edit-image]')
      await page.waitForSelector('[data-testid=image-page]', { timeout: 10000 })
      await waitList(page, 6)
      await waitCanvas(page)
      const d = await pageData(page)
      assert(new URL(page.url()).searchParams.get('folder') === ctx.boxA.id && d.current === 'A_02.jpg' && d.selected.join() === 'A_02.jpg,A_05.jpg' && d.count === '选中 2 页', `带过来的选择：${JSON.stringify(d)}`)
      await openSheet(page)
      const sh = await sheetData(page)
      assert(sh.scopes.join() === '这一页,选中的 2 页,全部 6 页' && sh.scope === 'selected' && sh.nothing === '还没有操作' && !sh.canSave, `面板：${JSON.stringify(sh)}`)
      console.log('  ✓ /files 选两页 → 选择栏"修图"→ /image 带着文件夹、预先选好这两页；没有操作时原位置不能保存')
    },
    { shot: { path: '/files' } },
  ),

  {
    name: 'm17-image-browser',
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
  shell(
    'm17-image-old-client',
    async (page) => {
      await page.waitForSelector('[data-testid=image-client-old]', { timeout: 10000 })
      const t = await text(page, '[data-testid=image-client-old]')
      assert(t === '这个版本的客户端没有这项功能，请升级客户端', `客户端没有 imageops：${t}`)
      console.log('  ✓ 客户端没有 imageops 能力：/image 提示"请升级客户端"')
    },
    { init: { capabilities: ALL_CAPABILITIES.filter((c) => c !== 'imageops') } },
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
