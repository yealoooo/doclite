<script setup lang="ts">
// /files 右键"查看原图"（M2-4，用户决定 Q11）：全屏层里用 ImageViewer 看原图。
// - 打开时看右键的那个文件；左右两个按钮在当前文件夹的文件之间切换（换图时上一张的请求一起取消）。
// - 图片信息经 image-info store 取（batch，壳里因此记下来源）；当前这张和前后各一张一起取。
// - 版本号大于 1 时工具栏有"版本历史"（M22-6 起的名字，原来叫"对比上一版"；CompareViewer，useSnapshotCompare）：两侧取自 snapshots
//   接口；默认左边是最近一次被驳回的版本（文件日志里最近一条 reject 的 version_no，比当前小），没有驳回记录时取前一个版本；两侧的
//   驳回原因也取自文件日志。角标是"v<n> · 类型"，当前版本加"· 当前"。
// - comparePair（M22-6）：打开时直接进对比（文件目录详情栏的"版本历史 ›"传 'default'，"和当前对比"传那两版）。
// - 工具栏：适合窗口、100%、缩放、旋转查看（不保存）、版本历史、修图（editable 时，发 edit，调用方进编辑器）、
//   下载原图。键盘只有 Esc 关闭（审核台的键位在 M2-6）。
// - 版本对比（M22-2，客户端有能力 imageops5 时）：对比换成 VersionCompare（并排、滑动、洋葱皮、差异，几步和位置，在它上面一行选两版；
//   V 在洋葱皮里切换），工具栏只留"退出对比"。
import {
  ChevronLeftIcon,
  ChevronRightIcon,
  Columns2Icon,
  DownloadIcon,
  HistoryIcon,
  LayersIcon,
  LoaderCircleIcon,
  SlidersHorizontalIcon,
  XIcon,
} from '@lucide/vue'
import { DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, ref, watch } from 'vue'

import { getFileLogs, getFileSnapshots } from '@/api/files'
import type { FileEntry, FileLog, SnapshotItem } from '@/api/types'
import CompareViewer, { type CompareSide, type CompareSideKey } from '@/components/viewer/CompareViewer.vue'
import VersionCompare from '@/components/viewer/VersionCompare.vue'
import ImageViewer, { type ViewerStatus, type ViewerView } from '@/components/viewer/ImageViewer.vue'
import { staleInfo, viewerModeLabel, viewerStatusText } from '@/components/viewer/viewer-status'
import ViewerToolbar from '@/components/viewer/ViewerToolbar.vue'
import { useSnapshotCompare } from '@/composables/useSnapshotCompare'
import { formatSpec, snapshotLabel } from '@/lib/files'
import { currentOriginalUrl, openOriginal } from '@/lib/original'
import type { ViewerImageInfo } from '@/lib/viewer/load-original'
import { useImageInfoStore } from '@/stores/image-info'
import { HANDLE_ALL } from '@/api/http'

// 布尔型的 prop 不传时 Vue 按 false 处理，canReadLogs 的默认值要显式写成 true（M5-3：原来 /files 的对比一直不取日志，
// 左侧只显示"上一版"、没有驳回原因）。
const props = withDefaults(defineProps<{
  /** 当前文件夹里的文件（按列表的顺序），左右切换在它们之间。 */
  files: FileEntry[]
  /** 打开时看哪个文件。 */
  fileId: string | null
  /**
   * 能读文件日志（files 菜单）：对比时用它找"上一轮"和驳回原因。默认 true（/files 本身要 files 菜单）；归类页（M3-6）
   * 没有 files 菜单的人传 false，不调 `/logs`（403 forbidden 会走全局处理、跳无权提示页），按前一版对比、不显示原因。
   */
  canReadLogs?: boolean
  /** 工具栏上有"修图"（M12-3，/files）。 */
  editable?: boolean
  /** 打开时直接进对比（M22-6）：'default' 是默认的两版，给两个 snapshot_id 是这两版（左旧右新）。 */
  comparePair?: readonly [string, string] | 'default' | null
}>(), { canReadLogs: true, editable: false, comparePair: null })
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{
  /** 修这一页（调用方进编辑器）。 */
  edit: [fileId: string]
}>()

const images = useImageInfoStore()

const currentId = ref<string | null>(null)
const index = computed(() => props.files.findIndex((f) => f.file_id === currentId.value))
const entry = computed(() => props.files[index.value] ?? null)
const info = computed(() => (currentId.value ? images.get(currentId.value) : undefined))
const missing = computed(() => !!currentId.value && images.isMissing(currentId.value))

const cmp = useSnapshotCompare({
  refetch: (fid) => getFileSnapshots(fid, HANDLE_ALL).then((r) => r.snapshots),
  onStale: (fid) => images.reportBroken(fid),
})
const { pair: compareSides, mode: compareMode, showing: compareShowing, loading: compareLoading, error: compareError } = cmp
/** 正在对比（含正在取、出错）。 */
const compare = cmp.active

watch(
  () => [open.value, props.fileId, props.comparePair] as const,
  ([isOpen, fileId, pair]) => {
    if (!isOpen) return
    currentId.value = fileId
    cmp.close()
    if (pair) openCompare(pair === 'default' ? undefined : [pair[0], pair[1]])
  },
  { immediate: true },
)

// 当前这张和前后各一张的图片信息（前后两张先取好，切换时不用等 batch）。
watch(
  () => [open.value, currentId.value, index.value] as const,
  ([isOpen, id, i]) => {
    if (!isOpen || !id) return
    const ids = [id]
    if (i > 0) ids.push(props.files[i - 1]!.file_id)
    if (i >= 0 && i < props.files.length - 1) ids.push(props.files[i + 1]!.file_id)
    images.request(ids)
  },
  { immediate: true },
)

function go(delta: number) {
  const i = index.value + delta
  if (i < 0 || i >= props.files.length) return
  currentId.value = props.files[i]!.file_id
  cmp.close()
}

// ---------- 查看器 ----------

const viewerRef = ref<InstanceType<typeof ImageViewer> | null>(null)
const compareRef = ref<InstanceType<typeof CompareViewer> | null>(null)
/** M22-2 的版本对比（客户端有能力 imageops5 时代替 compareRef）。 */
const richRef = ref<InstanceType<typeof VersionCompare> | null>(null)
const status = ref<ViewerStatus | null>(null)
const view = ref<ViewerView | null>(null)

/**
 * 查看器的状态。图片信息过期时让 image-info store 重取一次 batch（壳因此重新记下来源），用户点"重试"时用新的信息。
 */
function onStatus(s: ViewerStatus) {
  status.value = s
  if (staleInfo(s) && currentId.value) images.reportBroken(currentId.value)
}

/** 工具栏的操作发给当前显示的查看器（对比时两侧一起）。 */
function target() {
  if (!compare.value) return viewerRef.value
  return cmp.rich ? richRef.value : compareRef.value
}

const statusText = computed(() => viewerStatusText(status.value))
const modeLabel = computed(() => viewerModeLabel(status.value))

// ---------- 版本历史（对比） ----------

function sideOf(s: SnapshotItem, label: string, logs: FileLog[]): CompareSide {
  // 日志新的在前：同一个版本被驳回多次（撤回通过后再驳回）时取最近一次。
  const r = logs.find((l) => l.action === 'reject' && l.detail.version_no === s.version_no)
  const reasons = Array.isArray(r?.detail.reasons) ? (r.detail.reasons as unknown[]).map(String) : null
  const comment = typeof r?.detail.comment === 'string' ? r.detail.comment : null
  return { info: s as ViewerImageInfo, versionNo: s.version_no, label, rejectReasons: reasons, rejectComment: comment }
}

/** 打开对比：不给 pair 时左边是上一轮被驳回的版本（没有时前一版），右边是当前版本；给了是选的两版（M22-2）。 */
function openCompare(pair?: [string, string]) {
  const fid = currentId.value
  if (!fid) return
  void cmp.open(async () => {
    const [snaps, logs] = await Promise.all([
      getFileSnapshots(fid, HANDLE_ALL),
      // 没有 files 菜单之外的权限问题时日志都能取到；取不到就不显示驳回原因。
      props.canReadLogs === false
        ? Promise.resolve([] as FileLog[])
        : getFileLogs(fid, HANDLE_ALL).then(
            (r) => r.logs,
            () => [] as FileLog[],
          ),
    ])
    const list = snaps.snapshots
    const cur = list[list.length - 1]
    if (!cur || list.length < 2) return '这个文件只有一个版本，没有可以对比的'
    // 角标："v<n> · 类型"，当前版本加"· 当前"（M22-6）。
    const label = (s: SnapshotItem) => `${snapshotLabel(s)}${s.snapshot_id === cur.snapshot_id ? ' · 当前' : ''}`
    if (pair) {
      const l = list.find((s) => s.snapshot_id === pair[0])
      const r = list.find((s) => s.snapshot_id === pair[1])
      if (!l || !r) return '取不到选的版本，请重新打开对比'
      return { fileId: fid, left: sideOf(l, label(l), logs), right: sideOf(r, label(r), logs), snapshots: list }
    }
    const lastReject = logs.find(
      (l) => l.action === 'reject' && typeof l.detail.version_no === 'number' && l.detail.version_no < cur.version_no,
    )
    const prevNo = (lastReject?.detail.version_no as number | undefined) ?? cur.version_no - 1
    const prev = list.find((s) => s.version_no === prevNo) ?? list[list.length - 2]!
    return { fileId: fid, left: sideOf(prev, label(prev), logs), right: sideOf(cur, label(cur), logs), snapshots: list }
  })
}

function onCompareStatus(_side: CompareSideKey, s: ViewerStatus) {
  cmp.onSideStatus(s)
}

// ---------- 下载原图 ----------

async function downloadOriginal() {
  if (currentId.value) await openOriginal(await currentOriginalUrl(currentId.value))
}

async function onCompareDownload(side: CompareSideKey) {
  await openOriginal(await cmp.sideOriginal(side))
}

const title = computed(() => entry.value?.file_name ?? '查看原图')
const spec = computed(() => (info.value ? formatSpec(info.value) : ''))
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-50 bg-black/40" />
      <DialogContent
        class="fixed inset-3 z-50 flex flex-col overflow-hidden rounded-xl bg-background shadow-overlay outline-none"
        data-testid="original-viewer"
        :data-file-id="currentId ?? undefined"
        :data-compare="compare ? 'on' : 'off'"
        @open-auto-focus.prevent
      >
        <!-- 标题行 -->
        <div class="flex h-11 shrink-0 items-center gap-2 border-b px-3">
          <DialogTitle class="min-w-0 truncate text-sm font-medium" data-testid="viewer-title">{{ title }}</DialogTitle>
          <DialogDescription class="shrink-0 font-mono text-xs text-muted-foreground">
            <template v-if="index >= 0">{{ index + 1 }} / {{ props.files.length }}</template>
            <template v-if="entry"> · v{{ entry.version_no }}</template>
          </DialogDescription>
          <div class="flex-1" />
          <button
            type="button"
            class="viewer-tool"
            :disabled="index <= 0"
            data-testid="viewer-prev"
            title="上一个文件"
            @click="go(-1)"
          >
            <ChevronLeftIcon class="size-4" />上一个
          </button>
          <button
            type="button"
            class="viewer-tool"
            :disabled="index < 0 || index >= props.files.length - 1"
            data-testid="viewer-next"
            title="下一个文件"
            @click="go(1)"
          >
            下一个<ChevronRightIcon class="size-4" />
          </button>
          <span class="mx-1 h-4 w-px bg-border" />
          <button type="button" class="viewer-tool" data-testid="viewer-close" title="关闭（Esc）" @click="open = false">
            <XIcon class="size-4" />
          </button>
        </div>

        <ViewerToolbar
          :view="view"
          :disabled="!currentId"
          @fit="target()?.fit()"
          @actual="target()?.actualSize()"
          @zoom-in="target()?.zoomIn()"
          @zoom-out="target()?.zoomOut()"
          @rotate-left="target()?.rotateLeft()"
          @rotate-right="target()?.rotateRight()"
        >
          <template #end>
            <span class="mx-1 h-4 w-px bg-border" />
            <template v-if="!compare">
              <button
                v-if="entry && entry.version_no > 1"
                type="button"
                class="viewer-tool"
                data-testid="viewer-compare"
                title="版本历史：各版本做了什么，两版对比"
                @click="openCompare()"
              >
                <HistoryIcon class="size-3.5" />版本历史
              </button>
            </template>
            <template v-else-if="cmp.rich">
              <button type="button" class="viewer-tool" data-testid="compare-close" @click="cmp.close()">退出对比</button>
            </template>
            <template v-else>
              <button
                type="button"
                class="viewer-tool"
                :class="{ on: compareMode === 'side' }"
                data-testid="compare-mode-side"
                @click="compareMode = 'side'"
              >
                <Columns2Icon class="size-3.5" />左右并排
              </button>
              <button
                type="button"
                class="viewer-tool"
                :class="{ on: compareMode === 'toggle' }"
                data-testid="compare-mode-toggle"
                title="两张叠在同一个位置，切换着看"
                @click="compareMode = 'toggle'"
              >
                <LayersIcon class="size-3.5" />同位切换
              </button>
              <button type="button" class="viewer-tool" data-testid="compare-close" @click="cmp.close()">退出对比</button>
            </template>
            <template v-if="props.editable">
              <span class="mx-1 h-4 w-px bg-border" />
              <button
                type="button"
                class="viewer-tool"
                :disabled="!currentId"
                title="修图：进入编辑器，完成后存成这一页的新版本"
                data-testid="viewer-edit"
                @click="currentId && emit('edit', currentId)"
              >
                <SlidersHorizontalIcon class="size-3.5" />修图
              </button>
            </template>
            <div class="flex-1" />
            <button type="button" class="viewer-tool" data-testid="viewer-download-original" @click="downloadOriginal()">
              <DownloadIcon class="size-3.5" />下载原图
            </button>
          </template>
        </ViewerToolbar>

        <!-- 查看区 -->
        <div class="relative flex min-h-0 flex-1">
          <div v-if="missing" class="flex flex-1 items-center justify-center bg-canvas text-sm text-muted-foreground">
            文件已不存在（可能刚被删除或移走）
          </div>
          <template v-else-if="compare">
            <div v-if="compareLoading" class="flex flex-1 items-center justify-center gap-2 bg-canvas text-sm text-muted-foreground">
              <LoaderCircleIcon class="size-4 animate-spin" />正在取各个版本…
            </div>
            <div v-else-if="compareError" class="flex flex-1 items-center justify-center bg-canvas text-sm text-destructive">
              {{ compareError }}
            </div>
            <VersionCompare
              v-else-if="compareSides && cmp.rich"
              ref="richRef"
              :cmp="cmp"
              key-v
              @pick="(l, r) => openCompare([l, r])"
              @status="onCompareStatus"
              @view="(v) => (view = v)"
              @download="onCompareDownload"
            />
            <CompareViewer
              v-else-if="compareSides"
              ref="compareRef"
              v-model:mode="compareMode"
              v-model:showing="compareShowing"
              :file-id="compareSides.fileId"
              :left="compareSides.left"
              :right="compareSides.right"
              @status="onCompareStatus"
              @view="(v) => (view = v)"
              @download="onCompareDownload"
            />
          </template>
          <ImageViewer
            v-else
            ref="viewerRef"
            class="min-w-0 flex-1"
            :file-id="currentId"
            :info="info"
            @status="onStatus"
            @view="(v) => (view = v)"
            @download="downloadOriginal()"
          />
        </div>

        <!-- 状态栏 -->
        <div
          class="flex h-7 shrink-0 items-center gap-3.5 overflow-hidden border-t bg-background px-3 font-mono text-2xs whitespace-nowrap text-muted-foreground"
          data-testid="viewer-statusbar"
        >
          <span v-if="entry" class="truncate">{{ entry.file_name }}</span>
          <span v-if="spec">{{ spec }}</span>
          <span v-if="!compare && modeLabel">{{ modeLabel }}</span>
          <span class="flex-1" />
          <span v-if="!compare">{{ statusText }}</span>
          <span v-if="view?.zoom != null">{{ Math.round(view.zoom * 100) }}%</span>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
