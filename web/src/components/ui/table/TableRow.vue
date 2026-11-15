<script setup lang="ts">
import type { HTMLAttributes } from 'vue'
import { cn } from '@/lib/utils'

const props = defineProps<{
  class?: HTMLAttributes['class']
}>()
</script>

<template>
  <tr
    data-slot="table-row"
    :class="cn('hover:bg-fill/60 data-[state=selected]:bg-fill-strong border-b transition-colors has-aria-expanded:bg-fill/60', props.class)"
  >
    <slot />
  </tr>
</template>
