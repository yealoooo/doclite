// 编辑器的状态（requirements 5.12"编辑器"，M17）：原地编辑器（ImageEditor）和 /image 用同一份。界面只维护一串操作（rows），
// 每次把完整的一串发给壳取预览（imageops_preview）；`ops: []` 是打开时的样子（"原图"）。
//
// - open(source)：打开一张图（项目里的页或本机图片），先取 `ops: []` 的预览；操作、撤销重做都清空。
// - act(op)：动作按钮点一下。先带上这个操作取一次预览：自动的没测出东西（results 最后一项 nothing；印章增强没找到章、书脊阴影没找到（M21-3）也是）、
//   对这张图没有意义（not_applicable）、测不了（unavailable：找不了印章，M19-6）、合成后的参数没变（已经是这样了）都不记行，
//   toast 说明；否则记一行、预览换成这一张。
//   keepNothing（/image，要对别的页批量做）：自动的在这一页没测出东西也记一行，行上标"这一页没有"，不 toast。
// - 滑杆（角度、亮度、对比度）：各自只记一行，值变回 0 这一行消失；一次拖动只算一步撤销。
// - 改一行上的参数（轻中重、裁掉涂白、阈值）、删一行、全部还原、撤销、重做：改完按新的这一串取预览（停一小会儿再取，只取最新的）。
//   这一页上测不出东西的自动行（前面的行删了，或 /image 换了一页）留着，行上标"这一页没有"（rowStatus）；框对不上现在的图
//   （invalid_ops）就退回上一步。
// - 预览请求一个接一个发（壳只保证最后一个，这里不让它们互相顶掉）。
// - 框选（裁剪…、擦除…）：在看到的这张图上拖框，坐标按 output_width / width 换算成全尺寸像素，确认后走 act。
// - 历史版本里点一版：viewVersion(preview) 在中间看它，不影响操作。
// - 历史版本里指着一步（M22-2）：versionMarks 是它在看到的这一版上的位置，requestFocus 放大过去（全尺寸的像素，EditCanvas 画、放大）。

import { useEventListener } from '@vueuse/core'
import { computed, ref, shallowRef } from 'vue'
import { toast } from 'vue-sonner'

import type { Shape } from '@/lib/compare'
import {
  ADJUST_MAX,
  type Box,
  DESKEW_MAX,
  editShellErrorText,
  type EditPreview,
  ERASE_MAX,
  isManualOp,
  MAX_OPS,
  nothingText,
  type Op,
  opLabel,
  type OpsPreview,
  previewOps,
  shellErrorCode,
  type Source,
} from '@/lib/imageedit'
import { isEditable } from '@/lib/utils'

/** "本次操作"里的一行。 */
export interface OpRow {
  key: number
  op: Op
  /** 亮度、对比度各记一行（都是 adjust）。 */
  slot?: 'brightness' | 'contrast'
}

export type SliderKind = 'angle' | 'brightness' | 'contrast'

/** 预览图上的框（预览图的像素）。 */
export interface StageRect {
  x: number
  y: number
  w: number
  h: number
}

/** 编辑器里的提示放在下面：顶上中间是撤销、重做，不挡它们。 */
const NOTE = { position: 'bottom-center' } as const

/** 参数变了停这么久再取预览（拖滑杆时只在停下后取）。 */
const SETTLE_MS = 150

function stable(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(stable).join(',')}]`
  if (v && typeof v === 'object') {
    const o = v as Record<string, unknown>
    return `{${Object.keys(o)
      .filter((k) => o[k] !== null && o[k] !== undefined)
      .sort()
      .map((k) => `${JSON.stringify(k)}:${stable(o[k])}`)
      .join(',')}}`
  }
  return JSON.stringify(v)
}

function keyOf(rows: readonly OpRow[]): string {
  return JSON.stringify(rows.map((r) => r.op))
}

export function useOpsEditor(opts: { keepNothing?: boolean } = {}) {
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
  const previewError = ref<string | null>(null)
  /** 动作按钮正在测、正在算。 */
  const busy = ref(false)
  /** 按住"原图"。 */
  const holding = ref(false)
  /** 历史版本里正在看的那一版。 */
  const versionView = shallowRef<EditPreview | null>(null)
  /** 历史版本里指着的一步在看到的这一版上的位置（M22-2）。 */
  const versionMarks = shallowRef<Shape[] | null>(null)
  /** 放大到一处（看到的这一版全尺寸的像素）；每次是新的对象，同一处也能再放大。 */
  const focusRequest = shallowRef<Box | null>(null)

  let gen = 0
  let nextKey = 1
  let sliderSession: SliderKind | null = null
  let timer: ReturnType<typeof setTimeout> | null = null
  /** 下一次打开要让壳重读当前版本。 */
  let freshNext = false

  const ready = computed(() => state.value === 'ready')
  const dirty = computed(() => rows.value.length > 0)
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
  /** 这一行在眼前这张图上的结果（预览还没到时为 null）。 */
  function rowStatus(index: number) {
    return stale.value ? null : (shown.value?.results[index]?.status ?? null)
  }
  /** 这一行在眼前这张图上测不了的原因（unavailable 时；M19-6）。 */
  function rowReason(index: number): string | null {
    return stale.value ? null : (shown.value?.results[index]?.reason ?? null)
  }
  /** 中间显示哪一张。 */
  const display = computed<EditPreview | null>(() => {
    if (versionView.value) return versionView.value
    if (holding.value) return original.value?.preview ?? null
    return shown.value?.preview ?? null
  })

  // ---------- 预览请求：一个接一个 ----------

  let chain: Promise<unknown> = Promise.resolve()
  function serial<T>(fn: () => Promise<T>): Promise<T> {
    const p = chain.then(fn, fn)
    chain = p.catch(() => null)
    return p
  }

  let pumping = false
  async function pump() {
    if (pumping) return
    pumping = true
    try {
      while (ready.value && stale.value && !busy.value) {
        const my = gen
        const src = source.value
        const list = rows.value
        const key = keyOf(list)
        if (!src) break
        try {
          const p = await serial(() => previewOps(src, list.map((r) => r.op)))
          if (my !== gen) break
          if (keyOf(rows.value) !== key) continue
          shown.value = p
          shownKey.value = key
          previewError.value = null
        } catch (e) {
          if (my !== gen) break
          if (shellErrorCode(e) === 'superseded') continue
          if (shellErrorCode(e) === 'invalid_ops' && past.value.length) {
            // 框对不上现在的图（前面的行删了、改了）：退回上一步。
            toast.error(editShellErrorText(e), NOTE)
            const prev = past.value[past.value.length - 1]!
            past.value = past.value.slice(0, -1)
            rows.value = prev
            continue
          }
          previewError.value = editShellErrorText(e)
          break
        }
      }
    } finally {
      pumping = false
    }
  }

  function schedule(settle: boolean) {
    if (timer) clearTimeout(timer)
    timer = setTimeout(
      () => {
        timer = null
        void pump()
      },
      settle ? SETTLE_MS : 0,
    )
  }

  // ---------- 打开 ----------

  function clearOps() {
    rows.value = []
    past.value = []
    future.value = []
    sliderSession = null
    frame.value = null
    holding.value = false
    versionView.value = null
    versionMarks.value = null
    previewError.value = null
  }

  /**
   * 打开一张图（null：什么都不开）。同一张图再调就是重新读（保存、恢复之后）。fresh：这一页刚在壳之外出了新版本（恢复
   * 旧版本），让壳重读当前版本（记到这次预览成功为止）。
   */
  async function open(src: Source | null, opts: { fresh?: boolean } = {}) {
    if (opts.fresh) freshNext = true
    const my = ++gen
    if (timer) clearTimeout(timer)
    timer = null
    clearOps()
    busy.value = false
    source.value = src
    original.value = null
    shown.value = null
    shownKey.value = '[]'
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
      original.value = p
      shown.value = p
      state.value = 'ready'
    } catch (e) {
      if (my !== gen) return
      if (shellErrorCode(e) === 'superseded') return
      state.value = 'error'
      error.value = editShellErrorText(e)
    }
  }

  function reload(opts: { fresh?: boolean } = {}) {
    return open(source.value, opts)
  }

  // ---------- 改这一串操作 ----------

  function commit(next: OpRow[], opts: { settle?: boolean; session?: SliderKind } = {}) {
    if (!(opts.session && opts.session === sliderSession)) past.value = [...past.value, rows.value]
    sliderSession = opts.session ?? null
    future.value = []
    rows.value = next
    versionView.value = null
    schedule(!!opts.settle)
  }

  /** 动作按钮：做一次。返回记没记上。 */
  async function act(op: Op): Promise<boolean> {
    const src = source.value
    if (!ready.value || busy.value || !src) return false
    if (rows.value.length >= MAX_OPS) {
      toast.info(`一次最多 ${MAX_OPS} 步操作，先完成这一次再接着做`, NOTE)
      return false
    }
    const my = gen
    const base = rows.value
    const row: OpRow = { key: nextKey++, op }
    const next = [...base, row]
    busy.value = true
    versionView.value = null
    try {
      const p = await serial(() => previewOps(src, next.map((r) => r.op)))
      if (my !== gen || rows.value !== base) return false
      const r = p.results[p.results.length - 1]
      if (r?.status === 'nothing') {
        if (!opts.keepNothing) {
          toast.info(`${opLabel(op)}：${nothingText(op.type, r.value)}`, NOTE)
          return false
        }
        // 批量的场合：这一页测不出也记一行（行上标"这一页没有"），别的页各自测；已经有同样的一行就不再记。
        if (base.some((x) => JSON.stringify(x.op) === JSON.stringify(op))) {
          toast.info(`${opLabel(op)}：已经是这样了`, NOTE)
          return false
        }
        commit(next)
        shown.value = p
        shownKey.value = keyOf(next)
        previewError.value = null
        return true
      }
      if (r?.status === 'not_applicable') {
        toast.info(`${opLabel(op)}：这张图用不上`, NOTE)
        return false
      }
      if (r?.status === 'unavailable') {
        toast.info(`${opLabel(op)}：${r.reason || '这一页测不了'}`, NOTE)
        return false
      }
      if (!stale.value && shown.value && stable(p.settings_after) === stable(shown.value.settings_after)) {
        toast.info(`${opLabel(op)}：已经是这样了`, NOTE)
        return false
      }
      commit(next)
      shown.value = p
      shownKey.value = keyOf(next)
      previewError.value = null
      return true
    } catch (e) {
      if (my === gen && shellErrorCode(e) !== 'superseded') toast.error(editShellErrorText(e), NOTE)
      return false
    } finally {
      if (my === gen) {
        busy.value = false
        if (stale.value) schedule(false)
      }
    }
  }

  function sliderRow(kind: SliderKind): OpRow | undefined {
    return kind === 'angle' ? rows.value.find((r) => r.op.type === 'deskew_by') : rows.value.find((r) => r.slot === kind)
  }

  function sliderValue(kind: SliderKind): number {
    const op = sliderRow(kind)?.op
    if (!op) return 0
    if (op.type === 'deskew_by') return op.angle
    if (op.type === 'adjust') return kind === 'brightness' ? op.brightness : op.contrast
    return 0
  }

  /** 拖滑杆：只记一行，变回 0 这一行消失。 */
  function setSlider(kind: SliderKind, raw: number) {
    if (!ready.value || busy.value) return
    const max = kind === 'angle' ? DESKEW_MAX : ADJUST_MAX
    let v = Math.max(-max, Math.min(max, kind === 'angle' ? Math.round(raw * 10) / 10 : Math.round(raw)))
    if (v === 0) v = 0
    if (v === sliderValue(kind)) return
    const old = sliderRow(kind)
    const op: Op =
      kind === 'angle'
        ? { type: 'deskew_by', angle: v }
        : { type: 'adjust', brightness: kind === 'brightness' ? v : 0, contrast: kind === 'contrast' ? v : 0 }
    let next: OpRow[]
    if (v === 0) next = rows.value.filter((r) => r !== old)
    else if (old) next = rows.value.map((r) => (r === old ? { ...r, op } : r))
    else next = [...rows.value, { key: nextKey++, op, ...(kind === 'angle' ? {} : { slot: kind }) }]
    commit(next, { settle: true, session: kind })
  }

  /** 滑杆松手：下一次拖是新的一步。 */
  function endSlider() {
    sliderSession = null
  }

  /** 改一行上的参数。 */
  function updateRow(key: number, op: Op, settle = false) {
    if (!ready.value || busy.value) return
    commit(
      rows.value.map((r) => (r.key === key ? { ...r, op } : r)),
      { settle },
    )
  }

  function removeRow(key: number) {
    if (!ready.value || busy.value) return
    commit(rows.value.filter((r) => r.key !== key))
  }

  function resetAll() {
    if (!ready.value || busy.value || !rows.value.length) return
    commit([])
  }

  function undo() {
    if (!ready.value || busy.value || !past.value.length) return
    const prev = past.value[past.value.length - 1]!
    past.value = past.value.slice(0, -1)
    future.value = [...future.value, rows.value]
    rows.value = prev
    sliderSession = null
    versionView.value = null
    schedule(false)
  }

  function redo() {
    if (!ready.value || busy.value || !future.value.length) return
    const next = future.value[future.value.length - 1]!
    future.value = future.value.slice(0, -1)
    past.value = [...past.value, rows.value]
    rows.value = next
    sliderSession = null
    versionView.value = null
    schedule(false)
  }

  /** 换到别的页（/image）：手画的框和手拖的角度只用于画它的那一页，去掉（撤销、重做里的也去掉）。 */
  function dropManual() {
    const strip = (list: OpRow[]) => list.filter((r) => !isManualOp(r.op))
    const dedupe = (lists: OpRow[][]) => {
      const out: OpRow[][] = []
      for (const l of lists.map(strip)) if (!out.length || keyOf(out[out.length - 1]!) !== keyOf(l)) out.push(l)
      return out
    }
    rows.value = strip(rows.value)
    past.value = dedupe(past.value).filter((l, i, a) => i < a.length - 1 || keyOf(l) !== keyOf(rows.value))
    future.value = dedupe(future.value)
  }

  /** 保留这一串操作，换一张图看效果（/image 换页；调用前先 dropManual）。 */
  async function switchSource(src: Source | null) {
    const keep = { rows: rows.value, past: past.value, future: future.value }
    const p = open(src)
    if (src) {
      rows.value = keep.rows
      past.value = keep.past
      future.value = keep.future
    }
    await p
    if (source.value === src && ready.value && stale.value) schedule(false)
  }

  // ---------- 框选 ----------

  const frame = ref<null | 'crop' | 'erase'>(null)
  const cropRect = shallowRef<StageRect | null>(null)
  const eraseBoxes = shallowRef<StageRect[]>([])
  const selectedBox = ref<number | null>(null)
  /** 还能画几个擦除框。 */
  const eraseRoom = computed(() => {
    const cur = shown.value?.settings_after.erase
    return Math.max(0, ERASE_MAX - (Array.isArray(cur) ? cur.length : 0))
  })

  function startFrame(mode: 'crop' | 'erase') {
    if (!ready.value || busy.value || stale.value || !shown.value) return
    if (mode === 'erase' && eraseRoom.value === 0) {
      toast.info(`擦除框最多 ${ERASE_MAX} 个，已经满了`, NOTE)
      return
    }
    versionView.value = null
    holding.value = false
    cropRect.value = null
    eraseBoxes.value = []
    selectedBox.value = null
    frame.value = mode
  }

  function cancelFrame() {
    frame.value = null
  }

  /** 预览像素的框 → 看到的这张图的全尺寸像素（夹在图内、至少 1 像素）。 */
  function toFull(r: StageRect, p: EditPreview): Box {
    const kx = p.output_width / p.width
    const ky = p.output_height / p.height
    const x = Math.max(0, Math.min(p.output_width - 1, Math.round(r.x * kx)))
    const y = Math.max(0, Math.min(p.output_height - 1, Math.round(r.y * ky)))
    return { x, y, w: Math.max(1, Math.min(p.output_width - x, Math.round(r.w * kx))), h: Math.max(1, Math.min(p.output_height - y, Math.round(r.h * ky))) }
  }

  const frameReady = computed(() => (frame.value === 'crop' ? !!cropRect.value : frame.value === 'erase' ? eraseBoxes.value.length > 0 : false))

  async function confirmFrame() {
    const p = shown.value?.preview
    const mode = frame.value
    if (!p || !mode || !frameReady.value) return
    const op: Op =
      mode === 'crop' ? { type: 'crop', ...toFull(cropRect.value!, p), mode: 'cut' } : { type: 'erase', boxes: eraseBoxes.value.map((b) => toFull(b, p)) }
    frame.value = null
    await act(op)
  }

  function addBox(r: StageRect) {
    if (eraseBoxes.value.length >= eraseRoom.value) {
      toast.info(`擦除框最多 ${ERASE_MAX} 个，已经满了`, NOTE)
      return
    }
    eraseBoxes.value = [...eraseBoxes.value, r]
    selectedBox.value = eraseBoxes.value.length - 1
  }
  function updateBox(i: number, r: StageRect) {
    eraseBoxes.value = eraseBoxes.value.map((b, k) => (k === i ? r : b))
  }
  function removeBox(i: number) {
    eraseBoxes.value = eraseBoxes.value.filter((_, k) => k !== i)
    selectedBox.value = null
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
   * Delete / Backspace 删选中的擦除框。enabled 返回 false 时（没打开、开着确认框）都不管。
   */
  function bindKeys(opts: { enabled: () => boolean; onSave: () => void }) {
    useEventListener(document, 'keydown', (e: KeyboardEvent) => {
      if (!opts.enabled()) return
      const mod = (e.ctrlKey || e.metaKey) && !e.altKey
      if (mod && e.code === 'KeyS') {
        e.preventDefault()
        if (!e.repeat) opts.onSave()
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
      } else if ((e.key === 'Delete' || e.key === 'Backspace') && frame.value === 'erase' && selectedBox.value !== null) {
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
    cropRect,
    eraseBoxes,
    selectedBox,
    frameReady,
    open,
    reload,
    switchSource,
    clearOps,
    dropManual,
    act,
    sliderValue,
    setSlider,
    endSlider,
    updateRow,
    removeRow,
    resetAll,
    undo,
    redo,
    startFrame,
    cancelFrame,
    confirmFrame,
    addBox,
    updateBox,
    removeBox,
    hold,
    viewVersion,
    bindKeys,
  }
}

export type OpsEditor = ReturnType<typeof useOpsEditor>
