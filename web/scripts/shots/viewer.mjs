// 冒烟：看原图和版本对比（原 m2-viewer、m22-compare 的主流程）。demo_scanner 在壳模式里，原图的分块描述和块由 devshell 用
// 客户端的 Go 代码现场下载、切块（和打包的客户端同一份），OpenSeadragon 画真的块：
// 1. 「格式样本」（npm run seed）里的 G4 TIFF：右键"查看原图"→ 分块模式画完；点 100% 后只取看得到的块（少于总块数）；
//    "下一个"换成下一张，同样画完；
// 2. 接口传一页扫歪了的页，页面之外用 devshell 的 imageops_save 修出 v2（纠斜、去黑边、擦除两处，和编辑器"完成"同一条路）；
//    看原图的"版本历史"→ 并排对比 v1 → v2：两侧都是分块、按换算联动（中心对得上、1 个原图像素一样大）；
//    换"差异"：客户端算出的差异里有"少了"的地方（擦掉的字）。

import { ADMIN, assert, click, devshellInvoke, openFolder, skewedBytes, snapshotsOf, stamp, uploadPage, waitFor } from '../lib/harness.mjs'
import { resetDevshellBridge } from '../lib/wails-mock.mjs'

const SCANNER = 'demo_scanner'
const SAMPLES = '格式样本'
const G4 = 'tiff-g4-1bit.tif'
/** 修出 v2 的几步：擦在字上的两个框（纠斜、去黑边之后的图上的像素）。 */
const FIX = [
  { type: 'deskew' },
  { type: 'crop_auto', mode: 'cut' },
  { type: 'erase', boxes: [{ x: 300, y: 420, w: 240, h: 60 }, { x: 560, y: 980, w: 200, h: 60 }] },
]

/**
 * 记下页面取过的块（/shell/img/tile/<file>/<snapshot>/<级>/<名字>）和分块描述（/shell/img/dzi/…）。`idle()` 等到没有在途的
 * 块、300 ms 内没有新的。
 */
function trackTiles(page) {
  const tiles = new Map()
  const descriptors = new Map()
  let inflight = 0
  let lastAt = 0
  const tileOf = (url) => new URL(url).pathname.match(/^\/shell\/img\/tile\/[^/]+\/([^/]+)\/(.+)$/)
  page.on('request', (req) => {
    const m = tileOf(req.url())
    if (!m) return
    inflight++
    lastAt = Date.now()
    if (!tiles.has(m[1])) tiles.set(m[1], new Set())
    tiles.get(m[1]).add(m[2])
  })
  const done = (req) => {
    if (tileOf(req.url())) inflight--
  }
  page.on('requestfinished', done)
  page.on('requestfailed', done)
  page.on('response', async (res) => {
    const m = new URL(res.url()).pathname.match(/^\/shell\/img\/dzi\/[^/]+\/([^/]+)$/)
    if (m && res.status() === 200) descriptors.set(m[1], await res.json().catch(() => null))
  })
  return {
    count: (sid) => tiles.get(sid)?.size ?? 0,
    descriptor: (sid) => descriptors.get(sid),
    idle: () => waitFor(() => inflight === 0 && Date.now() - lastAt >= 300, { timeout: 30000, interval: 50, what: '块取完' }),
  }
}

/** 等查看器（第 index 个，或某个选择器下的）画完。 */
async function waitViewer(page, sel = '[data-testid=original-viewer] [data-testid=image-viewer]') {
  await page.waitForSelector(`${sel}[data-state=ready]`, { timeout: 60000 })
  return page.$eval(sel, (el) => ({ ...el.dataset }))
}

/** 等对比两侧的视口停下来（连续 10 帧中心和缩放都不变）。 */
async function settled(page) {
  await page.waitForFunction(
    () => {
      const v = [...document.querySelectorAll('[data-testid=compare-pane] [data-testid=image-viewer]')]
      const key = v.map((x) => `${x.dataset.state}|${x.dataset.viewZoom}|${x.dataset.viewCenter}`).join(';')
      const s = (window.__settle ??= { key: '', n: 0 })
      s.n = key === s.key ? s.n + 1 : 0
      s.key = key
      return v.length === 2 && v.every((x) => x.dataset.state === 'ready') && s.n >= 10
    },
    { timeout: 60000, polling: 'raf' },
  )
}

/** 对比两侧的状态：中心（按宽归一）、视口缩放、宽度、快照、分块模式，以及对齐的换算 [a, b, c, d, e, f]。 */
function compareData(page) {
  return page.evaluate(() => {
    const vc = document.querySelector('[data-testid=version-compare]')
    const root = document.querySelector('[data-testid=compare-viewer]')
    const side = (s) => {
      const el = document.querySelector(`[data-testid=compare-pane][data-side=${s}] [data-testid=image-viewer]`)
      return {
        center: el.dataset.viewCenter.split(',').map(Number),
        zoom: Number(el.dataset.viewZoom),
        width: el.getBoundingClientRect().width,
        sid: el.dataset.snapshotId,
        mode: el.dataset.mode,
      }
    }
    return { ...vc.dataset, align: root.dataset.aligned ? root.dataset.aligned.split(',').map(Number) : null, left: side('left'), right: side('right') }
  })
}

export default {
  title: '看原图（真的分块）、版本对比',
  async run(t) {
    const scanner = await t.api(SCANNER)
    const admin = await t.api(ADMIN)
    const root = await scanner('GET', `/api/folders/${t.project.root_folder_id}/children`)
    const samples = root.folders.find((f) => f.folder_name === SAMPLES)
    assert(samples, `DEMO-A 下没有「${SAMPLES}」，先跑 npm run seed`)
    const sampleFiles = (await scanner('GET', `/api/folders/${samples.id}/children`)).files
    const g4 = sampleFiles.find((f) => f.file_name === G4)
    assert(g4, `「${SAMPLES}」里没有 ${G4}`)

    const page = await t.shellPage(SCANNER)
    const tiles = trackTiles(page)

    await t.step(`查看原图 ${G4}：分块画完，100% 只取看得到的块`, async () => {
      await openFolder(page, t.shellBase, samples.id, g4.file_id)
      await click(page, `[data-file-id="${g4.file_id}"]`, { button: 'right' })
      await click(page, '[data-testid=menu-view-original]')
      const d = await waitViewer(page)
      assert(d.mode === 'tiles', `应该是分块模式：${JSON.stringify(d)}`)
      await click(page, '[data-testid=viewer-actual]')
      await page.waitForSelector('[data-testid=original-viewer] [data-testid=image-viewer][data-zoom="100"][data-state=ready]', { timeout: 10000 })
      await tiles.idle()
      const desc = tiles.descriptor(d.snapshotId)
      const n = tiles.count(d.snapshotId)
      assert(desc && n > 0 && n < desc.tile_count, `100% 时取过 ${n} 块，共 ${desc?.tile_count} 块`)
      await t.shot(page, 'g4-100')
    })

    await t.step('"下一个"换成下一张，同样画完', async () => {
      const before = await page.$eval('[data-testid=original-viewer] [data-testid=image-viewer]', (el) => el.dataset.snapshotId)
      await click(page, '[data-testid=viewer-next]')
      await page.waitForFunction(
        (sid) => {
          const el = document.querySelector('[data-testid=original-viewer] [data-testid=image-viewer]')
          return el && el.dataset.snapshotId !== sid && el.dataset.state === 'ready'
        },
        { timeout: 60000 },
        before,
      )
      await page.keyboard.press('Escape')
      await page.waitForFunction(() => !document.querySelector('[data-testid=original-viewer]'), { timeout: 5000 })
    })

    const a = await t.step('接口传一页，经 devshell 的 imageops_save 修出 v2', async () => {
      await resetDevshellBridge(t.base)
      const top = await scanner('POST', '/api/folders', { parent_id: t.project.root_folder_id, folder_name: `冒烟 对比 ${stamp()}` })
      t.defer(() => admin('DELETE', `/api/folders/${top.id}`, undefined, { allow: [404] }))
      const f = await uploadPage(scanner, top.id, 'A.jpg', skewedBytes(`smoke-viewer-${stamp()}-${Math.random()}`, -3))
      const out = await devshellInvoke(t.base, scanner, 'imageops_save', { fileId: f.file_id, expectedVersionNo: 1, ops: FIX })
      assert(out?.changed && out.result?.version_no === 2, `imageops_save：${JSON.stringify(out).slice(0, 300)}`)
      return { top, fileId: f.file_id, snaps: await snapshotsOf(scanner, f.file_id) }
    })

    await t.step('版本历史：并排对比 v1 → v2，两侧分块、按换算联动', async () => {
      await openFolder(page, t.shellBase, a.top.id, a.fileId)
      await click(page, `[data-file-id="${a.fileId}"]`, { button: 'right' })
      await click(page, '[data-testid=menu-view-original]')
      await waitViewer(page)
      await click(page, '[data-testid=viewer-compare]')
      await page.waitForSelector('[data-testid=original-viewer][data-compare=on] [data-testid=version-compare]:not([data-geo=loading])', { timeout: 20000 })
      await settled(page)
      const d = await compareData(page)
      assert(d.mode === 'side' && d.aligned === 'true' && d.align, `并排、有换算：${JSON.stringify({ mode: d.mode, aligned: d.aligned })}`)
      assert(d.left.sid === a.snaps[0].snapshot_id && d.right.sid === a.snaps[1].snapshot_id, '左 v1、右 v2')
      assert(d.left.mode === 'tiles' && d.right.mode === 'tiles', `两侧都是分块：${d.left.mode} ${d.right.mode}`)
      // 左边中心按换算过去 = 右边中心（差不到 1.5 个像素）；1 个左边像素在屏幕上 = scale 个右边像素。
      const wl = a.snaps[0].width_px
      const wr = a.snaps[1].width_px
      const [m0, m1, m2, m3, m4, m5] = d.align
      const xl = d.left.center[0] * wl
      const yl = d.left.center[1] * wl
      const dx = m0 * xl + m2 * yl + m4 - d.right.center[0] * wr
      const dy = m1 * xl + m3 * yl + m5 - d.right.center[1] * wr
      const scale = (d.left.zoom * d.left.width) / wl / (Math.hypot(m0, m1) * ((d.right.zoom * d.right.width) / wr))
      assert(Math.hypot(dx, dy) < 1.5 && Math.abs(scale - 1) < 0.005, `联动：中心差 (${dx.toFixed(2)}, ${dy.toFixed(2)})，像素比 ${scale.toFixed(4)}`)
      await t.shot(page, 'compare')
    })

    await t.step('差异：客户端算出擦掉的地方', async () => {
      await click(page, '[data-testid=compare-mode-diff]')
      await page.waitForSelector('[data-testid=version-compare][data-diff=ready], [data-testid=version-compare][data-diff=error]', { timeout: 90000 })
      const legend = await page.$eval('[data-testid=compare-diff-legend]', (e) => ({ more: Number(e.dataset.more), less: Number(e.dataset.less) }))
      const boxes = await page.$$eval('[data-testid=diff-box]', (els) => els.length)
      assert(legend.less >= 1 && boxes === legend.more + legend.less, `差异：${JSON.stringify(legend)}，框 ${boxes} 个`)
      await t.shot(page, 'diff')
    })
  },
}
