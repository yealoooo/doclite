<script setup lang="ts">
// 编辑器的"历史版本"（requirements 5.12"编辑器"）：从新到旧，标出当前版本；每版写类型（原始上传、重扫、修图、恢复、复制）、
// 谁、什么时候、审过这一版的结果。点一版在中间看它；不是当前的有"恢复为当前"。
// M22-2（客户端有能力 imageops5 时，history 给了）：每版下面写那一次做的几步（imageops_history）；中间正在看的那一版（expanded）
// 一步一行，指着一步（hover-step）在图上亮出位置、点一下（focus-step）放大过去；有更早的版本的有"对比"（它和它的上一版）。
// 截图脚本用的属性：data-testid=edit-versions；edit-version（data-version、data-current、data-viewing、data-expanded）；version-restore；
// edit-version-review；edit-version-compare；edit-version-steps（没展开时的一句）；edit-step（data-index、data-type、data-on）；edit-step-inferred。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed } from 'vue'

import type { SnapshotItem } from '@/api/types'
import { noStepsText, stepText, stepsSummary, type VersionSteps } from '@/lib/compare'
import { snapshotTypeLabel } from '@/lib/files'
import { formatDateTime } from '@/lib/format'
import { rejectReasonsText } from '@/lib/reject-reasons'

const props = defineProps<{
  snapshots: SnapshotItem[]
  /** 正在中间看的版本。 */
  viewing: string | null
  /** 正在恢复的版本。 */
  restoring: string | null
  /** 每一版的几步（按 snapshot_id；M22-2，没有 imageops5 时不给）。 */
  history?: ReadonlyMap<string, VersionSteps> | null
  /** 一步一行列出来的那一版（中间正在显示的）。 */
  expanded?: string | null
  /** 亮着的那一步（第几步）。 */
  activeStep?: number | null
  /** 能对比（M22-2）。 */
  canCompare?: boolean
}>()

const emit = defineEmits<{
  view: [snapshot: SnapshotItem]
  restore: [snapshot: SnapshotItem]
  /** 指着一步（null：移开了）。 */
  'hover-step': [snapshot: SnapshotItem, index: number | null]
  'focus-step': [snapshot: SnapshotItem, index: number]
  /** 和它的上一版对比。 */
  compare: [snapshot: SnapshotItem]
}>()

const ordered = computed(() => [...props.snapshots].reverse())
const currentSid = computed(() => props.snapshots[props.snapshots.length - 1]?.snapshot_id ?? null)
const firstSid = computed(() => props.snapshots[0]?.snapshot_id ?? null)

function typeText(s: SnapshotItem): string {
  const from = s.snapshot_type === 'restore' ? s.edit_ops?.source_version_no : null
  return typeof from === 'number' ? `恢复为 v${from}` : snapshotTypeLabel(s.snapshot_type)
}

function reviewText(s: SnapshotItem): string {
  const r = s.review
  if (!r) return ''
  return r.result === 'approved' ? `通过 · ${r.reviewer_name}` : `驳回：${rejectReasonsText(r.reject_reasons)} · ${r.reviewer_name}`
}

function stepsOf(s: SnapshotItem): VersionSteps | null {
  return props.history?.get(s.snapshot_id) ?? null
}

/** 没展开的版本写一句："自动纠斜、去黑边、擦除"。 */
function summary(s: SnapshotItem): string {
  const v = stepsOf(s)
  if (!v) return ''
  return v.steps.length ? stepsSummary(v) : noStepsText(v)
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
      :data-expanded="props.expanded === s.snapshot_id && stepsOf(s) ? 'true' : undefined"
      @click="emit('view', s)"
    >
      <div class="flex items-center gap-2">
        <span class="font-medium text-foreground">v{{ s.version_no }} {{ typeText(s) }}</span>
        <span v-if="s.snapshot_id === currentSid" class="text-muted-foreground">当前</span>
        <span class="flex-1" />
        <button
          v-if="props.canCompare && s.snapshot_id !== firstSid"
          type="button"
          class="text-primary hover:opacity-70"
          title="和它的上一版对比"
          data-testid="edit-version-compare"
          @click.stop="emit('compare', s)"
        >对比</button>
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
      <template v-if="stepsOf(s)">
        <div v-if="props.expanded === s.snapshot_id && stepsOf(s)!.steps.length" class="mt-1 -mx-1" @click.stop>
          <div
            v-for="(st, i) in stepsOf(s)!.steps"
            :key="i"
            class="flex items-center gap-2 rounded-[6px] px-1 py-1"
            :class="[props.activeStep === i ? 'bg-background' : 'hover:bg-background/70', stepText(st).removed ? 'text-[#b25f00]' : 'text-foreground']"
            data-testid="edit-step"
            :data-index="i"
            :data-type="st.type"
            :data-on="props.activeStep === i ? 'true' : undefined"
            @mouseenter="emit('hover-step', s, i)"
            @mouseleave="emit('hover-step', s, null)"
            @click="emit('focus-step', s, i)"
          >
            <span
              class="flex size-4 shrink-0 items-center justify-center rounded-full text-[10px] font-semibold"
              :class="props.activeStep === i ? (stepText(st).removed ? 'bg-[#ff9500] text-white' : 'bg-primary text-white') : 'bg-fill-strong text-muted-foreground'"
            >{{ i + 1 }}</span>
            <span class="min-w-0 truncate">{{ stepText(st).label }}</span>
            <span class="ml-auto shrink-0" :class="stepText(st).muted ? 'text-faint' : 'text-muted-foreground'">{{ stepText(st).value }}</span>
          </div>
          <p v-if="stepsOf(s)!.inferred" class="px-1 pt-0.5 text-2xs text-faint" data-testid="edit-step-inferred">以前存的，按参数推出，没有先后</p>
        </div>
        <div v-else class="mt-0.5 truncate text-muted-foreground" data-testid="edit-version-steps">{{ summary(s) }}</div>
      </template>
    </li>
  </ol>
</template>
