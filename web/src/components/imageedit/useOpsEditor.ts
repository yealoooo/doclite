// 编辑器的状态（requirements 5.12"编辑器"，M17）：原地编辑器（ImageEditor）和 /image 用同一份。界面只维护一串操作（rows），
// 每次把完整的一串发给壳取预览（imageops_preview）；`ops: []` 是打开时的样子（"原图"）。
//
// - open(source)：打开一张图（项目里的页或本机图片），先取 `ops: []` 的预览；操作、撤销重做都清空。
// - act(op)：动作按钮点一下。先带上这个操作取一次预览：自动的没测出东西（results 最后一项 nothing；印章增强没找到章、书脊阴影没找到（M21-3）也是）、
//   对这张图没有意义（not_applicable）、测不了（unavailable：找不了印章，M19-6）、合成后的参数没变（已经是这样了）都不记行，
//   toast 说明；否则记一行、预览换成这一张。
//   keepNothing（/image，要对别的页批量做）：自动的在这一页没测出东西也记一行，行上标"这一页没有"，不 toast。
// - applyFlow(name, steps)：点一个处理流程的按钮（M20-1；M23-2 的清理背景是预置的那一个）：一次加上几步（操作栏给的，同各自的
//   按钮），整个算一步撤销。已经有同一种操作的行的不加、不改；做不了的（off：黑白图、灰度图做不了，同各自的按钮；客户端太旧做不了）
//   跳过。一次取预览（这几步一起加上），按 results 一一对应：同 act 的规则，测不出（keepNothing 时照样记）、用不上、测不了、合成后
//   这一步的参数没变的不记；记下的提交成一步。去掉了的行之后再取一次预览（去掉的都没改参数，图不变，先照样显示这一张）。一个 toast
//   说做了（/image：加了）几步、哪几步没做和原因，开头是流程的名字。
// - 改流程（M20-1，/image）：startFlowEdit(flow, rows) 把这一页的操作换成流程的几步（一行不少，测不出、用不上的照样是行，行上标出来），
//   原来的操作、撤销重做先收起来；reorderRows 拖校正几步的先后（按新的这一串再取预览）；endFlowEdit 回到原来的操作。
//   换页（switchSource）时还在改；重新打开（open）、clearOps 就不改了（收起来的也不要了）。
// - 滑杆（角度、亮度、对比度）：各自只记一行，值变回 0 这一行消失；一次拖动只算一步撤销。
// - 改一行上的参数（轻中重、裁掉涂白、阈值）、删一行、全部还原、撤销、重做：改完按新的这一串取预览（停一小会儿再取，只取最新的）。
//   这一页上测不出东西的自动行（前面的行删了，或 /image 换了一页）留着，行上标"这一页没有"（rowStatus）；框对不上现在的图
//   （invalid_ops）就退回上一步。
// - 预览请求一个接一个发（壳只保证最后一个，这里不让它们互相顶掉）。
// - 框选（裁剪…、擦除…）：在看到的这张图上拖框，坐标按 output_width / width 换算成全尺寸像素，确认后走 act。
// - 局部处理（M22-3，能力 imageops6）：
//   - 框选（frame 'area'）：文字增强、去噪、锐化、亮度对比度那一行切到"框选"（startAreaFrame），在图上拖框（可以多个），"好了"后
//     这一行的 op 带 boxes（亮度、对比度的滑杆那一行变成一行带两个值的"亮度对比度 · 框选"，滑杆回到 0）。框的坐标系是做这一步时
//     看到的图：这一行后面有改几何的操作（转角、纠斜、展平、裁掉）时先取前面几行的预览，在它上面画；
//   - 改照片框、章框（frame 'photos'、'seals'）：现有的框（预览结果的 boxes，换到这张预览上）画出来，✕ 删、拖角改大小（删掉原来的、
//     加一个新的横平竖直的框）、空白处拖出新的；"好了"记一行 photo_boxes / seal_boxes（add：新画的，看到的图上的全尺寸像素；
//     remove：删掉的，参数里的原图坐标），没改就不记。
// - 历史版本里点一版：viewVersion(preview) 在中间看它，不影响操作。
// - 历史版本里指着一步（M22-2）：versionMarks 是它在看到的这一版上的位置，requestFocus 放大过去（全尺寸的像素，EditCanvas 画、放大）。

import { useEventListener } from '@vueuse/core'
import { computed, ref, shallowRef } from 'vue'
import { toast } from 'vue-sonner'

import type { Mark, Shape } from '@/lib/compare'
// 编辑器的提示出在大图区域的底部中间（见 lib/edit-note）：顶上中间是撤销、重做，/image 大图下面是缩略图，都不挡。
import { EDIT_NOTE as NOTE } from '@/lib/edit-note'
import {
  ADJUST_MAX,
  AREAS_MAX,
  type AreaOpType,
  type Box,
  changesGeometry,
  DESKEW_MAX,
  editShellErrorText,
  type EditPreview,
  ERASE_MAX,
  isAreaOp,
  isAreaType,
  isLevelOp,
  isManualOp,
  type Level,
  MAX_OPS,
  nothingText,
  type Op,
  opLabel,
  type OpResult,
  type OpsPreview,
  type OpType,
  PHOTOS_MAX,
  previewOps,
  SEALS_MAX,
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

/** 框选的方式：裁剪、擦除（M13），框选（局部处理）、改照片框、改章框（M22-3）。 */
export type FrameMode = 'crop' | 'erase' | 'area' | 'photos' | 'seals'

/** 改照片框、章框时现有的一个框（M22-3）。 */
export interface StageMark {
  /** 参数里的原图坐标（删掉时原样放进 remove）。 */
  box: Box
  /** 在预览图上的四个角（预览图的像素）；整个裁掉了的为 null（不画，照样算个数）。 */
  corners: [number, number][] | null
  /** 换到这张图上还是横平竖直的（box），还是斜的（polygon）。 */
  shape: 'box' | 'polygon'
  removed: boolean
}

/** 框选的那一行（frame 'area'）：哪一行、哪一种，档或亮度、对比度。 */
export interface AreaTarget {
  key: number
  type: AreaOpType
  level?: Level
  brightness?: number
  contrast?: number
}

/**
 * 处理流程的一步（M20-1；M23-2 的清理背景）：操作（同那个按钮的），做不了时 off 是原因（同那个按钮的说明气泡）；亮度、对比度带 slot
 * （同滑杆的行）。group：流程里的第几步（亮度对比度一步拆成两行时两行同一个，提示里按步数算）。
 */
export interface FlowStep {
  op: Op
  off: string | null
  slot?: 'brightness' | 'contrast'
  group?: number
}

/** 正在改的流程（M20-1）。 */
export interface FlowEditTarget {
  id: string
  flow_name: string
  updated_at: string
}

/** 流程的几步合成后各自写哪一项参数：看"这一步的参数没变"。 */
const STEP_KEY: Partial<Record<OpType, string>> = {
  rotate: 'rotate',
  orient: 'rotate',
  deskew: 'deskew',
  dewarp: 'dewarp',
  crop_auto: 'crop',
  holes: 'erase',
  spine: 'spine',
  despeckle: 'despeckle',
  whiten: 'whiten',
  seal: 'seal',
  text_enhance: 'text_enhance',
  adjust: 'adjust',
  grayscale: 'grayscale',
  sharpen: 'sharpen',
  binarize: 'binarize',
}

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

/**
 * 流程里这一步为什么不记（null：记）：同 act 的规则。keepNothing：测不出的也记。before 是加这几步之前的参数（预览不是最新的
 * 时为 null，不看参数变没变）。
 */
function stepSkip(op: Op, r: OpResult | undefined, keepNothing: boolean, before: Record<string, unknown> | null, after: Record<string, unknown>): string | null {
  if (r?.status === 'nothing') return keepNothing ? null : nothingText(op.type, r.value)
  if (r?.status === 'not_applicable') return '这张图用不上'
  if (r?.status === 'unavailable') return r.reason || '这一页测不了'
  const key = STEP_KEY[op.type]
  if (before && key && stable(before[key]) === stable(after[key])) return '已经是这样了'
  return null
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
  /** 有没保存的东西：有操作，或者正在改流程（M20-1；一行都没有也算，收起来的操作还在）。 */
  const dirty = computed(() => rows.value.length > 0 || !!flowEdit.value)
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

  /** 点一个处理流程（M20-1；清理背景 M23-2）：一次加上几步，整个算一步撤销。name 是提示的开头。返回记没记上。 */
  async function applyFlow(name: string, steps: FlowStep[]): Promise<boolean> {
    const src = source.value
    if (!ready.value || busy.value || !src) return false
    const base = rows.value
    // 框选的行（只处理框里的）和整页的那一步可以同时有，不算同一种。
    const has = new Set(base.filter((r) => !isAreaOp(r.op)).map((r) => r.op.type))
    // 已经有同一种操作的行的不加、不改。
    const todo = steps.filter((s) => !has.has(s.op.type))
    const existed = todo.length < steps.length
    const groupOf = new Map<number, number>()
    const added: OpRow[] = todo
      .filter((s) => !s.off)
      .map((s) => {
        const key = nextKey++
        if (s.group !== undefined) groupOf.set(key, s.group)
        return { key, op: { ...s.op }, ...(s.slot ? { slot: s.slot } : {}) }
      })
    const verb = opts.keepNothing ? '加' : '做'
    const report = (n: number, skipped: string[]) => {
      const tail = skipped.length ? `；没${verb}：${skipped.join('、')}` : ''
      let msg: string
      if (n) msg = `${name}：${verb}了 ${n} 步${tail}`
      else if (existed) msg = `${name}：已经是这样了`
      else msg = opts.keepNothing ? `${name}：没有可加的${tail}` : `${name}：这一页不用处理`
      toast.info(msg, NOTE)
    }
    if (!added.length) {
      report(0, todo.map((s) => `${opLabel(s.op)}（${s.off}）`))
      return false
    }
    if (base.length + added.length > MAX_OPS) {
      toast.info(`一次最多 ${MAX_OPS} 步操作，先完成这一次再接着做`, NOTE)
      return false
    }
    const my = gen
    const next = [...base, ...added]
    busy.value = true
    versionView.value = null
    try {
      const p = await serial(() => previewOps(src, next.map((r) => r.op)))
      if (my !== gen || rows.value !== base) return false
      const before = !stale.value && shown.value ? shown.value.settings_after : null
      const kept: OpRow[] = []
      const skipped: string[] = []
      let k = 0
      for (const s of todo) {
        if (s.off) {
          skipped.push(`${opLabel(s.op)}（${s.off}）`)
          continue
        }
        const row = added[k]!
        const why = stepSkip(row.op, p.results[base.length + k], !!opts.keepNothing, before, p.settings_after)
        k++
        if (why) skipped.push(`${opLabel(row.op)}（${why}）`)
        else kept.push(row)
      }
      // 按流程的步数算（亮度对比度一步记成两行）。
      report(new Set(kept.map((r, i) => groupOf.get(r.key) ?? `row${i}`)).size, skipped)
      if (!kept.length) return false
      commit([...base, ...kept])
      // 不记的几步都没改参数，图就是这一张，先照样显示；行的结果等按留下的这一串再取的预览（这时 stale）。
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
    // 改流程时收起来的原来的操作也是画在这一页上的（M20-1）。
    if (flowSaved) {
      const kept = strip(flowSaved.rows)
      flowSaved = {
        rows: kept,
        past: dedupe(flowSaved.past).filter((l, i, a) => i < a.length - 1 || keyOf(l) !== keyOf(kept)),
        future: dedupe(flowSaved.future),
      }
    }
  }

  /** 有手画的框、手拖的角度（含改流程时收起来的原来的操作）：换页前要确认去掉。 */
  function hasManual(): boolean {
    return rows.value.some((r) => isManualOp(r.op)) || !!flowSaved?.rows.some((r) => isManualOp(r.op))
  }

  /** 保留这一串操作，换一张图看效果（/image 换页；调用前先 dropManual）。 */
  async function switchSource(src: Source | null) {
    const keep = { rows: rows.value, past: past.value, future: future.value, edit: flowEdit.value, saved: flowSaved }
    const p = open(src)
    if (src || keep.edit) {
      // 正在改流程时没有页可看（这一排空了）也接着改，有页了在它上面预览。
      rows.value = keep.rows
      past.value = keep.past
      future.value = keep.future
      flowEdit.value = keep.edit
      flowSaved = keep.saved
    }
    await p
    if (source.value === src && ready.value && stale.value) schedule(false)
  }

  // ---------- 改流程（M20-1） ----------

  /** 正在改的流程（/image）；没在改时为 null。 */
  const flowEdit = shallowRef<FlowEditTarget | null>(null)
  /** 进改流程之前这一页的操作和撤销重做（取消、保存后回到它）。 */
  let flowSaved: { rows: OpRow[]; past: OpRow[][]; future: OpRow[][] } | null = null

  /** 进改流程：这一页的操作换成流程的几步（一行一行，同流程按钮加的行）。返回进没进。 */
  function startFlowEdit(target: FlowEditTarget, list: { op: Op; slot?: 'brightness' | 'contrast' }[]): boolean {
    if (!ready.value || busy.value || frame.value) return false
    if (!flowEdit.value) flowSaved = { rows: rows.value, past: past.value, future: future.value }
    flowEdit.value = target
    rows.value = list.map((x) => ({ key: nextKey++, op: { ...x.op }, ...(x.slot ? { slot: x.slot } : {}) }))
    past.value = []
    future.value = []
    sliderSession = null
    versionView.value = null
    schedule(false)
    return true
  }

  /** 出改流程（取消、保存了）：回到进来之前这一页的操作。 */
  function endFlowEdit() {
    if (!flowEdit.value) return
    const saved = flowSaved
    flowEdit.value = null
    flowSaved = null
    frame.value = null
    rows.value = saved?.rows ?? []
    past.value = saved?.past ?? []
    future.value = saved?.future ?? []
    sliderSession = null
    if (ready.value) schedule(false)
  }

  /** 按 keys 的先后重排这几行（拖动；没列的行不动）。顺序变了就是新的一步（撤销得回来），按新的这一串取预览。 */
  function reorderRows(keys: number[]) {
    if (!ready.value || busy.value) return
    const byKey = new Map(rows.value.map((r) => [r.key, r]))
    const moving = new Set(keys)
    const queue = keys.map((k) => byKey.get(k)).filter((r): r is OpRow => !!r)
    if (queue.length !== keys.length) return
    const next = rows.value.map((r) => (moving.has(r.key) ? queue.shift()! : r))
    if (keyOf(next) === keyOf(rows.value) && next.every((r, i) => r === rows.value[i])) return
    commit(next)
  }

  // ---------- 框选 ----------

  const frame = ref<FrameMode | null>(null)
  /** 框选时看到的那一张（框的坐标系）：一般是最近的预览；框选的那一行后面有改几何的操作时是前面几行的预览。 */
  const frameBase = shallowRef<EditPreview | null>(null)
  const cropRect = shallowRef<StageRect | null>(null)
  /** 框选里画的框（擦除、框选、新画的照片框和章框；预览图的像素）。 */
  const frameBoxes = shallowRef<StageRect[]>([])
  const selectedBox = ref<number | null>(null)
  /** 改照片框、章框时现有的框（M22-3）。 */
  const frameMarks = shallowRef<StageMark[]>([])
  /** 框选的那一行（M22-3）。 */
  const areaTarget = shallowRef<AreaTarget | null>(null)

  /** settings_after 里框选的框一共几个（四种合起来）。 */
  function areasCount(p: OpsPreview | null): number {
    const a = p?.settings_after.areas
    if (!a || typeof a !== 'object') return 0
    return Object.values(a as Record<string, unknown>).reduce<number>((n, v) => n + (Array.isArray(v) ? v.length : 0), 0)
  }

  /** 这次还能新画几个框。 */
  const frameRoom = computed(() => {
    const p = shown.value
    switch (frame.value) {
      case 'erase': {
        const cur = p?.settings_after.erase
        return Math.max(0, ERASE_MAX - (Array.isArray(cur) ? cur.length : 0))
      }
      case 'area': {
        // 这一行原来的框换成这次画的。
        const row = rows.value.find((r) => r.key === areaTarget.value?.key)
        const own = row && isAreaOp(row.op) ? row.op.boxes.length : 0
        return Math.max(0, AREAS_MAX - (areasCount(p) - own))
      }
      case 'photos':
      case 'seals': {
        const left = frameMarks.value.filter((m) => !m.removed).length
        return Math.max(0, (frame.value === 'photos' ? PHOTOS_MAX : SEALS_MAX) - left)
      }
      default:
        return 0
    }
  })

  function fullMessage(mode: FrameMode | null): string {
    if (mode === 'area') return `框选的框最多 ${AREAS_MAX} 个（四种合起来），已经满了`
    if (mode === 'photos') return `照片框最多 ${PHOTOS_MAX} 个，已经满了，先删掉不要的`
    if (mode === 'seals') return `章框最多 ${SEALS_MAX} 个，已经满了，先删掉不要的`
    return `擦除框最多 ${ERASE_MAX} 个，已经满了`
  }

  /** 进框选之前的检查；能进时清掉上一次的框。 */
  function beginFrame(): boolean {
    if (!ready.value || busy.value || stale.value || !shown.value) return false
    versionView.value = null
    holding.value = false
    cropRect.value = null
    frameBoxes.value = []
    frameMarks.value = []
    selectedBox.value = null
    areaTarget.value = null
    frameBase.value = shown.value.preview
    return true
  }

  /** 工具按钮的框选：裁剪…、擦除…，照片框…、章框…（M22-3，现有的框从最近的预览来）。 */
  function startFrame(mode: 'crop' | 'erase' | 'photos' | 'seals') {
    if (mode === 'erase') {
      const cur = shown.value?.settings_after.erase
      if (ERASE_MAX - (Array.isArray(cur) ? cur.length : 0) <= 0) {
        toast.info(fullMessage('erase'), NOTE)
        return
      }
    }
    if (!beginFrame()) return
    if (mode === 'photos' || mode === 'seals') {
      const p = shown.value!.preview
      const list = (mode === 'photos' ? shown.value!.boxes?.photos : shown.value!.boxes?.seals) ?? []
      frameMarks.value = list.map((b) => ({ box: { ...b.box }, ...markCorners(b.mark, p), removed: false }))
    }
    frame.value = mode
  }

  /**
   * 文字增强、去噪、锐化、亮度对比度那一行切到框选、改范围（M22-3）。这一行后面有改几何的操作时，框画在前面几行的预览上（做这一步时
   * 看到的图）。
   */
  async function startAreaFrame(key: number) {
    const src = source.value
    const i = rows.value.findIndex((r) => r.key === key)
    const row = rows.value[i]
    if (!src || !row || !isAreaType(row.op.type) || !beginFrame()) return
    const op = row.op
    const own = isAreaOp(op) ? op.boxes.length : 0
    if (AREAS_MAX - (areasCount(shown.value) - own) <= 0) {
      toast.info(fullMessage('area'), NOTE)
      return
    }
    let base = shown.value!.preview
    if (rows.value.slice(i + 1).some((r) => changesGeometry(r.op))) {
      const my = gen
      const list = rows.value
      busy.value = true
      try {
        const p = await serial(() => previewOps(src, list.slice(0, i).map((r) => r.op)))
        if (my !== gen || rows.value !== list) return
        base = p.preview
      } catch (e) {
        if (my === gen && shellErrorCode(e) !== 'superseded') toast.error(editShellErrorText(e), NOTE)
        return
      } finally {
        if (my === gen) busy.value = false
      }
    }
    frameBase.value = base
    frameBoxes.value = isAreaOp(op) ? op.boxes.map((b) => toStage(b, base)) : []
    areaTarget.value =
      op.type === 'adjust'
        ? {
            key,
            type: 'adjust',
            // 滑杆那一行：原来的那个值，另一个 0。
            brightness: row.slot === 'contrast' ? 0 : op.brightness,
            contrast: row.slot === 'brightness' ? 0 : op.contrast,
          }
        : { key, type: op.type as AreaOpType, level: isLevelOp(op) ? op.level : 'medium' }
    frame.value = 'area'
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

  /** 全尺寸像素的框 → 预览像素。 */
  function toStage(b: Box, p: EditPreview): StageRect {
    const kx = p.width / p.output_width
    const ky = p.height / p.output_height
    return { x: b.x * kx, y: b.y * ky, w: b.w * kx, h: b.h * ky }
  }

  /** 预览结果里一个框的位置（全尺寸输出上）→ 预览图上的四个角。 */
  function markCorners(m: Mark | null, p: EditPreview): Pick<StageMark, 'corners' | 'shape'> {
    const kx = p.width / p.output_width
    const ky = p.height / p.output_height
    if (m?.shape === 'box' && m.points.length >= 2) {
      const [[x0, y0], [x1, y1]] = m.points as [[number, number], [number, number]]
      const c: [number, number][] = [
        [x0, y0],
        [x1, y0],
        [x1, y1],
        [x0, y1],
      ]
      return { corners: c.map(([x, y]) => [x * kx, y * ky]), shape: 'box' }
    }
    if (m?.shape === 'polygon' && m.points.length >= 3) return { corners: m.points.map(([x, y]) => [x * kx, y * ky]), shape: 'polygon' }
    return { corners: null, shape: 'box' }
  }

  const frameReady = computed(() => {
    switch (frame.value) {
      case 'crop':
        return !!cropRect.value
      case 'erase':
        return frameBoxes.value.length > 0
      case 'area': {
        const t = areaTarget.value
        return frameBoxes.value.length > 0 && !!t && (t.type !== 'adjust' || !!t.brightness || !!t.contrast)
      }
      case 'photos':
      case 'seals':
        // 没改就不记行（"好了"照样能点）。
        return true
      default:
        return false
    }
  })

  async function confirmFrame() {
    const p = frameBase.value
    const mode = frame.value
    if (!p || !mode || !frameReady.value) return
    const drawn = frameBoxes.value.map((b) => toFull(b, p))
    frame.value = null
    if (mode === 'crop') {
      await act({ type: 'crop', ...toFull(cropRect.value!, p), mode: 'cut' })
    } else if (mode === 'erase') {
      await act({ type: 'erase', boxes: drawn })
    } else if (mode === 'area') {
      const t = areaTarget.value!
      const row = rows.value.find((r) => r.key === t.key)
      if (!row || !ready.value || busy.value) return
      const cur = row.op
      const op: Op =
        t.type === 'adjust'
          ? { type: 'adjust', brightness: t.brightness ?? 0, contrast: t.contrast ?? 0, boxes: drawn }
          : { type: t.type, level: isLevelOp(cur) ? cur.level : (t.level ?? 'medium'), boxes: drawn }
      // 滑杆的那一行不再是滑杆的（slot 去掉）：整页的滑杆回到 0。
      commit(rows.value.map((r) => (r.key === t.key ? { key: r.key, op } : r)))
    } else {
      const remove = frameMarks.value.filter((m) => m.removed).map((m) => ({ ...m.box }))
      if (!drawn.length && !remove.length) return
      await act({ type: mode === 'photos' ? 'photo_boxes' : 'seal_boxes', ...(drawn.length ? { add: drawn } : {}), ...(remove.length ? { remove } : {}) })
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

  /** 框选的亮度对比度那一行上改两个值（M22-3）：不能都是 0。 */
  function setAreaAdjust(key: number, kind: 'brightness' | 'contrast', raw: number) {
    const cur = rows.value.find((r) => r.key === key)?.op
    if (!cur || cur.type !== 'adjust' || !('boxes' in cur) || !Number.isFinite(raw)) return false
    const v = Math.max(-ADJUST_MAX, Math.min(ADJUST_MAX, Math.round(raw))) || 0
    const brightness = kind === 'brightness' ? v : cur.brightness
    const contrast = kind === 'contrast' ? v : cur.contrast
    if (!brightness && !contrast) {
      toast.info('框选的亮度、对比度不能都是 0', NOTE)
      return false
    }
    if (brightness !== cur.brightness || contrast !== cur.contrast) updateRow(key, { ...cur, brightness, contrast }, true)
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
    endSlider,
    updateRow,
    removeRow,
    resetAll,
    undo,
    redo,
    startFrame,
    startAreaFrame,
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
