// 编辑器的状态（requirements 5.12"编辑器"）：原地编辑器（ImageEditor）和 /image 用同一份。界面只维护一串操作（rows），
// 每次把完整的一串发给壳取预览（imageops_preview）；`ops: []` 是打开时的样子（"原图"）。规则在 ops-rules（记不记、滑杆、
// 流程、框选）、ops-history（撤销重做）、stage-geometry（框的坐标），这里只接线：预览请求、状态、提示。
//
// - open(source)：打开一张图（项目里的页或本机图片），先取 `ops: []` 的预览；操作、撤销重做都清空。
// - act(op)：动作按钮点一下。先带上这个操作取一次预览：自动的没测出东西（results 最后一项 nothing；印章增强没找到章、书脊阴影没找到也是）、
//   对这张图没有意义（not_applicable）、测不了（unavailable：找不了印章）、合成后的参数没变（已经是这样了）都不记行，
//   toast 说明；否则记一行、预览换成这一张。
//   keepNothing（/image，要对别的页批量做）：自动的在这一页没测出东西也记一行，行上标"这一页没有"，不 toast。
// - applyFlow(name, steps)：点一个处理流程的按钮（清理背景是预置的那一个）：一次加上几步（操作栏给的，同各自的
//   按钮），整个算一步撤销。已经有同一种操作的行的不加、不改；做不了的（off：黑白图、灰度图做不了，同各自的按钮；客户端太旧做不了）
//   跳过。一次取预览（这几步一起加上），按 results 一一对应：同 act 的规则，测不出（keepNothing 时照样记）、用不上、测不了、合成后
//   这一步的参数没变的不记；记下的提交成一步。去掉了的行之后再取一次预览（去掉的都没改参数，图不变，先照样显示这一张）。一个 toast
//   说做了（/image：加了）几步、哪几步没做和原因，开头是流程的名字。
// - 改流程（/image）：startFlowEdit(flow, rows) 把这一页的操作换成流程的几步（一行不少，测不出、用不上的照样是行，行上标出来），
//   原来的操作、撤销重做先收起来；reorderRows 拖校正几步的先后；endFlowEdit 回到原来的操作。
//   换页（switchSource）时还在改；重新打开（open）、clearOps 就不改了（收起来的也不要了）。
// - 滑杆（角度、亮度、对比度）：各自只记一行，值变回 0 这一行消失；松手时调 setSlider，一次松手一步撤销。
// - 改了马上算（M33，用户 2026-12-11，取代 M31-4 的手动应用）：改一行上的参数（轻中重、裁掉涂白、阈值、整页 / 框选、背景保留）、
//   删行、滑杆松手、全部还原、撤销、重做、改流程时排先后，都马上按现在的这一串取预览（pump）。连着改只算最后一次：算的时候又改了，
//   回来的那张不用、接着算新的这一串。stale：现在这一串的预览还没到（正在算），changing 是正在算的那一行（改了它的参数、滑杆；删行、
//   撤销等没有）。行上的结果（rowResult）取最近的预览里同一行（key 相同、参数没改）的，改了的行算完之前没有结果。
//   这一页上测不出东西的自动行（前面的行删了，或 /image 换了一页）留着，行上标"这一页没有"；框对不上现在的图（invalid_ops）就退回
//   上一步。
// - 预览请求一个接一个发（壳只保证最后一个，这里不让它们互相顶掉）。
// - 框选（裁剪…、擦除…）：在看到的这张图上拖框，坐标按 output_width / width 换算成全尺寸像素，确认后走 act。还在算时先等这一串
//   算完，在新的效果上画。
// - 局部处理：
//   - 框选（frame 'area'）：文字增强、去噪、锐化、亮度对比度那一行切到"只框一块"（startAreaFrame），在图上拖框（可以多个），"好了"后
//     这一行的 op 带 boxes（整页的亮度、对比度两行并成一行带两个值的"亮度对比度"，滑杆回到 0）。框的坐标系是做这一步时
//     看到的图：这一行后面有改几何的操作（转角、纠斜、展平、裁掉）时先取前面几行的预览，在它上面画；擦除那一行"改范围"同样
//     （startEraseEdit：原来的框画出来，"好了"换掉这一行的框）；
//   - 改照片框、章框（frame 'photos'、'seals'）：现有的框（预览结果的 boxes，换到这张预览上）画出来，✕ 删、拖角改大小（删掉原来的、
//     加一个新的横平竖直的框）、空白处拖出新的；"好了"记一行 photo_boxes / seal_boxes（add：新画的，看到的图上的全尺寸像素；
//     remove：删掉的，参数里的原图坐标），没改就不记。
// - 历史版本里点一版：viewVersion(preview) 在中间看它，不影响操作。
// - 历史版本里指着一步：versionMarks 是它在看到的这一版上的位置，requestFocus 放大过去（全尺寸的像素，EditCanvas 画、放大）。

import { useEventListener } from '@vueuse/core'
import { computed, getCurrentScope, onScopeDispose, ref, shallowRef } from 'vue'
import { toast } from 'vue-sonner'

import type { Shape } from '@/lib/compare'
// 编辑器的提示出在大图区域的底部中间（见 lib/edit-note）：顶上中间是撤销、重做，/image 大图下面是缩略图，都不挡。
import { EDIT_NOTE as NOTE } from '@/lib/edit-note'
import {
  type Box,
  changesGeometry,
  type EditPreview,
  editShellErrorText,
  isAreaOp,
  isAreaType,
  isManualOp,
  MAX_OPS,
  type Op,
  type OpResult,
  opLabel,
  type OpsPreview,
  shellErrorCode,
  type Source,
} from '@/lib/image-edit'
import { previewOps } from '@/lib/image-edit-bridge'
import { isEditable } from '@/lib/utils'

import { type OpsHistory, pushStep, redoStep, rollbackStep, stripManual, undoStep } from './ops-history'
import {
  actSkip,
  areaOpOf,
  areaRoom,
  areaTargetOf,
  type AreaTarget,
  clampAdjust,
  clampSlider,
  eraseRoom,
  type FlowEditTarget,
  flowReport,
  type FlowStep,
  flowStepCount,
  type FrameMode,
  frameReady as isFrameReady,
  fullMessage,
  keyOf,
  marksEditOp,
  marksRoom,
  MAX_OPS_TEXT,
  offSteps,
  type OpRow,
  pickFlowRows,
  planFlow,
  reorder,
  type SliderKind,
  sliderValue as sliderValueOf,
  toPageScope,
  withAreaOp,
  withSlider,
} from './ops-rules'
import { markCorners, type StageMark, type StageRect, toFull, toStage, wholeOf } from './stage-geometry'

export function useOpsEditor(opts: { keepNothing?: boolean } = {}) {
  const keepNothing = !!opts.keepNothing
  const source = shallowRef<Source | null>(null)
  const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const error = ref<string | null>(null)

  const rows = shallowRef<OpRow[]>([])
  const past = shallowRef<OpRow[][]>([])
  const future = shallowRef<OpRow[][]>([])
  /** `ops: []` 的预览：打开时的样子。 */
  const original = shallowRef<OpsPreview | null>(null)
  /** 最近到的预览和它对应的那一串操作。 */
  const shown = shallowRef<OpsPreview | null>(null)
  const shownKey = ref('[]')
  /** shown 对应的那一串。 */
  const shownRows = shallowRef<OpRow[]>([])
  /** 正在算的那一行（改了它的参数、滑杆）：行上转圈；删行、撤销等是整串在算，为 null。 */
  const changing = ref<number | null>(null)
  const previewError = ref<string | null>(null)
  /** 动作按钮正在测、正在算。 */
  const busy = ref(false)
  /** 按住"原图"。 */
  const holding = ref(false)
  /** 历史版本里正在看的那一版。 */
  const versionView = shallowRef<EditPreview | null>(null)
  /** 历史版本里指着的一步在看到的这一版上的位置。 */
  const versionMarks = shallowRef<Shape[] | null>(null)
  /** 放大到一处（看到的这一版全尺寸的像素）；每次是新的对象，同一处也能再放大。 */
  const focusRequest = shallowRef<Box | null>(null)

  // 打开的第几张：open 时加一，在途的请求回来时对不上就不用（act、取预览只看不加，不互相作废）。
  let gen = 0
  let nextKey = 1
  const newKey = () => nextKey++
  let timer: ReturnType<typeof setTimeout> | null = null
  /** 下一次打开要让壳重读当前版本。 */
  let freshNext = false

  function history(): OpsHistory {
    return { rows: rows.value, past: past.value, future: future.value }
  }
  function setHistory(h: OpsHistory) {
    rows.value = h.rows
    past.value = h.past
    future.value = h.future
  }

  const ready = computed(() => state.value === 'ready')
  /** 有没保存的东西：有操作，或者正在改流程（一行都没有也算，收起来的操作还在）。 */
  const dirty = computed(() => rows.value.length > 0 || !!flowEdit.value)
  /** 现在这一串的预览还没到（正在算）。 */
  const stale = computed(() => ready.value && keyOf(rows.value) !== shownKey.value)
  const canUndo = computed(() => past.value.length > 0)
  const canRedo = computed(() => future.value.length > 0)
  const ops = computed(() => rows.value.map((r) => r.op))
  /** 原图是 1 位黑白：去底色、去书脊阴影、锐化做不了。 */
  const bwOriginal = computed(() => {
    const o = original.value
    return !!o && o.preview.color_mode === 'bw' && !o.settings_before.binarize
  })
  /**
   * 原图不是彩色（灰度、1 位黑白）：印章增强做不了。开过黑白的看不出原图的颜色，不算（点了壳说用不上）；开过灰度的
   * 原图是彩色的（灰度只写给彩色的原图）。
   */
  const nonColorOriginal = computed(() => {
    const o = original.value
    if (!o || o.preview.color_mode === 'color' || o.settings_before.binarize) return false
    return !o.settings_before.grayscale
  })
  /** 眼前的预览是不是正好是现在这一串（加一步时看参数变没变）。 */
  function showsRows(): boolean {
    return !!shown.value && keyOf(rows.value) === shownKey.value
  }
  /** rows 里第 index 行在最近的预览上的结果：同一行（key 相同）、参数没改过的才有；改了的、新加的还没算过，为 null。 */
  function rowResult(index: number): OpResult | null {
    const r = rows.value[index]
    const j = r ? shownRows.value.findIndex((x) => x.key === r.key) : -1
    if (j < 0 || JSON.stringify(shownRows.value[j]!.op) !== JSON.stringify(r!.op)) return null
    return shown.value?.results[j] ?? null
  }
  function rowStatus(index: number) {
    return rowResult(index)?.status ?? null
  }
  /** 这一行测不了的原因（unavailable 时）。 */
  function rowReason(index: number): string | null {
    return rowResult(index)?.reason ?? null
  }
  /** 中间显示哪一张。 */
  const display = computed<EditPreview | null>(() => {
    if (versionView.value) return versionView.value
    if (holding.value) return original.value?.preview ?? null
    if (frame.value && frameBase.value) return frameBase.value
    return shown.value?.preview ?? null
  })

  // ---------- 预览请求：一个接一个 ----------

  let chain: Promise<unknown> = Promise.resolve()
  function serial<T>(fn: () => Promise<T>): Promise<T> {
    const p = chain.then(fn, fn)
    chain = p.catch(() => null)
    return p
  }

  let pumping: Promise<void> | null = null
  /** 按现在的这一串取预览，直到图上是它（算的时候又改了就接着算新的；连着改只算最后一次）。正在取时返回同一个。 */
  function pump(): Promise<void> {
    pumping ??= pumpLoop().finally(() => (pumping = null))
    return pumping
  }

  async function pumpLoop() {
    while (ready.value && stale.value && !busy.value) {
      const my = gen
      const src = source.value
      const list = rows.value
      const key = keyOf(list)
      if (!src) break
      try {
        const p = await serial(() => previewOps(src, list.map((r) => r.op)))
        if (my !== gen) break
        // 算的时候又改了：算新的那一串。
        if (keyOf(rows.value) !== key) continue
        shown.value = p
        shownKey.value = key
        shownRows.value = list
        previewError.value = null
      } catch (e) {
        if (my !== gen) break
        if (shellErrorCode(e) === 'superseded') continue
        if (shellErrorCode(e) === 'invalid_ops' && keyOf(rows.value) === key) {
          // 框对不上现在的图（前面的行删了、改了）：退回上一步（之后又改了的，接着算改了的）。
          toast.error(editShellErrorText(e), NOTE)
          const back = rollbackStep(history())
          if (back) {
            setHistory(back)
            continue
          }
        }
        if (keyOf(rows.value) !== key) continue
        previewError.value = editShellErrorText(e)
        break
      }
    }
  }

  /** 下一轮按现在的这一串取预览（已经是它时什么都不做）；出过错的也重试。 */
  function kick() {
    previewError.value = null
    if (timer) clearTimeout(timer)
    timer = setTimeout(() => {
      timer = null
      void pump()
    }, 0)
  }

  /** 等现在这一串算完（框选要在新的效果上画）。算完、图上是它时为 true；换了图、出错、在测按钮时为 false。 */
  async function settle(): Promise<boolean> {
    const my = gen
    while (my === gen && ready.value && stale.value && !busy.value && !previewError.value) await pump()
    return my === gen && ready.value && !stale.value
  }

  // ---------- 打开 ----------

  function clearOps() {
    rows.value = []
    past.value = []
    future.value = []
    changing.value = null
    frame.value = null
    frameBase.value = null
    holding.value = false
    versionView.value = null
    versionMarks.value = null
    previewError.value = null
    flowEdit.value = null
    flowSaved = null
  }

  /**
   * 打开一张图（null：什么都不开）。同一张图再调就是重新读（保存、恢复之后）。fresh：这一页刚在壳之外出了新版本（恢复
   * 旧版本），让壳重读当前版本（记到这次预览成功为止）。
   */
  async function open(src: Source | null, o: { fresh?: boolean } = {}) {
    if (o.fresh) freshNext = true
    const my = ++gen
    if (timer) clearTimeout(timer)
    timer = null
    clearOps()
    busy.value = false
    source.value = src
    original.value = null
    shown.value = null
    shownKey.value = '[]'
    shownRows.value = []
    error.value = null
    if (!src) {
      state.value = 'idle'
      return
    }
    state.value = 'loading'
    try {
      const p = await serial(async () => {
        const res = await previewOps(src, [], freshNext)
        freshNext = false
        return res
      })
      if (my !== gen) return
      shown.value = p
      original.value = p
      state.value = 'ready'
      void pin(p, my)
    } catch (e) {
      if (my !== gen) return
      if (shellErrorCode(e) === 'superseded') return
      state.value = 'error'
      error.value = editShellErrorText(e)
    }
  }

  /**
   * 打开时的样子（"原图"、对比的左边）留在页面里：壳只留最近 4 张预览图，应用几次以后原来的地址就取不到了。打开后在后台取成 Blob
   * 地址（马上就取，这时原来的地址还在；上一张的放掉，关掉编辑器时也放掉）；取到之前、取不到时照用原来的地址。
   */
  let pinnedUrl: string | null = null
  async function pin(p: OpsPreview, my: number) {
    let url: string
    try {
      const res = await fetch(p.preview.url)
      if (!res.ok) return
      url = URL.createObjectURL(await res.blob())
    } catch {
      return
    }
    if (my !== gen) {
      URL.revokeObjectURL(url)
      return
    }
    if (pinnedUrl) URL.revokeObjectURL(pinnedUrl)
    pinnedUrl = url
    original.value = { ...p, preview: { ...p.preview, url } }
  }
  if (getCurrentScope()) {
    onScopeDispose(() => {
      if (pinnedUrl) URL.revokeObjectURL(pinnedUrl)
      pinnedUrl = null
    })
  }

  function reload(o: { fresh?: boolean } = {}) {
    return open(source.value, o)
  }

  // ---------- 改这一串操作 ----------

  /** 记一步，马上按新的这一串取预览。row：改的是哪一行（行上转圈）。 */
  function commit(next: OpRow[], row: number | null = null) {
    setHistory(pushStep(history(), next))
    changing.value = row
    versionView.value = null
    kick()
  }

  /** 加了几行、预览已经取回来了（next 的）：记下留下的 kept；预览先是这一张（去掉了行时接着按 kept 再取）。 */
  function commitShown(next: OpRow[], kept: OpRow[], p: OpsPreview) {
    shown.value = p
    shownKey.value = keyOf(next)
    shownRows.value = next
    commit(kept)
  }

  /**
   * 带上 next 这一串取预览（动作按钮、流程按钮：取的时候别的都不能点），回来后交给 use 决定记不记（返回记没记上）；换了图、
   * 行变了的不用。
   */
  async function withPreview(src: Source, next: OpRow[], base: OpRow[], use: (p: OpsPreview) => boolean): Promise<boolean> {
    const my = gen
    busy.value = true
    versionView.value = null
    try {
      const p = await serial(() => previewOps(src, next.map((r) => r.op)))
      if (my !== gen || rows.value !== base) return false
      return use(p)
    } catch (e) {
      if (my === gen && shellErrorCode(e) !== 'superseded') toast.error(editShellErrorText(e), NOTE)
      return false
    } finally {
      if (my === gen) {
        busy.value = false
        kick()
      }
    }
  }

  /** 动作按钮：做一次。返回记没记上。 */
  async function act(op: Op): Promise<boolean> {
    const src = source.value
    if (!ready.value || busy.value || !src) return false
    if (rows.value.length >= MAX_OPS) {
      toast.info(MAX_OPS_TEXT, NOTE)
      return false
    }
    const base = rows.value
    const next = [...base, { key: newKey(), op }]
    return withPreview(src, next, base, (p) => {
      const before = showsRows() ? shown.value!.settings_after : null
      const why = actSkip(op, p.results[p.results.length - 1], { keepNothing, base, before, after: p.settings_after })
      if (why) {
        toast.info(`${opLabel(op)}：${why}`, NOTE)
        return false
      }
      commitShown(next, next, p)
      return true
    })
  }

  /** 点一个处理流程：一次加上几步，整个算一步撤销。name 是提示的开头。返回记没记上。 */
  async function applyFlow(name: string, steps: FlowStep[]): Promise<boolean> {
    const src = source.value
    if (!ready.value || busy.value || !src) return false
    const base = rows.value
    const plan = planFlow(base, steps, newKey)
    if (!plan.added.length) {
      toast.info(flowReport(name, 0, offSteps(plan.todo), plan.existed, keepNothing), NOTE)
      return false
    }
    if (base.length + plan.added.length > MAX_OPS) {
      toast.info(MAX_OPS_TEXT, NOTE)
      return false
    }
    const next = [...base, ...plan.added]
    return withPreview(src, next, base, (p) => {
      const before = showsRows() ? shown.value!.settings_after : null
      const { kept, skipped } = pickFlowRows(plan, p.results, base.length, { keepNothing, before, after: p.settings_after })
      // 按流程的步数算（亮度对比度一步记成两行）。
      toast.info(flowReport(name, flowStepCount(kept, plan.groupOf), skipped, plan.existed, keepNothing), NOTE)
      if (!kept.length) return false
      // 不记的几步都没改参数，图就是这一张，先照样显示；行的结果等按留下的这一串再取的预览（这时 stale）。
      commitShown(next, [...base, ...kept], p)
      return true
    })
  }

  function sliderValue(kind: SliderKind): number {
    return sliderValueOf(rows.value, kind)
  }

  /** 滑杆松手：只记一行，变回 0 这一行消失。 */
  function setSlider(kind: SliderKind, raw: number) {
    if (!ready.value || busy.value) return
    const v = clampSlider(kind, raw)
    if (v === sliderValue(kind)) return
    const next = withSlider(rows.value, kind, v, newKey)
    const row = next.find((r) => (kind === 'angle' ? r.op.type === 'deskew_by' : r.slot === kind))
    commit(next, row?.key ?? null)
  }

  /** 改一行上的参数。 */
  function updateRow(key: number, op: Op) {
    if (!ready.value || busy.value) return
    commit(
      rows.value.map((r) => (r.key === key ? { ...r, op } : r)),
      key,
    )
  }

  /** 删几行（整页的亮度对比度是两行，一起删）。 */
  function removeRows(keys: readonly number[]) {
    if (!ready.value || busy.value) return
    const next = rows.value.filter((r) => !keys.includes(r.key))
    if (next.length !== rows.value.length) commit(next)
  }

  /** 框选的那一行改回整页。 */
  function setPageScope(key: number) {
    if (!ready.value || busy.value) return
    const next = toPageScope(rows.value, key, newKey)
    if (next) commit(next, rows.value.find((r) => r.key === key)?.op.type === 'adjust' ? null : key)
  }

  function resetAll() {
    if (!ready.value || busy.value || !rows.value.length) return
    commit([])
  }

  function step(to: (h: OpsHistory) => OpsHistory | null) {
    if (!ready.value || busy.value) return
    const h = to(history())
    if (!h) return
    setHistory(h)
    changing.value = null
    versionView.value = null
    kick()
  }

  function undo() {
    step(undoStep)
  }

  function redo() {
    step(redoStep)
  }

  /** 换到别的页（/image）：手画的框和手拖的角度只用于画它的那一页，去掉（撤销、重做里的也去掉）。 */
  function dropManual() {
    setHistory(stripManual(history()))
    // 改流程时收起来的原来的操作也是画在这一页上的。
    if (flowSaved) flowSaved = stripManual(flowSaved)
  }

  /** 有手画的框、手拖的角度（含改流程时收起来的原来的操作）：换页前要确认去掉。 */
  function hasManual(): boolean {
    return rows.value.some((r) => isManualOp(r.op)) || !!flowSaved?.rows.some((r) => isManualOp(r.op))
  }

  /** 保留这一串操作，换一张图看效果（/image 换页；调用前先 dropManual）。 */
  async function switchSource(src: Source | null) {
    const keep = { h: history(), edit: flowEdit.value, saved: flowSaved }
    const p = open(src)
    if (src || keep.edit) {
      // 正在改流程时没有页可看（这一排空了）也接着改，有页了在它上面预览。
      setHistory(keep.h)
      flowEdit.value = keep.edit
      flowSaved = keep.saved
    }
    await p
    if (source.value === src && ready.value) kick()
  }

  // ---------- 改流程 ----------

  /** 正在改的流程（/image）；没在改时为 null。 */
  const flowEdit = shallowRef<FlowEditTarget | null>(null)
  /** 进改流程之前这一页的操作和撤销重做（取消、保存后回到它）。 */
  let flowSaved: OpsHistory | null = null

  /** 进改流程：这一页的操作换成流程的几步（一行一行，同流程按钮加的行）。返回进没进。 */
  function startFlowEdit(target: FlowEditTarget, list: { op: Op; slot?: 'brightness' | 'contrast' }[]): boolean {
    if (!ready.value || busy.value || frame.value) return false
    if (!flowEdit.value) flowSaved = history()
    flowEdit.value = target
    setHistory({ rows: list.map((x) => ({ key: newKey(), op: { ...x.op }, ...(x.slot ? { slot: x.slot } : {}) })), past: [], future: [] })
    changing.value = null
    versionView.value = null
    kick()
    return true
  }

  /** 出改流程（取消、保存了）：回到进来之前这一页的操作。 */
  function endFlowEdit() {
    if (!flowEdit.value) return
    const saved = flowSaved
    flowEdit.value = null
    flowSaved = null
    frame.value = null
    setHistory(saved ?? { rows: [], past: [], future: [] })
    changing.value = null
    if (ready.value) kick()
  }

  /** 按 keys 的先后重排这几行（拖动；没列的行不动）。顺序变了就是新的一步（撤销得回来），按新的这一串取预览。 */
  function reorderRows(keys: number[]) {
    if (!ready.value || busy.value) return
    const next = reorder(rows.value, keys)
    if (next) commit(next)
  }

  // ---------- 框选 ----------

  const frame = ref<FrameMode | null>(null)
  /** 框选时看到的那一张（框的坐标系）：一般是最近的预览；框选的那一行后面有改几何的操作时是前面几行的预览。 */
  const frameBase = shallowRef<EditPreview | null>(null)
  const cropRect = shallowRef<StageRect | null>(null)
  /** 调整裁边（M29-2）：框画在裁之前的整页上（frameBase 是 beforeCrop 的预览），确认后替换原来的裁剪框。 */
  const recrop = ref(false)
  /** 框选里画的框（擦除、框选、新画的照片框和章框；预览图的像素）。 */
  const frameBoxes = shallowRef<StageRect[]>([])
  const selectedBox = ref<number | null>(null)
  /** 改照片框、章框时现有的框。 */
  const frameMarks = shallowRef<StageMark[]>([])
  /** 框选的那一行。 */
  const areaTarget = shallowRef<AreaTarget | null>(null)
  /** 改范围的那一行擦除（没有：新加一行擦除）。 */
  const eraseKey = ref<number | null>(null)

  /** 这次还能新画几个框。 */
  const frameRoom = computed(() => {
    switch (frame.value) {
      case 'erase':
        return eraseRoom(
          shown.value,
          rows.value.find((r) => r.key === eraseKey.value),
        )
      case 'area':
        return areaRoom(
          shown.value,
          rows.value.find((r) => r.key === areaTarget.value?.key),
        )
      case 'photos':
      case 'seals':
        return marksRoom(frame.value, frameMarks.value)
      default:
        return 0
    }
  })

  /** 进框选之前：等现在这一串算完（在新的效果上画）；能进时清掉上一次的框。 */
  async function beginFrame(): Promise<boolean> {
    if (!ready.value || busy.value || frame.value) return false
    if (!(await settle()) || busy.value || frame.value || !shown.value) return false
    versionView.value = null
    holding.value = false
    cropRect.value = null
    recrop.value = false
    frameBoxes.value = []
    frameMarks.value = []
    selectedBox.value = null
    areaTarget.value = null
    eraseKey.value = null
    frameBase.value = shown.value.preview
    return true
  }

  /** 工具按钮的框选：裁剪…、擦除…，照片框…、章框…（现有的框从最近的预览来）。 */
  async function startFrame(mode: 'crop' | 'erase' | 'photos' | 'seals') {
    if (mode === 'erase' && eraseRoom(shown.value) <= 0) {
      toast.info(fullMessage('erase'), NOTE)
      return
    }
    if (!(await beginFrame())) return
    if (mode === 'photos' || mode === 'seals') {
      const p = shown.value!.preview
      const list = (mode === 'photos' ? shown.value!.boxes?.photos : shown.value!.boxes?.seals) ?? []
      frameMarks.value = list.map((b) => ({ box: { ...b.box }, ...markCorners(b.mark, p), removed: false }))
    }
    frame.value = mode
  }

  /**
   * 第 i 行画框时看到的图：一般是最近的预览；这一行后面有改几何的操作时是前面几行的预览（做这一步时看到的图）。换了图、行变了、
   * 出错时为 null。
   */
  async function rowBase(i: number): Promise<EditPreview | null> {
    const src = source.value
    const list = rows.value
    if (!src || !list.slice(i + 1).some((r) => changesGeometry(r.op))) return shown.value!.preview
    const my = gen
    busy.value = true
    try {
      const p = await serial(() => previewOps(src, list.slice(0, i).map((r) => r.op)))
      return my === gen && rows.value === list ? p.preview : null
    } catch (e) {
      if (my === gen && shellErrorCode(e) !== 'superseded') toast.error(editShellErrorText(e), NOTE)
      return null
    } finally {
      if (my === gen) busy.value = false
    }
  }

  /** 文字增强、去噪、锐化、亮度对比度那一行切到框选、改范围（框画在做这一步时看到的图上）。 */
  async function startAreaFrame(key: number) {
    const row0 = rows.value.find((r) => r.key === key)
    if (!row0 || !isAreaType(row0.op.type) || !(await beginFrame())) return
    const i = rows.value.findIndex((r) => r.key === key)
    const row = rows.value[i]
    if (!row) return
    if (areaRoom(shown.value, row) <= 0) {
      toast.info(fullMessage('area'), NOTE)
      return
    }
    const base = await rowBase(i)
    if (!base) return
    const op = row.op
    frameBase.value = base
    frameBoxes.value = isAreaOp(op) ? op.boxes.map((b) => toStage(b, base)) : []
    areaTarget.value = areaTargetOf(row, rows.value)
    frame.value = 'area'
  }

  /** 擦除那一行改范围：原来的框画出来（做这一步时看到的图上），可以删、改、加；"好了"换掉这一行的框。 */
  async function startEraseEdit(key: number) {
    if (!(await beginFrame())) return
    const i = rows.value.findIndex((r) => r.key === key)
    const op = rows.value[i]?.op
    if (op?.type !== 'erase') return
    const base = await rowBase(i)
    if (!base) return
    frameBase.value = base
    frameBoxes.value = op.boxes.map((b) => toStage(b, base))
    eraseKey.value = key
    frame.value = 'erase'
  }

  /**
   * 调整裁边：中间换成裁之前的整页（按现在这串操作、停在擦除和裁剪之前），现在的裁剪框（没有时是整页）画上去，拖边、拖角、拖中间
   * 移动或重新拖一个框；"好了"加一个 whole 的裁剪（可以比原来的大）。
   */
  async function startRecrop() {
    const src = source.value
    if (!src || !(await beginFrame())) return
    const my = gen
    const list = rows.value
    busy.value = true
    try {
      const p = await serial(() => previewOps(src, list.map((r) => r.op), false, true))
      if (my !== gen || rows.value !== list) return
      const base = wholeOf(p.preview)
      const c = p.settings_after.crop as Box | undefined
      frameBase.value = base
      cropRect.value = c ? toStage(c, base) : { x: 0, y: 0, w: base.width, h: base.height }
      recrop.value = true
      frame.value = 'crop'
    } catch (e) {
      if (my === gen && shellErrorCode(e) !== 'superseded') toast.error(editShellErrorText(e), NOTE)
    } finally {
      if (my === gen) busy.value = false
    }
  }

  function cancelFrame() {
    frame.value = null
  }

  const frameReady = computed(() => isFrameReady(frame.value, { crop: !!cropRect.value, boxes: frameBoxes.value.length, area: areaTarget.value }))

  /** 换掉 key 那一行的操作（框选"好了"）；参数没变时不记。 */
  function replaceRow(key: number, op: Op) {
    const old = rows.value.find((r) => r.key === key)
    if (!old || !ready.value || busy.value || JSON.stringify(op) === JSON.stringify(old.op)) return
    commit(
      rows.value.map((r) => (r.key === key ? { ...r, op } : r)),
      key,
    )
  }

  async function confirmFrame() {
    const p = frameBase.value
    const mode = frame.value
    if (!p || !mode || !frameReady.value) return
    const drawn = frameBoxes.value.map((b) => toFull(b, p))
    frame.value = null
    if (mode === 'crop') {
      const box = toFull(cropRect.value!, p)
      // 调整裁边：已经有调整过的裁剪框就换掉它（裁掉 / 涂白照旧），没有才加一行。
      const old = recrop.value ? rows.value.find((r) => r.op.type === 'crop' && !!r.op.whole) : undefined
      if (old?.op.type !== 'crop') await act({ type: 'crop', ...box, mode: 'cut', ...(recrop.value ? { whole: true as const } : {}) })
      else replaceRow(old.key, { ...old.op, ...box })
    } else if (mode === 'erase') {
      if (eraseKey.value === null) await act({ type: 'erase', boxes: drawn })
      else replaceRow(eraseKey.value, { type: 'erase', boxes: drawn })
    } else if (mode === 'area') {
      const t = areaTarget.value!
      const row = rows.value.find((r) => r.key === t.key)
      if (!row || !ready.value || busy.value) return
      commit(withAreaOp(rows.value, t, areaOpOf(t, row.op, drawn)), t.key)
    } else {
      const op = marksEditOp(
        mode,
        drawn,
        frameMarks.value.filter((m) => m.removed).map((m) => ({ ...m.box })),
      )
      if (op) await act(op)
    }
  }

  function addBox(r: StageRect) {
    if (frameBoxes.value.length >= frameRoom.value) {
      toast.info(fullMessage(frame.value), NOTE)
      return
    }
    frameBoxes.value = [...frameBoxes.value, r]
    selectedBox.value = frameBoxes.value.length - 1
  }
  function updateBox(i: number, r: StageRect) {
    frameBoxes.value = frameBoxes.value.map((b, k) => (k === i ? r : b))
  }
  function removeBox(i: number) {
    frameBoxes.value = frameBoxes.value.filter((_, k) => k !== i)
    selectedBox.value = null
  }
  /** 删掉一个现有的照片框、章框。 */
  function removeMark(i: number) {
    frameMarks.value = frameMarks.value.map((m, k) => (k === i ? { ...m, removed: true } : m))
  }
  /** 拖现有的框的角：删掉它，加一个新的横平竖直的框。 */
  function resizeMark(i: number, r: StageRect) {
    removeMark(i)
    frameBoxes.value = [...frameBoxes.value, r]
    selectedBox.value = frameBoxes.value.length - 1
  }

  /** 框选的亮度对比度那一行上改两个值：不能都是 0。 */
  function setAreaAdjust(key: number, kind: 'brightness' | 'contrast', raw: number) {
    const cur = rows.value.find((r) => r.key === key)?.op
    if (!cur || cur.type !== 'adjust' || !('boxes' in cur) || !Number.isFinite(raw)) return false
    const v = clampAdjust(raw)
    const brightness = kind === 'brightness' ? v : cur.brightness
    const contrast = kind === 'contrast' ? v : cur.contrast
    if (!brightness && !contrast) {
      toast.info('框选的亮度、对比度不能都是 0', NOTE)
      return false
    }
    if (brightness !== cur.brightness || contrast !== cur.contrast) updateRow(key, { ...cur, brightness, contrast })
    return true
  }

  // ---------- 原图、历史版本 ----------

  function hold(on: boolean) {
    holding.value = on && ready.value && !frame.value
  }

  function viewVersion(p: EditPreview | null) {
    if (p) frame.value = null
    versionView.value = p
    versionMarks.value = null
  }

  /** 放大到一处（看到的这一版全尺寸的像素）。 */
  function requestFocus(r: Box) {
    focusRequest.value = { ...r }
  }

  // ---------- 键盘 ----------

  /**
   * 编辑器的键位：Ctrl/⌘+Z 撤销、加 Shift 重做，Ctrl/⌘+S 保存（onSave），按住空格看原图；框选时 Enter 确认、Esc 取消、
   * Delete / Backspace 删选中的框（擦除、框选、新画的照片框章框）。enabled 返回 false 时（没打开、开着确认框）都不管。
   */
  function bindKeys(o: { enabled: () => boolean; onSave: () => void }) {
    useEventListener(document, 'keydown', (e: KeyboardEvent) => {
      if (!o.enabled()) return
      const mod = (e.ctrlKey || e.metaKey) && !e.altKey
      if (mod && e.code === 'KeyS') {
        e.preventDefault()
        if (!e.repeat) o.onSave()
        return
      }
      if (mod && e.code === 'KeyZ') {
        // 输入文字的地方（阈值）留给它自己的撤销。
        if (isEditable(e.target)) return
        e.preventDefault()
        if (e.shiftKey) redo()
        else undo()
        return
      }
      if (isEditable(e.target) || mod || e.altKey) return
      if (e.code === 'Space') {
        e.preventDefault()
        if (!e.repeat) hold(true)
        return
      }
      if (!frame.value) return
      if (e.key === 'Enter') {
        e.preventDefault()
        void confirmFrame()
      } else if (e.key === 'Escape') {
        e.preventDefault()
        cancelFrame()
      } else if ((e.key === 'Delete' || e.key === 'Backspace') && frame.value !== 'crop' && selectedBox.value !== null) {
        e.preventDefault()
        removeBox(selectedBox.value)
      }
    })
    useEventListener(document, 'keyup', (e: KeyboardEvent) => {
      if (e.code === 'Space') hold(false)
    })
    useEventListener(window, 'blur', () => hold(false))
  }

  return {
    source,
    state,
    error,
    ready,
    rows,
    ops,
    dirty,
    stale,
    changing,
    shownRows,
    rowResult,
    busy,
    canUndo,
    canRedo,
    original,
    shown,
    previewError,
    bwOriginal,
    nonColorOriginal,
    rowStatus,
    rowReason,
    display,
    holding,
    versionView,
    versionMarks,
    focusRequest,
    requestFocus,
    frame,
    frameBase,
    cropRect,
    recrop,
    startRecrop,
    frameBoxes,
    frameMarks,
    frameRoom,
    areaTarget,
    selectedBox,
    frameReady,
    open,
    reload,
    switchSource,
    clearOps,
    dropManual,
    hasManual,
    act,
    applyFlow,
    flowEdit,
    startFlowEdit,
    endFlowEdit,
    reorderRows,
    sliderValue,
    setSlider,
    updateRow,
    removeRows,
    setPageScope,
    resetAll,
    undo,
    redo,
    startFrame,
    startAreaFrame,
    startEraseEdit,
    cancelFrame,
    confirmFrame,
    addBox,
    updateBox,
    removeBox,
    removeMark,
    resizeMark,
    setAreaAdjust,
    hold,
    viewVersion,
    bindKeys,
  }
}

export type OpsEditor = ReturnType<typeof useOpsEditor>
