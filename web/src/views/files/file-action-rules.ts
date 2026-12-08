// 文件目录整理操作的规则（useFileActions 用）：选中的是什么、移动和删除对话框写什么、多选时哪些不能做、
// 分批删除出错后剩下什么、上传队列的结果怎么说。都是纯函数，提示和请求在 useFileActions 里。
//
// 多选只能批量移动、删除文件；文件夹一次只操作一个；文件夹和文件混在一起时不提供移动、删除（提示分开选）。

import type { FileEntry, SubfolderEntry } from '@/api/types'
import type { Entry } from '@/components/files/entries'

/** 选中的是什么：folders 是只选了几个文件夹（文件夹一次只能操作一个），mixed 是文件夹和文件混选。 */
export type SelectionKind = 'none' | 'file' | 'files' | 'folder' | 'folders' | 'mixed'

export function selectionKind(fileCount: number, folderCount: number): SelectionKind {
  if (fileCount + folderCount === 0) return 'none'
  if (folderCount === 0) return fileCount === 1 ? 'file' : 'files'
  if (fileCount === 0) return folderCount === 1 ? 'folder' : 'folders'
  return 'mixed'
}

/** 条目里的子文件夹（顺序不变）。 */
export function foldersOf(entries: Entry[]): SubfolderEntry[] {
  return entries.filter((e): e is Extract<Entry, { kind: 'folder' }> => e.kind === 'folder').map((e) => e.folder)
}

export interface MovePlan {
  what: 'files' | 'folder'
  files: FileEntry[]
  folder: SubfolderEntry | null
  title: string
  /** 不能移进去的子树（文件夹不能移进它自己和它下面的子文件夹）。 */
  exclude: { path_code: string }[]
  disabledIds: string[]
}

/** 移动对话框要显示什么；多个文件夹、混选时不能移，返回提示（string）。没选东西时 null。 */
export function movePlan(kind: SelectionKind, files: FileEntry[], folders: SubfolderEntry[], currentId: string): MovePlan | string | null {
  if (kind === 'file' || kind === 'files') {
    return {
      what: 'files',
      files: files.slice(),
      folder: null,
      title: files.length === 1 ? `把「${files[0]!.file_name}」移动到…` : `把 ${files.length} 个文件移动到…`,
      exclude: [],
      disabledIds: [currentId],
    }
  }
  if (kind === 'folder') {
    const f = folders[0]!
    return {
      what: 'folder',
      files: [],
      folder: f,
      title: `把文件夹「${f.folder_name}」移动到…`,
      // 移到现在的上级等于不动。
      exclude: [{ path_code: f.path_code }],
      disabledIds: [currentId],
    }
  }
  if (kind === 'folders') return '文件夹一次只能移动一个，请只选一个文件夹'
  if (kind === 'mixed') return '文件夹和文件要分开移动：文件可以多选一起移，文件夹一次移一个'
  return null
}

export interface DeletePlan {
  files: FileEntry[]
  folder: SubfolderEntry | null
  title: string
  description: string
}

/** 删除确认框要显示什么；多个文件夹、混选时不能删，返回提示（string）。没选东西时 null。 */
export function deletePlan(kind: SelectionKind, files: FileEntry[], folders: SubfolderEntry[]): DeletePlan | string | null {
  if (kind === 'file' || kind === 'files') {
    const list = files.slice()
    return {
      files: list,
      folder: null,
      title: list.length === 1 ? `删除「${list[0]!.file_name}」？` : `删除选中的 ${list.length} 个文件？`,
      description:
        '删除后文件从文件目录里消失，进行中的审核分配会取消，操作记进文件日志。已归档的文件不能删除（已封存的文件夹要先解除封存）。',
    }
  }
  if (kind === 'folder') {
    const f = folders[0]!
    const parts = []
    if (f.folder_count) parts.push(`${f.folder_count} 个子文件夹`)
    if (f.file_count) parts.push(`${f.file_count} 个文件`)
    return {
      files: [],
      folder: f,
      title: `删除文件夹「${f.folder_name}」？`,
      description: `${
        parts.length ? `它里面的 ${parts.join('、')}（以及更深的各层）会一起删除。` : '这是一个空文件夹。'
      }子树里有已归档的文件时不能删除，要先到归类页撤销归档。`,
    }
  }
  if (kind === 'folders') return '文件夹一次只能删除一个，请只选一个文件夹'
  if (kind === 'mixed') return '文件夹和文件要分开删除：文件可以多选一起删，文件夹一次删一个'
  return null
}

/** 分批删除中途出错：前面 deleted 个已经删掉了，对话框里只剩没删的（再点"删除"不会因为它们 404）。 */
export function remainingAfterDelete(files: FileEntry[], deleted: number): { files: FileEntry[]; title: string } {
  const rest = files.slice(deleted)
  return { files: rest, title: `删除剩下的 ${rest.length} 个文件？` }
}

/** 选了文件、加入上传队列之后的提示（added 为 0 时 success 是 false）。 */
export function uploadResultText(
  res: { added: unknown[]; skipped: { reason: string }[] },
  folderName: string,
): { success: boolean; title: string; description?: string } {
  const skipped = res.skipped.length ? `；跳过 ${res.skipped.length} 个（${res.skipped[0]!.reason}${res.skipped.length > 1 ? ' 等' : ''}）` : ''
  if (res.added.length) {
    return { success: true, title: `已加入上传队列：${res.added.length} 个文件，传到「${folderName}」`, description: `上传进度在「扫描上传」页查看${skipped}` }
  }
  return { success: false, title: `没有加入上传队列的文件${skipped}` }
}
