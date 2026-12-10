// 冒烟：修图一条主路（原 m12-image-edit 的主流程）。demo_scanner 在壳模式里（修图命令经 devshell 走客户端的真实现：合成、
// 检测、预览、保存，上传真的发到 server）：
// 1. 接口传两页扫歪了、带黑边的页（P_01、P_02）；
// 2. /files 右键 P_01 →"修图…"原地进编辑器 → 自动纠斜、去黑边各记一行（两个按钮变蓝；停在按钮上弹出说明气泡）→ 完成：server 上出 v2（edit，参数是合成的），
//    保存进度是壳发的事件；再打开是 v2、操作是空的；
// 3. P_02 点"清理背景"（预置的流程按钮）：一次记下测得出的几步 → 完成：v2 的处理记录和记下的行一一对应。

import { ADMIN, assert, click, openFolder, opsCalls, skewedBytes, snapshotsOf, stamp, uploadPage } from '../lib/harness.mjs'
import { resetDevshellBridge } from '../lib/wails-mock.mjs'

const SCANNER = 'demo_scanner'

/** 等编辑器打开这一页、预览算完（没有在算的）。 */
async function waitEditor(page, fileId) {
  await page.waitForFunction(
    (fid) => {
      const ed = document.querySelector('[data-testid=image-editor]')
      const canvas = document.querySelector('[data-testid=edit-canvas]')
      const panel = document.querySelector('[data-testid=ops-panel]')
      return (
        ed?.dataset.fileId === fid &&
        canvas?.dataset.state === 'ready' &&
        canvas.dataset.preview === 'ready' &&
        panel?.dataset.busy !== 'true' &&
        !!canvas.querySelector('[data-testid=edit-preview-img]')
      )
    },
    { timeout: 30000, polling: 50 },
    fileId,
  )
}

/** /files 右键一页 →"修图…"。 */
async function openEditor(page, fileId) {
  await click(page, `[data-file-id="${fileId}"]`, { button: 'right' })
  await click(page, '[data-testid=menu-edit-image]')
  await waitEditor(page, fileId)
}

/** "本次操作"的各行：[{type, status}]。 */
function opRows(page) {
  return page.$$eval('[data-testid=op-row]', (els) => els.map((el) => ({ type: el.dataset.type, status: el.dataset.status ?? null })))
}

/** 点"完成"，等编辑器关掉、server 上有这一版。 */
async function finish(page, call, fileId, versionNo) {
  await click(page, '[data-testid=edit-done]')
  await page.waitForFunction(() => !document.querySelector('[data-testid=image-editor]'), { timeout: 60000, polling: 50 })
  const snaps = await snapshotsOf(call, fileId)
  assert(snaps.length === versionNo && snaps.at(-1).snapshot_type === 'edit', `保存后的版本：${snaps.map((s) => `v${s.version_no} ${s.snapshot_type}`)}`)
  return snaps.at(-1)
}

export default {
  title: '修图：纠斜去黑边保存出 v2、清理背景',
  async run(t) {
    const scanner = await t.api(SCANNER)
    const admin = await t.api(ADMIN)
    const files = await t.step('接口建文件夹、传两页扫歪了的页', async () => {
      await resetDevshellBridge(t.base)
      const top = await scanner('POST', '/api/folders', { parent_id: t.project.root_folder_id, folder_name: `冒烟 修图 ${stamp()}` })
      t.defer(() => admin('DELETE', `/api/folders/${top.id}`, undefined, { allow: [404] }))
      const seed = `smoke-edit-${stamp()}-${Math.random()}`
      const p1 = await uploadPage(scanner, top.id, 'P_01.jpg', skewedBytes(`${seed}#1`, -3))
      const p2 = await uploadPage(scanner, top.id, 'P_02.jpg', skewedBytes(`${seed}#2`, 2.5))
      return { top, p1: p1.file_id, p2: p2.file_id }
    })

    const page = await t.shellPage(SCANNER)
    await openFolder(page, t.shellBase, files.top.id, files.p2)

    await t.step('编辑器：自动纠斜、去黑边 → 完成，出 v2', async () => {
      await openEditor(page, files.p1)
      const ed = await page.$eval('[data-testid=image-editor]', (e) => ({ ...e.dataset }))
      assert(ed.version === '1' && !(await page.$('[data-testid=op-row]')), `进编辑器：${JSON.stringify(ed)}`)
      for (const op of ['deskew', 'crop_auto']) {
        const before = (await opsCalls(page, 'imageops_preview')).length
        await click(page, `[data-testid=op-btn][data-op=${op}]`)
        await page.waitForFunction((n) => (window.__shell.opsCalls.filter((c) => c.cmd === 'imageops_preview' && (c.result || c.error)).length > n), { timeout: 30000, polling: 50 }, before)
        await waitEditor(page, files.p1)
      }
      const rows = await opRows(page)
      assert(rows.map((r) => r.type).join() === 'deskew,crop_auto' && rows.every((r) => r.status === 'applied'), `记下的行：${JSON.stringify(rows)}`)
      // 加上了的按钮变蓝；鼠标停在按钮上弹出说明气泡。
      const on = await page.$$eval('[data-testid=op-btn][data-on=true]', (els) => els.map((el) => el.dataset.op).join())
      assert(on === 'deskew,crop_auto', `变蓝的按钮：${on}`)
      await page.hover('[data-testid=op-btn][data-op=orient]')
      await page.waitForSelector('[data-testid=ops-bubble]', { timeout: 5000 })
      const title = await page.$eval('[data-testid=ops-bubble-title]', (el) => el.textContent.trim())
      assert(title === '自动摆正', `气泡：${title}`)
      await t.shot(page, 'editor')
      await page.mouse.move(0, 0)
      const v2 = await finish(page, scanner, files.p1, 2)
      const s = v2.edit_ops?.settings
      assert(s?.deskew?.auto && s.crop?.mode === 'cut', `v2 的参数：${JSON.stringify(v2.edit_ops)}`)
      // 保存的进度是壳（devshell 里的客户端代码）发的事件。
      const phases = await page.evaluate((fid) => window.__shell.opsEvents.filter((e) => e.name === 'imageedit:progress' && e.data.file_id === fid).map((e) => e.data.phase), files.p1)
      assert(phases[0] === 'downloading' && phases.includes('uploading'), `imageedit:progress：${[...new Set(phases)]}`)
    })

    await t.step('再打开：是 v2、操作是空的', async () => {
      await openEditor(page, files.p1)
      const ed = await page.$eval('[data-testid=image-editor]', (e) => ({ ...e.dataset }))
      assert(ed.version === '2' && !(await page.$('[data-testid=op-row]')), `再打开：${JSON.stringify(ed)}`)
      await click(page, '[data-testid=edit-cancel]')
      await page.waitForFunction(() => !document.querySelector('[data-testid=image-editor]'), { timeout: 10000 })
    })

    await t.step('清理背景：一次记下测得出的几步 → 完成，处理记录对得上', async () => {
      await openEditor(page, files.p2)
      // 流程做完时提示一条以流程名（服务器上的名字）开头的结果；之后预览算完。
      const btn = '[data-testid=ops-flow][data-preset=true]'
      const flow = await page.$eval(btn, (b) => b.dataset.name)
      await page.evaluate(() => document.querySelectorAll('[data-sonner-toast]').forEach((el) => el.setAttribute('data-seen', '1')))
      await click(page, btn)
      await page.waitForFunction((n) => [...document.querySelectorAll('[data-sonner-toast]:not([data-seen])')].some((el) => el.textContent.startsWith(n)), { timeout: 30000, polling: 50 }, flow)
      await waitEditor(page, files.p2)
      const rows = await opRows(page)
      const types = rows.map((r) => r.type)
      assert(types.includes('deskew') && types.includes('crop_auto') && rows.every((r) => r.status === 'applied'), `清理背景记下的：${JSON.stringify(rows)}`)
      await t.shot(page, 'clean')
      const v2 = await finish(page, scanner, files.p2, 2)
      assert(v2.edit_ops?.steps?.map((x) => x.type).join() === types.join(), `处理记录：${JSON.stringify(v2.edit_ops?.steps)}（行 ${types}）`)
    })
  },
}
