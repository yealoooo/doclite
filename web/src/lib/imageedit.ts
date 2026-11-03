// 修图（M12-3，requirements 5.12；约定见 client/BRIDGE.md 的"修图（能力 imageedit）"）：壳解码原图、按参数处理、编码，
// 作为这一页的新版本上传；界面只给参数、看预览。只在客户端里、有能力 imageedit 时可用。
//
// - 预览 `imageedit_preview {fileId, snapshotId, settings, beforeCrop?}`：壳在缩小图（长边约 2400）上按同一套算法算，
//   给同源的预览图地址和尺寸；连续请求时旧的返回 code `superseded`（忽略）。
// - 保存 `imageedit_save {fileId, snapshotId, expectedVersionNo, settings}`：壳从原图生成、编码、做封面、上传 edit，
//   同步返回 server 的结果或原样的错误；进度是事件 `imageedit:progress`。
// - 自动检测 `imageedit_detect {fileId, snapshotId, settings, detect}`（M12-4，修图窗口的"自动""自动去黑边"；M13 加"自动"转正、
//   "找装订孔"；M14 加弯曲矫正的"自动"）：壳在缩小图上测方向（在原图上，给的是这一页应该的 rotate，不是增量）、纠斜角度（按
//   settings.rotate 转过、没纠斜的图）、弯曲（按 rotate、deskew 转过的图，给一张位移网格）、黑边的框和装订孔（按 rotate、deskew、
//   dewarp 处理过的图），结果换算到全尺寸；测不出为 null，没找到装订孔是 []。
// - snapshotId 一律是"原图"：当前版本的 base_snapshot_id，为空时就是当前版本自己（每次都从原图按全部参数生成）。
// - 参数（edit_ops 的 settings）按固定顺序生效：旋转 → 纠斜 → 弯曲矫正 → 擦除 → 裁剪 / 涂白 → 书脊阴影 → 去噪点 → 背景白化 →
//   亮度对比度 → 灰度 → 锐化 → 二值化（去噪点、背景白化、二值化 M12-5；擦除、亮度对比度、灰度 M13；弯曲矫正、书脊阴影、锐化 M14）。
//   裁剪框、擦除框的坐标是全尺寸原图旋转、纠斜、弯曲矫正之后的像素（预览给的 full_width × full_height；弯曲矫正不改尺寸）。
// - 弯曲矫正（M14）的网格只由自动检测给出，界面不改网格；它是在某个方向、纠斜角度上测的，方向、纠斜变了就要重测（修图窗口
//   里自动重测，测不出就关掉）。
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

/** 擦除框（M13）：坐标系同裁剪框；auto 的是"找装订孔"找到的。 */
export interface EraseBox {
  x: number
  y: number
  w: number
  h: number
  auto?: boolean
}

/** 亮度、对比度（M13）：各 −100～100，0 是不变。 */
export interface EditAdjust {
  brightness: number
  contrast: number
}

/** 去噪点、背景白化、锐化（M14）的档。 */
export type CleanLevel = 'small' | 'medium' | 'large'
export const CLEAN_LEVELS: readonly CleanLevel[] = ['small', 'medium', 'large']

/**
 * 弯曲矫正（M14）的位移网格：cols × rows 个点均匀铺满旋转、纠斜之后的图，dy 按行排（rows × cols 个整数，−1000～1000，图高的
 * 万分之一）。只由自动检测给出；dy 全是 0 同 null。
 */
export interface EditDewarp {
  cols: number
  rows: number
  dy: number[]
}
/** 网格的限制（同 client/BRIDGE.md）。 */
export const DEWARP_GRID_MIN = 2
export const DEWARP_GRID_MAX = 25
export const DEWARP_POINTS_MAX = 200
export const DEWARP_DY_MAX = 1000

/** edit_ops 的 settings（不认识的键原样带上）。 */
export interface EditSettings {
  rotate?: EditRotate
  deskew?: { angle: number; auto?: boolean } | null
  /** 弯曲矫正的网格（M14，只由自动检测给出）。 */
  dewarp?: EditDewarp | null
  /** 最多 ERASE_MAX 个，空数组同 null（M13）。 */
  erase?: EraseBox[] | null
  crop?: EditCrop | null
  /** 书脊阴影：true 时提亮靠书脊发暗的一条；false 同 null（M14）。 */
  spine?: boolean | null
  despeckle?: CleanLevel | null
  whiten?: CleanLevel | null
  /** 两项都是 0 同 null（M13）。 */
  adjust?: EditAdjust | null
  /** true 时彩色转灰度；false 同 null（M13）。 */
  grayscale?: boolean | null
  /** 锐化（M14）：只调亮度的细节。 */
  sharpen?: CleanLevel | null
  /** threshold 0 = 自动，1–255 = 手动（亮度低于阈值的算黑）。 */
  binarize?: { threshold: number } | null
  [key: string]: unknown
}

/** `imageedit_preview` 的结果。 */
export interface EditPreview {
  url: string
  width: number
  height: number
  /** 全尺寸原图旋转、纠斜之后的尺寸（弯曲矫正不改尺寸）= 裁剪框的坐标系。 */
  full_width: number
  full_height: number
  /** 保存时生成的图的尺寸。 */
  output_width: number
  output_height: number
  /** 黑白的结果是 TIFF（G4，M14 起；之前是 1 位 PNG）。 */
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
/** 擦除框最多几个（M13）。 */
export const ERASE_MAX = 30
/** 亮度、对比度的范围（M13）。 */
export const ADJUST_MAX = 100
/** 擦除一直显示的说明（requirements 5.12：界面写明）。 */
export const ERASE_NOTE = '框里会填成纸色。只擦污渍、黑线、装订孔；批注、印章和字不要擦（档案要保持原貌）'
/** 弯曲矫正、书脊阴影、锐化的说明（M14）。 */
export const DEWARP_NOTE = '书页靠书脊弯起来的文字行拉直'
export const SPINE_NOTE = '书页靠书脊发暗的一条提亮；没有阴影的页不变'
export const SHARPEN_NOTE = '字边更清楚，会改变原貌，需要时再开'
/** 灰度、二值化都开着时的提示。 */
export const GRAY_BINARIZE_NOTE = '灰度和二值化都开着：以二值化为准（结果是黑白）'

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

export type DetectItem = 'orient' | 'deskew' | 'dewarp' | 'crop' | 'holes'

export interface DetectArgs {
  fileId: string
  snapshotId: string
  /** 窗口里现在的参数，壳只用 rotate、deskew、dewarp（dewarp 只在找黑边、装订孔时用）。 */
  settings: Record<string, unknown>
  detect: DetectItem[]
}

/** `imageedit_detect` 的结果（M12-4；orient、holes 是 M13 加的，dewarp 是 M14 加的）。 */
export interface EditDetect {
  /** detect 里没有 orient 时为 null；rotate 是这一页应该用的 settings.rotate（不是增量），null 是测不出（M13）。 */
  orient?: { rotate: EditRotate | null } | null
  /** detect 里没有 deskew 时为 null；angle 为 null 是测不出。 */
  deskew: { angle: number | null } | null
  /** detect 里没有 dewarp 时为 null；grid 是这一页该用的 settings.dewarp，null 是测不出或行本来就直（M14）。 */
  dewarp?: { grid: EditDewarp | null } | null
  /** 全尺寸、旋转纠斜之后的整数坐标（同 settings.crop，不带 mode）；没找到黑边为 null。 */
  crop: { x: number; y: number; w: number; h: number } | null
  /** detect 里没有 holes 时为 null，没找到是 []；坐标同 crop（M13）。 */
  holes?: { x: number; y: number; w: number; h: number }[] | null
  full_width: number
  full_height: number
  elapsed_ms: number
}

/** 自动检测（修图窗口的"自动""自动去黑边""找装订孔"、弯曲矫正的"自动"）。客户端旧（M12-2、M12-3）时 reject kind `unsupported`。 */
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
const KNOWN = new Set(['rotate', 'deskew', 'dewarp', 'erase', 'crop', 'spine', 'despeckle', 'whiten', 'adjust', 'grayscale', 'sharpen', 'binarize'])

function level(v: unknown): CleanLevel | null {
  return CLEAN_LEVELS.includes(v as CleanLevel) ? (v as CleanLevel) : null
}

/** 二值化的阈值：0（自动）或 1–255。 */
export function clampThreshold(v: number): number {
  return Math.max(THRESHOLD_MIN, Math.min(THRESHOLD_MAX, Math.round(v)))
}

/** 亮度、对比度取整、夹在 ±100 里。 */
export function clampAdjust(v: number): number {
  const r = Math.round(Number(v) || 0)
  return Math.max(-ADJUST_MAX, Math.min(ADJUST_MAX, r === 0 ? 0 : r))
}

/** 一个框（裁剪、擦除）的四个数都是数、宽高 > 0。 */
function validBox(b: unknown): b is { x: number; y: number; w: number; h: number; auto?: unknown } {
  if (!b || typeof b !== 'object') return false
  const r = b as Record<string, unknown>
  return [r.x, r.y, r.w, r.h].every((x) => num(x) !== null) && (r.w as number) > 0 && (r.h as number) > 0
}

/** 弯曲矫正的网格：写法对（cols、rows 2–25、点数 ≤ 200、dy 个数对、都是数）、dy 不全是 0 时取整、夹在 ±1000 里；否则 null。 */
export function normalizeDewarp(v: unknown): EditDewarp | null {
  if (!v || typeof v !== 'object') return null
  const g = v as { cols?: unknown; rows?: unknown; dy?: unknown }
  const cols = num(g.cols)
  const rows = num(g.rows)
  if (cols === null || rows === null || !Number.isInteger(cols) || !Number.isInteger(rows)) return null
  if (cols < DEWARP_GRID_MIN || cols > DEWARP_GRID_MAX || rows < DEWARP_GRID_MIN || rows > DEWARP_GRID_MAX || cols * rows > DEWARP_POINTS_MAX) return null
  if (!Array.isArray(g.dy) || g.dy.length !== cols * rows || !g.dy.every((x) => num(x) !== null)) return null
  const dy = (g.dy as number[]).map((x) => {
    const r = Math.max(-DEWARP_DY_MAX, Math.min(DEWARP_DY_MAX, Math.round(x)))
    return r === 0 ? 0 : r
  })
  return dy.some((x) => x !== 0) ? { cols, rows, dy } : null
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
  const dw = normalizeDewarp(src.dewarp)
  if (dw) out.dewarp = dw
  if (Array.isArray(src.erase)) {
    const boxes = src.erase.filter(validBox).slice(0, ERASE_MAX)
    if (boxes.length) {
      out.erase = boxes.map((b) => ({
        x: Math.round(b.x),
        y: Math.round(b.y),
        w: Math.round(b.w),
        h: Math.round(b.h),
        ...(b.auto === true ? { auto: true } : {}),
      }))
    }
  }
  const c = src.crop as Partial<EditCrop> | null | undefined
  if (validBox(c)) {
    out.crop = {
      x: Math.round(c.x!),
      y: Math.round(c.y!),
      w: Math.round(c.w!),
      h: Math.round(c.h!),
      mode: c.mode === 'fill' ? 'fill' : 'cut',
      ...(c.auto === true ? { auto: true } : {}),
    }
  }
  if (src.spine === true) out.spine = true
  const ds = level(src.despeckle)
  if (ds) out.despeckle = ds
  const wh = level(src.whiten)
  if (wh) out.whiten = wh
  const adj = src.adjust as { brightness?: unknown; contrast?: unknown } | null | undefined
  if (adj && typeof adj === 'object') {
    const brightness = clampAdjust(num(adj.brightness) ?? 0)
    const contrast = clampAdjust(num(adj.contrast) ?? 0)
    if (brightness || contrast) out.adjust = { brightness, contrast }
  }
  if (src.grayscale === true) out.grayscale = true
  const sh = level(src.sharpen)
  if (sh) out.sharpen = sh
  const bin = src.binarize as { threshold?: unknown } | null | undefined
  const t = bin && typeof bin === 'object' ? num(bin.threshold) : null
  if (t !== null) out.binarize = { threshold: t <= 0 ? 0 : clampThreshold(t) }
  return out
}

/**
 * 发给壳的 settings：没开的项不写（空的 erase、两项都是 0 的 adjust、false 的 grayscale、false 的 spine、dy 全是 0 的 dewarp
 * 也不写），按生效顺序写。
 */
export function bridgeSettings(s: EditSettings): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (s.rotate) out.rotate = s.rotate
  if (s.deskew && s.deskew.angle !== 0) out.deskew = { ...s.deskew }
  if (s.dewarp && s.dewarp.dy.some((x) => x !== 0)) out.dewarp = { cols: s.dewarp.cols, rows: s.dewarp.rows, dy: [...s.dewarp.dy] }
  if (s.erase?.length) out.erase = s.erase.map((b) => ({ ...b }))
  if (s.crop) out.crop = { ...s.crop }
  if (s.spine) out.spine = true
  if (s.despeckle) out.despeckle = s.despeckle
  if (s.whiten) out.whiten = s.whiten
  if (s.adjust && (s.adjust.brightness || s.adjust.contrast)) out.adjust = { brightness: s.adjust.brightness, contrast: s.adjust.contrast }
  if (s.grayscale) out.grayscale = true
  if (s.sharpen) out.sharpen = s.sharpen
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

/** 比较用的写法：擦除框不看先后（同壳），弯曲矫正的网格按值比。 */
function comparable(s: EditSettings): string {
  const o = bridgeSettings(s)
  if (Array.isArray(o.erase)) o.erase = o.erase.map(stable).sort()
  return stable(o)
}

/** 两组参数生成的图一样（"自动"只是显示用的标记，不算；擦除框不看先后；网格按值比）。 */
export function sameSettings(a: EditSettings, b: EditSettings): boolean {
  return comparable(a) === comparable(b)
}

/** 角度的写法：−3.2°（负数用减号）。正数顺时针。 */
export function angleText(a: number): string {
  const v = Math.abs(a).toFixed(1).replace(/\.0$/, '')
  return `${a < 0 ? '−' : ''}${v}°`
}

export const LEVEL_LABEL: Record<CleanLevel, string> = { small: '小', medium: '中', large: '大' }

/** 亮度、对比度的写法：+20、−10、0。 */
export function signedText(v: number): string {
  return v > 0 ? `+${v}` : v < 0 ? `−${-v}` : '0'
}

/** 擦除的写法：擦除 3 处（装订孔 2 处）。 */
export function eraseText(boxes: EraseBox[] | null | undefined): string {
  const n = boxes?.length ?? 0
  const m = boxes?.filter((b) => b.auto).length ?? 0
  return `擦除 ${n} 处${m ? `（装订孔 ${m} 处）` : ''}`
}

/** 亮度、对比度的摘要：亮度 +10、对比度 −20（只写不是 0 的）。 */
export function adjustText(a: EditAdjust | null | undefined): string {
  if (!a) return ''
  const parts: string[] = []
  if (a.brightness) parts.push(`亮度 ${signedText(a.brightness)}`)
  if (a.contrast) parts.push(`对比度 ${signedText(a.contrast)}`)
  return parts.join('、')
}

/** 参数摘要：右转 90°、纠斜 −3.2°（自动）、弯曲矫正、擦除 2 处、裁剪（自动）、书脊阴影、亮度 +10、灰度、锐化 小。没有调整时"没有调整"。 */
export function settingsSummary(raw: EditSettings | Record<string, unknown> | null | undefined): string {
  const s = normalizeSettings(raw)
  const parts: string[] = []
  if (s.rotate === 90) parts.push('右转 90°')
  else if (s.rotate === 180) parts.push('旋转 180°')
  else if (s.rotate === 270) parts.push('左转 90°')
  if (s.deskew) parts.push(`纠斜 ${angleText(s.deskew.angle)}${s.deskew.auto ? '（自动）' : ''}`)
  if (s.dewarp) parts.push('弯曲矫正')
  if (s.erase?.length) parts.push(eraseText(s.erase))
  if (s.crop) parts.push(`${s.crop.mode === 'fill' ? '框外涂白' : '裁剪'}${s.crop.auto ? '（自动）' : ''}`)
  if (s.spine) parts.push('书脊阴影')
  if (s.despeckle) parts.push(`去噪点 ${LEVEL_LABEL[s.despeckle]}`)
  if (s.whiten) parts.push(`背景白化 ${LEVEL_LABEL[s.whiten]}`)
  if (s.adjust) parts.push(adjustText(s.adjust))
  if (s.grayscale) parts.push('灰度')
  if (s.sharpen) parts.push(`锐化 ${LEVEL_LABEL[s.sharpen]}`)
  if (s.binarize) parts.push(s.binarize.threshold ? `二值化（阈值 ${s.binarize.threshold}）` : '二值化（自动阈值）')
  return parts.length ? parts.join('、') : '没有调整'
}

/** 原图转正后宽高为 w × h 时，旋转 rotate 度之后的尺寸（纠斜不改尺寸）。 */
export function rotatedSize(w: number, h: number, rotate: number | undefined): { w: number; h: number } {
  return rotate === 90 || rotate === 270 ? { w: h, h: w } : { w, h }
}

/**
 * 再转 delta 度（顺时针 90、180、270）之后，框（裁剪框、擦除框）跟着转：w × h 是转之前（旋转、纠斜之后）的尺寸。纠斜绕
 * 画布中心，和旋转可以交换，所以框跟着整张图转就还是框住同一块内容。
 */
export function rotateBox<T extends { x: number; y: number; w: number; h: number }>(box: T, w: number, h: number, delta: number): T {
  const d = ((delta % 360) + 360) % 360
  if (d === 90) return { ...box, x: h - (box.y + box.h), y: box.x, w: box.h, h: box.w }
  if (d === 180) return { ...box, x: w - (box.x + box.w), y: h - (box.y + box.h) }
  if (d === 270) return { ...box, x: box.y, y: w - (box.x + box.w), w: box.h, h: box.w }
  return { ...box }
}

/** 旋转的写法（自动转正的提示）：右转了 90°、左转了 90°、转了 180°。 */
export function turnText(delta: number): string {
  const d = ((delta % 360) + 360) % 360
  return d === 90 ? '右转了 90°' : d === 270 ? '左转了 90°' : d === 180 ? '转了 180°' : '没转'
}

/**
 * 保存后的格式：JPEG（和原图一样，质量 95）、PNG、TIFF（requirements 5.12"输出格式"）。黑白的结果 M14 起是 TIFF G4；M13 及以前的
 * 客户端给的是 1 位 PNG。
 */
export function formatText(format: EditPreview['format'], colorMode: EditPreview['color_mode'], baseMime: string | null | undefined): string {
  if (format === 'tiff' && colorMode === 'bw') return 'TIFF（G4 压缩，黑白 1 位）'
  const same =
    (format === 'jpeg' && baseMime === 'image/jpeg') ||
    (format === 'png' && baseMime === 'image/png') ||
    (format === 'tiff' && baseMime === 'image/tiff')
  if (format === 'jpeg') return same ? 'JPEG（和原图一样，质量 95）' : 'JPEG（质量 95）'
  if (format === 'tiff') return same ? 'TIFF（和原图一样，无损）' : 'TIFF（无损）'
  if (colorMode === 'bw') return 'PNG（1 位黑白，无损）'
  return same ? 'PNG（和原图一样，无损）' : 'PNG（无损）'
}
