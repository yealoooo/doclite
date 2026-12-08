// 图像处理页 /image 的规则（纯函数，从 ImageView 抽出来的，页面只接线；requirements 5.12"图像处理页 /image"）：一排页和
// 来源、保存的范围、批次显示哪一批和每页的标记、详情、文件夹自动处理的右键菜单、当前页出了新版本。

import type { FolderItem, ReviewStatus } from '@/api/types'
import type { BatchCounts, BatchPage, BatchSource, BatchStatus } from '@/lib/image-batch'
import { HANDOFF_STATE_KEY, skipReasonText, unavailableText } from '@/lib/image-batch'
import type { EditTarget, Source } from '@/lib/image-edit'

import type { FilmItem, FilmMark } from './FilmStrip.vue'
import type { ScopeOption } from './SaveSheet.vue'

/** 一排里的一页（项目里的页带审核状态；本机图片只有 localId）。 */
export interface PageItem extends FilmItem {
  review_status?: ReviewStatus
  review_round?: number
}

// ---------- 来源、一排页 ----------

/** 文件夹的路径（批次的说明）：根下面的各级，用 / 连接；根是项目名。最多 200 字（太长保留后面的）。 */
export function folderPathLabel(d: FolderItem | null, projectName: string | null): string {
  if (!d || projectName === null) return ''
  const s = d.parent_id ? [...d.ancestors.slice(1).map((a) => a.folder_name), d.folder_name].join('/') : projectName
  return s.length > 200 ? `…${s.slice(-199)}` : s
}

/** /files 多选后"修图"带过来的页（history.state 里）：那个文件夹列出来后选好；没带、不对时为 null。 */
export function handoffOf(state: unknown, folderId: string): { folderId: string; ids: string[] } | null {
  const ids = (state as Record<string, unknown> | null)?.[HANDOFF_STATE_KEY]
  return Array.isArray(ids) && ids.every((x) => typeof x === 'string') ? { folderId, ids: ids as string[] } : null
}

/** 编辑器打开哪一张。 */
export function sourceOf(it: PageItem | null): Source | null {
  return it ? (it.fileId ? { fileId: it.fileId } : { localId: it.localId! }) : null
}

/** 操作栏要的"正在修的页"（本机图片没有）。 */
export function editTargetOf(it: PageItem | null): EditTarget | null {
  return it?.fileId ? { file_id: it.fileId, file_name: it.name, review_status: it.review_status, review_round: it.review_round } : null
}

export function batchSourcesOf(list: readonly PageItem[]): BatchSource[] {
  return list.map((it) => (it.fileId ? { fileId: it.fileId, name: it.name } : { localId: it.localId! }))
}

/** "保存…"的范围：这一页，选了几页时"选中的 n 页"，一排不止一页时"全部 n 页"；各自几页是已驳回的。 */
export function saveScopes(cur: PageItem | null, selected: readonly PageItem[], all: readonly PageItem[], unit: string): ScopeOption[] {
  if (!cur) return []
  const rejected = (list: readonly PageItem[]) => list.filter((it) => it.review_status === 'rejected').length
  const out: ScopeOption[] = [{ key: 'one', label: `这一${unit}`, count: 1, rejected: rejected([cur]) }]
  if (selected.length > 1) out.push({ key: 'selected', label: `选中的 ${selected.length} ${unit}`, count: selected.length, rejected: rejected(selected) })
  if (all.length > 1) out.push({ key: 'all', label: `全部 ${all.length} ${unit}`, count: all.length, rejected: rejected(all) })
  return out
}

// ---------- 批次 ----------

/** 刚做完的一批这么久以内还接上（要有页在现在这一排里）。 */
export const ADOPT_FINISHED_MS = 10 * 60_000

export function batchActive(s: Pick<BatchStatus, 'state'> | null | undefined): boolean {
  return s?.state === 'running' || s?.state === 'paused'
}

/** 工具栏显示的一批：这一次进页面开始的（接上的也算），以前留下的只在没做完时显示（可以继续）。 */
export function visibleLive(s: BatchStatus | null, sessionBatchId: string | null): BatchStatus | null {
  if (!s) return null
  return s.batch_id === sessionBatchId || batchActive(s) ? s : null
}

/**
 * 不是这一次进页面开始的一批要不要接上（关掉客户端再打开后继续的、离开页面时还在跑的），接上后做完了标记和详情还在：
 * 还在进行的直接接上；刚做完的（10 分钟内）要有页在现在这一排里（here）。
 */
export function shouldAdopt(s: BatchStatus | null, sessionBatchId: string | null, here: boolean, now: number): boolean {
  if (!s || s.batch_id === sessionBatchId) return false
  if (batchActive(s)) return true
  return s.state === 'finished' && here && s.finished_at !== null && now - s.finished_at < ADOPT_FINISHED_MS
}

/** 工具栏上的"12 / 38"。 */
export function progressText(c: BatchCounts | undefined): string {
  return c ? `${c.done + c.skipped + c.failed} / ${c.total}` : ''
}

/** 缩略图上的标记（✓、失败……）：撤销中、撤销了的一批不标，还没轮到的不标。 */
export function filmMark(live: BatchStatus | null, p: BatchPage | undefined): FilmMark | null {
  if (!live || live.state === 'undoing' || live.state === 'undo_paused' || live.state === 'undone') return null
  if (!p || p.state === 'pending') return null
  return p.state
}

/** 最近一次批量能不能撤销：做完了或暂停着、没有在做的页、做成了至少一页。 */
export function recentCanUndo(r: BatchStatus | null): boolean {
  return !!r && (r.state === 'finished' || r.state === 'paused') && r.counts.processing === 0 && r.counts.done > 0
}

/** 下载到本机、存到项目文件夹的一批做完后写到了哪里。 */
export function liveDestText(s: BatchStatus | null): string {
  if (!s || s.state !== 'finished' || !s.counts.done) return ''
  if (s.dest.type === 'local') return `已存到 ${s.dest.path}`
  if (s.dest.type === 'folder') return '已存到项目文件夹'
  return ''
}

export interface DetailRow {
  key: string
  name: string
  kind: 'failed' | 'skipped' | 'unavailable' | 'undo_skipped' | 'undo_failed'
  text: string
}

/**
 * 详情：跳过的原因、失败的错误、测不了跳过的操作（找不了印章时的印章增强）；recent 是撤销时没动、撤销失败的页。失败的排在前面。
 * nameOf：批次里没有名字的页（项目里的页）在一排里叫什么。
 */
export function batchDetailRows(pages: Iterable<[string, BatchPage]>, which: 'live' | 'recent', nameOf: (key: string) => string | undefined): DetailRow[] {
  const out: DetailRow[] = []
  let i = 0
  for (const [key, p] of pages) {
    i++
    const name = p.name ?? nameOf(key) ?? `第 ${i} 页`
    if (which === 'recent') {
      if (p.undo === 'skipped') out.push({ key, name, kind: 'undo_skipped', text: '之后又改过，没动' })
      else if (p.undo === 'failed') out.push({ key, name, kind: 'undo_failed', text: p.error?.message ?? '撤销失败' })
    } else if (p.state === 'failed') out.push({ key, name, kind: 'failed', text: p.error?.message ?? '失败' })
    else if (p.state === 'skipped') {
      const note = unavailableText(p)
      out.push({ key, name, kind: 'skipped', text: note ? `${skipReasonText(p.reason)}（${note}）` : skipReasonText(p.reason) })
    } else if (p.state === 'done' && p.unavailable?.length) out.push({ key, name, kind: 'unavailable', text: unavailableText(p) })
  }
  return out.sort((a, b) => (a.kind === b.kind ? 0 : a.kind.endsWith('failed') ? -1 : 1))
}

// ---------- 文件夹自动处理 ----------

/** id 是 of 自己或它的上级（沿着树上的父文件夹找）。 */
export function isSelfOrAncestor(id: string, of: string | null, parentIdOf: (id: string) => string | undefined): boolean {
  for (let cur: string | undefined = of ?? undefined; cur; cur = parentIdOf(cur)) if (cur === id) return true
  return false
}

/** 右键菜单里勾着的：none、inherit、flow:<id>。 */
export function menuChoiceOf(m: { mode: string; flow_id: string | null }): string {
  return m.mode === 'flow' ? `flow:${m.flow_id}` : m.mode
}

// ---------- 当前页出了新版本 ----------

/**
 * 当前页在别处出了新版本（文件夹自动处理完、别人修过）：图片信息里的版本比编辑器打开的新时给出 {fid, version, key}。
 * 只比版本号：图片信息还是旧的（刚换页）、编辑器自己刚读到更新的都不算；编辑器打开的不是这一页、waiting（在读、在算、
 * 正看着历史版本、批量刚用掉了操作、批量在跑）时为 null。
 */
export function newerVersionOf(o: {
  fileId: string | undefined
  /** 编辑器打开的版本号（还没打开、本机图片时为 null）。 */
  have: number | null | undefined
  source: Source | null
  /** 图片信息里的版本号。 */
  now: number | undefined
  waiting: boolean
}): { fid: string; version: number; key: string } | null {
  const fid = o.fileId
  if (!fid || o.have === null || o.have === undefined || o.waiting) return null
  if (!o.source || !('fileId' in o.source) || o.source.fileId !== fid) return null
  return o.now !== undefined && o.now > o.have ? { fid, version: o.now, key: `${fid}:${o.now}` } : null
}
