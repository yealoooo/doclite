<script setup lang="ts">
// 修图窗口的"版本"页签（M12-3，requirements 5.12"版本"）：从新到旧，标出当前版本；每版写类型（原始上传、重扫、修图、
// 恢复、复制）、参数摘要、谁、什么时候、审过这一版的结果。点一版在预览里看它；不是当前的有"恢复为当前"。
// 截图脚本用的属性：data-testid=edit-version（data-version、data-current、data-viewing）；version-restore。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed } from 'vue'

import type { SnapshotItem } from '@/api/types'
import { formatDateTime } from '@/lib/format'
import { snapshotTypeLabel } from '@/lib/files'
import { settingsSummary } from '@/lib/imageedit'
import { rejectReasonsText } from '@/lib/reject-reasons'

const props = defineProps<{
  snapshots: SnapshotItem[]
  /** 正在预览里看的版本。 */
  viewing: string | null
  /** 正在恢复的版本。 */
  restoring: string | null
  /** 不能恢复（正在保存、出了冲突要重新打开）。 */
  disabled: boolean
}>()

const emit = defineEmits<{
  view: [snapshotId: string]
  restore: [snapshot: SnapshotItem]
}>()

const ordered = computed(() => [...props.snapshots].reverse())
const currentSid = computed(() => props.snapshots[props.snapshots.length - 1]?.snapshot_id ?? null)

/** 类型之后的说明：修图的参数、恢复自哪一版、复制自别的文件、上传时的文件名。 */
function note(s: SnapshotItem): string {
  const ops = s.edit_ops ?? {}
  switch (s.snapshot_type) {
    case 'edit':
      return settingsSummary(ops.settings as Record<string, unknown> | undefined)
    case 'restore': {
      const from = typeof ops.source_version_no === 'number' ? `恢复为 v${ops.source_version_no}` : '恢复旧版本'
      const set = ops.settings ? settingsSummary(ops.settings as Record<string, unknown>) : ''
      return set && set !== '没有调整' ? `${from}（${set}）` : from
    }
    case 'copy':
      return '从另一页复制来的'
    default:
      return s.upload_name ?? ''
  }
}

function reviewText(s: SnapshotItem): string {
  const r = s.review
  if (!r) return ''
  return r.result === 'approved' ? `通过：${r.reviewer_name}` : `驳回：${rejectReasonsText(r.reject_reasons)}（${r.reviewer_name}）`
}

function tagClass(s: SnapshotItem): string {
  if (s.snapshot_id === currentSid.value) return 'bg-fill-strong font-medium text-foreground'
  if (s.snapshot_type === 'edit' || s.snapshot_type === 'restore') return 'bg-fill text-muted-foreground'
  return 'bg-muted text-muted-foreground'
}
</script>

<template>
  <ol class="flex flex-col" data-testid="edit-versions">
    <li
      v-for="s in ordered"
      :key="s.snapshot_id"
      class="grid cursor-pointer grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-2 rounded-md border-b border-border/70 px-1.5 py-2 text-xs last:border-b-0"
      :class="props.viewing === s.snapshot_id ? 'bg-info-soft' : 'hover:bg-muted/60'"
      data-testid="edit-version"
      :data-version="s.version_no"
      :data-current="s.snapshot_id === currentSid ? 'true' : undefined"
      :data-viewing="props.viewing === s.snapshot_id ? 'true' : undefined"
      :title="props.viewing === s.snapshot_id ? '预览里正在看这一版' : '点一下在预览里看这一版'"
      @click="emit('view', s.snapshot_id)"
    >
      <span class="mt-0.5 rounded px-1.5 font-mono text-2xs leading-5" :class="tagClass(s)">v{{ s.version_no }}</span>
      <div class="min-w-0">
        <div class="text-foreground">
          <b class="font-medium">{{ snapshotTypeLabel(s.snapshot_type) }}</b>
          <template v-if="note(s)">：{{ note(s) }}</template>
        </div>
        <div class="text-2xs leading-4 text-muted-foreground">
          {{ s.created_by_name ?? '系统' }} · {{ formatDateTime(s.created_at) }}
          <template v-if="s.snapshot_id === currentSid"> · <span class="font-medium text-foreground">当前版本</span></template>
        </div>
        <div
          v-if="reviewText(s)"
          class="text-2xs leading-4"
          :class="s.review?.result === 'rejected' ? 'text-destructive' : 'text-muted-foreground'"
          data-testid="edit-version-review"
        >{{ reviewText(s) }}</div>
      </div>
      <button
        v-if="s.snapshot_id !== currentSid"
        type="button"
        class="inline-flex h-6 items-center gap-1 rounded-md border bg-background px-2 text-2xs whitespace-nowrap text-foreground hover:bg-muted disabled:opacity-45"
        :disabled="props.disabled || !!props.restoring"
        data-testid="version-restore"
        @click.stop="emit('restore', s)"
      >
        <LoaderCircleIcon v-if="props.restoring === s.snapshot_id" class="size-3 animate-spin" />恢复为当前
      </button>
      <span v-else />
    </li>
  </ol>
</template>
