// M17-5 的截图清单和断言：导出页 /export 的新布局（requirements 5.11、5.13；任务列表 + 落下的"新建导出"面板）。
// 一个主流程，自己造数据（每跑一次一套新的，名字带时间戳，最后一张的 after 里删掉；导出任务本身永久保留）：
//
//   INIT_ADMIN_PASSWORD=<管理员密码> \
//     npm run screenshots -- --spec scripts/shots/m17-export.mjs --base http://127.0.0.1:<vite 端口>
//
// 要有 npm run seed 建好的 DEMO-A；server 要在执行后台任务（导出在它里面执行）。数据（经接口）：
// - 文件夹「M17 导出演示 <时间>/盒」：4 个子文件夹各 2 页，前 3 个的页全部通过，第 4 个不审（预检不就绪）；
// - 归类树：全宗 X<时间> / 门类 WS / 年度 2025 / 保管期限 Y / 机构 BGS「办公室」；盒子归档成 4 件，前 3 件锁定。
//
// 流程和断言（失败时这一张算失败，脚本退出码 1）：
// 1. m17-export-new：`/export?new=category&ids=<办公室>`（/catalog 节点上"导出"的地址）→ 面板自动落下，预检：4 件、
//    就绪 3 件、不就绪 1 件并列出原因，按钮"只导出就绪的 3 件"。
// 2. m17-export-progress：点按钮 → 面板收起，列表第一行是新任务（排队或生成中，能看到就截进度）→ 等到完成。
// 3. m17-export-done：完成的行有"下载"，下载接口返回预签名地址和文件名；点"下载"有提示。
// 4. m17-export-menu、m17-export-files：行尾"…"菜单（明细、交付后变更）；点"明细"→ 3 件 6 页；点一行也打开明细。
// 5. m17-export-changed、m17-export-changes：接口改一件的题名 → 这一行出现橙色"交付后有 1 件变更"→ 点开，
//    列出著录变了的那件；"只补交有变更的 1 件"→ 面板以补交方式落下（m17-export-resubmit）。
// 6. m17-export-cancel：再建一个任务马上取消（页面上来得及就点行里的"取消"，否则用接口）→ 行显示"已取消"，
//    "…"菜单里"按原来的范围重新导出"→ 面板带着原范围落下 → 导出 → 新任务完成。

import { mkdirSync } from 'node:fs'
import path from 'node:path'

import { apiLogin, requiredFieldValues, stamp, uploadPage } from '../lib/api.mjs'

const admin = process.env.INIT_ADMIN_USERNAME ?? 'admin'
const adminPassword = process.env.INIT_ADMIN_PASSWORD ?? 'change-me-now'
const IDLE = 'networkidle2'
const OUT = '../docs/screenshots/m17-export'

const RUN = stamp()
const TOP = `M17 导出演示 ${RUN}`
const SUBS = ['关于印发年度工作要点的通知', '办公室年度工作总结', '关于调整值班安排的通知', '第一季度会议纪要']

async function extraShot(page, name) {
  const i = process.argv.indexOf('--out')
  const dir = path.resolve(i > 0 ? process.argv[i + 1] : OUT)
  mkdirSync(dir, { recursive: true })
  await new Promise((r) => setTimeout(r, 300))
  await page.screenshot({ path: path.join(dir, `${name}.png`) })
}

function assert(cond, message) {
  if (!cond) throw new Error(`断言失败：${message}`)
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

/** 建到一半出错也要能清理：建好的先记在这里。 */
const made = { api: null, pid: null, top: null, fonds: null, items: [] }
let ctxPromise = null
function context(page) {
  ctxPromise ??= (async () => {
    const origin = new URL(page.url()).origin
    const api = await apiLogin(origin, admin, adminPassword)
    const project = (await api('GET', '/api/projects')).find((p) => p.project_code === 'DEMO-A')
    if (!project) throw new Error('找不到 DEMO-A，先跑 npm run seed')
    const pid = project.id
    const me = await api('GET', '/api/me')
    const mk = (parent, name) => api('POST', '/api/folders', { parent_id: parent, folder_name: name, if_exists: 'return' })
    Object.assign(made, { api, pid })
    const top = (made.top = await mk(project.root_folder_id, TOP))
    const box = await mk(top.id, '盒')
    const approved = []
    for (const [i, name] of SUBS.entries()) {
      const f = await mk(box.id, name)
      for (let p = 1; p <= 2; p++) {
        const r = await uploadPage(api, f.id, `${String(p).padStart(4, '0')}.png`, `m17x-${RUN}-${i}`, p)
        if (i < 3) approved.push(r.file_id)
      }
    }
    await api('POST', `/api/projects/${pid}/review-assignments`, { reviewer_id: me.id, file_ids: approved })
    await api('POST', `/api/projects/${pid}/reviews:approve`, { file_ids: approved })

    const cat = (parent, type, code, name) =>
      api('POST', `/api/projects/${pid}/archive-categories`, { parent_id: parent, category_type: type, category_code: code, category_name: name })
    const fonds = (made.fonds = await cat(null, 'fonds', `X${RUN.slice(-8)}`, `M17 导出 ${RUN.slice(8, 12)}`))
    const ws = await cat(fonds.id, 'category', 'WS', '文书')
    const year = await cat(ws.id, 'year', '2025', '2025')
    const y = await cat(year.id, 'retention', 'Y', '永久')
    const bgs = await cat(y.id, 'org', 'BGS', '办公室')
    await api('POST', `/api/archive-categories/${bgs.id}/items:from-folders`, { folder_ids: [box.id] })
    const required = await requiredFieldValues(api, pid)
    let items = (await api('GET', `/api/archive-categories/${bgs.id}/items`)).items
    made.items = items
    assert(items.length === 4, `应归档成 4 件：${items.length}`)
    for (const it of items) await api('PATCH', `/api/archive-items/${it.id}`, { row_version: it.row_version, extra_fields: required })
    items = (await api('GET', `/api/archive-categories/${bgs.id}/items`)).items
    await api('POST', `/api/projects/${pid}/archive-items:lock`, { item_ids: items.slice(0, 3).map((it) => it.id) })
    console.log(`  演示数据：DEMO-A/${TOP}（4 件，前 3 件通过并锁定），归类节点 ${fonds.category_code}/WS/2025/Y/BGS`)
    return { origin, api, pid, top, fonds, bgs, items, taskId: null }
  })().catch(async (e) => {
    await cleanup()
    throw e
  })
  return ctxPromise
}

async function cleanup() {
  const ctx = made
  if (!ctx.api || !ctx.top) return
  const step = async (what, fn) => {
    try {
      await fn()
    } catch (e) {
      console.warn(`  清理 ${what} 出错：${e.message}`)
    }
  }
  for (const item of ctx.items) {
    await step('条目', async () => {
      let it = await ctx.api('GET', `/api/archive-items/${item.id}`, undefined, { allow: [404] })
      if (typeof it.status === 'number') return
      if (it.status === 'locked') it = await ctx.api('POST', `/api/archive-items/${item.id}/unlock`, { row_version: it.row_version })
      await ctx.api('DELETE', `/api/archive-items/${item.id}?row_version=${it.row_version}`)
    })
  }
  if (ctx.fonds) await step('归类节点', () => ctx.api('DELETE', `/api/projects/${ctx.pid}/archive-categories/${ctx.fonds.id}`, undefined, { allow: [404] }))
  await step('文件夹', () => ctx.api('DELETE', `/api/folders/${ctx.top.id}`, undefined, { allow: [404] }))
  console.log(`  已删除演示数据「${TOP}」和归类节点 ${ctx.fonds?.category_code ?? ''}`)
  ctx.top = null
}

async function openExport(page, query = '') {
  const ctx = await context(page)
  await page.goto(`${ctx.origin}/export${query}`, { waitUntil: IDLE })
  await page.waitForSelector('[data-testid=export-page][data-list=ready][data-stream=open]', { timeout: 15000 })
  return ctx
}

const row = (id) => `[data-testid=export-task][data-task-id="${id}"]`

async function waitPrecheck(page) {
  await page.waitForSelector('[data-testid=export-new] [data-testid=export-precheck][data-state=ready][data-fresh=true]', { timeout: 15000 })
  return page.$eval('[data-testid=export-precheck]', (el) => ({ ...el.dataset }))
}

async function waitStatus(page, id, status, timeout = 60000) {
  await page.waitForSelector(`${row(id)}[data-status=${status}]`, { timeout })
}

async function waitToast(page, text, timeout = 8000) {
  await page.waitForFunction(
    (t) => [...document.querySelectorAll('[data-sonner-toast]')].some((el) => el.textContent?.includes(t)),
    { timeout },
    text,
  )
}

async function openMenu(page, id) {
  await page.click(`${row(id)} [data-testid=task-more]`)
  await page.waitForSelector('[data-slot=dropdown-menu-content]', { visible: true, timeout: 3000 })
}

/** 提交面板，返回新建的任务（拦下建任务的响应）。 */
async function submitPanel(page) {
  const [res] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && /\/export-tasks$/.test(new URL(r.url()).pathname), { timeout: 15000 }),
    page.click('[data-testid=export-submit]'),
  ])
  assert(res.status() === 201, `建任务应 201：${res.status()}`)
  const task = await res.json()
  await page.waitForSelector('[data-testid=export-new]', { hidden: true, timeout: 5000 })
  await page.waitForSelector(row(task.id), { timeout: 5000 })
  return task
}

export default {
  out: OUT,
  accounts: { [admin]: adminPassword },
  waitUntil: IDLE,
  shots: [
    {
      name: 'm17-export-new',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await context(page)
        await openExport(page, `?new=category&ids=${ctx.bgs.id}`)
        await page.waitForSelector('[data-testid=export-new][data-mode=category]', { visible: true, timeout: 5000 })
        assert(!new URL(page.url()).search, '带进来的范围读完应从地址栏去掉')
        const p = await waitPrecheck(page)
        assert(p.itemCount === '4' && p.readyItems === '3' && p.notReady === '1', `预检应 4 件、就绪 3、不就绪 1：${JSON.stringify(p)}`)
        const issues = await page.$$eval('[data-testid=precheck-issue]', (els) => els.map((e) => e.dataset.reasons))
        assert(issues.length === 1 && /pages_not_approved|not_locked/.test(issues[0]), `应列出 1 件不就绪和原因：${issues}`)
        const entry = await page.$eval('[data-testid=scope-entry]', (el) => el.textContent?.trim())
        assert(entry.includes('办公室'), `范围应是带进来的节点：${entry}`)
        const btn = await page.$eval('[data-testid=export-submit]', (el) => `${el.dataset.onlyReady} ${el.textContent?.trim()}`)
        assert(btn === 'true 只导出就绪的 3 件', `按钮：${btn}`)
        const future = await page.$$eval('[data-testid=export-format][data-future=true]', (els) => els.length)
        assert(future === 2, '双层 PDF、OFD 应标成以后的版本')
        assert((await page.$$('[data-slot=button][data-variant=default]:not([data-testid=export-submit]):not([data-testid=export-new-button])')).length === 0, '蓝色按钮只应有工具栏的"新建导出"和面板的"导出"')
        console.log(`  面板自动落下；预检 4 件，就绪 3 件 ${p.readyPages} 页，不就绪 1 件（${issues[0]}）；${btn}`)
      },
    },
    {
      name: 'm17-export-progress',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await context(page)
        await openExport(page, `?new=category&ids=${ctx.bgs.id}`)
        await waitPrecheck(page)
        const task = await submitPanel(page)
        ctx.taskId = task.id
        assert(task.item_count === 3 && task.page_count === 6 && task.skipped_item_count === 1, `任务应 3 件 6 页、跳过 1 件：${JSON.stringify([task.item_count, task.page_count, task.skipped_item_count])}`)
        const first = await page.$eval('[data-testid=export-task]', (el) => el.dataset.taskId)
        assert(first === task.id, '新任务应在列表第一行')
        const seen = await page.$eval(row(task.id), (el) => el.dataset.status)
        const bar = !!(await page.$(`${row(task.id)} .ui-bar`))
        console.log(`  建了任务 ${task.id}：刚建好时页面上是 ${seen}${bar ? '（有进度条）' : ''}`)
      },
      delay: 0,
      after: async (page) => {
        const ctx = await context(page)
        if (ctx.taskId) await waitStatus(page, ctx.taskId, 'done')
      },
    },
    {
      name: 'm17-export-done',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await openExport(page)
        await waitStatus(page, ctx.taskId, 'done')
        const text = await page.$eval(row(ctx.taskId), (el) => el.textContent?.replace(/\s+/g, ' ').trim())
        assert(/PDF · 3 件 · 6 页/.test(text) && text.includes('跳过 1 件') && text.includes('保留到'), `行的灰字：${text}`)
        const d = await ctx.api('GET', `/api/export-tasks/${ctx.taskId}/download`)
        assert(/^https?:\/\//.test(d.url) && d.file_name.endsWith('.zip') && d.size > 0, `下载接口：${JSON.stringify({ ...d, url: '…' })}`)
        await page.click(`${row(ctx.taskId)} [data-testid=task-download]`)
        await waitToast(page, d.file_name)
        // 等交付后变更取到（没有变更）。
        await page.waitForSelector(`${row(ctx.taskId)} [data-testid=task-changes][data-count="0"]`, { timeout: 10000 })
        console.log(`  完成：${text}；下载接口返回 ${d.file_name}（${d.size} 字节）`)
      },
    },
    {
      name: 'm17-export-menu',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await openExport(page)
        await waitStatus(page, ctx.taskId, 'done')
        await openMenu(page, ctx.taskId)
        const items = await page.$$eval('[data-slot=dropdown-menu-content] [data-slot=dropdown-menu-item]', (els) => els.map((e) => e.textContent?.trim()))
        assert(items.includes('明细') && items.includes('交付后变更') && !items.some((t) => t.includes('取消')), `完成的任务的菜单：${items}`)
        const by = await page.$eval('[data-slot=dropdown-menu-label]', (el) => el.textContent?.trim())
        assert(by.includes('只导出审核通过的'), `菜单第一行应有发起人和选项：${by}`)
        console.log(`  "…"菜单：${by} ｜ ${items.join('、')}`)
      },
      after: async (page) => {
        const ctx = await context(page)
        await page.click('[data-slot=dropdown-menu-content] [data-testid=task-files]')
        await page.waitForSelector('[data-testid=task-files-dialog][data-state=ready]', { visible: true, timeout: 10000 })
        const d = await page.$eval('[data-testid=task-files-dialog]', (el) => ({ ...el.dataset }))
        assert(d.taskId === ctx.taskId && d.total === '6' && d.items === '3', `明细应 3 件 6 页：${JSON.stringify(d)}`)
        await extraShot(page, 'm17-export-files')
        await page.keyboard.press('Escape')
        await page.waitForSelector('[data-testid=task-files-dialog]', { hidden: true, timeout: 5000 })
        // 点一行也是明细。
        // 等对话框的遮罩淡出（淡出期间点击落在遮罩上）。
        await sleep(400)
        await page.click(`${row(ctx.taskId)} [data-testid=export-task-scope]`)
        await page.waitForSelector('[data-testid=task-files-dialog][data-state=ready]', { visible: true, timeout: 10000 })
        await page.keyboard.press('Escape')
        console.log('  明细：3 件 6 页（从菜单和点一行都能打开）')
      },
    },
    {
      name: 'm17-export-changed',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await openExport(page)
        await page.waitForSelector(`${row(ctx.taskId)} [data-testid=task-changes][data-count="0"]`, { timeout: 10000 })
        const it = await ctx.api('GET', `/api/archive-items/${ctx.items[0].id}`)
        const un = await ctx.api('POST', `/api/archive-items/${it.id}/unlock`, { row_version: it.row_version })
        await ctx.api('PATCH', `/api/archive-items/${it.id}`, { row_version: un.row_version, title: `${it.title}（修订）` })
        // 列表行的交付后变更最多隔 20 秒重取。
        await page.waitForSelector(`${row(ctx.taskId)} [data-testid=task-changes][data-count="1"]`, { timeout: 40000 })
        const t = await page.$eval(`${row(ctx.taskId)} [data-testid=task-changes]`, (el) => ({ text: el.textContent?.trim(), warn: el.className.includes('text-warn') }))
        assert(t.text === '交付后有 1 件变更' && t.warn, `应是橙色的"交付后有 1 件变更"：${JSON.stringify(t)}`)
        console.log(`  改了一件的题名 → 行里出现：${t.text}`)
      },
      after: async (page) => {
        const ctx = await context(page)
        await page.click(`${row(ctx.taskId)} [data-testid=task-changes]`)
        await page.waitForSelector('[data-testid=task-changes-dialog][data-state=ready]', { visible: true, timeout: 10000 })
        await page.waitForSelector('[data-testid=task-change-item]', { timeout: 10000 })
        const items = await page.$$eval('[data-testid=task-change-item]', (els) => els.map((e) => e.dataset.reasons))
        assert(items.length === 1 && items[0].includes('item_changed'), `应列出 1 件著录变了：${items}`)
        await extraShot(page, 'm17-export-changes')
        await page.click('[data-testid=task-changes-resubmit]')
        await page.waitForSelector('[data-testid=export-new][data-mode=resubmit]', { visible: true, timeout: 5000 })
        const p = await waitPrecheck(page)
        // 改题名时解锁了：项目要求锁定时这一件不就绪，否则就绪。
        assert(p.itemCount === '1', `补交的范围应是 1 件：${JSON.stringify(p)}`)
        await extraShot(page, 'm17-export-resubmit')
        await page.click('[data-testid=export-new-cancel]')
        await page.waitForSelector('[data-testid=export-new]', { hidden: true, timeout: 5000 })
        console.log(`  交付后变更：1 件（${items[0]}）；"只补交有变更的 1 件"→ 补交面板，预检 ${p.itemCount} 件、就绪 ${p.readyItems} 件`)
      },
    },
    {
      name: 'm17-export-cancel',
      user: admin,
      path: '/export',
      waitFor: '[data-testid=export-page]',
      prepare: async (page) => {
        const ctx = await openExport(page)
        const body = { scope_type: 'item', scope_ids: [ctx.items[1].id, ctx.items[2].id], export_format: 'images', only_approved: true, only_ready: false }
        let canceled = null
        let how = ''
        for (let i = 0; i < 5 && !canceled; i++) {
          const t = await ctx.api('POST', `/api/projects/${ctx.pid}/export-tasks`, body)
          // 页面上来得及就点行里的"取消"（确认框），来不及（任务几百毫秒就做完）用接口。
          try {
            await page.waitForSelector(`${row(t.id)} [data-testid=task-cancel]`, { timeout: 1500 })
            await page.click(`${row(t.id)} [data-testid=task-cancel]`)
            await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 2000 })
            if (i === 0) await extraShot(page, 'm17-export-cancel-confirm')
            const buttons = await page.$$('[role=alertdialog] button')
            await buttons[buttons.length - 1].click()
            await page.waitForSelector('[role=alertdialog]', { hidden: true, timeout: 8000 })
            how = '页面'
          } catch {
            await page.keyboard.press('Escape')
            await ctx.api('POST', `/api/export-tasks/${t.id}/cancel`, undefined, { allow: [409] })
            how = '接口'
          }
          const now = await ctx.api('GET', `/api/export-tasks/${t.id}`)
          if (now.status === 'canceled') canceled = t
        }
        assert(canceled, '试了 5 次都没赶在任务做完之前取消')
        await page.waitForSelector(`${row(canceled.id)}[data-status=canceled]:not([data-cleaning-up])`, { timeout: 30000 })
        const text = await page.$eval(`${row(canceled.id)} [data-testid=export-task-status]`, (el) => el.textContent?.trim())
        assert(text === '已取消', `状态应写"已取消"：${text}`)
        assert(!(await page.$(`${row(canceled.id)} [data-testid=task-download]`)), '取消的任务不该有下载')
        await openMenu(page, canceled.id)
        ctx.canceledId = canceled.id
        console.log(`  取消（经${how}）：任务 ${canceled.id} 显示"${text}"`)
      },
      after: async (page) => {
        try {
          const ctx = await context(page)
          await page.click('[data-slot=dropdown-menu-content] [data-testid=task-reexport]')
          await page.waitForSelector('[data-testid=export-new][data-mode=item]', { visible: true, timeout: 5000 })
          const n = await page.$eval('[data-testid=scope-entries]', (el) => el.dataset.count)
          const fmt = await page.$eval('[data-testid=export-format][data-selected=true]', (el) => el.dataset.value)
          assert(n === '2' && fmt === 'images', `应带着原来的 2 件和原图包：${n} ${fmt}`)
          const p = await waitPrecheck(page)
          assert(p.readyItems === '2', `2 件都就绪：${JSON.stringify(p)}`)
          await extraShot(page, 'm17-export-reexport')
          const task = await submitPanel(page)
          await waitStatus(page, task.id, 'done')
          const text = await page.$eval(row(task.id), (el) => el.textContent?.replace(/\s+/g, ' ').trim())
          assert(/原图包 · 2 件 · 4 页/.test(text), `重新导出的行：${text}`)
          await extraShot(page, 'm17-export-list')
          console.log(`  按原来的范围重新导出：面板带着 2 件、原图包 → 新任务完成（${text.slice(0, 60)}…）`)
        } finally {
          await cleanup()
        }
      },
    },
  ],
}
