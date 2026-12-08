// 处理记录和版本对比（requirements 5.12"处理记录和版本对比"，M22-2；约定见 client/BRIDGE.md 的"版本对比（能力 imageops5）"）。
// 只在客户端里、有能力 imageops5 时可用；没有时对比照旧只有并排和同位切换（CompareViewer 的老样子）。
//
// - `imageops_history {fileId}`：每一版做了哪几步（不带位置）。编辑器的历史版本、审核台小条的"比上一版"用。
// - `imageops_compare {fileId, left, right}`：两版怎么对齐（transform：左边那版的像素 → 右边那版的像素，只有转角和平移），
//   中间每一版的几步和位置（marks：那一版全尺寸图上的像素）。
// - `imageops_diff {fileId, left, right}`：两版对齐、都转成黑白后比出的差异（右边那版的像素）；壳在本机算，算过的记住。
// 这里还有：几步的中文写法（"自动纠斜 −3.0°""去装订孔 2 个""去掉擦除 1 处"；M22-3 起"文字增强 框选 2 处""照片框 加 1 个 · 去掉 1 个"）、
// 画在图上的形状（Shape）、对齐的换算（Align）。

import { CLIENT_TOO_OLD, shellHas } from '@/lib/client'
import { snapshotLabel } from '@/lib/files'
import { LEVEL_LABEL, type Level, opTypeLabel, signedText } from '@/lib/imageedit'
import { isShellError } from '@/lib/shell'
import { invoke } from '@/lib/wails'

// ---------- 结果的类型（同 client/BRIDGE.md） ----------

export type StepStatus = 'applied' | 'nothing' | 'not_applicable' | 'unavailable'

export interface StepDetail {
  rotate?: number
  angle?: number
  level?: Level
  mode?: 'cut' | 'fill'
  threshold?: number
  brightness?: number
  contrast?: number
  added?: number
  removed?: number
}

export interface StepInfo {
  type: string
  status: StepStatus | null
  change: 'added' | 'changed' | 'removed' | 'none'
  page: boolean
  detail: StepDetail
  extra: boolean
  /** 记下的这一步测不出（自动摆正、自动纠斜 nothing，M22-5）；以前存的没有这个键。 */
  undetected?: boolean
}

export interface VersionSteps {
  snapshot_id: string
  version_no: number
  snapshot_type: 'original' | 'rescan' | 'copy' | 'edit' | 'restore'
  base_snapshot_id: string
  parent_version_no: number | null
  restored_from: number | null
  inferred: boolean
  steps: StepInfo[]
}

export interface VersionHistory {
  versions: VersionSteps[]
}

export interface Mark {
  shape: 'box' | 'polygon' | 'keep' | 'grid'
  removed: boolean
  points: [number, number][]
  cols?: number
  rows?: number
}

export interface StepMarks {
  left: Mark[]
  right: Mark[]
}

export type MarkedStep = StepInfo & { marks: StepMarks }

export interface CompareVersion extends Omit<VersionSteps, 'steps'> {
  steps: MarkedStep[]
}

export interface CompareSideInfo {
  snapshot_id: string
  version_no: number
  width: number
  height: number
}

export interface Affine {
  a: number
  b: number
  c: number
  d: number
  e: number
  f: number
}

export interface CompareInfo {
  left: CompareSideInfo
  right: CompareSideInfo
  aligned: boolean
  transform: Affine | null
  rotation: number | null
  approximate: boolean
  versions: CompareVersion[]
}

export interface StepRef {
  version_no: number
  type: string
}

export interface DiffRegion {
  x: number
  y: number
  w: number
  h: number
  kind: 'more' | 'less'
  cause: StepRef | null
  cause_page: boolean
  faint: boolean
}

export interface CompareDiff {
  regions: DiffRegion[]
  more: number
  less: number
  truncated: boolean
  quiet: StepRef[]
  elapsed_ms: number
  cached: boolean
}

// ---------- 能不能用、桥 ----------

/** 客户端有版本对比的三个命令（能力 imageops5，M22-2）。浏览器里、旧客户端为 false。 */
export function imageOps5Available(): boolean {
  return shellHas('imageops5')
}

export function fetchHistory(fileId: string) {
  return invoke<VersionHistory>('imageops_history', { fileId })
}

export function fetchCompare(fileId: string, left: string, right: string) {
  return invoke<CompareInfo>('imageops_compare', { fileId, left, right })
}

export function fetchDiff(fileId: string, left: string, right: string) {
  return invoke<CompareDiff>('imageops_diff', { fileId, left, right })
}

/** 壳的错误码（cause.code）。 */
function codeOf(e: unknown): string | null {
  return isShellError(e) && typeof e.code === 'string' ? e.code : null
}

/** 三个命令失败时给人看的话。 */
export function compareErrorText(e: unknown): string {
  const code = codeOf(e)
  if (code === 'not_aligned') return '两次扫描对不齐，不能算差异'
  if (code === 'not_found') return '这个版本已经不在了，请重新打开'
  if (code === 'too_large') return '图太大，这台电脑上算不了'
  if (code === 'source_unavailable') return `取不到图：${isShellError(e) ? e.message : String(e)}`
  if (isShellError(e) && e.kind === 'unsupported') return CLIENT_TOO_OLD
  if (isShellError(e)) return e.message
  return e instanceof Error ? e.message : String(e)
}

/** 同一个文件同一个当前版本的处理记录，这次会话里记住（审核台翻页时不重复问）。 */
const historyCache = new Map<string, Promise<VersionHistory>>()
const HISTORY_CACHE_MAX = 200

/** 取处理记录（按 fileId + 当前版本记住；失败的不记）。 */
export function cachedHistory(fileId: string, currentSnapshotId: string): Promise<VersionHistory> {
  const key = `${fileId}|${currentSnapshotId}`
  let p = historyCache.get(key)
  if (!p) {
    if (historyCache.size >= HISTORY_CACHE_MAX) historyCache.delete(historyCache.keys().next().value!)
    p = fetchHistory(fileId)
    p.catch(() => historyCache.delete(key))
    historyCache.set(key, p)
  }
  return p
}

// ---------- 几步的写法 ----------

/** 角度，总带一位小数：−3.0°、2.5°。 */
export function angleFixed(a: number): string {
  return `${a < 0 ? '−' : ''}${Math.abs(a).toFixed(1)}°`
}

function turnText(r: number | undefined): string {
  switch (((r ?? 0) % 360 + 360) % 360) {
    case 90:
      return '右转 90°'
    case 180:
      return '转 180°'
    case 270:
      return '左转 90°'
    default:
      return '不用转'
  }
}

const NOTHING_TEXT: Record<string, string> = {
  orient: '不用转',
  deskew: '已经是正的',
  crop_auto: '没找到黑边',
  holes: '没找到装订孔',
  dewarp: '本来就是平的',
  seal: '没找到章',
  spine: '没找到书脊阴影',
}

/** 测不出（undetected）时的写法（M22-5）；以前存的没有 undetected，照旧用 NOTHING_TEXT。 */
const UNDETECTED_TEXT: Record<string, string> = {
  orient: '测不出方向',
  deskew: '测不出倾斜',
}

/** 加了、去掉了几个框：数量的写法和"去掉…"。 */
function boxes(d: StepDetail, unit: string): { value: string; removedOnly: boolean } {
  const a = d.added ?? 0
  const r = d.removed ?? 0
  if (a && r) return { value: `加 ${a} ${unit} · 去掉 ${r} ${unit}`, removedOnly: false }
  if (r) return { value: `${r} ${unit}`, removedOnly: true }
  return { value: a ? `${a} ${unit}` : '', removedOnly: false }
}

/**
 * 局部处理的框（M22-3：文字增强、去噪、锐化、亮度对比度 areas 那一组加的、去掉的）："框选 2 处""框选 加 1 处 · 去掉 1 处"
 * "去掉框选 1 处"；没有为空。
 */
function areaText(d: StepDetail): string {
  const a = d.added ?? 0
  const r = d.removed ?? 0
  if (a && r) return `框选 加 ${a} 处 · 去掉 ${r} 处`
  if (r) return `去掉框选 ${r} 处`
  return a ? `框选 ${a} 处` : ''
}

export interface StepText {
  /** 名字："自动纠斜""去掉擦除"。 */
  label: string
  /** 后面的值："−3.0°""2 个""中"；没有为空。 */
  value: string
  /** 这一步没起作用（没找到、用不上、测不了）：值是灰的。 */
  muted: boolean
  /** 去掉的（上一版有、这一版没有）：橙色。 */
  removed: boolean
}

/** 一步的中文写法（设计稿"处理记录"：自动纠斜 −3.0°、去装订孔 2 个、去掉擦除 1 处、自动摆正 · 不用转）。 */
export function stepText(s: StepInfo): StepText {
  const base = opTypeLabel(s.type)
  const d = s.detail ?? {}
  if (s.status === 'nothing') {
    const value = (s.undetected && UNDETECTED_TEXT[s.type]) || NOTHING_TEXT[s.type] || '没有可做的'
    return { label: base, value, muted: true, removed: false }
  }
  if (s.status === 'not_applicable') return { label: base, value: '用不上', muted: true, removed: false }
  if (s.status === 'unavailable') return { label: base, value: '没做（测不了）', muted: true, removed: false }
  const out: StepText = { label: base, value: '', muted: false, removed: false }
  const level = d.level ? LEVEL_LABEL[d.level] : ''
  switch (s.type) {
    case 'rotate':
    case 'orient':
      out.value = d.rotate === undefined ? '' : turnText(d.rotate)
      break
    case 'deskew':
    case 'deskew_by':
      out.value = d.angle === undefined ? '' : angleFixed(d.angle)
      break
    case 'crop':
    case 'crop_auto':
      out.value = d.mode === 'fill' ? '涂白' : d.mode === 'cut' ? '裁掉' : ''
      break
    case 'holes':
    case 'erase': {
      const b = boxes(d, s.type === 'holes' ? '个' : '处')
      out.value = b.value
      if (b.removedOnly) out.removed = true
      break
    }
    case 'seal': {
      const b = boxes(d, '个章')
      out.value = [level, b.value].filter(Boolean).join(' · ')
      if (b.removedOnly && !level) out.removed = true
      break
    }
    case 'whiten':
    case 'binarize': {
      const head = s.type === 'binarize' ? (d.threshold ? `阈值 ${d.threshold}` : d.threshold === 0 ? '自动' : '') : level
      const b = boxes(d, '个')
      out.value = [head, b.value ? `照片框 ${b.value}` : ''].filter(Boolean).join(' · ')
      break
    }
    case 'photo_boxes':
    case 'seal_boxes': {
      // 手画、删的照片框、章框（M22-3）。
      const b = boxes(d, '个')
      out.value = b.value
      if (b.removedOnly) out.removed = true
      break
    }
    case 'adjust': {
      // 只改了框选的（page 是 false，M22-3）不写整页的值。
      const values = [d.brightness ? `亮度 ${signedText(d.brightness)}` : '', d.contrast ? `对比度 ${signedText(d.contrast)}` : '']
      out.value = (s.page ? [...values, areaText(d)] : [areaText(d) || values.join(' · ')]).filter(Boolean).join(' · ')
      break
    }
    case 'despeckle':
    case 'text_enhance':
    case 'sharpen':
      out.value = s.page ? [level, areaText(d)].filter(Boolean).join(' · ') : areaText(d) || level
      break
    default:
      out.value = level
  }
  if (s.change === 'removed') out.removed = true
  if (out.removed) out.label = `去掉${base}`
  return out
}

/** 没有几步的版本写什么。 */
export function noStepsText(v: Pick<VersionSteps, 'snapshot_type'>): string {
  switch (v.snapshot_type) {
    case 'original':
      return '上传的扫描件'
    case 'rescan':
      return '换了新扫描件，没做处理'
    case 'copy':
      return '复制来的'
    case 'restore':
      // 几步是被恢复那一版的：恢复成没有处理过的版本（原图、重扫件、复制来的）时是空的。
      return '那一版没有处理'
    default:
      return '没有记下的改动'
  }
}

/** "比上一版：<几步>"（审核台的小条）：起了作用的几步，写短一点。 */
export function stepsSummary(v: VersionSteps): string {
  if (v.snapshot_type === 'restore' && v.restored_from != null) return snapshotLabel(v)
  const done = v.steps.filter((s) => (s.status === 'applied' || s.status === null) && (s.change !== 'none' || s.status === 'applied'))
  if (!done.length) return '没有改动'
  return done
    .map((s) => {
      const t = stepText(s)
      return /个|处/.test(t.value) && !t.value.includes('·') ? `${t.label} ${t.value}` : t.label
    })
    .join('、')
}

/** 某一步在列表里的键（版本号:第几步）。 */
export function stepKey(versionNo: number, index: number): string {
  return `${versionNo}:${index}`
}

/** 差异的"可能是"：哪一版的哪一步（在中间几版的记录里找到时用它的写法，例如"去掉擦除"）。 */
export function causeText(r: DiffRegion, versions: readonly CompareVersion[] | null | undefined): string {
  if (!r.cause) return '没有记录的改动'
  return `${refLabel(r.cause, versions)}（v${r.cause.version_no}${r.cause_page ? ' · 整页' : ''}）`
}

export function refLabel(ref: StepRef, versions: readonly CompareVersion[] | null | undefined): string {
  const v = versions?.find((x) => x.version_no === ref.version_no)
  const steps = v?.steps.filter((s) => s.type === ref.type) ?? []
  const s = steps[steps.length - 1]
  return s ? stepText(s).label : opTypeLabel(ref.type)
}

/** 记下的第几步（CompareVersion 里）对应差异的 cause：同一版里同一种的最后一步。 */
export function causeKey(r: DiffRegion, versions: readonly CompareVersion[] | null | undefined): string | null {
  const c = r.cause
  if (!c || !versions) return null
  const v = versions.find((x) => x.version_no === c.version_no)
  if (!v) return null
  for (let i = v.steps.length - 1; i >= 0; i--) if (v.steps[i]!.type === c.type) return stepKey(v.version_no, i)
  return null
}

// ---------- 画在图上的形状 ----------

export type ShapeTone = 'blue' | 'orange' | 'red'
export type ShapeEmphasis = 'normal' | 'strong' | 'dim'

/** 画在图上的一个形状，坐标是那一版全尺寸图上的像素（MarksLayer 换到屏幕上）。 */
export interface Shape {
  kind: 'box' | 'polygon' | 'keep' | 'grid' | 'diff'
  points: [number, number][]
  cols?: number
  rows?: number
  tone: ShapeTone
  emphasis: ShapeEmphasis
  dashed?: boolean
  /** 差异的编号。 */
  label?: string
}

/** 把记下的几步的位置换成形状（side 那一版上的；highlight 是指着的那一步，别的变淡）。 */
export function stepShapes(
  versions: readonly CompareVersion[],
  side: 'left' | 'right',
  highlight: string | null,
  dashed = false,
): Shape[] {
  const out: Shape[] = []
  for (const v of versions) {
    v.steps.forEach((s, i) => {
      const key = stepKey(v.version_no, i)
      const emphasis: ShapeEmphasis = !highlight ? 'normal' : highlight === key ? 'strong' : 'dim'
      for (const m of s.marks?.[side] ?? []) out.push(markShape(m, emphasis, dashed))
    })
  }
  return out
}

export function markShape(m: Mark, emphasis: ShapeEmphasis, dashed = false): Shape {
  return { kind: m.shape, points: m.points, cols: m.cols, rows: m.rows, tone: m.removed ? 'orange' : 'blue', emphasis, dashed }
}

/** 差异的几处画成编号的框（current 是第几处，从 1 数；0 是没在看哪一处）。 */
export function diffShapes(regions: readonly DiffRegion[], current: number): Shape[] {
  return regions.map((r, i) => ({
    kind: 'diff',
    points: [
      [r.x, r.y],
      [r.x + r.w, r.y + r.h],
    ],
    tone: r.kind === 'more' ? 'blue' : 'red',
    emphasis: !current ? 'normal' : current === i + 1 ? 'strong' : 'dim',
    label: String(i + 1),
  }))
}

/** 一组形状的外框（全尺寸像素），点一步"放大过去"用；没有时为 null。 */
/**
 * 放大到一处时这个方向要看到多长（图的像素）：d 是这一处的长度，full 是整张图的宽。小的留宽一些（2.6 倍，最多多出 2 成图宽），
 * 大的（几个框合起来）只留 3 成的边，至少看到 12% 的图宽。调用方再保证不比"适合窗口"小。
 */
export function focusSpan(d: number, full: number): number {
  return Math.max(d * 1.3, Math.min(d * 2.6, d + full * 0.2), full * 0.12)
}

export function shapesBounds(marks: readonly Mark[]): { x: number; y: number; w: number; h: number } | null {
  const pts = marks.flatMap((m) => m.points)
  if (!pts.length) return null
  const xs = pts.map((p) => p[0])
  const ys = pts.map((p) => p[1])
  const x = Math.min(...xs)
  const y = Math.min(...ys)
  return { x, y, w: Math.max(1, Math.max(...xs) - x), h: Math.max(1, Math.max(...ys) - y) }
}

// ---------- 对齐的换算 ----------

/**
 * 左边那版的像素 → 右边那版的像素：x' = a·x + c·y + e，y' = b·x + d·y + f。只有转角、平移和（不是同一张原图时按 DPI 的）缩放。
 * rotation 是转角（度，顺时针为正），scale 是左边一个像素在右边是几个像素。
 */
export interface Align extends Affine {
  rotation: number
  scale: number
}

export function applyAlign(m: Affine, x: number, y: number): [number, number] {
  return [m.a * x + m.c * y + m.e, m.b * x + m.d * y + m.f]
}

export function invertAlign(m: Align): Align {
  const det = m.a * m.d - m.b * m.c || 1
  const a = m.d / det
  const b = -m.b / det
  const c = -m.c / det
  const d = m.a / det
  return { a, b, c, d, e: -(a * m.e + c * m.f), f: -(b * m.e + d * m.f), rotation: -m.rotation, scale: 1 / (m.scale || 1) }
}

/** 客户端给的换算（同一张原图修出来的两版）。 */
export function alignOf(t: Affine, rotation: number | null): Align {
  const r = rotation ?? (Math.atan2(t.b, t.a) * 180) / Math.PI
  return { ...t, rotation: r, scale: Math.hypot(t.a, t.b) || 1 }
}

export interface Nudge {
  /** 右边那版的像素。 */
  dx: number
  dy: number
  /** 度，顺时针为正（−10～10）。 */
  angle: number
}

export interface SideSize {
  width: number
  height: number
  dpi?: number | null
}

/**
 * 不是同一张原图（重扫件等）：没有换算，先把两张的中心对上（两边都有 DPI 时按 DPI 缩放），再按手动拖的、转的挪（只为了看）。
 * 转角绕右边那张的中心。
 */
export function manualAlign(left: SideSize, right: SideSize, n: Nudge): Align {
  const k = left.dpi && right.dpi ? right.dpi / left.dpi : 1
  const rad = (n.angle * Math.PI) / 180
  const cos = Math.cos(rad) * k
  const sin = Math.sin(rad) * k
  const lcx = left.width / 2
  const lcy = left.height / 2
  const rcx = right.width / 2
  const rcy = right.height / 2
  return {
    a: cos,
    b: sin,
    c: -sin,
    d: cos,
    e: rcx - (cos * lcx - sin * lcy) + n.dx,
    f: rcy - (sin * lcx + cos * lcy) + n.dy,
    rotation: n.angle,
    scale: k,
  }
}
