// 归类页（CatalogView）收到一批事件（collectCatalogEvents 合成的，不是整体重拉）之后要刷新什么。组件按结果去取。
//
// - 打开的件所在节点或它的祖先变了（树上的节点、只有节点变了的事件）：先重取详情（路径可能变了）；
// - 列表：当前节点的件变了、当前节点在某个变了的子树里、列表里有件变了、列表里有件的来源文件夹变了、有不知道是哪些
//   文件的文件事件而列表里有带页的件：重取；只有文件事件（知道文件）时，列表里有件来自这些文件夹才去查这些文件在哪些
//   件（"n 待审"）；
// - 详情：当前节点在变了的子树里、打开的件变了、它的页变了（或不知道是哪些文件）、它的来源文件夹变了；
// - "修改中 n 件"：解除封存、重新归档、撤销归档都发 folders.changed 和 catalog.changed，有其中一个就重取；
// - 左栏：folders.changed、files.changed 各自按文件夹通知（null：不知道是哪些）。

import type { ArchiveItem, ArchiveItemSummary } from '@/api/types'
import { type CatalogChanges, knownFileFolders, knownStructureFolders } from '@/lib/project-events'

/** 页面现在的样子（只读）。 */
export interface CatalogViewState {
  /** 当前节点（地址栏的 category）。 */
  category: string | null
  /** 打开的件（地址栏的 item）。 */
  item: string | null
  /** 打开的件的详情（取到了时）。 */
  detail: (Pick<ArchiveItem, 'category_id' | 'source_folder_id'> & { pages: readonly { file_id: string }[] }) | null
  /** 件列表。 */
  rows: readonly Pick<ArchiveItemSummary, 'id' | 'source_folder_id' | 'page_count'>[]
  /** 树上节点的祖先（不含根和自己）。 */
  ancestorsOf(id: string): string[]
  /** id 在 root 的子树里（含自己）；树上不知道时为 null。 */
  isUnder(id: string, root: string): boolean | null
}

export interface CatalogRefreshPlan {
  /** 打开的件的路径可能变了：先重取详情（之后不再因为别的原因重取）。 */
  detailForPath: boolean
  /** 打开的件的内容可能变了：重取详情（detailForPath 时为 false）。 */
  detail: boolean
  /** 件列表：reload 重取；placements 先查这些文件在不在列表的件里；null 不动。 */
  list: 'reload' | 'placements' | null
  /** 树按节点刷新（有 catalog.changed）。 */
  tree: boolean
  /** 重取"修改中 n 件"。 */
  modifying: boolean
  /** 左栏：folders.changed 的文件夹（undefined：没有这种事件；null：不知道是哪些）。 */
  paneFolders: Set<string> | null | undefined
  /** 左栏：files.changed 的文件夹（同上）。 */
  paneFiles: Set<string> | null | undefined
}

export function planCatalogRefresh(c: CatalogChanges, v: CatalogViewState): CatalogRefreshPlan {
  const own = v.detail?.category_id ?? null
  const detailForPath =
    !!own && !!v.item && (v.ancestorsOf(own).some((a) => c.categories.has(a)) || c.structureCategories.has(own))

  const folderIds = knownStructureFolders(c)
  const fileFolders = knownFileFolders(c)
  const fileEvents = c.files.size > 0 || c.filesWithoutIds
  const cur = v.category
  let listAffected = false
  let detailAffected = false
  if (cur) {
    if (c.itemCategories.has(cur)) listAffected = true
    if (v.rows.some((i) => c.items.has(i.id))) listAffected = true
    for (const root of c.subtrees) {
      if (root === cur || v.isUnder(cur, root) === true) {
        listAffected = true
        detailAffected = true
      }
    }
    if (c.structure && (!folderIds || v.rows.some((i) => folderIds.has(i.source_folder_id)))) listAffected = true
    if (c.filesWithoutIds && v.rows.some((i) => i.page_count > 0)) listAffected = true
  }
  if (v.item && c.items.has(v.item)) detailAffected = true
  if (v.item && v.detail) {
    const pages = new Set(v.detail.pages.map((p) => p.file_id))
    if (c.filesWithoutIds || [...c.files].some((f) => pages.has(f))) detailAffected = true
    // 来源文件夹改名、移动：路径显示变了。
    if (c.structure && (!folderIds || folderIds.has(v.detail.source_folder_id))) detailAffected = true
  }

  let list: CatalogRefreshPlan['list'] = null
  if (listAffected) list = 'reload'
  // 件的文件都在它的来源文件夹里：事件带了文件夹时，只在列表里有件来自这些文件夹时才去查。
  else if (cur && c.files.size && v.rows.some((i) => i.page_count > 0 && (!fileFolders || fileFolders.has(i.source_folder_id))))
    list = 'placements'

  return {
    detailForPath,
    detail: detailAffected && !detailForPath,
    list,
    tree: c.catalog,
    modifying: c.catalog || c.structure,
    paneFolders: c.structure ? folderIds : undefined,
    paneFiles: fileEvents ? fileFolders : undefined,
  }
}
