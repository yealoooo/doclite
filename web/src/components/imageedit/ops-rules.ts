// 编辑器"本次操作"的规则（纯函数，从 useOpsEditor 抽出来的，useOpsEditor 接线；requirements 5.12"编辑器"）：行的类型、
// 做一步记不记、滑杆那一行、重排、处理流程一次加几步、框选能画几个框和框选后的那一行。

import {
  ADJUST_MAX,
  type AreaOpType,
  AREAS_MAX,
  type Box,
  DESKEW_MAX,
  ERASE_MAX,
  isAreaOp,
  isLevelOp,
  type Level,
  MAX_OPS,
  nothingText,
  type Op,
  opLabel,
  type OpResult,
  type OpsPreview,
  type OpType,
  PHOTOS_MAX,
  SEALS_MAX,
} from '@/lib/image-edit'

import type { StageMark } from './stage-geometry'

/** "本次操作"里的一行。 */
export interface OpRow {
  key: number
  op: Op
  /** 亮度、对比度各记一行（都是 adjust）。 */
  slot?: 'brightness' | 'contrast'
}

export type SliderKind = 'angle' | 'brightness' | 'contrast'

/** 框选的方式：裁剪、擦除，框选（局部处理）、改照片框、改章框。 */
export type FrameMode = 'crop' | 'erase' | 'area' | 'photos' | 'seals'

/**
 * 框选的那一行（frame 'area'）：哪一行、哪一种，档或亮度、对比度。整页的亮度、对比度是两行（各一个滑杆），框选时并成一行：
 * merge 是并进来、"好了"后去掉的另一行。
 */
export interface AreaTarget {
  key: number
  type: AreaOpType
  level?: Level
  brightness?: number
  contrast?: number
  merge?: number[]
}

/**
 * 处理流程的一步：操作（同那个按钮的），做不了时 off 是原因（同那个按钮的说明气泡）；亮度、对比度带 slot（同滑杆的行）。
 * group：流程里的第几步（亮度对比度一步拆成两行时两行同一个，提示里按步数算）。
 */
export interface FlowStep {
  op: Op
  off: string | null
  slot?: 'brightness' | 'contrast'
  group?: number
}

/** 正在改的流程。 */
export interface FlowEditTarget {
  id: string
  flow_name: string
  updated_at: string
}

export const MAX_OPS_TEXT = `一次最多 ${MAX_OPS} 步操作，先完成这一次再接着做`

/** 值的稳定写法（键排序、去掉空的），比较参数变没变。 */
export function stable(v: unknown): string {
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

/** 这一串操作的键（同一串操作同一个键：预览对不对得上）。 */
export function keyOf(rows: readonly OpRow[]): string {
  return JSON.stringify(rows.map((r) => r.op))
}

// ---------- 记不记 ----------

/**
 * 动作按钮点了一下，这一步为什么不记（null：记）：自动的没测出东西、用不上、测不了、合成后的参数没变。keepNothing（/image，
 * 要对别的页批量做）：测不出的也记，只是已经有同样的一行时不再记。before 是加这一步之前的参数（预览不是最新的时为 null，不看）。
 */
export function actSkip(
  op: Op,
  r: OpResult | undefined,
  o: { keepNothing: boolean; base: readonly OpRow[]; before: Record<string, unknown> | null; after: Record<string, unknown> },
): string | null {
  if (r?.status === 'nothing') {
    if (!o.keepNothing) return nothingText(op.type, r.value)
    return o.base.some((x) => JSON.stringify(x.op) === JSON.stringify(op)) ? '已经是这样了' : null
  }
  if (r?.status === 'not_applicable') return '这张图用不上'
  if (r?.status === 'unavailable') return r.reason || '这一页测不了'
  if (o.before && stable(o.before) === stable(o.after)) return '已经是这样了'
  return null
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

/**
 * 流程里这一步为什么不记（null：记）：同 actSkip，只是"参数没变"只看这一步写的那一项。keepNothing：测不出的也记。before 是
 * 加这几步之前的参数（预览不是最新的时为 null，不看参数变没变）。
 */
export function stepSkip(op: Op, r: OpResult | undefined, keepNothing: boolean, before: Record<string, unknown> | null, after: Record<string, unknown>): string | null {
  if (r?.status === 'nothing') return keepNothing ? null : nothingText(op.type, r.value)
  if (r?.status === 'not_applicable') return '这张图用不上'
  if (r?.status === 'unavailable') return r.reason || '这一页测不了'
  const key = STEP_KEY[op.type]
  if (before && key && stable(before[key]) === stable(after[key])) return '已经是这样了'
  return null
}

// ---------- 滑杆 ----------

/** 滑杆那一行：角度是 deskew_by，亮度、对比度按 slot。 */
function sliderRow(rows: readonly OpRow[], kind: SliderKind): OpRow | undefined {
  return kind === 'angle' ? rows.find((r) => r.op.type === 'deskew_by') : rows.find((r) => r.slot === kind)
}

export function sliderValue(rows: readonly OpRow[], kind: SliderKind): number {
  const op = sliderRow(rows, kind)?.op
  if (!op) return 0
  if (op.type === 'deskew_by') return op.angle
  if (op.type === 'adjust') return kind === 'brightness' ? op.brightness : op.contrast
  return 0
}

/** 滑杆的值：夹到范围里，角度到 0.1°，亮度、对比度到整数（-0 当 0）。 */
export function clampSlider(kind: SliderKind, raw: number): number {
  const max = kind === 'angle' ? DESKEW_MAX : ADJUST_MAX
  const v = Math.max(-max, Math.min(max, kind === 'angle' ? Math.round(raw * 10) / 10 : Math.round(raw)))
  return v === 0 ? 0 : v
}

/** 滑杆拖到 v 后的这一串：只记一行，0 时这一行去掉，没有时加在最后（newKey 给新行的 key）。 */
export function withSlider(rows: readonly OpRow[], kind: SliderKind, v: number, newKey: () => number): OpRow[] {
  const old = sliderRow(rows, kind)
  const op: Op =
    kind === 'angle'
      ? { type: 'deskew_by', angle: v }
      : { type: 'adjust', brightness: kind === 'brightness' ? v : 0, contrast: kind === 'contrast' ? v : 0 }
  if (v === 0) return rows.filter((r) => r !== old)
  if (old) return rows.map((r) => (r === old ? { ...r, op } : r))
  return [...rows, { key: newKey(), op, ...(kind === 'angle' ? {} : { slot: kind }) }]
}

/** 框选的亮度、对比度的值：夹到范围里、整数（没有 -0）。 */
export function clampAdjust(raw: number): number {
  return Math.max(-ADJUST_MAX, Math.min(ADJUST_MAX, Math.round(raw))) || 0
}

// ---------- 重排 ----------

/** 按 keys 的先后重排这几行（没列的行不动）。keys 里有不存在的行、顺序没变时为 null。 */
export function reorder(rows: readonly OpRow[], keys: readonly number[]): OpRow[] | null {
  const byKey = new Map(rows.map((r) => [r.key, r]))
  const moving = new Set(keys)
  const queue = keys.map((k) => byKey.get(k)).filter((r): r is OpRow => !!r)
  if (queue.length !== keys.length) return null
  const next = rows.map((r) => (moving.has(r.key) ? queue.shift()! : r))
  if (keyOf(next) === keyOf(rows) && next.every((r, i) => r === rows[i])) return null
  return next
}

// ---------- 处理流程一次加几步 ----------

export interface FlowPlan {
  /** 要加的几步（已经有同一种操作的行的不加、不改）。 */
  todo: FlowStep[]
  /** 有几步是因为已经有了才不加的。 */
  existed: boolean
  /** 能做的几步的新行（todo 里 off 的不算）。 */
  added: OpRow[]
  /** 新行的 key → 流程里的第几步。 */
  groupOf: Map<number, number>
}

/** 点一个处理流程：在 base 后面加哪几行。框选的行（只处理框里的）和整页的那一步可以同时有，不算同一种。 */
export function planFlow(base: readonly OpRow[], steps: readonly FlowStep[], newKey: () => number): FlowPlan {
  const has = new Set(base.filter((r) => !isAreaOp(r.op)).map((r) => r.op.type))
  const todo = steps.filter((s) => !has.has(s.op.type))
  const groupOf = new Map<number, number>()
  const added: OpRow[] = todo
    .filter((s) => !s.off)
    .map((s) => {
      const key = newKey()
      if (s.group !== undefined) groupOf.set(key, s.group)
      return { key, op: { ...s.op }, ...(s.slot ? { slot: s.slot } : {}) }
    })
  return { todo, existed: todo.length < steps.length, added, groupOf }
}

/** 做不了的几步的说明（"锐化（黑白图做不了）"）。 */
export function offSteps(todo: readonly FlowStep[]): string[] {
  return todo.filter((s) => s.off).map((s) => `${opLabel(s.op)}（${s.off}）`)
}

/**
 * 加上几步一起取的预览回来了：按 results 一一对应（新行从 baseLen 起），哪几行留下、哪几步没记和原因（做不了的按流程里的先后
 * 排在一起）。
 */
export function pickFlowRows(
  plan: FlowPlan,
  results: readonly OpResult[],
  baseLen: number,
  o: { keepNothing: boolean; before: Record<string, unknown> | null; after: Record<string, unknown> },
): { kept: OpRow[]; skipped: string[] } {
  const kept: OpRow[] = []
  const skipped: string[] = []
  let k = 0
  for (const s of plan.todo) {
    if (s.off) {
      skipped.push(`${opLabel(s.op)}（${s.off}）`)
      continue
    }
    const row = plan.added[k]!
    const why = stepSkip(row.op, results[baseLen + k], o.keepNothing, o.before, o.after)
    k++
    if (why) skipped.push(`${opLabel(row.op)}（${why}）`)
    else kept.push(row)
  }
  return { kept, skipped }
}

/** 留下的行是流程里的几步（亮度对比度一步记成两行）。 */
export function flowStepCount(kept: readonly OpRow[], groupOf: ReadonlyMap<number, number>): number {
  return new Set(kept.map((r, i) => groupOf.get(r.key) ?? `row${i}`)).size
}

/** 点流程后的提示：做了（/image：加了）几步、哪几步没做和原因，开头是流程的名字。 */
export function flowReport(name: string, n: number, skipped: readonly string[], existed: boolean, keepNothing: boolean): string {
  const verb = keepNothing ? '加' : '做'
  const tail = skipped.length ? `；没${verb}：${skipped.join('、')}` : ''
  if (n) return `${name}：${verb}了 ${n} 步${tail}`
  if (existed) return `${name}：已经是这样了`
  return keepNothing ? `${name}：没有可加的${tail}` : `${name}：这一页不用处理`
}

// ---------- 框选 ----------

/** settings_after 里框选的框一共几个（四种合起来）。 */
function areasCount(p: OpsPreview | null): number {
  const a = p?.settings_after.areas
  if (!a || typeof a !== 'object') return 0
  return Object.values(a as Record<string, unknown>).reduce<number>((n, v) => n + (Array.isArray(v) ? v.length : 0), 0)
}

/** 还能画几个擦除框（改一行擦除的范围时，这一行原来的框换成这次画的）。 */
export function eraseRoom(p: OpsPreview | null, row?: OpRow): number {
  const cur = p?.settings_after.erase
  const own = row?.op.type === 'erase' ? row.op.boxes.length : 0
  return Math.max(0, ERASE_MAX - ((Array.isArray(cur) ? cur.length : 0) - own))
}

/** 框选这一行还能画几个框（这一行原来的框换成这次画的）。 */
export function areaRoom(p: OpsPreview | null, row: OpRow | undefined): number {
  const own = row && isAreaOp(row.op) ? row.op.boxes.length : 0
  return Math.max(0, AREAS_MAX - (areasCount(p) - own))
}

/** 改照片框、章框时还能画几个（删掉的不算）。 */
export function marksRoom(mode: 'photos' | 'seals', marks: readonly StageMark[]): number {
  const left = marks.filter((m) => !m.removed).length
  return Math.max(0, (mode === 'photos' ? PHOTOS_MAX : SEALS_MAX) - left)
}

/** 框满了的提示。 */
export function fullMessage(mode: FrameMode | null): string {
  if (mode === 'area') return `框选的框最多 ${AREAS_MAX} 个（四种合起来），已经满了`
  if (mode === 'photos') return `照片框最多 ${PHOTOS_MAX} 个，已经满了，先删掉不要的`
  if (mode === 'seals') return `章框最多 ${SEALS_MAX} 个，已经满了，先删掉不要的`
  return `擦除框最多 ${ERASE_MAX} 个，已经满了`
}

/**
 * 切到框选的那一行：整页的亮度、对比度（滑杆的行）两个值一起拿过来（另一行并进来）；框选的亮度对比度取它的两个值；别的取它的档
 * （没有档的按中）。rows 是现在的这一串。
 */
export function areaTargetOf(row: OpRow, rows: readonly OpRow[] = [row]): AreaTarget {
  const op = row.op
  if (op.type === 'adjust') {
    if (!row.slot) return { key: row.key, type: 'adjust', brightness: op.brightness, contrast: op.contrast }
    const others = rows.filter((r) => r.slot && r.key !== row.key).map((r) => r.key)
    return {
      key: row.key,
      type: 'adjust',
      brightness: sliderValue(rows, 'brightness'),
      contrast: sliderValue(rows, 'contrast'),
      ...(others.length ? { merge: others } : {}),
    }
  }
  return { key: row.key, type: op.type as AreaOpType, level: isLevelOp(op) ? op.level : 'medium' }
}

/** 框选"好了"后的这一串：这一行换成带框的，并进来的另一行（整页的亮度或对比度）去掉。 */
export function withAreaOp(rows: readonly OpRow[], t: AreaTarget, op: Op): OpRow[] {
  const drop = new Set(t.merge ?? [])
  // 滑杆的那一行不再是滑杆的（slot 去掉）。
  return rows.filter((r) => !drop.has(r.key)).map((r) => (r.key === t.key ? { key: r.key, op } : r))
}

/**
 * 框选的那一行改回整页：带档的去掉框；框选的亮度对比度去掉这一行、两个值写到整页的滑杆上（已经有整页的亮度、对比度时换掉它的值）。
 * 不是框选的行时为 null。
 */
export function toPageScope(rows: readonly OpRow[], key: number, newKey: () => number): OpRow[] | null {
  const op = rows.find((r) => r.key === key)?.op
  if (!op || !isAreaOp(op)) return null
  if (op.type !== 'adjust') return rows.map((r) => (r.key === key ? { key, op: { type: op.type, level: op.level } as Op } : r))
  let next = rows.filter((r) => r.key !== key)
  if (op.brightness) next = withSlider(next, 'brightness', op.brightness, newKey)
  if (op.contrast) next = withSlider(next, 'contrast', op.contrast, newKey)
  return next
}

/** 框选"好了"后这一行的操作（带上画的框）。cur 是这一行现在的操作（档以它为准）。 */
export function areaOpOf(t: AreaTarget, cur: Op, boxes: Box[]): Op {
  return t.type === 'adjust'
    ? { type: 'adjust', brightness: t.brightness ?? 0, contrast: t.contrast ?? 0, boxes }
    : { type: t.type, level: isLevelOp(cur) ? cur.level : (t.level ?? 'medium'), boxes }
}

/** 改照片框、章框"好了"后记的那一行（add：新画的，remove：删掉的）；没改时为 null。 */
export function marksEditOp(mode: 'photos' | 'seals', add: Box[], remove: Box[]): Op | null {
  if (!add.length && !remove.length) return null
  return { type: mode === 'photos' ? 'photo_boxes' : 'seal_boxes', ...(add.length ? { add } : {}), ...(remove.length ? { remove } : {}) }
}

/** 框选能不能点"好了"：裁剪要有框，擦除、框选至少一个框（框选的亮度对比度不能都是 0）；照片框、章框没改也能点（不记行）。 */
export function frameReady(mode: FrameMode | null, s: { crop: boolean; boxes: number; area: AreaTarget | null }): boolean {
  switch (mode) {
    case 'crop':
      return s.crop
    case 'erase':
      return s.boxes > 0
    case 'area': {
      const t = s.area
      return s.boxes > 0 && !!t && (t.type !== 'adjust' || !!t.brightness || !!t.contrast)
    }
    case 'photos':
    case 'seals':
      return true
    default:
      return false
  }
}
