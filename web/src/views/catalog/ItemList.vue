<script setup lang="ts">
// 归类页的条目列表（M3-5；M17-5 改成一行）：当前归类节点里直接放的条目，按件号排，@tanstack/vue-virtual 虚拟滚动（每行 42 px）。
// - 每行：件号（按模板补零）、题名（没填时"（未填题名）"）、要留意的（橙字：修改中、n 待审、档号为空、锁定后有新版本；
//   红字：n 驳回）、页数、锁（已锁定才有）；勾选框平时不显示，鼠标移上去或已经勾了别的行时才出现；
//   列表只显示档号是否为空，原因在详情里（M3-2 须知）；
// - 点一行：只勾选它；双击打开这个条目（页面的"当前条目"，Mockup v3.1：件列表双击打开）；Ctrl/⌘ 点、点勾选框：
//   加选或取消；Shift 点：选区间（给批量锁定用）；
// - 滚到离末尾不到 LOAD_MORE_ROWS 行时要下一页（`loadMore`）；
// - 批量锁定被拒时（409 `invalid_state` 的 `details.ids`），不满足条件的行标红（`blockedIds`）。
// - 截图脚本用的属性：容器 data-testid=item-list（data-rows）；行 data-testid=item-row（data-item-id、data-item-no、
//   data-status、data-source、data-archive-no、data-pending、data-pages、data-current、data-selected、data-blocked）。
import { useVirtualizer } from '@tanstack/vue-virtual'
import { LockIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'

import type { ArchiveItemSummary } from '@/api/types'
import { Checkbox } from '@/components/ui/checkbox'
import type { Selection } from '@/composables/useSelection'
import { formatItemNo } from '@/lib/catalog'

const props = defineProps<{
  items: ArchiveItemSummary[]
  currentId: string | null
  selection: Selection
  /** 件号补零的位数（模板的 `{item_no:0N}`）。 */
  itemNoWidth: number
  hasMore: boolean
  loadingMore: boolean
  loadMoreError: string | null
  /** 批量锁定时不满足条件的条目。 */
  blockedIds: ReadonlySet<string>
}>()

const emit = defineEmits<{
  activate: [id: string]
  loadMore: []
  retryMore: []
}>()

const ROW_H = 42
const LOAD_MORE_ROWS = 20

const scrollEl = ref<HTMLElement | null>(null)

const virtualizer = useVirtualizer(
  computed(() => ({
    count: props.items.length,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => ROW_H,
    getItemKey: (i: number) => props.items[i]?.id ?? i,
    overscan: 8,
    paddingEnd: 8,
  })),
)

const virtualRows = computed(() => virtualizer.value.getVirtualItems())
const shown = computed(() =>
  virtualRows.value.flatMap((v) => {
    const item = props.items[v.index]
    return item ? [{ v, item }] : []
  }),
)

watch(
  () => [virtualRows.value[virtualRows.value.length - 1]?.index ?? -1, props.items.length, props.hasMore, props.loadingMore] as const,
  ([last, total, more, loading]) => {
    if (more && !loading && last >= total - LOAD_MORE_ROWS) emit('loadMore')
  },
)

const indexOf = computed(() => {
  const m = new Map<string, number>()
  props.items.forEach((it, i) => m.set(it.id, i))
  return m
})

function onRowClick(item: ArchiveItemSummary, ev: MouseEvent) {
  const ctrl = ev.ctrlKey || ev.metaKey
  if (ctrl || ev.shiftKey) {
    props.selection.click(item.id, { ctrl, shift: ev.shiftKey })
    return
  }
  props.selection.click(item.id)
}

function onCheck(item: ArchiveItemSummary, ev: MouseEvent) {
  ev.stopPropagation()
  props.selection.click(item.id, { ctrl: true, shift: ev.shiftKey })
}

/** 滚到某个条目（打开深处的条目、新建之后）。 */
function scrollToItem(id: string) {
  const i = indexOf.value.get(id)
  if (i !== undefined) virtualizer.value.scrollToIndex(i, { align: 'auto' })
}

defineExpose({ scrollToItem })
</script>

<template>
  <div
    ref="scrollEl"
    class="min-h-0 flex-1 overflow-y-auto outline-none focus-visible:ring-2 focus-visible:ring-ring/30 focus-visible:ring-inset [scrollbar-gutter:stable]"
    tabindex="-1"
    data-testid="item-list"
    :data-rows="props.items.length"
  >
    <div class="relative w-full" :style="{ height: `${virtualizer.getTotalSize()}px` }">
      <div
        v-for="{ v, item } in shown"
        :key="item.id"
        class="absolute top-0 left-0 w-full"
        :style="{ height: `${v.size}px`, transform: `translateY(${v.start}px)` }"
      >
        <div
          class="group ui-row h-full cursor-default gap-2.5 pr-4 pl-3"
          :class="[
            props.selection.isSelected(item.id) ? 'bg-fill' : 'hover:bg-muted',
            props.blockedIds.has(item.id) && 'bg-destructive-soft/60',
          ]"
          data-testid="item-row"
          :data-item-id="item.id"
          :data-item-no="item.item_no"
          :data-status="item.status"
          :data-source="item.source_status"
          :data-archive-no="item.archive_no ?? ''"
          :data-pending="item.page_counts.pending"
          :data-pages="item.page_count"
          :data-current="item.id === props.currentId ? 'true' : undefined"
          :data-selected="props.selection.isSelected(item.id) ? 'true' : undefined"
          :data-blocked="props.blockedIds.has(item.id) ? 'true' : undefined"
          :aria-selected="props.selection.isSelected(item.id)"
          @click="onRowClick(item, $event)"
          @dblclick="emit('activate', item.id)"
        >
          <span
            class="flex shrink-0 items-center"
            :class="props.selection.count.value ? '' : 'opacity-0 group-hover:opacity-100'"
            @click="onCheck(item, $event)"
          >
            <Checkbox
              :model-value="props.selection.isSelected(item.id)"
              :aria-label="`选择第 ${item.item_no} 件`"
              tabindex="-1"
              class="pointer-events-none"
              data-testid="item-check"
            />
          </span>
          <span
            class="w-10 shrink-0 text-muted-foreground tabular-nums"
            :title="item.archive_no ?? '档号为空（原因见详情）'"
          >{{ formatItemNo(item.item_no, props.itemNoWidth) }}</span>
          <span
            class="min-w-0 flex-1 truncate font-medium"
            :class="item.title ? 'text-foreground' : 'text-muted-foreground'"
            :title="item.title || undefined"
          >{{ item.title || '（未填题名）' }}</span>
          <span class="flex shrink-0 items-center gap-2 text-xs whitespace-nowrap">
            <span
              v-if="item.source_status === 'modifying'"
              class="text-warn"
              :title="`来源文件夹修改中：${item.unsealed_by_name ?? ''} 解除封存${item.unseal_reason ? `，${item.unseal_reason}` : ''}`"
              data-testid="item-row-modifying"
            >修改中</span>
            <span v-if="item.page_counts.pending > 0" class="text-warn" data-testid="item-row-pending">{{ item.page_counts.pending }} 待审</span>
            <span v-if="item.page_counts.rejected > 0" class="text-destructive">{{ item.page_counts.rejected }} 驳回</span>
            <span v-if="!item.archive_no" class="text-warn" data-testid="item-row-no-archive-no">档号为空</span>
            <span v-if="item.new_version_after_lock" class="text-warn" title="锁定之后有页出了新版本（重扫）">锁定后有新版本</span>
            <span class="text-muted-foreground tabular-nums" :title="`来源：${item.source_folder_path}`">{{ item.page_count }} 页</span>
          </span>
          <span
            class="flex w-4 shrink-0 justify-center text-muted-foreground"
            :title="item.status === 'locked' ? '已锁定' : '未锁定'"
            data-testid="item-row-status"
          >
            <LockIcon v-if="item.status === 'locked'" class="size-3.5" aria-hidden="true" />
            <span class="sr-only">{{ item.status === 'locked' ? '已锁定' : '未锁定' }}</span>
          </span>
        </div>
      </div>
    </div>
    <div v-if="props.loadingMore" class="py-2 text-center text-xs text-muted-foreground">正在加载更多…</div>
    <div v-else-if="props.loadMoreError && props.hasMore" class="px-3 py-2 text-center text-xs text-destructive">
      加载更多失败：{{ props.loadMoreError }}
      <button type="button" class="ml-1 underline" @click="emit('retryMore')">重试</button>
    </div>
  </div>
</template>
