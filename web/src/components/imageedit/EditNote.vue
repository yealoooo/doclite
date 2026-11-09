<script setup lang="ts">
// 修图窗口里"自动"的提示行（测出了什么、测不出、出错；参数又变了就不显示，见 useEditDetect）。
// 截图脚本用的属性：data-testid=edit-auto-note（data-item：orient、deskew、dewarp、erase、crop；data-tone：info、warn、error）。
import type { AutoNote, NoteItem } from './useEditDetect'

defineProps<{ item: NoteItem; note: AutoNote | null }>()
</script>

<template>
  <p
    v-if="note"
    class="hint leading-relaxed"
    :class="{ 'text-warn': note.tone === 'warn', 'text-destructive': note.tone === 'error' }"
    data-testid="edit-auto-note"
    :data-item="item"
    :data-tone="note.tone"
  >{{ note.text }}</p>
</template>
