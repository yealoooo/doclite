<script setup lang="ts">
// 审核台的批量视图（M17-4，requirements 5.8"审核台"）：当前范围里的待审，排成缩略图。点一张选中或取消，Shift 点选一段；
// "全选""通过选中的"在页面的工具栏上（规则同批量通过，Q9）。按行虚拟滚动（几千页也行），滚到快到底时要下一页。
// 截图脚本用的属性：data-testid=review-batch（data-count、data-selected）；一页 batch-cell（data-file-id、data-selected）。
import { useVirtualizer } from '@tanstack/vue-virtual'
import { useElementSize } from '@vueuse/core'
import { CheckIcon, LoaderCircleIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import type { MyReviewItem } from '@/api/types'
import FileCover from '@/components/files/FileCover.vue'
import type { Selection } from '@/composables/useSelection'
import { useImageInfoStore } from '@/stores/image-info'

const props = defineProps<{
  /** 待审的页（按列表的顺序）。 */
  items: MyReviewItem[]
  selection: Selection
  hasMore: boolean
  loadingMore: boolean
}>()

const emit = defineEmits<{ loadMore: [] }>()

const images = useImageInfoStore()
const VISIBLE_OWNER = 'review-batch'
const GAP = 18
const PAD = 20
/** 一格最窄多少。 */
const MIN_CELL = 112
/** 封面下面文件名那一行的高。 */
const NAME_H = 24

const scrollEl = ref<HTMLElement | null>(null)
const { width } = useElementSize(scrollEl)
const cols = computed(() => Math.max(2, Math.floor((width.value - PAD * 2 + GAP) / (MIN_CELL + GAP))))
const cellW = computed(() => Math.max(60, (width.value - PAD * 2 - GAP * (cols.value - 1)) / cols.value))
const rowH = computed(() => Math.round(cellW.value * 1.414) + NAME_H + GAP)
const rowCount = computed(() => Math.ceil(props.items.length / cols.value))

const virtualizer = useVirtualizer(
  computed(() => ({
    count: rowCount.value,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => rowH.value,
    overscan: 2,
    paddingStart: PAD,
    paddingEnd: PAD,
  })),
)
watch(rowH, () => virtualizer.value.measure())

const rows = computed(() =>
  virtualizer.value.getVirtualItems().map((v) => ({
    v,
    items: props.items.slice(v.index * cols.value, (v.index + 1) * cols.value),
  })),
)

watch(
  rows,
  (list) =>
    images.setVisible(
      VISIBLE_OWNER,
      list.flatMap((r) => r.items.map((i) => i.file_id)),
    ),
  { immediate: true },
)
onBeforeUnmount(() => images.clearVisible(VISIBLE_OWNER))

// 快到底了（或者这一屏没排满）：要下一页。
watch(
  () => [rows.value[rows.value.length - 1]?.v.index ?? -1, rowCount.value, props.hasMore, props.loadingMore] as const,
  ([last, total, more, loading]) => {
    if (more && !loading && last >= total - 3) emit('loadMore')
  },
  { immediate: true },
)

function onClick(it: MyReviewItem, ev: MouseEvent) {
  // 点一张 = 选中或取消（不清掉别的）；Shift 点 = 从上次点的那张到这张都选上。
  props.selection.click(it.file_id, { ctrl: true, shift: ev.shiftKey })
}
</script>

<template>
  <div
    ref="scrollEl"
    class="min-h-0 flex-1 overflow-y-auto bg-background outline-none"
    tabindex="-1"
    data-testid="review-batch"
    :data-count="props.items.length"
    :data-selected="props.selection.count.value"
  >
    <div class="relative w-full" :style="{ height: `${virtualizer.getTotalSize()}px` }">
      <div
        v-for="{ v, items } in rows"
        :key="v.index"
        class="absolute left-0 flex w-full"
        :style="{ top: `${v.start}px`, height: `${v.size}px`, gap: `${GAP}px`, padding: `0 ${PAD}px` }"
      >
        <button
          v-for="it in items"
          :key="it.file_id"
          type="button"
          tabindex="-1"
          class="group flex shrink-0 flex-col items-stretch text-center"
          :style="{ width: `${cellW}px` }"
          :title="it.file_name"
          data-testid="batch-cell"
          :data-file-id="it.file_id"
          :data-selected="props.selection.isSelected(it.file_id) ? 'true' : undefined"
          :aria-pressed="props.selection.isSelected(it.file_id)"
          @mousedown.prevent
          @click="onClick(it, $event)"
        >
          <FileCover
            :file-id="it.file_id"
            :info="images.get(it.file_id)"
            class="w-full outline-offset-2"
            :class="props.selection.isSelected(it.file_id) ? 'outline-[3px] outline-primary outline-solid' : ''"
            @broken="images.reportBroken(it.file_id)"
          >
            <span
              v-if="props.selection.isSelected(it.file_id)"
              class="absolute right-1.5 bottom-1.5 flex size-5 items-center justify-center rounded-full bg-primary text-white"
            ><CheckIcon class="size-3" :stroke-width="3" /></span>
          </FileCover>
          <span class="mt-1.5 truncate text-2xs text-muted-foreground">{{ it.file_name }}</span>
        </button>
      </div>
    </div>
    <div v-if="props.loadingMore" class="flex justify-center pb-4 text-muted-foreground">
      <LoaderCircleIcon class="size-4 animate-spin" />
    </div>
  </div>
</template>
