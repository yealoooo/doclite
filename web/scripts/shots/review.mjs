// 冒烟：审核全流程、几个角色同时在线（原 m2-accept 的主流程）。实时推送是真的（server 的项目通道），原图是真的分块（devshell）。
// 1. demo_scanner 用接口建「冒烟 审核 <时间>」：盒 01 4 页、盒 02 2 页，全部待分配；
// 2. demo_manager 在 /review-assign 按文件夹把 6 页分给 demo_reviewer（确认框）；在盒 02 全选、改派给 demo_reviewer2；
// 3. demo_reviewer 在壳里的审核台只用键盘审完 4 页（A 通过，R → 1 → Tab 说明 → Enter 驳回 1 页）；demo_reviewer2 用接口通过他的 2 页；
// 4. demo_scanner 在壳里的"待重扫"列表看到驳回的那页，"上传重扫件"（壳的 pick_and_rescan 在页面里模拟：页面之外照壳的字段
//    用接口重扫）→ 列表里没了；demo_reviewer 开着的审核台不刷新就收到推送：这一页回到他的待审，第 2 轮；
// 5. 第 2 轮：小条写上次驳回的原因（文字取自 src/lib/reject-reasons.ts），按 C 对比 v1 → v2（两侧分块），按 A 通过 v2；
//    最后文件夹 6 页全部通过。

import { rejectReasonsText } from '../../src/lib/reject-reasons.ts'
import { ADMIN, assert, click, confirmAlert, open, rescanPage, scanBytes, snapshotsOf, stamp, uploadPage, waitFor } from '../lib/harness.mjs'

const MANAGER = 'demo_manager'
const REV1 = 'demo_reviewer'
const REV2 = 'demo_reviewer2'
const SCANNER = 'demo_scanner'
const BOXES = [
  ['盒 01', 4],
  ['盒 02', 2],
]
const TOTAL = 6
/** demo_reviewer 驳回的一页（盒 01 第 2 页）：键 1 是项目原因列表的第一个（模糊）。 */
const REJECT = { index: 1, key: '1', reasons: ['blur'], comment: '字迹发虚，请按 300 dpi 重扫' }

/** 打开 /review-assign 的这个文件夹，等列表和实时通道好了。 */
async function openAssign(page, base, folderId) {
  await open(page, `${base}/review-assign?folder=${folderId}`, '[data-testid=review-assign-page][data-list=ready][data-stream=open]')
  await page.waitForSelector('[data-testid=assign-button]:not([disabled])', { timeout: 10000 })
}

/** 落下"分配给…"或"改派给…"的名单，点这个人。 */
async function pick(page, button, popover, username) {
  await click(page, `[data-testid=${button}]`)
  await click(page, `[data-testid=${popover}] [data-testid=reviewer-row][data-username="${username}"]`)
}

/** 审核台：等当前这一页是 fileId、原图画完（壳里看到的是原图）。 */
async function waitCurrent(page, fileId) {
  await page.waitForSelector(`[data-testid=review-page][data-current="${fileId}"][data-seen=original]`, { timeout: 60000 })
}

export default {
  title: '审核全流程：分配、改派、键盘审核、重扫、第 2 轮对比后通过',
  async run(t) {
    const pid = t.project.id
    const [scanner, mgr, rev1, rev2, admin] = await Promise.all([SCANNER, MANAGER, REV1, REV2, ADMIN].map((u) => t.api(u)))
    const reviewers = (await mgr('GET', `/api/projects/${pid}/reviewers`)).reviewers
    const idOf = (u) => reviewers.find((r) => r.username === u)?.id
    assert(idOf(REV1) && idOf(REV2), `可分配的审核人里要有 ${REV1}、${REV2}`)

    const demo = await t.step('接口建文件夹：盒 01 4 页、盒 02 2 页', async () => {
      const top = await scanner('POST', '/api/folders', { parent_id: t.project.root_folder_id, folder_name: `冒烟 审核 ${stamp()}` })
      t.defer(() => admin('DELETE', `/api/folders/${top.id}`, undefined, { allow: [404] }))
      const boxes = {}
      for (const [name, n] of BOXES) {
        const box = await scanner('POST', '/api/folders', { parent_id: top.id, folder_name: name })
        const files = []
        for (let i = 1; i <= n; i++) files.push(await uploadPage(scanner, box.id, `IMG_${i}.png`, scanBytes(`smoke-review-${top.id}-${name}-${i}`, i)))
        boxes[name] = { ...box, files }
      }
      return { top, boxes }
    })
    const box1 = demo.boxes['盒 01']
    const box2 = demo.boxes['盒 02']
    const target = box1.files[REJECT.index]

    const mgrPage = await t.page(MANAGER)
    await t.step(`负责人按文件夹分配 ${TOTAL} 页给 ${REV1}`, async () => {
      await openAssign(mgrPage, t.base, demo.top.id)
      await pick(mgrPage, 'assign-button', 'assign-popover', REV1)
      await confirmAlert(mgrPage)
      await mgrPage.waitForSelector('[data-testid=folder-unassigned][data-count="0"]', { timeout: 10000 })
      const c = (await mgr('GET', `/api/projects/${pid}/review-summary?folder_id=${demo.top.id}`)).counts
      assert(c.pending === TOTAL && c.unassigned === 0, `分配后：${JSON.stringify(c)}`)
    })

    await t.step(`盒 02 全选，改派给 ${REV2}`, async () => {
      await openAssign(mgrPage, t.base, box2.id)
      await click(mgrPage, `[data-testid=file-cell][data-file-id="${box2.files[0].file_id}"]`)
      await mgrPage.keyboard.down('Meta')
      await mgrPage.keyboard.press('a')
      await mgrPage.keyboard.up('Meta')
      await pick(mgrPage, 'bulk-reassign-button', 'reassign-popover', REV2)
      await waitFor(async () => (await rev2('GET', `/api/me/reviews?project_id=${pid}&folder_id=${demo.top.id}&state=open&limit=100`)).items.length === box2.files.length, { what: `${REV2} 的待审` })
    })

    const revPage = await t.shellPage(REV1)
    await t.step(`${REV1} 在壳里只用键盘审完 4 页（驳回 1 页）`, async () => {
      await open(revPage, `${t.shellBase}/review?folder=${demo.top.id}`, '[data-testid=review-page][data-list=ready][data-stream=open]')
      for (const [i, f] of box1.files.entries()) {
        await waitCurrent(revPage, f.file_id)
        if (i === REJECT.index) {
          await revPage.keyboard.press('r')
          await revPage.waitForSelector('[data-testid=review-actions][data-panel=open]', { timeout: 5000 })
          await revPage.keyboard.press(REJECT.key)
          await revPage.keyboard.press('Tab')
          await revPage.keyboard.type(REJECT.comment)
          await revPage.keyboard.press('Enter')
        } else {
          await revPage.keyboard.press('a')
        }
        await revPage.waitForSelector(`[data-testid=review-row][data-file-id="${f.file_id}"][data-result=${i === REJECT.index ? 'rejected' : 'approved'}]`, { timeout: 10000 })
      }
      const r = await rev1('GET', `/api/files/${target.file_id}/reviews`)
      const row = r.reviews.at(-1)
      assert(r.review_status === 'rejected' && JSON.stringify(row.reject_reasons) === JSON.stringify(REJECT.reasons) && row.comment === REJECT.comment, `驳回：${JSON.stringify(row)}`)
      const progress = await revPage.$eval('[data-testid=review-progress]', (e) => ({ ...e.dataset }))
      assert(progress.open === '0' && progress.approved === '3' && progress.rejected === '1', `进度：${JSON.stringify(progress)}`)
      for (const f of box2.files) await rev2('POST', `/api/files/${f.file_id}/review`, { result: 'approved' })
    })

    await t.step('扫描员在壳里重扫驳回的那页；审核台不刷新收到推送（第 2 轮）', async () => {
      const scanPage = await t.shellPage(SCANNER, {
        // 壳的"选择重扫件并上传"：页面之外照壳的字段用接口重扫（__smokeRescan 由脚本暴露给页面）。
        init: () => {
          window.__shell.commands.pick_and_rescan = (args) => window.__smokeRescan(args.fileId)
        },
      })
      await scanPage.exposeFunction('__smokeRescan', async (fileId) => {
        const name = 'IMG_2 重扫.png'
        const result = await rescanPage(scanner, fileId, name, scanBytes(`smoke-rescan-${fileId}`, 2, { dpi: 300 }))
        return { cancelled: false, local_name: name, size: null, sha256: null, cover: { status: 'included', reason: null, ms: 1 }, attempts: 1, result, error: null, elapsed_ms: 1 }
      })
      const item = `[data-testid=rescan-item][data-file-id="${target.file_id}"]`
      await open(scanPage, `${t.shellBase}/scan?tab=rescan`, item)
      await click(scanPage, `${item} [data-testid=rescan-item-upload]`)
      await click(scanPage, '[data-testid=rescan-dialog] [data-testid=rescan-pick]')
      await scanPage.waitForSelector('[data-testid=rescan-result][data-result=done]', { timeout: 15000 })
      await click(scanPage, '[data-testid=rescan-close]')
      await scanPage.waitForFunction((s) => !document.querySelector(s), { timeout: 10000 }, item)
      // 审核台：这一页回到 demo_reviewer 的待审（第 2 轮），没有刷新页面。
      await revPage.waitForSelector(`[data-testid=review-row][data-file-id="${target.file_id}"][data-status=open][data-round="2"]`, { timeout: 15000 })
      const snaps = await snapshotsOf(rev1, target.file_id)
      assert(snaps.length === 2 && snaps[1].snapshot_type === 'rescan', `重扫后的版本：${snaps.map((s) => s.snapshot_type)}`)
    })

    await t.step('第 2 轮：看上次驳回的原因，按 C 对比 v1 → v2，按 A 通过 v2', async () => {
      await click(revPage, `[data-testid=review-row][data-file-id="${target.file_id}"]`)
      await waitCurrent(revPage, target.file_id)
      const hint = await revPage.waitForSelector('[data-testid=review-hint] [data-testid=viewer-prev-reject] b', { timeout: 10000 })
      const reasons = await hint.evaluate((e) => e.textContent.trim())
      assert(reasons === rejectReasonsText(REJECT.reasons), `小条上的驳回原因：${reasons}`)
      await revPage.keyboard.press('c')
      await revPage.waitForSelector('[data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
      await revPage.waitForFunction(
        () => {
          const v = [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')]
          return v.length === 2 && v.every((x) => x.dataset.state === 'ready' && x.dataset.mode === 'tiles')
        },
        { timeout: 60000 },
      )
      const snaps = await snapshotsOf(rev1, target.file_id)
      const sides = await revPage.$$eval('[data-testid=compare-pane]', (els) => Object.fromEntries(els.map((e) => [e.dataset.side, e.querySelector('[data-testid=image-viewer]').dataset.snapshotId])))
      assert(sides.left === snaps[0].snapshot_id && sides.right === snaps[1].snapshot_id, `对比：${JSON.stringify(sides)}`)
      await t.shot(revPage, 'round2-compare')
      await revPage.waitForSelector('[data-testid=review-actions][data-can-act=true]', { timeout: 10000 })
      await revPage.keyboard.press('a')
      const r = await waitFor(async () => {
        const x = await rev1('GET', `/api/files/${target.file_id}/reviews`)
        return x.review_status === 'approved' && x
      }, { what: '第 2 轮通过' })
      assert(r.reviews.at(-1).snapshot_id === snaps[1].snapshot_id, '通过的是 v2')
      const c = (await mgr('GET', `/api/projects/${pid}/review-summary?folder_id=${demo.top.id}`)).counts
      assert(c.approved === TOTAL && c.rejected === 0 && c.pending === 0, `最后：${JSON.stringify(c)}`)
    })
  },
}
