<script setup lang="ts" generic="K">
// 拖动排先后的把手 ⋮⋮（composables/useDragReorder）：按住拖动，或按 ↑ ↓ 上移、下移。别的属性（title、data-testid……）给到按钮上。
import { GripVerticalIcon } from '@lucide/vue'

import type { DragReorder } from '@/composables/useDragReorder'

const props = defineProps<{ dnd: DragReorder<K>; item: K; disabled?: boolean }>()
</script>

<template>
  <button
    type="button"
    class="flex shrink-0 cursor-grab touch-none items-center rounded text-faint hover:text-foreground active:cursor-grabbing disabled:opacity-40"
    :disabled="props.disabled"
    aria-label="排先后：按 ↑ ↓ 上移、下移"
    @pointerdown="props.dnd.start($event, props.item)"
    @pointermove="props.dnd.move"
    @pointerup="props.dnd.end"
    @pointercancel="props.dnd.abort"
    @lostpointercapture="props.dnd.abort"
    @keydown="props.dnd.keydown($event, props.item)"
  ><GripVerticalIcon class="size-3.5" /></button>
</template>
