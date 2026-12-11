<script setup lang="ts">
// 处理流程的按钮（操作栏没处理时、工具板最上面）：一行两个，单数时最后一个占整行；服务器上显示为按钮的流程，预置的"清理背景"
// 在第一个，取不到时只有内置的清理背景。点了一次加上几步（useOpsEditor 的 applyFlow）。气泡写做哪几步。改流程时不能点。
// 截图脚本用的属性：ops-flow（data-name、data-preset、data-flow-id）。
import type { ImageFlow } from '@/api/image-flows'
import { flowTip } from '@/lib/image-flow'
import { useImageFlowsStore } from '@/stores/image-flows'

import { flowBubble, flowWide } from './ops-panel-rules'
import { useBubbleHint } from './useHoverBubble'

const props = defineProps<{
  disabled: boolean
  /** 正在改流程。 */
  editing: boolean
}>()
const emit = defineEmits<{ run: [flow: ImageFlow] }>()

const flows = useImageFlowsStore()
const hint = useBubbleHint()
</script>

<template>
  <div class="grid grid-cols-2 gap-[5px]">
    <span
      v-for="(f, k) in flows.buttons"
      :key="f.id"
      class="flex min-w-0"
      :class="{ 'col-span-2': flowWide(k, flows.buttons.length) }"
      v-bind="hint(() => flowBubble(f.flow_name, flowTip(f.steps), props.editing))"
    >
      <button
        type="button"
        class="h-7 w-full min-w-0 truncate rounded-[7px] bg-fill px-1.5 font-medium text-primary enabled:hover:bg-fill-strong enabled:active:bg-black/15 disabled:pointer-events-none disabled:opacity-40"
        :disabled="props.disabled || props.editing"
        data-testid="ops-flow"
        :data-name="f.flow_name"
        :data-preset="f.is_preset ? 'true' : undefined"
        :data-flow-id="f.id"
        @click="emit('run', f)"
      >{{ f.flow_name }}</button>
    </span>
  </div>
</template>
