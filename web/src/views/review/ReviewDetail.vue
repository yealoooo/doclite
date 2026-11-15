<script setup lang="ts">
// 审核台右边的详情栏（M2-6；M17-4 改版，requirements 5.8"审核台"：默认收起，点 ⓘ 从右边滑出）：文件信息、上次驳回、
// 版本、审核记录、归类信息、下载原图。数据由页面取好传进来（snapshots、files/{fid}/reviews、batch），这里只显示。
// - 版本：新的在上，当前版本标"当前"；每个版本写怎么来的、时间和审它的结果（通过：某人 / 驳回：原因），尺寸等规格在
//   悬停提示里。点一个旧版本 =
//   和当前版本对比；有三个以上版本时每行多一个勾选框，勾两个可以对比任意两版（Q2："可以选任意两个版本对比"）。
// - 审核记录：files/{fid}/reviews 的全部行（按分配的先后），已取消的（改派、删除留下的）默认隐藏，可以展开。
// - M12-3：审的不是当前版本时（修图、恢复不改已通过的状态）写"审的是 v2，当前 v3"（testid review-reviewed-version）。
// - M3-7：最后是"归类信息"（CatalogPlacementInfo，自己取 files/{fid}/catalog；`catalogRefresh` 变了重新取），只给档号、
//   题名、第几页（用户决定 Q10）。testid catalog-info。
// 截图脚本用的属性：data-testid=review-detail（data-file-id、data-state）；prev-reject（data-version）；
// snapshot-item（data-version、data-current、data-picked、data-comparing）；snapshot-pick；compare-picked；
// review-record（data-status、data-result）；show-cancelled；detail-download。
import { DownloadIcon, LoaderCircleIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'

import type { FileImageItem, FileReviewRow, FileReviews, MyReviewItem, SnapshotItem } from '@/api/types'
import CatalogPlacementInfo from '@/components/files/CatalogPlacementInfo.vue'
import { formatDateTime } from '@/lib/format'
import { colorModeLabel, formatBytes, formatSpec, reviewedVersionNote, snapshotTypeLabel } from '@/lib/files'
import { rejectReasonsText } from '@/lib/reject-reasons'
import { reviewRowLabel } from '@/lib/reviews'

import { resultForSnapshot } from './review-file'

const props = defineProps<{
  item: MyReviewItem | null
  /** 当前版本的图片信息（batch）。 */
  info: FileImageItem | undefined
  snapshots: SnapshotItem[] | null
  reviews: FileReviews | null
  state: 'idle' | 'loading' | 'ready' | 'error'
  error: string | null
  prevReject: FileReviewRow | null
  lowDpiThreshold: number
  /** 正在对比的两个快照（snapshot_id），时间线上标出来。 */
  comparing: readonly [string, string] | null
  /** M3-7：变了就重新取归类信息。 */
  catalogRefresh?: number
}>()

const emit = defineEmits<{
  /** 对比这两个版本（左、右的 snapshot_id，左边是旧的）。 */
  compare: [left: string, right: string]
  download: []
  retry: []
}>()

const showCancelled = ref(false)
/** 勾来对比的版本（最多两个）。 */
const picked = ref<string[]>([])

const ordered = computed(() => [...(props.snapshots ?? [])].reverse())
const currentSid = computed(() => props.snapshots?.[props.snapshots.length - 1]?.snapshot_id ?? null)
const rows = computed(() => props.reviews?.reviews ?? [])
const cancelledCount = computed(() => rows.value.filter((r) => r.status === 'cancelled').length)
const shownRows = computed(() => (showCancelled.value ? rows.value : rows.value.filter((r) => r.status !== 'cancelled')))
const prevVersion = computed(() => props.prevReject?.version_no ?? null)

// 换了文件、版本变了：勾选清掉。
watch(
  () => [props.item?.file_id ?? null, props.snapshots?.map((s) => s.snapshot_id).join(',') ?? ''] as const,
  () => {
    picked.value = []
  },
)
watch(
  () => props.item?.file_id ?? null,
  () => {
    showCancelled.value = false
  },
)

function togglePick(sid: string) {
  const list = picked.value.filter((x) => x !== sid)
  if (list.length === picked.value.length) {
    list.push(sid)
    // 最多两个：再勾第三个时去掉最早勾的那个。
    while (list.length > 2) list.shift()
  }
  picked.value = list
}

const pickedPair = computed(() => {
  if (picked.value.length !== 2 || !props.snapshots) return null
  const a = props.snapshots.find((s) => s.snapshot_id === picked.value[0])
  const b = props.snapshots.find((s) => s.snapshot_id === picked.value[1])
  if (!a || !b) return null
  return a.version_no < b.version_no ? ([a, b] as const) : ([b, a] as const)
})

function snapshotNote(s: SnapshotItem): string {
  const r = resultForSnapshot(rows.value, s.snapshot_id)
  if (!r) return ''
  if (r.result === 'approved') return `通过：${r.reviewer_name}`
  return `驳回：${rejectReasonsText(r.reject_reasons)}`
}

function isComparing(sid: string): boolean {
  return !!props.comparing && props.comparing.includes(sid)
}

const reviewedNote = computed(() => reviewedVersionNote(props.snapshots, props.item?.review_status))
const lowDpi = computed(() => props.info?.dpi != null && props.info.dpi < props.lowDpiThreshold)
const formatName = computed(() => {
  const m = props.info?.mime_type ?? ''
  if (m === 'image/jpeg') return 'JPEG'
  if (m === 'image/png') return 'PNG'
  if (m === 'image/tiff') return 'TIFF'
  if (m === 'image/bmp') return 'BMP'
  if (m === 'image/gif') return 'GIF'
  if (m === 'image/webp') return 'WebP'
  return m || '—'
})

/** 点一个版本：和当前版本对比（点的就是当前版本时不做）。 */
function compareWithCurrent(s: SnapshotItem) {
  if (currentSid.value && s.snapshot_id !== currentSid.value) emit('compare', s.snapshot_id, currentSid.value)
}
</script>

<template>
  <div class="px-4 pt-3.5 pb-4 text-sm" data-testid="review-detail" :data-file-id="props.item?.file_id" :data-state="props.state">
    <template v-if="props.item">
      <!-- 文件 -->
      <h4 class="!mt-0">文件</h4>
      <div class="ui-kv" data-testid="review-file-info">
        <span>名称</span>
        <span class="min-w-0 break-all" data-testid="review-file-name">{{ props.item.file_name }}</span>
        <span>位置</span>
        <span class="min-w-0 break-all">{{ props.item.folder_path.split('/').join(' / ') }}</span>
        <template v-if="props.info">
          <span>尺寸</span>
          <span>{{ props.info.width_px ?? '—' }} × {{ props.info.height_px ?? '—' }}</span>
          <span>分辨率</span>
          <span>
            {{ props.info.dpi != null ? `${props.info.dpi} dpi` : '—' }}
            <span v-if="lowDpi" class="text-warn" data-testid="review-low-dpi">不足（低于 {{ props.lowDpiThreshold }}）</span>
          </span>
          <span>色彩</span>
          <span>{{ colorModeLabel(props.info.color_mode) }}</span>
          <span>格式</span>
          <span>{{ formatName }} · {{ formatBytes(props.info.file_size) }}</span>
        </template>
        <span>版本</span>
        <span>
          v{{ props.info?.version_no ?? props.item.version_no }}
          <span v-if="props.item.review_round > 1" data-testid="review-round"> · 第 {{ props.item.review_round }} 轮</span>
        </span>
      </div>
      <div v-if="reviewedNote" class="mt-1 text-xs text-warn" data-testid="review-reviewed-version">{{ reviewedNote }}</div>

      <!-- 上次驳回 -->
      <template v-if="props.prevReject && props.item.review_round > 1">
        <h4>上次驳回</h4>
        <div data-testid="prev-reject" :data-version="prevVersion ?? undefined">
          <div>
            {{ rejectReasonsText(props.prevReject.reject_reasons) }}<template v-if="prevVersion"> · v{{ prevVersion }}</template>
          </div>
          <div v-if="props.prevReject.comment" class="break-words text-muted-foreground">{{ props.prevReject.comment }}</div>
          <div class="text-xs text-muted-foreground">{{ props.prevReject.reviewer_name }} · {{ formatDateTime(props.prevReject.reviewed_at) }}</div>
        </div>
      </template>

      <div v-if="props.state === 'loading' && !props.snapshots" class="mt-3 flex items-center gap-2 text-xs text-muted-foreground">
        <LoaderCircleIcon class="size-3.5 animate-spin" />正在取版本和审核记录…
      </div>
      <div v-else-if="props.state === 'error'" class="mt-3 text-xs text-destructive">
        {{ props.error ?? '取不到版本和审核记录' }}
        <button type="button" class="ml-1 underline" @click="emit('retry')">重试</button>
      </div>

      <!-- 版本 -->
      <template v-if="props.snapshots">
        <h4>版本</h4>
        <div
          v-for="s in ordered"
          :key="s.snapshot_id"
          class="flex items-start gap-2 border-b py-1.5 last:border-0"
          data-testid="snapshot-item"
          :data-version="s.version_no"
          :data-current="s.snapshot_id === currentSid ? 'true' : undefined"
          :data-picked="picked.includes(s.snapshot_id) ? 'true' : undefined"
          :data-comparing="isComparing(s.snapshot_id) ? 'true' : undefined"
        >
          <button
            type="button"
            class="min-w-0 flex-1 text-left disabled:cursor-default"
            :class="s.snapshot_id === currentSid ? '' : 'hover:text-primary'"
            :disabled="s.snapshot_id === currentSid"
            :title="formatSpec(s)"
            data-testid="snapshot-compare"
            @mousedown.prevent
            @click="compareWithCurrent(s)"
          >
            <div class="flex items-baseline gap-1.5">
              <span :class="isComparing(s.snapshot_id) ? 'font-medium text-primary' : ''">v{{ s.version_no }} · {{ snapshotTypeLabel(s.snapshot_type) }}</span>
              <span v-if="s.snapshot_id === currentSid" class="text-xs text-muted-foreground">当前</span>
              <span class="flex-1" />
              <span class="shrink-0 text-xs text-muted-foreground">{{ formatDateTime(s.created_at) }}</span>
            </div>
            <div class="truncate text-xs text-muted-foreground">
              {{ s.created_by_name ?? '系统' }}<template v-if="snapshotNote(s)"> · {{ snapshotNote(s) }}</template>
            </div>
          </button>
          <input
            v-if="ordered.length > 2"
            type="checkbox"
            class="mt-1 size-3.5 shrink-0 accent-[var(--primary)]"
            :checked="picked.includes(s.snapshot_id)"
            :aria-label="`选 v${s.version_no} 来对比`"
            data-testid="snapshot-pick"
            @change="togglePick(s.snapshot_id)"
          />
        </div>
        <button
          v-if="pickedPair"
          type="button"
          class="mt-1.5 h-7 w-full rounded-[7px] bg-fill text-sm font-medium hover:bg-fill-strong"
          data-testid="compare-picked"
          @mousedown.prevent
          @click="emit('compare', pickedPair[0].snapshot_id, pickedPair[1].snapshot_id)"
        >
          对比 v{{ pickedPair[0].version_no }} 和 v{{ pickedPair[1].version_no }}
        </button>
      </template>

      <!-- 审核记录 -->
      <template v-if="props.reviews">
        <h4 class="flex items-center">
          审核记录
          <span class="flex-1" />
          <button
            v-if="cancelledCount"
            type="button"
            class="font-normal hover:text-foreground"
            data-testid="show-cancelled"
            @click="showCancelled = !showCancelled"
          >{{ showCancelled ? '隐藏已取消的' : `已取消 ${cancelledCount}` }}</button>
        </h4>
        <p v-if="!shownRows.length" class="text-xs text-muted-foreground">没有审核记录</p>
        <div
          v-for="r in shownRows"
          :key="r.assignment_id"
          class="border-b py-1.5 last:border-0"
          data-testid="review-record"
          :data-status="r.status"
          :data-result="r.result ?? undefined"
        >
          <div class="flex items-baseline gap-1.5">
            <span :class="r.result === 'rejected' && r.status !== 'cancelled' ? 'text-destructive' : r.status === 'cancelled' ? 'text-muted-foreground' : ''">
              {{ reviewRowLabel(r) }}<template v-if="r.reject_reasons.length"> · {{ rejectReasonsText(r.reject_reasons) }}</template>
            </span>
            <span class="flex-1" />
            <span class="shrink-0 text-xs text-muted-foreground">{{ r.reviewer_name }}</span>
          </div>
          <div v-if="r.comment" class="break-words text-xs text-muted-foreground">{{ r.comment }}</div>
          <div class="text-xs text-muted-foreground">
            <template v-if="r.version_no">审 v{{ r.version_no }} · </template>{{ formatDateTime(r.reviewed_at ?? r.assigned_at) }}
            <span :title="`${r.assigned_by_name} 分配于 ${formatDateTime(r.assigned_at)}`"> · {{ r.assigned_by_name }} 分配</span>
          </div>
        </div>
      </template>

      <!-- 归类信息（M3-7，只读） -->
      <div class="mt-3">
        <CatalogPlacementInfo :file-id="props.item.file_id" :refresh-token="props.catalogRefresh ?? 0" />
      </div>

      <button
        type="button"
        class="mt-4 inline-flex h-7 w-full items-center justify-center gap-1.5 rounded-[7px] bg-fill text-sm font-medium hover:bg-fill-strong"
        data-testid="detail-download"
        @mousedown.prevent
        @click="emit('download')"
      >
        <DownloadIcon class="size-3.5" />下载原图
      </button>
    </template>
  </div>
</template>
