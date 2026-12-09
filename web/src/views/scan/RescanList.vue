<script setup lang="ts">
// 待重扫列表（是 /scan 页"待重扫"那一格的内容，壳和浏览器里都显示。切到"上传"时只是藏起来，
// 数据和实时刷新照常，`total` 事件把总数报给页面，显示在切换上）。
//
// - 数据来自 `GET /api/projects/{pid}/rescans`（当前项目，按文件夹 path_code、sort_no 排序），`total` 做角标；
//   一页 200 个，"加载更多"跟着 next_cursor 取（按 file_id 去重）。
// - 每一项：封面（当前版本，经 image-info store 的 batch 取）、文件夹 / 文件名、项目里的位置、文件夹备注（原件位置）、
//   审核人、驳回原因和说明、第几轮和版本号，"上传重扫件"打开 RescanDialog；旁边并排"修图"（requirements 5.12"入口"：
//   问题能修——倒置、歪斜、黑边——就修，修完回去再审、离开这个列表），原地进入编辑器（ImageEditor；只在客户端里、有能力
//   imageops 时，否则提示）。
// - 提示"重扫件不要扫进热文件夹"（热文件夹会把它当成新的一页）。
// - 封面只取看得见的行（IntersectionObserver，上下各多取 300 px）。
// - 实时：订阅当前项目的 SSE，files.changed、folders.changed、resync 和重连后去抖（300 ms，最多等 1 秒；上传期间
//   连续不断时最多等 5 秒）重新取一次（取回已经加载的那么多，最多 2000 个）。重扫成功后对话框通知这里马上刷新。
import { LoaderCircleIcon, RefreshCwIcon } from '@lucide/vue'
import { defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import { listRescans, RESCAN_PAGE_SIZE } from '@/api/rescans'
import type { ProjectEvent, RescanItem } from '@/api/types'
import ErrorState from '@/components/app/ErrorState.vue'
import FileCover from '@/components/files/FileCover.vue'
import RescanDialog from '@/components/files/RescanDialog.vue'
import { Button } from '@/components/ui/button'
import { useEventBatch, useProjectStream } from '@/composables/useProjectStream'
import { type EditTarget } from '@/lib/image-edit'
import { imageEditAvailable, imageEditUnavailableText } from '@/lib/image-edit-bridge'
import { type RescanTarget, targetOfRescan, withinProject } from '@/lib/rescan'
import { rejectReasonLabel } from '@/lib/reject-reasons'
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

// ---------- 修图（requirements 5.12"入口"） ----------

// 编辑器第一次打开时才加载，开着时才渲染。
const ImageEditor = defineAsyncComponent(() => import('@/components/imageedit/ImageEditor.vue'))
/** 正在编辑器里修的那一页。 */
const editTarget = ref<EditTarget | null>(null)

function openEdit(it: RescanItem) {
  if (!imageEditAvailable()) {
    toast.info(imageEditUnavailableText(), { id: 'edit-unavailable' })
    return
  }
  editTarget.value = { file_id: it.file_id, file_name: it.file_name, review_status: 'rejected', review_round: it.review_round }
}

const emit = defineEmits<{ total: [n: number | null] }>()
watch(total, (n) => emit('total', n), { immediate: true })
</script>

<template>
  <section
    class="flex min-h-0 min-w-0 flex-1 flex-col"
    data-testid="rescan-list"
    :data-state="state"
    :data-total="total ?? ''"
    :data-stream="stream.state.value"
  >
    <!-- 警告（重扫件扫进热文件夹会被当成新的一页）和刷新 -->
    <div class="flex min-h-9 shrink-0 items-center gap-2 border-b px-5 py-1 text-xs">
      <span class="min-w-0 flex-1 truncate text-warn" data-testid="rescan-hint">重扫件不要扫进热文件夹（会被当成新的一页）</span>
      <Button variant="ghost" size="icon-sm" title="刷新" aria-label="刷新" data-testid="rescan-refresh" @click="reload">
        <RefreshCwIcon :class="state === 'loading' ? 'animate-spin' : ''" />
      </Button>
    </div>

    <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto">
      <div v-if="!project.current" class="p-5 text-muted-foreground">请先选择项目</div>
      <div v-else-if="state === 'loading' || state === 'idle'" class="flex items-center gap-2 p-5 text-muted-foreground">
        <LoaderCircleIcon class="size-4 animate-spin" />正在读取待重扫的文件…
      </div>
      <ErrorState v-else-if="state === 'error'" class="py-10" :message="error ?? '读取失败'" @retry="reload" />
      <div v-else-if="items.length === 0" class="flex h-40 items-center justify-center text-muted-foreground" data-testid="rescan-empty">
        没有待重扫的文件
      </div>
      <ul v-else>
        <li
          v-for="it in items"
          :key="it.file_id"
          class="ui-row items-start gap-4 px-5 py-3"
          data-testid="rescan-item"
          :data-file-id="it.file_id"
        >
          <FileCover :file-id="it.file_id" :info="images.get(it.file_id)" class="w-12 shrink-0" compact />
          <div class="min-w-0 flex-1 space-y-0.5">
            <div class="flex min-w-0 items-baseline gap-2">
              <span class="truncate font-medium text-foreground" :title="`${it.folder_path}/${it.file_name}`" data-testid="rescan-item-name">
                {{ it.folder_name }} / {{ it.file_name }}
              </span>
              <span class="shrink-0 text-xs text-faint">第 {{ it.review_round }} 轮 · v{{ it.version_no }}</span>
            </div>
            <div class="flex min-w-0 gap-2 text-xs text-muted-foreground">
              <span v-if="withinProject(it.folder_path)" class="min-w-0 shrink truncate" :title="it.folder_path">{{ withinProject(it.folder_path) }}</span>
              <span class="min-w-0 shrink-0 truncate" :title="it.folder_remark ?? ''" data-testid="rescan-item-remark">
                原件：<template v-if="it.folder_remark"><span class="text-foreground">{{ it.folder_remark }}</span></template>
                <template v-else>文件夹没有备注</template>
                <template v-if="it.last_reject"> · {{ it.last_reject.reviewer_name }}</template>
              </span>
            </div>
            <div class="text-xs text-destructive" data-testid="rescan-item-reasons">
              驳回：{{ it.last_reject ? it.last_reject.reasons.map(rejectReasonLabel).join('、') : '（找不到驳回记录）' }}
            </div>
            <div
              v-if="it.last_reject?.comment"
              class="line-clamp-2 text-xs text-muted-foreground"
              :title="it.last_reject.comment"
              data-testid="rescan-item-comment"
            >
              说明：{{ it.last_reject.comment }}
            </div>
          </div>
          <div class="flex shrink-0 items-center gap-2 self-center">
            <Button variant="outline" title="能修的问题（倒置、歪斜、黑边）直接修，修完回去再审" data-testid="rescan-item-edit" @click="openEdit(it)">
              修图
            </Button>
            <Button variant="outline" data-testid="rescan-item-upload" @click="openRescan(it)">
              上传重扫件
            </Button>
          </div>
        </li>
      </ul>
      <div v-if="nextCursor" class="p-3 text-center">
        <Button size="xs" variant="ghost" :disabled="loadingMore" data-testid="rescan-more" @click="loadMore">
          {{ loadingMore ? '正在加载…' : `加载更多（已显示 ${items.length} / ${total ?? '—'}）` }}
        </Button>
      </div>
    </div>

    <RescanDialog v-model:open="dialogOpen" :target="target" :project-id="project.currentId" @finished="reload" />
    <!-- 修图：修完回去再审，列表刷新后这一页离开 -->
    <ImageEditor v-if="editTarget" :files="[editTarget]" :file-id="editTarget.file_id" @close="editTarget = null" @saved="reload" />
  </section>
</template>
