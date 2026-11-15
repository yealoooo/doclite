<script setup lang="ts">
// 归类页两栏顶上的"路径下拉"（M17-5，requirements 5.13）：一个写着当前位置的按钮，点开在它下面落下一个浮层，里面放树
// （左栏是文件夹树，右栏是归类树）。浮层一直挂着、只是隐藏（v-show）：树的展开状态不丢，实时刷新照常。
// - 点浮层外面、按 Esc 关闭；选中一个节点后由使用方调 `close()`。右键菜单、落下的面板是挂在 body 上的，点它们不算"外面"。
// - `openOnDrag`：拖着文件夹经过按钮时自动打开（归档：把左栏的文件夹拖到右栏树上的节点），拖完自动关上。
// 截图脚本用的属性：按钮 data-testid=`<name>-path`（data-open），浮层 `<name>-path-panel`。
import { ChevronDownIcon } from '@lucide/vue'
import { onClickOutside, useEventListener } from '@vueuse/core'
import { ref } from 'vue'

const props = defineProps<{
  /** testid 的前缀。 */
  name: string
  openOnDrag?: boolean
  /** 浮层靠右对齐（默认靠左）。 */
  alignEnd?: boolean
}>()

const open = defineModel<boolean>('open', { default: false })
const rootEl = ref<HTMLElement | null>(null)
/** 是拖动时自动打开的（拖完关上）。 */
let openedByDrag = false

function inOverlay(target: EventTarget | null): boolean {
  return target instanceof Element && !!target.closest('[role=menu],[role=dialog],[role=alertdialog],[data-sonner-toaster]')
}

onClickOutside(rootEl, (ev) => {
  if (open.value && !inOverlay(ev.target)) open.value = false
})
useEventListener(window, 'keydown', (ev: KeyboardEvent) => {
  if (ev.key === 'Escape' && open.value && !inOverlay(ev.target) && !document.querySelector('[role=menu],[role=dialog],[role=alertdialog]')) {
    open.value = false
  }
})
useEventListener(window, 'dragend', () => {
  if (openedByDrag) {
    openedByDrag = false
    open.value = false
  }
})
useEventListener(window, 'drop', () => {
  if (openedByDrag) {
    openedByDrag = false
    open.value = false
  }
})

function onDragEnter() {
  if (!props.openOnDrag || open.value) return
  openedByDrag = true
  open.value = true
}

defineExpose({ close: () => (open.value = false) })
</script>

<template>
  <div ref="rootEl" class="relative flex min-w-0 items-center">
    <button
      type="button"
      class="flex h-7 min-w-0 items-center gap-1 rounded-[7px] bg-fill px-2.5 text-compact font-medium text-foreground hover:bg-fill-strong"
      :aria-expanded="open"
      :data-testid="`${props.name}-path`"
      :data-open="open ? 'true' : undefined"
      @click="open = !open"
      @dragenter="onDragEnter"
    >
      <span class="min-w-0 truncate"><slot name="label" /></span>
      <ChevronDownIcon class="size-3 shrink-0 text-muted-foreground" />
    </button>
    <div
      v-show="open"
      class="absolute top-full z-30 mt-1.5 flex max-h-[min(60vh,520px)] w-80 flex-col overflow-hidden rounded-xl bg-popover/95 p-1.5 shadow-overlay backdrop-blur-2xl"
      :class="props.alignEnd ? 'right-0' : 'left-0'"
      :data-testid="`${props.name}-path-panel`"
    >
      <slot />
    </div>
  </div>
</template>
