<script setup lang="ts">
// 审核台最下面的一排缩略图（M17-4，requirements 5.8"审核台"）：当前范围里分给我的页，按原来的顺序横着排，可以左右滚
// （@tanstack/vue-virtual，只渲染看得见的，几千页也行）。审过的变淡、留在原位；点一张就看它。
// - 可见范围（含预渲染的几格）告诉 image-info store，封面经 FileCover → imageSrc()。
// - 滚到离末尾不到 LOAD_MORE_CELLS 格时要下一页（`loadMore`）；加载下一页失败时末尾给"重试"。
// - 截图脚本用的属性（沿用原来左栏列表的）：容器 data-testid=review-list（data-rows）；一页 data-testid=review-row
//   （data-file-id、data-status：open / done，data-result、data-review-status、data-round、data-history（不是当前结论）、
//   data-current、data-low-dpi）。
import { useVirtualizer } from '@tanstack/vue-virtual'
import { LoaderCircleIcon, RotateCwIcon } from '@lucide/vue'
import { useElementSize } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

import type { MyReviewItem } from '@/api/types'
import FileCover from '@/components/files/FileCover.vue'
import { useImageInfoStore } from '@/stores/image-info'

const props = defineProps<{
  items: MyReviewItem[]
  currentId: string | null
  lowDpiThreshold: number
  hasMore: boolean
  loadingMore: boolean
  /** 加载下一页失败的原因（末尾显示"重试"）。 */
  loadMoreError: string | null
  /** 正在提交审核的页。 */
  busyIds: ReadonlySet<string>
}>()

const emit = defineEmits<{
  activate: [fileId: string]
  /** 滚到快到头了（页面自动加载下一页；刚失败过的会等一会儿）。 */
  loadMore: []
  /** 用户点了"重试"。 */
  retryMore: []
}>()

const images = useImageInfoStore()
const VISIBLE_OWNER = 'review-strip'
/** 一格的宽（缩略图 42 + 间隔 10）。 */
const CELL = 52
/** 这一排两头的留白。 */
const PAD = 16
/** 离末尾不到这么多格就加载下一页。 */
const LOAD_MORE_CELLS = 30

const scrollEl = ref<HTMLElement | null>(null)
const virtualizer = useVirtualizer(
  computed(() => ({
    count: props.items.length,
    horizontal: true,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => CELL,
    getItemKey: (i: number) => props.items[i]?.file_id ?? i,
    overscan: 10,
    paddingStart: PAD,
    paddingEnd: PAD,
    // 滚到当前页时两边各留一格多，看得见它前后的页。
    scrollPaddingStart: CELL + PAD,
    scrollPaddingEnd: CELL + PAD,
  })),
)
const cells = computed(() =>
  virtualizer.value.getVirtualItems().flatMap((v) => {
    const item = props.items[v.index]
    return item ? [{ v, item }] : []
  }),
)

watch(
  cells,
  (list) =>
    images.setVisible(
      VISIBLE_OWNER,
      list.map((c) => c.item.file_id),
    ),
  { immediate: true },
)
onBeforeUnmount(() => images.clearVisible(VISIBLE_OWNER))

// 快到头了：要下一页。
watch(
  () => [cells.value[cells.value.length - 1]?.v.index ?? -1, props.items.length, props.hasMore, props.loadingMore] as const,
  ([last, total, more, loading]) => {
    if (more && !loading && total > 0 && last >= total - LOAD_MORE_CELLS) emit('loadMore')
  },
)

/** 滚到某一页（键盘翻页、通过后跳到下一张时）。 */
function scrollToFile(fileId: string) {
  const i = props.items.findIndex((x) => x.file_id === fileId)
  if (i >= 0) virtualizer.value.scrollToIndex(i, { align: 'auto' })
}

// 换了当前页（键盘、审完跳下一张、打开时选的第一张待审）：滚到看得见。
watch(
  () => props.currentId,
  (id) => {
    if (id) void nextTick(() => scrollToFile(id))
  },
)
onMounted(() => {
  if (props.currentId) void nextTick(() => scrollToFile(props.currentId!))
})
// 这一排变窄了（详情栏滑出来）：当前页要还看得见。
const { width } = useElementSize(scrollEl)
watch(width, () => {
  if (props.currentId) scrollToFile(props.currentId)
})

/** 滚轮上下滚也当左右滚。 */
function onWheel(e: WheelEvent) {
  const el = scrollEl.value
  if (!el || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
  el.scrollLeft += e.deltaY
  e.preventDefault()
}

function lowDpi(it: MyReviewItem): boolean {
  return it.dpi != null && it.dpi < props.lowDpiThreshold
}

function titleOf(it: MyReviewItem): string {
  const state = it.status === 'open' ? '待审' : it.result === 'approved' ? '已通过' : it.result === 'rejected' ? '已驳回' : ''
  return [it.file_name, state, it.review_round > 1 ? `第 ${it.review_round} 轮` : '', lowDpi(it) ? `${it.dpi} dpi` : '']
    .filter(Boolean)
    .join(' · ')
}

/** 末尾多出来的一格（正在加载下一页、加载失败的"重试"）。 */
const tail = computed(() => (props.hasMore && (props.loadingMore || props.loadMoreError) ? CELL : 0))
</script>

<template>
  <div
    ref="scrollEl"
    class="h-[78px] shrink-0 overflow-x-auto overflow-y-hidden outline-none"
    tabindex="-1"
    data-testid="review-list"
    :data-rows="props.items.length"
    @wheel="onWheel"
  >
    <div class="relative mx-auto h-full" :style="{ width: `${virtualizer.getTotalSize() + tail}px` }">
      <button
        v-for="{ v, item } in cells"
        :key="item.file_id"
        type="button"
        tabindex="-1"
        class="absolute top-[6px] h-[56px] w-[42px] overflow-hidden rounded-[2px] bg-white shadow-[0_0_0_0.5px_rgba(0,0,0,0.14)] outline-offset-2 transition-opacity"
        :class="[
          item.file_id === props.currentId ? 'outline-[2.5px] outline-primary outline-solid' : '',
          item.status === 'open' ? '' : 'opacity-40 hover:opacity-70',
        ]"
        :style="{ left: `${v.start + 5}px` }"
        :title="titleOf(item)"
        data-testid="review-row"
        :data-file-id="item.file_id"
        :data-status="item.status"
        :data-result="item.result ?? undefined"
        :data-review-status="item.review_status"
        :data-round="item.review_round"
        :data-history="item.is_current ? undefined : 'true'"
        :data-current="item.file_id === props.currentId ? 'true' : undefined"
        :data-low-dpi="lowDpi(item) ? 'true' : undefined"
        :data-busy="props.busyIds.has(item.file_id) ? 'true' : undefined"
        @mousedown.prevent
        @click="emit('activate', item.file_id)"
      >
        <FileCover
          :file-id="item.file_id"
          :info="images.get(item.file_id)"
          compact
          class="size-full rounded-none shadow-none"
          @broken="images.reportBroken(item.file_id)"
        />
        <span v-if="item.result === 'rejected'" class="absolute right-0.5 bottom-0.5 size-1.5 rounded-full bg-destructive" />
        <span v-else-if="item.status === 'open' && lowDpi(item)" class="absolute right-0.5 bottom-0.5 size-1.5 rounded-full bg-warn" />
      </button>
      <div v-if="tail" class="absolute top-[6px] right-4 flex h-[56px] w-[42px] items-center justify-center text-muted-foreground">
        <LoaderCircleIcon v-if="props.loadingMore" class="size-4 animate-spin" data-testid="review-list-loading-more" />
        <button
          v-else
          type="button"
          class="rounded-md p-1.5 text-destructive hover:bg-fill"
          :title="`加载更多失败：${props.loadMoreError}`"
          aria-label="重试"
          data-testid="review-list-more-error"
          @click="emit('retryMore')"
        >
          <RotateCwIcon class="size-4" />
        </button>
      </div>
    </div>
  </div>
</template>
