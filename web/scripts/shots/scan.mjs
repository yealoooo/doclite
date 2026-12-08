// 冒烟：在壳里扫描上传（原 m1-scan 的主流程）。demo_scanner 打开 /scan（壳模式）：
// 1. 还没设置热文件夹：选监控目录（壳的系统对话框，模拟）→ 选目标文件夹时在选择框里新建一个（真的建在 server 上，带备注）→
//    卡片写出目标和备注 → 开始监听：壳收到的 hotfolder_set 带新文件夹的 id；
// 2. 壳上传（上传队列在页面里模拟，文件真的经接口传进这个文件夹，同客户端的字段）：队列先是上传中、有进度，再是已入库；
//    一个失败的点"重试"，壳收到 upload_retry_failed；
// 3. 文件目录打开这个文件夹：传上去的那页在，封面取得到。

import { assert, click, open, openFolder, scanBytes, stamp, uploadPage } from '../lib/harness.mjs'

const SCANNER = 'demo_scanner'
const WATCH = 'D:\\Scan\\Out'

/** 在页面里执行（会被序列化）：上传队列和热文件夹的命令在页面里模拟一份状态；`window.__mock.emit(事件, 数据)` 推壳的事件。 */
function queueMock(watch) {
  const shell = window.__shell
  const stats = { waiting: 0, queued: 0, uploading: 0, done: 0, duplicate: 0, failed: 0, retrying: 0, total: 0 }
  const state = {
    status: { server_url: shell.serverUrl, paused: null, paused_sources: ['hotfolder'], stats, running: 0 },
    hotfolder: { config: null, running: false, watching: false, error: null, last_scan_at: null, scans: 0 },
    items: [],
  }
  const emit = (event, payload) => shell.emit(event, structuredClone(payload))
  /** 壳的一个队列项变了：改模拟的状态并发 upload:item、upload:state（计数按各项的状态重算）。 */
  function put(item) {
    const i = state.items.findIndex((x) => x.id === item.id)
    if (i >= 0) state.items[i] = { ...state.items[i], ...item }
    else state.items.unshift(item)
    const s = { waiting: 0, queued: 0, uploading: 0, done: 0, duplicate: 0, failed: 0, retrying: 0, total: state.items.length }
    for (const x of state.items) s[x.status]++
    state.status = { ...state.status, stats: s, running: s.uploading }
    emit('upload:item', state.items.find((x) => x.id === item.id))
    emit('upload:state', state.status)
  }
  window.__mock = { state, emit, put }
  Object.assign(shell.commands, {
    upload_status: () => state.status,
    upload_recent: (args) =>
      state.items.filter((i) => !args.status || args.status.includes(i.status)).slice(0, args.limit ?? 100),
    upload_retry_failed(args) {
      const ids = state.items.filter((i) => i.status === 'failed' && (!args.ids || args.ids.includes(i.id))).map((i) => i.id)
      setTimeout(() => ids.forEach((id) => put({ id, status: 'waiting', error_code: null, error_message: null })), 0)
      return ids.length
    },
    hotfolder_status: () => state.hotfolder,
    hotfolder_pick_dir: () => watch,
    hotfolder_set(args) {
      state.hotfolder = { ...state.hotfolder, config: { watch_dir: args.watchDir, target_folder_id: args.targetFolderId, server_url: shell.serverUrl, scan_interval_secs: 15, running: false } }
      setTimeout(() => emit('hotfolder:state', state.hotfolder), 0)
      return state.hotfolder
    },
    hotfolder_start() {
      state.hotfolder = { ...state.hotfolder, running: true, watching: true, last_scan_at: Date.now(), scans: 1, config: { ...state.hotfolder.config, running: true } }
      state.status = { ...state.status, paused_sources: [] }
      setTimeout(() => emit('hotfolder:state', state.hotfolder), 0)
      return state.hotfolder
    },
  })
}

/** 一个队列项（同 client 的 upload.Item 的 JSON；server_url 是壳现在连的服务器，页面只显示它的）。 */
function item(server, id, target, over) {
  const now = Date.now()
  return {
    id,
    source: 'hotfolder',
    server_url: server,
    local_path: `${WATCH}\\${over.file_name}`,
    rel_dir: '',
    target_folder_id: target,
    folder_id: null,
    size: 200000,
    mtime_ns: now * 1e6,
    sha256: null,
    status: 'queued',
    attempts: 0,
    next_attempt_at: null,
    file_id: null,
    server_file_name: null,
    sort_no: null,
    cover_status: null,
    cover_reason: null,
    error_code: null,
    error_message: null,
    warnings: [],
    duplicate_of: null,
    created_at: now,
    updated_at: now,
    finished_at: null,
    ...over,
  }
}

export default {
  title: '扫描上传：热文件夹选目标（新建文件夹）、上传队列、传上去的页在文件目录里',
  async run(t) {
    const scanner = await t.api(SCANNER)
    const page = await t.shellPage(SCANNER, { init: queueMock, arg: WATCH })
    const name = `冒烟 扫描 ${stamp()}`
    const remark = '3 号库 B 架 2 层'

    const folderId = await t.step('热文件夹：选目录、在选择框里新建目标文件夹、开始监听', async () => {
      await open(page, `${t.shellBase}/scan`, '[data-testid=scan-page][data-state=ready] [data-testid=hotfolder-card][data-configured=false]')
      await click(page, '[data-testid=hotfolder-pick-dir]')
      await page.waitForFunction((w) => document.querySelector('[data-testid=hotfolder-dir]')?.textContent.includes(w), { timeout: 5000 }, WATCH)
      await click(page, '[data-testid=hotfolder-pick-target]')
      await click(page, '[data-testid=folder-picker] [data-testid=picker-new-folder]')
      await page.waitForSelector('[data-testid=new-folder-dialog]')
      await page.type('[data-testid=new-folder-name]', name)
      await page.type('[data-testid=new-folder-remark]', remark)
      await click(page, '[data-testid=new-folder-submit]')
      // 新建的文件夹被选中：选择框底部写它的名字和备注。
      await page.waitForFunction(
        (n, r) => {
          const text = document.querySelector('[data-testid=folder-picker-selected]')?.textContent ?? ''
          return !document.querySelector('[data-testid=new-folder-dialog]') && text.includes(n) && text.includes(r)
        },
        { timeout: 10000 },
        name,
        remark,
      )
      const id = await page.$eval('[data-testid=folder-picker] [data-testid=tree-folder][data-selected-folder]', (el) => el.dataset.folderId)
      t.defer(() => scanner('DELETE', `/api/folders/${id}`, undefined, { allow: [404] }))
      const f = await scanner('GET', `/api/folders/${id}`)
      assert(f.folder_name === name && f.remark === remark, `新建的文件夹：${JSON.stringify(f).slice(0, 200)}`)
      await click(page, '[data-testid=folder-picker-confirm]')
      await page.waitForFunction(
        (n, r) => document.querySelector('[data-testid=hotfolder-target]')?.textContent.includes(n) && document.querySelector('[data-testid=hotfolder-remark]')?.textContent.includes(r),
        { timeout: 5000 },
        name,
        remark,
      )
      await page.waitForFunction(() => !document.querySelector('[data-testid=folder-picker]') && getComputedStyle(document.body).pointerEvents !== 'none', { timeout: 5000 })
      await click(page, '[data-testid=hotfolder-start]')
      await page.waitForSelector('[data-testid=hotfolder-card][data-running=true]', { timeout: 5000 })
      const set = await page.evaluate(() => window.__shell.calls.find((c) => c.cmd === 'hotfolder_set')?.args)
      assert(set?.watchDir === WATCH && set.targetFolderId === id, `hotfolder_set：${JSON.stringify(set)}`)
      return id
    })

    const uploaded = await t.step('上传队列：上传中有进度 → 已入库；失败的"重试"', async () => {
      await page.evaluate((it) => window.__mock.put(it), item(t.base, 1, folderId, { file_name: 'IMG_0001.png', status: 'uploading' }))
      await page.evaluate(() => window.__mock.emit('upload:progress', { id: 1, sent: 128000, size: 200000 }))
      await page.waitForFunction(() => document.querySelector('[data-testid=queue-row][data-id="1"] [data-testid=queue-bar]')?.style.width === '64%', { timeout: 5000 })
      // 壳真的上传（同客户端的字段），入库后发 upload:item。
      const res = await uploadPage(scanner, folderId, 'IMG_0001.png', scanBytes(`smoke-scan-${folderId}`, 1))
      await page.evaluate(
        (it) => window.__mock.put(it),
        item(t.base, 1, folderId, { file_name: 'IMG_0001.png', status: 'done', file_id: res.file_id, folder_id: folderId, server_file_name: res.file_name, sort_no: 1, cover_status: 'included', finished_at: Date.now() }),
      )
      await page.evaluate((it) => window.__mock.put(it), item(t.base, 2, folderId, { file_name: 'IMG_0002.png', status: 'failed', error_code: 'invalid_image', error_message: '不是有效的图片' }))
      await page.waitForSelector('[data-testid=queue-row][data-id="1"][data-status=done]', { timeout: 5000 })
      await click(page, '[data-testid=queue-row][data-status=failed] [data-testid=queue-retry]')
      await page.waitForSelector('[data-testid=queue-row][data-id="2"][data-status=waiting]', { timeout: 5000 })
      const retry = await page.evaluate(() => window.__shell.calls.filter((c) => c.cmd === 'upload_retry_failed').map((c) => c.args.ids))
      assert(JSON.stringify(retry) === '[[2]]', `upload_retry_failed：${JSON.stringify(retry)}`)
      await t.shot(page, 'queue')
      return res
    })

    await t.step('文件目录：传上去的那页在，封面取得到', async () => {
      await openFolder(page, t.shellBase, folderId, uploaded.file_id)
      await page.waitForSelector(`[data-testid=file-cell][data-file-id="${uploaded.file_id}"] [data-testid=file-cover][data-cover-state=loaded]`, { timeout: 15000 })
    })
  },
}
