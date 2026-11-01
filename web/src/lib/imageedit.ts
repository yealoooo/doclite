// 修图（M12-3，requirements 5.12；约定见 client/BRIDGE.md 的"修图（能力 imageedit）"）：壳解码原图、按参数处理、编码，
// 作为这一页的新版本上传；界面只给参数、看预览。只在客户端里、有能力 imageedit 时可用。
//
// - 预览 `imageedit_preview {fileId, snapshotId, settings, beforeCrop?}`：壳在缩小图（长边约 2400）上按同一套算法算，
//   给同源的预览图地址和尺寸；连续请求时旧的返回 code `superseded`（忽略）。
// - 保存 `imageedit_save {fileId, snapshotId, expectedVersionNo, settings}`：壳从原图生成、编码、做封面、上传 edit，
//   同步返回 server 的结果或原样的错误；进度是事件 `imageedit:progress`。
// - 自动检测 `imageedit_detect {fileId, snapshotId, settings, detect}`（M12-4，修图窗口的"自动""自动去黑边"）：壳在缩小图上测
//   纠斜角度（按 settings.rotate 转过、没纠斜的图）、黑边的框（按 rotate、deskew 转过的图），结果换算到全尺寸；测不出为 null。
// - snapshotId 一律是"原图"：当前版本的 base_snapshot_id，为空时就是当前版本自己（每次都从原图按全部参数生成）。
// - 参数（edit_ops 的 settings）按固定顺序生效：旋转 → 纠斜 → 裁剪 / 涂白 → 去噪点 → 背景白化 → 二值化（后三项 M12-5）。
//   裁剪框的坐标是全尺寸原图旋转、纠斜之后的像素（预览给的 full_width × full_height）。
// - 三个清理项 M12-4 及以前的客户端没有：预览、保存、批量带上它们时报 code `not_supported_yet`。界面第一次碰到就记在
//   cleanupUnsupported（客户端运行中不会换版本），之后三项禁用、提示升级客户端。

import { ref } from 'vue'

import type { ReviewStatus } from '@/api/types'
import { CLIENT_TOO_OLD, isShell, SHELL_ONLY, shellHas } from '@/lib/client'
import { isShellError } from '@/lib/shell'
import { invoke, listen } from '@/lib/wails'

/** 修图窗口要修的一页（三个入口各自从列表里给）：审核状态、轮次用来写"保存后"的说明，拿不到就不写。 */
export interface EditTarget {
  file_id: string
  file_name: string
  review_status?: ReviewStatus | null
  review_round?: number | null
  /** 在文件夹里是第几页（标题里显示）。 */
  page_no?: number | null
}

export type EditRotate = 0 | 90 | 180 | 270
export type CropMode = 'cut' | 'fill'

export interface EditCrop {
  x: number
  y: number
  w: number
  h: number
  mode: CropMode
  auto?: boolean
}

/** 去噪点、背景白化的档。 */
export type CleanLevel = 'small' | 'medium' | 'large'
export const CLEAN_LEVELS: readonly CleanLevel[] = ['small', 'medium', 'large']

/** edit_ops 的 settings（不认识的键原样带上）。 */
export interface EditSettings {
  rotate?: EditRotate
  deskew?: { angle: number; auto?: boolean } | null
  crop?: EditCrop | null
  despeckle?: CleanLevel | null
  whiten?: CleanLevel | null
  /** threshold 0 = 自动，1–255 = 手动（亮度低于阈值的算黑）。 */
  binarize?: { threshold: number } | null
  [key: string]: unknown
}

/** `imageedit_preview` 的结果。 */
export interface EditPreview {
  url: string
  width: number
  height: number
  /** 全尺寸原图旋转、纠斜之后的尺寸 = 裁剪框的坐标系。 */
  full_width: number
  full_height: number
  /** 保存时生成的图的尺寸。 */
  output_width: number
  output_height: number
  format: 'jpeg' | 'png' | 'tiff'
  color_mode: 'bw' | 'gray' | 'color'
  dpi: number | null
  /** 开了二值化时这次预览实际用的阈值（自动时是算出来的）；没开为 null（M12-4 及以前的客户端没有这一项）。 */
  binarize_threshold?: number | null
  cached: boolean
  load_ms: number
  render_ms: number
  encode_ms: number
  elapsed_ms: number
}

/** `imageedit_save` 的结果。 */
export interface EditSaveOutcome {
  result: Record<string, unknown> | null
  error: { status: number; code: string; message: string; details: unknown } | null
  format: 'jpeg' | 'png' | 'tiff'
  mime_type: string
  color_mode: 'bw' | 'gray' | 'color'
  width: number
  height: number
  dpi: number | null
  size: number
  sha256: string
  cover: { status: 'included' | 'not_generated' | 'rejected'; reason: string | null; ms: number | null }
  attempts: number
  edit_ops: Record<string, unknown>
  timings: Record<string, number>
  elapsed_ms: number
}

export type EditPhase = 'downloading' | 'decoding' | 'rendering' | 'cover' | 'encoding' | 'uploading'

/** 事件 `imageedit:progress`。 */
export interface EditProgress {
  file_id: string
  phase: EditPhase
  sent: number
  size: number
}

export const EDIT_PHASE_LABEL: Record<EditPhase, string> = {
  downloading: '正在取原图',
  decoding: '正在解码原图',
  rendering: '正在按参数生成',
  cover: '正在生成封面',
  encoding: '正在编码',
  uploading: '正在上传',
}

/** 纠斜的范围和一档（requirements 5.12）。 */
export const DESKEW_MAX = 15
export const DESKEW_STEP = 0.1
/** 二值化手动阈值的范围（0 是自动）。 */
export const THRESHOLD_MIN = 1
export const THRESHOLD_MAX = 255

// ---------- 能不能用 ----------

/** 这里能修图：在客户端里、客户端有能力 imageedit。 */
export function imageEditAvailable(): boolean {
  return shellHas('imageedit')
}

/** 不能修图时给人看的话：浏览器里"请在客户端中使用"，客户端太旧"请升级客户端"。 */
export function imageEditUnavailableText(): string {
  return isShell() ? CLIENT_TOO_OLD : SHELL_ONLY
}

/** 这个客户端没有去噪点、背景白化、二值化（碰到过 not_supported_yet）。 */
export const cleanupUnsupported = ref(false)
export const CLEANUP_TOO_OLD = '这个版本的客户端还没有去噪点、背景白化、二值化，请升级客户端'
/** 二值化开着时的提示。 */
export const BINARIZE_WARN = '转成纯黑白，红章会变黑，慎用'

/** 命令报了 not_supported_yet（三个清理项）：记下来，返回 true。 */
export function noteCleanupUnsupported(e: unknown): boolean {
  if (shellErrorCode(e) !== 'not_supported_yet') return false
  cleanupUnsupported.value = true
  return true
}

// ---------- 桥 ----------

export interface PreviewArgs {
  fileId: string
  snapshotId: string
  settings: Record<string, unknown>
  beforeCrop?: boolean
}

export function previewEdit(args: PreviewArgs) {
  return invoke<EditPreview>('imageedit_preview', { ...args })
}

export interface SaveArgs {
  fileId: string
  snapshotId: string
  expectedVersionNo: number
  settings: Record<string, unknown>
}

/** 保存：壳生成、上传，期间的 `imageedit:progress` 转给 onProgress。命令本身失败时抛出 ShellError（带 code）。 */
export async function saveEdit(args: SaveArgs, onProgress: (p: EditProgress) => void = () => {}): Promise<EditSaveOutcome> {
  const unlisten = await listen<EditProgress>('imageedit:progress', (p) => {
    if (p.file_id === args.fileId) onProgress(p)
  }).catch(() => null)
  try {
    return await invoke<EditSaveOutcome>('imageedit_save', { ...args })
  } finally {
    unlisten?.()
  }
}

export interface DetectArgs {
  fileId: string
  snapshotId: string
  /** 窗口里现在的参数，壳只用 rotate、deskew。 */
  settings: Record<string, unknown>
  detect: ('deskew' | 'crop')[]
}

/** `imageedit_detect` 的结果（M12-4）。 */
export interface EditDetect {
  /** detect 里没有 deskew 时为 null；angle 为 null 是测不出。 */
  deskew: { angle: number | null } | null
  /** 全尺寸、旋转纠斜之后的整数坐标（同 settings.crop，不带 mode）；没找到黑边为 null。 */
  crop: { x: number; y: number; w: number; h: number } | null
  full_width: number
  full_height: number
  elapsed_ms: number
}

/** 自动检测（修图窗口的"自动""自动去黑边"）。客户端旧（M12-2、M12-3）时 reject kind `unsupported`。 */
export function detectEdit(args: DetectArgs) {
  return invoke<EditDetect>('imageedit_detect', { ...args })
}

/** 角度绝对值小于这个当作"已经是正的"，不纠斜（requirements 5.12）。 */
export const DESKEW_MIN = 0.3

/** 壳的错误码（cause.code）。 */
export function shellErrorCode(e: unknown): string | null {
  return isShellError(e) && typeof e.code === 'string' ? e.code : null
}

/** 预览、保存的命令失败时给人看的话（server 的拒绝另有 editApiErrorText）。 */
export function editShellErrorText(e: unknown): string {
  const code = shellErrorCode(e)
  if (code === 'too_large') return '这张图太大，不能在本机修'
  if (code === 'busy') return '正在保存另一页，等它保存完再试'
  if (code === 'not_found') return '客户端里没有这一版的记录（图片信息过期了），请关掉重新打开再修'
  if (code === 'not_supported_yet') return '这一页用了这个版本的客户端还没有的处理项（去噪点、背景白化、二值化），请升级客户端'
  if (code === 'download_failed') return `取不到原图：${isShellError(e) ? e.message : String(e)}`
  if (isShellError(e)) return e.message
  return e instanceof Error ? e.message : String(e)
}

// ---------- 参数 ----------

function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

/** 角度取到 0.1 度、夹在 ±15 度里。 */
export function roundAngle(a: number): number {
  const r = Math.round(a * 10) / 10
  return Math.max(-DESKEW_MAX, Math.min(DESKEW_MAX, r === 0 ? 0 : r))
}

/** settings 里界面自己处理的键（其余的原样带上）。 */
const KNOWN = new Set(['rotate', 'deskew', 'crop', 'despeckle', 'whiten', 'binarize'])

function level(v: unknown): CleanLevel | null {
  return CLEAN_LEVELS.includes(v as CleanLevel) ? (v as CleanLevel) : null
}

/** 二值化的阈值：0（自动）或 1–255。 */
export function clampThreshold(v: number): number {
  return Math.max(THRESHOLD_MIN, Math.min(THRESHOLD_MAX, Math.round(v)))
}

/** 读进来的 settings（当前版本的 edit_ops.settings，可能没有）规整成界面用的样子。 */
export function normalizeSettings(raw: unknown): EditSettings {
  const src = raw && typeof raw === 'object' && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {}
  const out: EditSettings = {}
  for (const [k, v] of Object.entries(src)) {
    if (KNOWN.has(k)) continue
    if (v !== null && v !== undefined) out[k] = v
  }
  const rot = num(src.rotate)
  if (rot === 90 || rot === 180 || rot === 270) out.rotate = rot
  const dk = src.deskew as { angle?: unknown; auto?: unknown } | null | undefined
  const angle = dk ? num(dk.angle) : null
  if (angle !== null && roundAngle(angle) !== 0) out.deskew = { angle: roundAngle(angle), ...(dk!.auto === true ? { auto: true } : {}) }
  const c = src.crop as Partial<EditCrop> | null | undefined
  if (c && [c.x, c.y, c.w, c.h].every((x) => num(x) !== null) && c.w! > 0 && c.h! > 0) {
    out.crop = {
      x: Math.round(c.x!),
      y: Math.round(c.y!),
      w: Math.round(c.w!),
      h: Math.round(c.h!),
      mode: c.mode === 'fill' ? 'fill' : 'cut',
      ...(c.auto === true ? { auto: true } : {}),
    }
  }
  const ds = level(src.despeckle)
  if (ds) out.despeckle = ds
  const wh = level(src.whiten)
  if (wh) out.whiten = wh
  const bin = src.binarize as { threshold?: unknown } | null | undefined
  const t = bin && typeof bin === 'object' ? num(bin.threshold) : null
  if (t !== null) out.binarize = { threshold: t <= 0 ? 0 : clampThreshold(t) }
  return out
}

/** 发给壳的 settings：没开的项不写。 */
export function bridgeSettings(s: EditSettings): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (s.rotate) out.rotate = s.rotate
  if (s.deskew && s.deskew.angle !== 0) out.deskew = { ...s.deskew }
  if (s.crop) out.crop = { ...s.crop }
  if (s.despeckle) out.despeckle = s.despeckle
  if (s.whiten) out.whiten = s.whiten
  if (s.binarize) out.binarize = { threshold: s.binarize.threshold }
  for (const [k, v] of Object.entries(s)) {
    if (KNOWN.has(k)) continue
    if (v !== null && v !== undefined) out[k] = v
  }
  return out
}

function stable(v: unknown): string {
  if (Array.isArray(v)) return `[${v.map(stable).join(',')}]`
  if (v && typeof v === 'object') {
    const o = v as Record<string, unknown>
    return `{${Object.keys(o)
      .filter((k) => k !== 'auto')
      .sort()
      .map((k) => `${JSON.stringify(k)}:${stable(o[k])}`)
      .join(',')}}`
  }
  return JSON.stringify(v)
}

/** 两组参数生成的图一样（"自动"只是显示用的标记，不算）。 */
export function sameSettings(a: EditSettings, b: EditSettings): boolean {
  return stable(bridgeSettings(a)) === stable(bridgeSettings(b))
}

/** 角度的写法：−3.2°（负数用减号）。正数顺时针。 */
export function angleText(a: number): string {
  const v = Math.abs(a).toFixed(1).replace(/\.0$/, '')
  return `${a < 0 ? '−' : ''}${v}°`
}

export const LEVEL_LABEL: Record<CleanLevel, string> = { small: '小', medium: '中', large: '大' }

/** 参数摘要：右转 90°、纠斜 −3.2°（自动）、裁剪（自动）。没有调整时"没有调整"。 */
export function settingsSummary(raw: EditSettings | Record<string, unknown> | null | undefined): string {
  const s = normalizeSettings(raw)
  const parts: string[] = []
  if (s.rotate === 90) parts.push('右转 90°')
  else if (s.rotate === 180) parts.push('旋转 180°')
  else if (s.rotate === 270) parts.push('左转 90°')
  if (s.deskew) parts.push(`纠斜 ${angleText(s.deskew.angle)}${s.deskew.auto ? '（自动）' : ''}`)
  if (s.crop) parts.push(`${s.crop.mode === 'fill' ? '框外涂白' : '裁剪'}${s.crop.auto ? '（自动）' : ''}`)
  if (s.despeckle) parts.push(`去噪点 ${LEVEL_LABEL[s.despeckle]}`)
  if (s.whiten) parts.push(`背景白化 ${LEVEL_LABEL[s.whiten]}`)
  if (s.binarize) parts.push(s.binarize.threshold ? `二值化（阈值 ${s.binarize.threshold}）` : '二值化（自动阈值）')
  return parts.length ? parts.join('、') : '没有调整'
}

/** 原图转正后宽高为 w × h 时，旋转 rotate 度之后的尺寸（纠斜不改尺寸）。 */
export function rotatedSize(w: number, h: number, rotate: number | undefined): { w: number; h: number } {
  return rotate === 90 || rotate === 270 ? { w: h, h: w } : { w, h }
}

/**
 * 再转 delta 度（顺时针 90、180、270）之后，裁剪框跟着转：w × h 是转之前（旋转、纠斜之后）的尺寸。纠斜绕画布中心，
 * 和旋转可以交换，所以框跟着整张图转就还是框住同一块内容。
 */
export function rotateCrop(crop: EditCrop, w: number, h: number, delta: number): EditCrop {
  const d = ((delta % 360) + 360) % 360
  if (d === 90) return { ...crop, x: h - (crop.y + crop.h), y: crop.x, w: crop.h, h: crop.w }
  if (d === 180) return { ...crop, x: w - (crop.x + crop.w), y: h - (crop.y + crop.h) }
  if (d === 270) return { ...crop, x: crop.y, y: w - (crop.x + crop.w), w: crop.h, h: crop.w }
  return { ...crop }
}

/** 保存后的格式：JPEG（和原图一样，质量 95）、PNG、TIFF（requirements 5.12"输出格式"）。 */
export function formatText(format: EditPreview['format'], colorMode: EditPreview['color_mode'], baseMime: string | null | undefined): string {
  const same =
    (format === 'jpeg' && baseMime === 'image/jpeg') ||
    (format === 'png' && baseMime === 'image/png') ||
    (format === 'tiff' && baseMime === 'image/tiff')
  if (format === 'jpeg') return same ? 'JPEG（和原图一样，质量 95）' : 'JPEG（质量 95）'
  if (format === 'tiff') return same ? 'TIFF（和原图一样，无损）' : 'TIFF（无损）'
  if (colorMode === 'bw') return 'PNG（1 位黑白，无损）'
  return same ? 'PNG（和原图一样，无损）' : 'PNG（无损）'
}
