<script setup lang="ts">
// 待重扫列表（M2-7，/scan 页的侧栏，壳和浏览器里都显示；参考 plan.html 的 p-upload Mockup 右栏）。
//
// - 数据来自 `GET /api/projects/{pid}/rescans`（当前项目，按文件夹 path_code、sort_no 排序），`total` 做角标；
//   一页 200 个，"加载更多"跟着 next_cursor 取（按 file_id 去重）。
// - 每一项：封面（当前版本，经 image-info store 的 batch 取）、文件夹 / 文件名、项目里的位置、文件夹备注（原件位置）、
//   审核人、驳回原因和说明、第几轮和版本号，"上传重扫件"打开 RescanDialog；旁边并排"修图"（M12-3，requirements 5.12：
//   问题能修——倒置、歪斜、黑边——就修，修完回去再审、离开这个列表），打开修图窗口（只在客户端里、有能力 imageedit 时，
//   否则提示），可以在列表的页之间上一页、下一页。
// - 提示"重扫件不要扫进热文件夹"（热文件夹会把它当成新的一页）。
// - 封面只取看得见的行（IntersectionObserver，上下各多取 300 px）。
// - 实时：订阅当前项目的 SSE，files.changed、folders.changed、resync 和重连后去抖（300 ms，最多等 1 秒；上传期间
//   连续不断时最多等 5 秒）重新取一次（取回已经加载的那么多，最多 2000 个）。重扫成功后对话框通知这里马上刷新。
import { LoaderCircleIcon, RefreshCwIcon, ScanLineIcon, SlidersHorizontalIcon, TriangleAlertIcon } from '@lucide/vue'
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import { listRescans, RESCAN_PAGE_SIZE } from '@/api/rescans'
import type { ProjectEvent, RescanItem } from '@/api/types'
import ErrorState from '@/components/app/ErrorState.vue'
import FileCover from '@/components/files/FileCover.vue'
import RescanDialog from '@/components/files/RescanDialog.vue'
import { Button } from '@/components/ui/button'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { type EditTarget, imageEditAvailable, imageEditUnavailableText } from '@/lib/imageedit'
import { type RescanTarget, targetOfRescan, withinProject } from '@/lib/rescan'
import { rejectReasonLabel } from '@/lib/reviews'
import { useImageInfoStore } from '@/stores/image-info'
import { useProjectStore } from '@/stores/project'
import { HANDLE_ALL } from '@/api/http'

const project = useProjectStore()
const images = useImageInfoStore()

/** 一次重新取最多多少个（server 的上限）。 */
const MAX_RELOAD = 2000

const items = ref<RescanItem[]>([])
const total = ref<number | null>(null)
const nextCursor = ref<string | null>(null)
const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
const error = ref<string | null>(null)
const loadingMore = ref(false)
let seq = 0

async function reload() {
  const pid = project.currentId
  if (!pid) return
  const my = ++seq
  if (state.value !== 'ready') state.value = 'loading'
  try {
    const limit = Math.min(MAX_RELOAD, Math.max(RESCAN_PAGE_SIZE, items.value.length))
    const res = await listRescans(pid, { limit }, HANDLE_ALL)
    if (my !== seq) return
    items.value = res.items
    total.value = res.total
    nextCursor.value = res.next_cursor
    state.value = 'ready'
    error.value = null
  } catch (e) {
    if (my !== seq) return
    error.value = e instanceof Error ? e.message : String(e)
    if (state.value !== 'ready') state.value = 'error'
  }
}

async function loadMore() {
  const pid = project.currentId
  const cursor = nextCursor.value
  if (!pid || !cursor || loadingMore.value) return
  const my = seq
  loadingMore.value = true
  try {
    const res = await listRescans(pid, { limit: RESCAN_PAGE_SIZE, cursor }, HANDLE_ALL)
    if (my !== seq) return
    // 翻页期间文件被移动时可能和前一页重复：按 file_id 去重。
    const seen = new Set(items.value.map((i) => i.file_id))
    items.value = [...items.value, ...res.items.filter((i) => !seen.has(i.file_id))]
    total.value = res.total
    nextCursor.value = res.next_cursor
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    loadingMore.value = false
  }
}

watch(
  () => project.currentId,
  (pid) => {
    seq++
    items.value = []
    total.value = null
    nextCursor.value = null
    state.value = 'idle'
    if (pid) void reload()
  },
  { immediate: true },
)

// ---------- 封面：只取看得见的行 ----------

const scroller = ref<HTMLElement | null>(null)
/** 在可见范围（含上下 300 px）里的行。 */
const shown = new Set<string>()
let io: IntersectionObserver | null = null

function syncVisible() {
  images.setVisible('rescan-list', [...shown])
}

/** 列表换了（重新取、加载更多）：重新观察每一行，观察开始时会回调一次各行当前是否可见。 */
async function observeRows() {
  await nextTick()
  if (!io) return
  io.disconnect()
  shown.clear()
  syncVisible()
  scroller.value?.querySelectorAll<HTMLElement>('[data-testid="rescan-item"]').forEach((el) => io!.observe(el))
}

watch(items, () => void observeRows())

onMounted(() => {
  void project.ensureLoaded()
  io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        const id = (e.target as HTMLElement).dataset.fileId
        if (!id) continue
        if (e.isIntersecting) shown.add(id)
        else shown.delete(id)
      }
      syncVisible()
    },
    { root: scroller.value, rootMargin: '300px 0px' },
  )
  void observeRows()
})

// ---------- 实时 ----------

const changed = new Set<string>()
const batch = useEventBatch(
  () => {
    if (changed.size) images.invalidate(changed)
    changed.clear()
    void reload()
  },
  { burstMaxWaitMs: 5000 },
)

const stream = useProjectStream(() => project.currentId, {
  onEvent: (e: ProjectEvent) => {
    if (e.type !== 'files.changed' && e.type !== 'folders.changed' && e.type !== 'resync') return
    e.file_ids?.forEach((id) => changed.add(id))
    batch.schedule()
  },
  onOpen: (first) => {
    if (!first) batch.schedule()
  },
})

onBeforeUnmount(() => {
  seq++
  io?.disconnect()
  images.clearVisible('rescan-list')
})

// ---------- 上传重扫件 ----------

const dialogOpen = ref(false)
const target = ref<RescanTarget | null>(null)

function openRescan(it: RescanItem) {
  target.value = targetOfRescan(it)
  dialogOpen.value = true
}

// ---------- 修图（M12-3） ----------

// 修图窗口第一次打开时才加载，开着时才渲染。
const ImageEditDialog = defineAsyncComponent(() => import('@/components/imageedit/ImageEditDialog.vue'))
const editOpen = ref(false)
const editFileId = ref<string | null>(null)
const editFiles = computed<EditTarget[]>(() =>
  items.value.map((it) => ({
    file_id: it.file_id,
    file_name: it.file_name,
    review_status: 'rejected',
    review_round: it.review_round,
    page_no: it.sort_no,
  })),
)

function openEdit(it: RescanItem) {
  if (!imageEditAvailable()) {
    toast.info(imageEditUnavailableText(), { id: 'edit-unavailable' })
    return
  }
  editFileId.value = it.file_id
  editOpen.value = true
}

const badge = computed(() => (total.value === null ? '' : total.value > 999 ? '999+' : String(total.value)))
</script>

<template>
  <aside
    class="flex w-80 shrink-0 flex-col border-l bg-sidebar/40"
    data-testid="rescan-list"
    :data-state="state"
    :data-total="total ?? ''"
    :data-stream="stream.state.value"
  >
    <div class="flex h-11 shrink-0 items-center gap-2 border-b px-4">
      <span class="text-sm font-semibold text-foreground">待重扫</span>
      <span
        v-if="badge"
        class="rounded-full px-1.5 py-0.5 text-xs font-medium tabular-nums"
        :class="total ? 'bg-destructive text-white' : 'bg-muted text-muted-foreground'"
        data-testid="rescan-total"
      >{{ badge }}</span>
      <div class="flex-1" />
      <button
        type="button"
        class="rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
        title="刷新"
        data-testid="rescan-refresh"
        @click="reload"
      >
        <RefreshCwIcon class="size-3.5" :class="state === 'loading' ? 'animate-spin' : ''" />
      </button>
    </div>

    <div class="flex shrink-0 gap-1.5 border-b bg-warn-soft/60 px-4 py-2 text-xs leading-relaxed text-foreground/85" data-testid="rescan-hint">
      <TriangleAlertIcon class="mt-0.5 size-3.5 shrink-0 text-warn" />
      <span><span class="font-medium text-warn">重扫件不要扫进热文件夹</span>（会被当成新的一页）。扫到别的目录，再点"上传重扫件"单独选择。</span>
    </div>

    <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto">
      <div v-if="!project.current" class="p-4 text-sm text-muted-foreground">请先在左上角选择项目</div>
      <div v-else-if="state === 'loading' || state === 'idle'" class="flex items-center gap-2 p-4 text-sm text-muted-foreground">
        <LoaderCircleIcon class="size-4 animate-spin" />正在读取待重扫的文件…
      </div>
      <ErrorState v-else-if="state === 'error'" class="py-10" :message="error ?? '读取失败'" @retry="reload" />
      <div v-else-if="items.length === 0" class="p-4 text-sm text-muted-foreground" data-testid="rescan-empty">
        <div class="font-medium text-foreground">没有待重扫的文件</div>
        <p class="mt-1 text-xs">审核员驳回的页会出现在这里，带着原件位置和驳回原因。</p>
      </div>
      <ul v-else class="divide-y">
        <li
          v-for="it in items"
          :key="it.file_id"
          class="flex gap-3 px-4 py-3"
          data-testid="rescan-item"
          :data-file-id="it.file_id"
        >
          <FileCover :file-id="it.file_id" :info="images.get(it.file_id)" class="w-14 shrink-0 self-start" compact />
          <div class="min-w-0 flex-1 space-y-0.5 text-xs">
            <div class="truncate text-sm font-medium text-foreground" :title="`${it.folder_path}/${it.file_name}`" data-testid="rescan-item-name">
              {{ it.folder_name }} / {{ it.file_name }}
            </div>
            <div v-if="withinProject(it.folder_path)" class="truncate text-muted-foreground" :title="it.folder_path">
              {{ withinProject(it.folder_path) }}
            </div>
            <div class="truncate text-foreground/80" :title="it.folder_remark ?? ''" data-testid="rescan-item-remark">
              <template v-if="it.folder_remark">{{ it.folder_remark }}</template>
              <span v-else class="text-muted-foreground">文件夹没有备注</span>
              <template v-if="it.last_reject"> · {{ it.last_reject.reviewer_name }}</template>
            </div>
            <div class="text-destructive" data-testid="rescan-item-reasons">
              驳回：{{ it.last_reject ? it.last_reject.reasons.map(rejectReasonLabel).join('、') : '（找不到驳回记录）' }}
            </div>
            <div
              v-if="it.last_reject?.comment"
              class="line-clamp-2 text-muted-foreground"
              :title="it.last_reject.comment"
              data-testid="rescan-item-comment"
            >
              说明：{{ it.last_reject.comment }}
            </div>
            <div class="flex items-center gap-2 pt-1">
              <Button size="xs" variant="outline" title="能修的问题（倒置、歪斜、黑边）直接修，修完回去再审" data-testid="rescan-item-edit" @click="openEdit(it)">
                <SlidersHorizontalIcon />修图
              </Button>
              <Button size="xs" variant="outline" data-testid="rescan-item-upload" @click="openRescan(it)">
                <ScanLineIcon />上传重扫件
              </Button>
              <span class="text-2xs text-muted-foreground">第 {{ it.review_round }} 轮 · v{{ it.version_no }}</span>
            </div>
          </div>
        </li>
      </ul>
      <div v-if="nextCursor" class="p-3 text-center">
        <Button size="xs" variant="ghost" :disabled="loadingMore" data-testid="rescan-more" @click="loadMore">
          {{ loadingMore ? '正在加载…' : `加载更多（已显示 ${items.length} / ${total ?? '—'}）` }}
        </Button>
      </div>
    </div>

    <div class="shrink-0 border-t px-4 py-2 text-2xs leading-relaxed text-muted-foreground">
      重扫件、修好的图都追加到原来的文件（新版本），文件名、位置和归类都不变；之后自动回到驳回它的审核人那里。
    </div>

    <RescanDialog v-model:open="dialogOpen" :target="target" :project-id="project.currentId" @finished="reload" />
    <!-- 修图（M12-3）：修完回去再审，列表刷新后这一页离开 -->
    <ImageEditDialog v-if="editOpen" v-model:open="editOpen" :files="editFiles" :file-id="editFileId" @saved="reload" />
  </aside>
</template>
