<script setup lang="ts">
// 清单里一行滑杆（OpsRow 用）：名字、滑杆、值。拖的时候只改显示的值，松手（change；键盘每按一下也是）才发 commit，
// 由调用方记一步、马上算。调用方没接受（值没变）时滑杆回到 value。
import { nextTick, ref } from 'vue'

const props = defineProps<{
  label: string
  value: number
  min: number
  max: number
  step: number
  format: (v: number) => string
  disabled?: boolean
  /** 截图脚本用的 data-kind。 */
  kind: string
}>()
const emit = defineEmits<{ commit: [value: number] }>()

/** 正在拖的值（没在拖时为 null）。 */
const drag = ref<number | null>(null)

function onChange(el: HTMLInputElement) {
  const v = Number(el.value)
  drag.value = null
  if (Number.isFinite(v) && v !== props.value) emit('commit', v)
  void nextTick(() => {
    if (Number(el.value) !== props.value) el.value = String(props.value)
  })
}
</script>

<template>
  <div class="flex h-[30px] items-center gap-2 text-xs text-muted-foreground">
    <span class="w-12 shrink-0 whitespace-nowrap">{{ props.label }}</span>
    <input
      type="range"
      class="h-[3px] min-w-0 flex-1 accent-primary"
      :aria-label="props.label"
      :min="props.min"
      :max="props.max"
      :step="props.step"
      :value="drag ?? props.value"
      :disabled="props.disabled"
      data-testid="op-slider"
      :data-kind="props.kind"
      @input="drag = Number(($event.target as HTMLInputElement).value)"
      @change="onChange($event.target as HTMLInputElement)"
    />
    <span class="w-10 shrink-0 text-right text-foreground tabular-nums" data-testid="slider-value" :data-kind="props.kind">{{ props.format(drag ?? props.value) }}</span>
  </div>
</template>
