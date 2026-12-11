// 冒烟：修图一条主路（原 m12-image-edit 的主流程）。demo_scanner 在壳模式里（修图命令经 devshell 走客户端的真实现：合成、
// 检测、预览、保存，上传真的发到 server）：
// 1. 接口传三页扫歪了、带黑边的页（P_01、P_02、P_03）；
// 2. /files 右键 P_01 →"修图…"原地进编辑器 → 展开细调，点自动纠斜、去黑边，各记一行（两个按钮变蓝，处理列表里两行）→ 完成：
//    server 生成、存出 v2（edit，参数是服务端合成的，M30-1），保存进度是壳发的事件；再打开是 v2、操作是空的；
// 3. P_02 点"清理背景"（预置的流程按钮）：一次记下测得出的几步 → 完成：v2 的处理记录和记下的行一一对应；
// 4. P_03 背景保留先拖到 50%（M30-4）→ 点"一键处理"（M29-2）→ 关掉纠斜（只记下，"完成"不能点）→ 应用 → 对比（裁了，两张并排）→
//    调整裁边（中间是裁之前的整页、现在的裁剪框）→ 好了 → 完成：处理记录是一键处理、裁剪两步。

import { ADMIN, assert, click, openFolder, opsCalls, skewedBytes, snapshotsOf, stamp, uploadPage } from '../lib/harness.mjs'
import { resetDevshellBridge } from '../lib/wails-mock.mjs'
import { DOC_PART_UNAPPLIED } from '../../src/components/imageedit/edit-texts.ts'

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

/** 记下的各行：[{type, status}]（操作栏的 data-ops）。 */
async function opRows(page) {
  const ops = await page.$eval('[data-testid=ops-panel]', (el) => el.dataset.ops ?? '')
  return ops ? ops.split(',').map((x) => ({ type: x.split(':')[0], status: x.split(':')[1] || null })) : []
}

/** 等这一页的预览算完（在 n 次之后又有一次预览回来了）。 */
async function waitPreview(page, n) {
  await page.waitForFunction((k) => window.__shell.opsCalls.filter((c) => c.cmd === 'imageops_preview' && (c.result || c.error)).length > k, { timeout: 30000, polling: 50 }, n)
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
    const files = await t.step('接口建文件夹、传三页扫歪了的页', async () => {
      await resetDevshellBridge(t.base)
      const top = await scanner('POST', '/api/folders', { parent_id: t.project.root_folder_id, folder_name: `冒烟 修图 ${stamp()}` })
      t.defer(() => admin('DELETE', `/api/folders/${top.id}`, undefined, { allow: [404] }))
      const seed = `smoke-edit-${stamp()}-${Math.random()}`
      const p1 = await uploadPage(scanner, top.id, 'P_01.jpg', skewedBytes(`${seed}#1`, -3))
      const p2 = await uploadPage(scanner, top.id, 'P_02.jpg', skewedBytes(`${seed}#2`, 2.5))
      const p3 = await uploadPage(scanner, top.id, 'P_03.jpg', skewedBytes(`${seed}#3`, -2))
      return { top, p1: p1.file_id, p2: p2.file_id, p3: p3.file_id }
    })

    const page = await t.shellPage(SCANNER)
    await openFolder(page, t.shellBase, files.top.id, files.p2)

    await t.step('编辑器：自动纠斜、去黑边 → 完成，出 v2', async () => {
      await openEditor(page, files.p1)
      const ed = await page.$eval('[data-testid=image-editor]', (e) => ({ ...e.dataset }))
      assert(ed.version === '1' && !(await opRows(page)).length, `进编辑器：${JSON.stringify(ed)}`)
      await click(page, '[data-testid=ops-fine]')
      for (const op of ['deskew', 'crop_auto']) {
        const before = (await opsCalls(page, 'imageops_preview')).length
        await click(page, `[data-testid=op-btn][data-op=${op}]`)
        await waitPreview(page, before)
        await waitEditor(page, files.p1)
      }
      const rows = await opRows(page)
      assert(rows.map((r) => r.type).join() === 'deskew,crop_auto' && rows.every((r) => r.status === 'applied'), `记下的行：${JSON.stringify(rows)}`)
      // 加上了的按钮变蓝；下面的处理列表按先后是这两行。
      const on = await page.$$eval('[data-testid=op-btn][data-on=true]', (els) => els.map((el) => el.dataset.op).join())
      assert(on === 'deskew,crop_auto', `变蓝的按钮：${on}`)
      const list = await page.$$eval('[data-testid=ops-list] [data-testid=op-row]', (els) => els.map((el) => el.dataset.type).join())
      assert(list === 'deskew,crop_auto', `处理列表：${list}`)
      await t.shot(page, 'editor')
      const v2 = await finish(page, scanner, files.p1, 2)
      const s = v2.edit_ops?.settings
      assert(s?.deskew?.auto && s.crop?.mode === 'cut', `v2 的参数：${JSON.stringify(v2.edit_ops)}`)
      // 保存（M30-1 起服务端生成）：壳发一次 processing 的进度事件，然后等服务端的结果。
      const phases = await page.evaluate((fid) => window.__shell.opsEvents.filter((e) => e.name === 'imageedit:progress' && e.data.file_id === fid).map((e) => e.data.phase), files.p1)
      assert(phases.join() === 'processing', `imageedit:progress：${[...new Set(phases)]}`)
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

    await t.step('一键处理 → 关掉纠斜、应用 → 对比 → 调整裁边 → 完成，处理记录是两步', async () => {
      await openEditor(page, files.p3)
      // 背景保留先拖到 50%（M30-4：点一键处理之前就能设），再点一键处理：这一步的 flatten 是 50。
      await page.$eval('[data-testid=ops-doc-keep-slider]', (el) => {
        el.value = '50'
        el.dispatchEvent(new Event('input', { bubbles: true }))
        el.dispatchEvent(new Event('change', { bubbles: true }))
      })
      let before = (await opsCalls(page, 'imageops_preview')).length
      await click(page, '[data-testid=ops-doc]')
      await waitPreview(page, before)
      await waitEditor(page, files.p3)
      const doc = await opRows(page)
      assert(doc.length === 1 && doc[0].type === 'doc' && doc[0].status === 'applied', `一键处理：${JSON.stringify(doc)}`)
      // 点了以后展开成清单：每一步写做了什么。
      const parts = await page.$$eval('[data-testid=doc-part]', (els) => els.map((el) => `${el.dataset.name}:${el.querySelector('[data-testid=doc-part-text]').textContent}`))
      assert(parts.length === 6 && !parts.some((x) => x.includes(DOC_PART_UNAPPLIED)), `清单：${parts}`)
      const last = (await opsCalls(page, 'imageops_preview')).at(-1)
      assert(last.args?.ops?.[0]?.flatten === 50, `背景保留：${JSON.stringify(last.args?.ops)}`)
      // 关掉纠斜：只记下（底部"改了 1 处"、图上提示，"完成"不能点），不取预览；点"应用"才取（只取这一次），ops 带 skip。
      before = (await opsCalls(page, 'imageops_preview')).length
      await click(page, '[data-testid=doc-part-switch][data-name=deskew]')
      await page.waitForSelector('[data-testid=ops-pending][data-count="1"]', { timeout: 5000 })
      assert(await page.$('[data-testid=edit-pending-note]'), '图上要提示还没应用')
      assert(await page.$eval('[data-testid=edit-done]', (b) => b.disabled), '还没应用时"完成"不能点')
      await t.shot(page, 'pending')
      await click(page, '[data-testid=ops-apply]')
      await waitPreview(page, before)
      await waitEditor(page, files.p3)
      const sinceToggle = (await opsCalls(page, 'imageops_preview')).slice(before)
      assert(sinceToggle.length === 1, `关掉纠斜到应用之间只该取一次预览：${sinceToggle.length} 次`)
      const applied = sinceToggle[0]
      assert(applied.args?.ops?.[0]?.skip?.join() === 'deskew' && !(await page.$('[data-testid=ops-pending]')), `应用：${JSON.stringify(applied.args?.ops)}`)
      // 对比：一键处理裁了边（改了几何），原图和处理后左右并排。
      await click(page, '[data-testid=edit-view-btn][data-view=split]')
      await page.waitForSelector('[data-testid=edit-compare-side]', { timeout: 5000 })
      await t.shot(page, 'compare')
      await click(page, '[data-testid=edit-view-btn][data-view=single]')
      // 调整裁边：中间是裁之前的整页（预览带 beforeCrop），现在的裁剪框画在上面。
      before = (await opsCalls(page, 'imageops_preview')).length
      await click(page, '[data-testid=ops-recrop]')
      await page.waitForSelector('[data-testid=crop-box]', { timeout: 30000 })
      const calls = await opsCalls(page, 'imageops_preview')
      assert(calls.slice(before).some((c) => c.args?.beforeCrop === true), '调整裁边的预览要停在裁之前')
      await t.shot(page, 'recrop')
      before = calls.length
      // 前面几步"已保存为新版本"的提示叠在顶上，会挡住框选条的按钮：先关掉。
      await page.evaluate(() => document.querySelectorAll('[data-sonner-toast]').forEach((el) => el.remove()))
      await click(page, '[data-testid=frame-confirm]')
      await waitPreview(page, before)
      await waitEditor(page, files.p3)
      const rows = await opRows(page)
      assert(rows.map((r) => r.type).join() === 'doc,crop', `调整裁边后的行：${JSON.stringify(rows)}`)
      const v2 = await finish(page, scanner, files.p3, 2)
      const st = v2.edit_ops?.settings
      assert(v2.edit_ops?.steps?.map((x) => x.type).join() === 'doc,crop' && st?.edge === true && st?.flatten === 50 && !st?.deskew, `处理记录：${JSON.stringify(v2.edit_ops)}`)
    })
  },
}
