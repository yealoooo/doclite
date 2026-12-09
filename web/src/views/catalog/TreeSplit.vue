<script setup lang="ts">
// 归类页一栏的骨架（左栏文件目录、右栏归档目录共用）：从上到下是
// - 顶上一行：灰色小标题（`label`）、插槽 `header`（这一层的统计，靠右）、收起 / 展开目录树的按钮、插槽 `actions`；
// - 目录树（插槽 `tree`）：常驻、上下滚动，占这一栏高度的比例按栏记在本机（tree-split.ts，默认 40%，0 是收起）；
// - 分隔条：上下拖动调整树的高度（拖到最上面就是收起），双击、按 Enter 收起 / 展开，上下键微调；
// - 路径（插槽 `path`）：选中节点的路径；
// - 内容（默认插槽）：选中节点的内容。
// 树收起时一键展开回到上次的高度。`peekOnFolderDrag`：树收起时从左栏拖文件夹经过顶上一行或路径，临时把树展开（放到树上的
// 节点），拖完收回去。`selectedKey` 变了（地址栏、双击进下一层……）时把树上的选中行（`selectedSelector`）滚到看得见的地方，
// 树还没加载到它时等它出现。
// 截图脚本用的属性：`<name>-tree-toggle`（data-collapsed）、`<name>-tree-box`（data-size，百分比）、`<name>-splitter`。
import { PanelTopCloseIcon, PanelTopOpenIcon } from '@lucide/vue'
import { useEventListener } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'

import { Button } from '@/components/ui/button'

import { isFolderDrag } from './drag'
import { resizeTree, toggleTree, TREE_MAX, type TreeSplit, useTreeSplit } from './tree-split'

const props = defineProps<{
  /** 记在本机的键、testid 的前缀。 */
  name: string
  label: string
  selectedKey: string | null
  selectedSelector: string
  peekOnFolderDrag?: boolean
}>()

const split = useTreeSplit(props.name)
/** 拖分隔条过程中的高度（松手才记下来）。 */
const live = shallowRef<TreeSplit | null>(null)
/** 树收起时拖着文件夹经过：临时展开。 */
const peek = ref(false)

const current = computed(() => live.value ?? split.value)
const shownSize = computed(() => (current.value.size > 0 ? current.value.size : peek.value ? current.value.last : 0))
const collapsed = computed(() => split.value.size === 0)

const bodyEl = ref<HTMLElement | null>(null)
const treeEl = ref<HTMLElement | null>(null)

function toggle() {
  split.value = toggleTree(split.value)
}

// ---------- 拖分隔条 ----------

let dragStart: { y: number; px: number; total: number; split: TreeSplit } | null = null

function onPointerDown(ev: PointerEvent) {
  if (ev.button !== 0) return
  const total = bodyEl.value?.clientHeight ?? 0
  dragStart = { y: ev.clientY, px: treeEl.value?.offsetHeight ?? 0, total, split: { ...current.value, size: shownSize.value } }
  ;(ev.currentTarget as HTMLElement).setPointerCapture(ev.pointerId)
}

function onPointerMove(ev: PointerEvent) {
  if (!dragStart) return
  live.value = resizeTree(dragStart.split, dragStart.px + ev.clientY - dragStart.y, dragStart.total)
}

function onPointerUp() {
  if (live.value) split.value = live.value
  live.value = null
  dragStart = null
}

function onSplitterKey(ev: KeyboardEvent) {
  if (ev.key === 'Enter') toggle()
  else if (ev.key === 'ArrowUp' || ev.key === 'ArrowDown') {
    const step = ev.key === 'ArrowUp' ? -0.05 : 0.05
    const size = Math.min(TREE_MAX, Math.max(0, split.value.size + step))
    split.value = size > 0.02 ? { size, last: size } : { size: 0, last: split.value.last }
  } else return
  ev.preventDefault()
}

// ---------- 拖文件夹时临时展开 ----------

function onDragEnter(ev: DragEvent) {
  if (props.peekOnFolderDrag && collapsed.value && isFolderDrag(ev)) peek.value = true
}
useEventListener(window, 'dragend', () => (peek.value = false))
useEventListener(window, 'drop', () => (peek.value = false))

// ---------- 选中的行滚到看得见的地方 ----------

let observer: MutationObserver | null = null

function stopWatching() {
  observer?.disconnect()
  observer = null
}

function tryReveal(): boolean {
  const box = treeEl.value
  if (!box || shownSize.value <= 0) return false
  const el = box.querySelector<HTMLElement>(props.selectedSelector)
  if (!el) return false
  el.scrollIntoView({ block: 'nearest' })
  return true
}

function reveal() {
  stopWatching()
  if (!props.selectedKey) return
  void nextTick(() => {
    if (tryReveal() || !treeEl.value) return
    // 树还在加载到它的路上（展开祖先、取下一层）：等它出现。
    observer = new MutationObserver(() => {
      if (tryReveal()) stopWatching()
    })
    observer.observe(treeEl.value, { childList: true, subtree: true, attributes: true })
  })
}

watch(() => props.selectedKey, reveal, { immediate: true })
watch(
  () => shownSize.value > 0,
  (shown) => shown && reveal(),
)
onBeforeUnmount(stopWatching)
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1 flex-col">
    <div class="flex h-11 shrink-0 items-center gap-2 border-b px-4" @dragenter="onDragEnter">
      <span class="shrink-0 text-2xs font-semibold text-faint">{{ props.label }}</span>
      <span class="flex-1" />
      <slot name="header" />
      <Button
        variant="ghost"
        size="icon-sm"
        :title="collapsed ? '展开目录树' : '收起目录树'"
        :aria-label="collapsed ? '展开目录树' : '收起目录树'"
        :data-testid="`${props.name}-tree-toggle`"
        :data-collapsed="collapsed ? 'true' : undefined"
        @click="toggle"
      >
        <PanelTopOpenIcon v-if="collapsed" />
        <PanelTopCloseIcon v-else />
      </Button>
      <slot name="actions" />
    </div>
    <div ref="bodyEl" class="flex min-h-0 flex-1 flex-col">
      <div
        v-show="shownSize > 0"
        ref="treeEl"
        class="shrink-0 overflow-y-auto px-1.5 py-1"
        :style="{ height: `${shownSize * 100}%` }"
        :data-testid="`${props.name}-tree-box`"
        :data-size="Math.round(shownSize * 100)"
      >
        <slot name="tree" />
      </div>
      <div
        role="separator"
        aria-orientation="horizontal"
        :aria-valuenow="Math.round(shownSize * 100)"
        aria-valuemin="0"
        :aria-valuemax="Math.round(TREE_MAX * 100)"
        aria-label="目录树的高度"
        tabindex="0"
        title="拖动调整目录树的高度；双击收起 / 展开"
        class="flex h-2 shrink-0 cursor-row-resize touch-none items-center justify-center border-b bg-sidebar outline-none select-none focus-visible:bg-info-soft"
        :class="shownSize > 0 && 'border-t'"
        :data-testid="`${props.name}-splitter`"
        @pointerdown="onPointerDown"
        @pointermove="onPointerMove"
        @pointerup="onPointerUp"
        @pointercancel="onPointerUp"
        @dblclick="toggle"
        @keydown="onSplitterKey"
      >
        <i class="h-[3px] w-9 rounded-full bg-black/15" />
      </div>
      <div class="flex h-8 shrink-0 items-center border-b px-2.5" @dragenter="onDragEnter">
        <slot name="path" />
      </div>
      <div class="relative flex min-h-0 min-w-0 flex-1 flex-col">
        <slot />
      </div>
    </div>
  </div>
</template>
