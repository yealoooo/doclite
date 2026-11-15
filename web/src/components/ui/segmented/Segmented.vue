<script setup lang="ts" generic="T extends string | number">
// 分段控件（M17，requirements 5.13）：几个选项里选一个，v-model 是选中的 value。样式是 style.css 的 .ui-seg
// （手写按钮的地方直接用那个类）。每个按钮带 data-value；选项可以带 testid、count（跟在文字后面的数）、disabled。
import type { HTMLAttributes } from 'vue'

import { cn } from '@/lib/utils'

export interface SegmentedOption<V> {
  value: V
  label: string
  count?: number | null
  disabled?: boolean
  testid?: string
}

const props = withDefaults(
  defineProps<{
    options: readonly SegmentedOption<T>[]
    size?: 'default' | 'sm'
    label?: string
    class?: HTMLAttributes['class']
  }>(),
  { size: 'default', label: undefined, class: undefined },
)

const model = defineModel<T>({ required: true })
</script>

<template>
  <div :class="cn('ui-seg', props.size === 'sm' ? 'sm' : '', props.class)" role="radiogroup" :aria-label="props.label">
    <button
      v-for="o in props.options"
      :key="o.value"
      type="button"
      role="radio"
      :aria-checked="model === o.value"
      :disabled="o.disabled"
      :data-value="o.value"
      :data-testid="o.testid"
      @click="model = o.value"
    >
      {{ o.label }}<span v-if="o.count != null" class="text-muted-foreground tabular-nums">{{ o.count }}</span>
    </button>
  </div>
</template>
