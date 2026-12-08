<script setup lang="ts">
// 审核台右边的详情栏（M2-6；M17-4 改版，requirements 5.8"审核台"：默认收起，点 ⓘ 从右边滑出；M22-6 改版，设计稿
// doclite-compare-sidebar.html）。数据由页面取好传进来（snapshots、files/{fid}/reviews、batch），这里只显示。
// - 上面：文件名（大一号），下面灰色小字写位置；尺寸、dpi、色彩、格式 · 大小并成一排小标签（SpecChips，dpi 不足的标橙色）。
// - "版本和审核"（VersionTimeline，标题右边"第 n 轮"）：版本新的在上，每版挂它的审核结果（驳回原因小标签和说明的引用框、通过、
//   当前版本待审），分配人、分配时间在悬停提示里；上次驳回的那一版（第 2 轮起）是 prev-reject。旧版本"和当前对比"，正在对比的那版
//   框出来；三个以上版本时每版多一个勾选框，勾两个可以对比任意两版（Q2："可以选任意两个版本对比"）。
// - 已取消的分配行（改派、删除留下的）默认隐藏，时间线下面"已取消 n 条 ▸"展开。
// - M12-3：审的不是当前版本时（修图、恢复不改已通过的状态）写"审的是 v2，当前 v3"（testid review-reviewed-version）。
// - M3-7：最后是"归类信息"（CatalogPlacementInfo，自己取 files/{fid}/catalog；`catalogRefresh` 变了重新取），只给档号、
//   题名、第几页（用户决定 Q10）。testid catalog-info。
// 截图脚本用的属性：data-testid=review-detail（data-file-id、data-state）；review-file-name；review-file-info（规格的小标签）；
// review-low-dpi；review-round；review-reviewed-version；时间线里的 version-timeline、snapshot-item（data-version、data-current、
// data-result、data-picked、data-comparing）、prev-reject（data-version）、review-record（data-status、data-result）、snapshot-compare、
// snapshot-pick、compare-picked（见 VersionTimeline）；show-cancelled；已取消的 review-record（data-status=cancelled）；detail-download。
import { DownloadIcon, LoaderCircleIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'

import type { FileImageItem, FileReviewRow, FileReviews, MyReviewItem, SnapshotItem } from '@/api/types'
import CatalogPlacementInfo from '@/components/files/CatalogPlacementInfo.vue'
import SpecChips from '@/components/files/SpecChips.vue'
import VersionTimeline from '@/components/files/VersionTimeline.vue'
import { reviewedVersionNote } from '@/lib/files'
import { formatDateTime, formatShortDateTime } from '@/lib/format'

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

const rows = computed(() => props.reviews?.reviews ?? [])
const cancelled = computed(() => rows.value.filter((r) => r.status === 'cancelled'))
/** 上次驳回的那一版（第 2 轮起）。 */
const prevRejectSid = computed(() => (props.item && props.item.review_round > 1 ? (props.prevReject?.snapshot_id ?? null) : null))

watch(
  () => props.item?.file_id ?? null,
  () => {
    showCancelled.value = false
  },
)

const reviewedNote = computed(() => reviewedVersionNote(props.snapshots, props.item?.review_status))
const round = computed(() => props.reviews?.review_round ?? props.item?.review_round ?? 0)
</script>

<template>
  <div class="px-4 pt-3.5 pb-4 text-sm" data-testid="review-detail" :data-file-id="props.item?.file_id" :data-state="props.state">
    <template v-if="props.item">
      <!-- 文件名、位置、规格 -->
      <div class="text-[15px] leading-snug font-semibold break-all" data-testid="review-file-name">{{ props.item.file_name }}</div>
      <div class="mt-0.5 text-xs break-all text-muted-foreground">{{ props.item.folder_path.split('/').join(' / ') }}</div>
      <SpecChips
        v-if="props.info"
        class="mt-2.5"
        :spec="props.info"
        :low-dpi="props.lowDpiThreshold"
        low-testid="review-low-dpi"
        data-testid="review-file-info"
      />
      <div v-if="reviewedNote" class="mt-1.5 text-xs text-warn" data-testid="review-reviewed-version">{{ reviewedNote }}</div>

      <div v-if="props.state === 'loading' && !props.snapshots" class="mt-3 flex items-center gap-2 text-xs text-muted-foreground">
        <LoaderCircleIcon class="size-3.5 animate-spin" />正在取版本和审核记录…
      </div>
      <div v-else-if="props.state === 'error'" class="mt-3 text-xs text-destructive">
        {{ props.error ?? '取不到版本和审核记录' }}
        <button type="button" class="ml-1 underline" @click="emit('retry')">重试</button>
      </div>

      <!-- 版本和审核 -->
      <VersionTimeline
        v-if="props.snapshots"
        class="mt-1"
        :snapshots="props.snapshots"
        :status="props.reviews?.review_status ?? props.item.review_status"
        :reviews="rows"
        :comparing="props.comparing"
        :prev-reject-sid="prevRejectSid"
        pickable
        @compare="(l, r) => emit('compare', l, r)"
      >
        <template #aside>
          <span v-if="round" class="font-normal" data-testid="review-round">第 {{ round }} 轮</span>
        </template>
      </VersionTimeline>

      <!-- 已取消的分配行（改派、删除留下的），默认隐藏 -->
      <template v-if="cancelled.length">
        <button
          type="button"
          class="text-xs text-muted-foreground hover:text-foreground"
          data-testid="show-cancelled"
          :aria-expanded="showCancelled"
          @click="showCancelled = !showCancelled"
        >已取消 {{ cancelled.length }} 条 {{ showCancelled ? '▾' : '▸' }}</button>
        <template v-if="showCancelled">
          <div
            v-for="r in cancelled"
            :key="r.assignment_id"
            class="mt-1 border-l-2 border-border pl-2 text-xs text-muted-foreground"
            data-testid="review-record"
            data-status="cancelled"
            :title="`${r.assigned_by_name} 分配于 ${formatDateTime(r.assigned_at)}`"
          >
            已取消 · {{ r.reviewer_name }}<template v-if="r.version_no"> · 审 v{{ r.version_no }}</template>
            · {{ formatShortDateTime(r.reviewed_at ?? r.assigned_at) }}
          </div>
        </template>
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
