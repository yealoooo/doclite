<script setup lang="ts">
// 图像处理页下面的一排缩略图（requirements 5.12"图像处理页 /image"）：要处理的页，横着排、可以左右滚（只渲染看得见的）。
// 点一页 = 中间看它；Ctrl/⌘ 点加减选中，Shift 点选一段（由页面管，这里只发 pick）。保存过的打 ✓，失败的标红，正在处理的转圈。
// 项目里的页用封面（图片信息只取看得见的），本机图片用壳现做的缩略图。
// 文件夹自动处理（M20-2）有没做的步骤、失败的页右上角标一个橙色的点，气泡（title）写哪几步没做和原因（flags 里这一页的字）。
// 截图脚本用的属性：data-testid=film-strip；film-thumb（data-key、data-name、data-current、data-selected、data-mark：done、
// failed、skipped、processing；data-flag：有自动处理的点）；film-flag（那个点）。
import { CheckIcon, LoaderCircleIcon } from '@lucide/vue'
import { useVirtualizer } from '@tanstack/vue-virtual'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import FileCover from '@/components/files/FileCover.vue'
import { localThumbSrc } from '@/lib/imageedit'
import { useImageInfoStore } from '@/stores/image-info'

export interface FilmItem {
  key: string
  name: string
  fileId?: string
  localId?: string
}
export type FilmMark = 'done' | 'failed' | 'skipped' | 'processing'

const props = defineProps<{
  items: FilmItem[]
  currentKey: string | null
  selected: ReadonlySet<string>
  mark: (key: string) => FilmMark | null
  /** 自动处理的点（M20-2）：标点的页 → 说明。 */
  flags?: ReadonlyMap<string, string>
}>()
const emit = defineEmits<{ pick: [key: string, mods: { toggle: boolean; range: boolean }] }>()

const images = useImageInfoStore()
const OWNER = 'image-film'
/** 一格的宽（缩略图 46 + 间隔 10）。 */
const CELL = 56

const scroller = ref<HTMLElement | null>(null)
const virt = useVirtualizer(
  computed(() => ({
    count: props.items.length,
    horizontal: true,
    getScrollElement: () => scroller.value,
    estimateSize: () => CELL,
    overscan: 12,
  })),
)
const cells = computed(() => virt.value.getVirtualItems())

watch(
  cells,
  (list) => {
    images.setVisible(
      OWNER,
      list.map((c) => props.items[c.index]?.fileId).filter((x): x is string => !!x),
    )
  },
  { immediate: true },
)
onBeforeUnmount(() => images.clearVisible(OWNER))

// 换了当前页（键盘、别处选的）：滚到看得见。
watch(
  () => props.currentKey,
  (k) => {
    const i = k ? props.items.findIndex((x) => x.key === k) : -1
    if (i >= 0) virt.value.scrollToIndex(i, { align: 'auto' })
  },
)

/** 气泡：名字；有自动处理的点时另起一行写原因。 */
function tipOf(it: FilmItem): string {
  const f = props.flags?.get(it.key)
  return f ? `${it.name}\n${f}` : it.name
}

/** 滚轮上下滚也当左右滚。 */
function onWheel(e: WheelEvent) {
  const el = scroller.value
  if (!el || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return
  el.scrollLeft += e.deltaY
  e.preventDefault()
}
</script>

<template>
  <div ref="scroller" class="h-[84px] shrink-0 overflow-x-auto overflow-y-hidden px-4" data-testid="film-strip" @wheel="onWheel">
    <div class="relative h-full" :style="{ width: `${virt.getTotalSize()}px` }">
      <button
        v-for="c in cells"
        :key="props.items[c.index]!.key"
        type="button"
        class="absolute top-[6px] h-[60px] w-[46px] overflow-hidden rounded-[2px] bg-white shadow-[0_0_0_0.5px_rgba(0,0,0,0.14)] outline-offset-2"
        :class="
          props.items[c.index]!.key === props.currentKey
            ? 'outline-[2.5px] outline-primary outline-solid'
            : props.selected.has(props.items[c.index]!.key)
              ? 'outline-2 outline-primary/45 outline-solid'
              : ''
        "
        :style="{ left: `${c.start + 4}px` }"
        :title="tipOf(props.items[c.index]!)"
        data-testid="film-thumb"
        :data-key="props.items[c.index]!.key"
        :data-name="props.items[c.index]!.name"
        :data-current="props.items[c.index]!.key === props.currentKey ? 'true' : undefined"
        :data-selected="props.selected.has(props.items[c.index]!.key) ? 'true' : undefined"
        :data-mark="props.mark(props.items[c.index]!.key) ?? undefined"
        :data-flag="props.flags?.has(props.items[c.index]!.key) ? 'true' : undefined"
        @click="emit('pick', props.items[c.index]!.key, { toggle: $event.ctrlKey || $event.metaKey, range: $event.shiftKey })"
      >
        <FileCover
          v-if="props.items[c.index]!.fileId"
          :file-id="props.items[c.index]!.fileId!"
          :info="images.get(props.items[c.index]!.fileId!)"
          compact
          class="size-full"
          @broken="images.reportBroken(props.items[c.index]!.fileId!)"
        />
        <img v-else :src="localThumbSrc(props.items[c.index]!.localId!)" alt="" loading="lazy" draggable="false" class="size-full object-contain" />
        <span
          v-if="props.flags?.has(props.items[c.index]!.key)"
          class="absolute top-0.5 right-0.5 size-2 rounded-full bg-warn shadow-[0_0_0_1.5px_white]"
          data-testid="film-flag"
        />
        <span
          v-if="props.mark(props.items[c.index]!.key) === 'done'"
          class="absolute right-0.5 bottom-0.5 flex size-3.5 items-center justify-center rounded-full bg-primary text-white"
        ><CheckIcon class="size-2.5" :stroke-width="3" /></span>
        <span
          v-else-if="props.mark(props.items[c.index]!.key) === 'failed'"
          class="absolute right-0.5 bottom-0.5 flex size-3.5 items-center justify-center rounded-full bg-destructive text-[10px] leading-none font-bold text-white"
        >!</span>
        <span
          v-else-if="props.mark(props.items[c.index]!.key) === 'processing'"
          class="absolute right-0.5 bottom-0.5 flex size-3.5 items-center justify-center rounded-full bg-background text-primary"
        ><LoaderCircleIcon class="size-3 animate-spin" /></span>
      </button>
    </div>
  </div>
</template>
