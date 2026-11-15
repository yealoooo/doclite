<script setup lang="ts">
// 页头的"图标 / 列表"切换（/files、/review-assign），配合 entries.ts 的 useViewMode。
import { LayoutGridIcon, ListIcon } from '@lucide/vue'

import type { ViewMode } from './entries'

const view = defineModel<ViewMode>({ required: true })
</script>

<template>
  <div class="ui-seg sm" role="radiogroup" aria-label="视图">
    <button
      type="button"
      role="radio"
      :aria-checked="view === 'icons'"
      class="flex items-center gap-1"
      data-testid="view-icons"
      @click="view = 'icons'"
    >
      <LayoutGridIcon class="size-3.5" />图标
    </button>
    <button
      type="button"
      role="radio"
      :aria-checked="view === 'list'"
      class="flex items-center gap-1"
      data-testid="view-list"
      @click="view = 'list'"
    >
      <ListIcon class="size-3.5" />列表
    </button>
  </div>
</template>
