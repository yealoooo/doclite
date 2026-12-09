<script setup lang="ts">
// 归类页的左栏"文件目录"（requirements 5.9"界面 /catalog"，Mockup v3.1 的左栏）：浏览文件目录、选文件夹拖到右边归档。
// 只读：整理（上传、删除、调顺序）在「文件目录」页做。要 files 或 scan 菜单（页面判断，没有时不挂这个组件）。
//
// 布局是 TreeSplit（和右栏一样）：顶上一行灰字"文件目录"、这一层的归档进度、收起 / 展开目录树、"在文件目录页打开"；下面
// 常驻的目录树、可拖动的分隔条、当前文件夹的路径（点一段跳上去），再下面是当前文件夹的内容。
// - 目录树（FolderTree，按需加载）+ 当前文件夹（地址栏 `?folder=`，没有时是根文件夹）：点树上的文件夹就打开它；换了文件夹
//   （地址栏、双击子文件夹）时树展开到它、滚到看得见。树上修改中的文件夹和含有它的文件夹（已加载的子文件夹里有修改中的）
//   带橙色的笔。
// - 打开的文件夹已归档时路径下面一条细横条（SealBanner thin：已封存、修改中）。
// - 子文件夹一行一个：名称，右边灰字——没归档的"n 页"、已归档的"节点名 件号"（已锁定带锁）、修改中的橙字；盒子显示
//   "n 个文件夹 · 已归档 n/m"（要它的子文件夹已经加载过）。单击选中、Ctrl/⌘ 加选、Shift 区间、Esc 取消、双击打开；选中的可以拖到
//   右边（drag.ts），也可以点中间的"归档 →"。只能选文件夹。
// - 文件（当前文件夹直接放的）用 FileGrid 的小格子显示（按顺序、可以双击看原图），不能选去归档、不能拖。
// - 实时：页面把 folders.changed、files.changed 转给 `onFoldersChanged`、`onFilesChanged`。
// 截图脚本用的属性：根 data-testid=folder-pane（data-folder-id、data-state）；路径 pane-crumb；树 pane-tree-box、收起按钮
// pane-tree-toggle；子文件夹行 pane-folder（data-folder-id、data-selected、data-archive）；文件区 pane-files。
import { ExternalLinkIcon, LoaderCircleIcon, LockIcon, PencilLineIcon } from '@lucide/vue'
import { computed, watch } from 'vue'
import { toast } from 'vue-sonner'

import { probeFolder } from '@/api/folders'
import { isApiError } from '@/api/http'
import type { FileEntry, FolderArchive, SubfolderEntry } from '@/api/types'
import ErrorState from '@/components/app/ErrorState.vue'
import SealBanner from '@/components/catalog/SealBanner.vue'
import FolderGlyph from '@/components/files/FolderGlyph.vue'
import FolderTree from '@/components/files/FolderTree.vue'
import { useFolderBrowser } from '@/composables/useFolderBrowser'
import { useFolderTree } from '@/composables/useFolderTree'
import { useSelection } from '@/composables/useSelection'
import { Button } from '@/components/ui/button'
import { itemShortLabel, treeFolderModifying } from '@/lib/catalog'
import { useImageInfoStore } from '@/stores/image-info'
import { type Entry, fileKey, folderKey } from '@/components/files/entries'
import FileGrid from '@/components/files/FileGrid.vue'

import { FOLDERS_MIME, folderDrag, setDragLabel } from './drag'
import PathCrumbs from './PathCrumbs.vue'
import TreeSplit from './TreeSplit.vue'

const props = defineProps<{
  projectId: string
  rootFolderId: string
  projectName: string
  /** 地址栏的 `?folder=`（null 是根文件夹）。 */
  folderId: string | null
  itemNoWidth: number
  /** 有 files 菜单（横条上"去文件目录修改"）。 */
  canFiles: boolean
}>()

const emit = defineEmits<{
  'update:folderId': [id: string | null]
  /** 选中的子文件夹变了。 */
  selection: [folders: SubfolderEntry[]]
  unseal: [archive: FolderArchive]
  reseal: [archive: FolderArchive]
  openFiles: [folderId: string]
  openViewer: [files: FileEntry[], fileId: string]
}>()

const images = useImageInfoStore()
const tree = useFolderTree()

const browser = useFolderBrowser({
  tree,
  rootId: () => props.rootFolderId,
  fetchFolder: (id) => probeFolder(id, ['not_found', 'forbidden']),
  onSwitch() {
    selection.clear()
    fileSelection.clear()
  },
  accept(detail) {
    if (detail.project_id === props.projectId) return true
    if (!leaveMissing(detail.id)) throw new Error('不在这个项目里')
    return false
  },
  onOpenFailed(e, id) {
    if (!(isApiError(e, 'not_found') || isApiError(e, 'forbidden'))) return false
    return leaveMissing(id)
  },
  onGone(parent) {
    toast.info('左边的文件夹已被删除，已回到上一级')
    go(parent)
  },
})
const { folder, children, state, error: loadError, crumbs } = browser

/** 文件夹不存在、进不了、不在这个项目里：回到根文件夹（已经在根上时返回 false，显示错误）。 */
function leaveMissing(id: string): boolean {
  if (id === props.rootFolderId) return false
  toast.info('左边的文件夹不存在或已被删除，已回到根文件夹')
  emit('update:folderId', null)
  return true
}

const currentId = computed(() => props.folderId ?? props.rootFolderId)
const subfolders = computed(() => children.value?.folders ?? [])
const files = computed(() => (children.value?.files ?? []).filter((f) => !images.isMissing(f.file_id)))

const selection = useSelection(() => subfolders.value.map((f) => f.id))
watch(subfolders, () => selection.prune())
const selectedFolders = computed(() => subfolders.value.filter((f) => selection.isSelected(f.id)))
watch(selectedFolders, (list) => emit('selection', list))

const fileEntries = computed<Entry[]>(() => files.value.map((file) => ({ kind: 'file', key: fileKey(file.file_id), file })))
const fileSelection = useSelection(() => fileEntries.value.map((e) => e.key))

watch(
  () => props.projectId,
  () => {
    tree.reset({ id: props.rootFolderId, folder_name: props.projectName })
    browser.reset()
  },
  { immediate: true },
)

watch(currentId, (id) => void browser.open(id), { immediate: true })

function go(id: string | null) {
  emit('update:folderId', id && id !== props.rootFolderId ? id : null)
}

function archiveTitle(a: FolderArchive): string {
  const where = [...a.category_names, a.archive_no ?? `第 ${a.item_no} 件`].join(' / ')
  if (a.source_status === 'modifying') return `修改中：将重新归档到 ${where}${a.title ? `「${a.title}」` : ''}`
  return `已归档为 ${where}${a.title ? `「${a.title}」` : ''}（${a.locked ? '已锁定' : '未锁定'}），已封存`
}

// ---------- 归档状态 ----------

/** 子文件夹（盒子）的子文件夹已经加载过时：已归档几个、修改中几个。 */
function boxSummary(id: string): { done: number; total: number; modifying: number } | null {
  const node = tree.nodes.get(id)
  const kids = node ? tree.childrenOf(node) : undefined
  if (!kids?.length) return null
  const items = kids.filter((k) => k.archive || k.folder_count === 0)
  if (!items.length) return null
  return {
    done: items.filter((k) => !!k.archive).length,
    total: items.length,
    modifying: kids.filter((k) => k.archive?.source_status === 'modifying').length,
  }
}

/** 当前文件夹（盒子）的子文件夹归档了几个（只算能成为一件的：已归档的和没有下级文件夹的）。 */
const currentSummary = computed(() => {
  const list = subfolders.value.filter((f) => f.archive || f.folder_count === 0)
  if (!list.length) return null
  return {
    done: list.filter((f) => !!f.archive).length,
    total: list.length,
    modifying: list.filter((f) => f.archive?.source_status === 'modifying').length,
  }
})

// ---------- 选择和拖动 ----------

function onRowClick(f: SubfolderEntry, ev: MouseEvent) {
  selection.click(f.id, { ctrl: ev.ctrlKey || ev.metaKey, shift: ev.shiftKey })
}

function onKeydown(ev: KeyboardEvent) {
  if (ev.key === 'Escape') selection.clear()
  else if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 'a') {
    ev.preventDefault()
    selection.selectAll()
  }
}

function onDragStart(f: SubfolderEntry, ev: DragEvent) {
  if (!selection.isSelected(f.id)) selection.set([f.id])
  const list = selectedFolders.value.length ? selectedFolders.value : [f]
  folderDrag.value = { ids: list.map((x) => x.id), names: list.map((x) => x.folder_name) }
  const dt = ev.dataTransfer
  if (dt) {
    dt.effectAllowed = 'copy'
    dt.setData(FOLDERS_MIME, list.map((x) => x.id).join(','))
    dt.setData('text/plain', list.map((x) => x.folder_name).join('\n'))
  }
  setDragLabel(ev, list.length === 1 ? `「${list[0]!.folder_name}」` : `${list.length} 个文件夹`)
}

function onDragEnd() {
  folderDrag.value = null
}

function onFileOpen(entry: Entry) {
  if (entry.kind === 'file') emit('openViewer', files.value, entry.file.file_id)
}

// ---------- 给页面用 ----------

/** folders.changed：树上已加载的、当前文件夹的列表、面包屑。`ids` 为 null 时不知道范围，全部刷新。 */
function onFoldersChanged(ids: Set<string> | null) {
  browser.applyChanges(ids)
}

/** files.changed：当前文件夹里的文件变了就重取列表（页数、文件）。 */
function onFilesChanged(folderIds: Set<string> | null) {
  const cur = folder.value
  if (!cur) return
  if (!folderIds || folderIds.has(cur.id) || subfolders.value.some((f) => folderIds.has(f.id))) void browser.reload()
}

function refresh() {
  void tree.refreshShown(folder.value?.id)
  void browser.reload()
  void browser.reloadCrumb()
}

defineExpose({
  onFoldersChanged,
  onFilesChanged,
  refresh,
  clearSelection: () => selection.clear(),
  /** 当前文件夹（横条、"去文件目录修改"用）。 */
  current: () => folder.value,
})

const folderKeyOf = folderKey

/** 路径：根 → 当前（还没取到时是项目名）。 */
const pathItems = computed(() =>
  crumbs.value.length ? crumbs.value.map((c) => ({ id: c.id, name: c.folder_name })) : [{ id: props.rootFolderId, name: props.projectName }],
)
</script>

<template>
  <TreeSplit
    name="pane"
    label="文件目录"
    :selected-key="folder?.id ?? null"
    selected-selector="[data-selected-folder]"
    data-testid="folder-pane"
    :data-folder-id="folder?.id"
    :data-state="state"
  >
    <template #header>
      <span class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
        <template v-if="subfolders.length">
          <span v-if="currentSummary" data-testid="pane-summary">已归档 {{ currentSummary.done }}/{{ currentSummary.total }}</span>
          <span v-if="currentSummary?.modifying" class="text-warn">修改中 {{ currentSummary.modifying }}</span>
        </template>
        <span v-else-if="folder && children">{{ files.length }} 页</span>
      </span>
    </template>
    <template #actions>
      <Button
        v-if="props.canFiles && folder"
        variant="ghost"
        size="icon-sm"
        title="在「文件目录」页打开这个文件夹"
        aria-label="在文件目录页打开"
        data-testid="pane-open-files"
        @click="emit('openFiles', folder.id)"
      ><ExternalLinkIcon /></Button>
    </template>
    <template #tree>
      <FolderTree :tree="tree" :selected-id="folder?.id ?? currentId" @select="go">
        <template #suffix="{ folder: f }">
          <span v-if="treeFolderModifying(f, tree.childrenOf(f))" class="flex shrink-0 text-warn" title="里面有修改中的文件夹（改完要重新归档）" data-testid="tree-modifying-dot"><PencilLineIcon class="size-3" aria-hidden="true" /><span class="sr-only">修改中</span></span>
        </template>
      </FolderTree>
    </template>
    <template #path>
      <PathCrumbs :items="pathItems" data-testid="pane-crumb" @select="go" />
    </template>

    <SealBanner
      v-if="folder?.archive"
      thin
      :archive="folder.archive"
      where="catalog"
      can-catalog
      :can-files="props.canFiles"
      :item-no-width="props.itemNoWidth"
      @unseal="folder?.archive && emit('unseal', folder.archive)"
      @reseal="folder?.archive && emit('reseal', folder.archive)"
      @open-files="folder && emit('openFiles', folder.id)"
    />

    <ErrorState v-if="state === 'error' && !children" class="flex-1" :message="loadError" @retry="browser.open(currentId)" />
    <div v-else-if="!children" class="flex flex-1 items-center justify-center gap-2 text-xs text-muted-foreground">
      <LoaderCircleIcon class="size-3.5 animate-spin" />正在加载…
    </div>
    <div v-else-if="!subfolders.length && !files.length" class="flex flex-1 items-center justify-center text-xs text-muted-foreground" data-testid="pane-empty">
      文件夹是空的
    </div>
    <template v-else>
      <div
        v-if="subfolders.length"
        class="min-h-0 overflow-y-auto outline-none"
        :class="files.length ? 'max-h-[55%] shrink-0' : 'flex-1'"
        tabindex="0"
        data-testid="pane-folders"
        @keydown="onKeydown"
        @click.self="selection.clear()"
      >
        <div
          v-for="f in subfolders"
          :key="f.id"
          class="ui-row cursor-default px-4 select-none"
          :class="selection.isSelected(f.id) ? 'pick **:text-white!' : 'hover:bg-muted'"
          draggable="true"
          data-testid="pane-folder"
          :data-key="folderKeyOf(f.id)"
          :data-folder-id="f.id"
          :data-selected="selection.isSelected(f.id) ? 'true' : undefined"
          :data-archive="f.archive ? f.archive.source_status : f.folder_count ? 'box' : 'none'"
          @click="onRowClick(f, $event)"
          @dblclick="go(f.id)"
          @dragstart="onDragStart(f, $event)"
          @dragend="onDragEnd"
        >
          <FolderGlyph class="size-4 shrink-0" />
          <span class="min-w-0 flex-1 truncate font-medium text-foreground" :title="f.remark ? `${f.folder_name}（${f.remark}）` : f.folder_name">{{ f.folder_name }}</span>
          <span class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
            <template v-if="f.archive">
              <span v-if="f.archive.source_status === 'modifying'" class="text-warn" :title="archiveTitle(f.archive)">修改中 · {{ itemShortLabel(f.archive, props.itemNoWidth) }}</span>
              <template v-else>
                <span :title="archiveTitle(f.archive)">{{ itemShortLabel(f.archive, props.itemNoWidth) }}</span>
                <LockIcon v-if="f.archive.locked" class="size-3.5" aria-label="已锁定" />
              </template>
            </template>
            <template v-else-if="f.folder_count">
              <span>{{ f.folder_count }} 个文件夹</span>
              <template v-for="s in [boxSummary(f.id)]" :key="s ? 'sum' : 'none'">
                <span v-if="s">· 已归档 {{ s.done }}/{{ s.total }}</span>
                <span v-if="s?.modifying" class="text-warn">修改中 {{ s.modifying }}</span>
              </template>
            </template>
            <span v-else>{{ f.file_count }} 页</span>
          </span>
        </div>
      </div>
      <div v-if="files.length" class="flex min-h-0 flex-1 flex-col" data-testid="pane-files">
        <FileGrid
          :entries="fileEntries"
          view="icons"
          dense
          :selection="fileSelection"
          visible-owner="catalog-pane"
          @open="onFileOpen"
        />
      </div>
    </template>
  </TreeSplit>
</template>
