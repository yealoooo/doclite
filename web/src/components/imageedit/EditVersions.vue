<script setup lang="ts">
// 编辑器的"历史版本"（requirements 5.12"编辑器"）：从新到旧，标出当前版本；每版写类型（原始上传、重扫、修图、恢复、复制）、
// 谁、什么时候、审过这一版的结果。点一版在中间看它；不是当前的有"恢复为当前"。
// 截图脚本用的属性：data-testid=edit-versions；edit-version（data-version、data-current、data-viewing）；version-restore；
// edit-version-review。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed } from 'vue'

import type { SnapshotItem } from '@/api/types'
import { snapshotTypeLabel } from '@/lib/files'
import { formatDateTime } from '@/lib/format'
import { rejectReasonsText } from '@/lib/reject-reasons'

const props = defineProps<{
  snapshots: SnapshotItem[]
  /** 正在中间看的版本。 */
  viewing: string | null
  /** 正在恢复的版本。 */
  restoring: string | null
}>()

const emit = defineEmits<{
  view: [snapshot: SnapshotItem]
  restore: [snapshot: SnapshotItem]
}>()

const ordered = computed(() => [...props.snapshots].reverse())
const currentSid = computed(() => props.snapshots[props.snapshots.length - 1]?.snapshot_id ?? null)

function typeText(s: SnapshotItem): string {
  const from = s.snapshot_type === 'restore' ? s.edit_ops?.source_version_no : null
  return typeof from === 'number' ? `恢复为 v${from}` : snapshotTypeLabel(s.snapshot_type)
}

function reviewText(s: SnapshotItem): string {
  const r = s.review
  if (!r) return ''
  return r.result === 'approved' ? `通过 · ${r.reviewer_name}` : `驳回：${rejectReasonsText(r.reject_reasons)} · ${r.reviewer_name}`
}
</script>

<template>
  <ol class="flex flex-col" data-testid="edit-versions">
    <li
      v-for="s in ordered"
      :key="s.snapshot_id"
      class="-mx-2 cursor-pointer rounded-md px-2 py-2 text-xs"
      :class="props.viewing === s.snapshot_id ? 'bg-fill-strong' : 'hover:bg-fill'"
      data-testid="edit-version"
      :data-version="s.version_no"
      :data-current="s.snapshot_id === currentSid ? 'true' : undefined"
      :data-viewing="props.viewing === s.snapshot_id ? 'true' : undefined"
      @click="emit('view', s)"
    >
      <div class="flex items-center gap-2">
        <span class="font-medium text-foreground">v{{ s.version_no }} {{ typeText(s) }}</span>
        <span v-if="s.snapshot_id === currentSid" class="text-muted-foreground">当前</span>
        <span class="flex-1" />
        <button
          v-if="s.snapshot_id !== currentSid"
          type="button"
          class="inline-flex items-center gap-1 text-primary hover:opacity-70 disabled:opacity-40"
          :disabled="!!props.restoring"
          data-testid="version-restore"
          @click.stop="emit('restore', s)"
        >
          <LoaderCircleIcon v-if="props.restoring === s.snapshot_id" class="size-3 animate-spin" />恢复为当前
        </button>
      </div>
      <div class="mt-0.5 text-muted-foreground">{{ s.created_by_name ?? '系统' }} · {{ formatDateTime(s.created_at) }}</div>
      <div
        v-if="reviewText(s)"
        class="mt-0.5"
        :class="s.review?.result === 'rejected' ? 'text-destructive' : 'text-muted-foreground'"
        data-testid="edit-version-review"
      >{{ reviewText(s) }}</div>
    </li>
  </ol>
</template>
