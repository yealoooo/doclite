// 审核分配页的规则（ReviewAssignView 用）：各状态的个数、选中的能改派给谁、能不能撤回通过、"分配给…"按文件夹还是按选中的、
// 分批分配和改派的结果怎么写、实时事件之后刷新什么。

import { HANDLE_ALL } from '@/api/http'
import { listOpenAssignments, MAX_REVIEW_FILE_IDS, MAX_REVIEW_FOLDER_FILES } from '@/api/reviews'
import type { FileEntry, ReviewStatus } from '@/api/types'
import type { ProjectChanges } from '@/lib/project-events'
import { touchedFolders } from '@/lib/project-events'
import { chunk } from '@/lib/utils'

export type StatusFilter = 'all' | ReviewStatus

/** 各状态的个数（all 是总数）。 */
export function countByStatus(files: readonly Pick<FileEntry, 'review_status'>[]): Record<StatusFilter, number> {
  const c: Record<StatusFilter, number> = { all: 0, unassigned: 0, pending: 0, approved: 0, rejected: 0 }
  for (const f of files) {
    c.all++
    c[f.review_status]++
  }
  return c
}

/** 文件现在的 open 分配：审核人和分配行。 */
export interface OpenReviewer {
  reviewerId: string
  assignmentId: string
}

/** 选中的里能改派给这个人的：待审、而且现在不是他在审（不知道审核人的照样算，server 会跳过已经分给他的）。 */
export function reassignableFor<F extends Pick<FileEntry, 'file_id' | 'review_status'>>(
  selected: readonly F[],
  open: ReadonlyMap<string, OpenReviewer> | null,
  reviewerId: string,
): F[] {
  return selected.filter((f) => f.review_status === 'pending' && open?.get(f.file_id)?.reviewerId !== reviewerId)
}

/** 只选了一个已通过的文件：可以撤回通过（返回它）。 */
export function reopenableOf<F extends Pick<FileEntry, 'review_status'>>(selected: readonly F[]): F | null {
  const f = selected.length === 1 ? selected[0]! : null
  return f?.review_status === 'approved' ? f : null
}

/**
 * "分配给…"：没选文件时把整个文件夹（含子文件夹）的待分配分出去，选了时按选中的；按文件夹一次最多
 * MAX_REVIEW_FOLDER_FILES 个（tooMany）。
 */
export function assignScope(selectedCount: number, folderUnassigned: number | null | undefined) {
  const mode: 'files' | 'folder' = selectedCount ? 'files' : 'folder'
  const unassigned = folderUnassigned ?? 0
  return {
    mode,
    count: mode === 'files' ? selectedCount : unassigned,
    tooMany: mode === 'folder' && unassigned > MAX_REVIEW_FOLDER_FILES,
  }
}

/**
 * 当前文件夹里直接放的文件各自的 open 分配（file_id → 审核人和分配行）。review-assignments 按所在文件夹的 path_code 排，
 * 文件夹自己的编码排在它的子文件夹前面，所以翻到出现别的文件夹就停，不把整棵子树翻完。wanted() 为 false（换了文件夹、
 * 有更新的请求）时中途放弃，返回 null。
 */
export async function folderOpenReviewers(
  projectId: string,
  folderId: string,
  wanted: () => boolean,
): Promise<Map<string, OpenReviewer> | null> {
  const map = new Map<string, OpenReviewer>()
  let cursor: string | null = null
  for (;;) {
    const res = await listOpenAssignments(projectId, { folder_id: folderId, limit: 2000, cursor }, HANDLE_ALL)
    if (!wanted()) return null
    let passed = false
    for (const it of res.items) {
      if (it.folder_id !== folderId) {
        passed = true
        break
      }
      map.set(it.file_id, { reviewerId: it.reviewer_id, assignmentId: it.assignment_id })
    }
    if (passed || !res.next_cursor) return map
    cursor = res.next_cursor
  }
}

// ---------- 分批分配、改派 ----------

/** 分批做到哪了：处理了几个、改了几个、跳过几个。 */
export interface Tally {
  done: number
  changed: number
  skipped: number
}

/** 按 500 个一批依次调用，累计进 tally；中途出错时抛出（tally 里是已经完成的批次）。 */
export async function inChunks<T>(
  ids: string[],
  call: (part: string[]) => Promise<T>,
  count: (r: T) => { changed: number; skipped: number },
  tally: Tally,
): Promise<void> {
  for (const part of chunk(ids, MAX_REVIEW_FILE_IDS)) {
    const r = count(await call(part))
    tally.changed += r.changed
    tally.skipped += r.skipped
    tally.done += part.length
  }
}

export type BulkKind = 'assign' | 'reassign'

/** 分批做完：列表下面那一行（result）、提示（toast，跳过时 description 说明为什么）。 */
export function bulkDoneText(kind: BulkKind, to: string, t: Tally): { result: string; toast: string; description?: string } {
  const skip = t.skipped ? `，跳过了 ${t.skipped} 个` : ''
  if (kind === 'assign') {
    return {
      result: `已分配 ${t.changed} 个给 ${to}${t.skipped ? `，跳过了 ${t.skipped} 个（不是待分配的）` : ''}`,
      toast: `已分配 ${t.changed} 个给 ${to}${skip}`,
      description: t.skipped ? '跳过的不是待分配的文件（已分配、已审，或刚被别人分配）；已分配的要改派' : undefined,
    }
  }
  return {
    result: `已改派 ${t.changed} 个给 ${to}${t.skipped ? `，跳过了 ${t.skipped} 个（已经分给他的，或刚被审完、改派）` : ''}`,
    toast: `已改派 ${t.changed} 个给 ${to}${skip}`,
  }
}

/** 做了一部分后失败：列表下面那一行（一批都没做完时 null）、提示的补充说明（partial）。error 是失败的原因。 */
export function bulkFailedText(kind: BulkKind, to: string, t: Tally, error: string): { result: string | null; partial?: string } {
  if (!t.done) return { result: null }
  if (kind === 'assign') {
    return {
      result: `已处理 ${t.done} 个（分配给 ${to} ${t.changed} 个、跳过 ${t.skipped} 个），之后失败：${error}`,
      partial: `前 ${t.done} 个已处理（分配 ${t.changed} 个、跳过 ${t.skipped} 个），后面的没有分配`,
    }
  }
  return {
    result: `已处理 ${t.done} 个（改派给 ${to} ${t.changed} 个、跳过 ${t.skipped} 个），之后失败：${error}`,
    partial: `前 ${t.done} 个已处理（改派 ${t.changed} 个），后面的没有改派`,
  }
}

// ---------- 实时事件 ----------

/** 一批事件（不是 resync）之后要刷新什么。 */
export interface AssignRefresh {
  /** 图片信息过期的文件。 */
  invalidate: Set<string>
  /** 文件夹结构变了：丢掉可能过时的 parent 记录、整体刷新已加载的计数；否则沿路径刷新这些文件夹的祖先。 */
  structure: boolean
  folders: Set<string>
  /** 树要刷新的文件夹（folders.changed 带的）。 */
  treeFolders: Set<string>
  /** 当前文件夹的列表要重取。 */
  list: boolean
  /** 详情栏（选中的那一个文件）要重取。 */
  detail: boolean
}

/**
 * files.changed 只带文件直接所在的文件夹；超过 500 个文件的事件没有 file_ids，按文件夹算。
 * view：当前文件夹、列表里的文件、详情栏里那一个文件（没有时 null）。
 */
export function assignRefreshOf(
  c: ProjectChanges,
  view: { folderId: string | null; fileIds: readonly string[]; detailFileId: string | null },
): AssignRefresh {
  const folders = touchedFolders(c)
  const fileIds = c.files
  const cur = view.folderId
  const list = !!cur && (folders.has(cur) || view.fileIds.some((id) => fileIds.has(id)))
  const d = view.detailFileId
  return {
    invalidate: fileIds,
    structure: c.structureFolders.size > 0,
    folders,
    treeFolders: c.structureFolders,
    list,
    detail: !!cur && !!d && (fileIds.has(d) || (fileIds.size === 0 && folders.has(cur))),
  }
}
