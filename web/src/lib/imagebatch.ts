// 批量处理（requirements 5.12"图像处理页 /image"，M17；约定见 client/BRIDGE.md 的"图像处理的操作"和"自动检测、批量处理"）：
// 在本机按页合成参数、自动测、生成，结果存成原位置的新版本、当新文件传到一个文件夹、或写到本机文件夹。同一时间只跑一批，
// 一批里同时最多 2 页。只在客户端里、有能力 imageops 时可用。
//
// - 开始 `imageops_batch_start {projectId, label, sources, ops, current, dest}`；状态 `imageedit_batch_status {projectId, pages?,
//   inplaceOnly?}`（inplaceOnly：只找保存到原位置的最近一批，"最近一次批量"和撤销用）；暂停 `imageedit_batch_pause`、继续
//   `imageedit_batch_resume {batchId, retryFailed?}`、撤销 `imageedit_batch_undo`。
// - 事件 `imageedit:batch {batch（不带 pages）, page | null}`：处理、撤销中每页的状态变了就发。

import { isShellError } from '@/lib/shell'
import { invoke, listen } from '@/lib/wails'

import { editShellErrorText, type Op, opTypeLabel, shellErrorCode } from './imageedit'

/** 一批最多的页数（壳同样限制）。 */
export const MAX_BATCH_PAGES = 2000

export type BatchState = 'running' | 'paused' | 'finished' | 'undoing' | 'undo_paused' | 'undone'
export type PausedReason = 'user' | 'closed' | 'auth_required' | 'server_changed'
export type SkipReason = 'unchanged' | 'changed' | 'deleted' | 'too_large' | 'unsupported' | 'source_unavailable' | 'duplicate'
export type PageState = 'pending' | 'processing' | 'done' | 'skipped' | 'failed'

export type BatchSource = { fileId: string; name: string } | { localId: string }
/** 去向（参数，camelCase）。 */
export type Dest = { type: 'inplace' } | { type: 'folder'; folderId: string } | { type: 'local'; dirToken: string }
/** 去向（状态里，snake_case）。 */
export type BatchDest = { type: 'inplace' } | { type: 'folder'; folder_id: string } | { type: 'local'; path: string }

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
  /** 本机来源时为 ''。 */
  file_id: string
  local_id: string | null
  name: string | null
  state: PageState
  /** 开始处理这一页时的当前版本。 */
  before: { snapshot_id: string; version_no: number } | null
  /** 这一批生成的版本（保存到原位置、done）。 */
  after: { snapshot_id: string; version_no: number } | null
  output: { file_id: string | null; path: string | null } | null
  reason: SkipReason | null
  /** failed 的原因；undo 是 failed 时是撤销的错误。 */
  error: { code: string; message: string } | null
  /** 这一页上测不了、跳过的操作（M19-6，现在只有找不了印章时的 seal）；done、skipped 的页才有，旧客户端没有这个字段。 */
  unavailable?: { type: string; reason: string }[] | null
  undo: 'done' | 'skipped' | 'failed' | null
  updated_at: number
}

export interface BatchStatus {
  batch_id: string
  project_id: string | null
  label: string
  dest: BatchDest
  state: BatchState
  paused_reason: PausedReason | null
  counts: BatchCounts
  /** Unix 毫秒。 */
  created_at: number
  finished_at: number | null
  undone_at: number | null
  /** 按开始时 sources 的顺序（pages: true 时才有）。 */
  pages?: BatchPage[]
}

/** 事件 `imageedit:batch`。 */
export interface BatchEvent {
  batch: BatchStatus
  page: BatchPage | null
}

/** 一页在这一批里的键：项目里的页是 file_id，本机图片是 local_id。 */
export function batchPageKey(p: Pick<BatchPage, 'file_id' | 'local_id'>): string {
  return p.file_id || p.local_id || ''
}

// ---------- 桥 ----------

export function batchStart(args: { projectId: string; label: string; sources: BatchSource[]; ops: Op[]; current: number | null; dest: Dest }) {
  return invoke<BatchStatus>('imageops_batch_start', { ...args })
}

export function batchStatus(projectId: string, opts: { pages?: boolean; inplaceOnly?: boolean } = {}) {
  return invoke<BatchStatus | null>('imageedit_batch_status', { projectId, ...opts })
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

/** 批量的命令失败时给人看的话。 */
export function batchErrorText(e: unknown): string {
  const code = shellErrorCode(e)
  if (code === 'busy') return '已经有一批在处理或撤销，等它做完再开始'
  if (code === 'not_found') return '这台电脑上没有这一批的记录，或选的文件夹失效了，请重新选'
  if (code === 'invalid_state') return isShellError(e) ? e.message : '这一批现在不能这样做'
  if (code === 'invalid_dest') return '这些页不能保存到这里'
  return editShellErrorText(e)
}

const SKIP_REASON_LABEL: Record<SkipReason, string> = {
  unchanged: '没有变化',
  changed: '处理期间这一页出了新版本',
  deleted: '这一页已删除',
  too_large: '图太大',
  unsupported: '原图的格式解不了',
  source_unavailable: '原图取不到',
  duplicate: '内容重复（项目里已有）',
}

export function skipReasonText(r: string | null | undefined): string {
  return (r && SKIP_REASON_LABEL[r as SkipReason]) || r || '跳过'
}

/** 一页上测不了、跳过的操作（M19-6）：`印章增强没做：原因`；没有为空串。 */
export function unavailableText(p: Pick<BatchPage, 'unavailable'>): string {
  return (p.unavailable ?? []).map((n) => `${opTypeLabel(n.type)}没做：${n.reason}`).join('；')
}

/** 一批里有测不了、跳过的操作的页数和这些操作的名字（"印章增强"）。 */
export function unavailableSummary(pages: Iterable<BatchPage>): { count: number; label: string } {
  let count = 0
  const types = new Set<string>()
  for (const p of pages) {
    if (!p.unavailable?.length) continue
    count++
    for (const n of p.unavailable) types.add(n.type)
  }
  return { count, label: [...types].map(opTypeLabel).join('、') }
}

/** 暂停的原因（状态）。 */
export function pausedReasonText(reason: PausedReason | null | undefined): string {
  switch (reason) {
    case 'closed':
      return '客户端关掉时停下了'
    case 'auth_required':
      return '登录失效，已暂停'
    case 'server_changed':
      return '换过服务器地址，已暂停'
    default:
      return '已暂停'
  }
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

// ---------- 从 /files 带过来的选择 ----------

/** /files 多选后"修图"跳到 /image 时带上的页（history.state 里，地址里只放文件夹）。 */
export const HANDOFF_STATE_KEY = 'imageBatchFiles'
