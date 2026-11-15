<script setup lang="ts" generic="T">
// 原生下拉框（M10-5）：样式和 Input 一样（浅灰底、焦点环、字号）。高度：default、sm 都是 28px（和 Input、按钮一样），
// xs 24px（表格里）。用 v-model；<option> 写在插槽里。
import type { HTMLAttributes } from 'vue'

import { cn } from '@/lib/utils'

const props = withDefaults(defineProps<{ size?: 'default' | 'sm' | 'xs'; class?: HTMLAttributes['class'] }>(), {
  size: 'default',
  class: undefined,
})

const model = defineModel<T>()
</script>

<template>
  <select
    v-model="model"
    data-slot="native-select"
    :class="
      cn(
        'bg-fill focus-visible:ring-ring/40 aria-invalid:ring-destructive/40 rounded-[7px] text-sm transition-shadow focus-visible:ring-3 aria-invalid:ring-2 min-w-0 outline-none placeholder:text-faint disabled:cursor-not-allowed disabled:opacity-50 text-foreground',
        props.size === 'xs' ? 'h-6 rounded-md px-1.5 text-xs' : 'h-7 px-2',
        props.class,
      )
    "
  >
    <slot />
  </select>
</template>
