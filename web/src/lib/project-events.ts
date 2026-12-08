// 实时事件（`GET /api/projects/{pid}/stream`）攒成一批后要刷新什么：各页面收到事件先存起来（useEventBatch 去抖），
// 到时候用 collectEvents 合成一份 ProjectChanges，再按自己的规则刷新（哪些算整体重拉、看不看归类事件由页面决定）。
//
//   const queued: ProjectEvent[] = []
//   function onEvent(e) { if (RELEVANT.has(e.type)) { queued.push(e); batch.schedule() } }
//   onOpen: 重连 → queued.push(RESYNC)
//   async function applyEvents() { const c = collectEvents(queued.splice(0)); … }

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
  /** 有 `folders.changed`（文件夹结构变了）。 */
  structure: boolean
  /** `folders.changed` 的 folder_ids。 */
  structureFolders: Set<string>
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
    structure: false,
    structureFolders: new Set(),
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
        if (!e.file_ids?.length) e.folder_ids?.forEach((id) => c.folderOnly.add(id))
        if (!e.folder_ids?.length) c.filesWithoutFolders = true
        break
      case 'folders.changed':
        c.structure = true
        e.folder_ids?.forEach((id) => c.structureFolders.add(id))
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
