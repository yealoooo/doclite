<script setup lang="ts">
import { computed } from 'vue'
import { RouterView } from 'vue-router'

import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { editNoteSpot, editNoteVars } from '@/lib/edit-note'
// M7-11：托盘菜单的"设置…"（只在有 settings 能力的客户端里订阅）。
import { useTraySettings } from '@/composables/useTraySettings'

useTraySettings()

/** 提示都在顶上中间；编辑器的（bottom-left）落在大图区域底部中间，见 lib/edit-note。 */
const noteVars = computed(() => editNoteVars(editNoteSpot.value))
</script>

<template>
  <TooltipProvider :delay-duration="150">
    <RouterView />
  </TooltipProvider>
  <Toaster
    position="top-center"
    :style="noteVars"
    close-button
    :toast-options="{ classes: { toast: 'rounded-xl! shadow-overlay! text-sm!' } }"
  />
</template>
