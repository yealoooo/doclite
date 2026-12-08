// 文件夹自动处理（M20-2b，requirements 5.14"文件夹自动处理"；Mockup doclite-image-flows.html 的"文件夹自动处理"）的截图和断言。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=<管理员密码> npm run screenshots -- --spec scripts/shots/m20-image-auto.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 壳模式（/image 只在客户端里），`--base` 指向 devshell；要 `npm run seed` 的 DEMO-A 和演示账号。**server 要在执行后台任务**
// （JOB_CONCURRENCY ≥ 1：自动处理是后台任务 image_flow），版面模型可以没有（清理背景不找章）。
// 脚本在 DEMO-A 根下建「截图验证 M20-2 自动处理 <时间>」：「自动」（右键设成清理背景）下面「跟上级」「不自动」，另有「在用」（接口
// 设成脚本建的流程「截图验证自动 <时间>」）。页是合成页（端正的 scan-pages.mjs、扫歪了的 skewed-page.mjs、脚本里画的空白页），扫描员用接口上传。跑完最后一张（含
// --only 选的）后把几个文件夹的设置改回跟上级、删掉流程和文件夹（失败了也删）。
//
// 截图（docs/screenshots/m20，或 --out）：
// - m20-image-auto（admin，有"管理处理流程"）：「自动」右键 → 自动处理 ▸（m20-img-auto-menu：不自动处理 / 跟上级（不自动处理）勾着 /
//   各个流程）→ 清理背景：树上「自动」标"自动"，下面两个淡一些（跟上级），气泡写流程名（m20-img-auto-tree）；左下角"自动处理 · 清理背景"；
//   「跟上级」右键：跟上级（清理背景）勾着 → 不自动处理 → 再改回跟上级；「不自动」选中后按 Shift+F10 打开菜单 → 不自动处理，标记去掉。
//   扫描员往「自动」传 3 页端正的和 1 页空白页、「跟上级」「不自动」各 1 页扫歪了的 → 等后台处理完（轮询结果接口）：「自动」「跟上级」的页
//   都是 v2（edit_ops 带 image_flow 和 steps），「不自动」的还是 v1；缩略图换成新版本的封面，当前页重新读成 v2；左下角的统计同接口
//   （m20-img-auto-result）；只记要人看的没做的步骤（M20-2c）：端正的页没有点，空白页测不出方向、倾斜，缩略图上有橙点，气泡写
//   "测不出这一页的方向"等（m20-img-auto-dot）；点"n 页有没做的步骤"跳到它；历史版本里 v2 写"自动处理（清理背景）"和几步，
//   空白页测不出的写"测不出方向""测不出倾斜"（M22-5，m20-img-auto-history）；看着 v1 时这一页改名、同一文件夹另一页处理完都不打断；页面之外修出 v3 后点去掉（current false），看着
//   历史版本时不重新读、回到操作后读成 v3；「跟上级」的左下角"（跟上级）· 处理了 1 页"；「不自动」没有这一块。
// - m20-image-auto-manage（admin）：管理流程里写"n 个文件夹在用"（m20-img-auto-manage）；删在用的流程：确认 → 服务器 409 → 确认框
//   里列出在用的文件夹（m20-img-auto-in-use）。
// - m20-image-auto-log（admin，/files）：自动处理的页的文件日志"自动处理（清理背景）"（m20-img-auto-log）。
// - m20-image-auto-audit（admin，系统管理 → 审计日志）：设自动处理的审计写"改自动处理"、"跟上级 → 清理背景"（m20-img-auto-audit）。
// - m20-image-auto-scanner：扫描员没有"管理处理流程"：树上照样有"自动"、左下角的结果，右键没有菜单。

import jpeg from 'jpeg-js'

import { coverSize } from '../lib/scan-pages.mjs'
import {
  alertText,
  assert,
  BASE,
  baseContext,
  cleanBytes,
  sealBytes,
  click,
  demoPassword,
  editPage,
  hoverTip,
  IDLE,
  opsCalls,
  ONLY,
  OUT as OUT17,
  SCANNER,
  shellInit,
  skewedBytes,
  sleep,
  snapshotsOf,
  stamp,
  uploadPage,
  waitCanvas,
  waitToast,
} from '../lib/imageops-shots.mjs'
import { resetDevshellBridge } from '../lib/wails-mock.mjs'

const OUT = process.argv.includes('--out') ? OUT17 : '../docs/screenshots/m20'
const PRESET = '清理背景'
/** 后台处理完一批的最长等待。 */
const PROCESS_TIMEOUT = 180_000

/** 一张空白页（发黄的纸、一点噪点，没有字）：自动摆正、自动纠斜测不出（M20-2c 只记这种没做的步骤）。 */
function blankBytes(seed) {
  const width = 1240
  const height = 1754
  let h = 0x811c9dc5
  for (const ch of Buffer.from(seed, 'utf8')) h = Math.imul(h ^ ch, 0x01000193) >>> 0
  const rand = () => ((h = Math.imul(h ^ (h >>> 13), 0x5bd1e995) >>> 0) & 0xffff) / 0xffff
  const data = Buffer.alloc(width * height * 4)
  for (let i = 0; i < data.length; i += 4) {
    const n = Math.round((rand() - 0.5) * 10)
    data[i] = 240 + n
    data[i + 1] = 233 + n
    data[i + 2] = 214 + n
    data[i + 3] = 255
  }
  const cs = coverSize(width, height)
  const cover = Buffer.alloc(cs.width * cs.height * 4)
  for (let y = 0; y < cs.height; y++) {
    for (let x = 0; x < cs.width; x++) {
      const sx = Math.min(width - 1, Math.floor(((x + 0.5) * width) / cs.width))
      const sy = Math.min(height - 1, Math.floor(((y + 0.5) * height) / cs.height))
      data.copy(cover, (y * cs.width + x) * 4, (sy * width + sx) * 4, (sy * width + sx) * 4 + 4)
    }
  }
  return {
    data: Buffer.from(jpeg.encode({ data, width, height }, 90).data),
    cover: Buffer.from(jpeg.encode({ data: cover, width: cs.width, height: cs.height }, 75).data),
    type: 'image/jpeg',
    ext: 'jpg',
  }
}

let ctxPromise = null
let temp = null

function context() {
  ctxPromise ??= (async () => {
    await resetDevshellBridge(BASE)
    const ctx = await baseContext()
    const t = stamp()
    const name = `截图验证 M20-2 自动处理 ${t}`
    const top = await ctx.admin('POST', '/api/folders', { parent_id: ctx.project.root_folder_id, folder_name: name, remark: 'M20-2b 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name, folders: [], flowId: null }
    const mk = async (parent, folderName) => {
      const f = await ctx.admin('POST', '/api/folders', { parent_id: parent, folder_name: folderName })
      temp.folders.push(f.id)
      return f
    }
    const auto = await mk(top.id, '自动')
    const inherit = await mk(auto.id, '跟上级')
    const none = await mk(auto.id, '不自动')
    const inUse = await mk(top.id, '在用')
    const flow = await ctx.admin('POST', '/api/image-flows', { flow_name: `截图验证自动 ${t}`, steps: [{ type: 'deskew' }], show_button: false })
    temp.flowId = flow.id
    await ctx.admin('PUT', `/api/folders/${inUse.id}/image-flow`, { mode: 'flow', flow_id: flow.id })
    const flows = (await ctx.admin('GET', '/api/image-flows')).items
    const preset = flows.find((f) => f.is_preset)
    return { ...ctx, t, top, topName: name, auto, inherit, none, inUse, flow, preset, seed: `M20-2b ${t} ${Math.random()}`, files: {}, folderFiles: {} }
  })()
  return ctxPromise
}

async function dropTemp() {
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise.catch(() => null)
  if (ctx) {
    for (const id of temp.folders) await ctx.admin('PUT', `/api/folders/${id}/image-flow`, { mode: 'inherit' }, { allow: [404] })
    if (temp.flowId) await ctx.admin('DELETE', `/api/image-flows/${temp.flowId}`, undefined, { allow: [404, 409] })
    await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  }
  console.log(`  已删除临时文件夹「${temp.name}」、流程，文件夹的设置改回跟上级`)
  temp = null
}

// ---------- 页面上的操作 ----------

async function waitList(page, count) {
  await page.waitForFunction(
    (n) => {
      const el = document.querySelector('[data-testid=image-page]')
      return el && el.dataset.list === 'ready' && (n === undefined || Number(el.dataset.count) === n)
    },
    { timeout: 30000, polling: 100 },
    count,
  )
  await sleep(300)
}

/** 打开 /image 的一个文件夹（有页时等第一页的预览出来）。 */
async function openImage(page, folderId, count) {
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/image?folder=${folderId}`, { waitUntil: IDLE })
  await waitList(page, count)
  if (count) await waitCanvas(page)
}

const row = (id) => `[data-testid=image-tree-area] [data-testid=tree-folder][data-folder-id="${id}"]`
const thumb = (fileId) => `[data-testid=film-thumb][data-key="${fileId}"]`

/** 右键一个文件夹，打开"自动处理 ▸"，返回子菜单的各项。 */
async function openAutoMenu(page, folderId, { keyboard = false } = {}) {
  if (keyboard) {
    await page.focus(row(folderId))
    await page.keyboard.down('Shift')
    await page.keyboard.press('F10')
    await page.keyboard.up('Shift')
  } else {
    await page.click(row(folderId), { button: 'right' })
  }
  await page.waitForSelector(`[data-testid=folder-menu][data-folder-id="${folderId}"]`, { visible: true, timeout: 5000 })
  if (keyboard) {
    // 键盘打开的：焦点在菜单里，→ 打开"自动处理 ▸"。
    await sleep(200)
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('ArrowRight')
    await page.waitForSelector('[data-testid=menu-auto-sub]', { visible: true, timeout: 5000 })
    await sleep(250)
    return menuItems(page)
  }
  await click(page, '[data-testid=menu-auto]')
  await page.waitForSelector('[data-testid=menu-auto-sub]', { visible: true, timeout: 5000 })
  await sleep(250)
  return menuItems(page)
}

function menuItems(page) {
  return page.$$eval('[data-testid=menu-auto-item]', (els) =>
    els.map((el) => ({ mode: el.dataset.mode, name: el.dataset.name ?? null, text: el.textContent.replace(/\s+/g, ' ').trim(), checked: el.dataset.checked === 'true' })),
  )
}

async function closeMenu(page) {
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await page.waitForFunction(() => !document.querySelector('[data-testid=folder-menu]'), { timeout: 5000 })
  await sleep(200)
}

/** 在打开的子菜单里点一项，等提示。 */
async function pickAuto(page, sel, toastPart) {
  await click(page, `[data-testid=menu-auto-sub] ${sel}`)
  await waitToast(page, toastPart)
  await page.waitForFunction(() => !document.querySelector('[data-testid=folder-menu]'), { timeout: 5000 })
  await sleep(300)
}

/** 树上的"自动"：folder_id → {own, title}。 */
function treeTags(page) {
  return page.$$eval('[data-testid=tree-auto]', (els) => Object.fromEntries(els.map((el) => [el.dataset.folderId, { own: el.dataset.own === 'true', title: el.getAttribute('title') }])))
}

function autoBox(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-auto]')
    return el ? { flow: el.dataset.flow, own: el.dataset.own ?? null, text: el.textContent.replace(/\s+/g, ' ').trim(), summary: el.querySelector('[data-testid=image-auto-summary]').textContent.replace(/\s+/g, ' ').trim() } : null
  })
}

/** 左下角的统计应该写什么（同 lib/imageflow 的 flowRunParts）。 */
function expectedSummary(c) {
  const parts = []
  if (c.done + c.unchanged) parts.push(`处理了 ${c.done + c.unchanged} 页`)
  if (c.missing) parts.push(`${c.missing} 页有没做的步骤`)
  if (c.skipped) parts.push(`${c.skipped} 页跳过`)
  if (c.failed) parts.push(`${c.failed} 页失败`)
  if (c.queued) parts.push(`${c.queued} 页排队中`)
  return parts.join(' · ') || '之后上传、重扫的页自动处理'
}

/** 轮询结果接口，直到这个文件夹直接放着的 n 页都处理完（不在排队）。 */
async function waitProcessed(ctx, folderId, n) {
  const until = Date.now() + PROCESS_TIMEOUT
  for (;;) {
    const r = await ctx.admin('GET', `/api/folders/${folderId}/image-flow-runs`)
    const c = r.counts
    if (!c.queued && c.done + c.unchanged + c.skipped + c.failed >= n) return r
    if (Date.now() > until) throw new Error(`等后台处理超时：${JSON.stringify(c)}`)
    await sleep(1000)
  }
}

const OP_NAME = { orient: '自动摆正', deskew: '自动纠斜', crop_auto: '去黑边', holes: '去装订孔', spine: '去书脊阴影', despeckle: '去噪', whiten: '去底色' }

const shellAs = (name, user, prepare, extra = {}) => ({
  name,
  path: '/image',
  shell: true,
  waitUntil: IDLE,
  init: async (page) => shellInit(page, await context(), user),
  prepare,
  ...extra,
})

const shots = [
  shellAs('m20-image-auto', 'admin', async (page) => {
    const ctx = await context()
    await openImage(page, ctx.auto.id, 0)
    await page.waitForSelector(row(ctx.none.id), { visible: true, timeout: 10000 })

    // 「自动」右键 → 自动处理 ▸：跟上级（不自动处理）勾着；各个流程。
    let items = await openAutoMenu(page, ctx.auto.id)
    const names = items.filter((x) => x.mode === 'flow').map((x) => x.name)
    assert(
      items[0].mode === 'none' && items[0].text === '不自动处理' && !items[0].checked && items[1].mode === 'inherit' && items[1].text === '跟上级（不自动处理）' && items[1].checked && names[0] === PRESET && names.includes(ctx.flow.flow_name),
      `「自动」的菜单：${JSON.stringify(items)}`,
    )
    await page.screenshot({ path: `${OUT}/m20-img-auto-menu.png` })
    await pickAuto(page, `[data-testid=menu-auto-item][data-name="${PRESET}"]`, `自动：之后上传、重扫的页自动按"${PRESET}"处理`)
    const rows = (await ctx.admin('GET', `/api/projects/${ctx.project.id}/folder-image-flows`)).items
    assert(rows.some((r) => r.folder_id === ctx.auto.id && r.flow_id === ctx.preset.id), `设好了：${JSON.stringify(rows)}`)
    let tags = await treeTags(page)
    assert(tags[ctx.auto.id]?.own && tags[ctx.inherit.id]?.own === false && tags[ctx.none.id]?.own === false && tags[ctx.inUse.id]?.own, `树上的"自动"：${JSON.stringify(tags)}`)
    const tip = await hoverTip(page, `[data-testid=tree-auto][data-folder-id="${ctx.auto.id}"]`)
    assert(tip === `自动处理：${PRESET}`, `"自动"的气泡：${tip}`)
    let box = await autoBox(page)
    assert(box && box.flow === PRESET && box.own === 'true' && box.summary === '之后上传、重扫的页自动处理', `左下角：${JSON.stringify(box)}`)
    console.log(`  ✓ 右键 → 自动处理 ▸ ${items.map((x) => `${x.checked ? '✓' : ''}${x.text}`).join(' / ')} → 清理背景；树上标"自动"（下级淡一些），气泡「${tip}」；左下角「${box.text}」`)

    // 「跟上级」：跟上级（清理背景）勾着 → 不自动处理 → 改回跟上级。
    items = await openAutoMenu(page, ctx.inherit.id)
    assert(items.find((x) => x.mode === 'inherit')?.text === `跟上级（${PRESET}）` && items.find((x) => x.mode === 'inherit').checked, `「跟上级」的菜单：${JSON.stringify(items)}`)
    await pickAuto(page, '[data-testid=menu-auto-item][data-mode=none]', '跟上级：不自动处理')
    tags = await treeTags(page)
    assert(!tags[ctx.inherit.id], `不自动处理：没有"自动"：${JSON.stringify(tags)}`)
    items = await openAutoMenu(page, ctx.inherit.id)
    assert(items.find((x) => x.mode === 'none').checked, `不自动处理勾着：${JSON.stringify(items)}`)
    await pickAuto(page, '[data-testid=menu-auto-item][data-mode=inherit]', `跟上级：之后上传、重扫的页自动按"${PRESET}"处理`)
    tags = await treeTags(page)
    assert(tags[ctx.inherit.id]?.own === false, `改回跟上级：${JSON.stringify(tags)}`)

    // 「不自动」：键盘打开菜单（Shift+F10）→ 不自动处理。
    items = await openAutoMenu(page, ctx.none.id, { keyboard: true })
    assert(items.find((x) => x.mode === 'inherit').checked, `「不自动」原来跟上级：${JSON.stringify(items)}`)
    await pickAuto(page, '[data-testid=menu-auto-item][data-mode=none]', '不自动：不自动处理')
    tags = await treeTags(page)
    assert(!tags[ctx.none.id] && tags[ctx.auto.id]?.own, `「不自动」没有标记：${JSON.stringify(tags)}`)
    // 根文件夹没有"跟上级"。
    items = await openAutoMenu(page, ctx.project.root_folder_id)
    assert(!items.some((x) => x.mode === 'inherit') && items[0].mode === 'none' && items[0].checked, `根文件夹：${JSON.stringify(items)}`)
    await closeMenu(page)
    await page.screenshot({ path: `${OUT}/m20-img-auto-tree.png` })
    console.log('  ✓ 「跟上级」：跟上级（清理背景）勾着 → 不自动处理 → 改回；「不自动」Shift+F10 打开菜单 → 不自动处理；根文件夹没有"跟上级"')

    // 上传：「自动」3 页端正的合成页（scan-pages.mjs，摆正、纠斜测得出）、1 页空白页（测不出方向、倾斜），「跟上级」「不自动」各 1 页
    // 扫歪了的。
    const up = async (folder, key, bytes) => {
      const res = await uploadPage(ctx.scanner, folder.id, `${key}.${bytes.ext}`, bytes)
      ctx.files[key] = res.file_id
      ctx.folderFiles[key] = res.folder_file_id
      return res.file_id
    }
    await up(ctx.auto, 'Z_01', cleanBytes(`${ctx.seed}#Z_01`, 1))
    await up(ctx.auto, 'Z_02', cleanBytes(`${ctx.seed}#Z_02`, 2))
    await up(ctx.auto, 'Z_03', sealBytes(`${ctx.seed}#Z_03`, 3))
    await up(ctx.auto, 'B_01', blankBytes(`${ctx.seed}#B_01`))
    await up(ctx.inherit, 'G_01', skewedBytes(`${ctx.seed}#G_01`, 2.5))
    await up(ctx.none, 'N_01', skewedBytes(`${ctx.seed}#N_01`, -2.5))
    const started = Date.now()
    const runs = await waitProcessed(ctx, ctx.auto.id, 4)
    const runsInherit = await waitProcessed(ctx, ctx.inherit.id, 1)
    const runsNone = await ctx.admin('GET', `/api/folders/${ctx.none.id}/image-flow-runs`)
    const sec = Math.round((Date.now() - started) / 1000)
    assert(runs.counts.done === 4 && runsInherit.counts.done === 1, `都处理了：${JSON.stringify(runs.counts)} ${JSON.stringify(runsInherit.counts)}`)
    assert(!runsNone.flow && Object.values(runsNone.counts).every((n) => n === 0), `「不自动」没有处理：${JSON.stringify(runsNone)}`)
    const latest = {}
    for (const k of ['Z_01', 'Z_02', 'Z_03', 'B_01', 'G_01']) {
      const snaps = await snapshotsOf(ctx, ctx.files[k])
      const last = snaps.at(-1)
      latest[ctx.files[k]] = last.snapshot_id
      const eo = last.edit_ops ?? {}
      assert(snaps.length === 2 && last.snapshot_type === 'edit' && eo.image_flow?.flow_name === PRESET && Array.isArray(eo.steps) && eo.steps.length > 0, `${k} 的新版本：${JSON.stringify(last)}`)
    }
    const nSnaps = await snapshotsOf(ctx, ctx.files.N_01)
    assert(nSnaps.length === 1, `N_01 没有处理：${nSnaps.length} 版`)
    // M20-2c：只记要人看的没做的步骤（自动摆正、自动纠斜测不出）——没找到黑边、装订孔、书脊阴影都不记；空白页测不出方向、倾斜。
    // 合成页上的字是短横条，方向模型对有的页也没把握（测不出方向），所以端正的页里只要求至少一页什么都没记。
    const itemOf = (k) => runs.items.find((x) => x.file_id === ctx.files[k])
    const blank = itemOf('B_01')
    assert(runs.items.every((x) => x.missing.every((m) => m.status === 'nothing' && ['orient', 'deskew'].includes(m.type))), `只记测不出方向、倾斜：${JSON.stringify(runs.items)}`)
    const clean = ['Z_01', 'Z_02', 'Z_03'].filter((k) => !itemOf(k)?.missing.length)
    assert(clean.length > 0, `端正的页里至少一页什么都没记：${JSON.stringify(runs.items)}`)
    assert(blank && blank.current !== false && blank.missing.length && blank.missing.every((m) => m.status === 'nothing' && ['orient', 'deskew'].includes(m.type)), `空白页测不出方向、倾斜：${JSON.stringify(blank)}`)
    console.log(`  ✓ 传 6 页，${sec} 秒内后台处理完：「自动」4 页、「跟上级」1 页都是 v2（edit_ops 带 image_flow 和 steps），「不自动」的还是 v1；只记测不出方向、倾斜（空白页：${blank.missing.map((m) => m.type).join('、')}）`)

    // 页面跟着刷新：缩略图换成 v2 的封面（取图地址 /shell/img/cover/<file_id>/<snapshot_id>），左下角的统计同接口。
    await page.waitForFunction(() => Number(document.querySelector('[data-testid=image-page]')?.dataset.count) === 6, { timeout: 20000, polling: 200 })
    const want = expectedSummary(runs.counts)
    await page.waitForFunction((w) => document.querySelector('[data-testid=image-auto-summary]')?.textContent.replace(/\s+/g, ' ').trim() === w, { timeout: 20000, polling: 200 }, want)
    const covers = async () =>
      page.evaluate((ids) => Object.fromEntries(ids.map((id) => [id, document.querySelector(`[data-testid=film-thumb][data-key="${id}"] img`)?.getAttribute('src') ?? null])), Object.keys(latest))
    await page
      .waitForFunction(
        (want) => Object.entries(want).every(([id, sid]) => (document.querySelector(`[data-testid=film-thumb][data-key="${id}"] img`)?.getAttribute('src') ?? '').endsWith(`/${id}/${sid}`)),
        { timeout: 20000, polling: 200 },
        latest,
      )
      .catch(async () => {
        throw new Error(`缩略图没换成 v2 的封面：${JSON.stringify(await covers())}`)
      })
    // 当前页（处理前就打开着，「不自动」的除外）重新读成了新版本。
    const curKey = await page.$eval('[data-testid=film-thumb][data-current=true]', (el) => el.dataset.key)
    assert(latest[curKey], `当前页是处理了的页：${curKey}`)
    const lastOpen = async (fid) => (await opsCalls(page, 'imageops_preview')).filter((c) => c.args.source?.fileId === fid && !c.args.ops.length).at(-1)?.result?.version_no
    for (let i = 0; i < 50 && (await lastOpen(curKey)) !== 2; i++) await sleep(200)
    assert((await lastOpen(curKey)) === 2, `当前页重新读成 v2：${await lastOpen(curKey)}`)
    await waitCanvas(page)
    box = await autoBox(page)
    await page.screenshot({ path: `${OUT}/m20-img-auto-result.png` })

    // 缩略图上的点：记了没做的步骤的页（空白页一定有），什么都没记的端正的页没有。
    const flaggedNow = () => page.$$eval('[data-testid=film-thumb][data-flag=true]', (els) => els.map((el) => el.dataset.key).sort())
    let flagged = await flaggedNow()
    const wantFlags = runs.items.filter((x) => x.current !== false && x.missing.length).map((x) => x.file_id).sort()
    assert(flagged.join() === wantFlags.join() && flagged.includes(ctx.files.B_01) && clean.every((k) => !flagged.includes(ctx.files[k])), `有点的页：${JSON.stringify(flagged)}，接口 ${JSON.stringify(wantFlags)}`)
    // 气泡：哪几步没做和原因（同编辑器："测不出这一页的方向""测不出倾斜"）。
    const el = await page.waitForSelector(thumb(ctx.files.B_01), { visible: true })
    const b = await el.boundingBox()
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2)
    await page.waitForFunction(() => document.querySelector('body > [role=tooltip]:not(.hidden)'), { timeout: 3000, polling: 50 })
    const dotTip = await page.$eval('body > [role=tooltip]', (t) => t.textContent.trim())
    await page.screenshot({ path: `${OUT}/m20-img-auto-dot.png` })
    await page.mouse.move(2, 2)
    await sleep(150)
    const WHY = { orient: '自动摆正：测不出这一页的方向', deskew: '自动纠斜：测不出倾斜' }
    assert(dotTip.includes('自动处理没做的步骤') && blank.missing.every((m) => dotTip.includes(WHY[m.type])), `点的气泡：${dotTip}；${JSON.stringify(blank.missing)}`)
    console.log(`  ✓ 缩略图换成 v2 的封面；左下角「${box.text}」；${flagged.length} 页有橙点（${clean.join('、')} 什么都没记、没有点），空白页的气泡「${dotTip.replace(/\n/g, ' / ')}」`)

    // 点"n 页有没做的步骤"：跳到标点的第一页（按一排里的先后）。
    const order = await page.$$eval('[data-testid=film-thumb]', (els) => els.map((x) => x.dataset.key))
    const firstFlag = order.find((k) => flagged.includes(k))
    await click(page, thumb(ctx.files.N_01))
    await waitCanvas(page)
    await click(page, '[data-testid=auto-missing]')
    await page.waitForSelector(`${thumb(firstFlag)}[data-current=true]`, { timeout: 5000 })
    await waitCanvas(page)
    console.log('  ✓ 点"有没做的步骤"跳到标点的第一页')
    if (firstFlag !== ctx.files.B_01) {
      await click(page, thumb(ctx.files.B_01))
      await waitCanvas(page)
    }

    // 历史版本：v2 写"自动处理（清理背景）"和几步。
    await click(page, '[data-testid=ops-versions]')
    await page.waitForSelector('[data-testid=ops-panel][data-pane=versions] [data-testid=edit-version]', { timeout: 10000 })
    await sleep(500)
    const vers = await page.$$eval('[data-testid=edit-version]', (els) => els.map((x) => ({ v: x.dataset.version, cur: x.dataset.current === 'true', text: x.textContent.replace(/\s+/g, ' ').trim() })))
    assert(vers.length === 2 && vers[0].v === '2' && vers[0].cur && vers[0].text.includes(`自动处理（${PRESET}）`) && vers[1].text.includes('原始上传'), `历史版本：${JSON.stringify(vers)}`)
    const steps = await page.$$eval('[data-testid=edit-version][data-version="2"] [data-testid=edit-step], [data-testid=edit-version][data-version="2"] [data-testid=edit-version-steps]', (els) => els.map((x) => x.textContent.replace(/\s+/g, ' ').trim()))
    assert(steps.length > 0, `v2 下面写了几步：${JSON.stringify(vers[0])}`)
    // M22-5：空白页测不出的那几步写"测不出方向""测不出倾斜"（同气泡），不写"不用转""已经是正的"。
    const UNDET = { orient: '测不出方向', deskew: '测不出倾斜' }
    const stepRows = await page.$$eval('[data-testid=edit-version][data-version="2"] [data-testid=edit-step]', (els) => els.map((x) => ({ type: x.dataset.type, text: x.textContent.replace(/\s+/g, ' ').trim() })))
    assert(blank.missing.every((m) => stepRows.some((r) => r.type === m.type && r.text.includes(UNDET[m.type]))) && !stepRows.some((r) => /不用转|已经是正的/.test(r.text)), `空白页 v2 的几步写测不出：${JSON.stringify(stepRows)}`)
    await page.screenshot({ path: `${OUT}/m20-img-auto-history.png` })
    console.log(`  ✓ 历史版本：v2「${vers[0].text.slice(0, 60)}」；测不出的几步「${stepRows.filter((r) => UNDET[r.type]).map((r) => r.text).join('、')}」`)

    // 正看着 v1 时，这一页来了 files.changed 但版本没变（改名）、这个文件夹里另一页处理完：不打断看历史版本。
    const viewingV1 = () =>
      page.evaluate(() => ({
        showing: document.querySelector('[data-testid=edit-canvas]')?.dataset.showing ?? null,
        viewing: document.querySelector('[data-testid=edit-version][data-version="1"]')?.dataset.viewing === 'true',
      }))
    await click(page, '[data-testid=edit-version][data-version="1"]')
    await page.waitForFunction(() => document.querySelector('[data-testid=edit-canvas]')?.dataset.showing === 'version', { timeout: 10000 })
    const opensBefore = (await opsCalls(page, 'imageops_preview')).length
    await ctx.admin('PATCH', `/api/folder-files/${ctx.folderFiles.B_01}`, { file_name: 'B_01 空白.jpg' })
    await up(ctx.auto, 'Z_04', cleanBytes(`${ctx.seed}#Z_04`, 4))
    await waitProcessed(ctx, ctx.auto.id, 5)
    await sleep(2500) // 事件合批、图片信息重取
    let vv = await viewingV1()
    const opensAfter = (await opsCalls(page, 'imageops_preview')).filter((c) => !c.args.ops.length).slice(opensBefore)
    assert(vv.showing === 'version' && vv.viewing && !opensAfter.some((c) => c.args.source?.fileId === ctx.files.B_01), `看着 v1 时不被打断：${JSON.stringify(vv)}；重新读了 ${opensAfter.length} 次`)
    console.log('  ✓ 看着历史版本 v1 时，改名、同一文件夹另一页处理完：不打断、不重新读')

    // 这一页在页面之外又修了一版（v3）：点去掉（记录不再是现在的版本，current false）；看着 v1 时不重新读，回到操作后读成 v3。
    await editPage(ctx.admin, ctx.files.B_01, 2, { rotate: 180 }, blankBytes(`${ctx.seed}#B_01 v3`))
    await page.waitForFunction((id) => !document.querySelector(`[data-testid=film-thumb][data-key="${id}"]`)?.dataset.flag, { timeout: 15000, polling: 200 }, ctx.files.B_01)
    const after = (await ctx.admin('GET', `/api/folders/${ctx.auto.id}/image-flow-runs`)).items.find((x) => x.file_id === ctx.files.B_01)
    assert(after && after.current === false, `修过之后 current 是 false：${JSON.stringify(after)}`)
    flagged = await flaggedNow()
    assert(!flagged.includes(ctx.files.B_01), `空白页没有点了：${JSON.stringify(flagged)}`)
    vv = await viewingV1()
    assert(vv.showing === 'version' && vv.viewing, `看着 v1 时出了 v3 也不打断：${JSON.stringify(vv)}`)
    await click(page, '[data-testid=versions-back]')
    for (let i = 0; i < 50 && (await lastOpen(ctx.files.B_01)) !== 3; i++) await sleep(200)
    assert((await lastOpen(ctx.files.B_01)) === 3, `回到操作后读成 v3：${await lastOpen(ctx.files.B_01)}`)
    await waitCanvas(page)
    console.log('  ✓ 页面之外修出 v3：空白页的点去掉（current false）；看着历史版本时不重新读，回到操作后读成 v3')

    // 「跟上级」：左下角"（跟上级）"；「不自动」：没有这一块。
    await click(page, row(ctx.inherit.id))
    await page.waitForFunction(() => document.querySelector('[data-testid=image-auto]')?.dataset.own === 'false', { timeout: 10000 })
    box = await autoBox(page)
    assert(box.text.startsWith(`自动处理 · ${PRESET}（跟上级）`) && box.summary === expectedSummary(runsInherit.counts), `「跟上级」的左下角：${JSON.stringify(box)}`)
    await click(page, row(ctx.none.id))
    await waitList(page, 1)
    await sleep(800)
    assert(!(await autoBox(page)), '「不自动」没有自动处理的一块')
    console.log(`  ✓ 「跟上级」左下角「${box.text}」；「不自动」没有这一块`)
  }),

  shellAs('m20-image-auto-manage', 'admin', async (page) => {
    const ctx = await context()
    await openImage(page, ctx.inUse.id, 0)
    await click(page, '[data-testid=ops-flow-more]')
    await click(page, '[data-testid=flow-menu-manage]')
    await page.waitForSelector('[data-testid=flow-manage-sheet]', { visible: true, timeout: 5000 })
    await sleep(350)
    const list = await page.$$eval('[data-testid=flow-row]', (els) => els.map((el) => ({ name: el.dataset.name, use: el.querySelector('[data-testid=flow-in-use]')?.textContent.trim() ?? null })))
    const server = (await ctx.admin('GET', '/api/image-flows')).items
    for (const f of server) {
      const r = list.find((x) => x.name === f.flow_name)
      assert(r && r.use === (f.folder_count ? `${f.folder_count} 个文件夹在用` : null), `${f.flow_name}：${JSON.stringify(r)}，接口 folder_count ${f.folder_count}`)
    }
    assert(list.find((x) => x.name === ctx.flow.flow_name).use === '1 个文件夹在用', `脚本建的流程在用：${JSON.stringify(list)}`)
    await page.screenshot({ path: `${OUT}/m20-img-auto-manage.png` })
    await click(page, `[data-testid=flow-row][data-name="${ctx.flow.flow_name}"] [data-testid=flow-delete]`)
    let t = await alertText(page)
    assert(t.includes(`删除流程"${ctx.flow.flow_name}"？`), `先确认：${t}`)
    await page.evaluate(() => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === '删除').click())
    await page.waitForSelector('[data-testid=flow-in-use-folders]', { visible: true, timeout: 5000 })
    await sleep(300)
    t = await alertText(page)
    const paths = await page.$$eval('[data-testid=flow-in-use-folder]', (els) => els.map((x) => x.textContent.trim()))
    assert(t.includes('有 1 个文件夹在用，不能删除') && paths.length === 1 && paths[0].startsWith(`${ctx.project.project_name} · `) && paths[0].endsWith(`${ctx.topName}/在用`), `在用的不能删：${t}；${JSON.stringify(paths)}`)
    await page.screenshot({ path: `${OUT}/m20-img-auto-in-use.png` })
    await page.evaluate(() => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === '好的').click())
    await page.waitForFunction(() => !document.querySelector('[role=alertdialog]'), { timeout: 5000 })
    assert((await ctx.admin('GET', '/api/image-flows')).items.some((f) => f.id === ctx.flow.id), '流程还在')
    await click(page, '[data-testid=flow-manage-done]')
    console.log(`  ✓ 管理流程写"n 个文件夹在用"（同接口的 folder_count）；删在用的：确认 → 「${t.slice(0, 40)}…」列出 ${paths[0]}`)
  }),

  shellAs(
    'm20-image-auto-log',
    'admin',
    async (page) => {
      const ctx = await context()
      const fid = ctx.files.Z_01
      assert(fid, '先跑 m20-image-auto（要它传的页）')
      const origin = new URL(page.url()).origin
      await page.goto(`${origin}/files?folder=${ctx.auto.id}`, { waitUntil: IDLE })
      await page.waitForSelector(`[data-file-id="${fid}"]`, { timeout: 20000 })
      await page.click(`[data-file-id="${fid}"]`)
      await click(page, '[data-testid=toggle-inspector]')
      await page.waitForFunction(() => document.querySelectorAll('[data-testid=file-logs] li').length >= 2, { timeout: 10000 })
      await sleep(300)
      const logs = await page.$$eval('[data-testid=file-logs] li', (els) => els.map((x) => x.textContent.replace(/\s+/g, ' ').trim()))
      assert(logs[0].startsWith(`自动处理（${PRESET}）`) && logs.some((x) => x.startsWith('上传')), `日志：${JSON.stringify(logs)}`)
      await page.screenshot({ path: `${OUT}/m20-img-auto-log.png` })
      console.log(`  ✓ 文件日志「${logs[0]}」`)
    },
    { path: '/files' },
  ),

  shellAs(
    'm20-image-auto-audit',
    'admin',
    async (page) => {
      const ctx = await context()
      const sel = `[data-testid=audit-row][data-target-type=folder][data-action=image_flow][data-target-id="${ctx.auto.id}"]`
      await page.waitForSelector(sel, { timeout: 20000 })
      const rowText = await page.$eval(sel, (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(rowText.includes('改自动处理') && rowText.includes(`跟上级 → ${PRESET}`), `审计：${rowText}`)
      await page.click(sel)
      await page.waitForSelector('[data-testid=audit-detail]', { visible: true, timeout: 5000 })
      await sleep(200)
      const detail = await page.$eval('[data-testid=audit-detail]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
      assert(detail.includes('自动处理') && !detail.includes('flow_id'), `审计的详情：${detail}`)
      await page.screenshot({ path: `${OUT}/m20-img-auto-audit.png` })
      console.log(`  ✓ 审计日志「${rowText.slice(0, 80)}」`)
    },
    { path: '/system/audit' },
  ),

  shellAs('m20-image-auto-scanner', SCANNER, async (page) => {
    const ctx = await context()
    await openImage(page, ctx.auto.id, ctx.files.Z_01 ? 7 : 0)
    const tags = await treeTags(page)
    assert(tags[ctx.auto.id]?.own, `扫描员也看得到"自动"：${JSON.stringify(tags)}`)
    const box = await autoBox(page)
    assert(box && box.flow === PRESET, `扫描员也看得到左下角：${JSON.stringify(box)}`)
    await page.click(row(ctx.auto.id), { button: 'right' })
    await sleep(600)
    assert(!(await page.$('[data-testid=folder-menu]')) && !(await page.$('[data-testid=menu-auto]')), '扫描员右键没有菜单')
    await page.keyboard.press('Escape')
    console.log(`  ✓ 扫描员（没有"管理处理流程"）：树上有"自动"、左下角「${box.text}」，右键没有"自动处理"`)
  }),
]

// 临时文件夹、流程在这次跑的最后一张（含 --only 选的）之后删掉：前面失败了也删。
const lastShot = shots.filter((s) => !ONLY || ONLY.has(s.name)).at(-1)
if (lastShot) lastShot.after = dropTemp

export default {
  out: OUT,
  accounts: { [SCANNER]: demoPassword },
  waitUntil: IDLE,
  shots,
}
