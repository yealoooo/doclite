<script setup lang="ts">
// 图像处理页中栏的封面网格（M12-4，Mockup doclite-image-editor.html 第 2 节）：按行虚拟化（同 FileGrid），每格左上角一个勾选框。
// - 单击勾选、取消；Shift 单击把上一次点的到这一格都勾上（或都取消，跟着这一格的新状态）；双击打开修图窗口（父组件）。
// - 封面、版本号、"已修图"从 image-info store 按 file_id 取（batch 接口的 version_no、snapshot_type；还没取到时用 children 的
//   版本号）；审核状态取 children 的。可见范围告诉 store（去抖、合批）。
// - 这一批里的页在封面左下角标处理状态（排队、处理中、已处理、跳过、失败）。
// 截图脚本用的属性：data-testid=image-grid；image-cell（data-file-id、data-selected、data-version、data-edited、data-review、
// data-batch：这一批里的状态）。
import { useResizeObserver } from '@vueuse/core'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { CheckIcon, LoaderCircleIcon } from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import FileCover from '@/components/files/FileCover.vue'
import { isEditedType, reviewStatusOf } from '@/lib/files'
import type { BatchPage } from '@/lib/imagebatch'
import { useImageInfoStore } from '@/stores/image-info'

import type { PageRow } from './useSubtreePages'

const props = defineProps<{
  rows: PageRow[]
  selected: ReadonlySet<string>
  /** 这一批里各页的状态（只标要标的）。 */
  batchState: (fileId: string) => BatchPage['state'] | null
  /** 子树里有不止一个文件夹：名字下面写所在文件夹。 */
  showFolder: boolean
}>()

const emit = defineEmits<{
  toggle: [fileId: string, opts: { shift: boolean }]
  open: [fileId: string]
}>()

const images = useImageInfoStore()
const OWNER = 'image-grid'

const PAD = 12
const GAP = 10
const CELL_MIN_W = 118
/** 每行的高度：封面 92×130 + 名字 + 版本和状态；写所在文件夹时多一行。 */
const rowH = computed(() => (props.showFolder ? 214 : 198))

const scrollEl = ref<HTMLElement | null>(null)
const width = ref(0)
useResizeObserver(scrollEl, (entries) => {
  width.value = entries[0]?.contentRect.width ?? 0
})
const cols = computed(() => Math.max(1, Math.floor((width.value - 2 * PAD + GAP) / (CELL_MIN_W + GAP))))
const rowCount = computed(() => Math.ceil(props.rows.length / cols.value))

const virtualizer = useVirtualizer(
  computed(() => ({
    count: rowCount.value,
    getScrollElement: () => scrollEl.value,
    estimateSize: () => rowH.value,
    overscan: 3,
    paddingStart: PAD,
    paddingEnd: PAD,
  })),
)
watch([cols, rowH], () => virtualizer.value.measure())
const virtualRows = computed(() => virtualizer.value.getVirtualItems())

function rowItems(index: number): PageRow[] {
  const start = index * cols.value
  return props.rows.slice(start, start + cols.value)
}

const visibleIds = computed(() => virtualRows.value.flatMap((r) => rowItems(r.index).map((x) => x.file.file_id)))
watch(visibleIds, (ids) => images.setVisible(OWNER, ids), { immediate: true })
onBeforeUnmount(() => images.clearVisible(OWNER))

function versionOf(r: PageRow): number {
  return images.get(r.file.file_id)?.version_no ?? r.file.version_no
}

const BATCH_LABEL: Record<BatchPage['state'], string> = {
  pending: '排队',
  processing: '处理中',
  done: '已处理',
  skipped: '跳过',
  failed: '失败',
}
const BATCH_CLASS: Record<BatchPage['state'], string> = {
  pending: 'bg-muted text-muted-foreground',
  processing: 'bg-info text-white',
  done: 'bg-ok-soft text-ok',
  skipped: 'bg-warn-soft text-warn',
  failed: 'bg-destructive-soft text-destructive',
}

function onClick(r: PageRow, ev: MouseEvent) {
  emit('toggle', r.file.file_id, { shift: ev.shiftKey })
}
</script>

<template>
  <div ref="scrollEl" class="min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]" data-testid="image-grid">
    <div class="relative w-full" :style="{ height: `${virtualizer.getTotalSize()}px` }">
      <div
        v-for="vr in virtualRows"
        :key="vr.index"
        class="absolute top-0 left-0 grid w-full px-3"
        :style="{
          height: `${vr.size}px`,
          transform: `translateY(${vr.start}px)`,
          gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
          columnGap: `${GAP}px`,
        }"
      >
        <div
          v-for="r in rowItems(vr.index)"
          :key="r.file.file_id"
          class="relative flex cursor-default flex-col items-center gap-1 self-start rounded-lg px-1 pt-2 pb-1.5 select-none"
          :class="props.selected.has(r.file.file_id) ? 'bg-info-soft shadow-[0_0_0_1px_var(--info)]' : 'hover:bg-muted/70'"
          data-testid="image-cell"
          :data-file-id="r.file.file_id"
          :data-selected="props.selected.has(r.file.file_id) ? 'true' : 'false'"
          :data-version="versionOf(r)"
          :data-edited="isEditedType(images.get(r.file.file_id)?.snapshot_type) ? 'true' : undefined"
          :data-review="r.file.review_status"
          :data-batch="props.batchState(r.file.file_id) ?? undefined"
          :title="props.showFolder && r.folderPath ? `${r.folderPath}/${r.file.file_name}` : r.file.file_name"
          @click="onClick(r, $event)"
          @dblclick="emit('open', r.file.file_id)"
        >
          <FileCover
            :file-id="r.file.file_id"
            :info="images.get(r.file.file_id)"
            class="w-[92px]"
            @broken="images.reportBroken(r.file.file_id)"
          >
            <span
              class="absolute top-1 left-1 flex size-4 items-center justify-center rounded border-[1.5px]"
              :class="props.selected.has(r.file.file_id) ? 'border-info bg-info text-white' : 'border-[#bbb] bg-white'"
              aria-hidden="true"
            ><CheckIcon v-if="props.selected.has(r.file.file_id)" class="size-3" :stroke-width="3" /></span>
            <span
              v-if="props.batchState(r.file.file_id)"
              class="absolute bottom-1 left-1 flex items-center gap-0.5 rounded px-1 text-2xs leading-4"
              :class="BATCH_CLASS[props.batchState(r.file.file_id)!]"
              data-testid="image-cell-batch"
            ><LoaderCircleIcon v-if="props.batchState(r.file.file_id) === 'processing'" class="size-2.5 animate-spin" />{{ BATCH_LABEL[props.batchState(r.file.file_id)!] }}</span>
          </FileCover>
          <div class="w-full truncate text-center text-xs text-foreground">{{ r.file.file_name }}</div>
          <div v-if="props.showFolder" class="w-full truncate text-center text-2xs text-muted-foreground">
            {{ r.folderPath || '（本文件夹）' }} · 第 {{ r.pageNo }} 页
          </div>
          <div class="flex flex-wrap items-center justify-center gap-1 text-2xs leading-4">
            <span
              v-if="isEditedType(images.get(r.file.file_id)?.snapshot_type)"
              class="rounded bg-edited-soft px-1 text-edited"
              data-testid="image-cell-version"
            >v{{ versionOf(r) }} 已修图</span>
            <span v-else class="rounded bg-muted px-1 font-mono text-muted-foreground" data-testid="image-cell-version">v{{ versionOf(r) }}</span>
            <span class="flex items-center gap-0.5 text-muted-foreground" :class="r.file.review_status === 'rejected' ? 'text-destructive' : ''">
              <span class="size-1.5 rounded-full" :class="reviewStatusOf(r.file.review_status).dot" />{{ reviewStatusOf(r.file.review_status).label }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
