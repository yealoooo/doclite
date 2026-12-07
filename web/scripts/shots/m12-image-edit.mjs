// 编辑器（M17-3，requirements 5.12"编辑器""入口"；Mockup doclite-image-review-redesign.html）的截图和断言。
//
//   cd web && DOCLITE_SERVER=http://127.0.0.1:<server 端口> npm run dev -- --port <vite 端口> --strictPort   # 或 build + preview
//   cd client && go run ./cmd/devshell -web http://127.0.0.1:<vite 端口> -listen 127.0.0.1:<端口> -cache <临时目录>
//   INIT_ADMIN_PASSWORD=admin123456 npm run screenshots -- --spec scripts/shots/m12-image-edit.mjs --base http://127.0.0.1:<devshell 的端口>
//
// 前端地址是 devshell（壳模式）。修图的桥命令不在页面里模拟：经 devshell 走客户端的真实现（scripts/lib/wails-mock.mjs 的
// installImageOpsBridge → POST /__devshell/invoke），合成、检测、预览、保存都是客户端的 Go 代码，保存真的发到 server。
// 要先有 `npm run seed` 的 DEMO-A 和演示账号（demo_scanner、demo_manager、demo_reviewer，密码 demo123456）。脚本在 DEMO-A 根下建
// 「截图验证 M17-3 编辑器 <时间>」传 10 页：P_01、P_02、P_06、P_07 是扫歪了带黑边的彩色页（scripts/lib/skewed-page.mjs；发黄的纸，
// 自动纠斜、去黑边测得出东西），P_03 同样、已驳回，P_04 是端正的灰度页（自动的没有可做的），P_05 是 1 位黑白的页，P_08 分给审核员待审，
// P_09 是端正的彩色页：红头（红色的标题、一道红线），右下角有红色的圆章（印章增强看得出变化；M19-6 起只加深章，红头不变），
// P_10 同 P_01（清理背景用，M23-2）。
// 跑完最后一张（含 --only 选的）后删掉（软删除），可以反复跑。
//
// 截图（docs/screenshots/m17/，或 --out；每一张 m17-edit-* 是这一步做完后的画面，步骤中间的画面另存成 m17-editor-*）：
// - m17-edit-enter：/files 右键"修图…"原地进入编辑器（不是弹窗，盖住内容区）：工具栏"取消 · ‹ › · 文件名 · 撤销 重做 · 原图 ·
//   完成"，操作栏三组按钮（颜色组有印章增强、文字增强）、三个滑杆、"还没有操作"、"全部还原""历史版本"；没有操作时取消直接回去；
//   选择栏"修图"（选了一页）也进。
// - m17-edit-ops：自动纠斜（记一行）→ 去黑边（行上裁掉 / 涂白）→ 自动摆正（没测出东西，不记行，toast）→ 去噪（行上轻中重，改成重）
//   → 右转 → 亮度滑杆 +20（记一行）、拖回 0（这一行消失）→ 撤销、重做（按钮和 Ctrl/⌘+Z、Shift）→ 删一行 → 按住"原图"
//   （m17-editor-original）→ 全部还原 → 有操作时取消先确认（m17-editor-cancel-confirm）。
// - m17-edit-crop：裁剪…在图上拖框（m17-editor-crop）→ 确定记一行、图变小 → 行上改涂白、尺寸回去；擦除…画两个框记"擦除 2 处"；
//   黑白：行上自动 / 手动阈值。
// - m17-edit-save：自动纠斜 + 去黑边 → 完成：出新版本 v2（edit_ops 里是合成的参数），回到 /files；再打开看到的是现在的样子、操作是空的；
//   Ctrl/⌘+S 也是完成。
// - m17-edit-versions：历史版本（有操作先确认放弃）：从新到旧、标出当前；点 v1 在中间看它；"恢复为当前"出 v3（restore）。
// - m17-edit-conflict：完成时这一页已经有新版本 → "这一页已经有新版本（v2），请重新打开再修"，什么都不存；"重新打开"后是 v2。
// - m17-edit-bw：1 位黑白的页：去书脊阴影、去底色、锐化、印章增强、文字增强置灰，说明气泡写原因。
// - m18-edit-seal（M18-4c）：彩色带章的页：进编辑器时问一次 imageops_models（这次会话里留着）；印章增强记一行、默认中、行上改重，
//   行下"会改变原貌"，预览真的变了（章的像素）；文字增强：imageops_models 说能用时同样做一遍（M18-4b 合并后），调不通或说用不了时
//   置灰、气泡写原因；完成后 edit_ops 里有 seal（和 text_enhance）。M19-6：进编辑器时问一次 imageops_seals（devshell 连的 server
//   要带版面模型），印章增强能点、气泡写"只加深印章"；章框是服务端找的（settings 的 seals 一个框），只有章变了、红头一个像素不变
//   （m19-editor-seal-box）；存下的参数里有 seals。
// - m19-edit-seal-none（M19-6）：彩色、没有章的页（P_01）：印章增强提示"印章增强：这一页没找到章"，不记行。
// - m19-edit-seal-off（M19-6）：服务器上找印章用不了（imageops_seals 回不能，页面里模拟）：印章增强置灰、气泡写它给的原因；文字增强
//   不因此置灰。
// - m18-edit-gray：灰度的页：印章增强置灰"灰度图做不了"，底下写一句；文字增强不因为灰度置灰。
// - m18-edit-no-ops2：客户端没有能力 imageops2：不显示印章增强、文字增强，不问 imageops_models。
// - m23-edit-clean（M23-2）：操作栏最上面（"校正"之上）整行宽的"清理背景"，说明气泡写做哪几步、测不出的跳过；在 P_10（发黄、歪、带黑边）
//   上点：一次预览带上 7 步，测不出的（自动摆正等）不记行，记下的几行和预览的结果一一对应（去掉的之后按留下的这一串又取了一次预览），
//   提示"清理背景：做了 n 步；没做：…（原因）"（出在大图区域底部中间，m23-editor-clean）；撤销一次回到空的，重做回来；再点一次"清理背景：已经是这样了"、
//   不重复加；去噪改重、删掉去底色那一行后再点，只加回去底色、去噪还是重；完成后 v2 的参数和处理记录对得上，再打开 v2 点一次是
//   "清理背景：这一页不用处理"（做过的几步参数没变，不记）。1 位黑白的 P_05：去书脊
//   阴影、去底色不发给壳，提示里写"（黑白图做不了）"（m23-editor-clean-bw）。
// - m20-edit-flows（M20-1）：服务器上显示为按钮的流程都是按钮（预置的清理背景在前），不显示为按钮的没有，原地编辑器里没有"···"；
//   说明气泡写做哪几步（参数不是默认的写在括号里）；点一个流程：提示的开头是它的名字，整个算一步撤销（m20-editor-flows）。
//   页面之外建的两个流程做完删掉。m20-edit-old-server：旧服务器（流程接口 404，页面里模拟）只有内置的清理背景。
// - m17-edit-rescan：/scan 待重扫的"修图"原地进入；操作栏底部写"保存后回到 … 那里重新审核（第 2 轮）"；完成后这一页离开待重扫。
// - m17-edit-viewer：看原图对话框工具栏的"修图"进编辑器，取消后回到看原图。
// - m17-edit-nav：‹ › 换一页；有操作先确认。
// - m17-edit-review：/review 键 E 原地进入，右转 → 完成，回到审核台还是这一页、看的是 v2。
// - m17-edit-unavailable：浏览器里"请在客户端中使用"；客户端没有 imageops 时"请升级客户端"。

import {
  act,
  alertText,
  assert,
  BASE,
  baseContext,
  bwBytes,
  canvasData,
  CLEAN_LABEL,
  CLEAN_STEPS,
  CLEAN_BTN,
  CLEAN_TIP,
  cleanBytes,
  click,
  clickClean,
  clickFlow,
  flowButtons,
  noteInCanvas,
  confirmAlert,
  demoPassword,
  dragOnImage,
  editPage,
  hoverTip,
  IDLE,
  keepPreview,
  nothingReason,
  ONLY,
  opButtons,
  opRows,
  opsCalls,
  opsEvents,
  OUT,
  pixelsChanged,
  pixelsChangedIn,
  REV,
  SCANNER,
  sealBytes,
  setSlider,
  shellInit,
  skewedBytes,
  sleep,
  snapshotsOf,
  stamp,
  text,
  toasts,
  uploadPage,
  waitCanvas,
  waitToast,
} from '../lib/imageops-shots.mjs'
import { ALL_CAPABILITIES, resetDevshellBridge } from '../lib/wails-mock.mjs'

let ctxPromise = null
let temp = null

function context() {
  ctxPromise ??= (async () => {
    await resetDevshellBridge(BASE)
    const ctx = await baseContext()
    const name = `截图验证 M17-3 编辑器 ${stamp()}`
    const top = await ctx.admin('POST', '/api/folders', { parent_id: ctx.project.root_folder_id, folder_name: name, remark: 'M17-3 截图脚本临时建的，做完会删掉' })
    temp = { id: top.id, name }
    const seed = `M17-3 ${stamp()} ${Math.random()}`
    const files = {}
    const put = async (key, fname, bytes) => {
      const res = await uploadPage(ctx.scanner, top.id, fname, bytes)
      files[key] = { file_id: res.file_id, file_name: res.file_name }
    }
    await put('P_01', 'P_01.jpg', skewedBytes(`${seed}#1`, -3))
    await put('P_02', 'P_02.jpg', skewedBytes(`${seed}#2`, 2))
    await put('P_03', 'P_03.jpg', skewedBytes(`${seed}#3`, -2))
    await put('P_04', 'P_04.png', cleanBytes(seed, 4))
    await put('P_05', 'P_05.png', bwBytes(`${seed}#5`))
    await put('P_06', 'P_06.jpg', skewedBytes(`${seed}#6`, -3))
    await put('P_07', 'P_07.jpg', skewedBytes(`${seed}#7`, 3))
    await put('P_08', 'P_08.jpg', skewedBytes(`${seed}#8`, -2))
    await put('P_09', 'P_09.png', sealBytes(seed, 9))
    await put('P_10', 'P_10.jpg', skewedBytes(`${seed}#10`, 2.5))
    // P_03 驳回；P_08 分给审核员待审。
    await ctx.mgr('POST', `/api/projects/${ctx.project.id}/review-assignments`, { reviewer_id: ctx.reviewer.id, file_ids: [files.P_03.file_id, files.P_08.file_id] })
    await ctx.rev('POST', `/api/files/${files.P_03.file_id}/review`, { result: 'rejected', reject_reasons: ['skew'] })
    return { ...ctx, top, files, F: (k) => files[k], seed }
  })()
  return ctxPromise
}

async function dropTemp() {
  if (!temp || !ctxPromise) return
  const ctx = await ctxPromise.catch(() => null)
  if (ctx) await ctx.admin('DELETE', `/api/folders/${temp.id}`, undefined, { allow: [404] })
  console.log(`  已删除临时文件夹「${temp.name}」`)
  temp = null
}

// ---------- 页面上的操作 ----------

async function openFiles(page) {
  const ctx = await context()
  const origin = new URL(page.url()).origin
  await page.goto(`${origin}/files?folder=${ctx.top.id}`, { waitUntil: IDLE })
  await page.waitForSelector(`[data-file-id="${ctx.F('P_01').file_id}"]`, { timeout: 20000 })
  await sleep(300)
}

/** /files 右键一页 →"修图…"。 */
async function menuEdit(page, fileId) {
  await page.click(`[data-file-id="${fileId}"]`, { button: 'right' })
  await click(page, '[data-testid=menu-edit-image]')
}

/** 等编辑器打开这一页、预览出来。 */
async function waitEditor(page, fileId) {
  await page.waitForFunction((fid) => document.querySelector('[data-testid=image-editor]')?.dataset.fileId === fid, { timeout: 15000, polling: 50 }, fileId)
  await waitCanvas(page)
}

async function openEditor(page, key) {
  const ctx = await context()
  await openFiles(page)
  await menuEdit(page, ctx.F(key).file_id)
  await waitEditor(page, ctx.F(key).file_id)
  return ctx
}

function editorData(page) {
  return page.evaluate(() => {
    const el = document.querySelector('[data-testid=image-editor]')
    if (!el) return null
    const q = (id) => el.querySelector(`[data-testid=${id}]`)
    return {
      ...el.dataset,
      title: q('edit-title')?.textContent.trim(),
      undo: !q('edit-undo')?.disabled,
      redo: !q('edit-redo')?.disabled,
      done: !q('edit-done')?.disabled,
      message: q('edit-message')?.textContent.trim() ?? null,
      empty: !!q('ops-empty'),
      sliders: Object.fromEntries([...el.querySelectorAll('[data-testid=slider-value]')].map((s) => [s.dataset.kind, s.textContent.trim()])),
    }
  })
}

async function waitClosed(page) {
  await page.waitForFunction(() => !document.querySelector('[data-testid=image-editor]'), { timeout: 30000, polling: 50 })
  await sleep(200)
}

const key = (page, k, mods = []) =>
  (async () => {
    for (const m of mods) await page.keyboard.down(m)
    await page.keyboard.press(k)
    for (const m of mods.reverse()) await page.keyboard.up(m)
    await sleep(120)
  })()

const shell = (name, user, prepare, extra = {}) => ({
  name,
  path: '/files',
  shell: true,
  waitUntil: IDLE,
  init: async (page) => shellInit(page, await context(), user, extra.init),
  prepare,
  ...extra.shot,
})

const shots = [
  shell('m17-edit-enter', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_01')
    let d = await editorData(page)
    assert(d.title === 'P_01.jpg' && d.version === '1' && !d.dirty && d.empty, `进入编辑器：${JSON.stringify(d)}`)
    assert(!d.undo && !d.redo && d.done, `没有操作时撤销、重做不能点，完成能点：${JSON.stringify(d)}`)
    assert(d.sliders.angle === '0°' && d.sliders.brightness === '0' && d.sliders.contrast === '0', `滑杆都在 0：${JSON.stringify(d.sliders)}`)
    // 不是弹窗：没有 dialog，编辑器盖在内容区里（侧栏还在）。
    const shape = await page.evaluate(() => {
      const ed = document.querySelector('[data-testid=image-editor]').getBoundingClientRect()
      const main = document.querySelector('#page-main').getBoundingClientRect()
      return {
        dialog: !!document.querySelector('[role=dialog][data-state=open]'),
        fills: Math.abs(ed.left - main.left) < 1 && Math.abs(ed.width - main.width) < 1 && Math.abs(ed.height - main.height) < 1,
        buttons: [...document.querySelectorAll('[data-testid=op-btn]')].map((b) => b.textContent.trim()),
        groups: [...document.querySelectorAll('[data-testid=ops-panel] h4')].map((h) => h.textContent.trim()),
        switches: document.querySelectorAll('[data-testid=ops-panel] [role=switch], [data-testid=ops-panel] input[type=checkbox]').length,
        prevNext: !!document.querySelector('[data-testid=edit-prev]') && !!document.querySelector('[data-testid=edit-next]'),
      }
    })
    assert(!shape.dialog && shape.fills, `原地进入、占满内容区：${JSON.stringify(shape)}`)
    assert(
      // M22-3 起（能力 imageops6）清理组有"照片框…"、颜色组有"章框…"。
      shape.buttons.join(' ') === '左转 右转 自动摆正 自动纠斜 去黑边 裁剪… 展平书页 去书脊阴影 去装订孔 擦除… 照片框… 去噪 去底色 灰度 黑白 锐化 印章增强 章框… 文字增强',
      `动作按钮：${shape.buttons.join(' ')}`,
    )
    assert(shape.groups.join(' ') === '校正 清理 颜色 本次操作' && shape.switches === 0 && shape.prevNext, `三组、没有开关、有 ‹ ›：${JSON.stringify(shape)}`)
    await page.screenshot({ path: `${OUT}/m17-editor-enter.png` })
    console.log('  ✓ /files 右键"修图…"原地进入：工具栏、三组 19 个动作按钮（颜色组有印章增强、文字增强；照片框…、章框…）、三个滑杆、"还没有操作"，没有开关、不是弹窗')
    // 没有操作：取消直接回去。
    await click(page, '[data-testid=edit-cancel]')
    await waitClosed(page)
    // 选择栏"修图"（选了一页）。
    await page.click(`[data-file-id="${ctx.F('P_02').file_id}"]`)
    await click(page, '[data-testid=bar-edit-image]')
    await waitEditor(page, ctx.F('P_02').file_id)
    d = await editorData(page)
    assert(d.title === 'P_02.jpg', `选择栏"修图"：${JSON.stringify(d)}`)
    // 没有操作时"完成"等于取消。
    await click(page, '[data-testid=edit-done]')
    await waitClosed(page)
    assert((await opsCalls(page, 'imageops_save')).length === 0, '没有操作时完成不保存')
    console.log('  ✓ 没有操作时取消、完成都直接回去；选择栏"修图"（选了一页）同样进编辑器')
  }),

  shell('m17-edit-ops', SCANNER, async (page) => {
    await openEditor(page, 'P_01')
    await act(page, 'deskew')
    let rows = await opRows(page)
    assert(rows.length === 1 && rows[0].label === '自动纠斜' && rows[0].status === 'applied', `自动纠斜记一行：${JSON.stringify(rows)}`)
    let pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.args.ops.length === 1 && pv.args.ops[0].type === 'deskew' && Math.abs(pv.result.results[0].value - 3) < 0.6, `壳测出的角度：${JSON.stringify(pv.result.results)}`)
    const full = await canvasData(page)
    await act(page, 'crop_auto')
    rows = await opRows(page)
    const cut = await canvasData(page)
    assert(rows.length === 2 && rows[1].label === '去黑边' && rows[1].on.join() === '裁掉' && cut.w < full.w && cut.h < full.h, `去黑边：${JSON.stringify(rows)} ${cut.w}×${cut.h}`)
    // 自动摆正：测不出东西，不记行，toast。
    await act(page, 'orient')
    await waitToast(page, '自动摆正')
    // 测出来和现在一样 → "方向已经是正的"；测不出（value 为 null）→ "测不出这一页的方向"（M17-7）。
    const orient = (await opsCalls(page, 'imageops_preview')).at(-1).result.results.at(-1)
    const orientText = orient.value === null ? '测不出这一页的方向' : '方向已经是正的'
    assert(orient.status === 'nothing' && (await toasts(page)).some((t) => t.includes(`自动摆正：${orientText}`)), `自动摆正的提示（${JSON.stringify(orient)}）：${(await toasts(page)).join(' | ')}`)
    rows = await opRows(page)
    assert(rows.length === 2, `没测出东西的不记行：${JSON.stringify(rows)}；toast：${(await toasts(page)).join(' | ')}`)
    // 去噪：默认中，行上改成重。
    await act(page, 'despeckle')
    rows = await opRows(page)
    assert(rows[2].label === '去噪' && rows[2].on.join() === '中', `去噪默认中：${JSON.stringify(rows[2])}`)
    await click(page, '[data-testid=op-row][data-type=despeckle] [data-testid=op-level][data-level=large]')
    await waitCanvas(page)
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.args.ops[2].level === 'large' && pv.result.settings_after.despeckle === 'large', `改成重：${JSON.stringify(pv.args.ops)}`)
    // 再点一次去噪：已经是这样了，不记行。
    await act(page, 'despeckle')
    assert((await opRows(page)).length === 3, '重复的不记行')
    await act(page, 'rotate-right')
    // 亮度滑杆：只记一行，回到 0 这一行消失。
    await setSlider(page, 'brightness', 12)
    await setSlider(page, 'brightness', 20)
    rows = await opRows(page)
    assert(rows.length === 5 && rows[4].label === '亮度' && rows[4].value === '+20', `亮度记一行：${JSON.stringify(rows)}`)
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.result.settings_after.adjust?.brightness === 20 && pv.result.settings_after.rotate === 90, `合成的参数：${JSON.stringify(pv.result.settings_after)}`)
    await page.screenshot({ path: `${OUT}/m17-editor-ops.png` })
    await setSlider(page, 'brightness', 0)
    rows = await opRows(page)
    assert(rows.length === 4 && rows.at(-1).label === '右转', `亮度回到 0 这一行消失：${JSON.stringify(rows)}`)
    console.log('  ✓ 自动纠斜、去黑边（裁掉）、去噪（中→重）、右转各记一行；自动摆正没测出东西不记行并 toast；亮度滑杆只记一行，回到 0 消失')

    // 撤销、重做：按钮和键盘。（亮度：+12、+20 是两次拖动，回到 0 一次。）
    await click(page, '[data-testid=edit-undo]')
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.at(-1).value === '+20', `撤销：亮度回到 +20：${JSON.stringify(rows)} ${JSON.stringify(await editorData(page))}`)
    await key(page, 'z', ['Control'])
    await key(page, 'z', ['Control'])
    await key(page, 'z', ['Control'])
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.length === 3 && rows.at(-1).label === '去噪', `Ctrl+Z 三次：${JSON.stringify(rows)}`)
    await key(page, 'z', ['Control', 'Shift'])
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.length === 4 && rows.at(-1).label === '右转', `Ctrl+Shift+Z 重做：${JSON.stringify(rows)}`)
    await click(page, '[data-testid=edit-redo]')
    await waitCanvas(page)
    assert((await opRows(page)).length === 5, '重做按钮')
    await click(page, '[data-testid=edit-undo]')
    await waitCanvas(page)
    // 删一行（去噪）。
    await click(page, '[data-testid=op-row][data-type=despeckle] [data-testid=op-remove]')
    await waitCanvas(page)
    rows = await opRows(page)
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(rows.map((r) => r.label).join() === '自动纠斜,去黑边,右转' && !pv.result.settings_after.despeckle, `删一行：${JSON.stringify(rows)}`)
    console.log('  ✓ 撤销、重做（按钮、Ctrl+Z、Ctrl+Shift+Z）；删掉"去噪"那一行，其余的照旧')

    // 滑杆两头的 − / +：每点一下走一格，连着点算一步。
    for (let i = 0; i < 2; i++) {
      await click(page, '[data-testid=slider-plus][data-kind=contrast]')
      await sleep(350)
      await waitCanvas(page)
    }
    rows = await opRows(page)
    assert(rows.length === 4 && rows[3].label === '对比度' && rows[3].value === '+2', `点两下 +：${JSON.stringify(rows)}`)
    await click(page, '[data-testid=slider-minus][data-kind=contrast]')
    await sleep(350)
    await waitCanvas(page)
    assert((await opRows(page))[3].value === '+1', '点一下 −')
    await page.screenshot({ path: `${OUT}/m17-editor-nudge.png` })
    await click(page, '[data-testid=edit-undo]')
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.map((r) => r.label).join() === '自动纠斜,去黑边,右转', `连着点的三下一次撤销掉：${JSON.stringify(rows)}`)
    console.log('  ✓ 对比度两头的 − / +：+2 → +1，连着点算一步，撤销一次回去')

    // 按住"原图"：看打开时的样子。
    const after = await canvasData(page)
    const hold = await page.$('[data-testid=edit-hold-original]')
    const hb = await hold.boundingBox()
    await page.mouse.move(hb.x + hb.width / 2, hb.y + hb.height / 2)
    await page.mouse.down()
    await sleep(250)
    const orig = await canvasData(page)
    assert(orig.showing === 'original' && orig.src !== after.src, `按住原图：${JSON.stringify(orig)}`)
    await page.screenshot({ path: `${OUT}/m17-editor-original.png` })
    await page.mouse.up()
    await sleep(150)
    assert((await canvasData(page)).showing === 'ops', '松开回到操作后的样子')
    // 按住空格同样。
    await page.keyboard.down('Space')
    await sleep(200)
    assert((await canvasData(page)).showing === 'original', '按住空格看原图')
    await page.keyboard.up('Space')
    console.log('  ✓ 按住"原图"（或空格）看打开时的样子，松开回来')

    // 有操作时取消先确认。
    await click(page, '[data-testid=edit-cancel]')
    const t = await alertText(page)
    assert(t.includes('放弃这次的操作'), `取消的确认：${t}`)
    await page.screenshot({ path: `${OUT}/m17-editor-cancel-confirm.png` })
    await confirmAlert(page, '取消')
    assert(!!(await editorData(page)), '不放弃：还在编辑器里')
    // 全部还原。
    await click(page, '[data-testid=ops-reset]')
    await waitCanvas(page)
    const d = await editorData(page)
    assert(d.empty && !d.dirty && d.undo, `全部还原：${JSON.stringify(d)}`)
    await click(page, '[data-testid=edit-cancel]')
    await waitClosed(page)
    assert((await opsCalls(page, 'imageops_save')).length === 0, '取消不保存')
    console.log('  ✓ 有操作时取消先确认放弃；全部还原回到打开时的样子（可以撤销）')
  }),

  shell('m17-edit-crop', SCANNER, async (page) => {
    await openEditor(page, 'P_02')
    const full = await canvasData(page)
    await click(page, '[data-testid=op-btn][data-op=crop]')
    await page.waitForSelector('[data-testid=frame-bar]', { timeout: 5000 })
    assert(await page.$eval('[data-testid=frame-confirm]', (b) => b.disabled), '还没画框不能确定')
    await dragOnImage(page, 0.2, 0.15, 0.8, 0.7)
    await page.waitForSelector('[data-testid=crop-box]', { timeout: 5000 })
    await page.screenshot({ path: `${OUT}/m17-editor-crop.png` })
    await click(page, '[data-testid=frame-confirm]')
    await sleep(100)
    await waitCanvas(page)
    let rows = await opRows(page)
    let pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    const op = pv.args.ops[0]
    assert(rows.length === 1 && rows[0].label === '裁剪' && rows[0].on.join() === '裁掉', `裁剪记一行：${JSON.stringify(rows)}`)
    // 坐标是看到的图上的全尺寸像素。
    const near = (a, b) => Math.abs(a - b) <= 12
    assert(op.type === 'crop' && near(op.x, 1240 * 0.2) && near(op.y, 1754 * 0.15) && near(op.w, 1240 * 0.6) && near(op.h, 1754 * 0.55), `框的坐标：${JSON.stringify(op)}`)
    const cut = await canvasData(page)
    assert(near(cut.w, op.w) && near(cut.h, op.h), `裁掉后预览的尺寸：${cut.w}×${cut.h}`)
    await click(page, '[data-testid=op-row][data-type=crop] [data-testid=op-mode][data-mode=fill]')
    await waitCanvas(page)
    const fill = await canvasData(page)
    assert(fill.w === full.w && fill.h === full.h, `涂白：尺寸不变 ${fill.w}×${fill.h}`)
    console.log(`  ✓ 裁剪…：拖框、确定，记一行（框 ${op.x},${op.y} ${op.w}×${op.h}，全尺寸像素）；裁掉后图变小，行上改涂白尺寸回去`)

    // 擦除…：画两个框，Esc 取消一次，再画。
    await click(page, '[data-testid=op-btn][data-op=erase]')
    await dragOnImage(page, 0.1, 0.1, 0.2, 0.16)
    await key(page, 'Escape')
    assert(!(await page.$('[data-testid=frame-bar]')) && (await opRows(page)).length === 1, 'Esc 取消框选')
    await click(page, '[data-testid=op-btn][data-op=erase]')
    await dragOnImage(page, 0.1, 0.1, 0.2, 0.16)
    await dragOnImage(page, 0.6, 0.8, 0.75, 0.86)
    assert((await page.$$('[data-testid=erase-box]')).length === 2, '两个擦除框')
    await key(page, 'Enter')
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.length === 2 && rows[1].label === '擦除' && rows[1].value === '2 处', `擦除记一行：${JSON.stringify(rows)}`)
    assert(rows[0].caution === null && rows[1].caution === '只擦污渍、黑线、装订孔，批注、印章和字不要擦', `擦除那一行下面的提醒：${JSON.stringify(rows)}`)
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(pv.result.settings_after.erase?.length === 2, `合成的擦除框：${JSON.stringify(pv.result.settings_after.erase)}`)

    // 黑白：自动阈值 → 手动。
    await act(page, 'binarize')
    rows = await opRows(page)
    assert(rows[2].label === '黑白' && rows[2].on.join() === '自动', `黑白默认自动：${JSON.stringify(rows[2])}`)
    await click(page, '[data-testid=op-threshold-mode][data-mode=manual]')
    await waitCanvas(page)
    const th = Number(await page.$eval('[data-testid=op-threshold]', (el) => el.value))
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(th >= 1 && th <= 255 && pv.args.ops[2].threshold === th && pv.result.preview.color_mode === 'bw', `手动阈值：${th} ${JSON.stringify(pv.args.ops[2])}`)
    await page.screenshot({ path: `${OUT}/m17-editor-rows.png` })
    await act(page, 'sharpen')
    rows = await opRows(page)
    assert(rows[2].caution === '红章会变黑' && rows[3]?.label === '锐化' && rows[3].caution === '会改变原貌', `黑白、锐化那一行下面的提醒：${JSON.stringify(rows)}`)
    assert(await page.$eval('[data-testid=op-caution]', (el) => el.classList.contains('text-warn')), '提醒是橙色小字')
    console.log(`  ✓ 擦除…画两个框记"擦除 2 处"（Esc 取消、Enter 确定）；黑白默认自动阈值，行上改手动（${th}）；擦除、黑白、锐化的行下面有橙色提醒`)
  }),

  shell('m17-edit-save', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_01')
    const fid = ctx.F('P_01').file_id
    await act(page, 'deskew')
    await act(page, 'crop_auto')
    await click(page, '[data-testid=edit-done]')
    await waitClosed(page)
    await waitToast(page, '已保存为新版本 v2')
    const save = (await opsCalls(page, 'imageops_save')).at(-1)
    assert(save.args.expectedVersionNo === 1 && save.args.ops.length === 2 && save.result.changed && save.result.result.version_no === 2, `imageops_save：${JSON.stringify(save.args)}`)
    // 保存的进度是壳发的事件（经 devshell 推过来）。
    const phases = (await opsEvents(page, 'imageedit:progress')).filter((e) => e.file_id === fid).map((e) => e.phase)
    assert(phases[0] === 'downloading' && phases.includes('uploading'), `imageedit:progress：${JSON.stringify([...new Set(phases)])}`)
    const snaps = await snapshotsOf(ctx, fid)
    const s = snaps.at(-1).edit_ops?.settings
    assert(snaps.length === 2 && snaps[1].snapshot_type === 'edit' && s?.deskew?.auto && s.crop?.mode === 'cut', `server 上的新版本：${JSON.stringify(snaps.at(-1).edit_ops)}`)
    // 回到 /files：这一页是 v2。
    await page.waitForFunction((id) => !!document.querySelector(`[data-file-id="${id}"]`), { timeout: 10000 }, fid)
    await sleep(600)
    await page.screenshot({ path: `${OUT}/m17-editor-saved.png` })
    console.log(`  ✓ 完成：出新版本 v2（edit，参数是合成的 纠斜 ${s.deskew.angle}° + 裁剪 ${s.crop.w}×${s.crop.h}），回到 /files`)

    // 再打开：看到的是现在的样子，操作是空的、滑杆在 0（不显示以前做过什么）。
    await menuEdit(page, fid)
    await waitEditor(page, fid)
    const d = await editorData(page)
    const c = await canvasData(page)
    assert(d.version === '2' && d.empty && d.sliders.angle === '0°' && c.w === s.crop.w && c.h === s.crop.h, `再打开：${JSON.stringify(d)} ${c.w}×${c.h}`)
    // 接着做：右转，Ctrl+S 完成。合成 = 以前的参数 + 这次的操作。
    await act(page, 'rotate-right')
    await key(page, 's', ['Control'])
    await waitClosed(page)
    const snaps2 = await snapshotsOf(ctx, fid)
    const s2 = snaps2.at(-1).edit_ops?.settings
    assert(snaps2.length === 3 && s2.rotate === 90 && s2.deskew && s2.crop && snaps2[2].base_snapshot_id === snaps2[0].snapshot_id, `接着修：${JSON.stringify(s2)}`)
    console.log('  ✓ 再打开是现在的样子（v2、操作空、滑杆 0）；右转后 Ctrl+S 完成出 v3，参数 = 以前的 + 这次的，仍从原图生成')
  }),

  shell('m17-edit-versions', SCANNER, async (page) => {
    const ctx = await context()
    const fid = ctx.F('P_07').file_id
    await editPage(ctx.scanner, fid, 1, { rotate: 180 }, skewedBytes(`${ctx.seed}#7b`, 1))
    await openFiles(page)
    await menuEdit(page, fid)
    await waitEditor(page, fid)
    // 有操作时进历史版本先确认放弃。
    await act(page, 'grayscale')
    await click(page, '[data-testid=ops-versions]')
    assert((await alertText(page)).includes('放弃没保存的操作'), '有操作时进历史版本先确认')
    await confirmAlert(page, '放弃')
    await page.waitForSelector('[data-testid=ops-panel][data-pane=versions] [data-testid=edit-version]', { timeout: 10000 })
    await waitCanvas(page)
    let list = await page.$$eval('[data-testid=edit-version]', (els) => els.map((el) => ({ v: el.dataset.version, cur: el.dataset.current === 'true', text: el.textContent.replace(/\s+/g, ' ').trim() })))
    assert(list.length === 2 && list[0].v === '2' && list[0].cur && list[0].text.includes('修图') && list[1].v === '1' && list[1].text.includes('原始上传'), `历史版本：${JSON.stringify(list)}`)
    const now = await canvasData(page)
    await click(page, '[data-testid=edit-version][data-version="1"]')
    await page.waitForFunction(() => document.querySelector('[data-testid=edit-canvas]')?.dataset.showing === 'version', { timeout: 10000 })
    await sleep(300)
    const v1 = await canvasData(page)
    assert(v1.src !== now.src, '点 v1 在中间看它')
    await page.screenshot({ path: `${OUT}/m17-editor-versions.png` })
    await click(page, '[data-testid=edit-version][data-version="1"] [data-testid=version-restore]')
    assert((await alertText(page)).includes('把 v1 恢复为当前版本'), '恢复先确认')
    await confirmAlert(page, '恢复')
    await waitToast(page, '已恢复，新版本 v3')
    await page.waitForFunction(() => document.querySelectorAll('[data-testid=edit-version]').length === 3, { timeout: 10000 })
    list = await page.$$eval('[data-testid=edit-version]', (els) => els.map((el) => ({ v: el.dataset.version, cur: el.dataset.current === 'true', text: el.textContent.replace(/\s+/g, ' ').trim() })))
    const snaps = await snapshotsOf(ctx, fid)
    assert(list[0].v === '3' && list[0].cur && list[0].text.includes('恢复为 v1') && snaps.at(-1).snapshot_type === 'restore', `恢复后：${JSON.stringify(list)}`)
    // 恢复后的第一次预览带 fresh，壳重读当前版本：是恢复出来的 v3（v1 没有参数；v2 是转了 180° 的），不是它记着的 v2。
    await page.waitForFunction(() => document.querySelector('[data-testid=image-editor]')?.dataset.version === '3', { timeout: 10000, polling: 50 })
    const after = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(after.args.fresh === true && after.result?.version_no === 3 && after.result.snapshot_id === snaps.at(-1).snapshot_id && !after.result.settings_before.rotate && !after.result.settings_after.rotate, `恢复后的预览：${JSON.stringify({ args: after.args, v: after.result?.version_no, before: after.result?.settings_before })}`)
    assert((await opsCalls(page, 'imageops_save')).length === 0, '恢复不再借 imageops_save 让壳作废版本')
    await click(page, '[data-testid=versions-back]')
    await waitCanvas(page)
    const d = await editorData(page)
    assert(d.version === '3' && d.empty, `回到操作：${JSON.stringify(d)}`)
    console.log('  ✓ 历史版本：有操作先确认放弃；从新到旧、标出当前；点 v1 在中间看；"恢复为当前"出 v3（restore），列表写"恢复为 v1"')
  }),

  shell('m17-edit-conflict', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_06')
    const fid = ctx.F('P_06').file_id
    await act(page, 'rotate-right')
    // 另一台客户端先修了这一页。
    await editPage(ctx.scanner, fid, 1, { rotate: 180 }, skewedBytes(`${ctx.seed}#6b`, 1))
    await click(page, '[data-testid=edit-done]')
    await page.waitForSelector('[data-testid=image-editor][data-save=conflict]', { timeout: 30000 })
    const d = await editorData(page)
    assert(/这一页已经有新版本（v2），请重新打开再修/.test(d.message), `409：${d.message}`)
    assert((await snapshotsOf(ctx, fid)).length === 2, '冲突时什么都不存')
    await page.screenshot({ path: `${OUT}/m17-editor-conflict.png` })
    await click(page, '[data-testid=edit-reopen]')
    await sleep(200)
    await waitCanvas(page)
    const d2 = await editorData(page)
    assert(d2.version === '2' && d2.empty && d2.save === 'idle' && !d2.message, `重新打开：${JSON.stringify(d2)}`)
    console.log(`  ✓ 完成时已有新版本：「${d.message}」，什么都没存；"重新打开"后是 v2、操作清空`)
  }),

  shell('m17-edit-bw', SCANNER, async (page) => {
    await openEditor(page, 'P_05')
    const off = await page.$$eval('[data-testid=op-btn]', (els) => els.filter((b) => b.disabled).map((b) => `${b.textContent.trim()}:${b.title}`))
    const note = await text(page, '[data-testid=ops-color-note]')
    assert(
      off.join() === '去书脊阴影:黑白图做不了,照片框…:黑白图做不了,去底色:黑白图做不了,锐化:黑白图做不了,印章增强:黑白图做不了,章框…:黑白图做不了,文字增强:黑白图做不了' &&
        note === '黑白图：去书脊阴影、去底色、锐化、印章增强、文字增强做不了',
      `黑白图置灰：${off.join()}；${note}`,
    )
    // 置灰的按钮上也出说明气泡。
    const tip = await hoverTip(page, '[data-testid=op-btn][data-op=sharpen]')
    assert(tip === '黑白图做不了', `置灰的按钮的说明气泡：${tip}`)
    await page.screenshot({ path: `${OUT}/m17-editor-bw.png` })
    console.log('  ✓ 1 位黑白的页：去书脊阴影、去底色、锐化、印章增强、文字增强置灰，说明气泡写"黑白图做不了"')
  }),

  shell('m18-edit-seal', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_09')
    const fid = ctx.F('P_09').file_id
    // 进编辑器时问一次模型能不能用。M18-4b 之前的客户端没有这条命令（unsupported），当成用不了。
    let models = await opsCalls(page, 'imageops_models')
    assert(models.length === 1, `进编辑器时问一次 imageops_models：${models.length} 次`)
    const m = models[0]
    const teOk = m.result?.available === true
    const teReason = teOk ? null : m.result?.reason || '这台电脑上用不了文字检测模型'
    // 进编辑器时问一次能不能找印章（M19-6，壳现问 server）；能点时气泡写"只加深印章"。
    await page.waitForFunction(() => document.querySelector('[data-testid=op-btn][data-op=seal]')?.getAttribute('title') === '只加深印章', { timeout: 40000 })
    const sealsCalls = await opsCalls(page, 'imageops_seals')
    assert(sealsCalls.length === 1 && sealsCalls[0].result?.available === true, `进编辑器时问一次 imageops_seals（server 要带版面模型）：${JSON.stringify(sealsCalls)}`)
    let btn = await opButtons(page)
    assert(!btn.seal.disabled && btn.seal.title === '只加深印章', `彩色的页上印章增强能点：${JSON.stringify(btn.seal)}`)
    assert(teOk ? !btn.text_enhance.disabled : btn.text_enhance.disabled && btn.text_enhance.title === teReason, `文字增强（imageops_models：${JSON.stringify(m.result ?? m.error)}）：${JSON.stringify(btn.text_enhance)}`)

    // 印章增强：记一行、默认中，行下"会改变原貌"；预览里章的像素变了。
    await keepPreview(page, 'before')
    await act(page, 'seal')
    let rows = await opRows(page)
    let pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(rows.length === 1 && rows[0].label === '印章增强' && rows[0].on.join() === '中' && rows[0].caution === '会改变原貌' && rows[0].status === 'applied', `印章增强记一行：${JSON.stringify(rows)}`)
    assert(pv.args.ops.at(-1).type === 'seal' && pv.args.ops.at(-1).level === 'medium' && pv.result.settings_after.seal === 'medium', `印章增强的操作和参数：${JSON.stringify({ ops: pv.args.ops, after: pv.result.settings_after })}`)
    // 章框是服务端找的（M19-6）：一个框，在右下角的章上（原图 1654×2339，章的圆心约 (1224, 2012)、半径约 165）。
    const box = pv.result.settings_after.seals?.[0]
    assert(pv.result.settings_after.seals?.length === 1 && box.x < 1224 && box.x + box.w > 1224 && box.y < 2012 && box.y + box.h > 2012 && box.w > 200 && box.w < 500, `章框：${JSON.stringify(pv.result.settings_after.seals)}`)
    await keepPreview(page, 'medium')
    const changedMedium = await pixelsChanged(page, 'before', 'medium')
    assert(changedMedium > 500, `印章增强后预览变了：${changedMedium} 个像素`)
    // 只有章变了：红头（标题和红线，图的上部）一个像素不变，章那一块变了。
    const head = await pixelsChangedIn(page, 'before', 'medium', { x0: 0, y0: 0, x1: 1, y1: 0.2 })
    const sealArea = await pixelsChangedIn(page, 'before', 'medium', { x0: 0.6, y0: 0.76, x1: 0.88, y1: 0.96 })
    assert(head === 0 && sealArea > 500 && sealArea === changedMedium, `红头不加深、只加深章：红头 ${head}、章 ${sealArea}、整张 ${changedMedium}`)
    await page.screenshot({ path: `${OUT}/m19-editor-seal-box.png` })
    // 行上改成重。
    await click(page, '[data-testid=op-row][data-type=seal] [data-testid=op-level][data-level=large]')
    await waitCanvas(page)
    pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    rows = await opRows(page)
    assert(rows[0].on.join() === '重' && pv.args.ops.at(-1).level === 'large' && pv.result.settings_after.seal === 'large', `改成重：${JSON.stringify({ rows, ops: pv.args.ops })}`)
    await keepPreview(page, 'large')
    const changedLarge = await pixelsChanged(page, 'medium', 'large')
    assert(changedLarge > 100, `中 → 重 预览又变了：${changedLarge} 个像素`)
    console.log(`  ✓ 印章增强：问了一次 imageops_seals（能找），记一行（默认中，行下"会改变原貌"），章框 ${JSON.stringify(box)}；预览 ${changedMedium} 个像素变了、都在章上，红头 0 个；行上改成重，又变了 ${changedLarge} 个`)

    // 文字增强。
    if (teOk) {
      await keepPreview(page, 'te-before')
      await act(page, 'text_enhance')
      rows = await opRows(page)
      assert(rows.length === 2 && rows[1].label === '文字增强' && rows[1].on.join() === '中' && rows[1].caution === '会改变原貌', `文字增强记一行：${JSON.stringify(rows)}`)
      await click(page, '[data-testid=op-row][data-type=text_enhance] [data-testid=op-level][data-level=small]')
      await waitCanvas(page)
      pv = (await opsCalls(page, 'imageops_preview')).at(-1)
      assert(pv.args.ops.at(-1).type === 'text_enhance' && pv.args.ops.at(-1).level === 'small' && pv.result.settings_after.text_enhance === 'small', `文字增强改成轻：${JSON.stringify(pv.args.ops)}`)
      await keepPreview(page, 'te-after')
      const changedTe = await pixelsChanged(page, 'te-before', 'te-after')
      assert(changedTe > 0, `文字增强后预览变了：${changedTe} 个像素`)
      console.log(`  ✓ 文字增强（模型能用）：记一行，默认中、行上改成轻，行下"会改变原貌"，预览 ${changedTe} 个像素变了`)
    } else {
      const tip = await hoverTip(page, '[data-testid=op-btn][data-op=text_enhance]')
      assert(tip === teReason, `文字增强的说明气泡：${tip}`)
      console.log(`  ✓ 文字增强：imageops_models ${m.error ? `调不通（${m.error.code ?? m.error.kind}）` : '说用不了'}，置灰、气泡写「${teReason}」（M18-4b 合并后完整跑）`)
    }
    await page.screenshot({ path: `${OUT}/m18-editor-seal.png` })

    // 完成：edit_ops 里是合成的 seal（和 text_enhance）。
    await click(page, '[data-testid=edit-done]')
    await waitClosed(page)
    await waitToast(page, '已保存为新版本 v2')
    const s = (await snapshotsOf(ctx, fid)).at(-1).edit_ops?.settings
    assert(s?.seal === 'large' && s.seals?.length === 1 && (teOk ? s.text_enhance === 'small' : !s.text_enhance), `server 上的新版本：${JSON.stringify(s)}`)
    // 再打开编辑器：模型的结果留着，不再问。
    await menuEdit(page, fid)
    await waitEditor(page, fid)
    models = await opsCalls(page, 'imageops_models')
    btn = await opButtons(page)
    assert(models.length === 1 && btn.text_enhance.disabled === !teOk, `再打开不再问 imageops_models：${models.length} 次`)
    console.log(`  ✓ 完成：v2 的参数 seal=large、seals 一个框${teOk ? '、text_enhance=small' : ''}；再打开编辑器不再问 imageops_models`)
  }),

  shell('m19-edit-seal-none', SCANNER, async (page) => {
    await openEditor(page, 'P_01')
    await page.waitForFunction(() => document.querySelector('[data-testid=op-btn][data-op=seal]')?.getAttribute('title') === '只加深印章', { timeout: 40000 })
    await act(page, 'seal')
    await waitToast(page, '印章增强：这一页没找到章')
    const rows = await opRows(page)
    const pv = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(rows.length === 0 && pv.result.results.at(-1).status === 'nothing' && !pv.result.settings_after.seal, `没找到章不记行：${JSON.stringify({ rows, results: pv.result.results })}`)
    await page.screenshot({ path: `${OUT}/m19-editor-seal-none.png` })
    console.log('  ✓ 没有章的彩色页：印章增强提示"印章增强：这一页没找到章"，不记行')
  }),

  shell(
    'm19-edit-seal-off',
    SCANNER,
    async (page) => {
      await openEditor(page, 'P_09')
      const reason = '服务器上找印章用不了：没有版面模型文件'
      await page.waitForFunction((r) => document.querySelector('[data-testid=op-btn][data-op=seal]')?.getAttribute('title') === r, { timeout: 10000 }, reason)
      const btn = await opButtons(page)
      const models = (await opsCalls(page, 'imageops_models'))[0]
      assert(btn.seal.disabled && btn.seal.title === reason, `印章增强置灰：${JSON.stringify(btn.seal)}`)
      assert(btn.text_enhance.disabled === (models?.result?.available !== true), `文字增强不因为找不了印章置灰：${JSON.stringify(btn.text_enhance)}`)
      const tip = await hoverTip(page, '[data-testid=op-btn][data-op=seal]')
      assert(tip === reason, `印章增强的说明气泡：${tip}`)
      await page.hover('[data-testid=op-btn][data-op=seal]')
      await sleep(500)
      await page.screenshot({ path: `${OUT}/m19-editor-seal-off.png` })
      await page.mouse.move(2, 2)
      console.log(`  ✓ 服务器上找印章用不了（imageops_seals 说不能）：印章增强置灰、气泡「${tip}」；文字增强照常`)
    },
    { init: { seals: { available: false, reason: '服务器上找印章用不了：没有版面模型文件' } } },
  ),

  shell('m18-edit-gray', SCANNER, async (page) => {
    await openEditor(page, 'P_04')
    const btn = await opButtons(page)
    const note = await text(page, '[data-testid=ops-color-note]')
    assert(btn.seal.disabled && btn.seal.title === '灰度图做不了' && note === '灰度图：印章增强做不了', `灰度图上印章增强置灰：${JSON.stringify(btn.seal)}；${note}`)
    assert(btn.text_enhance.title !== '灰度图做不了' && !btn.sharpen.disabled && !btn.whiten.disabled, `别的不因为灰度置灰：${JSON.stringify(btn.text_enhance)}`)
    const tip = await hoverTip(page, '[data-testid=op-btn][data-op=seal]')
    assert(tip === '灰度图做不了', `印章增强的说明气泡：${tip}`)
    await page.screenshot({ path: `${OUT}/m18-editor-gray.png` })
    console.log('  ✓ 灰度的页：印章增强置灰，说明气泡"灰度图做不了"，底下写"灰度图：印章增强做不了"；文字增强、锐化、去底色不因为灰度置灰')
  }),

  shell(
    'm18-edit-no-ops2',
    SCANNER,
    async (page) => {
      await openEditor(page, 'P_01')
      const labels = Object.values(await opButtons(page)).map((b) => b.label)
      // 章框… 跟着印章增强（M22-3），照片框… 照常。
      assert(labels.length === 16 && !labels.includes('印章增强') && !labels.includes('文字增强') && !labels.includes('章框…'), `没有 imageops2：${labels.join(' ')}`)
      assert((await opsCalls(page, 'imageops_models')).length === 0, '没有 imageops2 时不问 imageops_models')
      console.log('  ✓ 客户端没有能力 imageops2：不显示印章增强、文字增强，不问 imageops_models')
    },
    { init: { capabilities: ALL_CAPABILITIES.filter((c) => c !== 'imageops2') } },
  ),

  shell('m23-edit-clean', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_10')
    const fid = ctx.F('P_10').file_id
    // 按钮在操作栏最上面、"校正"之上，和下面的按钮一样宽（整行）。
    const shape = await page.evaluate(() => {
      const panel = document.querySelector('[data-testid=ops-panel]')
      const b = panel.querySelector('[data-testid=ops-flow][data-preset=true]')
      const h = panel.querySelector('h4')
      const grid = panel.querySelector('[data-testid=op-btn]').parentElement.getBoundingClientRect()
      const r = b.getBoundingClientRect()
      return { text: b.textContent.trim(), first: b === panel.querySelector('button'), h4: h.textContent.trim(), above: r.bottom <= h.getBoundingClientRect().top, full: Math.abs(r.left - grid.left) < 1 && Math.abs(r.width - grid.width) < 1 }
    })
    assert(shape.text === '清理背景' && shape.first && shape.h4 === '校正' && shape.above && shape.full, `清理背景按钮：${JSON.stringify(shape)}`)
    const tip = await hoverTip(page, CLEAN_BTN)
    assert(tip === CLEAN_TIP, `说明气泡：${JSON.stringify(tip)}`)

    // 点一下：一次预览带上 7 步（同各自按钮的操作）。
    const types = CLEAN_STEPS.map(([t]) => t)
    const n0 = (await opsCalls(page, 'imageops_preview')).length
    const t1 = await clickClean(page)
    const calls = (await opsCalls(page, 'imageops_preview')).slice(n0)
    const all = calls[0]
    const ops = all.args.ops
    assert(ops.map((o) => o.type).join() === types.join() && ops[2].mode === 'cut' && ops[5].level === 'medium' && ops[6].level === 'medium', `一次预览带上的几步：${JSON.stringify(ops)}`)
    // 编辑器里测不出、用不上、测不了的不记（加之前什么都没做，做了的参数都变了）。
    const res = all.result.results
    const reason = (t, r) => (r.status === 'nothing' ? nothingReason(t, r.value) : r.status === 'not_applicable' ? '这张图用不上' : r.reason || '这一页测不了')
    const kept = types.filter((_, i) => res[i].status === 'applied')
    const skipped = types.map((t, i) => [t, res[i]]).filter(([, r]) => r.status !== 'applied').map(([t, r]) => `${CLEAN_LABEL[t]}（${reason(t, r)}）`)
    const want = `清理背景：做了 ${kept.length} 步${skipped.length ? `；没做：${skipped.join('、')}` : ''}`
    assert(['deskew', 'crop_auto', 'despeckle', 'whiten'].every((t) => kept.includes(t)) && !kept.includes('orient'), `发黄、歪、带黑边的页上做了的：${JSON.stringify(res)}`)
    assert(t1 === want, `提示：${t1}（应为 ${want}）`)
    const where = await noteInCanvas(page, '清理背景：')
    assert(where.ok, `提示出在大图区域底部中间：${JSON.stringify(where)}`)
    let rows = await opRows(page)
    const row = (t) => rows.find((r) => r.type === t)
    assert(rows.map((r) => r.type).join() === kept.join() && rows.every((r) => r.status === 'applied'), `记下的行：${JSON.stringify(rows)}`)
    assert(row('crop_auto').on.join() === '裁掉' && row('despeckle').on.join() === '中' && row('whiten').on.join() === '中', `行上的档、裁掉：${JSON.stringify(rows)}`)
    // 去掉了不记的几步：按留下的这一串又取了一次预览，参数和带上 7 步时一样（不记的都没改参数）。
    const last = (await opsCalls(page, 'imageops_preview')).at(-1)
    assert(calls.length === 2 && last.args.ops.map((o) => o.type).join() === kept.join() && JSON.stringify(last.result.settings_after) === JSON.stringify(all.result.settings_after), `再取的预览：${calls.length} 次 ${JSON.stringify(last.args.ops)}`)
    await page.screenshot({ path: `${OUT}/m23-editor-clean.png` })
    console.log(`  ✓ 清理背景：按钮在"校正"之上、整行宽，气泡写做哪几步；一次预览带上 7 步，记下 ${kept.join('、')}；提示「${t1}」`)

    // 整个算一步撤销；重做回来。
    await click(page, '[data-testid=edit-undo]')
    await waitCanvas(page)
    let d = await editorData(page)
    assert(d.empty && !d.undo && d.redo, `撤销一次回到打开时：${JSON.stringify(d)}`)
    await click(page, '[data-testid=edit-redo]')
    await waitCanvas(page)
    rows = await opRows(page)
    assert(rows.map((r) => r.type).join() === kept.join(), `重做回来：${JSON.stringify(rows)}`)
    // 再点一次：已经有的不重复加，剩下的这一页都测不出。
    const t2 = await clickClean(page)
    rows = await opRows(page)
    assert(t2 === '清理背景：已经是这样了' && rows.map((r) => r.type).join() === kept.join(), `再点一次：${t2} ${JSON.stringify(rows)}`)
    // 去噪改成重、删掉去底色那一行，再点：只加回去底色，去噪还是重。
    await click(page, '[data-testid=op-row][data-type=despeckle] [data-testid=op-level][data-level=large]')
    await waitCanvas(page)
    await click(page, '[data-testid=op-row][data-type=whiten] [data-testid=op-remove]')
    await waitCanvas(page)
    assert(!(await opRows(page)).some((r) => r.type === 'whiten'), '删掉去底色那一行')
    const t3 = await clickClean(page)
    rows = await opRows(page)
    const order = [...kept.filter((t) => t !== 'whiten'), 'whiten']
    assert(rows.map((r) => r.type).join() === order.join() && row('despeckle').on.join() === '重' && row('whiten').on.join() === '中', `只加回去底色：${JSON.stringify(rows)}`)
    const want3 = `清理背景：做了 1 步${skipped.length ? `；没做：${skipped.join('、')}` : ''}`
    assert(t3 === want3, `提示：${t3}（应为 ${want3}）`)
    await page.screenshot({ path: `${OUT}/m23-editor-clean-again.png` })
    console.log(`  ✓ 撤销一次回到空的、重做回来；再点「${t2}」；去噪改重、删掉去底色后再点只加回去底色（「${t3}」）`)

    // 完成：v2 的参数和处理记录。
    await click(page, '[data-testid=edit-done]')
    await waitClosed(page)
    await waitToast(page, '已保存为新版本 v2')
    const snap = (await snapshotsOf(ctx, fid)).at(-1)
    const s = snap.edit_ops?.settings
    assert(s?.deskew?.auto && s.crop?.auto && s.crop.mode === 'cut' && s.despeckle === 'large' && s.whiten === 'medium' && !s.rotate && !s.spine, `v2 的参数：${JSON.stringify(s)}`)
    assert(snap.edit_ops.steps?.map((x) => x.type).join() === order.join(), `处理记录：${JSON.stringify(snap.edit_ops.steps)}`)
    // 再打开 v2 点一次：做过的几步合成后参数没变（已经是这样了）、测不出的照旧不记 →"这一页不用处理"。
    await menuEdit(page, fid)
    await waitEditor(page, fid)
    const t5 = await clickClean(page)
    assert(t5 === '清理背景：这一页不用处理' && (await opRows(page)).length === 0, `再打开 v2 点：${t5}`)
    await click(page, '[data-testid=edit-cancel]')
    await waitClosed(page)
    console.log(`  ✓ 完成：v2（纠斜 ${s.deskew.angle}°、裁剪 ${s.crop.w}×${s.crop.h}、去噪 重、去底色 中），处理记录 ${order.join('、')}；再打开点一次「${t5}」`)

    // 1 位黑白的页：去书脊阴影、去底色不发给壳，提示里写"（黑白图做不了）"。
    const bwId = ctx.F('P_05').file_id
    await menuEdit(page, bwId)
    await waitEditor(page, bwId)
    const n1 = (await opsCalls(page, 'imageops_preview')).length
    const t4 = await clickClean(page)
    const bw = (await opsCalls(page, 'imageops_preview'))[n1]
    const bwTypes = types.filter((t) => t !== 'spine' && t !== 'whiten')
    assert(bw.args.ops.map((o) => o.type).join() === bwTypes.join(), `黑白图发给壳的：${JSON.stringify(bw.args.ops)}`)
    const bwKept = bwTypes.filter((_, i) => bw.result.results[i].status === 'applied')
    const bwSkipped = types
      .map((t) => (t === 'spine' || t === 'whiten' ? `${CLEAN_LABEL[t]}（黑白图做不了）` : bwKept.includes(t) ? null : `${CLEAN_LABEL[t]}（${reason(t, bw.result.results[bwTypes.indexOf(t)])}）`))
      .filter(Boolean)
    const want4 = bwKept.length ? `清理背景：做了 ${bwKept.length} 步；没做：${bwSkipped.join('、')}` : '清理背景：这一页不用处理'
    rows = await opRows(page)
    assert(t4 === want4 && rows.map((r) => r.type).join() === bwKept.join(), `黑白图：${t4}（应为 ${want4}）${JSON.stringify(rows)}`)
    await page.screenshot({ path: `${OUT}/m23-editor-clean-bw.png` })
    await click(page, '[data-testid=edit-cancel]')
    if (rows.length) await confirmAlert(page, '放弃')
    await waitClosed(page)
    console.log(`  ✓ 1 位黑白的页：去书脊阴影、去底色跳过，提示「${t4}」`)
  }),

  shell('m20-edit-flows', SCANNER, async (page) => {
    // 服务器上显示为按钮的流程都是按钮（预置的清理背景在前），不显示为按钮的没有；原地编辑器里没有"···"（扫描员也没有 image.flows）。
    const ctx = await context()
    const t = stamp()
    const shown = `截图流程 ${t}`
    const hidden = `截图流程隐藏 ${t}`
    const created = []
    try {
      created.push(await ctx.admin('POST', '/api/image-flows', { flow_name: shown, steps: [{ type: 'deskew' }, { type: 'crop_auto', mode: 'fill' }, { type: 'adjust', brightness: 10, contrast: 10 }, { type: 'sharpen', level: 'large' }], show_button: true }))
      created.push(await ctx.admin('POST', '/api/image-flows', { flow_name: hidden, steps: [{ type: 'grayscale' }], show_button: false }))
      const list = (await ctx.admin('GET', '/api/image-flows')).items.filter((f) => f.show_button).map((f) => f.flow_name)
      await openEditor(page, 'P_07')
      const btns = await flowButtons(page)
      assert(btns.map((b) => b.name).join() === list.join() && btns[0].preset && btns[0].name === '清理背景' && btns.some((b) => b.name === shown) && !btns.some((b) => b.name === hidden), `流程按钮：${JSON.stringify(btns)}（服务器：${list.join()}）`)
      assert(!(await page.$('[data-testid=ops-flow-more]')), '原地编辑器里没有"···"')
      const mine = btns.find((b) => b.name === shown)
      assert(mine.title === '一次做：自动纠斜、去黑边（涂白）、亮度 +10 · 对比度 +10、锐化（重）\n测不出的跳过；每一步记一行，可以删、改', `说明气泡：${JSON.stringify(mine.title)}`)
      const t1 = await clickFlow(page, shown)
      const rows = await opRows(page)
      // 亮度对比度一步记成亮度、对比度两行（同滑杆的行），提示里按步数算。
      const adjust = rows.filter((r) => r.type === 'adjust')
      const steps = rows.length - adjust.length + (adjust.length ? 1 : 0)
      assert(adjust.map((r) => `${r.label} ${r.value}`).join() === '亮度 +10,对比度 +10' && t1.startsWith(`${shown}：做了 ${steps} 步`), `亮度对比度两行、按步数算：${t1} ${JSON.stringify(adjust)}`)
      const sliders = (await editorData(page)).sliders
      assert(sliders.brightness === '+10' && sliders.contrast === '+10', `滑杆跟着：${JSON.stringify(sliders)}`)
      assert(rows.some((r) => r.type === 'sharpen' && r.on.join() === '重') && rows.find((r) => r.type === 'crop_auto')?.on.join() === '涂白', `点了流程：${t1} ${JSON.stringify(rows)}`)
      await page.screenshot({ path: `${OUT}/m20-editor-flows.png` })
      // 整个算一步撤销。
      await click(page, '[data-testid=edit-undo]')
      await waitCanvas(page)
      assert((await editorData(page)).empty, '撤销一次回到空的')
      await click(page, '[data-testid=edit-cancel]')
      await waitClosed(page)
      console.log(`  ✓ 原地编辑器：流程按钮 ${btns.map((b) => b.name).join('、')}（不显示为按钮的没有），没有"···"；点「${shown}」→「${t1}」，一步撤销`)
    } finally {
      for (const f of created) await ctx.admin('DELETE', `/api/image-flows/${f.id}`, undefined, { allow: [404] })
    }
  }),

  shell(
    'm20-edit-old-server',
    SCANNER,
    async (page) => {
      await openEditor(page, 'P_04')
      const btns = await flowButtons(page)
      assert(btns.length === 1 && btns[0].name === '清理背景' && btns[0].preset && btns[0].wide && btns[0].title === CLEAN_TIP, `旧服务器：${JSON.stringify(btns)}`)
      await click(page, '[data-testid=edit-cancel]')
      await waitClosed(page)
      console.log('  ✓ 旧服务器（GET /api/image-flows 404）：只有内置的"清理背景"，整行宽，气泡同 M23-2')
    },
    { init: { noFlows: true } },
  ),

  shell('m17-edit-nav', SCANNER, async (page) => {
    const ctx = await openEditor(page, 'P_01')
    await click(page, '[data-testid=edit-next]')
    await waitEditor(page, ctx.F('P_02').file_id)
    assert((await editorData(page)).title === 'P_02.jpg', '› 换到下一页')
    await act(page, 'rotate-left')
    await click(page, '[data-testid=edit-prev]')
    assert((await alertText(page)).includes('放弃这次的操作，换一页'), '有操作换页先确认')
    await confirmAlert(page, '放弃')
    await waitEditor(page, ctx.F('P_01').file_id)
    const d = await editorData(page)
    assert(d.title === 'P_01.jpg' && d.empty, `‹ 回到上一页：${JSON.stringify(d)}`)
    console.log('  ✓ ‹ › 在当前文件夹的页之间换；有没保存的操作先确认放弃')
  }),

  shell('m17-edit-viewer', SCANNER, async (page) => {
    const ctx = await context()
    const fid = ctx.F('P_02').file_id
    await openFiles(page)
    await page.click(`[data-file-id="${fid}"]`, { button: 'right' })
    await click(page, '[data-testid=menu-view-original]')
    await click(page, '[data-testid=viewer-edit]')
    await waitEditor(page, fid)
    assert(!(await page.$('[role=dialog][data-state=open]')), '进编辑器时看原图对话框收起')
    await page.screenshot({ path: `${OUT}/m17-editor-viewer.png` })
    await click(page, '[data-testid=edit-cancel]')
    await waitClosed(page)
    await page.waitForSelector('[data-testid=viewer-edit]', { visible: true, timeout: 10000 })
    console.log('  ✓ 看原图对话框的"修图"进编辑器；取消后回到看原图')
  }),

  shell(
    'm17-edit-rescan',
    SCANNER,
    async (page) => {
      const ctx = await context()
      const fid = ctx.F('P_03').file_id
      const item = `[data-testid=rescan-item][data-file-id="${fid}"]`
      await page.waitForSelector(item, { timeout: 20000 })
      await click(page, `${item} [data-testid=rescan-item-edit]`)
      await waitEditor(page, fid)
      await page.waitForSelector('[data-testid=ops-after]', { timeout: 10000 })
      const after = await text(page, '[data-testid=ops-after]')
      assert(/^保存后回到 .+ 那里重新审核（第 2 轮）$/.test(after), `保存后果：${after}`)
      assert(!(await page.$('[data-testid=edit-prev]')), '待重扫进的没有 ‹ ›')
      await act(page, 'deskew')
      await page.screenshot({ path: `${OUT}/m17-editor-rescan.png` })
      await click(page, '[data-testid=edit-done]')
      await waitClosed(page)
      await page.waitForFunction((sel) => !document.querySelector(sel), { timeout: 15000 }, item)
      const f = (await ctx.admin('GET', `/api/folders/${ctx.top.id}/children`)).files.find((x) => x.file_id === fid)
      assert(f.review_status === 'pending' && f.review_round === 2 && f.version_no === 2, `修完回去再审：${JSON.stringify(f)}`)
      console.log(`  ✓ /scan 待重扫的"修图"原地进入；操作栏底部「${after}」；完成后回去再审（第 2 轮），离开待重扫列表`)
    },
    { shot: { path: '/scan?tab=rescan' } },
  ),

  shell(
    'm17-edit-review',
    REV,
    async (page) => {
      const ctx = await context()
      const origin = new URL(page.url()).origin
      await page.goto(`${origin}/review?folder=${ctx.top.id}`, { waitUntil: IDLE })
      await page.waitForSelector('[data-testid=review-edit]:not([disabled])', { visible: true, timeout: 30000 })
      await sleep(800)
      await page.keyboard.press('e')
      // 修的是审核台当前这一页（P_08；前面跑过 m17-edit-rescan 时 P_03 也回来待审了，排在前面）。
      await page.waitForSelector('[data-testid=image-editor]', { timeout: 15000 })
      const fid = await page.$eval('[data-testid=image-editor]', (el) => el.dataset.fileId)
      assert([ctx.F('P_08').file_id, ctx.F('P_03').file_id].includes(fid), `修的是这个文件夹里待审的页：${fid}`)
      const before = (await ctx.admin('GET', `/api/folders/${ctx.top.id}/children`)).files.find((x) => x.file_id === fid).version_no
      await waitEditor(page, fid)
      await act(page, 'rotate-right')
      // 编辑器开着时审核台的键不管（A 不会通过）。
      await page.keyboard.press('a')
      await sleep(300)
      await page.screenshot({ path: `${OUT}/m17-editor-review.png` })
      await click(page, '[data-testid=edit-done]')
      await waitClosed(page)
      await waitToast(page, `已保存为新版本 v${before + 1}`)
      const f = (await ctx.admin('GET', `/api/folders/${ctx.top.id}/children`)).files.find((x) => x.file_id === fid)
      assert(f.review_status === 'pending' && f.version_no === before + 1, `还是待审、出了新版本：${JSON.stringify(f)}`)
      await page.waitForSelector('[data-testid=review-edit]', { visible: true, timeout: 10000 })
      await sleep(800)
      await page.screenshot({ path: `${OUT}/m17-editor-review-back.png` })
      console.log('  ✓ /review 键 E 原地进入（编辑器开着时 A 不起作用）；右转 → 完成，回到审核台、还是这一页、新版本待审')
    },
    { shot: { path: '/review' } },
  ),

  {
    name: 'm17-edit-unavailable',
    path: '/files',
    user: SCANNER,
    waitUntil: IDLE,
    async prepare(page) {
      const ctx = await context()
      // 浏览器里。
      await page.goto(`${BASE}/files?folder=${ctx.top.id}`, { waitUntil: IDLE })
      await page.waitForSelector(`[data-file-id="${ctx.F('P_01').file_id}"]`, { timeout: 20000 })
      await menuEdit(page, ctx.F('P_01').file_id)
      await waitToast(page, '请在客户端中使用')
      assert(!(await page.$('[data-testid=image-editor]')), '浏览器里不进编辑器')
      console.log('  ✓ 浏览器里"修图…"：请在客户端中使用')
    },
  },
  shell(
    'm17-edit-old-client',
    SCANNER,
    async (page) => {
      const ctx = await context()
      await openFiles(page)
      await menuEdit(page, ctx.F('P_01').file_id)
      await waitToast(page, '请升级客户端')
      assert(!(await page.$('[data-testid=image-editor]')), '客户端没有 imageops 时不进编辑器')
      console.log('  ✓ 客户端没有 imageops 能力："这个版本的客户端没有这项功能，请升级客户端"')
    },
    { init: { capabilities: ALL_CAPABILITIES.filter((c) => c !== 'imageops') } },
  ),
]

// 临时文件夹在这次跑的最后一张（含 --only 选的）之后删掉：前面失败了也删。
const lastShot = shots.filter((s) => !ONLY || ONLY.has(s.name)).at(-1)
if (lastShot) lastShot.after = dropTemp

export default {
  out: OUT,
  accounts: { [SCANNER]: demoPassword },
  waitUntil: IDLE,
  shots,
}
