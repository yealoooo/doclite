// 修图两个截图脚本（m12-image-edit、m12-image-batch）共用的东西：页面之外调接口、传样本、壳模式的页面、页面上的操作。
// 修图的桥命令走 devshell 的真实现（wails-mock.mjs 的 installImageOpsBridge）：合成、检测、预览、保存、批量都是客户端的 Go
// 代码，上传真的发到 server。

import { createHash } from 'node:crypto'

import { makeScanPage } from './scan-pages.mjs'
import { makeBwPage, makeSkewedPage } from './skewed-page.mjs'
import { ALL_CAPABILITIES, installImageOpsBridge, installWailsMock, useShellSession } from './wails-mock.mjs'

export const admin = process.env.INIT_ADMIN_USERNAME ?? 'admin'
export const adminPassword = process.env.INIT_ADMIN_PASSWORD ?? 'change-me-now'
export const demoPassword = process.env.DEMO_PASSWORD ?? 'demo123456'
export const PROJECT = 'DEMO-A'
export const SCANNER = 'demo_scanner'
export const MANAGER = 'demo_manager'
export const REV = 'demo_reviewer'
export const IDLE = 'networkidle2'
const SERVER = 'http://127.0.0.1:9080'

function arg(name, fallback) {
  const i = process.argv.indexOf(name)
  return i > 0 ? process.argv[i + 1] : fallback
}

// 目录由 screenshots.mjs 在开跑前建（它用清单的 out）；这里不建：m2-review 只借用这个文件里的操作，不该多出一个空目录。
export const OUT = arg('--out', '../docs/screenshots/m17')
export const BASE = arg('--base', process.env.DOCLITE_WEB ?? 'http://127.0.0.1:5173').replace(/\/$/, '')
export const ONLY = (() => {
  const v = arg('--only', null)
  return v ? new Set(v.split(',')) : null
})()

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

export function assert(cond, message) {
  if (!cond) throw new Error(`断言失败：${message}`)
}

export function stamp() {
  return new Date().toISOString().replace(/[-:T]/g, '').slice(0, 14)
}

// ---------- 页面之外调接口 ----------

export async function login(username, password) {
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

/** 一张扫歪了、带黑边的彩色页（JPEG）：自动纠斜、去黑边测得出东西。seal：右下角盖一个红章（M19-6，服务端找得到）。 */
export function skewedBytes(seed, angle = -3, { seal = false } = {}) {
  const p = makeSkewedPage({ seed, angle, seal })
  return { data: p.jpeg, cover: p.cover, type: 'image/jpeg', ext: 'jpg' }
}

/** 一张端正、没有黑边的页（PNG）：自动的按钮在它上面没有可做的。 */
export function cleanBytes(seed, pageNo) {
  const p = makeScanPage({ seed, pageNo })
  return { data: Buffer.from(p.png), cover: Buffer.from(p.cover), type: 'image/png', ext: 'png' }
}

/** 一张端正的彩色页：红头（红色的标题和一道红线），右下角有一个红色的圆章（PNG）：印章增强在它上面看得出变化，M19-6 起只加深章、红头不变。 */
export function sealBytes(seed, pageNo) {
  const p = makeScanPage({ seed, pageNo, color: true })
  return { data: Buffer.from(p.png), cover: Buffer.from(p.cover), type: 'image/png', ext: 'png' }
}

/** 一张 1 位黑白的页（PNG，没有封面）。 */
export function bwBytes(seed) {
  return { data: makeBwPage({ seed }).png, cover: null, type: 'image/png', ext: 'png' }
}

export async function uploadPage(call, folderId, name, bytes) {
  const form = new FormData()
  form.append('file_name', name)
  if (bytes.cover) form.append('cover', new Blob([bytes.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([bytes.data], { type: bytes.type }), `page.${bytes.ext}`)
  return call('POST', `/api/folders/${folderId}/files`, form)
}

/** 页面之外修一页（像另一台客户端）：发一张图当修好的结果。 */
export async function editPage(call, fileId, expected, settings, bytes) {
  const form = new FormData()
  form.append('expected_version_no', String(expected))
  form.append('edit_ops', JSON.stringify({ engine: 'doclite-client/1', settings }))
  form.append('content_sha256', createHash('sha256').update(bytes.data).digest('hex'))
  if (bytes.cover) form.append('cover', new Blob([bytes.cover], { type: 'image/jpeg' }), 'cover.jpg')
  form.append('file', new Blob([bytes.data], { type: bytes.type }), `v.${bytes.ext}`)
  return call('POST', `/api/files/${fileId}/edit`, form)
}

/** 登录几个账号、找到 DEMO-A 和可分配的审核人。 */
export async function baseContext() {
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
  return { project, admin: adminApi, [SCANNER]: scanner, [MANAGER]: mgr, [REV]: rev, scanner, mgr, rev, reviewer: r }
}

export async function snapshotsOf(ctx, fileId) {
  return (await ctx.admin('GET', `/api/files/${fileId}/snapshots`)).snapshots
}

export async function childrenOf(ctx, folderId) {
  return ctx.admin('GET', `/api/folders/${folderId}/children`)
}

// ---------- 壳模式的页面 ----------

/**
 * 壳模式的页面：用 user 的会话，装上桥的模拟，修图的命令转给 devshell 的真实现。capabilities 可以去掉 imageops（旧客户端）。
 * seals（M19-6）：给了就不问 devshell，imageops_seals 直接回它（模拟服务器上找印章用不了），照样记进 opsCalls。
 * noFlows（M20-1）：模拟旧服务器，处理流程的接口 404。
 */
export async function shellInit(page, ctx, user, { capabilities = ALL_CAPABILITIES, seals = null, noFlows = false } = {}) {
  await useShellSession(page, BASE, ctx[user].cookie())
  await installWailsMock(page, { serverUrl: SERVER, capabilities })
  await installImageOpsBridge(page)
  if (noFlows) {
    // 旧服务器（M20-1 之前）：没有处理流程的接口，GET /api/image-flows 是 404。
    await page.evaluateOnNewDocument(() => {
      const orig = window.__shell.commands.api_fetch
      window.__shell.commands.api_fetch = async (args) =>
        args.req.path.startsWith('/api/image-flows')
          ? { status: 404, headers: { 'content-type': 'application/json' }, body: JSON.stringify({ code: 'not_found', message: '接口不存在' }) }
          : orig(args)
    })
  }
  if (seals) {
    await page.evaluateOnNewDocument((answer) => {
      window.__shell.commands.imageops_seals = async (args) => {
        window.__shell.opsCalls.push({ cmd: 'imageops_seals', args, result: answer })
        return answer
      }
    }, seals)
  }
}

export async function click(page, sel) {
  await page.waitForSelector(sel, { visible: true, timeout: 10000 })
  await page.click(sel)
}

export function text(page, sel) {
  return page.evaluate((s) => document.querySelector(s)?.textContent.replace(/\s+/g, ' ').trim() ?? null, sel)
}

/** 最近的 toast 的字。 */
export function toasts(page) {
  return page.evaluate(() => [...document.querySelectorAll('[data-sonner-toast]')].map((el) => el.textContent.replace(/\s+/g, ' ').trim()))
}

export async function waitToast(page, part, timeout = 8000) {
  await page.waitForFunction((p) => [...document.querySelectorAll('[data-sonner-toast]')].some((el) => el.textContent.includes(p)), { timeout, polling: 50 }, part)
}

export async function confirmAlert(page, label) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  const ok = await page.evaluateHandle((t) => [...document.querySelectorAll('[role=alertdialog] button')].find((b) => b.textContent.trim() === t), label)
  assert(ok.asElement(), `确认框里没有按钮「${label}」`)
  await ok.asElement().click()
  await page.waitForFunction(() => !document.querySelector('[role=alertdialog]') && document.body.style.pointerEvents !== 'none', { timeout: 10000 })
  await sleep(150)
}

export async function alertText(page) {
  await page.waitForSelector('[role=alertdialog]', { visible: true, timeout: 5000 })
  await sleep(250)
  return page.$eval('[role=alertdialog]', (el) => el.textContent.replace(/\s+/g, ' ').trim())
}

/** 等画布上的预览是最新的（没有在算的）。 */
export async function waitCanvas(page, timeout = 20000) {
  await page.waitForFunction(
    () => {
      const el = document.querySelector('[data-testid=edit-canvas]')
      const panel = document.querySelector('[data-testid=ops-panel]')
      return el && el.dataset.state === 'ready' && el.dataset.preview === 'ready' && panel?.dataset.busy !== 'true' && !!el.querySelector('[data-testid=edit-preview-img]')
    },
    { timeout, polling: 50 },
  )
  await sleep(200)
}

/** 点一个动作按钮，等预览算完。 */
export async function act(page, op) {
  await click(page, `[data-testid=op-btn][data-op=${op}]`)
  await sleep(80)
  await waitCanvas(page)
}

/** "本次操作"的各行：{type, text, status}。 */
export function opRows(page) {
  return page.evaluate(() =>
    [...document.querySelectorAll('[data-testid=op-row]')].map((el) => ({
      type: el.dataset.type,
      status: el.dataset.status ?? null,
      label: el.querySelector('span').textContent.trim(),
      caution: el.querySelector('[data-testid=op-caution]')?.textContent.trim() ?? null,
      note: el.querySelector('[data-testid=op-nothing]')?.textContent.trim() ?? null,
      value: el.querySelector('[data-testid=op-value]')?.textContent.trim() ?? null,
      on: [...el.querySelectorAll('.ui-seg button.on')].map((b) => b.textContent.trim()),
    })),
  )
}

/** 画布现在的状态。 */
export function canvasData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=edit-canvas]')
    const img = el?.querySelector('[data-testid=edit-preview-img]')
    return { ...(el?.dataset ?? {}), src: img?.getAttribute('src') ?? null, w: img?.naturalWidth ?? 0, h: img?.naturalHeight ?? 0 }
  })
}

/** 把现在的预览图的像素记在页面里（键 key），之后用 pixelsChanged 和别的比。 */
export function keepPreview(page, key) {
  return page.evaluate(async (k) => {
    const img = document.querySelector('[data-testid=edit-preview-img]')
    await img.decode().catch(() => {})
    const c = document.createElement('canvas')
    c.width = img.naturalWidth
    c.height = img.naturalHeight
    const g = c.getContext('2d')
    g.drawImage(img, 0, 0)
    ;(window.__px ??= {})[k] = g.getImageData(0, 0, c.width, c.height)
  }, key)
}

/** 两张记下的预览图有几个像素不一样（任一通道差超过 8）；尺寸不同时为 -1。 */
export function pixelsChanged(page, a, b) {
  return page.evaluate(
    (ka, kb) => {
      const x = window.__px[ka]
      const y = window.__px[kb]
      if (x.width !== y.width || x.height !== y.height) return -1
      let n = 0
      for (let i = 0; i < x.data.length; i += 4) {
        if (Math.abs(x.data[i] - y.data[i]) > 8 || Math.abs(x.data[i + 1] - y.data[i + 1]) > 8 || Math.abs(x.data[i + 2] - y.data[i + 2]) > 8) n++
      }
      return n
    },
    a,
    b,
  )
}

/** 两张记下的预览图在一块地方（按图的宽高的比例 {x0, y0, x1, y1}）有几个像素不一样（同 pixelsChanged）；尺寸不同时为 -1。 */
export function pixelsChangedIn(page, a, b, area) {
  return page.evaluate(
    (ka, kb, r) => {
      const x = window.__px[ka]
      const y = window.__px[kb]
      if (x.width !== y.width || x.height !== y.height) return -1
      let n = 0
      for (let py = Math.floor(r.y0 * x.height); py < Math.ceil(r.y1 * x.height); py++) {
        for (let px = Math.floor(r.x0 * x.width); px < Math.ceil(r.x1 * x.width); px++) {
          const i = (py * x.width + px) * 4
          if (Math.abs(x.data[i] - y.data[i]) > 8 || Math.abs(x.data[i + 1] - y.data[i + 1]) > 8 || Math.abs(x.data[i + 2] - y.data[i + 2]) > 8) n++
        }
      }
      return n
    },
    a,
    b,
    area,
  )
}

/** 动作按钮的状态：{label: {disabled, title}}（title 是说明气泡的字，读的时候鼠标不要停在按钮上）。 */
export function opButtons(page) {
  return page.$$eval('[data-testid=op-btn]', (els) => Object.fromEntries(els.map((b) => [b.dataset.op, { label: b.textContent.trim(), disabled: b.disabled, title: b.getAttribute('title') }])))
}

/** 鼠标停在 sel 上，等说明气泡（lib/title-tips.ts，原生 title 换成的气泡）出来，返回它的字；之后鼠标移开。 */
export async function hoverTip(page, sel) {
  const el = await page.waitForSelector(sel, { visible: true, timeout: 10000 })
  const b = await el.boundingBox()
  await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2)
  try {
    await page.waitForFunction(() => document.querySelector('body > [role=tooltip]:not(.hidden)'), { timeout: 3000, polling: 50 })
    return await page.$eval('body > [role=tooltip]', (t) => t.textContent.trim())
  } catch {
    return null
  } finally {
    await page.mouse.move(2, 2)
    await sleep(100)
  }
}

/** 拖滑杆到某个值（设值并发 input、change，同真的拖一次）。 */
export async function setSlider(page, kind, value) {
  await page.evaluate(
    (k, v) => {
      const el = document.querySelector(`[data-testid=op-slider][data-kind=${k}]`)
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, String(v))
      el.dispatchEvent(new Event('input', { bubbles: true }))
      el.dispatchEvent(new Event('change', { bubbles: true }))
    },
    kind,
    value,
  )
  await sleep(350)
  await waitCanvas(page)
}

/** 在大图上从 (fx0, fy0) 拖到 (fx1, fy1)（按图的宽高的比例）。 */
export async function dragOnImage(page, fx0, fy0, fx1, fy1) {
  const r = await page.$eval('[data-testid=edit-preview-img]', (el) => {
    const b = el.getBoundingClientRect()
    return { x: b.left, y: b.top, w: b.width, h: b.height }
  })
  await page.mouse.move(r.x + r.w * fx0, r.y + r.h * fy0)
  await page.mouse.down()
  await page.mouse.move(r.x + r.w * (fx0 + fx1) / 2, r.y + r.h * (fy0 + fy1) / 2, { steps: 4 })
  await page.mouse.move(r.x + r.w * fx1, r.y + r.h * fy1, { steps: 4 })
  await page.mouse.up()
  await sleep(150)
}

/** 页面里调过的修图命令（devshell 的真实现）：{cmd, args, result | error}。 */
/** 页面收到的壳的事件（devshell 推过来的）里名字是 name 的那些的数据。 */
export function opsEvents(page, name) {
  return page.evaluate((n) => (window.__shell?.opsEvents ?? []).filter((e) => e.name === n).map((e) => e.data), name)
}

export function opsCalls(page, cmd) {
  return page.evaluate((c) => (window.__shell?.opsCalls ?? []).filter((x) => x.cmd === c).map((x) => ({ args: x.args, result: x.result ?? null, error: x.error ?? null })), cmd)
}

// ---------- 清理背景（M23-2） ----------

/** 清理背景一次加上的几步（按先后）和行上的名字。 */
export const CLEAN_STEPS = [
  ['orient', '自动摆正'],
  ['deskew', '自动纠斜'],
  ['crop_auto', '去黑边'],
  ['holes', '去装订孔'],
  ['spine', '去书脊阴影'],
  ['despeckle', '去噪'],
  ['whiten', '去底色'],
]
export const CLEAN_LABEL = Object.fromEntries(CLEAN_STEPS)
/** 清理背景的按钮（M20-1 起是预置的那个流程按钮）。 */
export const CLEAN_BTN = '[data-testid=ops-flow][data-preset=true]'
/** 清理背景按钮的说明气泡。 */
export const CLEAN_TIP = `一次做：${CLEAN_STEPS.map(([, l]) => l).join('、')}\n测不出的跳过；每一步记一行，可以删、改`

/** 自动的操作这一页测不出时提示的原因（同 lib/imageedit.ts 的 nothingText）。 */
export function nothingReason(type, value) {
  switch (type) {
    case 'orient':
      return value === null ? '测不出这一页的方向' : '方向已经是正的'
    case 'deskew':
      return value === null ? '测不出倾斜' : '已经是正的'
    case 'crop_auto':
      return '没找到黑边'
    case 'holes':
      return '没找到装订孔'
    case 'spine':
      return '这一页没找到书脊阴影'
    default:
      return '没有可做的'
  }
}

/**
 * 编辑器的提示（含 part 的那一条）是不是在大图区域的底部中间（M23-4）：提示和左上角的 ✕ 整个在区域里，左右居中，
 * 底边离区域底边至少 40（让开缩放条），在缩略图条上面（/image）。区域比提示窄时提示收窄，也要整个在区域里。
 */
export async function noteInCanvas(page, part) {
  const r = await page.evaluate((p) => {
    const box = (el) => {
      if (!el) return null
      const b = el.getBoundingClientRect()
      return { l: Math.round(b.left), t: Math.round(b.top), r: Math.round(b.right), b: Math.round(b.bottom) }
    }
    const t = [...document.querySelectorAll('[data-sonner-toast]')].find((el) => el.textContent.includes(p))
    return {
      toast: box(t),
      close: box(t?.querySelector('[data-close-button]')),
      canvas: box(document.querySelector('[data-testid=edit-canvas]')),
      strip: box(document.querySelector('[data-testid=film-strip]')),
    }
  }, part)
  const { toast: t, close: x, canvas: c, strip: s } = r
  const inside = (b) => b.l >= c.l && b.r <= c.r && b.t >= c.t && b.b <= c.b
  const ok =
    !!t && !!c && inside(t) && (!x || inside(x)) && Math.abs(t.l + t.r - c.l - c.r) <= 4 && c.b - t.b >= 40 && (!s || t.b <= s.t)
  return { ok, ...r }
}

/** 点"清理背景"，等它记完、预览算完，返回这次的提示（新出来的那一条，"清理背景："开头）。 */
export async function clickClean(page) {
  await page.evaluate(() => document.querySelectorAll('[data-sonner-toast]').forEach((el) => el.setAttribute('data-seen', '1')))
  await click(page, CLEAN_BTN)
  await page.waitForFunction(() => [...document.querySelectorAll('[data-sonner-toast]:not([data-seen])')].some((el) => el.textContent.includes('清理背景：')), { timeout: 30000, polling: 50 })
  await sleep(80)
  await waitCanvas(page)
  return page.evaluate(() => [...document.querySelectorAll('[data-sonner-toast]:not([data-seen])')].map((el) => el.textContent.replace(/\s+/g, ' ').trim()).find((t) => t.includes('清理背景：')))
}

// ---------- 处理流程（M20-1） ----------

/** 操作栏上的流程按钮：[{name, preset, wide, title}]（按显示的先后）。 */
export function flowButtons(page) {
  return page.$$eval('[data-testid=ops-flow]', (els) =>
    els.map((b) => ({ name: b.dataset.name, preset: b.dataset.preset === 'true', wide: b.classList.contains('col-span-2'), disabled: b.disabled, title: b.getAttribute('title') })),
  )
}

/** 点一个流程按钮，等它记完、预览算完，返回这次的提示（"<名字>："开头的新的那一条）。 */
export async function clickFlow(page, name) {
  await page.evaluate(() => document.querySelectorAll('[data-sonner-toast]').forEach((el) => el.setAttribute('data-seen', '1')))
  await click(page, `[data-testid=ops-flow][data-name="${name}"]`)
  await page.waitForFunction((n) => [...document.querySelectorAll('[data-sonner-toast]:not([data-seen])')].some((el) => el.textContent.includes(`${n}：`)), { timeout: 30000, polling: 50 }, name)
  await sleep(80)
  await waitCanvas(page)
  return page.evaluate((n) => [...document.querySelectorAll('[data-sonner-toast]:not([data-seen])')].map((el) => el.textContent.replace(/\s+/g, ' ').trim()).find((t) => t.includes(`${n}：`)), name)
}

/** 删掉名字以 prefix 开头的流程（截图脚本建的；预置的不动）。 */
export async function dropFlows(ctx, prefix) {
  const list = await ctx.admin('GET', '/api/image-flows')
  for (const f of list.items.filter((x) => !x.is_preset && x.flow_name.startsWith(prefix))) await ctx.admin('DELETE', `/api/image-flows/${f.id}`, undefined, { allow: [404] })
}
