// 批量修图（M12-4，requirements 5.12"图像处理页"；约定见 client/BRIDGE.md 的"自动检测、批量处理（M12-4）"）：在本机按页
// 合并参数、自动测、生成、上传 edit，同一时间只跑一批、一批里同时最多 2 页；批次记录在客户端数据目录，能继续、能撤销。
// 只在客户端里、有能力 imageedit 时可用；M12-2、M12-3 的客户端有 imageedit 但没有这些命令（unsupported → 请升级客户端）。
//
// - 预览 `imageedit_batch_preview {fileId, ops}`：合并、自动测后处理前后两张预览（不保存）；旧请求 superseded（忽略）。
// - 执行 `imageedit_batch_start {projectId, label, fileIds, ops}`、状态 `imageedit_batch_status {projectId, pages?}`、
//   暂停 `imageedit_batch_pause`、继续 `imageedit_batch_resume {batchId, retryFailed?}`、撤销 `imageedit_batch_undo`。
// - 事件 `imageedit:batch {batch（不带 pages）, page | null}`：处理、撤销中每页的状态变了就发。
// - 跳过、失败、撤销没做的页要列出页名，壳的记录里没有名字：开始时把页名记在 localStorage（按 batch_id，留最近 20 批）。

import { isShellError } from '@/lib/shell'
import { invoke, listen } from '@/lib/wails'

import {
  adjustText,
  type CleanLevel,
  CLEANUP_TOO_OLD,
  type EditAdjust,
  type EditPreview,
  editShellErrorText,
  LEVEL_LABEL,
  settingsSummary,
  shellErrorCode,
} from './imageedit'

/** 一批最多的页数（壳同样限制）。 */
export const MAX_BATCH_PAGES = 2000

/** 批量的参数：只改打开的项，每页原来的其他参数保留。 */
export interface BatchOps {
  /** 在每页原来的角度上再顺时针转（左转 = 270）。 */
  rotate?: 90 | 180 | 270
  /** 自动转正：每页测方向，rotate 写成测出的角度（M13；不能和 rotate 同时开）。 */
  orient?: true
  /** 自动纠斜。 */
  deskew?: true
  /** 弯曲矫正：每页测，写成测出的网格；测不出、本来就直的页不矫正（M14）。 */
  dewarp?: true
  /** 去装订孔：每页找，找到的换掉原来 auto 的擦除框（M13）。 */
  holes?: true
  /** 自动去黑边。 */
  crop?: { mode: 'cut' | 'fill' }
  /** 每页开书脊阴影（M14）。 */
  spine?: true
  /** 每页的去噪点、背景白化写成这一档（M12-5）。 */
  despeckle?: CleanLevel
  whiten?: CleanLevel
  /** 每页的亮度、对比度写成这个（M13；两项不能都是 0）。 */
  adjust?: EditAdjust
  /** 每页开灰度（M13；原图不是彩色的页不变）。 */
  grayscale?: true
  /** 每页的锐化写成这一档（M14）。 */
  sharpen?: CleanLevel
  /** 每页的二值化写成这个：threshold 0 = 自动（每页自己算），1–255 = 手动（M12-5）。 */
  binarize?: { threshold: number }
  [key: string]: unknown
}

export type BatchState = 'running' | 'paused' | 'finished' | 'undoing' | 'undo_paused' | 'undone'
export type PausedReason = 'user' | 'closed' | 'auth_required' | 'server_changed'
export type SkipReason = 'unchanged' | 'changed' | 'deleted' | 'too_large' | 'unsupported' | 'source_unavailable'
export type PageState = 'pending' | 'processing' | 'done' | 'skipped' | 'failed'

export interface BatchCounts {
  total: number
  pending: number
  processing: number
  done: number
  skipped: number
  failed: number
  undo_done: number
  undo_skipped: number
  undo_failed: number
}

export interface BatchPage {
  file_id: string
  state: PageState
  /** 开始处理这一页时的当前版本。 */
  before: { snapshot_id: string; version_no: number } | null
  /** 这一批生成的版本（done）。 */
  after: { snapshot_id: string; version_no: number } | null
  settings: Record<string, unknown> | null
  reason: SkipReason | null
  /** failed 的原因；undo 是 failed 时是撤销的错误。 */
  error: { code: string; message: string } | null
  undo: 'done' | 'skipped' | 'failed' | null
  updated_at: number
}

export interface BatchStatus {
  batch_id: string
  project_id: string
  server_url: string
  label: string
  ops: BatchOps
  state: BatchState
  paused_reason: PausedReason | null
  counts: BatchCounts
  /** Unix 毫秒。 */
  created_at: number
  finished_at: number | null
  undone_at: number | null
  /** 按开始时 fileIds 的顺序（pages: true 时才有）。 */
  pages?: BatchPage[]
}

export interface BatchPreview {
  file_id: string
  version_no: number
  /** false：处理后参数没变，执行时会跳过。 */
  changed: boolean
  settings_before: Record<string, unknown>
  settings_after: Record<string, unknown>
  before: EditPreview
  after: EditPreview
  elapsed_ms: number
}

/** 事件 `imageedit:batch`。 */
export interface BatchEvent {
  batch: BatchStatus
  page: BatchPage | null
}

// ---------- 桥 ----------

export function batchPreview(fileId: string, ops: BatchOps) {
  return invoke<BatchPreview>('imageedit_batch_preview', { fileId, ops })
}

export function batchStart(args: { projectId: string; label: string; fileIds: string[]; ops: BatchOps }) {
  return invoke<BatchStatus>('imageedit_batch_start', { ...args })
}

export function batchStatus(projectId: string, pages = false) {
  return invoke<BatchStatus | null>('imageedit_batch_status', { projectId, pages })
}

export function batchPause(batchId: string) {
  return invoke<BatchStatus>('imageedit_batch_pause', { batchId })
}

export function batchResume(batchId: string, retryFailed = false) {
  return invoke<BatchStatus>('imageedit_batch_resume', { batchId, ...(retryFailed ? { retryFailed: true } : {}) })
}

export function batchUndo(batchId: string) {
  return invoke<BatchStatus>('imageedit_batch_undo', { batchId })
}

/** 订阅 `imageedit:batch`，返回取消订阅的函数。 */
export function onBatchEvent(handler: (e: BatchEvent) => void) {
  return listen<BatchEvent>('imageedit:batch', handler)
}

// ---------- 显示 ----------

/** 这个客户端没有批量的命令（M12-2、M12-3 的客户端）。 */
export function isUnsupported(e: unknown): boolean {
  return isShellError(e) && e.kind === 'unsupported'
}

export const BATCH_TOO_OLD = '这个版本的客户端没有批量处理，请升级客户端'

/** 批量的命令失败时给人看的话。 */
export function batchErrorText(e: unknown): string {
  if (isUnsupported(e)) return BATCH_TOO_OLD
  const code = shellErrorCode(e)
  if (code === 'busy') return '已经有一批在处理或撤销（可能在别的项目里），等它做完再开始'
  if (code === 'not_found') return '这台电脑上没有这一批的记录（可能已被清理，或是在别的服务器上做的）'
  if (code === 'invalid_state') return isShellError(e) ? e.message : '这一批现在不能这样做'
  if (code === 'invalid_settings') return '批量的参数不对：至少打开一项处理'
  if (code === 'not_supported_yet') return CLEANUP_TOO_OLD
  return editShellErrorText(e)
}

export const SKIP_REASON_LABEL: Record<SkipReason, string> = {
  unchanged: '参数没有变化',
  changed: '处理期间这一页出了新版本',
  deleted: '这一页已删除',
  too_large: '图太大，不能在本机修',
  unsupported: '原图的格式解不了',
  source_unavailable: '原图取不到',
}

export function skipReasonText(r: string | null | undefined): string {
  return (r && SKIP_REASON_LABEL[r as SkipReason]) || r || '跳过'
}

/** 暂停的原因：写清楚为什么停了、怎么接着做。 */
export function pausedReasonText(reason: PausedReason | null | undefined, undo: boolean): string {
  const what = undo ? '撤销' : '处理'
  switch (reason) {
    case 'closed':
      return `客户端关掉时${what}停下了，点"继续"接着做没做完的页`
    case 'auth_required':
      return `登录失效了，${what}已暂停：重新登录后点"继续"`
    case 'server_changed':
      return `客户端换过服务器地址，${what}已暂停：确认连的是这个服务器后点"继续"`
    case 'user':
      return `已暂停，点"继续"接着做`
    default:
      return '已暂停'
  }
}

/**
 * 批量参数的摘要（按生效顺序）：自动转正、自动纠斜、弯曲矫正、去装订孔、去黑边（裁掉）、书脊阴影、去噪点 中、背景白化 中、亮度 +10、
 * 灰度、锐化 小、二值化（自动阈值）。
 */
export function opsSummary(ops: BatchOps | null | undefined): string {
  if (!ops) return ''
  const parts: string[] = []
  if (ops.rotate === 90) parts.push('右转 90°')
  else if (ops.rotate === 180) parts.push('旋转 180°')
  else if (ops.rotate === 270) parts.push('左转 90°')
  if (ops.orient) parts.push('自动转正')
  if (ops.deskew) parts.push('自动纠斜')
  if (ops.dewarp) parts.push('弯曲矫正')
  if (ops.holes) parts.push('去装订孔')
  if (ops.crop) parts.push(`去黑边（${ops.crop.mode === 'fill' ? '涂白' : '裁掉'}）`)
  if (ops.spine) parts.push('书脊阴影')
  if (ops.despeckle) parts.push(`去噪点 ${LEVEL_LABEL[ops.despeckle] ?? ops.despeckle}`)
  if (ops.whiten) parts.push(`背景白化 ${LEVEL_LABEL[ops.whiten] ?? ops.whiten}`)
  if (ops.adjust) parts.push(adjustText(ops.adjust))
  if (ops.grayscale) parts.push('灰度')
  if (ops.sharpen) parts.push(`锐化 ${LEVEL_LABEL[ops.sharpen] ?? ops.sharpen}`)
  if (ops.binarize) parts.push(ops.binarize.threshold ? `二值化（阈值 ${ops.binarize.threshold}）` : '二值化（自动阈值）')
  return parts.join('、') || '没有处理'
}

/** 预览"处理后"的说明：参数摘要。 */
export function afterSummary(p: BatchPreview): string {
  return settingsSummary(p.settings_after)
}

/** 批次的时间：今天的写"今天 14:20"，否则"10-31 14:20"。 */
export function batchTime(ms: number | null | undefined): string {
  if (!ms) return ''
  const d = new Date(ms)
  const now = new Date()
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (d.toDateString() === now.toDateString()) return `今天 ${hm}`
  const md = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return d.getFullYear() === now.getFullYear() ? `${md} ${hm}` : `${d.getFullYear()}-${md} ${hm}`
}

// ---------- 页名（localStorage） ----------

const NAMES_PREFIX = 'doclite.imagebatch.names.'
const NAMES_INDEX = 'doclite.imagebatch.names'
const NAMES_KEEP = 20

/** 开始一批时记下页名（file_id → "文件夹/文件名"），跳过、失败的列表用。存不下就算了。 */
export function rememberBatchNames(batchId: string, names: Record<string, string>) {
  try {
    const index = JSON.parse(localStorage.getItem(NAMES_INDEX) ?? '[]') as string[]
    const next = [...index.filter((x) => x !== batchId), batchId]
    while (next.length > NAMES_KEEP) localStorage.removeItem(NAMES_PREFIX + next.shift()!)
    localStorage.setItem(NAMES_PREFIX + batchId, JSON.stringify(names))
    localStorage.setItem(NAMES_INDEX, JSON.stringify(next))
  } catch {
    // 存不下（隐私模式、满了）：列表里用"第 n 页"。
  }
}

export function batchNames(batchId: string): Record<string, string> {
  try {
    return (JSON.parse(localStorage.getItem(NAMES_PREFIX + batchId) ?? '{}') as Record<string, string>) ?? {}
  } catch {
    return {}
  }
}

// ---------- 从 /files 带过来的选择 ----------

/** /files 的"批量处理…"跳到 /image 时带上的页（history.state 里，地址里只放文件夹）。 */
export const HANDOFF_STATE_KEY = 'imageBatchFiles'
