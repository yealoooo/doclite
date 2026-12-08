// 文件目录页的整理操作：新建、改名、改备注、移动、复制、删除、下载原图、上传。
// 对话框的开关状态放在这里，组件在 FilesView 的模板里。操作成功后调 `afterChange(受影响的文件夹)` 立即刷新
// （SSE 的事件随后也会到，去抖后再刷新一次，结果一样）。
//
// - 多选：只能批量移动、删除文件（`POST /api/folder-files:move`、`:delete`，每次最多 500 个，超过分几次）；
//   文件夹一次只操作一个；文件夹和文件混在一起时不提供移动、删除（规则在 file-action-rules.ts）。
// - 复制：Ctrl/⌘+C 把选中的文件复制到当前文件夹（逐个 `POST /api/folder-files/{id}/copy`，名字自动加 (1)）。
// - 下载原图：lib/original.ts（客户端里用系统浏览器打开）。
// - 上传：只在客户端里，调 `pick_and_enqueue_upload`（系统对话框选文件，交给上传队列）；浏览器里提示"请在客户端中使用"。

import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import { copyFolderFile, deleteFolderFile, deleteFolderFiles, MAX_BULK_IDS, moveFolderFiles } from '@/api/folder-files'
import { deleteFolder, updateFolder } from '@/api/folders'
import { ApiError, HANDLE_ALL, isApiError } from '@/api/http'
import type { FileEntry, FolderArchivedDetails, FolderItem, SubfolderEntry } from '@/api/types'
import type { PickedFolder } from '@/components/files/FolderPicker.vue'
import type { Selection } from '@/composables/useSelection'
import { CLIENT_TOO_OLD, isShell, SHELL_ONLY, shellHas } from '@/lib/client'
import { currentOriginalUrl, openOriginal } from '@/lib/original'
import { shellErrorMessage } from '@/lib/shell'
import { pickAndEnqueueUpload, type PickMode } from '@/lib/shell-upload'
import { useSessionStore } from '@/stores/session'

import { type Entry, fileKey } from '@/components/files/entries'
import { chunk } from '@/lib/utils'

import { deletePlan, foldersOf, movePlan, remainingAfterDelete, selectionKind, uploadResultText } from './file-action-rules'
import { type FileOpContext, fileOpError } from './file-op-errors'
import { filesOf } from './files-view-rules'
import type { EditableFolder } from './FolderFormDialog.vue'

interface Options {
  folder: () => FolderItem | null
  selected: () => Entry[]
  selection: Selection
  /** 操作成功后：刷新这些文件夹（列表和树）。 */
  afterChange: (folderIds: string[]) => void
  /** 进入一个文件夹。 */
  navigate: (folderId: string) => void
  /** 看一个文件的原图。 */
  viewOriginal: (entry: Entry) => void
}

export function useFileActions(opts: Options) {
  const router = useRouter()
  const session = useSessionStore()

  /**
   * 操作失败的提示。409 `folder_archived`（碰到了封存的文件夹）给 server 的说明（写明是哪个文件夹、归档成了哪一件、
   * 怎么办），有 catalog 菜单时带"去归类页查看"（打开那一件），没有时说明请归类员解除封存。
   */
  function showError(e: unknown, ctx: FileOpContext) {
    if (isApiError(e, 'folder_archived')) {
      const d = (e as ApiError).details as FolderArchivedDetails | undefined
      const canCatalog = session.menuCodes.has('catalog')
      toast.error((e as ApiError).message, {
        description: canCatalog ? '已封存的文件夹要先解除封存才能修改（重扫、改备注不受影响）' : '已封存的文件夹要先由归类员解除封存才能修改',
        action:
          canCatalog && d?.item_id
            ? {
                label: '去归类页查看',
                onClick: () =>
                  void router.push({ path: '/catalog', query: { folder: d.folder_id, category: d.category_id, item: d.item_id } }),
              }
            : undefined,
        duration: 10000,
      })
      return
    }
    const r = fileOpError(e, ctx)
    toast.error(r.title, { description: r.detail })
  }

  const files = computed(() => filesOf(opts.selected()))
  const folders = computed(() => foldersOf(opts.selected()))
  const kind = computed(() => selectionKind(files.value.length, folders.value.length))

  // ---------- 对话框状态 ----------

  const folderForm = reactive<{
    open: boolean
    parent: { id: string; folder_name: string } | null
    folder: EditableFolder | null
    focus: 'name' | 'remark'
  }>({ open: false, parent: null, folder: null, focus: 'name' })

  const rename = reactive<{ open: boolean; file: FileEntry | null }>({ open: false, file: null })

  const move = reactive<{
    open: boolean
    /** 移动的是选中的文件，还是一个文件夹。 */
    what: 'files' | 'folder'
    files: FileEntry[]
    folder: SubfolderEntry | null
    title: string
    exclude: { path_code: string }[]
    disabledIds: string[]
  }>({ open: false, what: 'files', files: [], folder: null, title: '', exclude: [], disabledIds: [] })

  const remove = reactive<{
    open: boolean
    loading: boolean
    title: string
    description: string
    files: FileEntry[]
    folder: SubfolderEntry | null
  }>({ open: false, loading: false, title: '', description: '', files: [], folder: null })

  // ---------- 新建、改名、改备注 ----------

  function newFolder() {
    const cur = opts.folder()
    if (!cur) return
    Object.assign(folderForm, { open: true, parent: { id: cur.id, folder_name: cur.folder_name }, folder: null, focus: 'name' })
  }

  function editFolder(f: SubfolderEntry, focus: 'name' | 'remark' = 'name') {
    Object.assign(folderForm, {
      open: true,
      parent: null,
      folder: { id: f.id, folder_name: f.folder_name, remark: f.remark, isRoot: false, sealed: f.archive?.source_status === 'sealed' },
      focus,
    })
  }

  function editCurrentFolder() {
    const cur = opts.folder()
    if (!cur) return
    Object.assign(folderForm, {
      open: true,
      parent: null,
      folder: {
        id: cur.id,
        folder_name: cur.folder_name,
        remark: cur.remark,
        isRoot: cur.parent_id === null,
        sealed: cur.archive?.source_status === 'sealed',
      },
      focus: cur.parent_id === null ? 'remark' : 'name',
    })
  }

  function onFolderSaved(saved: FolderItem, created: boolean) {
    const cur = opts.folder()
    if (created) toast.success(`已新建文件夹「${saved.folder_name}」`)
    const ids = [saved.id]
    if (saved.parent_id) ids.push(saved.parent_id)
    if (cur) ids.push(cur.id)
    opts.afterChange(ids)
  }

  function renameSelected() {
    if (kind.value === 'file') {
      rename.file = files.value[0]!
      rename.open = true
    } else if (kind.value === 'folder') {
      editFolder(folders.value[0]!, 'name')
    }
  }

  function onFileRenamed() {
    const cur = opts.folder()
    if (cur) opts.afterChange([cur.id])
  }

  // ---------- 移动 ----------

  function moveSelected() {
    const cur = opts.folder()
    if (!cur) return
    const plan = movePlan(kind.value, files.value, folders.value, cur.id)
    if (typeof plan === 'string') toast.info(plan)
    else if (plan) Object.assign(move, { open: true, ...plan })
  }

  async function onMoveTarget(target: PickedFolder) {
    const cur = opts.folder()
    if (!cur) return
    if (move.what === 'folder' && move.folder) {
      const f = move.folder
      try {
        await updateFolder(f.id, { parent_id: target.id }, HANDLE_ALL)
        toast.success(`已把文件夹「${f.folder_name}」移动到 ${target.path}`)
        opts.selection.clear()
        opts.afterChange([cur.id, target.id, f.id])
      } catch (e) {
        showError(e, { kind: 'folder' })
        opts.afterChange([cur.id])
      }
      return
    }
    const list = move.files
    let moved = 0
    let renamed = 0
    try {
      for (const part of chunk(list, MAX_BULK_IDS)) {
        const res = await moveFolderFiles(
          part.map((f) => f.folder_file_id),
          target.id,
          HANDLE_ALL,
        )
        moved += res.items.filter((i) => i.moved).length
        renamed += res.items.filter((i) => i.renamed).length
      }
      toast.success(`已移动 ${moved} 个文件到 ${target.path}`, {
        description: renamed ? `其中 ${renamed} 个和目标里的文件重名，已自动改名（加 (1)、(2)…）` : undefined,
      })
      opts.selection.clear()
    } catch (e) {
      showError(e, { kind: list.length > 1 ? 'files' : 'file' })
      if (moved) toast.info(`前面已移动 ${moved} 个文件（每批最多 ${MAX_BULK_IDS} 个，出错的那一批没有移动）`)
    } finally {
      opts.afterChange([cur.id, target.id])
    }
  }

  // ---------- 复制 ----------

  /** 正在复制（按住 Ctrl/⌘+C 或连按时不重复复制）。 */
  const copying = ref(false)

  async function copySelected() {
    const cur = opts.folder()
    if (!cur || copying.value) return
    if (kind.value !== 'file' && kind.value !== 'files') {
      if (kind.value !== 'none') toast.info('只能复制文件（复制到当前文件夹，名字自动加 (1)）')
      return
    }
    copying.value = true
    const list = files.value.slice()
    let done = 0
    const names: string[] = []
    try {
      for (const f of list) {
        const res = await copyFolderFile(f.folder_file_id, undefined, HANDLE_ALL)
        names.push(res.file_name)
        done++
      }
      toast.success(list.length === 1 ? `已复制为「${names[0]}」` : `已复制 ${done} 个文件到当前文件夹`, {
        description: '副本是新的文件（新的 file_id），需要单独审核和归档；不占用额外的存储空间。',
      })
    } catch (e) {
      showError(e, { kind: 'file' })
      if (done) toast.info(`前面已复制 ${done} 个`)
    } finally {
      copying.value = false
      opts.afterChange([cur.id])
    }
  }

  // ---------- 删除 ----------

  function deleteSelected() {
    const plan = deletePlan(kind.value, files.value, folders.value)
    if (typeof plan === 'string') toast.info(plan)
    else if (plan) Object.assign(remove, { open: true, loading: false, ...plan })
  }

  async function confirmDelete() {
    const cur = opts.folder()
    // 请求在途、对话框已关时不再提交（验收 END-02：重复提交第二次会报"文件已不存在"）。
    if (!cur || remove.loading || !remove.open) return
    remove.loading = true
    let deleted = 0
    try {
      if (remove.folder) {
        await deleteFolder(remove.folder.id, HANDLE_ALL)
        toast.success(`已删除文件夹「${remove.folder.folder_name}」`)
      } else if (remove.files.length === 1) {
        await deleteFolderFile(remove.files[0]!.folder_file_id, HANDLE_ALL)
        toast.success(`已删除「${remove.files[0]!.file_name}」`)
      } else {
        // 每批最多 500 个，一批是一个事务（有已归类的整批不删）。
        const total = remove.files.length
        for (const part of chunk(remove.files, MAX_BULK_IDS)) {
          await deleteFolderFiles(
            part.map((f) => f.folder_file_id),
            HANDLE_ALL,
          )
          deleted += part.length
        }
        toast.success(`已删除 ${total} 个文件`)
      }
      opts.selection.clear()
      remove.open = false
    } catch (e) {
      showError(e, { kind: remove.folder ? 'folder' : remove.files.length > 1 ? 'files' : 'file' })
      if (deleted) {
        // 前面几批已经删掉了：对话框里只剩没删的。
        toast.info(`前面已删除 ${deleted} 个文件（每批最多 ${MAX_BULK_IDS} 个，出错的那一批没有删除）`)
        Object.assign(remove, remainingAfterDelete(remove.files, deleted))
        opts.selection.set(remove.files.map((f) => fileKey(f.file_id)))
      }
    } finally {
      remove.loading = false
      opts.afterChange([cur.id])
    }
  }

  // ---------- 打开、快照、下载原图 ----------

  /** 双击、右键"打开"：文件夹进入；文件看原图（详情栏默认收着，只选中它看不出变化）。 */
  function openEntry(entry: Entry) {
    if (entry.kind === 'folder') opts.navigate(entry.folder.id)
    else opts.viewOriginal(entry)
  }

  async function downloadOriginal() {
    if (kind.value !== 'file') return
    await openOriginal(await currentOriginalUrl(files.value[0]!.file_id))
  }

  // ---------- 上传 ----------

  /** 用系统对话框选，加入壳的上传队列（能力 upload）。浏览器里、客户端没有这项能力时只提示。 */
  function startUpload(mode: PickMode) {
    const cur = opts.folder()
    if (!cur) return
    if (shellHas('upload')) void shellUpload(cur, mode)
    else toast.info(isShell() ? CLIENT_TOO_OLD : SHELL_ONLY)
  }

  async function shellUpload(cur: FolderItem, mode: PickMode) {
    try {
      const res = await pickAndEnqueueUpload(cur.id, mode)
      if (res.cancelled) return
      const t = uploadResultText(res, cur.folder_name)
      if (t.success) {
        toast.success(t.title, { description: t.description, action: { label: '查看', onClick: () => void router.push('/scan') } })
      } else {
        toast.info(t.title)
      }
    } catch (e) {
      toast.error(`加入上传队列失败：${shellErrorMessage(e)}`)
    }
  }

  return {
    kind,
    files,
    folders,
    folderForm,
    rename,
    move,
    remove,
    newFolder,
    editFolder,
    editCurrentFolder,
    onFolderSaved,
    renameSelected,
    onFileRenamed,
    moveSelected,
    onMoveTarget,
    copySelected,
    copying,
    deleteSelected,
    confirmDelete,
    openEntry,
    downloadOriginal,
    startUpload,
  }
}
