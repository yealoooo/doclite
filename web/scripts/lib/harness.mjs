// 冒烟脚本（scripts/shots/*.mjs）和 seed 共用的助手，只有这一份：断言、等条件、时间戳、接口客户端、上传、登录、等提示，
// 以及给每个冒烟脚本的上下文 `t`（scripts/smoke.mjs 建，见 createSmoke）。
//
// 写法约定（CLAUDE.md"测试"）：
// - 选元素用 data-testid 和 data-* 状态，不按界面上的字找；非比文字不可时从源码常量取（web/src 里没有别的 import 的 .ts，
//   Node 能直接 import，例如 `../../src/lib/reject-reasons.ts`），不手抄；
// - 不用固定的 sleep：页面上用 waitForSelector / waitForFunction 等状态，页面之外用 waitFor 轮询接口。

import { mkdirSync } from 'node:fs'
import path from 'node:path'

import { makeScanPage } from './scan-pages.mjs'
import { makeSkewedPage } from './skewed-page.mjs'
import { installImageOpsBridge, installWailsMock, shellOrigin, useShellSession } from './wails-mock.mjs'

export const ADMIN = process.env.INIT_ADMIN_USERNAME ?? 'admin'
export const ADMIN_PASSWORD = process.env.INIT_ADMIN_PASSWORD ?? 'change-me-now'
export const DEMO_PASSWORD = process.env.DEMO_PASSWORD ?? 'demo123456'
/** npm run seed 建的项目（冒烟脚本都在它里面建自己的文件夹）。 */
export const PROJECT = 'DEMO-A'

export function assert(cond, message) {
  if (!cond) throw new Error(`断言失败：${message}`)
}

/** 时间戳（文件夹名、编码里用）：20261209153012。 */
export function stamp() {
  return new Date().toISOString().replace(/[-:T]/g, '').slice(0, 14)
}

/** 页面之外等一个条件：每 interval 毫秒调一次 fn，返回真值时返回它；超时抛错（带最后一次的值）。 */
export async function waitFor(fn, { timeout = 15000, interval = 100, what = '条件' } = {}) {
  const t0 = Date.now()
  let last
  for (;;) {
    last = await fn()
    if (last) return last
    if (Date.now() - t0 > timeout) throw new Error(`等${what}超时（${timeout} ms），最后一次：${JSON.stringify(last)?.slice(0, 300)}`)
    await new Promise((r) => setTimeout(r, interval))
  }
}

// ---------- 接口 ----------

/**
 * 登录一个账号，返回 `call(method, path, body?, {allow?})`：body 是对象（JSON）或 FormData；状态码在 allow 里的错误不抛，
 * 返回 `{status, code, message, details}`。`call.cookie()` 是会话 Cookie（`name=value`），`call.username` 是登录名。
 */
export async function apiLogin(origin, username, password) {
  let cookie = ''
  const call = async (method, p, body, { allow = [] } = {}) => {
    const form = body instanceof FormData
    const res = await fetch(origin + p, {
      method,
      headers: {
        Accept: 'application/json',
        ...(body !== undefined && !form ? { 'Content-Type': 'application/json' } : {}),
        ...(cookie ? { Cookie: cookie } : {}),
      },
      body: body === undefined ? undefined : form ? body : JSON.stringify(body),
    })
    const sc = res.headers.get('set-cookie')
    if (sc) cookie = sc.split(';')[0]
    const text = await res.text()
    const data = text ? JSON.parse(text) : undefined
    if (!res.ok && !allow.includes(res.status)) throw new Error(`${username}: ${method} ${p} → ${res.status} ${data?.code}: ${data?.message}`)
    return !res.ok ? { status: res.status, ...data } : data
  }
  await call('POST', '/api/auth/login', { username, password })
  call.cookie = () => cookie
  call.username = username
  return call
}

/** 一页合成的 A4 扫描页（PNG + 客户端规格的封面）：{data, cover, type}。opts 同 makeScanPage（dpi、color）。 */
export function scanBytes(seed, pageNo = 1, opts = {}) {
  const p = makeScanPage({ seed, pageNo, ...opts })
  return { data: Buffer.from(p.png), cover: Buffer.from(p.cover), type: 'image/png' }
}

/** 一张扫歪了、带黑边、发黄的彩色页（JPEG）：自动纠斜、去黑边测得出东西。 */
export function skewedBytes(seed, angle = -3) {
  const p = makeSkewedPage({ seed, angle })
  return { data: p.jpeg, cover: p.cover, type: 'image/jpeg' }
}

function imageForm(name, bytes) {
  const form = new FormData()
  form.append('file_name', name)
  if (bytes.cover) form.append('cover', new Blob([bytes.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([bytes.data], { type: bytes.type }), name)
  return form
}

/** 往文件夹里传一页（同客户端上传的字段），返回入库结果。 */
export function uploadPage(call, folderId, name, bytes) {
  return call('POST', `/api/folders/${folderId}/files`, imageForm(name, bytes))
}

/** 重扫一页（同客户端重扫的字段），返回结果。 */
export function rescanPage(call, fileId, name, bytes) {
  return call('POST', `/api/files/${fileId}/rescan`, imageForm(name, bytes))
}

/** 一个文件的各版本（快照），从旧到新。 */
export async function snapshotsOf(call, fileId) {
  return (await call('GET', `/api/files/${fileId}/snapshots`)).snapshots
}

/**
 * 页面之外调 devshell 的修图桥（和页面里的桥是同一个实现，用 call 那个账号的会话），例如像编辑器的"完成"一样
 * `imageops_save` 存一版。
 */
export async function devshellInvoke(base, call, cmd, args) {
  const res = await fetch(`${base}/__devshell/invoke`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Cookie: call.cookie() },
    body: JSON.stringify({ cmd, args }),
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(`devshell ${cmd} → ${res.status} ${data?.code ?? ''} ${data?.message ?? ''}`)
  return data
}

// ---------- 页面 ----------

/** 经登录页登录（浏览器的普通页面）。 */
export async function login(page, origin, username, password) {
  await page.goto(`${origin}/login`, { waitUntil: 'domcontentloaded' })
  await page.waitForSelector('#username')
  await page.type('#username', username)
  await page.type('#password', password)
  await Promise.all([
    page.waitForFunction(() => !location.pathname.startsWith('/login'), { timeout: 15000 }),
    page.click('[data-testid=login-submit]'),
  ])
}

/** 等一条提示（sonner）出来：part 给了时要含它（从源码常量拼），type 给了时要是这一种（success、error、info……）。 */
export async function waitToast(page, { part = '', type = null, timeout = 10000 } = {}) {
  await page.waitForFunction(
    (p, ty) => [...document.querySelectorAll('[data-sonner-toast]')].some((el) => (!ty || el.dataset.type === ty) && el.textContent.includes(p)),
    { timeout, polling: 50 },
    part,
    type,
  )
}

/** 打开地址，等 selector 出来（页面常开实时连接，不等网络空闲）。 */
export async function open(page, url, selector, timeout = 20000) {
  await page.goto(url, { waitUntil: 'domcontentloaded' })
  if (selector) await page.waitForSelector(selector, { timeout })
}

/** 点一个元素（等它看得见）。列表刚好重新渲染、元素换了一个（detached）时重新找一次再点。 */
export async function click(page, selector, opts = {}) {
  for (let i = 0; ; i++) {
    await page.waitForSelector(selector, { visible: true, timeout: opts.timeout ?? 10000 })
    try {
      return await page.click(selector, opts)
    } catch (e) {
      if (i >= 2 || !/detached|not clickable|no node/i.test(e.message)) throw e
    }
  }
}

/** 打开文件目录的一个文件夹（壳模式或浏览器），等列表和实时通道好了、这个文件在。 */
export async function openFolder(page, origin, folderId, fileId) {
  await open(page, `${origin}/files?folder=${folderId}`, '[data-testid=files-page][data-list=ready][data-stream=open]')
  if (fileId) await page.waitForSelector(`[data-testid=file-cell][data-file-id="${fileId}"]`, { timeout: 20000 })
}

/** 确认框（alertdialog）里点最后一个按钮（确认），等它关掉。 */
export async function confirmAlert(page) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  const buttons = await page.$$('[role=alertdialog] button')
  await buttons[buttons.length - 1].click()
  await page.waitForFunction(() => !document.querySelector('[role=alertdialog]') && document.body.style.pointerEvents !== 'none', { timeout: 10000 })
}

/** 页面里调过的修图命令（devshell 的真实现）：[{cmd, args, result, error}]。 */
export function opsCalls(page, cmd) {
  return page.evaluate((c) => (window.__shell?.opsCalls ?? []).filter((x) => x.cmd === c).map((x) => ({ args: x.args, result: x.result ?? null, error: x.error ?? null })), cmd)
}

// ---------- 冒烟脚本的上下文 ----------

/**
 * 给一个冒烟脚本的上下文 t（scripts/smoke.mjs 调用）：
 * - t.base：入口（devshell，/api 经它转给 vite 再转给 server）；t.shellBase：壳模式的地址；
 * - t.api(用户)：这个账号的接口客户端（登录一次，缓存）；t.project：DEMO-A；
 * - t.page(用户)：新的浏览器上下文，经登录页登录（浏览器的普通页面）；
 * - t.shellPage(用户, {init, arg})：新的浏览器上下文，壳模式（会话 Cookie、Wails 桥的模拟、修图桥转给 devshell），
 *   init(arg) 在页面里补充或覆盖 window.__shell.commands；打开地址用 t.shellBase；
 * - t.step(名字, fn)：一步，打印 ✓ 和耗时，失败抛出（脚本就此失败）；
 * - t.shot(page, 名字)：截一张图到输出目录（不提交，给人看）；
 * - t.defer(fn)：脚本结束时（成功、失败都）执行的清理，后登记的先执行。
 */
export function createSmoke({ browser, base, out, name }) {
  const apis = new Map()
  const contexts = []
  const pages = []
  const cleanups = []
  const passwordOf = (user) => (user === ADMIN ? ADMIN_PASSWORD : DEMO_PASSWORD)
  const t = {
    base,
    shellBase: shellOrigin(base),
    out,
    project: null,
    api(user) {
      if (!apis.has(user)) apis.set(user, apiLogin(base, user, passwordOf(user)))
      return apis.get(user)
    },
    async page(user) {
      const ctx = await browser.createBrowserContext()
      contexts.push(ctx)
      const page = await ctx.newPage()
      pages.push(page)
      await login(page, base, user, passwordOf(user))
      return page
    },
    async shellPage(user, { init = null, arg = undefined } = {}) {
      const ctx = await browser.createBrowserContext()
      contexts.push(ctx)
      const page = await ctx.newPage()
      pages.push(page)
      await useShellSession(page, base, (await t.api(user)).cookie())
      await installWailsMock(page, { serverUrl: base }, init, arg)
      await installImageOpsBridge(page)
      return page
    },
    async step(title, fn) {
      const t0 = Date.now()
      const r = await fn()
      console.log(`  ✓ ${title}（${((Date.now() - t0) / 1000).toFixed(1)} s）`)
      return r
    },
    async shot(page, shotName) {
      mkdirSync(out, { recursive: true })
      await page.screenshot({ path: path.join(out, `${name}-${shotName}.png`) })
    },
    defer(fn) {
      cleanups.push(fn)
    },
    /** 失败时（runner 调）：每个开着的页面截一张 failed-<n>，看出错时的样子。 */
    async failShots() {
      for (const [i, p] of pages.entries()) await t.shot(p, `failed-${i + 1}`).catch(() => {})
    },
    /** 脚本结束（runner 调）：执行清理，关掉浏览器上下文。 */
    async close() {
      for (const fn of cleanups.reverse()) {
        try {
          await fn()
        } catch (e) {
          console.warn(`  清理出错：${e.message}`)
        }
      }
      for (const c of contexts) await c.close().catch(() => {})
    },
  }
  return t
}

/** 找到 DEMO-A（t.project）；没有就是没跑 npm run seed。 */
export async function findProject(t) {
  const admin = await t.api(ADMIN)
  const p = (await admin('GET', '/api/projects')).find((x) => x.project_code === PROJECT)
  assert(p, `找不到项目 ${PROJECT}，先跑 npm run seed`)
  t.project = p
  return p
}
