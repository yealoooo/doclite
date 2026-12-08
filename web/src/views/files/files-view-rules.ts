// 文件目录页的规则（从 FilesView、FileDetailPanel 抽出来，组件只接线）：列表怎么筛、第几页、封存和调序时能做什么、
// 右键菜单针对什么、收到事件时详情要不要重取。
//
// 封存（requirements 5.5"封存"、5.9）：已封存的文件夹里不能放、拿、改文件，不能建子文件夹；子文件夹本身封存时它的
// 改名、移动、删除不能做（重扫、看图、下载、改备注照常）。

import type { FileEntry, FolderArchive, SnapshotImageFields } from '@/api/types'
import type { Entry, SortMode } from '@/components/files/entries'
import { sortFiles } from '@/components/files/entries'
import type { GridCommand } from '@/components/files/FileGrid.vue'
import { isLowDpi } from '@/lib/files'
import type { EditTarget } from '@/lib/image-edit'
import type { RescanTarget } from '@/lib/rescan'

import type { SelectionKind } from './file-action-rules'

export const SORT_MODES: { value: SortMode; label: string }[] = [
  { value: 'scan', label: '按扫描顺序' },
  { value: 'name', label: '按文件名' },
  { value: 'created', label: '按入库时间' },
]

export const SEALED_REASON = '这个文件夹已归档并封存：要修改先解除封存（可以重扫、看图、改备注）'
export const FOLDER_SEALED_REASON = '这个文件夹已归档并封存：不能改名、移动、删除（可以改备注）；要修改先解除封存'

/**
 * 列表里显示的文件：按排列方式排好；batch 说不存在、无权访问、已删除的去掉（design §4.4）；"只看已驳回"时只留已驳回的
 * （文件夹不受影响，照常显示）。
 */
export function visibleFiles(files: FileEntry[], sort: SortMode, rejectedOnly: boolean, isMissing: (fileId: string) => boolean): FileEntry[] {
  return sortFiles(files, sort).filter((f) => !isMissing(f.file_id) && (!rejectedOnly || f.review_status === 'rejected'))
}

/** 第几页：按扫描顺序（children 接口的顺序）数，和"移到第…页"的页码一致；sort_no 删除、移出后会有空号。 */
export function pageNumbers(files: FileEntry[]): Map<string, number> {
  return new Map(files.map((f, i) => [f.file_id, i + 1]))
}

/** 当前文件夹里直接放的已驳回文件数（筛选按钮上的数字）。 */
export function rejectedCount(files: FileEntry[], isMissing: (fileId: string) => boolean): number {
  return files.filter((f) => f.review_status === 'rejected' && !isMissing(f.file_id)).length
}

/** 当前文件夹的位置（不含根）：`/2025 文书档案/盒 001`；根是 `/`。crumbs 从根起。 */
export function locationOf(crumbs: { folder_name: string }[]): string {
  return `/${crumbs.slice(1).map((c) => c.folder_name).join('/')}`
}

export function isSealed(f: { archive?: Pick<FolderArchive, 'source_status'> | null } | null | undefined): boolean {
  return f?.archive?.source_status === 'sealed'
}

/** "移到第…页"不能用的原因（null：能用）：封存、搜索时不能，只在按扫描顺序排时能。 */
export function reorderBlockedReason(s: { sealed: boolean; searching: boolean; sort: SortMode }): string | null {
  if (s.sealed) return SEALED_REASON
  if (s.searching) return '搜索时不能调顺序'
  if (s.sort !== 'scan') return '按扫描顺序排列时才能调顺序（归档按扫描顺序排页）'
  return null
}

/**
 * 快捷键（F2、Delete、Ctrl/⌘+C）碰到封存时的提示（null：照常做）：封存的文件夹里的文件都不能动；选中的子文件夹封存时
 * 不能改名、删除（复制只对文件，不拦）。
 */
export function sealedCommandReason(s: { sealed: boolean; kind: SelectionKind; folderSealed: boolean; cmd: GridCommand }): string | null {
  if (s.sealed && (s.kind === 'file' || s.kind === 'files')) return SEALED_REASON
  if (s.cmd !== 'copy' && s.folderSealed) return FOLDER_SEALED_REASON
  return null
}

export type MenuKind = Exclude<SelectionKind, 'none'> | 'blank'

/** 右键菜单针对的是什么（没选中东西是空白处的菜单）。 */
export function menuKindOf(kind: SelectionKind): MenuKind {
  return kind === 'none' ? 'blank' : kind
}

/** 选中的是一个已驳回的文件：右键菜单和选择栏里给"上传重扫件"。 */
export function rescanFileOf(kind: SelectionKind, files: FileEntry[]): FileEntry | null {
  const f = kind === 'file' ? files[0] : undefined
  return f?.review_status === 'rejected' ? f : null
}

/** 右键"版本历史"：选中一个文件、有两个以上版本时可用。 */
export function historyFileOf(kind: SelectionKind, files: FileEntry[]): FileEntry | null {
  const f = kind === 'file' ? files[0] : undefined
  return f && f.version_no > 1 ? f : null
}

/** "移到第…页"成功的提示：n 是第一个文件的新页码。 */
export function positionSavedText(files: FileEntry[], n: number): string {
  const k = files.length
  return k === 1 ? `已把「${files[0]!.file_name}」移到第 ${n} 页` : `已把 ${k} 个文件移到第 ${n}–${n + k - 1} 页`
}

/** 移动对话框的说明。 */
export function moveDescriptionOf(what: 'files' | 'folder'): string {
  return what === 'files'
    ? '目标文件夹里有同名文件时自动改名（加 (1)），排在目标文件夹的末尾。'
    : '文件夹连同里面的所有内容一起移动；不能移进它自己和它下面的子文件夹。'
}

/** 当前文件夹里一个已驳回的文件 → 重扫对话框的 target（驳回原因由对话框按所在文件夹去待重扫列表里找）。 */
export function rescanTargetOf(file: FileEntry, folder: { id: string; remark: string | null }, location: string): RescanTarget {
  return {
    file_id: file.file_id,
    file_name: file.file_name,
    folder_id: folder.id,
    folder_path: location === '/' ? '' : location.slice(1),
    folder_remark: folder.remark,
    version_no: file.version_no,
    review_round: file.review_round,
    last_reject: undefined,
  }
}

/** 列表里的文件 → 编辑器的 ‹ › 换页用的（顺序同列表）。 */
export function editTargetsOf(files: FileEntry[]): EditTarget[] {
  return files.map((f) => ({ file_id: f.file_id, file_name: f.file_name, review_status: f.review_status, review_round: f.review_round }))
}

/** 条目里的文件（顺序不变）。 */
export function filesOf(entries: Entry[]): FileEntry[] {
  return entries.filter((e): e is Extract<Entry, { kind: 'file' }> => e.kind === 'file').map((e) => e.file)
}

/**
 * 一批事件之后详情栏要不要重取快照和日志：事件带了 file_ids 时看有没有当前这个文件；一次涉及超过 500 个文件时事件只带
 * folder_ids（批量分配、改派），这时看当前文件所在的文件夹（就是正在看的文件夹）。
 */
export function detailTouched(s: { focused: Entry | null; files: Set<string>; folders: Set<string>; folderId: string | null }): boolean {
  const f = s.focused
  if (f?.kind !== 'file') return false
  if (s.files.has(f.file.file_id)) return true
  return s.files.size === 0 && !!s.folderId && s.folders.has(s.folderId)
}

/** 后退、前进只在文件夹之间走：浏览器历史里上一个、下一个地址也是这一页（不看查询参数）时才能点。 */
export function historyStaysOn(state: unknown, dir: 'back' | 'forward', path: string): boolean {
  const to: unknown = (state as Record<string, unknown> | null | undefined)?.[dir]
  return typeof to === 'string' && to.split(/[?#]/)[0] === path
}

/** 搜索框里的字 → 搜的关键字（去掉首尾空白，最多 100 个字）。 */
export function searchQueryOf(input: string): string {
  return input.trim().slice(0, 100)
}

export interface SelectionSummary {
  /** 已知大小的文件的总字节数。 */
  bytes: number
  /** 图片信息已经取到的文件数。 */
  known: number
  lowDpi: number
  noCover: number
  folders: number
}

/** 详情栏的多选汇总：图片信息取到了的才算进大小、低 DPI、无封面。 */
export function selectionSummary(selected: Entry[], info: (fileId: string) => Pick<SnapshotImageFields, 'file_size' | 'dpi' | 'cover_url'> | undefined): SelectionSummary {
  const files = filesOf(selected)
  const s: SelectionSummary = { bytes: 0, known: 0, lowDpi: 0, noCover: 0, folders: selected.length - files.length }
  for (const f of files) {
    const i = info(f.file_id)
    if (!i) continue
    s.known++
    s.bytes += i.file_size
    if (isLowDpi(i.dpi)) s.lowDpi++
    if (!i.cover_url) s.noCover++
  }
  return s
}
