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
  SEAL_TIP,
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
  /** 说明气泡（能点时）。 */
  tip?: string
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
      { key: 'rotate-left', label: '左转', op: { type: 'rotate', by: 270 } },
      { key: 'rotate-right', label: '右转', op: { type: 'rotate', by: 90 } },
      { key: 'orient', label: '自动摆正', op: { type: 'orient' } },
      { key: 'deskew', label: '自动纠斜', op: { type: 'deskew' } },
      { key: 'crop_auto', label: '去黑边', op: { type: 'crop_auto', mode: 'cut' } },
      { key: 'crop', label: '裁剪…', frame: 'crop' },
      { key: 'dewarp', label: '展平书页', op: { type: 'dewarp' } },
      { key: 'spine', label: '去书脊阴影', op: { type: 'spine' }, noBw: true },
    ],
    slider: ['angle'],
  },
  {
    title: '清理',
    actions: [
      { key: 'holes', label: '去装订孔', op: { type: 'holes' } },
      { key: 'erase', label: '擦除…', frame: 'erase' },
      { key: 'photo_boxes', label: '照片框…', frame: 'photos', noBw: true, tip: '画、删照片框：框里不拉白，黑白时框里用网点' },
      { key: 'despeckle', label: '去噪', op: { type: 'despeckle', level: 'medium' } },
      { key: 'whiten', label: '去底色', op: { type: 'whiten', level: 'medium' }, noBw: true },
    ],
  },
  {
    title: '颜色',
    actions: [
      { key: 'grayscale', label: '灰度', op: { type: 'grayscale' } },
      { key: 'binarize', label: '黑白', op: { type: 'binarize', threshold: 0 } },
      { key: 'sharpen', label: '锐化', op: { type: 'sharpen', level: 'medium' }, noBw: true },
      { key: 'seal', label: '印章增强', op: { type: 'seal', level: 'medium' }, colorOnly: true, seals: true },
      { key: 'seal_boxes', label: '章框…', frame: 'seals', colorOnly: true, tip: '画、删章框：印章增强只加深框里的' },
      { key: 'text_enhance', label: '文字增强', op: { type: 'text_enhance', level: 'medium' }, noBw: true, model: true },
    ],
    slider: ['brightness', 'contrast'],
  },
]

const ALL_ACTIONS = ACTION_GROUPS.flatMap((g) => g.actions)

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

/** 按钮的说明气泡：做不了时写原因；印章增强能点时写它只加深印章。 */
export function actionTip(a: Action, reason: string | null): string | undefined {
  return reason ?? (a.seals ? SEAL_TIP : a.tip)
}

/** 因为原图的颜色做不了的按钮，操作栏底下写一句（照片框…、章框… 跟着去底色、印章增强，不另写）。 */
export function colorNote(bw: boolean, nonColor: boolean): string {
  if (!bw && !nonColor) return ''
  const names = ALL_ACTIONS.filter((a) => !a.frame && ((a.noBw && bw) || (a.colorOnly && nonColor)))
  return `${bw ? '黑白图' : '灰度图'}：${names.map((a) => a.label).join('、')}做不了`
}

// ---------- 处理流程 ----------

/** 流程的一步为什么做不了（null：能做）：同那个按钮的；客户端没有那个按钮的做不了。亮度对比度是滑杆，总能做。 */
export function stepOffReason(op: Op, offReason: (a: Action) => string | null): string | null {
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

/** 把校正的一行挪到第 to 个：新的先后（挪不了、没动时为 null）。 */
export function moveKey(keys: readonly number[], key: number, to: number): number[] | null {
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

/** 拖动时放下去的位置画一条线：在第几个校正行的上面（最后一个时画在它下面）；放下不动的位置不画。 */
export function dropLine(keys: readonly number[], key: number, dragKey: number | null, before: number): 'top' | 'bottom' | null {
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
