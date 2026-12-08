// 实时事件（`GET /api/projects/{pid}/stream`）攒成一批后要刷新什么：各页面收到事件先存起来（useEventBatch 去抖），
// 到时候用 collectEvents 合成一份 ProjectChanges，再按自己的规则刷新（哪些算整体重拉、看不看归类事件由页面决定）。
//
//   const queued: ProjectEvent[] = []
//   function onEvent(e) { if (RELEVANT.has(e.type)) { queued.push(e); batch.schedule() } }
//   onOpen: 重连 → queued.push(RESYNC)
//   async function applyEvents() { const c = collectEvents(queued.splice(0)); … }
//
// 归类页要分得更细（catalog.changed 的节点、件、子树），用 collectCatalogEvents。

import type { ProjectEvent } from '@/api/types'

/** 一批事件合起来的样子。 */
export interface ProjectChanges {
  /** 有 `resync`（或页面自己补的 RESYNC：断线重连）：整体重拉。 */
  full: boolean
  /** `files.changed` 的 file_ids。 */
  files: Set<string>
  /** `files.changed` 的 folder_ids。 */
  fileFolders: Set<string>
  /** 没带 file_ids 的 `files.changed`（一次超过 500 个文件）的 folder_ids。 */
  folderOnly: Set<string>
  /** 有没带 folder_ids 的 `files.changed`（不知道是哪些文件夹）。 */
  filesWithoutFolders: boolean
  /** 有没带 file_ids 的 `files.changed`（不知道是哪些文件）。 */
  filesWithoutIds: boolean
  /** 有 `folders.changed`（文件夹结构变了）。 */
  structure: boolean
  /** `folders.changed` 的 folder_ids。 */
  structureFolders: Set<string>
  /** 有没带 folder_ids 的 `folders.changed`（不知道是哪些文件夹）。 */
  structureWithoutFolders: boolean
  /** 有 `catalog.changed`。 */
  catalog: boolean
}

/** 页面要整体重拉时自己补的一条（断线重连：断开期间的事件不会补发）。 */
export const RESYNC: ProjectEvent = { type: 'resync', project_id: '' }

export function collectEvents(events: Iterable<ProjectEvent>): ProjectChanges {
  const c: ProjectChanges = {
    full: false,
    files: new Set(),
    fileFolders: new Set(),
    folderOnly: new Set(),
    filesWithoutFolders: false,
    filesWithoutIds: false,
    structure: false,
    structureFolders: new Set(),
    structureWithoutFolders: false,
    catalog: false,
  }
  for (const e of events) {
    switch (e.type) {
      case 'resync':
        c.full = true
        break
      case 'files.changed':
        e.file_ids?.forEach((id) => c.files.add(id))
        e.folder_ids?.forEach((id) => c.fileFolders.add(id))
        if (!e.file_ids?.length) {
          e.folder_ids?.forEach((id) => c.folderOnly.add(id))
          c.filesWithoutIds = true
        }
        if (!e.folder_ids?.length) c.filesWithoutFolders = true
        break
      case 'folders.changed':
        c.structure = true
        e.folder_ids?.forEach((id) => c.structureFolders.add(id))
        if (!e.folder_ids?.length) c.structureWithoutFolders = true
        break
      case 'catalog.changed':
        c.catalog = true
        break
    }
  }
  return c
}

/** 文件、文件夹事件涉及的文件夹合起来（列表、计数要重取的）。 */
export function touchedFolders(c: ProjectChanges): Set<string> {
  return new Set([...c.fileFolders, ...c.structureFolders])
}

/** `files.changed` 涉及的文件夹；有不知道文件夹的事件时为 null。 */
export function knownFileFolders(c: ProjectChanges): Set<string> | null {
  return c.filesWithoutFolders ? null : c.fileFolders
}

/** `folders.changed` 涉及的文件夹；有不知道文件夹的事件时为 null。 */
export function knownStructureFolders(c: ProjectChanges): Set<string> | null {
  return c.structureWithoutFolders ? null : c.structureFolders
}

/**
 * 归类页（CatalogView）的一批事件：在 ProjectChanges 之外把 `catalog.changed {category_ids?, item_ids?}` 按 item_ids 分开：
 * - item_ids 非空：这些件变了，category_ids 是它们所在的节点（这些节点的件列表要重取）；
 * - item_ids 是空数组：只有节点本身变了（改名、移动、改编码而档号没变）；
 * - 没带 item_ids（一次超过 500 件）：category_ids 当作子树的根，子树里的件都可能变了。
 */
export interface CatalogChanges extends ProjectChanges {
  /** 全部 `catalog.changed` 的 category_ids（树按节点刷新它们和祖先）。 */
  categories: Set<string>
  /** item_ids 非空的事件的 category_ids。 */
  itemCategories: Set<string>
  /** 非空的 item_ids。 */
  items: Set<string>
  /** 没带 item_ids 的事件的 category_ids（子树的根）。 */
  subtrees: Set<string>
  /** item_ids 为空或没带的事件的 category_ids（节点本身可能变了，打开的件的路径跟着变）。 */
  structureCategories: Set<string>
}

export function collectCatalogEvents(events: Iterable<ProjectEvent>): CatalogChanges {
  const list = [...events]
  const c: CatalogChanges = {
    ...collectEvents(list),
    categories: new Set(),
    itemCategories: new Set(),
    items: new Set(),
    subtrees: new Set(),
    structureCategories: new Set(),
  }
  for (const e of list) {
    if (e.type !== 'catalog.changed') continue
    const cats = e.category_ids ?? []
    cats.forEach((id) => c.categories.add(id))
    if (e.item_ids === undefined) cats.forEach((id) => c.subtrees.add(id))
    else if (e.item_ids.length) {
      e.item_ids.forEach((id) => c.items.add(id))
      cats.forEach((id) => c.itemCategories.add(id))
    }
    if (!e.item_ids?.length) cats.forEach((id) => c.structureCategories.add(id))
  }
  return c
}
