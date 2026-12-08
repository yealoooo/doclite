// 冒烟：归档 → 导出（原 m9-catalog、m17-export 合并，只留主流程）。admin 在浏览器里：
// 1. 接口造数据：「冒烟 归档 <时间>/盒」下 3 个子文件夹各 2 页，全部通过；归类树 全宗 S<时间> / WS / 2025 / Y / BGS；
// 2. /catalog 选中盒子，拖到右栏路径下拉里的「办公室」→ 归档预览 3 件 → 归档并封存 → 列表 3 件、件号 1–3、已封存；
// 3. 接口填必填著录项、锁定 3 件；/export?new=category&ids=<办公室>（归类节点上"导出"的地址）→ 面板落下、预检 3 件都就绪 →
//    导出 → 后台任务真的执行完（data-status=done）→ 点"下载"，下载接口给的预签名地址真的取得到 zip。

import { ADMIN, assert, click, open, scanBytes, stamp, uploadPage, waitToast } from '../lib/harness.mjs'

const SUBS = 3
const PAGES = 2

/** 合成 HTML5 拖放（无头 Chrome 里原生拖放不好驱动，事件和真实的一样走页面的处理函数）；拖着经过路径下拉时它自动落下。 */
async function dragTo(page, fromSel, toSel) {
  const ok = await page.evaluate(
    async (a, b) => {
      const from = document.querySelector(a)
      const to = document.querySelector(b)
      if (!from || !to) return false
      const dt = new DataTransfer()
      const fire = (el, type) => el.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: dt }))
      fire(from, 'dragstart')
      const opener = to.closest('[data-testid$=-path-panel]')?.parentElement?.querySelector('[data-testid$=-path]')
      if (opener) {
        fire(opener, 'dragenter')
        await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
      }
      fire(to, 'dragenter')
      fire(to, 'dragover')
      fire(to, 'drop')
      fire(from, 'dragend')
      return true
    },
    fromSel,
    toSel,
  )
  assert(ok, `拖放的起点或终点不在页面上：${fromSel} → ${toSel}`)
}

export default {
  title: '归档一个文件夹 → 导出 → 下载',
  async run(t) {
    const api = await t.api(ADMIN)
    const pid = t.project.id
    const run = stamp()

    const data = await t.step('接口造数据：3 件 6 页全部通过，归类树', async () => {
      const me = await api('GET', '/api/me')
      const mk = (parent, name) => api('POST', '/api/folders', { parent_id: parent, folder_name: name })
      const top = await mk(t.project.root_folder_id, `冒烟 归档 ${run}`)
      const box = await mk(top.id, '盒')
      const ids = []
      for (let i = 1; i <= SUBS; i++) {
        const f = await mk(box.id, `第 ${i} 件`)
        for (let p = 1; p <= PAGES; p++) ids.push((await uploadPage(api, f.id, `${p}.png`, scanBytes(`smoke-export-${run}-${i}`, p))).file_id)
      }
      await api('POST', `/api/projects/${pid}/review-assignments`, { reviewer_id: me.id, file_ids: ids })
      await api('POST', `/api/projects/${pid}/reviews:approve`, { file_ids: ids })
      const cat = (parent, type, code, name) => api('POST', `/api/projects/${pid}/archive-categories`, { parent_id: parent, category_type: type, category_code: code, category_name: name })
      const fonds = await cat(null, 'fonds', `S${run.slice(-8)}`, `冒烟 ${run.slice(8, 12)}`)
      const ws = await cat(fonds.id, 'category', 'WS', '文书')
      const year = await cat(ws.id, 'year', '2025', '2025')
      const y = await cat(year.id, 'retention', 'Y', '永久')
      const bgs = await cat(y.id, 'org', 'BGS', '办公室')
      t.defer(() => cleanup(api, pid, bgs.id, fonds.id, top.id))
      return { top, box, bgs }
    })

    const page = await t.page(ADMIN)
    await t.step('归类页：盒子拖到「办公室」，归档并封存 3 件', async () => {
      await open(page, `${t.base}/catalog?folder=${data.top.id}&category=${data.bgs.id}`, '[data-testid=catalog-page][data-tree=ready][data-list=ready]')
      const boxSel = `[data-testid=pane-folder][data-folder-id="${data.box.id}"]`
      await click(page, boxSel)
      await page.waitForSelector('[data-testid=archive-button]:not([disabled])')
      await dragTo(page, boxSel, `[data-testid=tree-category][data-category-id="${data.bgs.id}"]`)
      await page.waitForSelector('[data-testid=archive-dialog][data-state=ready]', { timeout: 15000 })
      const d = await page.$eval('[data-testid=archive-dialog]', (e) => ({ items: Number(e.dataset.items), skipped: Number(e.dataset.skipped) }))
      assert(d.items === SUBS && d.skipped === 0, `归档预览：${JSON.stringify(d)}`)
      await t.shot(page, 'archive-dialog')
      await click(page, '[data-testid=archive-confirm]')
      await page.waitForFunction((n) => !document.querySelector('[data-testid=archive-dialog]') && document.querySelectorAll('[data-testid=item-row]').length === n, { timeout: 15000 }, SUBS)
      const rows = await page.$$eval('[data-testid=item-row]', (els) => els.map((e) => ({ no: e.dataset.itemNo, status: e.dataset.status, source: e.dataset.source })))
      assert(rows.map((r) => r.no).join() === '1,2,3' && rows.every((r) => r.status === 'draft' && r.source === 'sealed'), `条目：${JSON.stringify(rows)}`)
    })

    await t.step('接口填必填著录项、锁定 3 件', async () => {
      const settings = await api('GET', `/api/projects/${pid}/catalog-settings`)
      const required = {}
      for (const f of settings.item_fields.filter((x) => x.required)) required[f.key] = f.type === 'date' ? '2025' : f.type === 'enum' ? (f.options[0] ?? '') : '冒烟'
      for (const it of (await api('GET', `/api/archive-categories/${data.bgs.id}/items`)).items) {
        await api('PATCH', `/api/archive-items/${it.id}`, { row_version: it.row_version, extra_fields: required })
      }
      const items = (await api('GET', `/api/archive-categories/${data.bgs.id}/items`)).items
      await api('POST', `/api/projects/${pid}/archive-items:lock`, { item_ids: items.map((it) => it.id) })
    })

    const task = await t.step('导出页：预检 3 件就绪 → 导出，后台任务执行完', async () => {
      await open(page, `${t.base}/export?new=category&ids=${data.bgs.id}`, '[data-testid=export-page][data-list=ready][data-stream=open]')
      await page.waitForSelector('[data-testid=export-new] [data-testid=export-precheck][data-state=ready][data-fresh=true]', { timeout: 20000 })
      const p = await page.$eval('[data-testid=export-precheck]', (el) => ({ ...el.dataset }))
      assert(p.itemCount === String(SUBS) && p.readyItems === String(SUBS) && p.notReady === '0', `预检：${JSON.stringify(p)}`)
      const [res] = await Promise.all([
        page.waitForResponse((r) => r.request().method() === 'POST' && /\/export-tasks$/.test(new URL(r.url()).pathname), { timeout: 15000 }),
        page.click('[data-testid=export-submit]'),
      ])
      assert(res.status() === 201, `建任务：${res.status()}`)
      const created = await res.json()
      assert(created.item_count === SUBS && created.page_count === SUBS * PAGES, `任务：${created.item_count} 件 ${created.page_count} 页`)
      // 状态是实时推送带过来的（不刷新页面）。
      await page.waitForSelector(`[data-testid=export-task][data-task-id="${created.id}"][data-status=done]`, { timeout: 120000 })
      await t.shot(page, 'done')
      return created
    })

    await t.step('下载：预签名地址取得到 zip', async () => {
      const d = await api('GET', `/api/export-tasks/${task.id}/download`)
      await click(page, `[data-testid=export-task][data-task-id="${task.id}"] [data-testid=task-download]`)
      await waitToast(page, { part: d.file_name })
      const res = await fetch(d.url)
      const body = Buffer.from(await res.arrayBuffer())
      assert(res.ok && body.length === d.size && body.subarray(0, 2).toString('latin1') === 'PK', `下载：${res.status}，${body.length} 字节（应 ${d.size}）`)
    })
  },
}

/** 删掉造的数据（在已有的一套上跑时不留东西；冒烟的库最后整个删掉）：解锁、删条目、删归类节点、删文件夹。 */
async function cleanup(api, pid, categoryId, fondsId, folderId) {
  const items = (await api('GET', `/api/archive-categories/${categoryId}/items`, undefined, { allow: [404] })).items ?? []
  for (const item of items) {
    let it = item
    if (it.status === 'locked') it = await api('POST', `/api/archive-items/${it.id}/unlock`, { row_version: it.row_version })
    await api('DELETE', `/api/archive-items/${it.id}?row_version=${it.row_version}`)
  }
  await api('DELETE', `/api/projects/${pid}/archive-categories/${fondsId}`, undefined, { allow: [404] })
  await api('DELETE', `/api/folders/${folderId}`, undefined, { allow: [404] })
}
