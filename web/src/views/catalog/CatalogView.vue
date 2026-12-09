<script setup lang="ts">
// 归类页 /catalog（requirements 5.9"界面 /catalog"，5.13 的布局；菜单码 catalog）：左边文件目录、右边归档目录，中间
// 一个"归档"按钮（这一页唯一的蓝色按钮）。只能整个文件夹归档。
//
// 两栏是同一个骨架（TreeSplit）：顶上一行（灰色小标题、统计、收起 / 展开目录树的按钮、操作），下面常驻一棵能展开、上下
// 滚动的树，一条可以上下拖动的分隔条（树默认占 40%，拖到最上面或点按钮就收起，按栏记在本机），分隔条下面是选中节点的
// 路径（点一段跳上去），再下面是选中节点的内容。
// - **左：文件目录**（FolderPane，要 files 或 scan 菜单，没有时写原因）：目录树（地址栏 `?folder=`）；当前文件夹的子文件夹
//   一行一个、右边灰字是归档状态；打开已归档的文件夹时路径下面一条细横条（已封存 / 修改中）。选中的文件夹拖到右边树上的
//   节点、件列表，或者点中间的"归档"（放到右边当前的节点），打开归档预览（ArchiveDialog）。右边的树收起时，拖着经过右栏
//   顶上一行或路径，树临时展开，拖完收回去。
// - **右：归档目录**：归类树（CategoryTree，点一个节点就切过去；树上右键和右上角的"…"菜单：新建、改名称编码类型、移动、
//   删除、重新生成档号、导出）+ 当前节点的件列表（ItemList：件号、题名、页数、锁；勾选后底部浮出选择栏，批量锁定）；双击
//   打开一件（ItemDetail，替换列表，"‹ 返回"回到列表）。根下直接放的件在树的最上面单列一行。
// - **解除封存**（components/catalog/UnsealDialog）、**重新归档**（ResealDialog，先给对比）从左栏横条、件详情、
//   "修改中 n 件"清单打开。
// - **不让人忘**：工具栏右边"修改中 n 件"（橙字；useModifying），点开列出件、文件夹、谁、原因（ModifyingDialog）。
// - 导出入口：节点（"…"菜单、右键）和件详情上的"导出"，带着范围跳到 /export；只有 export 菜单的人看得到。
// - **地址栏**：`?folder=<左栏的文件夹>&category=<节点>&item=<件>`。
// - 著录表单有未保存的修改时，换件、换节点、离开页面、在切换器里换项目都先确认（useDiscardConfirm）。著录设置改了不发
//   事件：进入页面、切换节点、写操作失败（4xx）时重取 catalog-settings。
// - **实时**（useProjectStream，去抖：最后一条事件后 300 ms、最多等 1 秒；同时最多跑一轮）：事件攒起来用
//   collectCatalogEvents 合成一批，planCatalogRefresh 决定刷新什么（规则写在 catalog-refresh.ts）；`resync`、断线重连
//   整体刷新。
import {
  ArrowRightIcon,
  ArrowRightLeftIcon,
  EllipsisIcon,
  FileOutputIcon,
  FolderPlusIcon,
  LoaderCircleIcon,
  PencilIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from '@lucide/vue'
import { useEventListener } from '@vueuse/core'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import { getCatalogPlacements, getCatalogSettings, lockArchiveItems, MAX_LOCK_ITEMS } from '@/api/catalog'
import { ApiError, errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import type {
  ArchiveItem,
  ArchiveResult,
  CatalogSettings,
  FileEntry,
  FolderArchive,
  ModifyingItem,
  MyProject,
  ProjectEvent,
  SubfolderEntry,
} from '@/api/types'
import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import ErrorState from '@/components/app/ErrorState.vue'
import CategoryPicker from '@/components/catalog/CategoryPicker.vue'
import CategoryTree from '@/components/catalog/CategoryTree.vue'
import UnsealDialog from '@/components/catalog/UnsealDialog.vue'
import { Button } from '@/components/ui/button'
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from '@/components/ui/context-menu'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import PageHeader from '@/components/app/PageHeader.vue'
import StreamStatus from '@/components/app/StreamStatus.vue'
import { useCategoryTree } from '@/composables/useCategoryTree'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { useSelection } from '@/composables/useSelection'
import { itemShortLabel, parseArchiveNoTemplate } from '@/lib/catalog'
import { newExportQuery } from '@/lib/export'
import { latestOnly } from '@/lib/latest-only'
import { collectCatalogEvents, RESYNC } from '@/lib/project-events'
import { useImageInfoStore } from '@/stores/image-info'
import { useProjectStore } from '@/stores/project'
import { useSessionStore } from '@/stores/session'
import { chunk } from '@/lib/utils'

import ArchiveDialog from './ArchiveDialog.vue'
import { planCatalogRefresh } from './catalog-refresh'
import {
  archiveTargetProblem,
  itemLabel as itemLabelOf,
  modifyingResealLabel,
  patchQuery,
  templateHint as templateHintOf,
  templateLabel as templateLabelOf,
} from './catalog-rules'
import CategoryFormDialog from './CategoryFormDialog.vue'
import { folderDrag, isFolderDrag } from './drag'
import FolderPane from './FolderPane.vue'
import ItemDetail from './ItemDetail.vue'
import ItemList from './ItemList.vue'
import { useCategoryOps } from './useCategoryOps'
import { useDiscardConfirm } from './useDiscardConfirm'
import { useItemList } from './useItemList'
import { useModifying } from './useModifying'
import ModifyingDialog from './ModifyingDialog.vue'
import PathCrumbs from './PathCrumbs.vue'
import ResealDialog from './ResealDialog.vue'
import TreeSplit from './TreeSplit.vue'

const OriginalViewerDialog = defineAsyncComponent(() => import('@/views/files/OriginalViewerDialog.vue'))

const project = useProjectStore()
const session = useSessionStore()
const images = useImageInfoStore()
const route = useRoute()
const router = useRouter()
const tree = useCategoryTree()

const categoryQuery = computed(() => (typeof route.query.category === 'string' ? route.query.category : null))
const itemQuery = computed(() => (typeof route.query.item === 'string' ? route.query.item : null))
/** 左栏的文件夹。 */
const folderQuery = computed(() => (typeof route.query.folder === 'string' ? route.query.folder : null))
/** 浏览文件目录（左栏用 children 接口）要 files 或 scan 菜单（内置归类员有 files）。 */
const canBrowse = computed(() => session.menuCodes.has('files') || session.menuCodes.has('scan'))
/** 能去「文件目录」页修改（files 菜单）。 */
const canFiles = computed(() => session.menuCodes.has('files'))
/** 导出入口：只有 export 菜单的人看得到（内置负责人和 admin）。 */
const canExport = computed(() => session.menuCodes.has('export'))

/** 带着范围跳到导出页的新建导出；有未保存的修改时由路由守卫先确认。 */
function goExport(mode: 'category' | 'item', id: string) {
  void router.push({ path: '/export', query: newExportQuery({ mode, ids: [id] }) })
}

/** 页面还在（卸载后不再改地址栏）。 */
let alive = true

// ---------- 著录设置 ----------

const settings = ref<CatalogSettings | null>(null)
const settingsReq = latestOnly()

async function loadSettings() {
  const pid = project.currentId
  if (!pid) return
  const isLatest = settingsReq.next()
  try {
    const s = await getCatalogSettings(pid, HANDLE_ALL)
    if (!isLatest() || project.currentId !== pid) return
    settings.value = s
  } catch (e) {
    if (isLatest() && !settings.value && !handledGlobally(e)) toast.error(`取不到著录设置：${errorMessage(e)}`)
  }
}

const parsedTemplate = computed(() => (settings.value ? parseArchiveNoTemplate(settings.value.archive_no_template) : null))
const itemNoWidth = computed(() => (parsedTemplate.value?.ok ? parsedTemplate.value.template.itemNoWidth : 0))

// ---------- 归类树 ----------

const treeState = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
const treeError = ref('')
const category = computed(() => (categoryQuery.value ? (tree.nodes.get(categoryQuery.value) ?? null) : null))
/** 打开的是根节点（"直接放在顶层的件"）。 */
const atRoot = computed(() => !!categoryQuery.value && categoryQuery.value === tree.rootId.value)
/** 节点操作（新建下级、修改、移动、删除、重新生成）针对的节点：根节点不能改，也不在树上显示。 */
const opNode = computed(() => (atRoot.value ? null : category.value))

let lastProjectId: string | null = null
const projectReq = latestOnly()

async function resetForProject(p: MyProject) {
  const isLatest = projectReq.next()
  settings.value = null
  list.clear()
  selection.clear()
  blockedIds.value = new Set()
  modifying.clear()
  treeState.value = 'loading'
  void loadSettings()
  try {
    await tree.init(p.id)
    if (!isLatest()) return
    treeState.value = 'ready'
    void loadModifying()
  } catch (e) {
    if (!isLatest()) return
    treeState.value = 'error'
    treeError.value = errorMessage(e)
  }
}

const openReq = latestOnly()
/** 进入一个节点：在树上展开到它，加载它的件。 */
async function openCategory(id: string | null) {
  const isLatest = openReq.next()
  selection.clear()
  blockedIds.value = new Set()
  if (!id) {
    list.clear()
    return
  }
  if (treeState.value !== 'ready') return
  list.prepare(id)
  const node = await tree.reveal(id).catch(() => null)
  if (!isLatest()) return
  if (!node) {
    toast.error('归类节点不存在或已被删除')
    await setQuery({ category: null, item: null }, true)
    return
  }
  await loadList()
}

/** 改地址栏的一部分（其余的保留）。 */
function setQuery(patch: Record<string, string | null>, replace = false) {
  if (!alive) return Promise.resolve()
  const query = patchQuery(route.query, patch)
  return replace ? router.replace({ query }) : router.push({ query })
}

function go(categoryId: string | null, itemId: string | null = null, replace = false) {
  return setQuery({ category: categoryId, item: itemId }, replace)
}

function selectCategory(id: string) {
  if (id === categoryQuery.value && !itemQuery.value) return
  void go(id)
}

// ---------- 件列表（useItemList） ----------

const list = useItemList({ categoryId: () => categoryQuery.value, onGone: categoryGone })
const { items, listTotal, listCounts, nextCursor, listState, listError, loadingMore, loadMoreError, loadList, loadMore, patchRow } =
  list

const selection = useSelection(() => items.value.map((i) => i.id))
watch(items, () => selection.prune())
/** 批量锁定时不满足条件的件（409 的 details.ids）。 */
const blockedIds = ref<ReadonlySet<string>>(new Set())
const itemListRef = ref<InstanceType<typeof ItemList> | null>(null)

let goneHandled: string | null = null
function categoryGone(id: string) {
  if (!alive || goneHandled === id || categoryQuery.value !== id) return
  goneHandled = id
  const parent = tree.nodes.get(id)?.parent_id ?? null
  toast.info('当前归类节点已被删除，已回到上一级')
  void tree.refreshShown()
  void go(parent && parent !== tree.rootId.value ? parent : null, null, true)
}

// ---------- 打开的件 ----------

const detailRef = ref<InstanceType<typeof ItemDetail> | null>(null)
const detailRefresh = ref(0)
const detailItem = ref<ArchiveItem | null>(null)
const detailDirty = ref(false)

function openItem(id: string) {
  if (id === itemQuery.value) return
  void go(categoryQuery.value, id)
}

/** 详情取到了、改过了：更新列表里这一行和树上的路径。 */
function onDetailChanged(it: ArchiveItem) {
  detailItem.value = it
  patchRow(it)
  syncTreePath(it)
}

/** 树上这个节点从根起的名称链（和 server 的 category_path 同一个格式：根名/…/节点名）；树上不知道时为 null。 */
function treeCategoryPath(id: string): string | null {
  const rootId = tree.rootId.value
  const root = rootId ? tree.nodes.get(rootId) : undefined
  if (!root || !tree.nodes.has(id)) return null
  return `${root.category_name}${tree.pathOf(id)}`
}

/** 详情里显示的路径：树上的名称链和 server 的一致时用树上的（名称里可能有 /），否则交给 ItemDetail 用 server 的。 */
const detailCategoryLabel = computed(() => {
  const it = detailItem.value
  if (!it) return null
  if (it.category_id === tree.rootId.value) return '（直接放在顶层）'
  return treeCategoryPath(it.category_id) === it.category_path ? tree.pathText(it.category_id) : null
})

/** 树上的名称链和 server 的不一致：重新取这个节点和它现在的上级，再展开到它。每个路径只修一次。 */
let treeSyncedFor = ''
function syncTreePath(it: ArchiveItem) {
  if (it.category_id === tree.rootId.value || !tree.nodes.has(it.category_id)) return
  if (treeCategoryPath(it.category_id) === it.category_path) return
  const key = `${it.category_id}|${it.category_path}`
  if (treeSyncedFor === key) return
  treeSyncedFor = key
  void (async () => {
    const res = await tree.load(it.category_id).catch(() => null)
    const parent = res?.parent.parent_id
    if (parent) await tree.load(parent).catch(() => null)
    await tree.reveal(it.category_id).catch(() => null)
  })()
}

function onDetailMoved(it: ArchiveItem, from: string) {
  detailItem.value = it
  patchRow(it)
  void tree.refreshFor([from, it.category_id])
  const to = it.category_id
  toast.success(`已移到「${tree.nodes.get(to)?.category_name ?? '目标节点'}」，现在是第 ${it.item_no} 件`, {
    description: it.archive_no ? `档号 ${it.archive_no}` : '档号为空（原因见件详情）',
    action: { label: '查看', onClick: () => void go(to, it.id) },
  })
  void go(categoryQuery.value, null, true)
}

function onDetailGone(id: string) {
  list.removeRow(id)
  if (itemQuery.value === id) {
    toast.info('这一件已不存在（可能刚被撤销归档），已刷新')
    void go(categoryQuery.value, null, true)
  }
  void loadList()
}

/** 自己撤销了归档：从列表里去掉，回到节点，刷新树上的件数和左栏（文件夹回到未归档）。 */
function onDetailDeleted(it: ArchiveItem) {
  list.removeRow(it.id)
  toast.success(`已撤销归档 ${it.archive_no ?? `第 ${it.item_no} 件`}`, {
    description: `文件夹「${it.source_folder_name}」回到"未归档"`,
  })
  void tree.refreshFor([it.category_id])
  void go(categoryQuery.value, null, true)
  void loadList()
  paneRef.value?.refresh()
  void loadModifying()
}

watch(itemQuery, (id) => {
  if (!id) detailItem.value = null
  else void nextTick(() => itemListRef.value?.scrollToItem(id))
})

// 看原图（左栏的文件、件详情的页双击）
const viewer = reactive({ mounted: false, open: false, files: [] as FileEntry[], fileId: null as string | null })
function openViewer(files: FileEntry[], fileId: string) {
  viewer.files = files
  viewer.fileId = fileId
  viewer.mounted = true
  viewer.open = true
}

// ---------- 左栏和归档 ----------

const paneRef = ref<InstanceType<typeof FolderPane> | null>(null)
/** 左栏选中的子文件夹。 */
const leftSelected = ref<SubfolderEntry[]>([])

function setPaneFolder(id: string | null) {
  void setQuery({ folder: id })
}

const midTip = computed(() => {
  if (!leftSelected.value.length) return '左边没选文件夹'
  if (!opNode.value) return '右边没选节点'
  return `放到「${opNode.value.category_name}」`
})

const archive = reactive({ open: false, categoryId: null as string | null, label: '', folderIds: [] as string[] })

function openArchive(categoryId: string, folderIds: string[]) {
  if (!folderIds.length) return
  const problem = archiveTargetProblem(categoryId, tree.rootId.value, folderIds.length)
  if (problem) {
    toast[problem.level](problem.text)
    return
  }
  archive.categoryId = categoryId
  archive.label = tree.pathText(categoryId) || (tree.nodes.get(categoryId)?.category_name ?? '')
  archive.folderIds = folderIds
  archive.open = true
}

function archiveSelected() {
  const node = opNode.value
  if (!node || !leftSelected.value.length) return
  openArchive(node.id, leftSelected.value.map((f) => f.id))
}

async function onArchived(res: ArchiveResult) {
  const cid = res.category_id
  const name = tree.nodes.get(cid)?.category_name ?? '目标节点'
  toast.success(`已在「${name}」新建 ${res.items.length} 件，文件夹已封存`, {
    description: res.skipped.length ? `跳过 ${res.skipped.length} 个文件夹` : undefined,
  })
  paneRef.value?.clearSelection()
  paneRef.value?.refresh()
  void tree.refreshFor([cid])
  if (categoryQuery.value !== cid || itemQuery.value) await go(cid)
  else await loadList()
}

// 拖放：左栏的文件夹 → 右边树上的节点或件列表
const dropTarget = ref<string | null>(null)
/** 拖动经过件列表（放到当前节点）。 */
const dropOnList = ref(false)

function onTreeDragOver(ev: DragEvent) {
  if (!isFolderDrag(ev)) return
  const el = (ev.target as HTMLElement | null)?.closest<HTMLElement>('[data-testid=tree-category]')
  const id = el?.dataset.categoryId ?? null
  dropTarget.value = id
  if (!id) return
  ev.preventDefault()
  if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'copy'
}
function onTreeDrop(ev: DragEvent) {
  const id = dropTarget.value
  const drag = folderDrag.value
  dropTarget.value = null
  if (!id || !drag || !isFolderDrag(ev)) return
  ev.preventDefault()
  openArchive(id, drag.ids)
}
function onListDragOver(ev: DragEvent) {
  if (!isFolderDrag(ev) || !opNode.value || itemQuery.value) return
  ev.preventDefault()
  dropOnList.value = true
  if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'copy'
}
function onListDrop(ev: DragEvent) {
  const drag = folderDrag.value
  dropOnList.value = false
  if (!drag || !opNode.value || !isFolderDrag(ev)) return
  ev.preventDefault()
  openArchive(opNode.value.id, drag.ids)
}
useEventListener(window, 'dragend', () => {
  dropTarget.value = null
  dropOnList.value = false
})

// ---------- 解除封存、重新归档 ----------

const unseal = reactive({ open: false, itemId: null as string | null, label: '' })
const reseal = reactive({ open: false, itemId: null as string | null, label: '' })

function folderArchiveLabel(a: FolderArchive) {
  return itemShortLabel(a, itemNoWidth.value)
}
function itemLabel(it: { category_id: string; item_no: number }) {
  const node = it.category_id !== tree.rootId.value ? tree.nodes.get(it.category_id) : undefined
  return itemLabelOf(node?.category_name ?? null, it.item_no, itemNoWidth.value)
}

function askUnseal(itemId: string, label: string) {
  unseal.itemId = itemId
  unseal.label = label
  unseal.open = true
}
function askReseal(itemId: string, label: string) {
  reseal.itemId = itemId
  reseal.label = label
  reseal.open = true
}

/** 解除封存、重新归档、解锁之后：更新打开的件、列表、左栏、"修改中 n 件"。 */
function afterSealChange(it: ArchiveItem) {
  if (detailItem.value?.id === it.id) detailRef.value?.apply(it)
  patchRow(it)
  paneRef.value?.refresh()
  void loadModifying()
}

function onUnsealed(it: ArchiveItem) {
  afterSealChange(it)
  toast.success('已解除封存：去文件目录里修改，改完点"重新归档"', {
    action: canFiles.value ? { label: '去文件目录', onClick: () => openFiles(it.source_folder_id) } : undefined,
  })
}
function onResealed(it: ArchiveItem) {
  afterSealChange(it)
  toast.success(`${reseal.label || itemLabel(it)} 已重新归档并封存`, { description: `现在 ${it.page_count} 页` })
}

function openFiles(folderId: string) {
  void router.push({ path: '/files', query: { folder: folderId } })
}

// "修改中 n 件"（useModifying）
const modifying = useModifying(() => project.currentId)
const { modifyingItems, modifyingTotal, loadModifying } = modifying
const modifyingOpen = ref(false)
function onModifyingOpenItem(it: ModifyingItem) {
  modifyingOpen.value = false
  void go(it.category_id, it.item_id)
}
function onModifyingReseal(it: ModifyingItem) {
  askReseal(it.item_id, modifyingResealLabel(it, itemNoWidth.value))
}

// ---------- 有未保存的修改时先确认 ----------

const discard = useDiscardConfirm(() => !!detailRef.value?.isDirty())
const { ask: discardAsk, confirm: confirmDiscard, resolve: resolveDiscard } = discard

// 在切换器里换项目：有没保存的著录时先确认（确认放弃就先清掉，换项目之后不再问一次）。
const removeSwitchGuard = project.addSwitchGuard(async () => {
  const ok = await confirmDiscard()
  if (ok) detailRef.value?.discard()
  return ok
})

onBeforeRouteUpdate(async (to, from) => {
  if (to.query.item === from.query.item && to.query.category === from.query.category) return true
  return confirmDiscard()
})
onBeforeRouteLeave(() => confirmDiscard())
useEventListener(window, 'beforeunload', (e: BeforeUnloadEvent) => {
  if (detailRef.value?.isDirty()) e.preventDefault()
})

// ---------- 批量锁定 ----------

const selectedIds = computed(() => [...selection.selected.value])
function toggleAll() {
  if (selection.count.value === items.value.length) selection.clear()
  else selection.selectAll()
}

const confirmBatch = reactive({ open: false, loading: false, ids: [] as string[] })

function askBatchLock() {
  const ids = selectedIds.value
  if (!ids.length || ids.length > MAX_LOCK_ITEMS) return
  confirmBatch.ids = ids
  confirmBatch.open = true
}

async function doBatchLock() {
  const pid = project.currentId
  const ids = confirmBatch.ids
  if (!pid || !ids.length || confirmBatch.loading) return
  confirmBatch.loading = true
  try {
    const res = await lockArchiveItems(pid, ids, HANDLE_ALL)
    confirmBatch.open = false
    blockedIds.value = new Set()
    toast.success(`已锁定 ${res.locked} 件${res.skipped ? `，跳过 ${res.skipped} 件已锁定的` : ''}`)
    selection.clear()
  } catch (e) {
    if (handledGlobally(e)) return
    const bad = e instanceof ApiError ? (e.details as { ids?: string[] } | undefined)?.ids : undefined
    if (isApiError(e, 'invalid_state') && bad?.length) {
      blockedIds.value = new Set(bad)
      confirmBatch.open = false
      toast.error('有件不满足锁定条件，一件都没有锁定', { description: `${(e as ApiError).message}（已在列表里标红）` })
    } else {
      toast.error(errorMessage(e))
      if (e instanceof ApiError && e.status >= 400 && e.status < 500) confirmBatch.open = false
    }
  } finally {
    confirmBatch.loading = false
    void loadList()
    detailRefresh.value++
  }
}

// ---------- 归类节点的操作（新建、修改、移动、删除、重新生成档号，useCategoryOps） ----------

const {
  formOpen,
  formParent,
  formNode,
  formDefaultType,
  formFocus,
  menuNode,
  onTreeContextMenu,
  askCreate,
  askEdit,
  onCategoryCreated,
  onCategoryUpdated,
  movePicker,
  askMove,
  doMove,
  confirmDelete,
  askDelete,
  doDelete,
  confirmRenumber,
  askRenumber,
  doRenumber,
} = useCategoryOps({
  tree,
  projectId: () => project.currentId,
  currentCategory: () => categoryQuery.value,
  go,
  afterChange() {
    void loadList()
    detailRefresh.value++
  },
})

// ---------- 项目、节点（放在最后：immediate 的 watch 要用到上面声明的状态） ----------

watch(
  [() => project.current?.id ?? null, categoryQuery],
  async ([pid, cid], [, oldCid]) => {
    const p = project.current
    if (!pid || !p) {
      lastProjectId = null
      return
    }
    if (pid !== lastProjectId) {
      const switched = lastProjectId !== null
      lastProjectId = pid
      if (switched && detailRef.value?.isDirty()) {
        detailRef.value.discard()
        toast.warning('换了项目，没有保存的著录修改已放弃')
      }
      await resetForProject(p)
      if (switched && (cid || itemQuery.value || folderQuery.value)) {
        // 用户在切换器里换了项目：清掉地址里的节点、件、左栏的文件夹（地址变了会再进来一次）。
        await router.replace({ query: {} })
        return
      }
    } else if (cid !== oldCid) {
      // 换了节点：著录设置可能被改过（改设置不发事件），重取一次。
      void loadSettings()
    }
    await openCategory(cid)
  },
  { immediate: true },
)

// ---------- 实时事件 ----------

/** 攒着的事件（collectCatalogEvents 合成一批；断线重连补一条 RESYNC）。 */
const queued: ProjectEvent[] = []
const RELEVANT = new Set(['resync', 'catalog.changed', 'files.changed', 'folders.changed'])
/**
 * 同时最多跑一轮；跑的过程中新来的事件并到下一轮（useEventBatch）。连续不断（上传、批量审核期间）时最多等 3 秒，
 * 和 /files、/review-assign 一样。
 */
const batch = useEventBatch(applyEvents, { burstMaxWaitMs: 3000 })

function onEvent(e: ProjectEvent) {
  if (!RELEVANT.has(e.type)) return
  queued.push(e)
  batch.schedule()
}

async function applyEvents() {
  const c = collectCatalogEvents(queued.splice(0))
  if (c.full) {
    await refreshAll()
    return
  }
  const plan = planCatalogRefresh(c, {
    category: categoryQuery.value,
    item: itemQuery.value,
    detail: detailItem.value,
    rows: items.value,
    ancestorsOf: tree.ancestorsOf,
    isUnder: tree.isUnder,
  })

  const tasks: Promise<unknown>[] = []
  // 路径过期：节点改名、移动、改编码而档号没变时 item_ids 是 []，打开的件的 category_path 却变了。
  const own = detailItem.value?.category_id ?? null
  const pathBefore = own ? tree.pathText(own) : null
  let detailQueued = plan.detailForPath
  if (plan.detailForPath && detailRef.value) tasks.push(detailRef.value.refresh())
  if (plan.modifying) void loadModifying()
  if (plan.tree) {
    tasks.push(
      tree.refreshFor(c.categories).then(() => {
        // 树刷新完名称链变了（事件里没点到打开的件）：再取一次详情。
        if (!own || detailQueued || detailItem.value?.category_id !== own) return
        if (tree.pathText(own) !== pathBefore) return detailRef.value?.refresh()
      }),
    )
  }
  if (c.files.size) images.invalidate(c.files)

  const pane = paneRef.value
  if (pane) {
    if (plan.paneFolders !== undefined) pane.onFoldersChanged(plan.paneFolders)
    if (plan.paneFiles !== undefined) pane.onFilesChanged(plan.paneFiles)
  }

  if (plan.detail && detailRef.value) {
    detailQueued = true
    tasks.push(detailRef.value.refresh())
  }
  if (plan.list === 'reload') tasks.push(loadList())
  else if (plan.list === 'placements') tasks.push(refreshListIfFilesShown(c.files))
  await Promise.all(tasks)
}

/** 文件的审核状态变了：查这些文件在哪些件，列表里有就重新取（"n 待审"）。 */
async function refreshListIfFilesShown(fileIds: Set<string>) {
  const pid = project.currentId
  if (!pid) return
  const ids = [...fileIds]
  const shown = new Set(items.value.map((i) => i.id))
  try {
    for (const part of chunk(ids, 500)) {
      const res = await getCatalogPlacements(pid, part, HANDLE_ALL)
      if (res.items.some((x) => x.placement && shown.has(x.placement.item_id))) {
        await loadList()
        return
      }
    }
  } catch {
    // 查不到就算了：列表的"n 待审"等下一次刷新。
  }
}

/** 整体刷新：resync、断线重连之后（断开期间的事件不会补发）。树只刷新看得到的部分，收起的再展开时重新取。 */
async function refreshAll() {
  void loadSettings()
  void loadModifying()
  images.invalidate()
  paneRef.value?.refresh()
  if (treeState.value !== 'ready') {
    const p = project.current
    if (p) {
      await resetForProject(p)
      await openCategory(categoryQuery.value)
    }
    return
  }
  await Promise.all([
    tree.refreshShown(),
    categoryQuery.value ? loadList() : null,
    detailRef.value ? detailRef.value.refresh() : null,
  ])
}

const stream = useProjectStream(() => project.currentId, {
  onEvent,
  onOpen: (first) => {
    if (!first) {
      queued.push(RESYNC)
      batch.schedule()
    } else if (list.loadedOnce()) {
      // 第一次连上时页面已经加载好了：补刷一次（加载和连接建立之间可能漏了事件）。
      void tree.refreshShown()
      void loadList()
      detailRefresh.value++
      paneRef.value?.refresh()
    }
  },
})

void project.ensureLoaded()

onBeforeUnmount(() => {
  removeSwitchGuard()
  alive = false
  openReq.cancel()
  list.cancel()
  projectReq.cancel()
  modifying.cancel()
  discard.dispose()
})

/** 右栏分隔条下面的路径：顶层 → 当前节点。 */
const categoryPath = computed(() => {
  if (atRoot.value) return [{ id: tree.rootId.value!, name: '直接放在顶层的件' }]
  const c = category.value
  if (!c) return []
  const names = (id: string) => ({ id, name: tree.nodes.get(id)?.category_name ?? '…' })
  return [...tree.ancestorsOf(c.id).map(names), { id: c.id, name: c.category_name }]
})

const templateError = computed(() => settings.value?.archive_no_template_error ?? null)
// 顶栏的档号规则：模板的中文写法，悬停看示例和原始模板。
const templateLabel = computed(() => templateLabelOf(settings.value, parsedTemplate.value))
const templateHint = computed(() => templateHintOf(settings.value, parsedTemplate.value))
</script>

<template>
  <div
    class="flex min-h-0 flex-1 flex-col"
    data-testid="catalog-page"
    :data-stream="stream.state.value"
    :data-tree="treeState"
    :data-list="listState"
    :data-category-id="categoryQuery ?? undefined"
    :data-dirty="detailDirty ? 'true' : undefined"
    :data-modifying="modifyingTotal"
  >
    <PageHeader dense>
      <template #meta>
        <span
          v-if="settings"
          class="hidden min-w-0 truncate text-xs text-muted-foreground xl:inline"
          :title="templateHint"
          data-testid="catalog-template"
        >档号：{{ templateLabel }}</span>
      </template>
      <template #actions>
        <StreamStatus v-if="project.current" :state="stream.state.value" />
        <button
          v-if="modifyingTotal"
          type="button"
          class="shrink-0 rounded-md px-1.5 py-1 text-compact text-warn hover:bg-fill"
          data-testid="modifying-chip"
          :data-count="modifyingTotal"
          @click="modifyingOpen = true"
        >修改中 {{ modifyingTotal }} 件</button>
      </template>
    </PageHeader>
    <div
      v-if="templateError"
      class="flex min-h-9 shrink-0 items-center border-b px-4 py-1 text-xs text-destructive"
      data-testid="template-error"
    >
      项目的档号模板解析不了：{{ templateError }}。归档、移动、改件号都会失败，请到「系统管理 › 项目」里修改。
    </div>

    <div v-if="!project.current" class="flex flex-1 items-center justify-center p-6 text-sm text-muted-foreground">
      <span v-if="project.state === 'loading' || project.state === 'idle'" class="flex items-center gap-2">
        <LoaderCircleIcon class="size-4 animate-spin" />正在加载项目…
      </span>
      <div v-else class="max-w-sm text-center" data-testid="catalog-no-project">
        <div class="text-base font-medium text-foreground">没有可进入的项目</div>
        <p class="mt-1">请联系管理员在「系统管理 › 项目」里给你授权。</p>
      </div>
    </div>

    <div v-else class="flex min-h-0 flex-1">
      <!-- 左：文件目录 -->
      <FolderPane
        v-if="canBrowse"
        ref="paneRef"
        :project-id="project.current.id"
        :root-folder-id="project.current.root_folder_id"
        :project-name="project.current.project_name"
        :folder-id="folderQuery"
        :item-no-width="itemNoWidth"
        :can-files="canFiles"
        @update:folder-id="setPaneFolder"
        @selection="(list) => (leftSelected = list)"
        @unseal="(a) => askUnseal(a.item_id, folderArchiveLabel(a))"
        @reseal="(a) => askReseal(a.item_id, folderArchiveLabel(a))"
        @open-files="openFiles"
        @open-viewer="openViewer"
      />
      <div
        v-else
        class="flex min-w-0 flex-1 items-center justify-center px-8 text-center text-xs text-muted-foreground"
        data-testid="catalog-pane-forbidden"
      >
        没有「文件目录」或「扫描上传」菜单，不能选文件夹归档
      </div>

      <!-- 中间：归档 -->
      <div class="flex w-[92px] shrink-0 flex-col items-center justify-center gap-2 border-x px-2" data-testid="catalog-mid">
        <Button
          :disabled="!leftSelected.length || !opNode"
          :title="midTip"
          data-testid="archive-button"
          @click="archiveSelected"
        >
          归档<ArrowRightIcon />
        </Button>
        <p class="text-center text-2xs leading-snug text-muted-foreground" data-testid="archive-tip">
          <template v-if="leftSelected.length && opNode">{{ leftSelected.length }} 个文件夹<br></template>{{ midTip }}
        </p>
      </div>

      <!-- 右：归档目录 -->
      <section class="flex min-w-0 flex-[1.15] flex-col">
        <TreeSplit
          name="category"
          label="归档目录"
          :selected-key="categoryQuery"
          selected-selector="[data-selected-category],[data-testid=tree-root-items][aria-current]"
          peek-on-folder-drag
        >
          <template #header>
            <span v-if="category && !itemQuery" class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground tabular-nums">
              <span data-testid="item-total" :data-count="listTotal">{{ listTotal.toLocaleString() }} 件</span>
              <span class="sr-only" data-testid="item-count-draft" :data-count="listCounts.draft">未锁定 {{ listCounts.draft }}</span>
              <span :class="listCounts.locked ? '' : 'sr-only'" data-testid="item-count-locked" :data-count="listCounts.locked">· 已锁定 {{ listCounts.locked }}</span>
              <span v-if="listCounts.modifying" class="text-warn" data-testid="item-count-modifying" :data-count="listCounts.modifying">修改中 {{ listCounts.modifying }}</span>
            </span>
          </template>
          <template #actions>
            <DropdownMenu v-if="treeState === 'ready'">
              <DropdownMenuTrigger as-child>
                <Button variant="ghost" size="icon-sm" title="更多" aria-label="节点操作" data-testid="category-more"><EllipsisIcon /></Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent class="w-60" data-testid="category-more-menu">
                <DropdownMenuItem :disabled="!opNode" data-testid="category-new-child" @select="askCreate(opNode)">
                  <PlusIcon />新建下级节点…
                </DropdownMenuItem>
                <DropdownMenuItem data-testid="category-new-top" @select="askCreate(null)">
                  <FolderPlusIcon />新建顶层节点…
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem :disabled="!opNode" data-testid="category-edit" @select="askEdit(opNode)">
                  <PencilIcon />改名称、编码、类型…
                </DropdownMenuItem>
                <DropdownMenuItem :disabled="!opNode" data-testid="category-move" @select="askMove(opNode)">
                  <ArrowRightLeftIcon />移动到…
                </DropdownMenuItem>
                <DropdownMenuItem :disabled="!opNode" data-testid="category-renumber" @select="opNode && askRenumber(opNode.id)">
                  <RefreshCwIcon />重新生成这个节点的档号…
                </DropdownMenuItem>
                <DropdownMenuItem v-if="canExport" :disabled="!opNode" data-testid="category-export" @select="opNode && goExport('category', opNode.id)">
                  <FileOutputIcon />导出这个节点…
                </DropdownMenuItem>
                <DropdownMenuItem variant="destructive" :disabled="!opNode" data-testid="category-delete" @select="askDelete(opNode)">
                  <Trash2Icon />删除节点…
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem data-testid="renumber-project" @select="askRenumber(null)">
                  <RefreshCwIcon />重新生成整个项目的档号…
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </template>
          <template #tree>
            <ContextMenu :modal="false">
              <ContextMenuTrigger as-child>
                <div
                  class="min-h-full"
                  data-testid="category-tree-area"
                  @contextmenu.capture="onTreeContextMenu"
                  @dragover="onTreeDragOver"
                  @dragleave.self="dropTarget = null"
                  @drop="onTreeDrop"
                >
                  <div v-if="treeState === 'loading'" class="flex items-center gap-2 p-2 text-xs text-muted-foreground">
                    <LoaderCircleIcon class="size-3.5 animate-spin" />正在加载归类树…
                  </div>
                  <div v-else-if="treeState === 'error'" class="p-2 text-xs text-destructive">
                    归类树加载失败：{{ treeError }}
                    <button type="button" class="ml-1 underline" @click="project.current && resetForProject(project.current)">重试</button>
                  </div>
                  <template v-else>
                    <button
                      v-if="tree.rootDirectCount.value > 0"
                      type="button"
                      class="mb-px flex w-full items-center gap-1.5 rounded-md py-[5px] pr-2 pl-[26px] text-left text-compact"
                      :class="atRoot ? 'bg-primary text-white **:text-white!' : 'text-sidebar-foreground hover:bg-fill'"
                      title="直接放在顶层（没有归到任何节点下）的件"
                      data-testid="tree-root-items"
                      :data-items="tree.rootDirectCount.value"
                      :aria-current="atRoot ? 'true' : undefined"
                      @click="tree.rootId.value && selectCategory(tree.rootId.value)"
                    >
                      <span class="min-w-0 flex-1 truncate">（直接放在顶层的件）</span>
                      <span class="shrink-0 font-mono text-2xs text-warn tabular-nums">{{ tree.rootDirectCount.value.toLocaleString() }} 件</span>
                    </button>
                    <CategoryTree :tree="tree" :selected-id="categoryQuery" :drop-target-id="dropTarget" @select="selectCategory" />
                    <div v-if="!tree.topLevel.value.length" class="p-3 text-xs text-muted-foreground" data-testid="category-tree-empty">
                      还没有归类节点，<button type="button" class="text-primary hover:underline" data-testid="tree-new-top" @click="askCreate(null)">新建顶层节点…</button>
                    </div>
                  </template>
                </div>
              </ContextMenuTrigger>
              <ContextMenuContent class="w-56" data-testid="category-menu" :data-node="menuNode?.id ?? ''">
                <template v-if="menuNode">
                  <ContextMenuItem data-testid="menu-category-new-child" @select="askCreate(menuNode)">
                    <PlusIcon />新建下级节点
                  </ContextMenuItem>
                  <ContextMenuItem data-testid="menu-category-rename" @select="askEdit(menuNode, 'name')">
                    <PencilIcon />改名称、编码、类型
                  </ContextMenuItem>
                  <ContextMenuItem data-testid="menu-category-move" @select="askMove(menuNode)">
                    <ArrowRightLeftIcon />移动到…
                  </ContextMenuItem>
                  <ContextMenuItem data-testid="menu-category-renumber" @select="askRenumber(menuNode.id)">
                    <RefreshCwIcon />按新模板重新生成档号
                  </ContextMenuItem>
                  <ContextMenuItem v-if="canExport" data-testid="menu-category-export" @select="goExport('category', menuNode.id)">
                    <FileOutputIcon />导出…
                  </ContextMenuItem>
                  <ContextMenuSeparator />
                  <ContextMenuItem variant="destructive" data-testid="menu-category-delete" @select="askDelete(menuNode)">
                    <Trash2Icon />删除
                  </ContextMenuItem>
                </template>
                <ContextMenuItem v-else data-testid="menu-category-new-top" @select="askCreate(null)">
                  <FolderPlusIcon />新建顶层节点
                </ContextMenuItem>
              </ContextMenuContent>
            </ContextMenu>
          </template>
          <template #path>
            <PathCrumbs :items="categoryPath" placeholder="还没有选节点" data-testid="catalog-crumb" @select="selectCategory" />
          </template>

          <!-- 件详情 / 件列表 -->
          <ItemDetail
            v-if="itemQuery && project.currentId"
            :key="itemQuery"
            ref="detailRef"
            :item-id="itemQuery"
            :project-id="project.currentId"
            :settings="settings"
            :can-export="canExport"
            :item-no-width="itemNoWidth"
            :refresh-token="detailRefresh"
            :category-label="detailCategoryLabel"
            :can-files="canFiles"
            @loaded="onDetailChanged"
            @changed="onDetailChanged"
            @moved="onDetailMoved"
            @gone="onDetailGone"
            @open-item="(c, i) => go(c, i)"
            @renumber="askRenumber"
            @settings-stale="loadSettings"
            @dirty="(d) => (detailDirty = d)"
            @deleted="onDetailDeleted"
            @open-viewer="openViewer"
            @export="(id) => goExport('item', id)"
            @back="go(categoryQuery)"
            @unseal="(it, label) => askUnseal(it.id, label)"
            @reseal="(it, label) => askReseal(it.id, label)"
            @open-folder="setPaneFolder"
            @open-files="openFiles"
          />
          <div
            v-else-if="category"
            class="flex min-h-0 flex-1 flex-col"
            :class="dropOnList && 'bg-info-soft/40 outline-2 -outline-offset-4 outline-info outline-dashed'"
            data-testid="item-list-area"
            @dragover="onListDragOver"
            @dragleave.self="dropOnList = false"
            @drop="onListDrop"
          >
            <div v-if="listState === 'loading' && !items.length" class="flex flex-1 items-center justify-center gap-2 text-xs text-muted-foreground">
              <LoaderCircleIcon class="size-3.5 animate-spin" />正在加载…
            </div>
            <ErrorState v-else-if="listState === 'error' && !items.length" class="flex-1" :message="listError" @retry="loadList" />
            <div
              v-else-if="listState === 'ready' && !items.length"
              class="flex flex-1 items-center justify-center px-6 text-center text-xs text-muted-foreground"
              data-testid="item-list-empty"
            >
              <template v-if="atRoot">顶层没有直接放的件</template>
              <template v-else-if="category.child_count && category.item_count">
                「{{ category.category_name }}」下面是节点，含下级共 {{ category.item_count }} 件
              </template>
              <template v-else>「{{ category.category_name }}」里还没有件</template>
            </div>
            <ItemList
              v-else
              ref="itemListRef"
              :items="items"
              :current-id="itemQuery"
              :selection="selection"
              :item-no-width="itemNoWidth"
              :has-more="!!nextCursor"
              :loading-more="loadingMore"
              :load-more-error="loadMoreError"
              :blocked-ids="blockedIds"
              @activate="openItem"
              @load-more="loadMore"
              @retry-more="loadMore"
            />
            <!-- 选择栏：勾选了件才出现 -->
            <div
              v-if="selection.count.value > 0"
              class="absolute bottom-4 left-1/2 z-10 flex -translate-x-1/2 items-center gap-1.5 rounded-full bg-popover/90 py-1.5 pr-2 pl-4 text-compact whitespace-nowrap shadow-overlay backdrop-blur-xl"
              data-testid="item-selection-bar"
            >
              <span class="mr-1 text-muted-foreground">选中 {{ selection.count.value }} 件</span>
              <span v-if="selection.count.value > MAX_LOCK_ITEMS" class="text-xs text-warn">一次最多锁定 {{ MAX_LOCK_ITEMS }} 件</span>
              <Button
                size="sm"
                variant="outline"
                class="rounded-full"
                :disabled="selection.count.value > MAX_LOCK_ITEMS"
                data-testid="batch-lock"
                @click="askBatchLock"
              >锁定</Button>
              <Button
                size="sm"
                variant="ghost"
                class="rounded-full"
                :title="selection.count.value === items.length ? '取消全选' : '全选已加载的件'"
                data-testid="item-check-all"
                @click="toggleAll"
              >{{ selection.count.value === items.length ? '取消全选' : '全选' }}</Button>
              <Button size="sm" variant="ghost" class="rounded-full" data-testid="item-selection-clear" @click="selection.clear()">取消</Button>
            </div>
          </div>
          <div v-else class="flex flex-1 items-center justify-center p-6 text-center text-sm text-muted-foreground" data-testid="catalog-empty">
            还没有选节点
          </div>
        </TreeSplit>
      </section>
    </div>

    <!-- 对话框 -->
    <ArchiveDialog
      v-model:open="archive.open"
      :category-id="archive.categoryId"
      :category-label="archive.label"
      :folder-ids="archive.folderIds"
      :item-no-width="itemNoWidth"
      @archived="onArchived"
      @stale="paneRef?.refresh()"
    />
    <UnsealDialog v-model:open="unseal.open" :item-id="unseal.itemId" :label="unseal.label" @unsealed="onUnsealed" @changed="afterSealChange" />
    <ResealDialog v-model:open="reseal.open" :item-id="reseal.itemId" :label="reseal.label" @resealed="onResealed" />
    <ModifyingDialog
      v-model:open="modifyingOpen"
      :items="modifyingItems"
      :total="modifyingTotal"
      :item-no-width="itemNoWidth"
      :can-files="canFiles"
      @open-files="openFiles"
      @open-item="onModifyingOpenItem"
      @reseal="onModifyingReseal"
    />
    <CategoryFormDialog
      v-if="project.currentId"
      v-model:open="formOpen"
      :project-id="project.currentId"
      :settings="settings"
      :parent="formParent"
      :node="formNode"
      :default-type="formDefaultType"
      :focus="formFocus"
      @created="onCategoryCreated"
      @updated="onCategoryUpdated"
    />
    <CategoryPicker
      v-if="project.currentId"
      v-model:open="movePicker.open"
      :project-id="project.currentId"
      :initial-id="movePicker.node?.parent_id ?? null"
      :exclude="movePicker.node ? [{ path_code: movePicker.node.path_code }] : []"
      :disabled-ids="[movePicker.node?.parent_id ?? null]"
      allow-top
      :title="`移动「${movePicker.node?.category_name ?? ''}」到…`"
      description="连同下级节点和里面的件一起移动；未锁定的件的档号按新位置重新生成。子树里有已锁定的件时不能移动。"
      confirm-text="移到这里"
      @confirm="doMove"
    />
    <ConfirmDialog
      v-model:open="confirmDelete.open"
      :title="`删除「${confirmDelete.node?.category_name ?? ''}」？`"
      description="连同下级节点一起删除（软删除，同一层的编码以后可以再用）。"
      confirm-text="删除"
      destructive
      :loading="confirmDelete.loading"
      @confirm="doDelete"
    />
    <ConfirmDialog
      v-model:open="confirmBatch.open"
      :title="`锁定选中的 ${confirmBatch.ids.length} 件？`"
      description="一起锁定：任何一件不满足锁定条件（不在修改中、必填著录项已填、至少 1 页、档号不为空、项目要求时全部页审核通过）就一件都不锁定，并标出不满足的。已锁定的会跳过。"
      confirm-text="锁定"
      :loading="confirmBatch.loading"
      @confirm="doBatchLock"
    />
    <ConfirmDialog
      v-model:open="confirmRenumber.open"
      :title="`按新模板重新生成${confirmRenumber.label}的档号？`"
      description="按项目现在的档号模板，重新生成范围内所有未锁定的件的档号（已锁定的不动）。生成出来的档号和别的件重复时，那一件的档号为空。"
      confirm-text="重新生成"
      :loading="confirmRenumber.loading"
      @confirm="doRenumber"
    />
    <ConfirmDialog
      v-model:open="discardAsk.open"
      title="著录还没有保存"
      description="离开这一件会放弃没有保存的修改。"
      confirm-text="放弃修改"
      destructive
      @confirm="resolveDiscard(true)"
    />
    <OriginalViewerDialog
      v-if="viewer.mounted"
      v-model:open="viewer.open"
      :files="viewer.files"
      :file-id="viewer.fileId"
      :can-read-logs="session.menuCodes.has('files')"
    />
  </div>
</template>
