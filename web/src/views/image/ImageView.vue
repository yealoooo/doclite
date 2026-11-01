<script setup lang="ts">
// 图像处理页 /image（M12-4，requirements 5.12"图像处理页"，Mockup doclite-image-editor.html 第 2 节）：按文件夹批量修图。
// 只在客户端里、有能力 imageedit 时可用：浏览器里提示"请在客户端中使用"，客户端没有这项能力提示升级；有修图但没有批量的命令
// （M12-2、M12-3 的客户端，命令 unsupported）时右栏提示升级，左、中两栏照常（双击一页还能单独修）。
//
// - 左：文件夹树（useFolderTree），行尾是直接的页数（children 的 file_count，不为子树合计加接口）。当前文件夹在地址栏 `?folder=`。
// - 中：选中文件夹的页（useSubtreePages：有下级文件夹的逐层取 children，整个子树的页），封面网格（PageGrid；封面、版本号、
//   "已修图"经 batch 接口），审核状态。全选、反选；筛选"全部 / 没修过的 / 修过的"（当前版本是 edit、restore 的算修过，要全部页的
//   batch 信息，所以列出来就取）。筛选变了只留看得见的选择。一批最多 2000 页（超了写明，可以"只选前 2000 页"）。双击一页打开
//   修图窗口（ImageEditDialog，上一页、下一页按中栏的顺序）。打开一个文件夹默认全选（超过 2000 页时不选）；从 /files 的
//   "批量处理…"过来（history.state 带着选中的页）时预先选好那几页。
// - 右：批量面板（BatchPanel）和这个项目最近一批的卡片（BatchCard），状态在 useImageBatch（本机记录 + 事件 imageedit:batch）。
//   每页处理完（撤销完）的事件攒一会儿一起重取那几页的 batch 信息（封面、版本号）。
// - 实时：订阅项目的 SSE（folders.changed、files.changed）：去抖后重取受影响的、已经取过的文件夹（审核状态等），重取那些页的
//   图片信息，刷新树；重连后整体刷新。
// 截图脚本用的属性：data-testid=image-page（data-mode：browser、old-client、shell；data-list：idle、loading、ready、error；
// data-batch-support）；image-browser-notice、image-client-old、image-batch-old；tree-folder-count（data-folder-id）；
// image-bar：image-selected-count、image-select-all、image-invert、image-filter（data-filter）、image-select-first、image-limit；
// image-truncated、image-empty、image-pick-folder、image-folder-path。
import { LoaderCircleIcon, MonitorIcon } from '@lucide/vue'
import { computed, defineAsyncComponent, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

import { getFolder } from '@/api/folders'
import { isApiError } from '@/api/http'
import type { FolderItem, ProjectEvent } from '@/api/types'
import ErrorState from '@/components/app/ErrorState.vue'
import PageHeader from '@/components/app/PageHeader.vue'
import StreamStatus from '@/components/app/StreamStatus.vue'
import FolderTree from '@/components/files/FolderTree.vue'
import { Button } from '@/components/ui/button'
import { useFolderTree } from '@/composables/useFolderTree'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { CLIENT_TOO_OLD, isShell, SHELL_ONLY } from '@/lib/client'
import { isEditedType } from '@/lib/files'
import { BATCH_TOO_OLD, batchNames, HANDOFF_STATE_KEY, MAX_BATCH_PAGES } from '@/lib/imagebatch'
import { type EditTarget, imageEditAvailable } from '@/lib/imageedit'
import { useImageInfoStore } from '@/stores/image-info'
import { useProjectStore } from '@/stores/project'

import BatchCard from './BatchCard.vue'
import BatchPanel from './BatchPanel.vue'
import PageGrid from './PageGrid.vue'
import './panel.css'
import { useImageBatch } from './useImageBatch'
import { LOAD_CAP, useSubtreePages } from './useSubtreePages'

const ImageEditDialog = defineAsyncComponent(() => import('@/components/imageedit/ImageEditDialog.vue'))

const project = useProjectStore()
const images = useImageInfoStore()
const route = useRoute()
const router = useRouter()

const inShell = isShell()
/** 能修图（壳里、有能力 imageedit）。 */
const available = imageEditAvailable()
const mode = !inShell ? 'browser' : available ? 'shell' : 'old-client'

const tree = useFolderTree()
const sub = useSubtreePages()

// ---------- 当前文件夹 ----------

const folderQuery = computed(() => (typeof route.query.folder === 'string' ? route.query.folder : null))
const detail = ref<FolderItem | null>(null)
let lastProjectId: string | null = null
let adopting = false
let openSeq = 0
let alive = true
onBeforeUnmount(() => {
  alive = false
})

/** /files 的"批量处理…"带过来的页：那个文件夹列出来后选好。 */
let handoff: { folderId: string; ids: string[] } | null = null

function readHandoff(folderId: string) {
  const ids = (window.history.state as Record<string, unknown> | null)?.[HANDOFF_STATE_KEY]
  handoff = Array.isArray(ids) && ids.every((x) => typeof x === 'string') ? { folderId, ids: ids as string[] } : null
}

async function openFolder(id: string | null) {
  const my = ++openSeq
  selected.value = new Set()
  anchor = null
  if (detail.value?.id !== id) detail.value = null
  if (!id) {
    detail.value = null
    handoff = null
    void sub.load(null)
    return
  }
  readHandoff(id)
  void sub.load(id)
  try {
    const d = await getFolder(id, ['not_found', 'forbidden'])
    if (my !== openSeq || !alive) return
    if (d.project_id !== project.current?.id) {
      // 别的项目里的文件夹（例如从别处带过来的链接）：能进就切过去。
      const other = project.projects.find((x) => x.id === d.project_id)
      if (other) {
        adopting = true
        project.select(other.id)
      } else await router.replace({ query: {} })
      return
    }
    detail.value = d
    // 展开祖先和它自己（看得到下级文件夹和它们的页数）。
    void tree.revealPath(d).then(() => {
      if (my === openSeq && !tree.expanded.value.includes(d.id)) tree.expanded.value = [...tree.expanded.value, d.id]
    })
  } catch (e) {
    if (my !== openSeq || !alive) return
    if (isApiError(e, 'not_found')) toast.error('文件夹不存在或已被删除')
    await router.replace({ query: {} })
  }
}

function selectFolder(id: string) {
  if (id === folderQuery.value) return
  void router.push({ query: { folder: id } })
}

/** 文件夹的路径（批次的说明）：根下面的各级，用 / 连接；根是项目名。最多 200 字（太长保留后面的）。 */
const folderLabel = computed(() => {
  const d = detail.value
  const p = project.current
  if (!d || !p) return ''
  const s = d.parent_id ? [...d.ancestors.slice(1).map((a) => a.folder_name), d.folder_name].join('/') : p.project_name
  return s.length > 200 ? `…${s.slice(-199)}` : s
})

// ---------- 页、筛选、选择 ----------

type Filter = 'all' | 'unedited' | 'edited'
const filter = ref<Filter>('all')
const FILTERS: { key: Filter; label: string }[] = [
  { key: 'all', label: '全部' },
  { key: 'unedited', label: '没修过的' },
  { key: 'edited', label: '修过的' },
]

const visibleRows = computed(() =>
  sub.rows.value.filter((r) => {
    const id = r.file.file_id
    if (images.isMissing(id)) return false
    if (filter.value === 'all') return true
    const edited = isEditedType(images.get(id)?.snapshot_type)
    return filter.value === 'edited' ? edited : !edited
  }),
)
const showFolder = computed(() => sub.folderCount.value > 1)

// 筛选要每页的 snapshot_type：列出来就取（store 合批，每批 500）。
watch(
  () => sub.rows.value,
  (rows) => images.request(rows.map((r) => r.file.file_id)),
)

const selected = shallowRef<ReadonlySet<string>>(new Set())
let anchor: string | null = null
const selectedRows = computed(() => visibleRows.value.filter((r) => selected.value.has(r.file.file_id)))

// 看不见的（筛掉、删掉）不再算选中。
watch(visibleRows, (rows) => {
  const present = new Set(rows.map((r) => r.file.file_id))
  let changed = false
  const next = new Set<string>()
  for (const id of selected.value) {
    if (present.has(id)) next.add(id)
    else changed = true
  }
  if (changed) selected.value = next
})

// 列出来以后：带过来的页预先选好；否则全选（超过一批的上限时不选）。
watch(
  () => sub.state.value,
  (st) => {
    if (st !== 'ready') return
    const rows = visibleRows.value
    if (handoff && handoff.folderId === sub.rootId.value) {
      const want = new Set(handoff.ids)
      selected.value = new Set(rows.filter((r) => want.has(r.file.file_id)).map((r) => r.file.file_id))
      handoff = null
      return
    }
    if (selected.value.size === 0 && rows.length <= MAX_BATCH_PAGES) selected.value = new Set(rows.map((r) => r.file.file_id))
  },
)

function toggle(id: string, opts: { shift: boolean }) {
  const rows = visibleRows.value
  const next = new Set(selected.value)
  const on = !next.has(id)
  if (opts.shift && anchor) {
    const a = rows.findIndex((r) => r.file.file_id === anchor)
    const b = rows.findIndex((r) => r.file.file_id === id)
    if (a >= 0 && b >= 0) {
      for (const r of rows.slice(Math.min(a, b), Math.max(a, b) + 1)) {
        if (on) next.add(r.file.file_id)
        else next.delete(r.file.file_id)
      }
    }
  } else if (on) next.add(id)
  else next.delete(id)
  anchor = id
  selected.value = next
}

function selectAll() {
  selected.value = new Set(visibleRows.value.map((r) => r.file.file_id))
}
function invert() {
  selected.value = new Set(visibleRows.value.map((r) => r.file.file_id).filter((id) => !selected.value.has(id)))
}
function selectFirst() {
  selected.value = new Set(visibleRows.value.slice(0, MAX_BATCH_PAGES).map((r) => r.file.file_id))
}

const rowById = computed(() => new Map(sub.rows.value.map((r) => [r.file.file_id, r])))

// ---------- 批量 ----------

const batch = useImageBatch({
  projectId: () => project.currentId,
  enabled: available,
  onPagesChanged(ids) {
    // 处理完、撤销完的页：版本号、封面、"已修图"变了，一起重取（可见的、筛选要用的都要）。
    images.invalidate(ids)
    images.request(ids)
  },
})

/** 这一批里这一页在网格上标什么：处理中（含暂停）标全部状态，做完了只标处理过的；撤销以后不标。 */
function batchState(fileId: string) {
  const st = batch.status.value?.state
  const p = batch.pages.get(fileId)
  if (!st || !p || st === 'undoing' || st === 'undo_paused' || st === 'undone') return null
  if (st === 'finished' && p.state === 'pending') return null
  return p.state
}

const namesTick = ref(0)
const names = computed(() => {
  void namesTick.value
  const id = batch.status.value?.batch_id
  return id ? batchNames(id) : {}
})
function nameOf(fileId: string, index: number): string {
  const n = names.value[fileId]
  if (n) return n
  const r = rowById.value.get(fileId)
  if (r) return r.folderPath ? `${r.folderPath}/${r.file.file_name}` : r.file.file_name
  return `这一批的第 ${index + 1} 页`
}

// ---------- 修图窗口 ----------

const editOpen = ref(false)
const editFileId = ref<string | null>(null)
const editFiles = computed<EditTarget[]>(() =>
  visibleRows.value.map((r) => ({
    file_id: r.file.file_id,
    file_name: r.file.file_name,
    review_status: r.file.review_status,
    review_round: r.file.review_round,
    page_no: r.pageNo,
  })),
)
function openEdit(fileId: string) {
  if (!available) return
  editFileId.value = fileId
  editOpen.value = true
}
function onEdited(e: { fileId: string }) {
  const f = sub.folderOf.value.get(e.fileId)
  if (f) void sub.refresh([f])
}

// ---------- 实时事件 ----------

const pendingFolders = new Set<string>()
const pendingFiles = new Set<string>()
let pendingFull = false
const events = useEventBatch(applyEvents, { burstMaxWaitMs: 3000 })

function onEvent(e: ProjectEvent) {
  if (e.type === 'resync') pendingFull = true
  else if (e.type === 'folders.changed' || e.type === 'files.changed') {
    e.folder_ids?.forEach((id) => pendingFolders.add(id))
    e.file_ids?.forEach((id) => pendingFiles.add(id))
  } else return
  events.schedule()
}

async function applyEvents() {
  if (pendingFull) {
    pendingFull = false
    pendingFolders.clear()
    pendingFiles.clear()
    images.invalidate()
    await Promise.all([sub.refresh(sub.loadedIds()), tree.refreshShown()])
    return
  }
  const folders = new Set(pendingFolders)
  const files = [...pendingFiles]
  pendingFolders.clear()
  pendingFiles.clear()
  if (files.length) {
    images.invalidate(files)
    images.request(files.filter((id) => rowById.value.has(id)))
    for (const id of files) {
      const f = sub.folderOf.value.get(id)
      if (f) folders.add(f)
    }
  }
  await Promise.all([sub.refresh(folders), tree.refresh(folders)])
}

const stream = useProjectStream(() => (available ? project.currentId : null), {
  onEvent,
  onOpen: (first) => {
    if (!first) {
      pendingFull = true
      events.schedule()
    }
  },
})

// 换项目、换文件夹（放在最后：立即执行时要用到上面的变量）。
watch(
  [() => project.current?.id ?? null, folderQuery],
  async ([pid, q]) => {
    const p = project.current
    if (!pid || !p) {
      lastProjectId = null
      return
    }
    if (pid !== lastProjectId) {
      const switchedByUser = lastProjectId !== null && !adopting
      lastProjectId = pid
      adopting = false
      tree.reset({ id: p.root_folder_id, folder_name: p.project_name })
      if (switchedByUser && q) {
        await router.replace({ query: {} })
        return
      }
    }
    await openFolder(q)
  },
  { immediate: true },
)

onMounted(() => {
  void project.ensureLoaded()
})
</script>

<template>
  <div
    class="flex min-h-0 flex-1 flex-col"
    data-testid="image-page"
    :data-mode="mode"
    :data-list="sub.state.value"
    :data-batch-support="batch.support.value"
  >
    <PageHeader>
      <template #meta>
        <span v-if="detail" class="min-w-0 truncate border-l pl-3 text-sm text-muted-foreground" data-testid="image-folder-path">{{ folderLabel }}</span>
      </template>
      <template #actions>
        <span v-if="batch.support.value === 'ok'" class="hidden text-xs text-muted-foreground lg:inline">处理在本机进行，关掉客户端会停，再打开点"继续"接着做</span>
        <StreamStatus v-if="available && project.current" :state="stream.state.value" />
      </template>
    </PageHeader>

    <!-- 浏览器里 -->
    <div v-if="mode === 'browser'" class="flex flex-1 items-start justify-center p-6">
      <div class="mt-10 flex items-center gap-2 text-sm text-muted-foreground" data-testid="image-browser-notice">
        <MonitorIcon class="size-4" />图像处理{{ SHELL_ONLY }}
      </div>
    </div>

    <!-- 客户端没有修图 -->
    <div v-else-if="mode === 'old-client'" class="flex flex-1 items-start justify-center p-6">
      <div class="mt-10 w-full max-w-xl rounded-lg bg-warn-soft px-4 py-3 text-sm" role="alert" data-testid="image-client-old">
        <div class="font-medium text-warn">这个版本的客户端没有图像处理</div>
        <div class="mt-1 text-foreground/80">{{ CLIENT_TOO_OLD }}</div>
      </div>
    </div>

    <div v-else-if="!project.current" class="flex flex-1 items-center justify-center p-6 text-sm text-muted-foreground">
      <span v-if="project.state === 'loading' || project.state === 'idle'" class="flex items-center gap-2">
        <LoaderCircleIcon class="size-4 animate-spin" />正在加载项目…
      </span>
      <span v-else>没有可进入的项目</span>
    </div>

    <div v-else class="flex min-h-0 flex-1">
      <!-- 左：文件夹树 -->
      <aside class="flex w-56 shrink-0 flex-col border-r bg-sidebar/60">
        <h4 class="px-3 pt-3 pb-1.5 text-xs font-semibold tracking-wide text-muted-foreground">文件夹</h4>
        <div class="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
          <FolderTree :tree="tree" :selected-id="folderQuery" @select="selectFolder">
            <template #suffix="{ folder: f }">
              <small
                v-if="f.file_count >= 0"
                class="shrink-0 text-2xs text-muted-foreground/80"
                :title="`这个文件夹里直接放的页（不含下级文件夹）`"
                data-testid="tree-folder-count"
                :data-folder-id="f.id"
              >{{ f.file_count }} 页</small>
            </template>
          </FolderTree>
        </div>
        <p class="border-t px-3 py-2 text-2xs leading-relaxed text-muted-foreground">
          数字是文件夹里直接放的页。选有下级文件夹的，中间列出下级文件夹里的全部页。
        </p>
      </aside>

      <!-- 中：页 -->
      <section class="flex min-w-0 flex-1 flex-col">
        <div class="flex h-10 shrink-0 items-center gap-2 border-b px-4 text-xs" data-testid="image-bar">
          <template v-if="sub.state.value === 'ready'">
            <span class="font-semibold" data-testid="image-selected-count">已选 {{ selectedRows.length }} / {{ visibleRows.length }} 页</span>
            <Button variant="outline" size="xs" :disabled="!visibleRows.length" data-testid="image-select-all" @click="selectAll">全选</Button>
            <Button variant="outline" size="xs" :disabled="!visibleRows.length" data-testid="image-invert" @click="invert">反选</Button>
            <span
              v-if="selectedRows.length > MAX_BATCH_PAGES"
              class="flex items-center gap-1.5 text-destructive"
              data-testid="image-limit"
            >
              一批最多 {{ MAX_BATCH_PAGES }} 页
              <button type="button" class="underline" data-testid="image-select-first" @click="selectFirst">只选前 {{ MAX_BATCH_PAGES }} 页</button>
            </span>
          </template>
          <span v-else-if="sub.state.value === 'loading'" class="flex items-center gap-1.5 text-muted-foreground">
            <LoaderCircleIcon class="size-3.5 animate-spin" />正在读取文件夹里的页（{{ sub.folderCount.value }} 个文件夹）…
          </span>
          <span class="flex-1" />
          <span class="image-batch">
            <span class="seg" role="radiogroup" aria-label="筛选">
              <button
                v-for="f in FILTERS"
                :key="f.key"
                type="button"
                role="radio"
                :aria-checked="filter === f.key"
                :class="{ on: filter === f.key }"
                data-testid="image-filter"
                :data-filter="f.key"
                @click="filter = f.key"
              >{{ f.label }}</button>
            </span>
          </span>
        </div>

        <p
          v-if="sub.state.value === 'ready' && sub.truncated.value"
          class="shrink-0 border-b bg-warn-soft px-4 py-1.5 text-xs text-warn"
          data-testid="image-truncated"
        >
          这个文件夹下超过 {{ LOAD_CAP }} 页，只列出了前 {{ LOAD_CAP }} 页；一批最多 {{ MAX_BATCH_PAGES }} 页，页多的请选下级文件夹分批处理。
        </p>

        <div v-if="!folderQuery" class="flex flex-1 flex-col items-center justify-center gap-1 text-sm text-muted-foreground" data-testid="image-pick-folder">
          <span>在左边选一个文件夹</span>
          <span class="text-xs">选有下级文件夹的文件夹，就是下面全部的页（适合一次处理一整盒）</span>
        </div>
        <ErrorState v-else-if="sub.state.value === 'error'" class="flex-1" :message="sub.error.value" @retry="sub.load(folderQuery)" />
        <div v-else-if="sub.state.value !== 'ready'" class="flex flex-1 items-center justify-center gap-2 text-sm text-muted-foreground">
          <LoaderCircleIcon class="size-4 animate-spin" />正在加载…
        </div>
        <div v-else-if="!visibleRows.length" class="flex flex-1 items-center justify-center text-sm text-muted-foreground" data-testid="image-empty">
          {{ sub.rows.value.length === 0 ? '这个文件夹（和下级文件夹）里没有页' : filter === 'edited' ? '这里没有修过的页' : '这里的页都修过了' }}
        </div>
        <PageGrid
          v-else
          :rows="visibleRows"
          :selected="selected"
          :batch-state="batchState"
          :show-folder="showFolder"
          @toggle="toggle"
          @open="openEdit"
        />
        <p v-if="folderQuery && sub.state.value === 'ready'" class="shrink-0 border-t px-4 py-1.5 text-2xs text-muted-foreground">
          单击勾选（按住 Shift 连选），双击一页打开修图窗口单独修。封面上的版本号随时更新；修过的标"已修图"。
        </p>
      </section>

      <!-- 右：批量 -->
      <aside class="w-80 shrink-0 overflow-y-auto border-l p-3">
        <div v-if="batch.support.value === 'unsupported'" class="rounded-lg bg-warn-soft px-3 py-2.5 text-sm" role="alert" data-testid="image-batch-old">
          <div class="font-medium text-warn">{{ BATCH_TOO_OLD }}</div>
          <div class="mt-1 text-xs text-foreground/80">双击中间的页还可以单独修图。</div>
        </div>
        <div v-else-if="batch.support.value === 'checking'" class="flex items-center gap-2 text-xs text-muted-foreground">
          <LoaderCircleIcon class="size-3.5 animate-spin" />正在读本机的批量记录…
        </div>
        <div v-else class="flex flex-col gap-3">
          <BatchPanel
            :batch="batch"
            :project-id="project.current.id"
            :rows="selectedRows"
            :label="folderLabel"
            @started="namesTick++"
          />
          <p v-if="batch.loadError.value" class="text-xs text-destructive">{{ batch.loadError.value }}</p>
          <BatchCard :batch="batch" :name-of="nameOf" />
        </div>
      </aside>
    </div>

    <!-- 修图（M12-3 的窗口）：保存后留在这一页 -->
    <ImageEditDialog v-if="editOpen" v-model:open="editOpen" :files="editFiles" :file-id="editFileId" @saved="onEdited" />
  </div>
</template>
