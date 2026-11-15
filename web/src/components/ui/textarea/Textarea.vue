<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { useVModel } from '@vueuse/core'
import { cn } from '@/lib/utils'

const props = defineProps<{
  class?: HTMLAttributes['class']
  defaultValue?: string | number
  modelValue?: string | number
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
  <textarea
    v-model="modelValue"
    data-slot="textarea"
    :class="cn('bg-fill focus-visible:ring-ring/40 aria-invalid:ring-destructive/40 rounded-[7px] text-sm transition-shadow focus-visible:ring-3 aria-invalid:ring-2 min-w-0 outline-none placeholder:text-faint disabled:cursor-not-allowed disabled:opacity-50 flex field-sizing-content min-h-16 w-full px-2.5 py-1.5', props.class)"
  />
</template>
