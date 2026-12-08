<script setup lang="ts">
// 文件目录的 ⓘ 详情栏（M1-10；M17-5b 起默认收起，点工具栏的 ⓘ 才出现，收起时不挂载、不取快照和日志）：
// - 选中一个文件（M22-6 改版，设计稿 doclite-compare-sidebar.html）：左边小封面，右边文件名、"文件夹 · 第 n 页"（悬停看完整位置）、
//   审核状态小标签（待审橙、通过绿、驳回红，"· 第 n 轮"）和"已修图"；规格的一排小标签（SpecChips，DPI 低于 200 标橙色）；
//   "版本和审核"时间线（VersionTimeline，按 snapshots 每一版的 review，当前版本的状态按文件的 review_status；标题旁"版本历史 ›"、
//   旧版本"和当前对比"发 compare，页面在看原图里打开版本对比）；归类信息；文件日志（今年的时间不写年份）；最下面"技术信息 ▸"
//   （默认收起）：file_id、路径编码、存储（名称、key），"各版本的存储信息"打开快照历史对话框（snapshots 事件）。
//   快照和日志在选中后去抖 150 ms 再取（Shift 区间选择、方向键移动时不连发）。
// - 选中多个：数量和汇总（大小、低 DPI、无封面），图片信息经 image-info store 合批获取。
// - 什么都没选：当前文件夹的信息（位置、路径编码、原件位置、子项数）。
// - 当前文件夹可以编辑名称和备注（M1-12）。
// - M12-3：当前快照的内容和原图不一样的标"已修图"（按 snapshots 比 sha，同 batch 的 edited，M12-4c）；审的不是当前版本时
//   （修图、恢复不改已通过的状态）规格下面写"审的是 v2，当前 v3"（按 snapshots 每一版的 review）。
// 截图脚本用的属性：data-testid=detail-panel；detail-file-name、detail-file-where、detail-review（data-status）、detail-edited、
// spec-chips、detail-reviewed-version、版本和审核（见 VersionTimeline）、detail-open-history、file-logs、detail-tech-toggle
// （aria-expanded）、detail-tech、detail-file-id、detail-storage-key、open-snapshots；多选 selection-summary；文件夹 folder-info、
// edit-current-folder。
// - 单个文件的归类信息（M3-7，只读，用户决定 Q10）：CatalogPlacementInfo 自己取 files/{fid}/catalog，只给档号
//   （为空时"第 n 件"）、题名、第几页，没挂接时"未归类"；`refreshToken`、`catalogRefreshToken` 变了重新取。
import { LoaderCircleIcon, PencilIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import { getFileLogs, getFileSnapshots } from '@/api/files'
import { errorMessage, HANDLE_ALL } from '@/api/http'
import type { FileEntry, FileLog, FolderItem, SnapshotItem } from '@/api/types'
import CatalogPlacementInfo from '@/components/files/CatalogPlacementInfo.vue'
import FileCover from '@/components/files/FileCover.vue'
import FolderGlyph from '@/components/files/FolderGlyph.vue'
import SpecChips from '@/components/files/SpecChips.vue'
import VersionTimeline from '@/components/files/VersionTimeline.vue'
import { Button } from '@/components/ui/button'
import { formatDateTime, formatShortDateTime } from '@/lib/format'
import {
  formatBytes,
  isEditedSnapshot,
  isLowDpi,
  logActionLabel,
  LOW_DPI,
  logSummary,
  reviewedVersionNote,
  reviewStatusOf,
} from '@/lib/files'
import { useImageInfoStore } from '@/stores/image-info'

import type { Entry } from '@/components/files/entries'

const props = defineProps<{
  /** 最后点的条目（多选时也是它）。 */
  focus: Entry | null
  /** 全部选中的条目。 */
  selected: Entry[]
  /** 当前文件夹。 */
  folder: FolderItem | null
  /** 当前文件夹的位置（不含根），例如 `/2025 文书档案/盒 001`。 */
  location: string
  /** 当前文件夹的子文件夹数、文件数。 */
  counts: { folders: number; files: number }
  /** 变了就重新取快照和日志（SSE 说这个文件变了）。 */
  refreshToken: number
  /** M3-7：变了就重新取归类信息（收到 `catalog.changed`）。 */
  catalogRefreshToken?: number
  /** 文件在当前文件夹里是第几页（按扫描顺序）。 */
  pageOf?: Map<string, number>
}>()

const emit = defineEmits<{
  snapshots: [file: FileEntry]
  /** 在看原图里打开版本对比（M22-6）：pair 是两个 snapshot_id（左旧右当前），null 是默认的两版。 */
  compare: [file: FileEntry, pair: [string, string] | null]
  /** 编辑当前文件夹的名称和备注（M1-12；根文件夹只能改备注）。 */
  editFolder: []
}>()

const images = useImageInfoStore()

const single = computed(() => (props.selected.length === 1 ? props.focus : null))
const file = computed(() => (single.value?.kind === 'file' ? single.value.file : null))
const folderEntry = computed(() => (single.value?.kind === 'folder' ? single.value.folder : null))
const info = computed(() => (file.value ? images.get(file.value.file_id) : undefined))

// ---------- 单个文件：快照和日志 ----------

const snapshots = ref<SnapshotItem[] | null>(null)
const logs = ref<FileLog[] | null>(null)
const loading = ref(false)
const loadError = ref<string | null>(null)
let timer: ReturnType<typeof setTimeout> | null = null
let seq = 0
/** 快照和日志属于哪个文件（防止上一个文件的请求晚到、写进这个文件的面板）。 */
const loadedFor = ref<string | null>(null)

const current = computed(() =>
  loadedFor.value !== null && loadedFor.value === file.value?.file_id
    ? (snapshots.value?.[snapshots.value.length - 1] ?? null)
    : null,
)
/** "审的是 v2，当前 v3"（快照取到之后）。 */
const reviewedNote = computed(() => (current.value && file.value ? reviewedVersionNote(snapshots.value, file.value.review_status) : null))
/** 规格：快照取到之前先用 batch 的。 */
const spec = computed(() => current.value ?? info.value ?? null)
/** 当前文件夹的名字（根文件夹是项目名，location 是 `/`）。 */
const folderName = computed(() => props.location.split('/').filter(Boolean).at(-1) ?? props.folder?.folder_name ?? '')
/** 技术信息展开着（换文件不收起，免得来回点）。 */
const techOpen = ref(false)

/** 审核状态小标签的颜色。 */
const STATUS_TONE: Record<string, string> = { pending: 'orange', approved: 'green', rejected: 'red' }

/** 清空快照和日志，并让在途的请求作废。 */
function reset() {
  seq++
  snapshots.value = null
  logs.value = null
  loadedFor.value = null
  loading.value = false
  loadError.value = null
}

async function load(fileId: string) {
  const my = ++seq
  loading.value = true
  loadError.value = null
  try {
    const [s, l] = await Promise.all([getFileSnapshots(fileId, HANDLE_ALL), getFileLogs(fileId, HANDLE_ALL)])
    if (my !== seq || file.value?.file_id !== fileId) return
    snapshots.value = s.snapshots
    logs.value = l.logs
    loadedFor.value = fileId
  } catch (e) {
    if (my !== seq || file.value?.file_id !== fileId) return
    // 失败时不留旧内容（哪怕是同一个文件刷新失败），只显示错误。
    snapshots.value = null
    logs.value = null
    loadedFor.value = null
    loadError.value = errorMessage(e)
  } finally {
    if (my === seq) loading.value = false
  }
}

watch(
  () => [file.value?.file_id ?? null, file.value?.version_no, props.refreshToken] as const,
  ([fileId], old) => {
    if (timer) clearTimeout(timer)
    // 换了文件（或不再是单个文件）：马上清空，在途的请求作废；同一个文件刷新时先保留旧的内容。
    if (!fileId || old?.[0] !== fileId) reset()
    if (!fileId) return
    loading.value = true
    timer = setTimeout(() => void load(fileId), 150)
  },
  { immediate: true },
)
onBeforeUnmount(() => {
  if (timer) clearTimeout(timer)
  seq++
})

// ---------- 多选汇总 ----------

const selectedFiles = computed(() =>
  props.selected.filter((e): e is Extract<Entry, { kind: 'file' }> => e.kind === 'file').map((e) => e.file),
)
watch(
  () => (props.selected.length > 1 ? selectedFiles.value.map((f) => f.file_id) : []),
  (ids) => {
    if (ids.length) images.request(ids)
  },
)
const summary = computed(() => {
  let bytes = 0
  let known = 0
  let lowDpi = 0
  let noCover = 0
  for (const f of selectedFiles.value) {
    const i = images.get(f.file_id)
    if (!i) continue
    known++
    bytes += i.file_size
    if (isLowDpi(i.dpi)) lowDpi++
    if (!i.cover_url) noCover++
  }
  return { bytes, known, lowDpi, noCover, folders: props.selected.length - selectedFiles.value.length }
})
</script>

<template>
  <div class="flex flex-col gap-4 p-4 text-compact" data-testid="detail-panel">
    <!-- ===== 一个文件 ===== -->
    <template v-if="file">
      <!-- 封面（小）、文件名、"文件夹 · 第 n 页"、审核状态和"已修图" -->
      <div class="flex items-start gap-2.5">
        <FileCover
          :file-id="file.file_id"
          :info="info"
          compact
          class="w-16 shrink-0"
          @broken="images.reportBroken(file.file_id)"
        />
        <div class="min-w-0 flex-1">
          <div class="text-[15px] leading-snug font-semibold [overflow-wrap:anywhere] text-foreground" data-testid="detail-file-name">
            {{ file.file_name }}
          </div>
          <div class="mt-0.5 truncate text-xs text-muted-foreground" :title="props.location" data-testid="detail-file-where">
            {{ folderName }} · 第 {{ props.pageOf?.get(file.file_id) ?? file.sort_no }} 页
          </div>
          <div class="mt-1.5 flex flex-wrap gap-1">
            <span class="ui-pill" :class="STATUS_TONE[file.review_status] ?? ''" data-testid="detail-review" :data-status="file.review_status">
              {{ reviewStatusOf(file.review_status).label }}<template v-if="file.review_round"> · 第 {{ file.review_round }} 轮</template>
            </span>
            <span v-if="isEditedSnapshot(snapshots)" class="ui-pill" data-testid="detail-edited">已修图</span>
          </div>
        </div>
      </div>

      <div>
        <SpecChips v-if="spec" :spec="spec" :low-dpi="LOW_DPI" />
        <div v-if="reviewedNote" class="mt-1.5 text-xs text-warn" data-testid="detail-reviewed-version">{{ reviewedNote }}</div>
        <!-- 封面正常时不写；没有封面、取不到地址时写明原因。 -->
        <div v-if="info?.url_error" class="mt-1.5 text-xs">
          <span class="text-destructive">取不到图片地址</span>
          <span class="text-muted-foreground"> · {{ info.url_error.message }}</span>
        </div>
        <div v-else-if="info && !info.cover_url" class="mt-1.5 text-xs text-muted-foreground">无封面（上传时没有带封面）</div>
      </div>

      <!-- 版本和审核（M22-6） -->
      <div class="-mt-3">
        <VersionTimeline
          v-if="current && snapshots"
          :snapshots="snapshots"
          :status="file.review_status"
          @compare="(l, r) => emit('compare', file!, [l, r])"
        >
          <template #aside>
            <button
              v-if="snapshots.length > 1"
              type="button"
              class="font-medium text-primary hover:underline"
              title="打开看原图的版本对比"
              data-testid="detail-open-history"
              @click="emit('compare', file!, null)"
            >版本历史 ›</button>
          </template>
        </VersionTimeline>
        <p v-else-if="loading" class="mt-3 flex items-center gap-2 text-xs text-muted-foreground">
          <LoaderCircleIcon class="size-3 animate-spin" />正在取版本和审核…
        </p>
      </div>

      <CatalogPlacementInfo
        class="-mt-2"
        :file-id="file.file_id"
        :refresh-token="props.refreshToken + (props.catalogRefreshToken ?? 0)"
      />

      <section>
        <h3 class="mb-2 flex items-center gap-2 text-xs font-medium text-muted-foreground">
          文件日志
          <LoaderCircleIcon v-if="loading" class="size-3 animate-spin" />
        </h3>
        <p v-if="loadError" class="text-xs text-destructive">{{ loadError }}</p>
        <ol v-else-if="logs" class="flex flex-col gap-2.5" data-testid="file-logs">
          <li v-for="log in logs" :key="log.id" class="border-l-2 border-border pl-2.5">
            <div class="flex items-baseline gap-1.5">
              <span class="max-w-[65%] shrink-0 truncate font-medium text-foreground" :title="logActionLabel(log.action, log.detail)">{{ logActionLabel(log.action, log.detail) }}</span>
              <span class="truncate text-xs text-muted-foreground">{{ log.operator_name }}</span>
              <span class="ml-auto shrink-0 text-2xs text-muted-foreground" :title="formatDateTime(log.created_at)">{{ formatShortDateTime(log.created_at) }}</span>
            </div>
            <div v-if="logSummary(log)" class="mt-0.5 text-xs [overflow-wrap:anywhere] text-muted-foreground">{{ logSummary(log) }}</div>
          </li>
          <li v-if="logs.length === 0" class="text-xs text-muted-foreground">没有日志</li>
        </ol>
      </section>

      <!-- 技术信息（默认收起）：file_id、路径编码、存储；"各版本的存储信息"打开快照历史对话框 -->
      <section>
        <button
          type="button"
          class="text-xs text-muted-foreground hover:text-foreground"
          :aria-expanded="techOpen"
          data-testid="detail-tech-toggle"
          @click="techOpen = !techOpen"
        >技术信息 {{ techOpen ? '▾' : '▸' }}</button>
        <dl v-if="techOpen" class="kv mt-1.5 text-xs" data-testid="detail-tech">
          <dt>file_id</dt>
          <dd class="font-mono text-2xs break-all" data-testid="detail-file-id">{{ file.file_id }}</dd>
          <dt>路径编码</dt>
          <dd class="font-mono text-2xs break-all">{{ props.folder?.path_code }}</dd>
          <dt>存储</dt>
          <dd>
            <template v-if="current">
              {{ current.storage_profile_name }}
              <div class="mt-0.5 font-mono text-2xs break-all text-muted-foreground" data-testid="detail-storage-key">
                {{ current.storage_key }}
              </div>
            </template>
            <span v-else class="text-muted-foreground">—</span>
          </dd>
          <dt />
          <dd>
            <button type="button" class="font-medium text-primary hover:underline" data-testid="open-snapshots" @click="emit('snapshots', file)">
              各版本的存储信息
            </button>
          </dd>
        </dl>
      </section>
    </template>

    <!-- ===== 一个文件夹 ===== -->
    <template v-else-if="folderEntry">
      <div class="flex flex-col items-center gap-2 pt-2">
        <FolderGlyph class="size-16" :stroke-width="1.25" />
        <div class="text-sm font-semibold [overflow-wrap:anywhere] text-foreground">{{ folderEntry.folder_name }}</div>
      </div>
      <dl class="kv">
        <dt>位置</dt>
        <dd class="[overflow-wrap:anywhere]">{{ props.location === '/' ? '' : props.location }}/{{ folderEntry.folder_name }}</dd>
        <dt>路径编码</dt>
        <dd class="font-mono text-2xs break-all">{{ folderEntry.path_code }}</dd>
        <dt>原件</dt>
        <dd>{{ folderEntry.remark || '—' }}</dd>
        <dt>内容</dt>
        <dd>{{ folderEntry.folder_count }} 个文件夹 · {{ folderEntry.file_count }} 个文件</dd>
      </dl>
    </template>

    <!-- ===== 多选 ===== -->
    <template v-else-if="props.selected.length > 1">
      <div class="pt-2" data-testid="selection-summary">
        <div class="text-base font-semibold text-foreground">选中 {{ props.selected.length }} 项</div>
        <div class="mt-1 text-xs text-muted-foreground">
          <template v-if="summary.folders">{{ summary.folders }} 个文件夹、</template>{{ selectedFiles.length }} 个文件
        </div>
      </div>
      <dl v-if="selectedFiles.length" class="kv">
        <dt>合计大小</dt>
        <dd>
          {{ formatBytes(summary.bytes) }}
          <span v-if="summary.known < selectedFiles.length" class="text-xs text-muted-foreground">
            （已统计 {{ summary.known }}/{{ selectedFiles.length }}）
          </span>
        </dd>
        <dt>低 DPI</dt>
        <dd :class="summary.lowDpi ? 'text-warn' : ''">{{ summary.lowDpi }} 个</dd>
        <dt>无封面</dt>
        <dd>{{ summary.noCover }} 个</dd>
      </dl>
    </template>

    <!-- ===== 没选：当前文件夹 ===== -->
    <template v-else-if="props.folder">
      <div class="flex flex-col items-center gap-2 pt-2">
        <FolderGlyph class="size-16" :stroke-width="1.25" />
        <div class="text-sm font-semibold [overflow-wrap:anywhere] text-foreground">{{ props.folder.folder_name }}</div>
        <div class="text-xs text-muted-foreground">当前文件夹</div>
      </div>
      <dl class="kv" data-testid="folder-info">
        <dt>位置</dt>
        <dd class="[overflow-wrap:anywhere]">{{ props.location }}</dd>
        <dt>路径编码</dt>
        <dd class="font-mono text-2xs break-all">{{ props.folder.path_code }}</dd>
        <dt>原件</dt>
        <dd>{{ props.folder.remark || '—' }}</dd>
        <dt>内容</dt>
        <dd>{{ props.counts.folders }} 个文件夹 · {{ props.counts.files }} 个文件</dd>
        <dt>创建</dt>
        <dd>{{ formatDateTime(props.folder.created_at) }}</dd>
      </dl>
      <Button variant="outline" size="sm" data-testid="edit-current-folder" @click="emit('editFolder')">
        <PencilIcon />{{ props.folder.parent_id ? '编辑名称和备注' : '修改备注' }}
      </Button>
    </template>
  </div>
</template>

<style scoped>
.kv {
  display: grid;
  grid-template-columns: 4.5em minmax(0, 1fr);
  gap: 6px 10px;
}
.kv dt {
  color: var(--muted-foreground);
  font-size: 12px;
  line-height: 20px;
}
.kv dd {
  color: var(--foreground);
  line-height: 20px;
}
</style>
