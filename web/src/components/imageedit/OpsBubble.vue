<script setup lang="ts">
// 操作栏的说明气泡（Mockup doclite-image-panel.html、doclite-image-panel-slim.html）：鼠标停在按钮、清单的一行上时在操作栏左边弹出
// （工具板里的在工具板左边：指着的元素在 data-bubble-zone 里时按它），箭头指着它。写名字（要在图上画的、流程标出来）、做什么、
// 可以调什么和这一行的结果、橙色的提醒（会改变原貌、有风险）、红色的做不了的原因。内容在 ops-panel-rules（actionBubble、rowBubble……），
// 什么时候弹出见 useHoverBubble。挂在 body 上（操作栏 overflow 是 hidden），不接鼠标。
import { nextTick, onMounted, ref, watch } from 'vue'

import type { Bubble } from './ops-panel-rules'

const props = defineProps<{
  bubble: Bubble
  /** 指着的按钮、滑杆那一行。 */
  anchor: HTMLElement
  /** 操作栏：气泡在它左边（指着的在工具板里时在工具板左边）。 */
  panel: HTMLElement | null
}>()

const WIDTH = 240
const GAP = 10
const MARGIN = 8

const el = ref<HTMLElement>()
const pos = ref({ left: 0, top: 0, arrow: 14 })

function place() {
  const r = props.anchor.getBoundingClientRect()
  const h = el.value?.offsetHeight ?? 0
  const cy = r.top + r.height / 2
  const top = Math.max(MARGIN, Math.min(cy - 20, window.innerHeight - h - MARGIN))
  const zone = props.anchor.closest<HTMLElement>('[data-bubble-zone]') ?? props.panel
  const left = Math.max(MARGIN, (zone?.getBoundingClientRect().left ?? r.left) - WIDTH - GAP)
  pos.value = { left, top, arrow: Math.max(10, Math.min(h - 18, cy - top - 6)) }
}

onMounted(place)
watch(() => [props.anchor, props.bubble], () => void nextTick(place))
</script>

<template>
  <Teleport to="body">
    <div
      ref="el"
      role="tooltip"
      class="pointer-events-none fixed z-60 rounded-[10px] bg-popover px-3 pt-2 pb-2.5 text-[12.5px] leading-normal text-popover-foreground shadow-[0_0_0_.5px_rgba(0,0,0,.12),0_8px_28px_rgba(0,0,0,.16)]"
      :style="{ left: `${pos.left}px`, top: `${pos.top}px`, width: `${WIDTH}px` }"
      data-testid="ops-bubble"
    >
      <span class="absolute -right-1.5 size-3 rotate-45 bg-popover shadow-[.5px_-.5px_0_rgba(0,0,0,.1)]" :style="{ top: `${pos.arrow}px` }" />
      <div class="mb-0.5 flex items-center gap-1.5 text-[13px] font-semibold" data-testid="ops-bubble-title">
        {{ bubble.title }}
        <span v-if="bubble.tag" class="rounded bg-fill px-1.5 text-[10.5px] font-medium text-muted-foreground">{{ bubble.tag }}</span>
      </div>
      <p>{{ bubble.what }}</p>
      <p v-if="bubble.more" class="mt-1 whitespace-pre-line text-muted-foreground">{{ bubble.more }}</p>
      <p v-if="bubble.caution" class="mt-1 text-warn">{{ bubble.caution }}</p>
      <p v-if="bubble.off" class="mt-1 text-destructive" data-testid="ops-bubble-off">{{ bubble.off }}</p>
    </div>
  </Teleport>
</template>
