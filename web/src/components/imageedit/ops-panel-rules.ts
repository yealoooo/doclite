// 操作栏（OpsPanel）的规则（纯函数和常量，从 OpsPanel 抽出来的，组件只接线；requirements 5.12"编辑器"）：动作按钮和它们
// 做不了的原因、流程的几步、改流程时行的先后和拖动、行上写的字、保存后果那一句。

import type { CatalogPlacement, SnapshotItem } from '@/api/types'
import {
  ADJUST_MAX,
  angleText,
  type CropMode,
  DESKEW_MAX,
  DESKEW_STEP,
  type EditTarget,
  isManualOp,
  MODELS_UNAVAILABLE,
  type ModelsStatus,
  nothingText,
  type Op,
  opLabel,
  type OpStatus,
  OP_CAUTION,
  type OpType,
  SEALS_CHECKING,
  SEALS_LOCAL,
  SEALS_UNAVAILABLE,
  type SealsStatus,
  signedText,
  THRESHOLD_MAX,
  THRESHOLD_MIN,
} from '@/lib/image-edit'
import { COLOR_ORDER, isGeoOp, stepRows } from '@/lib/image-flow'

import type { FlowStep, OpRow, SliderKind } from './ops-rules'

// ---------- 动作按钮 ----------

export interface Action {
  key: string
  label: string
  /** 点了做什么：一个操作，或进框选。 */
  op?: Op
  frame?: 'crop' | 'erase' | 'photos' | 'seals'
  /** 说明气泡：做什么（一句）、可以调什么或别的说明、会改变原貌或有风险的提醒（没给时用 OP_CAUTION）。 */
  what: string
  more?: string
  caution?: string
  /** 1 位黑白的原图做不了。 */
  noBw?: boolean
  /** 只对彩色的原图（灰度、1 位黑白的做不了）。 */
  colorOnly?: boolean
  /** 要文字检测模型。 */
  model?: boolean
  /** 要服务器找章：本机图片、服务器说不能时做不了。 */
  seals?: boolean
}

export const ACTION_GROUPS: { title: string; actions: Action[]; slider?: SliderKind[] }[] = [
  {
    title: '校正',
    actions: [
      { key: 'rotate-left', label: '左转', op: { type: 'rotate', by: 270 }, what: '逆时针转 90°。' },
      { key: 'rotate-right', label: '右转', op: { type: 'rotate', by: 90 }, what: '顺时针转 90°。' },
      {
        key: 'orient',
        label: '自动摆正',
        op: { type: 'orient' },
        what: '页放倒了、横着时，按文字方向整页转 90°、180° 转正。',
        more: '只管倒没倒；扫歪了一点用"自动纠斜"。',
      },
      {
        key: 'deskew',
        label: '自动纠斜',
        op: { type: 'deskew' },
        what: '纸扫歪了一点（几度以内）时，把字行拉成水平。',
        more: '只管歪了几度；页倒着、横着用"自动摆正"。不准就用下面的"角度"手动调。',
      },
      {
        key: 'crop_auto',
        label: '去黑边',
        op: { type: 'crop_auto', mode: 'cut' },
        what: '找到纸的边，去掉扫描仪留下的黑边。',
        more: '加上后可以选裁掉（图变小）或涂白（尺寸不变）。',
      },
      { key: 'crop', label: '裁剪…', frame: 'crop', what: '在图上拖框，只留框里的。', more: '加上后可以选裁掉或框外涂白。' },
      { key: 'dewarp', label: '展平书页', op: { type: 'dewarp' }, what: '书本扫描时弯成弧形的字行拉直。', caution: '测错了会把字拉变形，存之前看一眼' },
      { key: 'spine', label: '去书脊阴影', op: { type: 'spine' }, noBw: true, what: '书页靠装订那边的一道暗影提亮。' },
    ],
    slider: ['angle'],
  },
  {
    title: '清理',
    actions: [
      { key: 'holes', label: '去装订孔', op: { type: 'holes' }, what: '找出装订孔，涂成纸的颜色。' },
      { key: 'erase', label: '擦除…', frame: 'erase', what: '在图上框出污渍、黑线，涂成纸的颜色。' },
      {
        key: 'photo_boxes',
        label: '照片框…',
        frame: 'photos',
        noBw: true,
        what: '画、删照片框：去底色时框里不变白，黑白时框里用网点。',
        more: '照片会自动找，找错了才需要改。',
      },
      {
        key: 'despeckle',
        label: '去噪',
        op: { type: 'despeckle', level: 'medium' },
        what: '去掉零星的小黑点、灰尘。',
        more: '加上后可以改轻 / 中 / 重，或者只框一块。',
      },
      {
        key: 'whiten',
        label: '去底色',
        op: { type: 'whiten', level: 'medium' },
        noBw: true,
        what: '发黄、发灰的纸底变白，字不动。',
        more: '加上后可以改轻 / 中 / 重。照片框里不变白。',
      },
    ],
  },
  {
    title: '颜色',
    actions: [
      { key: 'grayscale', label: '灰度', op: { type: 'grayscale' }, what: '去掉颜色，转成灰度。' },
      {
        key: 'binarize',
        label: '黑白',
        op: { type: 'binarize', threshold: 0 },
        what: '转成纯黑白，文件最小。',
        more: '加上后阈值可以选自动或手动填数。照片框里用网点。',
      },
      {
        key: 'sharpen',
        label: '锐化',
        op: { type: 'sharpen', level: 'medium' },
        noBw: true,
        what: '字的边缘更清楚。',
        more: '加上后可以改轻 / 中 / 重，或者只框一块。',
      },
      {
        key: 'seal',
        label: '印章增强',
        op: { type: 'seal', level: 'medium' },
        colorOnly: true,
        seals: true,
        what: '只加深找到的红章，别的不动。',
        more: '加上后可以改轻 / 中 / 重。章找错了用"章框…"改。',
      },
      {
        key: 'seal_boxes',
        label: '章框…',
        frame: 'seals',
        colorOnly: true,
        what: '画、删章框：印章增强只加深框里的。',
        more: '章会自动找，找错了才需要改。',
      },
      {
        key: 'text_enhance',
        label: '文字增强',
        op: { type: 'text_enhance', level: 'medium' },
        noBw: true,
        model: true,
        what: '找到字，把淡的字迹加深。',
        more: '加上后可以改轻 / 中 / 重，或者只框一块。',
      },
    ],
    slider: ['brightness', 'contrast'],
  },
]

/**
 * 一键处理（M29-2，操作 doc）：内置的一整套处理，操作栏最上面的一张卡片（不在细调的几组里）。点一下加上、再点去掉。
 */
export const DOC_ACTION: Action = {
  key: 'doc',
  label: '一键处理',
  op: { type: 'doc' },
  what: '找到纸边裁好，纸边外剩下的黑边补成纸的颜色；摆正、纠斜，去装订孔、书脊阴影，页边的脏淡掉；阴影、复印的底灰往这页纸的颜色拉平（不刷白）。',
  more: '拉平多少看下面的"背景保留"（100% 是原样）；裁得不对时点"调整裁边"拖一下。',
}

/** 一键处理不写 flatten 时引擎用的背景平滑强度（imaging imageops.DocFlatten）；界面上"背景保留" = 100 − 它。 */
export const DOC_FLATTEN = 30

/** 一键处理这一步的"背景保留"（0～100，100 是原样）。 */
export function docKeep(op: Op | undefined): number {
  return 100 - (op?.type === 'doc' && op.flatten !== undefined ? op.flatten : DOC_FLATTEN)
}

const ALL_ACTIONS = [DOC_ACTION, ...ACTION_GROUPS.flatMap((g) => g.actions)]

// ---------- 细调（M29-2）：默认只列名字，点一项在操作栏下面调 ----------

/** 细调里的一项：一个动作按钮（左转、右转、裁剪不在这里：左转右转在上面一排，裁剪是"调整裁边"），或一个滑杆。 */
export type FineItem = { kind: 'action'; a: Action } | { kind: 'slider'; k: SliderKind }

const NOT_FINE = new Set(['rotate-left', 'rotate-right', 'crop'])

export const FINE_GROUPS: { title: string; items: FineItem[] }[] = ACTION_GROUPS.map((g) => ({
  title: g.title,
  items: [
    ...g.actions.filter((a) => !NOT_FINE.has(a.key)).map((a): FineItem => ({ kind: 'action', a })),
    ...(g.slider ?? []).map((k): FineItem => ({ kind: 'slider', k })),
  ],
}))

export function fineKey(it: FineItem): string {
  return it.kind === 'action' ? it.a.key : `slider-${it.k}`
}

export function fineLabel(it: FineItem): string {
  return it.kind === 'action' ? it.a.label.replace('…', '') : SLIDERS[it.k].label
}

/** 这一行是不是这一项的（下面调的时候列出来）：亮度、对比度的滑杆各管自己那一行，框选的亮度对比度两项都算。 */
export function fineRow(it: FineItem, r: OpRow): boolean {
  if (it.kind === 'slider') {
    if (it.k === 'angle') return r.op.type === 'deskew_by'
    return r.op.type === 'adjust' && (!r.slot || r.slot === it.k)
  }
  const type = it.a.op ? it.a.op.type : FRAME_TYPE[it.a.frame!]
  return r.op.type === type
}

/** 这一项开着（细调里蓝的）：有它的行。 */
export function fineOn(it: FineItem, rows: readonly OpRow[]): boolean {
  return rows.some((r) => fineRow(it, r))
}

export const BW_REASON = '黑白图做不了'
export const GRAY_REASON = '灰度图做不了'
/** 流程里有这个版本的界面没有按钮的操作（别人用更新的客户端存的流程）。 */
export const CLIENT_OLD_REASON = '这个版本的客户端做不了'

/** 按钮做不了要看的：原图的颜色、模型和找章能不能用（还没回来时为 null）、是不是本机图片。 */
export interface ActionContext {
  /** 原图是 1 位黑白。 */
  bw: boolean
  /** 原图不是彩色。 */
  nonColor: boolean
  colorMode: 'bw' | 'gray' | 'color' | null
  models: ModelsStatus | null
  seals: SealsStatus | null
  local: boolean
}

/** 这个按钮为什么做不了（null：能做）。 */
export function actionOffReason(a: Action, c: ActionContext): string | null {
  if (a.noBw && c.bw) return BW_REASON
  if (a.colorOnly && c.nonColor) return c.colorMode === 'bw' ? BW_REASON : GRAY_REASON
  if (a.model) {
    if (!c.models) return '正在检查文字检测模型…'
    if (!c.models.available) return c.models.reason || MODELS_UNAVAILABLE
  }
  if (a.seals) {
    if (c.local) return SEALS_LOCAL
    if (!c.seals) return SEALS_CHECKING
    if (!c.seals.available) return c.seals.reason || SEALS_UNAVAILABLE
  }
  return null
}

// ---------- 说明气泡（鼠标停在按钮、滑杆上时弹出） ----------

/** 气泡里的几行：名字和标签、做什么、说明、橙色的提醒、红色的做不了的原因。 */
export interface Bubble {
  title: string
  /** 名字旁边的小标签：要在图上画、一键加几步。 */
  tag?: string
  what: string
  more?: string
  caution?: string
  /** 做不了的原因。 */
  off?: string
}

const FRAME_TYPE: Record<NonNullable<Action['frame']>, OpType> = { crop: 'crop', erase: 'erase', photos: 'photo_boxes', seals: 'seal_boxes' }

/** 按钮加上了（记下的行里有这一种）：按钮变蓝。左转、右转能点几次，不算。 */
export function actionOn(a: Action, rows: readonly OpRow[]): boolean {
  const type = a.op ? a.op.type : FRAME_TYPE[a.frame!]
  return type !== 'rotate' && rows.some((r) => r.op.type === type)
}

export const ON_NOTE = '已经加上了；在下面改参数、去掉。'

/** 动作按钮的气泡：reason 是做不了的原因，on 是已经加上了。 */
export function actionBubble(a: Action, reason: string | null, on: boolean): Bubble {
  const caution = a.caution ?? (a.op ? OP_CAUTION[a.op.type] : a.frame === 'erase' ? OP_CAUTION.erase : undefined)
  const more = on && !reason ? [a.more, ON_NOTE].filter(Boolean).join('\n') : a.more
  return {
    title: a.label.replace('…', ''),
    tag: a.frame ? '在图上画' : undefined,
    what: a.what,
    more,
    caution,
    off: reason ?? undefined,
  }
}

const SLIDER_HELP: Record<SliderKind, { what: string; more?: string }> = {
  angle: { what: '手动转一个小角度，两头的 − / + 每次转 0.1°。', more: '自动纠斜不准时用。' },
  brightness: { what: '整页调亮、调暗。', more: '调了以后可以改成只调一块。' },
  contrast: { what: '整页调反差：字更黑、纸更白，或者反过来。', more: '调了以后可以改成只调一块。' },
}

export function sliderBubble(k: SliderKind): Bubble {
  return { title: SLIDERS[k].label, ...SLIDER_HELP[k] }
}

/** 处理流程按钮的气泡：做哪几步（flowTip 的两行）。 */
export function flowBubble(name: string, tip: string, editing: boolean): Bubble {
  const [what = '', more] = tip.split('\n')
  return { title: name, tag: '一键加几步', what, more, off: editing ? '正在改流程' : undefined }
}

/** 因为原图的颜色做不了的按钮，操作栏底下写一句（照片框…、章框… 跟着去底色、印章增强，不另写）。 */
export function colorNote(bw: boolean, nonColor: boolean): string {
  if (!bw && !nonColor) return ''
  const names = ALL_ACTIONS.filter((a) => !a.frame && ((a.noBw && bw) || (a.colorOnly && nonColor)))
  return `${bw ? '黑白图' : '灰度图'}：${names.map((a) => a.label).join('、')}做不了`
}

// ---------- 处理流程 ----------

/** 流程的一步为什么做不了（null：能做）：同那个按钮的；客户端没有那个按钮的做不了。亮度对比度是滑杆，总能做。 */
function stepOffReason(op: Op, offReason: (a: Action) => string | null): string | null {
  if (op.type === 'adjust') return null
  const a = ALL_ACTIONS.find((x) => x.op?.type === op.type)
  if (!a) return CLIENT_OLD_REASON
  return offReason(a)
}

/** 点流程按钮：流程的几步 → 编辑器的几行（亮度对比度一步拆成两行，同一个 group）。 */
export function flowStepsOf(steps: readonly Op[], offReason: (a: Action) => string | null): FlowStep[] {
  return steps.flatMap((op, group) => {
    const why = stepOffReason(op, offReason)
    return stepRows(op).map((r) => ({ op: r.op, off: why, group, ...(r.slot ? { slot: r.slot } : {}) }))
  })
}

/** 流程里这个客户端做不了的几步（改流程时预览不了）。 */
export function clientOldSteps(steps: readonly Op[]): Op[] {
  return steps.filter((op) => op.type !== 'adjust' && stepOffReason(op, () => null) === CLIENT_OLD_REASON)
}

/** 流程按钮一行两个，单数时最后一个占整行（只有一个时和原来的清理背景一样整行宽）。 */
export function flowWide(k: number, n: number): boolean {
  return n % 2 === 1 && k === n - 1
}

// ---------- 改流程时的行：校正几步在前（能拖），清理和调颜色按固定顺序 ----------

/** 要显示的行和它在 rows 里的下标（预览的结果按下标对应）；改流程时校正的在前，别的按引擎的固定顺序。 */
export function listRowsOf(rows: readonly OpRow[], editing: boolean): { r: OpRow; i: number }[] {
  const all = rows.map((r, i) => ({ r, i }))
  if (!editing) return all
  const rank = (op: Op) => {
    const k = COLOR_ORDER.indexOf(op.type)
    return isManualOp(op) || k < 0 ? COLOR_ORDER.length : k
  }
  const geo = all.filter((x) => isGeoOp(x.r.op))
  const rest = all.filter((x) => !isGeoOp(x.r.op)).sort((a, b) => rank(a.r.op) - rank(b.r.op))
  return [...geo, ...rest]
}

/** 把一行挪到第 to 个：新的先后（挪不了、没动时为 null）。改流程时的校正几行、管理流程里的流程都用。 */
export function moveKey<K>(keys: readonly K[], key: K, to: number): K[] | null {
  const from = keys.indexOf(key)
  if (from < 0 || to < 0 || to >= keys.length || to === from) return null
  const next = [...keys]
  next.splice(from, 1)
  next.splice(to, 0, key)
  return next
}

/** 拖到第 before 个的上面放下：挪到第几个（拿走它自己以后）。 */
export function dropIndex(from: number, before: number): number {
  return before > from ? before - 1 : before
}

/** 拖动时放下去的位置画一条线：在第几行的上面（最后一个时画在它下面）；放下不动的位置不画。 */
export function dropLine<K>(keys: readonly K[], key: K, dragKey: K | null, before: number): 'top' | 'bottom' | null {
  if (dragKey === null) return null
  const k = keys.indexOf(key)
  const from = keys.indexOf(dragKey)
  if (before === from || before === from + 1) return null
  if (k === before) return 'top'
  if (before === keys.length && k === keys.length - 1) return 'bottom'
  return null
}

// ---------- 滑杆、行上的字 ----------

export const SLIDERS: Record<SliderKind, { label: string; max: number; step: number }> = {
  angle: { label: '角度', max: DESKEW_MAX, step: DESKEW_STEP },
  brightness: { label: '亮度', max: ADJUST_MAX, step: 1 },
  contrast: { label: '对比度', max: ADJUST_MAX, step: 1 },
}

export function sliderText(kind: SliderKind, v: number): string {
  return kind === 'angle' ? angleText(v) : signedText(v)
}

export const MODES: { key: CropMode; label: string }[] = [
  { key: 'cut', label: '裁掉' },
  { key: 'fill', label: '涂白' },
]

export const ADJUST_KINDS = ['brightness', 'contrast'] as const

export function rowLabel(r: OpRow): string {
  if (r.op.type === 'adjust') return 'boxes' in r.op ? '亮度对比度 · 框选' : r.slot === 'contrast' ? '对比度' : '亮度'
  return opLabel(r.op)
}

/** 行名后面的值（角度、亮度、擦了几处、加删了几个框）。 */
export function rowValue(r: OpRow): string {
  const op = r.op
  if (op.type === 'deskew_by') return angleText(op.angle)
  if (op.type === 'adjust') return 'boxes' in op ? '' : signedText(r.slot === 'contrast' ? op.contrast : op.brightness)
  if (op.type === 'erase') return `${op.boxes.length} 处`
  if (op.type === 'photo_boxes' || op.type === 'seal_boxes') {
    return [op.add?.length ? `加 ${op.add.length} 个` : '', op.remove?.length ? `删 ${op.remove.length} 个` : ''].filter(Boolean).join('、')
  }
  return ''
}

/**
 * 行下面的一句：这一行在眼前这张图上没起作用（/image 换了一页时；印章增强没找到章、去书脊阴影没找到另说，测不了写原因）；
 * 改流程时手画的行"不存进流程"。
 */
export function rowNote(op: Op, status: OpStatus | null, reason: string | null, editing: boolean): string {
  let note = ''
  if (status === 'nothing') note = op.type === 'seal' || op.type === 'spine' ? nothingText(op.type, null) : '这一页没有'
  else if (status === 'not_applicable') note = '这一页用不上'
  else if (status === 'unavailable') note = `这一页测不了：${reason || SEALS_UNAVAILABLE}`
  if (!editing || !isManualOp(op)) return note
  return note ? `${note} · 不存进流程` : '不存进流程'
}

/** 去底色、黑白那一行的照片框（n：最近的预览里几个，没给时为 null）。 */
export function photoText(type: Op['type'], n: number | null): string {
  if (n === null) return '照片框'
  if (!n) return '没有照片框'
  return `照片框 ${n} 个 · ${type === 'binarize' ? '框里用网点' : '框里不拉白'}`
}

export function sealText(n: number | null): string {
  return n === null ? '章框' : n ? `章框 ${n} 个` : '没有章框'
}

/** 黑白的手动阈值：夹到范围里的整数（NaN 原样，调用方不用）。 */
export function clampThreshold(v: number): number {
  return Math.max(THRESHOLD_MIN, Math.min(THRESHOLD_MAX, Math.round(v)))
}

// ---------- 保存的后果、历史版本 ----------

/** 最近一次驳回它的审核人。 */
export function lastRejecter(snapshots: readonly SnapshotItem[] | null): string | null {
  let best: SnapshotItem | null = null
  for (const s of snapshots ?? []) {
    if (s.review?.result === 'rejected' && (!best || s.review.reviewed_at > best.review!.reviewed_at)) best = s
  }
  return best?.review?.reviewer_name ?? null
}

function roundText(f: EditTarget): string {
  return f.review_round ? `（第 ${f.review_round + 1} 轮）` : ''
}

/** 保存会改变什么（状态，不是操作说明）：已驳回的回去再审，锁定的件会标记。 */
export function saveAfterText(f: EditTarget | null | undefined, rejecter: string | null, placement: CatalogPlacement | null): string[] {
  if (!f) return []
  const out: string[] = []
  if (f.review_status === 'rejected') {
    out.push(rejecter ? `保存后回到 ${rejecter} 那里重新审核${roundText(f)}` : `保存后回去重新审核${roundText(f)}`)
  }
  if (placement?.item_status === 'locked') out.push('件上会标"锁定后有新版本"')
  return out
}

/** 恢复旧版本前确认框里的一句（已驳回的回去再审）。 */
export function restoreNote(f: EditTarget): string {
  return f.review_status === 'rejected' ? `这一页已驳回，恢复后回去重新审核${roundText(f)}。` : ''
}

/** 某一版的上一版（按版本号）。 */
export function previousOf(list: readonly SnapshotItem[], snapshotId: string): SnapshotItem | null {
  const i = list.findIndex((x) => x.snapshot_id === snapshotId)
  return i > 0 ? list[i - 1]! : null
}
