// M2-6 审核工作台 /review 的截图和断言（demo_reviewer 操作，浏览器真实数据 + 壳模式：Wails 桥的模拟）。
//
//   INIT_ADMIN_PASSWORD=admin123456 [SHOTS_TMP=<临时目录>] \
//     npm run screenshots -- --spec scripts/shots/m2-review.mjs --base <devshell 的地址> [--only …]
//
// 前端地址是 devshell（client/cmd/devshell：/api 转给 server，壳模式的取图和切块用客户端的 Go 代码）；浏览器的几张也可以
// 用 vite preview。要先有：
// - DEMO-A 下的演示文件夹「M2-6 审核演示」（30 页，seed:files 建的，都加 --base 和 --user）：
//     npm run seed:files -- --project DEMO-A --folder "M2-6 审核演示/盒 01" --count 12 --low-dpi 2 --remark "M2-6 审核工作台演示：库房 A 架 3 层"
//     npm run seed:files -- --project DEMO-A --folder "M2-6 审核演示/盒 02" --count 10
//     npm run seed:files -- --project DEMO-A --folder "M2-6 审核演示/盒 03" --count 8 --no-cover 1
//   第一次运行时脚本（ensureDemo）在里面做好演示用的审核状态，之后复用、不再改：全部分给 demo_reviewer；盒 02 另传
//   两页"重扫样本"（v1 150 DPI，被 demo_reviewer 驳回后由 demo_scanner 重扫成 v2 300 DPI，第 2 轮待审）；盒 01 前两页
//   通过；盒 03 第 3 页驳回（等重扫）；盒 03 第 5 页通过后被负责人撤回、改派给 demo_reviewer2（demo_reviewer 那里是
//   "历史"）。截图只读这个文件夹（地址栏 ?folder=）。
// - 会改状态的断言各自在项目根下建「截图验证 M2-6 … <时间>」临时文件夹、用接口上传几页、分给 demo_reviewer，做完在
//   after 里删掉（软删除；前面失败了也删）。所以可以反复跑，不动 M1、M2-5 的演示数据。
// - demo_manager、demo_reviewer、demo_reviewer2、demo_scanner 能进 DEMO-A（密码 demo123456，可用 DEMO_PASSWORD 覆盖）。
//
// 截图（docs/screenshots/m2/）；M17-4 起审核台是"大图 + 驳回 / 通过 + 一排缩略图"（requirements 5.8"审核台"）：
// - 浏览器：m2-review-list（大图、图下方驳回 / 通过、最下面一排缩略图；中途另存 m2-review-scope-menu：文件夹下拉）、
//   m2-review-round2（图上方的小条"上次驳回 模糊 · 对比"，详情栏开着）、m2-review-compare（按 C 对比，左边上一轮）、
//   m2-review-reject-panel（"驳回"上方弹出的原因列表：键盘勾了原因、写了说明）、m2-review-keyboard-done（只用键盘审完
//   20 页之后）、m2-review-hold-a（按住 A 之后）、m2-review-reassigned（被改派走的页消失之后）、m2-review-not-assignee
//   （提交时 403 not_assignee 的提示；之后批量通过遇到 409 conflict）、m2-review-big-event（505 个文件的事件之后）、
//   m2-review-batch-done（批量视图里通过、撤回其中一个之后；中途另存 m2-review-batch：批量视图，m2-review-batch-confirm：
//   确认框）、m2-review-other-projects-switched（文件夹下拉底下"其他项目还有 n 个待审"，点它切到 DEMO-B 之后；中途另存
//   m2-review-other-projects）、m2-review-stale-guards（验收第 1 轮第 1、2、4 条之后；中途另存 m2-review-showing-old：
//   同位切换正在看上一轮时不能审）。浏览器里只显示封面（M10-2 起不看原图），照样能审，小条上标"只看了封面"。
// - 壳（壳模式的地址 + Wails 桥的模拟，scripts/lib/wails-mock.mjs；分块由 devshell 用客户端的 Go 代码现场切，api_stream
//   的实时事件照常）：shell-review（客户端分块显示，给下一张提前切块）、shell-review-compare（第 2 轮按 C 对比，两侧都是分块）、
//   shell-review-cover-confirm（原图的块取不到、只看了封面：审之前先确认）、shell-review-edit（E 原地修图，完成后还是这一页、
//   看的是新版本、直接按 A）。
//
// 断言（失败时这一张算失败，脚本退出码 1）：
// - m2-review-list：没有左栏、状态筛选（三栏的残留）；文件夹下拉列出的文件夹和待审数与接口的 folders 一致（演示的 3 个都在）、
//   点一个文件夹范围缩到它（地址栏 ?folder=）；进度"已审 x / y"和接口的 counts 一致；审过的页留在缩略图里（变淡）；
//   "历史"页只显示状态、没有撤回按钮；已通过的显示"已通过"和"撤回通过"、已驳回的显示原因；浏览器里小条上有"只看了封面"。
// - m2-review-round2 / m2-review-compare：第 2 轮的页小条上"上次驳回 模糊"；详情栏（M22-6）：文件名、规格小标签、"版本和审核"时间线
//   （v2 当前待审、v1 驳回 · 模糊和说明，"第 2 轮"，时间不写年份）；按 C 进入对比：左边"v1 · 原始上传"和红色"驳回 · 模糊"（说明不在图上），
//   右边"v2 · 重扫 · 当前"；左侧的快照就是 files/{fid}/reviews 里最近一条 rejected 行的 snapshot_id；在详情栏 v1 的"和当前对比"也进入
//   对比（详情栏自动收起，ⓘ 打开后 v1 写"正在和当前对比"，退出对比后恢复开着）。
// - m2-review-reject-panel：R（或点"驳回"）打开原因列表，1–9 勾选，Tab 进说明框，Esc 取消后什么都没提交（接口核对仍是待审）。
// - m2-review-keyboard-done：20 页只用键盘：18 页按 A，第 5、13 页按 R → 数字勾原因 → Tab → 写说明 → Enter；每次通过、
//   驳回后自动跳到下一张待审。接口核对 20 个文件的 file_reviews（结果、原因、说明、所审快照）和最新一条日志
//   （approve / reject 的 detail：reviewer、reasons、comment、version_no、review_round）。
// - m2-review-hold-a：按住 A 不放（之后的 keydown 都是自动重复），只通过一张，跳到下一张。
// - m2-review-reassigned：负责人在页面之外把两页（含正在看的那页）改派给 demo_reviewer2，3 秒内从缩略图里消失，
//   当前文件换成下一张。
// - m2-review-not-assignee：拦掉页面的实时连接，负责人在页面之外改派正在看的那页，页面上按 A：提示"已经不是分给你的了"，
//   缩略图刷新（那一页消失）。接着（实时连接还断着）剩下两页里的一页在页面之外驳回、重扫出 v2：批量视图里选这两页通过 →
//   409 conflict，提示"有 1 页刚有了新版本"，整批没有通过。
// - m2-review-stale-guards（验收第 1 轮）：
//   第 1 条：当前这一页滚出缩略图的可见范围后，扫描员重扫出 v2：查看器 5 秒内换成 v2，按 A 审的是 v2（不再 409）；
//   第 2 条：最后一张待审驳回后（停在它上面）被重扫回来：按 R 面板里没有上一轮的原因和说明，直接按 Enter 被拦下；
//   第 4 条：第 2 轮文件按 C 对比后，并排时第一次按 V 直接显示左边（上一轮）：不能审、小条提示"切回当前版本再审"，按 A 不通过；
//   再按 V 切回当前版本，按 A 通过的是 v2。
// - m2-review-big-event：505 页按文件夹分给 demo_reviewer、再按子树改派走：页面之外订阅 SSE 核对两次事件都只带
//   folder_ids（Q10）；分来的靠核对计数发现、整体重拉后出现，改派走的按文件夹整体重拉后消失（都在 5 秒内）。
// - m2-review-batch-done：批量视图只列待审（已通过的那页不在里面）；点选、Shift 连选 5 个，其中 1 个在页面之外被审掉 →
//   从视图里消失、选中变成 4 个；确认框写"批量通过 4 个文件" → 确认后接口核对 4 个通过、日志带 batch:true；"全选"选上
//   剩下的；回到看图，撤回其中一个的通过（Q8），回到待审。
// - m2-review-other-projects-switched：DEMO-B 有 2 页分给 demo_reviewer 时，文件夹下拉底下"其他项目还有 n 个待审"和接口的
//   other_projects_open 一致；点 DEMO-B 切过去（范围清掉），待办换成 DEMO-B 的（Q12）。
// - shell-review：界面用客户端分块（data-mode=tiles），当前这张画出来后对下一张（A 会跳到的那张）调了 prepare_tiles。
// - shell-review-compare：壳里按 C，两侧都用分块显示，左边 v1。
// - shell-review-cover-confirm：壳里这一页的块都取不到（503）、只显示了封面：小条"只看了封面 · 原图没加载出来"，按 A 先出确认框，
//   取消不通过；再按 A、确认后通过。
// - shell-review-edit：壳里按 E 原地进入编辑器（开着时 A 不起作用）→ 右转 → 完成：还是这一页、查看器换成 v2，直接按 A 通过的是 v2。

import path from 'node:path'

import {
  apiClient,
  apiOrigin,
  assert,
  installShellMock,
  login as loginPage,
  pageOrigin,
  sleep,
} from '../lib/viewer-shots.mjs'
import { act, click, login as shellLogin, shellInit, waitCanvas } from '../lib/imageops-shots.mjs'
import { makeScanPage } from '../lib/scan-pages.mjs'

const admin = process.env.INIT_ADMIN_USERNAME ?? 'admin'
const adminPassword = process.env.INIT_ADMIN_PASSWORD ?? 'change-me-now'
const demoPassword = process.env.DEMO_PASSWORD ?? 'demo123456'
const PROJECT = 'DEMO-A'
const DEMO_FOLDER = 'M2-6 审核演示'
const BOXES = ['盒 01', '盒 02', '盒 03']
const MANAGER = 'demo_manager'
const REV1 = 'demo_reviewer'
const REV2 = 'demo_reviewer2'
const SCANNER = 'demo_scanner'
const IDLE = 'networkidle2'
const OUT = '../docs/screenshots/m2'
/** 中途另存的截图（批量通过的确认框）：和截图同一个目录（命令行的 --out，默认 docs/screenshots/m2）。 */
const outArg = process.argv.indexOf('--out')
const OUT_DIR = path.resolve(outArg > 0 ? process.argv[outArg + 1] : OUT)

/** 盒 02 里的两页"重扫样本"：v1 150 DPI 被驳回，重扫成 v2 300 DPI。 */
const ROUND2 = [
  { name: '重扫样本 01.png', reasons: ['blur'], comment: '150 dpi，字迹发虚，请按 300 dpi 重扫' },
  { name: '重扫样本 02.png', reasons: ['skew', 'other'], comment: '右下角折角，整页向右倾斜约 3°' },
]

// ---------- 接口 ----------

async function as(origin, username, password = demoPassword) {
  const { call } = apiClient(origin)
  await call('POST', '/api/auth/login', { username, password })
  return call
}

let ctxPromise = null

/** 登录 admin、demo_manager、demo_reviewer、demo_scanner，找到 DEMO-A、演示文件夹和用户 id（只做一次）。 */
function context(page) {
  ctxPromise ??= (async () => {
    const origin = apiOrigin(page)
    const adminApi = await as(origin, admin, adminPassword)
    const projects = await adminApi('GET', '/api/projects')
    const project = projects.find((p) => p.project_code === PROJECT)
    assert(project, `找不到项目 ${PROJECT}，先跑 npm run seed`)
    const users = {}
    for (const name of [MANAGER, REV1, REV2, SCANNER]) {
      const res = await adminApi('GET', `/api/system/users?keyword=${encodeURIComponent(name)}&page_size=100`)
      const u = res.items.find((x) => x.username === name)
      assert(u, `找不到用户 ${name}`)
      assert(u.status === 'active', `${name} 是停用的`)
      users[name] = u
    }
    const ctx = {
      origin,
      project,
      admin: adminApi,
      mgr: await as(origin, MANAGER),
      rev1: await as(origin, REV1),
      scanner: await as(origin, SCANNER),
      id: (name) => users[name].id,
      displayName: (name) => users[name].display_name,
    }
    ctx.demo = await ensureDemo(ctx)
    return ctx
  })()
  return ctxPromise
}

async function childFolder(call, parentId, name) {
  const ch = await call('GET', `/api/folders/${parentId}/children`)
  return ch.folders.find((f) => f.folder_name === name) ?? null
}

function pageForm(name, p) {
  const form = new FormData()
  form.append('file_name', name)
  form.append('cover', new Blob([p.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([p.png], { type: 'image/png' }), 'page.png')
  return form
}

async function lastRow(ctx, fileId) {
  const r = await ctx.mgr('GET', `/api/files/${fileId}/reviews`)
  return { file: r, last: r.reviews[r.reviews.length - 1] ?? null }
}

/** 演示文件夹的审核状态（见文件开头）；已经做过的步骤跳过。返回 {id, boxes: {名字: id}, files: {盒/文件名: file}}。 */
async function ensureDemo(ctx) {
  const root = ctx.project.root_folder_id
  const demo = await childFolder(ctx.admin, root, DEMO_FOLDER)
  assert(demo, `找不到 ${PROJECT}/${DEMO_FOLDER}，先按脚本开头的 seed:files 命令建好`)
  const boxes = {}
  for (const b of BOXES) {
    const f = await childFolder(ctx.admin, demo.id, b)
    assert(f, `找不到 ${DEMO_FOLDER}/${b}，先按脚本开头的 seed:files 命令建好`)
    boxes[b] = f.id
  }
  // 盒 02 的重扫样本（v1 150 DPI）。
  let box2 = await ctx.admin('GET', `/api/folders/${boxes['盒 02']}/children`)
  for (const s of ROUND2) {
    if (!box2.files.some((f) => f.file_name === s.name)) {
      const p = makeScanPage({ seed: `M2-6 ${s.name}`, pageNo: 3, dpi: 150, color: true })
      await ctx.admin('POST', `/api/folders/${boxes['盒 02']}/files`, pageForm(s.name, p))
      console.log(`  上传了 ${s.name} v1（150 DPI）`)
    }
  }
  const files = {}
  for (const b of BOXES) {
    const ch = await ctx.admin('GET', `/api/folders/${boxes[b]}/children`)
    for (const f of ch.files) files[`${b}/${f.file_name}`] = f
  }
  // 待分配的全部分给 demo_reviewer。
  const unassigned = Object.values(files).filter((f) => f.review_status === 'unassigned').map((f) => f.file_id)
  if (unassigned.length) {
    await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.id(REV1), file_ids: unassigned })
    console.log(`  分给 ${REV1} ${unassigned.length} 页`)
  }
  // 重扫样本：驳回 → 重扫（v2 300 DPI，第 2 轮，自动分回 demo_reviewer）。
  for (const s of ROUND2) {
    const f = files[`盒 02/${s.name}`]
    let { file } = await lastRow(ctx, f.file_id)
    if (file.version_no === 1 && file.review_status === 'pending') {
      await ctx.rev1('POST', `/api/files/${f.file_id}/review`, { result: 'rejected', reject_reasons: s.reasons, comment: s.comment })
      file = (await lastRow(ctx, f.file_id)).file
      console.log(`  ${s.name} 已驳回`)
    }
    if (file.version_no === 1 && file.review_status === 'rejected') {
      const p = makeScanPage({ seed: `M2-6 ${s.name}`, pageNo: 3, dpi: 300, color: true })
      let rescanner = ctx.scanner
      try {
        await rescanner('POST', `/api/files/${f.file_id}/rescan`, pageForm(s.name, p))
      } catch (e) {
        console.log(`  ${SCANNER} 重扫失败（${e.message}），改用 admin`)
        rescanner = ctx.admin
        await rescanner('POST', `/api/files/${f.file_id}/rescan`, pageForm(s.name, p))
      }
      console.log(`  ${s.name} 重扫了 v2（300 DPI）`)
    }
  }
  // 盒 01 前两页通过。
  for (const n of ['IMG_0001.png', 'IMG_0002.png']) {
    const f = files[`盒 01/${n}`]
    const { file } = await lastRow(ctx, f.file_id)
    if (file.review_status === 'pending') await ctx.rev1('POST', `/api/files/${f.file_id}/review`, { result: 'approved' })
  }
  // 盒 03 第 3 页驳回（等重扫）。
  {
    const f = files['盒 03/IMG_0003.png']
    const { file } = await lastRow(ctx, f.file_id)
    if (file.review_status === 'pending' && file.version_no === 1) {
      await ctx.rev1('POST', `/api/files/${f.file_id}/review`, {
        result: 'rejected',
        reject_reasons: ['stain'],
        comment: '左上角有一块水渍，挡住了标题',
      })
    }
  }
  // 盒 03 第 5 页：通过 → 负责人撤回 → 改派给 demo_reviewer2（demo_reviewer 那里成了"历史"）。
  {
    const f = files['盒 03/IMG_0005.png']
    let { file, last } = await lastRow(ctx, f.file_id)
    if (file.review_status === 'pending' && last?.reviewer_id === ctx.id(REV1) && !file.reviews.some((r) => r.result === 'approved')) {
      await ctx.rev1('POST', `/api/files/${f.file_id}/review`, { result: 'approved' })
      ;({ file, last } = await lastRow(ctx, f.file_id))
    }
    if (file.review_status === 'approved' && last?.reviewer_id === ctx.id(REV1)) {
      await ctx.mgr('POST', `/api/files/${f.file_id}/reopen`)
      ;({ file, last } = await lastRow(ctx, f.file_id))
    }
    if (file.review_status === 'pending' && last?.status === 'open' && last.reviewer_id === ctx.id(REV1) && file.reviews.some((r) => r.result === 'approved')) {
      await ctx.mgr('POST', `/api/review-assignments/${last.assignment_id}/reassign`, { reviewer_id: ctx.id(REV2) })
      console.log('  盒 03/IMG_0005.png：通过 → 撤回 → 改派给 demo_reviewer2（历史行）')
    }
  }
  return { id: demo.id, boxes, files }
}

function stamp() {
  return new Date().toISOString().replace(/[-:T]/g, '').slice(0, 14)
}

/**
 * 在项目根下建临时文件夹，上传 count 页、分给 demo_reviewer（assign 为 false 时不分）。
 * 返回 {id, name, files: [{file_id, file_name}]}（按 sort_no）。
 */
async function makeTemp(ctx, label, count, { assign = true } = {}) {
  const name = `截图验证 M2-6 ${label} ${stamp()}`
  const top = await ctx.admin('POST', '/api/folders', {
    parent_id: ctx.project.root_folder_id,
    folder_name: name,
    remark: 'M2-6 截图脚本临时建的，做完会删掉',
  })
  const seed = `M2-6 ${label} ${stamp()} ${Math.random()}`
  const files = []
  for (let i = 1; i <= count; i++) {
    const fileName = `P_${String(i).padStart(2, '0')}.png`
    const r = await ctx.admin('POST', `/api/folders/${top.id}/files`, pageForm(fileName, makeScanPage({ seed: `${seed}#${i}`, pageNo: i })))
    files.push({ file_id: r.file_id, file_name: r.file_name })
  }
  if (assign) await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.id(REV1), folder_id: top.id })
  return { id: top.id, name, files }
}

/** 登录拿会话 Cookie（订阅事件用）。 */
async function sessionCookie(origin, username, password) {
  const res = await fetch(`${origin}/api/auth/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
    body: JSON.stringify({ username, password }),
  })
  assert(res.ok, `${username} 登录失败：${res.status}`)
  return (res.headers.get('set-cookie') ?? '').split(';')[0]
}

/** 在页面之外订阅项目的实时事件（经前端地址的代理），收集事件，用来核对内容（同 m2-assign.mjs）。 */
function listenEvents(origin, cookie, projectId) {
  const events = []
  const ctrl = new AbortController()
  let resolveOpen
  const opened = new Promise((r) => (resolveOpen = r))
  const done = (async () => {
    const res = await fetch(`${origin}/api/projects/${projectId}/stream`, {
      headers: { Accept: 'text/event-stream', Cookie: cookie },
      signal: ctrl.signal,
    })
    if (!res.ok) throw new Error(`订阅事件失败：${res.status}`)
    resolveOpen()
    const decoder = new TextDecoder()
    let buf = ''
    for await (const chunk of res.body) {
      buf += decoder.decode(chunk, { stream: true })
      let i
      while ((i = buf.indexOf('\n\n')) >= 0) {
        const block = buf.slice(0, i)
        buf = buf.slice(i + 2)
        const data = block
          .split('\n')
          .filter((l) => l.startsWith('data:'))
          .map((l) => l.slice(5).trim())
          .join('\n')
        if (data) events.push(JSON.parse(data))
      }
    }
  })().catch((e) => {
    if (e.name !== 'AbortError') throw e
  })
  return {
    events,
    opened,
    stop: async () => {
      ctrl.abort()
      await done.catch(() => {})
    },
  }
}

async function dropTemp(temp) {
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise
  await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  console.log(`  已删除临时文件夹「${temp.name}」`)
}

// ---------- 页面 ----------

/** 打开审核台（范围是 folderId），等列表取好、实时连接建立、当前这张的原图画完。 */
async function openReview(page, folderId, { stream = true } = {}) {
  const ctx = await context(page)
  await page.goto(`${ctx.origin}/review?folder=${folderId}`, { waitUntil: IDLE })
  await page.waitForSelector(`[data-testid=review-page][data-list=ready]${stream ? '[data-stream=open]' : ''}`, { timeout: 15000 })
  await waitReady(page)
}

/** 工具栏上的进度"已审 x / y"带的计数（当前范围里分给我的：all、open、approved、rejected、lowDpi）。 */
async function counts(page) {
  return page.$eval('[data-testid=review-progress]', (e) => ({
    all: Number(e.dataset.all),
    open: Number(e.dataset.open),
    approved: Number(e.dataset.approved),
    rejected: Number(e.dataset.rejected),
    lowDpi: Number(e.dataset.lowDpi),
  }))
}

/** 打开详情栏（默认收起）。 */
async function openInfo(page) {
  if (!(await page.$('[data-testid=review-right]'))) await page.click('[data-testid=review-info-toggle]')
  await page.waitForSelector('[data-testid=review-right] [data-testid=review-detail]', { timeout: 3000 })
  await sleep(300)
}

async function closeInfo(page) {
  if (await page.$('[data-testid=review-right]')) await page.click('[data-testid=review-info-toggle]')
  await page.waitForSelector('[data-testid=review-right]', { hidden: true, timeout: 3000 })
  await sleep(300)
}

/** 打开文件夹下拉。 */
async function openScopeMenu(page) {
  await page.click('[data-testid=review-scope]')
  await page.waitForSelector('[data-testid=review-scope-all]', { visible: true, timeout: 3000 })
  await sleep(300)
}

/** 进批量视图。 */
async function openBatch(page) {
  await page.click('[data-testid=review-batch-open]')
  await page.waitForSelector('[data-testid=review-page][data-mode=batch] [data-testid=review-batch]', { timeout: 3000 })
  await sleep(200)
}

async function clickCell(page, fileId, mods = []) {
  const sel = `[data-testid=batch-cell][data-file-id="${fileId}"]`
  await page.waitForSelector(sel, { timeout: 3000 })
  for (const m of mods) await page.keyboard.down(m)
  await page.click(sel)
  for (const m of [...mods].reverse()) await page.keyboard.up(m)
}

/**
 * 等当前文件（或指定的文件）的原图状态落定（states 之一）。默认：壳里画完（ready），浏览器里只显示封面（unsupported，
 * M10-2 起浏览器里不看原图，照样能审）。
 */
async function waitReady(page, fileId, states = ['ready', 'unsupported'], timeout = 20000) {
  try {
    await page.waitForFunction(
      (fid, st) => {
        const el = document.querySelector('[data-testid=review-page]')
        if (!el || !el.dataset.current) return false
        if (fid && el.dataset.current !== fid) return false
        if (!st.includes(el.dataset.phase)) return false
        // 浏览器里（M10-2 起只显示封面）phase 马上就是 unsupported，封面可能还在加载：这时还不能审（seen 是 none），
        // 要等封面有了结果（M12-3 跑回归时发现的竞争）。
        if (el.dataset.phase !== 'unsupported') return true
        const v = document.querySelector('[data-testid=image-viewer]')
        return !v || !['loading'].includes(v.dataset.cover)
      },
      { timeout, polling: 50 },
      fileId ?? null,
      states,
    )
  } catch (e) {
    const state = await page.evaluate(() => ({
      page: { ...document.querySelector('[data-testid=review-page]')?.dataset },
      viewers: [...document.querySelectorAll('[data-testid=image-viewer]')].map((v) => ({
        ...v.dataset,
        problem: v.querySelector('[data-testid=viewer-problem]')?.textContent?.replace(/\s+/g, ' ').trim(),
      })),
    }))
    throw new Error(`等 ${fileId ?? '当前文件'} 的原图（${states}）超时：${JSON.stringify(state)}（${e.message}）`)
  }
  return page.$eval('[data-testid=review-page]', (el) => el.dataset.current)
}

async function current(page) {
  return page.$eval('[data-testid=review-page]', (el) => el.dataset.current)
}

/** 那一排缩略图是虚拟滚动的：从头往右滚，直到这一页渲染出来，再把它滚进视野。 */
async function revealRow(page, fileId) {
  const sel = `[data-testid=review-row][data-file-id="${fileId}"]`
  const found = await page.evaluate(async (s) => {
    const list = document.querySelector('[data-testid=review-list]')
    if (!list) return false
    const frame = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
    if (!document.querySelector(s)) {
      list.scrollLeft = 0
      await frame()
    }
    for (let i = 0; i < 400 && !document.querySelector(s); i++) {
      const before = list.scrollLeft
      list.scrollLeft += Math.max(100, list.clientWidth * 0.7)
      await frame()
      if (list.scrollLeft === before) break
    }
    const el = document.querySelector(s)
    if (!el) return false
    el.scrollIntoView({ inline: 'nearest', block: 'nearest' })
    await frame()
    return true
  }, sel)
  assert(found, `缩略图里找不到文件 ${fileId}`)
  return sel
}

/** 点缩略图里的某一页（看它）。 */
async function clickRow(page, fileId) {
  const sel = await revealRow(page, fileId)
  await page.click(sel)
}

async function rowIds(page) {
  return page.$$eval('[data-testid=review-row]', (els) => els.map((e) => e.dataset.fileId))
}

async function waitToast(page, text, timeout = 8000) {
  await page.waitForFunction(
    (t) => [...document.querySelectorAll('[data-sonner-toast]')].some((el) => el.textContent?.includes(t)),
    { timeout },
    text,
  )
}

async function waitNoToast(page, timeout = 10000) {
  await page.waitForFunction(() => !document.querySelector('[data-sonner-toast]'), { timeout }).catch(() => {})
}

/** 把鼠标移开（悬停效果不进截图），焦点还给页面。 */
async function rest(page) {
  await page.mouse.move(5, 895)
  await page.evaluate(() => (document.activeElement instanceof HTMLElement ? document.activeElement.blur() : null))
}

// ---------- 截图 ----------

let tempKeyboard = null
let tempHold = null
let tempReassign = null
let tempNotAssignee = null
let tempBatch = null
let tempBig = null
let tempOther = null
let tempStale = null
let tempStale2 = null
let tempCover = null
let coverStats = null
let tempEdit = null
let editRev = null
let notAssigneeHandler = null

function demoFile(ctx, key) {
  const f = ctx.demo.files[key]
  assert(f, `演示文件夹里没有 ${key}`)
  return f
}

export default {
  out: OUT,
  accounts: { [REV1]: demoPassword },
  waitUntil: IDLE,
  shots: [
    {
      name: 'm2-review-list',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        await openReview(page, ctx.demo.id)
        const api = await ctx.rev1('GET', `/api/me/reviews?project_id=${ctx.project.id}&folder_id=${ctx.demo.id}&limit=500`)
        // 没有三栏的残留：左栏、状态筛选、DPI 不足筛选、底下的状态栏都不在了；详情栏默认收起。
        for (const id of ['review-left', 'review-tab', 'review-tab-low-dpi', 'viewer-statusbar', 'review-right']) {
          assert(!(await page.$(`[data-testid=${id}]`)), `不该还有 ${id}`)
        }
        // 打开时看的是第一张待审；审过的页留在缩略图里（按原来的顺序）。
        const firstOpen = api.items.find((i) => i.status === 'open')
        assert((await current(page)) === firstOpen.file_id, '打开时应该看第一张待审')
        const done0 = api.items.find((i) => i.status === 'done')
        await revealRow(page, done0.file_id)
        // 进度和接口的计数一致。
        const c = await counts(page)
        for (const k of ['all', 'open', 'approved', 'rejected']) assert(c[k] === api.counts[k], `进度里的「${k}」是 ${c[k]}，接口是 ${api.counts[k]}`)
        assert(c.lowDpi === api.counts.low_dpi, `DPI 不足是 ${c.lowDpi}，接口是 ${api.counts.low_dpi}`)
        const progress = await page.$eval('[data-testid=review-progress]', (e) => e.textContent.replace(/\s+/g, ' ').trim())
        assert(progress === `已审 ${api.counts.all - api.counts.open} / ${api.counts.all}`, `进度写的是「${progress}」`)
        // 文件夹下拉：有我的页的文件夹和待审数（范围缩着时列的是整个项目的），演示的 3 个都在。
        const whole = await ctx.rev1('GET', `/api/me/reviews?project_id=${ctx.project.id}&limit=1`)
        await openScopeMenu(page)
        await page.waitForFunction((n) => document.querySelectorAll('[data-testid=review-scope-folder]').length === n, { timeout: 5000 }, whole.folders.length)
        const menu = await page.$$eval('[data-testid=review-scope-folder]', (els) => els.map((e) => ({ id: e.dataset.folderId, open: Number(e.dataset.open) })))
        assert(
          JSON.stringify(menu) === JSON.stringify(whole.folders.map((f) => ({ id: f.folder_id, open: f.counts.open }))),
          `文件夹下拉 ${JSON.stringify(menu)} 和接口的 folders 不一致`,
        )
        const boxIds = BOXES.map((b) => ctx.demo.boxes[b])
        assert(boxIds.every((id) => menu.some((m) => m.id === id)), '演示的 3 个文件夹应该都在下拉里')
        assert(JSON.stringify(api.folders.map((f) => f.folder_id)) === JSON.stringify(boxIds), `接口在这个范围里的 folders 应该就是 3 个盒：${JSON.stringify(api.folders)}`)
        await page.mouse.move(5, 895)
        await page.screenshot({ path: path.join(OUT_DIR, 'm2-review-scope-menu.png') })
        // 点"盒 02"：范围缩到它（地址栏 ?folder=），进度换成它的；再回到演示文件夹。
        await page.click(`[data-testid=review-scope-folder][data-folder-id="${boxIds[1]}"]`)
        await page.waitForFunction((id) => new URLSearchParams(location.search).get('folder') === id, { timeout: 3000 }, boxIds[1])
        const box2 = api.folders.find((f) => f.folder_id === boxIds[1])
        await page.waitForSelector(`[data-testid=review-progress][data-all="${box2.counts.all}"][data-open="${box2.counts.open}"]`, { timeout: 8000 })
        const scopeName = await page.$eval('[data-testid=review-scope]', (e) => e.textContent.trim())
        assert(scopeName === '盒 02', `范围的名字是「${scopeName}」`)
        await openReview(page, ctx.demo.id)
        // 历史页（盒 03/IMG_0005.png）：只显示状态，没有撤回按钮。
        const hist = demoFile(ctx, '盒 03/IMG_0005.png')
        await revealRow(page, hist.file_id)
        await page.waitForSelector(`[data-testid=review-row][data-file-id="${hist.file_id}"][data-history=true]`, { timeout: 3000 })
        await clickRow(page, hist.file_id)
        await page.waitForSelector(`[data-testid=review-actions][data-file-id="${hist.file_id}"] [data-testid=review-state-note]`, { timeout: 3000 })
        assert(!(await page.$('[data-testid=review-reopen]')), '历史页不该有"撤回通过"')
        assert(!(await page.$('[data-testid=review-approve]')) && !(await page.$('[data-testid=review-reject]')), '历史页不该有通过、驳回')
        // 已通过的（盒 01 第 1 页）：按钮的位置显示"已通过"和"撤回通过"。
        const ok = demoFile(ctx, '盒 01/IMG_0001.png')
        await clickRow(page, ok.file_id)
        await page.waitForSelector(`[data-testid=review-actions][data-file-id="${ok.file_id}"] [data-testid=review-reopen]`, { timeout: 3000 })
        const okNote = await page.$eval('[data-testid=review-state-note]', (e) => e.textContent.trim())
        assert(okNote.startsWith('已通过'), `已通过的页写的是「${okNote}」`)
        // 已驳回的（盒 03 第 3 页）：显示原因，没有撤回。
        const rej = demoFile(ctx, '盒 03/IMG_0003.png')
        await clickRow(page, rej.file_id)
        await page.waitForFunction(
          (fid) => {
            const el = document.querySelector(`[data-testid=review-actions][data-file-id="${fid}"] [data-testid=review-state-note]`)
            return !!el && el.textContent.includes('已驳回') && el.textContent.includes('污渍')
          },
          { timeout: 5000 },
          rej.file_id,
        )
        assert(!(await page.$('[data-testid=review-reopen]')), '已驳回的页不该有"撤回通过"')
        // 截图时看一页待审的（盒 01 第 3 页）。浏览器里只显示封面：小条上标出来，照样能审。
        const f = demoFile(ctx, '盒 01/IMG_0003.png')
        await clickRow(page, f.file_id)
        await waitReady(page, f.file_id)
        await page.waitForSelector('[data-testid=review-hint] [data-testid=review-cover-only][data-seen=cover]', { timeout: 5000 })
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        // 图占满：比下面的按钮和缩略图加起来高得多。
        const box = await page.$eval('[data-testid=image-viewer]', (e) => e.getBoundingClientRect().toJSON())
        const center = await page.$eval('[data-testid=review-center]', (e) => e.getBoundingClientRect().toJSON())
        assert(box.width === center.width && box.height > center.height - 140, `图应该占满中间：${JSON.stringify({ box, center })}`)
        await rest(page)
        console.log(`  ✓ 没有三栏的残留；文件夹下拉 ${menu.length} 个文件夹和接口一致、点一个范围缩到它；进度「${progress}」和接口一致；历史、已通过、已驳回的页显示状态`)
      },
      delay: 500,
    },
    {
      name: 'm2-review-round2',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        await openReview(page, ctx.demo.id)
        const f = demoFile(ctx, `盒 02/${ROUND2[0].name}`)
        await clickRow(page, f.file_id)
        await waitReady(page, f.file_id)
        await page.waitForSelector('[data-testid=review-hint] [data-testid=viewer-prev-reject]', { timeout: 5000 })
        const hint = await page.$eval('[data-testid=viewer-prev-reject]', (e) => e.textContent.replace(/\s+/g, ' ').trim())
        assert(hint === '上次驳回 模糊', `小条上写的是「${hint}」`)
        assert(await page.$('[data-testid=review-hint] [data-testid=review-compare]'), '小条上应该有"对比"')
        await openInfo(page)
        await page.waitForSelector('[data-testid=prev-reject][data-version="1"]', { timeout: 5000 })
        const text = await page.$eval('[data-testid=prev-reject]', (e) => e.textContent ?? '')
        assert(text.includes('驳回 · 模糊') && text.includes(ROUND2[0].comment), `上一轮的提示不对：${text}`)
        // M22-6：文件名在上、规格的小标签；"版本和审核"一条时间线（新的在上，标题右边"第 2 轮"）。
        const sections = await page.$$eval('[data-testid=review-right] h4', (els) => els.map((e) => e.firstChild.textContent.trim()))
        assert(JSON.stringify(sections) === JSON.stringify(['版本和审核']), `详情栏的小标题：${sections}`)
        const tl = await page.evaluate(() => ({
          name: document.querySelector('[data-testid=review-file-name]')?.textContent.trim(),
          chips: [...document.querySelectorAll('[data-testid=review-file-info] span')].map((e) => e.textContent.trim()),
          round: document.querySelector('[data-testid=review-round]')?.textContent.trim(),
          nodes: [...document.querySelectorAll('[data-testid=review-right] [data-testid=snapshot-item]')].map((e) => ({
            v: e.dataset.version,
            result: e.dataset.result ?? null,
            text: e.textContent.replace(/\s+/g, ' ').trim(),
          })),
        }))
        assert(tl.name === ROUND2[0].name && tl.chips.length === 4 && tl.round === '第 2 轮', `文件名、规格、轮次：${JSON.stringify(tl)}`)
        assert(tl.nodes.map((n) => n.v).join() === '2,1' && tl.nodes[0].result === 'pending' && tl.nodes[1].result === 'rejected', `时间线：${JSON.stringify(tl.nodes)}`)
        assert(tl.nodes[0].text.includes('当前') && tl.nodes[0].text.includes('待审') && tl.nodes[1].text.includes('和当前对比'), `时间线的字：${JSON.stringify(tl.nodes)}`)
        assert(tl.nodes.every((n) => /\d{2}-\d{2} \d{2}:\d{2}/.test(n.text) && !/\d{4}-\d{2}-\d{2}/.test(n.text)), `今年的时间不写年份：${JSON.stringify(tl.nodes)}`)
        assert(await page.$('[data-testid=review-right] [data-testid=catalog-info]'), '详情栏里应该有归类信息')
        assert(await page.$('[data-testid=review-right] [data-testid=detail-download]'), '详情栏里应该有下载原图')
        await rest(page)
        console.log(`  ✓ 第 2 轮：小条「${hint}」；详情栏：${text.replace(/\s+/g, ' ').trim()}`)
      },
      delay: 500,
    },
    {
      name: 'm2-review-compare',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        await openReview(page, ctx.demo.id)
        const f = demoFile(ctx, `盒 02/${ROUND2[0].name}`)
        await clickRow(page, f.file_id)
        await waitReady(page, f.file_id)
        await page.waitForSelector('[data-testid=viewer-prev-reject]', { timeout: 5000 })
        // 详情栏的版本里点 v1 的"和当前对比"：和当前版本对比，详情栏自动收起（M22-6），ⓘ 打开后 v1 框出来；Esc 退出后详情栏恢复开着。
        await openInfo(page)
        await page.click('[data-testid=snapshot-item][data-version="1"] [data-testid=snapshot-compare]')
        await page.waitForSelector('[data-testid=compare-viewer]', { timeout: 5000 })
        const viaInfo = await page.$$eval('[data-testid=compare-pane]', (els) => els.map((e) => e.querySelector('[data-testid=compare-label]')?.textContent?.replace(/\s+/g, ' ').trim()))
        assert(viaInfo[0].includes('v1') && viaInfo[1].includes('v2'), `在版本里点 v1 之后两侧是 ${viaInfo}`)
        await page.waitForSelector('[data-testid=review-right]', { hidden: true, timeout: 3000 })
        await openInfo(page)
        await page.waitForSelector('[data-testid=snapshot-item][data-version="1"][data-comparing=true]', { timeout: 3000 })
        const cmpText = await page.$eval('[data-testid=snapshot-item][data-version="1"]', (e) => e.textContent ?? '')
        assert(cmpText.includes('正在和当前对比'), `对比时 v1：${cmpText}`)
        await rest(page)
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=review-page][data-compare=off]', { timeout: 3000 })
        await page.waitForSelector('[data-testid=review-right] [data-testid=review-detail]', { timeout: 3000 })
        await closeInfo(page)
        await rest(page)
        await page.keyboard.press('c')
        await page.waitForSelector('[data-testid=compare-viewer]', { timeout: 5000 })
        await page.waitForSelector('[data-testid=review-hint] [data-testid=compare-mode-side][aria-checked=true]', { timeout: 3000 })
        await page.waitForFunction(
          () => [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')].every((v) => ['ready', 'unsupported'].includes(v.dataset.state)),
          { timeout: 20000 },
        )
        const reviews = await ctx.rev1('GET', `/api/files/${f.file_id}/reviews`)
        const rej = [...reviews.reviews].reverse().find((r) => r.result === 'rejected' && r.status !== 'cancelled')
        const sides = await page.$$eval('[data-testid=compare-pane]', (els) =>
          els.map((e) => ({
            side: e.dataset.side,
            sid: e.querySelector('[data-testid=image-viewer]')?.dataset.snapshotId,
            label: e.querySelector('[data-testid=compare-label]')?.textContent?.replace(/\s+/g, ' ').trim(),
          })),
        )
        const left = sides.find((s) => s.side === 'left')
        const right = sides.find((s) => s.side === 'right')
        assert(left.sid === rej.snapshot_id, `左侧的快照 ${left.sid} 不是上一轮驳回的 ${rej.snapshot_id}`)
        // M22-6：角标只有"v1 · 原始上传"和红色"驳回 · 模糊"，驳回说明不压在图上（放在悬停提示里）。
        assert(left.label.includes('v1 · 原始上传') && left.label.includes('驳回 · 模糊') && !left.label.includes(ROUND2[0].comment), `左侧角标不对：${left.label}`)
        assert(right.label === 'v2 · 重扫 · 当前', `右侧角标不对：${right.label}`)
        assert(!(await page.$('[data-testid=review-right]')), '没开详情栏时进对比，详情栏照旧收着')
        // 联动：放大两次，两侧的视口一致。
        await page.keyboard.press('=')
        await page.keyboard.press('=')
        await sleep(800)
        const vz = await page.$$eval('[data-testid=compare-pane] [data-testid=image-viewer]', (els) => els.map((e) => e.dataset.viewZoom))
        assert(vz[0] === vz[1], `两侧的缩放不一致：${vz}`)
        await page.keyboard.press('0')
        await sleep(600)
        await rest(page)
        console.log(`  ✓ C 进入对比：左 ${left.label}（${left.sid}）、右 ${right.label}；放大两侧联动`)
      },
      delay: 500,
    },
    {
      name: 'm2-review-reject-panel',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        await openReview(page, ctx.demo.id)
        const f = demoFile(ctx, '盒 01/IMG_0005.png')
        await clickRow(page, f.file_id)
        await waitReady(page, f.file_id)
        await rest(page)
        // 点"驳回"：原因列表在按钮上方弹出；再点一次收起。
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        await page.click('[data-testid=review-reject]')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open] [data-testid=reject-panel]', { timeout: 3000 })
        const above = await page.evaluate(() => {
          const p = document.querySelector('[data-testid=reject-panel]').getBoundingClientRect()
          const b = document.querySelector('[data-testid=review-reject]').getBoundingClientRect()
          return p.bottom <= b.top
        })
        assert(above, '原因列表应该在"驳回"按钮上方')
        await page.click('[data-testid=review-reject]')
        await page.waitForSelector('[data-testid=review-actions][data-panel=closed]', { timeout: 3000 })
        await rest(page)
        await page.keyboard.press('r')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
        await page.keyboard.press('2')
        await page.keyboard.press('8')
        // 选了"其他"不写说明：Enter 被拦下，提示要写说明。
        await page.keyboard.press('Enter')
        await page.waitForSelector('[data-testid=reject-error]', { timeout: 3000 })
        const err = await page.$eval('[data-testid=reject-error]', (e) => e.textContent ?? '')
        assert(err.includes('说明'), `选了其他不写说明的提示不对：${err}`)
        await page.keyboard.press('Tab')
        const focused = await page.evaluate(() => document.activeElement?.dataset?.testid)
        assert(focused === 'reject-comment', `Tab 之后焦点在 ${focused}`)
        await page.keyboard.type('页面向右倾斜约 3°，右下角折角挡住了页码')
        const checked = await page.$$eval('[data-testid=reject-reason][data-checked=true]', (els) => els.map((e) => e.dataset.code))
        assert(JSON.stringify(checked) === JSON.stringify(['skew', 'other']), `勾选的原因 ${checked}`)
        // Esc 取消：什么都不提交。
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=review-actions][data-panel=closed]', { timeout: 3000 })
        await sleep(300)
        const r = await ctx.mgr('GET', `/api/files/${f.file_id}/reviews`)
        assert(r.review_status === 'pending', `Esc 取消之后文件是 ${r.review_status}`)
        console.log('  ✓ R 打开面板、2/8 勾倾斜和其他、没写说明被拦下、Tab 进说明框、Esc 取消后没有提交')
        // 从说明框再 Tab 到"取消"按钮，按 Enter：是取消，不是确认驳回（审查第 1 轮）。
        await page.keyboard.press('r')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
        await page.keyboard.press('1')
        await page.keyboard.press('Tab')
        await page.keyboard.press('Tab')
        const onCancel = await page.evaluate(() => document.activeElement?.dataset?.testid)
        assert(onCancel === 'reject-cancel', `第二次 Tab 之后焦点在 ${onCancel}`)
        await page.keyboard.press('Enter')
        await page.waitForSelector('[data-testid=review-actions][data-panel=closed]', { timeout: 3000 })
        await sleep(300)
        const r2 = await ctx.mgr('GET', `/api/files/${f.file_id}/reviews`)
        assert(r2.review_status === 'pending', `在"取消"上按 Enter 之后文件是 ${r2.review_status}`)
        console.log('  ✓ Tab 到"取消"按钮上按 Enter 是取消，没有提交')
        // 截图：重新打开面板（Esc 已经丢掉了上次的勾选和说明）、勾好、写好说明（截完在 after 里 Esc，不提交）。
        await page.keyboard.press('r')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
        assert(!(await page.$('[data-testid=reject-reason][data-checked=true]')), 'Esc 之后再打开，不该还勾着原因')
        assert((await page.$eval('[data-testid=reject-comment]', (e) => e.value)) === '', 'Esc 之后再打开，说明应该是空的')
        await page.keyboard.press('2')
        await page.keyboard.press('8')
        await page.keyboard.press('Tab')
        await page.keyboard.type('页面向右倾斜约 3°，右下角折角挡住了页码')
        await page.mouse.move(5, 895)
      },
      async after(page) {
        // 关掉面板，不提交。
        await page.keyboard.press('Escape').catch(() => {})
      },
      delay: 300,
    },
    {
      name: 'm2-review-keyboard-done',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        tempKeyboard = await makeTemp(ctx, '键盘 20 页', 20)
        const files = tempKeyboard.files
        await openReview(page, tempKeyboard.id)
        await rest(page)
        const rejects = {
          4: { keys: ['1', '8'], reasons: ['blur', 'other'], comment: '第 5 页字迹发虚，装订线一侧有阴影' },
          12: { keys: ['2', '4'], reasons: ['skew', 'stain'], comment: '倾斜约 3°，右上角有污渍' },
        }
        const t0 = Date.now()
        for (let i = 0; i < files.length; i++) {
          const f = files[i]
          const cur = await waitReady(page, f.file_id)
          assert(cur === f.file_id, `第 ${i + 1} 页时当前文件是 ${cur}`)
          const rj = rejects[i]
          if (rj) {
            await page.keyboard.press('r')
            await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
            for (const k of rj.keys) await page.keyboard.press(k)
            await page.keyboard.press('Tab')
            await page.keyboard.type(rj.comment)
            await page.keyboard.press('Enter')
          } else {
            await page.keyboard.press('a')
          }
          // 每次审完自动跳到下一张待审（最后一张审完提示"都审完了"）。
          if (i < files.length - 1) {
            await page.waitForSelector(`[data-testid=review-page][data-current="${files[i + 1].file_id}"]`, { timeout: 5000 })
          } else {
            await waitToast(page, '都审完了')
          }
        }
        const ms = Date.now() - t0
        // 接口核对。
        let approved = 0
        let rejected = 0
        for (let i = 0; i < files.length; i++) {
          const f = files[i]
          const r = await ctx.mgr('GET', `/api/files/${f.file_id}/reviews`)
          const row = r.reviews[r.reviews.length - 1]
          const logs = (await ctx.mgr('GET', `/api/files/${f.file_id}/logs`)).logs
          const log = logs[0]
          const snaps = await ctx.mgr('GET', `/api/files/${f.file_id}/snapshots`)
          const sid = snaps.snapshots[snaps.snapshots.length - 1].snapshot_id
          assert(row.status === 'done' && row.reviewer_id === ctx.id(REV1), `${f.file_name} 的分配行是 ${row.status}`)
          assert(row.snapshot_id === sid, `${f.file_name} 审的快照不是当前版本`)
          const rj = rejects[i]
          if (rj) {
            rejected++
            assert(r.review_status === 'rejected' && row.result === 'rejected', `${f.file_name} 应该是驳回，实际 ${r.review_status}`)
            assert(JSON.stringify(row.reject_reasons) === JSON.stringify(rj.reasons), `${f.file_name} 的原因 ${row.reject_reasons}`)
            assert(row.comment === rj.comment, `${f.file_name} 的说明「${row.comment}」`)
            assert(log.action === 'reject', `${f.file_name} 最新日志是 ${log.action}`)
            assert(JSON.stringify(log.detail.reasons) === JSON.stringify(rj.reasons) && log.detail.comment === rj.comment, `${f.file_name} 的驳回日志 ${JSON.stringify(log.detail)}`)
          } else {
            approved++
            assert(r.review_status === 'approved' && row.result === 'approved', `${f.file_name} 应该是通过，实际 ${r.review_status}`)
            assert(log.action === 'approve', `${f.file_name} 最新日志是 ${log.action}`)
            assert(!log.detail.batch, `${f.file_name} 不该是批量通过`)
          }
          assert(log.detail.reviewer === ctx.displayName(REV1), `${f.file_name} 日志的审核人 ${log.detail.reviewer}`)
          assert(log.detail.version_no === 1 && log.detail.review_round === 1, `${f.file_name} 日志的版本、轮次 ${JSON.stringify(log.detail)}`)
          assert(log.detail.file_name === f.file_name, `${f.file_name} 日志的文件名 ${log.detail.file_name}`)
          assert(logs.filter((l) => l.action === 'approve' || l.action === 'reject').length === 1, `${f.file_name} 有多条审核日志`)
        }
        assert(approved === 18 && rejected === 2, `通过 ${approved}、驳回 ${rejected}`)
        const tabs = await counts(page)
        assert(tabs.open === 0 && tabs.approved === 18 && tabs.rejected === 2 && tabs.all === 20, `进度里的计数 ${JSON.stringify(tabs)}`)
        // 审过的都留在缩略图里（原来的顺序）。
        const strip = await rowIds(page)
        assert(JSON.stringify(strip) === JSON.stringify(files.map((x) => x.file_id)), `审完后缩略图里的页 ${strip.length} 个`)
        await waitNoToast(page)
        await rest(page)
        console.log(`  ✓ 只用键盘审完 20 页（${(ms / 1000).toFixed(1)} 秒）：通过 18、驳回 2（原因、说明、快照、日志都对）`)
      },
      async after() {
        await dropTemp(tempKeyboard)
      },
      delay: 300,
    },
    {
      name: 'm2-review-hold-a',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        tempHold = await makeTemp(ctx, '按住 A', 3)
        const [f1, f2, f3] = tempHold.files
        await openReview(page, tempHold.id)
        await rest(page)
        await waitReady(page, f1.file_id)
        // 按下 A，然后一直不松：之后的 keydown 都是自动重复（puppeteer 对已按下的键再 down 时 autoRepeat=true）。
        await page.keyboard.down('a')
        for (let i = 0; i < 5; i++) {
          await sleep(40)
          await page.keyboard.down('a')
        }
        await waitReady(page, f2.file_id)
        for (let i = 0; i < 10; i++) {
          await sleep(60)
          await page.keyboard.down('a')
        }
        await page.keyboard.up('a')
        await sleep(800)
        const states = []
        for (const f of [f1, f2, f3]) states.push((await ctx.mgr('GET', `/api/files/${f.file_id}/reviews`)).review_status)
        assert(JSON.stringify(states) === JSON.stringify(['approved', 'pending', 'pending']), `按住 A 之后三页是 ${states}`)
        assert((await current(page)) === f2.file_id, '应该停在第 2 页')
        console.log(`  ✓ 按住 A 不放（15 次自动重复）只通过了 1 页：${states.join('、')}`)
      },
      async after() {
        await dropTemp(tempHold)
      },
    },
    {
      name: 'm2-review-reassigned',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        tempReassign = await makeTemp(ctx, '改派走', 5)
        const files = tempReassign.files
        await openReview(page, tempReassign.id)
        await clickRow(page, files[1].file_id)
        await waitReady(page, files[1].file_id)
        await rest(page)
        const t0 = Date.now()
        // 负责人在页面之外把正在看的第 2 页和第 4 页改派给 demo_reviewer2。
        const res = await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments:reassign`, {
          to_reviewer_id: ctx.id(REV2),
          file_ids: [files[1].file_id, files[3].file_id],
        })
        assert(res.reassigned === 2, `改派了 ${res.reassigned} 个`)
        await page.waitForFunction(
          (a, b) => !document.querySelector(`[data-testid=review-row][data-file-id="${a}"]`) && !document.querySelector(`[data-testid=review-row][data-file-id="${b}"]`),
          { timeout: 3000, polling: 50 },
          files[1].file_id,
          files[3].file_id,
        )
        const ms = Date.now() - t0
        const ids = await rowIds(page)
        assert(JSON.stringify(ids) === JSON.stringify([files[0].file_id, files[2].file_id, files[4].file_id]), `剩下的行 ${ids}`)
        await page.waitForSelector(`[data-testid=review-page][data-current="${files[2].file_id}"]`, { timeout: 3000 })
        const tabs = await counts(page)
        assert(tabs.open === 3 && tabs.all === 3, `改派后的计数 ${JSON.stringify(tabs)}`)
        await waitToast(page, '已从待办里移除')
        await waitReady(page, files[2].file_id)
        console.log(`  ✓ 改派走的 2 页 ${ms} ms 内从待办里消失，当前换成下一页，计数 ${JSON.stringify(tabs)}`)
      },
      async after() {
        await dropTemp(tempReassign)
      },
      delay: 200,
    },
    {
      name: 'm2-review-not-assignee',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        tempNotAssignee = await makeTemp(ctx, '不是分给你的', 3)
        const files = tempNotAssignee.files
        // 拦掉实时连接：页面收不到改派的事件，按 A 时才从 server 知道。
        await page.setRequestInterception(true)
        notAssigneeHandler = (req) => {
          if (req.isInterceptResolutionHandled()) return
          if (req.url().includes('/stream')) req.abort().catch(() => {})
          else req.continue().catch(() => {})
        }
        page.on('request', notAssigneeHandler)
        await openReview(page, tempNotAssignee.id, { stream: false })
        const st = await page.$eval('[data-testid=review-page]', (e) => e.dataset.stream)
        assert(st !== 'open', `实时连接应该断着，实际 ${st}`)
        await waitReady(page, files[0].file_id)
        await rest(page)
        const reviews = await ctx.mgr('GET', `/api/files/${files[0].file_id}/reviews`)
        const open = reviews.reviews.find((r) => r.status === 'open')
        await ctx.mgr('POST', `/api/review-assignments/${open.assignment_id}/reassign`, { reviewer_id: ctx.id(REV2) })
        await sleep(300)
        assert(await page.$(`[data-testid=review-row][data-file-id="${files[0].file_id}"]`), '断了实时连接，页面不该已经知道')
        await page.keyboard.press('a')
        await waitToast(page, '已经不是分给你的了')
        await page.waitForFunction(
          (fid) => !document.querySelector(`[data-testid=review-row][data-file-id="${fid}"]`),
          { timeout: 5000 },
          files[0].file_id,
        )
        const after = await ctx.mgr('GET', `/api/files/${files[0].file_id}/reviews`)
        assert(after.review_status === 'pending' && after.reviews.at(-1).reviewer_id === ctx.id(REV2), '这一页应该仍是待审、在 demo_reviewer2 那里')
        await page.waitForSelector(`[data-testid=review-page][data-current="${files[1].file_id}"]`, { timeout: 5000 })
        await rest(page)
        console.log('  ✓ 403 not_assignee：提示"已经不是分给你的了"，缩略图刷新（那一页消失），当前换成下一页')
        // 批量通过遇到 409 conflict（M12-1）：实时连接还断着，第 3 页在页面之外驳回、重扫出 v2（页面看到的还是 v1）。
        await waitReady(page, files[1].file_id)
        await waitNoToast(page)
        await ctx.rev1('POST', `/api/files/${files[2].file_id}/review`, { result: 'rejected', reject_reasons: ['blur'] })
        await ctx.scanner('POST', `/api/files/${files[2].file_id}/rescan`, pageForm(files[2].file_name, makeScanPage({ seed: `M2-6 conflict ${stamp()}`, pageNo: 3, dpi: 300 })))
        const back = await ctx.mgr('GET', `/api/files/${files[2].file_id}/reviews`)
        assert(back.review_status === 'pending' && back.version_no === 2 && back.reviews.at(-1).reviewer_id === ctx.id(REV1), `重扫后应该回到 demo_reviewer 待审：${back.review_status} v${back.version_no}`)
        await openBatch(page)
        await clickCell(page, files[1].file_id)
        await clickCell(page, files[2].file_id)
        await page.waitForSelector('[data-testid=batch-bar][data-selected="2"][data-eligible="2"]', { timeout: 3000 })
        await page.click('[data-testid=batch-approve]')
        await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
        await sleep(300)
        const cb = await page.$$('[role=alertdialog] button')
        await cb[cb.length - 1].click()
        await waitToast(page, '有 1 页刚有了新版本')
        await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 10000 })
        for (const i of [1, 2]) assert((await ctx.mgr('GET', `/api/files/${files[i].file_id}/reviews`)).review_status === 'pending', `conflict 之后 ${files[i].file_name} 不该被通过`)
        await rest(page)
        console.log('  ✓ 批量通过 409 conflict：提示"有 1 页刚有了新版本"，整批没有通过')
      },
      async after(page) {
        if (notAssigneeHandler) page.off('request', notAssigneeHandler)
        notAssigneeHandler = null
        await page.setRequestInterception(false).catch(() => {})
        await dropTemp(tempNotAssignee)
      },
      delay: 200,
    },
    {
      // 验收第 1 轮的第 1、2、4 条（同位切换显示左边那一张中途另存 m2-review-showing-old.png）。
      name: 'm2-review-stale-guards',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        // ---- 第 1 条：当前文件那一行滚出可见范围后重扫出 v2，查看器跟着换成 v2，按 A 审的是 v2 ----
        tempStale = await makeTemp(ctx, '滚出视野重扫', 60)
        const f1 = tempStale.files[0]
        await ctx.rev1('POST', `/api/files/${f1.file_id}/review`, { result: 'rejected', reject_reasons: ['blur'], comment: '截图脚本：先驳回' })
        await openReview(page, tempStale.id)
        await clickRow(page, f1.file_id)
        await waitReady(page, f1.file_id)
        await sleep(300)
        await page.$eval('[data-testid=review-list]', (l) => (l.scrollLeft = l.scrollWidth))
        await sleep(400)
        assert(!(await page.$(`[data-testid=review-row][data-file-id="${f1.file_id}"]`)), '当前这一页应该已经滚出缩略图的可见范围')
        const rs = await ctx.scanner('POST', `/api/files/${f1.file_id}/rescan`, pageForm(f1.file_name, makeScanPage({ seed: `M2-6 滚出视野 ${stamp()}`, pageNo: 1, dpi: 300 })))
        const t0 = Date.now()
        await page.waitForSelector(`[data-testid=image-viewer][data-file-id="${f1.file_id}"][data-snapshot-id="${rs.snapshot_id}"]`, { timeout: 5000 })
        await waitReady(page, f1.file_id)
        const msNew = Date.now() - t0
        await rest(page)
        // 图片信息和列表里这一行是两个请求：图先换成 v2 时这一行可能还是"已驳回"（按 A 不管用），等它回到待审再按（M17-7）。
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        await page.keyboard.press('a')
        let r = null
        for (let i = 0; i < 30 && r?.review_status !== 'approved'; i++) {
          await sleep(200)
          r = await ctx.mgr('GET', `/api/files/${f1.file_id}/reviews`)
        }
        assert(r.review_status === 'approved' && r.reviews.at(-1).snapshot_id === rs.snapshot_id, `按 A 之后 ${r.review_status}，审的快照 ${r.reviews.at(-1).snapshot_id}（v2 是 ${rs.snapshot_id}）`)
        console.log(`  ✓ 第 1 条：那一行滚出视野后重扫，查看器 ${msNew} ms 内换成 v2，按 A 审的是 v2`)

        // ---- 第 2 条：最后一张待审驳回后重扫回来（同一个文件、新的一行分配），驳回面板是空的，Enter 不会再驳回 ----
        tempStale2 = await makeTemp(ctx, '驳回面板清空', 2)
        const [g1, g2] = tempStale2.files
        await ctx.rev1('POST', `/api/files/${g1.file_id}/review`, { result: 'approved' })
        await openReview(page, tempStale2.id)
        await waitReady(page, g2.file_id)
        await rest(page)
        await page.keyboard.press('r')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
        await page.keyboard.press('1')
        await page.keyboard.press('Tab')
        await page.keyboard.type('第一次驳回时写的说明')
        await page.keyboard.press('Enter')
        await waitToast(page, '都审完了')
        assert((await current(page)) === g2.file_id, '没有下一张待审，应该停在第 2 页')
        await page.waitForSelector(`[data-testid=review-row][data-file-id="${g2.file_id}"][data-result=rejected]`, { timeout: 3000 })
        const rs2 = await ctx.scanner('POST', `/api/files/${g2.file_id}/rescan`, pageForm(g2.file_name, makeScanPage({ seed: `M2-6 面板清空 ${stamp()}`, pageNo: 2, dpi: 300 })))
        await page.waitForSelector(`[data-testid=review-row][data-file-id="${g2.file_id}"][data-status=open][data-round="2"]`, { timeout: 5000 })
        await page.waitForSelector(`[data-testid=image-viewer][data-snapshot-id="${rs2.snapshot_id}"]`, { timeout: 5000 })
        await waitReady(page, g2.file_id)
        await rest(page)
        await page.keyboard.press('r')
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 3000 })
        const checked = await page.$$eval('[data-testid=reject-reason][data-checked=true]', (els) => els.map((e) => e.dataset.code))
        const comment = await page.$eval('[data-testid=reject-comment]', (e) => e.value)
        assert(checked.length === 0 && comment === '', `重扫回来后面板里还留着上一轮的：原因 ${checked}，说明「${comment}」`)
        await page.keyboard.press('Enter')
        await sleep(800)
        const r2 = await ctx.mgr('GET', `/api/files/${g2.file_id}/reviews`)
        assert(r2.review_status === 'pending', `在空面板上按 Enter 之后文件是 ${r2.review_status}`)
        await page.keyboard.press('Escape')
        console.log('  ✓ 第 2 条：驳回后重扫回来，面板是空的，直接按 Enter 被拦下，没有再驳回')

        // ---- 第 4 条：同位切换正在看左边（上一轮）时不能审；并排时第一次按 V 直接显示左边 ----
        await page.keyboard.press('c')
        await page.waitForFunction(
          () => [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')].every((v) => ['ready', 'unsupported'].includes(v.dataset.state)),
          { timeout: 20000 },
        )
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        await page.keyboard.press('v')
        await page.waitForSelector('[data-testid=compare-viewer][data-mode=toggle][data-showing=left]', { timeout: 3000 })
        await page.waitForSelector('[data-testid=review-actions][data-can-act=false]', { timeout: 3000 })
        await page.waitForSelector('[data-testid=review-hint] [data-testid=review-blocked]', { timeout: 3000 })
        const hint = await page.$eval('[data-testid=review-blocked]', (e) => e.textContent ?? '')
        assert(await page.$eval('[data-testid=review-approve]', (e) => e.disabled), '看着上一轮的版本时"通过"应该是灰的')
        assert(hint.includes('切回当前版本再审'), `看左边时的提示：${hint}`)
        await page.mouse.move(5, 895)
        await sleep(300)
        await page.screenshot({ path: path.join(OUT_DIR, 'm2-review-showing-old.png') })
        await page.keyboard.press('a')
        await sleep(800)
        assert((await ctx.mgr('GET', `/api/files/${g2.file_id}/reviews`)).review_status === 'pending', '看着上一轮的版本按 A 不该通过')
        await page.keyboard.press('v')
        await page.waitForSelector('[data-testid=compare-viewer][data-mode=toggle][data-showing=right]', { timeout: 3000 })
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        await page.keyboard.press('a')
        let r3 = null
        for (let i = 0; i < 30 && r3?.review_status !== 'approved'; i++) {
          await sleep(200)
          r3 = await ctx.mgr('GET', `/api/files/${g2.file_id}/reviews`)
        }
        assert(r3.review_status === 'approved' && r3.reviews.at(-1).snapshot_id === rs2.snapshot_id, `切回当前版本按 A 之后 ${r3.review_status}`)
        await rest(page)
        console.log('  ✓ 第 4 条：并排时按 V 直接显示上一轮，这时 A 被拦下（提示切回当前版本再审）；切回当前版本后 A 通过的是 v2')
      },
      async after() {
        await dropTemp(tempStale)
        await dropTemp(tempStale2)
      },
    },
    {
      // 超过 500 个文件的事件只带 folder_ids（Q10）：按文件夹处理。上传 505 页约 20 秒。
      name: 'm2-review-big-event',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        const t0 = Date.now()
        tempBig = await makeTemp(ctx, '大事件', 505, { assign: false })
        console.log(`  上传 505 页用了 ${((Date.now() - t0) / 1000).toFixed(1)} 秒`)
        await page.goto(`${ctx.origin}/review?folder=${tempBig.id}`, { waitUntil: IDLE })
        await page.waitForSelector('[data-testid=review-page][data-list=ready][data-stream=open]', { timeout: 15000 })
        await page.waitForSelector('[data-testid=review-empty]', { timeout: 5000 })
        const listener = listenEvents(ctx.origin, await sessionCookie(ctx.origin, MANAGER, demoPassword), ctx.project.id)
        try {
          await listener.opened
          // 页面之外按文件夹分给 demo_reviewer：列表里还没有这个文件夹，靠核对计数发现、整体重拉。
          let t1 = Date.now()
          const res = await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.id(REV1), folder_id: tempBig.id })
          assert(res.assigned === 505, `分配了 ${res.assigned} 个`)
          await page.waitForSelector('[data-testid=review-progress][data-open="505"]', { timeout: 5000 })
          await page.waitForSelector(`[data-testid=review-row][data-file-id="${tempBig.files[0].file_id}"]`, { timeout: 5000 })
          const msIn = Date.now() - t1
          let ev = listener.events.find((e) => e.type === 'files.changed' && e.folder_ids?.includes(tempBig.id))
          assert(ev && !ev.file_ids, `分配 505 个的事件应该只带 folder_ids：${JSON.stringify(ev)}`)
          await waitReady(page)
          // 第一页 500 个：缩略图滚到头自动加载下一页，第 505 个出现。
          const lastId = tempBig.files[504].file_id
          await page.waitForFunction(
            (fid) => {
              const l = document.querySelector('[data-testid=review-list]')
              if (l) l.scrollLeft = l.scrollWidth
              return !!document.querySelector(`[data-testid=review-row][data-file-id="${fid}"]`)
            },
            { timeout: 8000, polling: 200 },
            lastId,
          )
          const rendered = await page.$$eval('[data-testid=review-row]', (els) => els.length)
          assert(rendered < 80, `缩略图应该只渲染看得见的，实际 ${rendered} 个`)
          await page.$eval('[data-testid=review-list]', (l) => (l.scrollLeft = 0))
          // 按子树改派给 demo_reviewer2：列表里有这个文件夹，按文件夹整体重拉，全部消失。
          listener.events.length = 0
          t1 = Date.now()
          const re = await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments:reassign`, {
            to_reviewer_id: ctx.id(REV2),
            from_reviewer_id: ctx.id(REV1),
            folder_id: tempBig.id,
          })
          assert(re.reassigned === 505, `改派了 ${re.reassigned} 个`)
          await page.waitForSelector('[data-testid=review-empty]', { timeout: 3000 })
          const msOut = Date.now() - t1
          ev = listener.events.find((e) => e.type === 'files.changed' && e.folder_ids?.includes(tempBig.id))
          assert(ev && !ev.file_ids, `改派 505 个的事件应该只带 folder_ids：${JSON.stringify(ev)}`)
          const tabs = await counts(page)
          assert(tabs.all === 0, `改派走之后的计数 ${JSON.stringify(tabs)}`)
          console.log(`  ✓ 505 个文件的事件只带 folder_ids：分给我的 ${msIn} ms 内出现（核对计数后整体重拉，滚到底加载第 2 页），按子树改派走的 ${msOut} ms 内消失`)
        } finally {
          await listener.stop()
        }
        await waitNoToast(page)
      },
      async after() {
        await dropTemp(tempBig)
      },
    },
    {
      // 确认框那一张在中途另存（m2-review-batch-confirm.png），这一张是批量通过、撤回其中一个之后的样子。
      name: 'm2-review-batch-done',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        tempBatch = await makeTemp(ctx, '批量通过', 7)
        const files = tempBatch.files
        // 第 3 页先用接口通过：批量视图只列待审，它不在里面。
        await ctx.rev1('POST', `/api/files/${files[2].file_id}/review`, { result: 'approved' })
        await openReview(page, tempBatch.id)
        await openBatch(page)
        const cells = await page.$$eval('[data-testid=batch-cell]', (els) => els.map((e) => e.dataset.fileId))
        assert(JSON.stringify(cells) === JSON.stringify([0, 1, 3, 4, 5, 6].map((i) => files[i].file_id)), `批量视图里应该是 6 个待审：${cells.length} 个`)
        // 批量视图里 A 不起作用（只认 Esc）。
        await rest(page)
        await page.keyboard.press('a')
        await sleep(400)
        assert((await ctx.mgr('GET', `/api/files/${files[0].file_id}/reviews`)).review_status === 'pending', '批量视图里按 A 不该通过')
        // 点第 1 个、Shift 点第 4 个（一段：第 1、2、4 个文件）、再点第 5、6 个：选中 5 个。
        await clickCell(page, files[0].file_id)
        await clickCell(page, files[3].file_id, ['Shift'])
        await clickCell(page, files[4].file_id)
        await clickCell(page, files[5].file_id)
        await page.waitForSelector('[data-testid=batch-bar][data-selected="5"][data-eligible="5"]', { timeout: 3000 })
        // 再点一次是取消，再点回来。
        await clickCell(page, files[5].file_id)
        await page.waitForSelector('[data-testid=batch-bar][data-selected="4"]', { timeout: 3000 })
        await clickCell(page, files[5].file_id)
        await page.waitForSelector('[data-testid=batch-bar][data-selected="5"]', { timeout: 3000 })
        await page.mouse.move(5, 895)
        await sleep(300)
        await page.screenshot({ path: path.join(OUT_DIR, 'm2-review-batch.png') })
        // 选中的里有一个（第 5 个文件）在页面之外被审掉：从视图里消失，选中变成 4 个。
        await ctx.rev1('POST', `/api/files/${files[4].file_id}/review`, { result: 'approved' })
        await page.waitForSelector('[data-testid=batch-bar][data-selected="4"][data-eligible="4"]', { timeout: 5000 })
        assert(!(await page.$(`[data-testid=batch-cell][data-file-id="${files[4].file_id}"]`)), '被审掉的那页应该从批量视图里消失')
        await page.click('[data-testid=batch-approve]')
        await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
        await sleep(300)
        const text = await page.$eval('[role=alertdialog]', (el) => el.textContent ?? '')
        assert(text.includes('批量通过 4 个文件') && text.includes('通过 4 个'), `确认框文字：${text}`)
        await page.mouse.move(5, 895)
        await page.screenshot({ path: path.join(OUT_DIR, 'm2-review-batch-confirm.png') })
        const buttons = await page.$$('[role=alertdialog] button')
        await buttons[buttons.length - 1].click()
        await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 10000 })
        await waitToast(page, '已批量通过 4 个')
        const picked = [0, 1, 3, 5].map((i) => files[i])
        for (const f of picked) {
          const r = await ctx.mgr('GET', `/api/files/${f.file_id}/reviews`)
          assert(r.review_status === 'approved', `${f.file_name} 是 ${r.review_status}`)
          const log = (await ctx.mgr('GET', `/api/files/${f.file_id}/logs`)).logs[0]
          assert(log.action === 'approve' && log.detail.batch === true, `${f.file_name} 的日志 ${JSON.stringify(log)}`)
        }
        assert((await ctx.mgr('GET', `/api/files/${files[6].file_id}/reviews`)).review_status === 'pending', `${files[6].file_name} 不该被通过`)
        // 还在批量视图里，剩 1 个待审："全选"选上它，再点是取消；Esc 回到看图。
        await page.waitForFunction(() => document.querySelectorAll('[data-testid=batch-cell]').length === 1, { timeout: 5000 })
        await page.click('[data-testid=batch-select-all]')
        await page.waitForSelector('[data-testid=batch-bar][data-selected="1"]', { timeout: 3000 })
        await rest(page)
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=batch-bar][data-selected="0"]', { timeout: 3000 })
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=review-page][data-mode=view]', { timeout: 3000 })
        assert((await current(page)) === files[6].file_id, '批量通过了正在看的那页之后，应该跳到剩下的那张待审')
        // 撤回其中一个的通过（Q8）。
        await clickRow(page, files[1].file_id)
        await page.waitForSelector('[data-testid=review-reopen]', { timeout: 5000 })
        await page.click('[data-testid=review-reopen]')
        await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
        await sleep(250)
        const rb = await page.$$('[role=alertdialog] button')
        await rb[rb.length - 1].click()
        await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 10000 })
        await page.waitForSelector(`[data-testid=review-row][data-file-id="${files[1].file_id}"][data-status=open]`, { timeout: 5000 })
        const ro = await ctx.mgr('GET', `/api/files/${files[1].file_id}/reviews`)
        assert(ro.review_status === 'pending' && ro.reviews.at(-1).status === 'open' && ro.reviews.at(-1).reviewer_id === ctx.id(REV1), '撤回通过之后应该回到 demo_reviewer 的待审')
        await waitReady(page, files[1].file_id)
        await waitNoToast(page)
        await rest(page)
        console.log('  ✓ 批量视图只列待审；点选、Shift 连选；中途被审掉的那页消失；确认框写"4 个"，接口核对 4 个通过、日志 batch:true；全选、Esc；撤回其中一个回到待审')
      },
      async after() {
        await dropTemp(tempBatch)
      },
    },
    {
      // Q12：待办跟随项目切换，页头提示其他项目的待审数。在 DEMO-B 根下建临时文件夹、传 2 页分给 demo_reviewer。
      // 弹出层那一张中途另存（m2-review-other-projects.png），这一张是点它切到 DEMO-B 之后的样子。
      name: 'm2-review-other-projects-switched',
      user: REV1,
      path: '/review',
      waitFor: '[data-testid=review-page]',
      async prepare(page) {
        const ctx = await context(page)
        const projects = await ctx.admin('GET', '/api/projects')
        const other = projects.find((p) => p.project_code === 'DEMO-B')
        assert(other, '找不到项目 DEMO-B')
        const top = await ctx.admin('POST', '/api/folders', {
          parent_id: other.root_folder_id,
          folder_name: `截图验证 M2-6 其他项目 ${stamp()}`,
          remark: 'M2-6 截图脚本临时建的，做完会删掉',
        })
        tempOther = { id: top.id, name: top.folder_name }
        const ids = []
        for (let i = 1; i <= 2; i++) {
          const r = await ctx.admin('POST', `/api/folders/${top.id}/files`, pageForm(`B_${i}.png`, makeScanPage({ seed: `M2-6 other ${stamp()} ${i}`, pageNo: i })))
          ids.push(r.file_id)
        }
        await ctx.admin('POST', `/api/projects/${other.id}/review-assignments`, { reviewer_id: ctx.id(REV1), file_ids: ids })
        const mine = await ctx.rev1('GET', `/api/me/reviews?project_id=${ctx.project.id}&limit=1`)
        await openReview(page, ctx.demo.id)
        assert(mine.other_projects.some((p) => p.project_id === other.id && p.open >= 2), `接口的 other_projects ${JSON.stringify(mine.other_projects)}`)
        await openScopeMenu(page)
        await page.waitForSelector(`[data-testid=other-projects][data-count="${mine.other_projects_open}"]`, { timeout: 5000 })
        await page.waitForSelector('[data-testid=other-project]', { visible: true, timeout: 3000 })
        await sleep(300)
        await page.screenshot({ path: path.join(OUT_DIR, 'm2-review-other-projects.png') })
        // 点 DEMO-B：切过去，范围（DEMO-A 的文件夹）清掉，列表换成 DEMO-B 的。
        const entries = await page.$$('[data-testid=other-project]')
        let clicked = false
        for (const el of entries) {
          if ((await el.evaluate((e) => e.textContent ?? '')).includes('DEMO-B')) {
            await el.click()
            clicked = true
            break
          }
        }
        assert(clicked, '弹出层里没有 DEMO-B')
        await page.waitForFunction(() => !location.search.includes('folder='), { timeout: 5000 })
        await page.waitForSelector(`[data-testid=review-row][data-file-id="${ids[0]}"]`, { timeout: 8000 })
        await waitReady(page)
        await rest(page)
        console.log(`  ✓ 文件夹下拉底下"其他项目还有 ${mine.other_projects_open} 个待审"；点 DEMO-B 切过去，待办换成 DEMO-B 的`)
      },
      async after(page) {
        // 下次打开时回到 DEMO-A（项目切换器记在 localStorage 里）。
        if (ctxPromise) {
          const ctx = await ctxPromise
          await page.evaluate((k, v) => localStorage.setItem(k, v), `doclite.lastProject.${ctx.id(REV1)}`, ctx.project.id).catch(() => {})
        }
        await dropTemp(tempOther)
      },
    },
    // ---------- 壳（壳模式的地址 + Wails 桥的模拟） ----------
    shellShot('shell-review', async (page, { ctx }) => {
      await shellOpenTwice(page, ctx)
      // 打开时自动看第一张待审的（盒 01 第 3 页）。
      const f = demoFile(ctx, '盒 01/IMG_0003.png')
      await waitReady(page, f.file_id, ['ready'], 30000)
      const mode = await page.$eval('[data-testid=image-viewer]', (e) => e.dataset.mode)
      assert(mode === 'tiles', `壳里应该用分块，实际 ${mode}`)
      const next = demoFile(ctx, '盒 01/IMG_0004.png')
      await page.waitForSelector(`[data-testid=review-page][data-prepared="${next.file_id}"]`, { timeout: 5000 })
      const calls = await page.evaluate(() => window.__prepareCalls)
      assert(calls.some((c) => c.fileId === next.file_id), `没有给下一张调 prepare_tiles：${JSON.stringify(calls)}`)
      assert(!calls.some((c) => c.fileId === f.file_id), '不该给当前这张调 prepare_tiles')
      await rest(page)
      console.log(`  ✓ 壳里用分块显示；当前这张画完后给下一张（${next.file_name}）调了 prepare_tiles（共 ${calls.length} 次）`)
    }),
    shellShot('shell-review-compare', async (page, { ctx }) => {
      await shellOpenTwice(page, ctx)
      const f = demoFile(ctx, `盒 02/${ROUND2[1].name}`)
      await clickRow(page, f.file_id)
      await waitReady(page, f.file_id, ['ready'], 30000)
      await page.waitForSelector('[data-testid=viewer-prev-reject]', { timeout: 5000 })
      await rest(page)
      await page.keyboard.press('c')
      await page.waitForFunction(
        () => {
          const v = [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')]
          return v.length === 2 && v.every((x) => x.dataset.state === 'ready' && x.dataset.mode === 'tiles')
        },
        { timeout: 30000 },
      )
      const left = await page.$eval('[data-testid=compare-pane][data-side=left] [data-testid=compare-label]', (e) => e.textContent ?? '')
      assert(left.includes('v1') && left.includes('倾斜') && left.includes('其他'), `左侧角标：${left}`)
      await rest(page)
      console.log(`  ✓ 壳里 C 对比：两侧都是分块，左侧 ${left.replace(/\s+/g, ' ').trim()}`)
    }),
    {
      // 原图的块都取不到（503）、只显示了封面：审之前先确认（验收第 1 轮，用户决定）。
      name: 'shell-review-cover-confirm',
      path: '/login',
      shell: true,
      waitFor: '#username',
      async init(page) {
        coverStats = await installShellMock(page)
      },
      async prepare(page) {
        await loginPage(page, pageOrigin(page), REV1, demoPassword)
        await page.waitForSelector('[data-testid=side-nav]')
        const ctx = await context(page)
        tempCover = await makeTemp(ctx, '只看了封面', 2)
        const [f1] = tempCover.files
        coverStats.tileFail = () => 503
        // 块一直取不到、查看器在重试，网络静不下来：不等 networkidle。
        await page.goto(`${pageOrigin(page)}/review?folder=${tempCover.id}`, { waitUntil: 'domcontentloaded' })
        await page.waitForSelector('[data-testid=review-page][data-list=ready][data-stream=open]', { timeout: 15000 })
        await page.waitForSelector(`[data-testid=review-page][data-current="${f1.file_id}"][data-seen=cover-confirm]`, { timeout: 60000 })
        const hint = await page.$eval('[data-testid=review-cover-only]', (e) => e.textContent.replace(/\s+/g, ' ').trim())
        assert(hint === '只看了封面 · 原图没加载出来', `小条上写的是「${hint}」`)
        await rest(page)
        // 按 A：先出确认框；取消，不通过。
        await page.keyboard.press('a')
        await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
        await sleep(300)
        const text = await page.$eval('[role=alertdialog]', (el) => el.textContent ?? '')
        assert(text.includes('只看了封面') && text.includes('通过'), `确认框文字：${text}`)
        await page.mouse.move(5, 895)
        await page.screenshot({ path: path.join(OUT_DIR, 'shell-review-cover-confirm-dialog.png') })
        let buttons = await page.$$('[role=alertdialog] button')
        await buttons[0].click()
        await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 5000 })
        await sleep(500)
        assert((await ctx.mgr('GET', `/api/files/${f1.file_id}/reviews`)).review_status === 'pending', '确认框点取消不该通过')
        // 按 R：也先确认；确认后才出原因列表。Esc 关掉。
        await rest(page)
        await page.keyboard.press('r')
        await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
        await sleep(300)
        assert(!(await page.$('[data-testid=reject-panel]')), '确认之前不该出原因列表')
        buttons = await page.$$('[role=alertdialog] button')
        await buttons[buttons.length - 1].click()
        await page.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 5000 })
        await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 5000 })
        await sleep(300)
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=review-actions][data-panel=closed]', { timeout: 3000 })
        // 这一版确认过了：再按 A 直接通过。
        await rest(page)
        await page.keyboard.press('a')
        let r = null
        for (let i = 0; i < 30 && r?.review_status !== 'approved'; i++) {
          await sleep(200)
          r = await ctx.mgr('GET', `/api/files/${f1.file_id}/reviews`)
        }
        assert(r.review_status === 'approved', `确认过之后按 A 是 ${r.review_status}`)
        coverStats.tileFail = null
        console.log('  ✓ 只看了封面（原图没加载出来）：按 A、按 R 都先确认；取消不通过；确认过一次之后按 A 通过')
      },
      async after() {
        if (coverStats) coverStats.tileFail = null
        await dropTemp(tempCover)
      },
      delay: 300,
    },
    {
      // 原地修图（requirements 5.12"入口"）：修图的桥命令走 devshell 的真实现（同 m12-image-edit）。
      name: 'shell-review-edit',
      path: '/review',
      shell: true,
      waitUntil: IDLE,
      async init(page) {
        editRev = await shellLogin(REV1, demoPassword)
        await shellInit(page, { [REV1]: editRev }, REV1)
      },
      async prepare(page) {
        const ctx = await context(page)
        tempEdit = await makeTemp(ctx, '原地修图', 2)
        const [f1] = tempEdit.files
        const origin = new URL(page.url()).origin
        await page.goto(`${origin}/review?folder=${tempEdit.id}`, { waitUntil: IDLE })
        await page.waitForSelector('[data-testid=review-page][data-list=ready]', { timeout: 15000 })
        await waitReady(page, f1.file_id, ['ready'], 30000)
        const v1 = await page.$eval('[data-testid=image-viewer]', (e) => e.dataset.snapshotId)
        await rest(page)
        await page.keyboard.press('e')
        await page.waitForFunction((fid) => document.querySelector('[data-testid=image-editor]')?.dataset.fileId === fid, { timeout: 15000 }, f1.file_id)
        await waitCanvas(page)
        await act(page, 'rotate-right')
        // 编辑器开着时审核台的键不管（A 不会通过）。
        await page.keyboard.press('a')
        await sleep(400)
        assert((await ctx.mgr('GET', `/api/files/${f1.file_id}/reviews`)).review_status === 'pending', '编辑器开着时按 A 不该通过')
        await click(page, '[data-testid=edit-done]')
        await page.waitForFunction(() => !document.querySelector('[data-testid=image-editor]'), { timeout: 30000 })
        const snaps = (await ctx.mgr('GET', `/api/files/${f1.file_id}/snapshots`)).snapshots
        assert(snaps.length === 2, `修完应该有 2 个版本，实际 ${snaps.length}`)
        const v2 = snaps[1].snapshot_id
        // 还是这一页，查看器换成新版本。
        assert((await current(page)) === f1.file_id, '修完应该还是这一页')
        await page.waitForSelector(`[data-testid=image-viewer][data-file-id="${f1.file_id}"][data-snapshot-id="${v2}"]`, { timeout: 8000 })
        await waitReady(page, f1.file_id, ['ready'], 30000)
        await page.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 5000 })
        await rest(page)
        await page.keyboard.press('a')
        let r = null
        for (let i = 0; i < 30 && r?.review_status !== 'approved'; i++) {
          await sleep(200)
          r = await ctx.mgr('GET', `/api/files/${f1.file_id}/reviews`)
        }
        assert(r.review_status === 'approved' && r.reviews.at(-1).snapshot_id === v2 && v2 !== v1, `修完按 A 之后 ${r.review_status}，审的快照 ${r.reviews.at(-1).snapshot_id}`)
        await rest(page)
        console.log('  ✓ E 原地修图（编辑器开着时 A 不起作用）；完成后还是这一页、看的是 v2，直接按 A 通过的是 v2')
      },
      async after() {
        await dropTemp(tempEdit)
      },
      delay: 300,
    },
  ],
}

/**
 * 壳里打开审核台（范围是演示文件夹）。上一版的截图模拟在 Node 这边异步记来源，要先打开一次再重新打开；devshell 和壳一样
 * 在转发 batch、snapshots 响应之前就记好了，打开两次只是沿用原来的步骤（第二次全部命中本机缓存）。
 */
async function shellOpenTwice(page, ctx) {
  for (let i = 0; i < 2; i++) {
    await page.goto(`${pageOrigin(page)}/review?folder=${ctx.demo.id}`, { waitUntil: IDLE })
    await page.waitForSelector('[data-testid=review-page][data-list=ready][data-stream=open]', { timeout: 15000 })
    await page.waitForFunction(
      () => [...document.querySelectorAll('[data-testid=file-cover]')].every((c) => !['loading', 'loading-image'].includes(c.dataset.coverState)),
      { timeout: 15000 },
    )
    await sleep(300)
  }
}

/** 壳里的一张：壳模式的地址 + Wails 桥的模拟、统计取图请求（同 m2-viewer.mjs），记下 prepare_tiles 的调用，以 demo_reviewer 登录。 */
function shellShot(name, run) {
  return {
    name,
    path: '/login',
    shell: true,
    waitFor: '#username',
    async init(page) {
      await installShellMock(page)
      // prepare_tiles 照常交给 devshell（真的提前切块），这里只把调用的参数列出来。
      await page.evaluateOnNewDocument(() => {
        Object.defineProperty(window, '__prepareCalls', {
          get: () => window.__shell.calls.filter((c) => c.cmd === 'prepare_tiles').map((c) => c.args),
        })
      })
    },
    async prepare(page) {
      await loginPage(page, pageOrigin(page), REV1, demoPassword)
      await page.waitForSelector('[data-testid=side-nav]')
      const ctx = await context(page)
      await run(page, { ctx })
    },
    delay: 400,
  }
}
