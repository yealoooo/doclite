// 处理流程（requirements 5.14"处理流程"）界面上的规则：哪些操作能存进流程、存的先后、说明气泡、预置的"清理背景"。
//
// - 能存的：除了要在图上画、只对那一页有意义的（isManualOp：裁剪、擦除、照片框、章框、框选的、手拖的角度）都能存。
// - 先后：校正几步（GEO_TYPES）按点的先后，存在前面；清理和调颜色的几步按引擎的固定顺序（COLOR_ORDER，imaging/imageedit 的
//   Render：去噪点 → 背景白化 → 印章增强 → 文字增强 → 亮度对比度 → 灰度 → 锐化 → 二值化），排在哪都一样。
// - 同一种操作一个流程里只能有一步，合成的结果同引擎合成的（imaging/imageops 的 compose）：亮度、对比度几行合成一步 adjust（逐行加、
//   每次夹在 ±100）；左转、右转合成一步（转了 180° 存不了，写进不存的）；带档的取最重的一档；黑白取最后一行。

import { isApiError } from '@/api/http'
import type { FlowRunItem, FlowRunMissing, FolderFlowRuns, ImageFlow } from '@/api/image-flows'
import {
  ADJUST_MAX,
  DOC_PARTS,
  isAreaOp,
  isLevelOp,
  isManualOp,
  type Level,
  LEVEL_LABEL,
  nothingText,
  type Op,
  opLabel,
  type OpType,
  opTypeLabel,
  signedText,
} from '@/lib/image-edit'

/** 校正几步：按存的先后合成，改流程时可以拖。 */
const GEO_TYPES: readonly OpType[] = ['doc', 'rotate', 'orient', 'deskew', 'dewarp', 'crop_auto', 'holes', 'spine']
/** 清理和调颜色几步：引擎按这个固定顺序做。 */
export const COLOR_ORDER: readonly OpType[] = ['despeckle', 'whiten', 'seal', 'text_enhance', 'adjust', 'grayscale', 'sharpen', 'binarize']

export function isGeoOp(op: Op): boolean {
  return GEO_TYPES.includes(op.type)
}

/** 名字最多几个字。 */
export const FLOW_NAME_MAX = 30

/** 预置的"清理背景"（迁移 0010 写入的同一份）。服务器没有流程接口（旧服务器）时只显示它。 */
const PRESET_FLOW_STEPS: readonly Op[] = [
  { type: 'orient' },
  { type: 'deskew' },
  { type: 'crop_auto', mode: 'cut' },
  { type: 'holes' },
  { type: 'spine' },
  { type: 'despeckle', level: 'medium' },
  { type: 'whiten', level: 'medium' },
]
/** 拿不到服务器的流程时的那一个（id 不是服务器的）。 */
export const BUILTIN_FLOW: ImageFlow = {
  id: 'builtin',
  flow_name: '清理背景',
  steps: PRESET_FLOW_STEPS.map((s) => ({ ...s })),
  show_button: true,
  is_preset: true,
  created_at: '',
  updated_at: '',
}

/**
 * 一步后面写的参数：轻 / 中 / 重、裁掉 / 涂白、黑白的阈值、亮度对比度的值、一键处理的背景保留和关掉的几步（没有的为空）。
 */
export function stepValue(op: Op): string {
  if (op.type === 'doc') {
    const off = DOC_PARTS.filter((p) => op.skip?.includes(p.name)).map((p) => p.label)
    return [op.flatten === undefined ? '' : `背景保留 ${100 - op.flatten}%`, off.length ? `不做${off.join('、')}` : ''].filter(Boolean).join('，')
  }
  if ('level' in op) return LEVEL_LABEL[op.level as Level]
  if (op.type === 'crop_auto') return op.mode === 'fill' ? '涂白' : '裁掉'
  if (op.type === 'binarize') return op.threshold > 0 ? `阈值 ${op.threshold}` : '自动'
  if (op.type === 'adjust') {
    return [op.brightness ? `亮度 ${signedText(op.brightness)}` : '', op.contrast ? `对比度 ${signedText(op.contrast)}` : ''].filter(Boolean).join(' · ')
  }
  return ''
}

/** 一步的名字（亮度对比度合成的一步写"亮度对比度"）。 */
export function stepLabel(op: Op): string {
  if (op.type === 'adjust' && op.brightness && op.contrast) return '亮度对比度'
  return opLabel(op)
}

/**
 * 流程按钮的说明气泡：做哪几步（参数不是默认的写在括号里：去噪（重）、去黑边（涂白）），测不出的跳过。
 * 预置的"清理背景"没改过时和内置的一字不差。
 */
export function flowTip(steps: readonly Op[]): string {
  const names = steps.map((op) => {
    if (op.type === 'adjust') return stepValue(op)
    const plain = ('level' in op && op.level === 'medium') || (op.type === 'crop_auto' && op.mode === 'cut') || (op.type === 'binarize' && op.threshold === 0)
    const v = plain ? '' : stepValue(op)
    return v ? `${stepLabel(op)}（${v}）` : stepLabel(op)
  })
  return `一次做：${names.join('、')}\n测不出的跳过；每一步记一行，可以删、改`
}

/** 一串操作里能存进流程的几步（已经排好先后、合好同一种），和不存的几行的名字。 */
export interface FlowStepsResult {
  steps: Op[]
  /** 要在每页上画的那几行（按先后，同名的只写一次）。 */
  manual: string[]
  /** 别的存不了的（左转右转合起来转了 180°、不认识的操作）。 */
  other: string[]
}

const LEVEL_RANK: Record<Level, number> = { small: 1, medium: 2, large: 3 }

export function flowSteps(ops: readonly Op[]): FlowStepsResult {
  const manual: string[] = []
  const other: string[] = []
  const geo: Op[] = []
  const color = new Map<OpType, Op>()
  let rotate = 0
  let rotateAt = -1
  let brightness = 0
  let contrast = 0
  let adjust = false
  const clamp = (v: number) => Math.max(-ADJUST_MAX, Math.min(ADJUST_MAX, v))
  for (const op of ops) {
    if (isManualOp(op)) {
      const label = isAreaOp(op) ? `${opLabel(op)}（框选）` : opLabel(op)
      if (!manual.includes(label)) manual.push(label)
      continue
    }
    if (op.type === 'rotate') {
      if (rotateAt < 0) {
        rotateAt = geo.length
        geo.push(op)
      }
      rotate = (rotate + op.by) % 360
      continue
    }
    if (op.type === 'adjust') {
      adjust = true
      brightness = clamp(brightness + op.brightness)
      contrast = clamp(contrast + op.contrast)
      continue
    }
    if (isGeoOp(op)) {
      if (!geo.some((x) => x.type === op.type)) geo.push(op)
      continue
    }
    if (!COLOR_ORDER.includes(op.type)) {
      const label = opTypeLabel(op.type)
      if (!other.includes(label)) other.push(label)
      continue
    }
    const had = color.get(op.type)
    // 带档的取最重的一档（同引擎）；黑白取最后一行；灰度一样的。
    if (had && isLevelOp(had) && isLevelOp(op) && LEVEL_RANK[op.level] <= LEVEL_RANK[had.level]) continue
    color.set(op.type, op)
  }
  if (rotateAt >= 0) {
    if (rotate === 90 || rotate === 270) geo[rotateAt] = { type: 'rotate', by: rotate }
    else {
      geo.splice(rotateAt, 1)
      if (rotate === 180) other.push('旋转 180°（流程里只能存左转或右转）')
    }
  }
  if (adjust && (brightness || contrast)) color.set('adjust', { type: 'adjust', brightness, contrast })
  const colors = COLOR_ORDER.flatMap((t) => (color.has(t) ? [color.get(t)!] : []))
  return { steps: [...geo, ...colors], manual, other }
}

/** 存、改流程时服务器说名字不对（重名 409、400 的 flow_name）：给人看的话；别的错误为 null。 */
export function flowNameError(e: unknown): string | null {
  if (!isApiError(e, 'conflict') && !isApiError(e, 'invalid_input')) return null
  return (e.details as { field?: string } | null)?.field === 'flow_name' ? e.message : null
}

/**
 * 流程的一步换成"本次操作"里的几行：亮度对比度拆成亮度、对比度两行（同滑杆记的行，滑杆接着能拖）；别的一步一行。
 */
export function stepRows(op: Op): { op: Op; slot?: 'brightness' | 'contrast' }[] {
  if (op.type !== 'adjust' || 'boxes' in op) return [{ op: { ...op } }]
  const out: { op: Op; slot?: 'brightness' | 'contrast' }[] = []
  if (op.brightness) out.push({ op: { type: 'adjust', brightness: op.brightness, contrast: 0 }, slot: 'brightness' })
  if (op.contrast) out.push({ op: { type: 'adjust', brightness: 0, contrast: op.contrast }, slot: 'contrast' })
  return out
}

// ---------- 文件夹自动处理（requirements 5.14"文件夹自动处理"） ----------

/** 自动处理没做的一步为什么（同编辑器的说法）：测不出的同 nothingText（"测不出这一页的方向""测不出倾斜"），做不了的写原因。 */
function missingWhy(m: FlowRunMissing): string {
  if (m.status === 'unavailable') return m.reason ? `这一页测不了：${m.reason}` : '测不了'
  return nothingText(m.type as OpType, null)
}

/** 缩略图上的点的气泡：哪几步没做和原因；失败的写原因。 */
export function flowRunTip(it: FlowRunItem): string {
  if (it.status === 'failed') return `自动处理失败：${it.reason || '没有处理'}`
  return ['自动处理没做的步骤：', ...it.missing.map((m) => `${opTypeLabel(m.type)}：${missingWhy(m)}`)].join('\n')
}

/** 左下角的统计："处理了 n 页 · m 页有没做的步骤 · k 页跳过 · f 页失败 · q 页排队中"（0 的不写）。各段分开给，"有没做的步骤"可以点。 */
export function flowRunParts(c: FolderFlowRuns['counts']): { key: 'done' | 'missing' | 'skipped' | 'failed' | 'queued'; text: string }[] {
  const out: { key: 'done' | 'missing' | 'skipped' | 'failed' | 'queued'; text: string }[] = []
  const done = c.done + c.unchanged
  if (done) out.push({ key: 'done', text: `处理了 ${done} 页` })
  if (c.missing) out.push({ key: 'missing', text: `${c.missing} 页有没做的步骤` })
  if (c.skipped) out.push({ key: 'skipped', text: `${c.skipped} 页跳过` })
  if (c.failed) out.push({ key: 'failed', text: `${c.failed} 页失败` })
  if (c.queued) out.push({ key: 'queued', text: `${c.queued} 页排队中` })
  return out
}
