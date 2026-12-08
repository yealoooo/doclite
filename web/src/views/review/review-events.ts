// 审核台收到一批实时事件后刷新什么（ReviewView 用；事件先由 collectEvents 合成一批）：
// - resync、断线重连、文件夹结构变了：图片信息全部过期，整体重拉，重取当前这张的详情；
// - files.changed 的 file_ids 在列表里的逐个刷新（超过 REFRESH_FILES_MAX 个时整体重拉），被改派走的从待办里消失并提示；
// - 只带 folder_ids 的（超过 500 个文件）碰到列表里的文件夹：整体重拉；不在列表里的文件、别的文件夹：核对计数；
// - 归类信息（详情栏）：任何一条 catalog.changed、整体重拉、当前这张的 files.changed 都重新取。

import type { MyReviewItem } from '@/api/types'
import type { ProjectChanges } from '@/lib/project-events'

import { REFRESH_FILES_MAX } from './useMyReviews'

export interface ReviewEventDeps {
  /** 用到的列表（useMyReviews 返回值的一部分）。 */
  list: {
    items: { readonly value: readonly MyReviewItem[] }
    indexOf: { readonly value: ReadonlyMap<string, number> }
    get(fileId: string): MyReviewItem | undefined
    reload(): Promise<void>
    refreshFiles(fileIds: string[]): Promise<unknown>
    checkCounts(): void
  }
  /** 图片信息标成过期（不给 ids 是全部）。 */
  invalidate(ids?: Iterable<string>): void
  currentId(): string | null
  /** 重新取这个文件的版本和审核记录。 */
  reloadDetail(fileId: string): void
  /** 详情栏的归类信息重新取。 */
  refreshCatalog(): void
  notify(text: string): void
}

/** 待审被改派走、删掉时的提示。 */
export function goneText(gone: readonly Pick<MyReviewItem, 'file_name'>[]): string | null {
  if (gone.length === 1) return `「${gone[0]!.file_name}」已不再分给你（改派给别人或被删除），已从待办里移除`
  if (gone.length > 1) return `${gone.length} 页待审已不再分给你（改派给别人或被删除），已从待办里移除`
  return null
}

export async function applyReviewEvents(c: ProjectChanges, d: ReviewEventDeps): Promise<void> {
  const { list } = d
  // 文件夹结构变了：整体重拉。没带 file_ids 的 files.changed（超过 500 个文件）只有文件夹（folderOnly）。
  const full = c.full || c.structure
  const fileIds = [...c.files]
  const folderOnly = [...c.folderOnly]
  const cur = d.currentId()
  // 归类信息：catalog.changed 不带文件，任何一条都重新取当前这张的（一次 1 ms 左右）；当前这张的 files.changed
  // （挂接、移出）在下面和版本、审核记录一起刷新。
  if (c.catalog || full) d.refreshCatalog()

  if (full) {
    d.invalidate()
    await list.reload()
    if (cur && d.currentId() === cur) d.reloadDetail(cur)
    return
  }

  if (fileIds.length) d.invalidate(fileIds)
  const inList = fileIds.filter((id) => list.indexOf.value.has(id))
  if (inList.length > REFRESH_FILES_MAX) {
    await list.reload()
  } else if (inList.length) {
    const before = inList.map((id) => list.get(id)!)
    const need = await list.refreshFiles(inList)
    const text = goneText(before.filter((it) => it.status === 'open' && !list.indexOf.value.has(it.file_id)))
    if (text) d.notify(text)
    if (need) await list.reload()
  }
  // 不在列表里的文件、只带文件夹的事件：可能有新分给我的，或者被筛掉的那几种变了。
  const myFolders = new Set(list.items.value.map((i) => i.folder_id))
  if (folderOnly.some((id) => myFolders.has(id))) {
    // 超过 500 个文件的事件没有 file_ids：按文件夹整体重拉。
    if (cur) d.invalidate(list.items.value.filter((i) => folderOnly.includes(i.folder_id)).map((i) => i.file_id))
    await list.reload()
  } else if (fileIds.length > inList.length || folderOnly.length) {
    list.checkCounts()
  }
  const curItem = cur ? list.get(cur) : null
  if (cur && d.currentId() === cur && (fileIds.includes(cur) || (curItem && folderOnly.includes(curItem.folder_id)))) {
    d.reloadDetail(cur)
    d.refreshCatalog()
  }
}
