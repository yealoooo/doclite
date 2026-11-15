<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { useVModel } from '@vueuse/core'
import { cn } from '@/lib/utils'

const props = defineProps<{
  defaultValue?: string | number
  modelValue?: string | number
  class?: HTMLAttributes['class']
}>()

const emits = defineEmits<{
  (e: 'update:modelValue', payload: string | number): void
}>()

const modelValue = useVModel(props, 'modelValue', emits, {
  passive: true,
  defaultValue: props.defaultValue,
})
</script>

<template>
  <input
    v-model="modelValue"
    data-slot="input"
    :class="cn(
      'bg-fill focus-visible:ring-ring/40 aria-invalid:ring-destructive/40 rounded-[7px] text-sm transition-shadow focus-visible:ring-3 aria-invalid:ring-2 min-w-0 outline-none placeholder:text-faint disabled:cursor-not-allowed disabled:opacity-50 h-7 w-full px-2.5 file:h-6 file:text-sm file:font-medium file:inline-flex file:border-0 file:bg-transparent file:text-foreground disabled:pointer-events-none',
      props.class,
    )"
  >
</template>
