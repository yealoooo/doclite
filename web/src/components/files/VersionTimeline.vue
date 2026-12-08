<script setup lang="ts">
// 版本和审核（M22-6，requirements 5.8"审核台"、5.12；设计稿 doclite-compare-sidebar.html）：审核台详情栏（ReviewDetail）、文件目录 ⓘ
// 详情栏（FileDetailPanel）共用。一个文件的各个版本竖排成时间线，新的在上，每版挂它的审核结果：
// - 每版：圆点（当前蓝、驳回红、通过绿、其余灰）、"v3 修图"、当前版本蓝色"当前"，右边状态小标签（红"驳回 · 原因"、绿"通过"、
//   当前版本待审橙"待审"、待分配灰"待分配"），下面"人 · 时间"；驳回有说明时一个红边引用框（说明 + "审核人 审 · 时间"），没有说明时
//   只写那一行。审核结果取自 reviews（审核台：files/{fid}/reviews 的行，分配人、分配时间放进悬停提示），不给时取 snapshots 每一版的
//   review（文件目录）。当前版本的状态按 status（文件现在的审核状态）：待审、待分配时不看那一版以前的结果。
// - 旧版本"和当前对比"（compare 事件，左旧右当前）；正在对比的那版框出来，写"正在和当前对比"。pickable（审核台）时三版以上每版
//   多一个勾选框，勾两个出"对比 vX 和 vY"。
// - 标题行右边是插槽 aside（审核台"第 n 轮"，文件目录"版本历史 ›"）。时间今年的不写年份，悬停看完整时间。
// 截图脚本用的属性：data-testid=version-timeline；snapshot-item（data-version、data-current、data-result、data-picked、data-comparing）；
// prev-reject（data-version，上次驳回的那一版的内容）；review-record（data-status、data-result）；snapshot-compare；snapshot-pick；
// compare-picked。
import { computed, ref, watch } from 'vue'

import type { FileReviewRow, SnapshotItem } from '@/api/types'
import { formatSpec, snapshotLabel } from '@/lib/files'
import { formatDateTime, formatShortDateTime } from '@/lib/format'
import { rejectReasonsText } from '@/lib/reject-reasons'
import { resultForSnapshot } from '@/lib/reviews'

const props = defineProps<{
  /** 各个版本（从旧到新，最后一个是当前版本）。 */
  snapshots: readonly SnapshotItem[]
  /** 文件现在的审核状态（unassigned、pending、approved、rejected）。 */
  status: string
  /** 审核台：这个文件的分配行（files/{fid}/reviews，按分配的先后）；不给时用 snapshots 每一版的 review。 */
  reviews?: readonly FileReviewRow[] | null
  /** 正在对比的两个快照（snapshot_id）。 */
  comparing?: readonly [string, string] | null
  /** 上次驳回的那一版（第 2 轮起，testid prev-reject）。 */
  prevRejectSid?: string | null
  /** 三版以上时每版有勾选框、可以勾两版对比（审核台）；文件目录不给。 */
  pickable?: boolean
}>()

const emit = defineEmits<{
  /** 对比这两个版本（左、右的 snapshot_id，左边是旧的）。 */
  compare: [left: string, right: string]
}>()

/** 一版的审核结果（时间线上挂的）。 */
interface NodeReview {
  kind: 'approved' | 'rejected' | 'pending' | 'unassigned'
  reasons: string
  comment: string | null
  /** "审核人 审 · 时间"（待审时"分给 某人 审"）；没有为空。 */
  line: string
  /** 悬停提示：完整时间、谁什么时候分配的。 */
  title?: string
  /** 来自哪一条分配行（data-status）。 */
  rowStatus?: string
}

const ordered = computed(() => [...props.snapshots].reverse())
const currentSid = computed(() => props.snapshots[props.snapshots.length - 1]?.snapshot_id ?? null)

function assignedText(r: FileReviewRow): string {
  return `${r.assigned_by_name} 分配于 ${formatDateTime(r.assigned_at)}`
}

function resultOf(s: SnapshotItem): NodeReview | null {
  if (props.reviews) {
    const r = resultForSnapshot(props.reviews, s.snapshot_id)
    if (!r) return null
    return {
      kind: r.result === 'approved' ? 'approved' : 'rejected',
      reasons: rejectReasonsText(r.reject_reasons),
      comment: r.comment,
      line: `${r.reviewer_name} 审 · ${formatShortDateTime(r.reviewed_at)}`,
      title: `${r.reviewer_name} 审于 ${formatDateTime(r.reviewed_at)}；${assignedText(r)}`,
      rowStatus: r.status,
    }
  }
  const v = s.review
  if (!v) return null
  return {
    kind: v.result,
    reasons: rejectReasonsText(v.reject_reasons),
    comment: v.comment,
    line: `${v.reviewer_name} 审 · ${formatShortDateTime(v.reviewed_at)}`,
    title: `${v.reviewer_name} 审于 ${formatDateTime(v.reviewed_at)}`,
  }
}

function reviewOf(s: SnapshotItem): NodeReview | null {
  if (s.snapshot_id === currentSid.value && (props.status === 'pending' || props.status === 'unassigned')) {
    if (props.status === 'unassigned') return { kind: 'unassigned', reasons: '', comment: null, line: '' }
    const open = [...(props.reviews ?? [])].reverse().find((r) => r.status === 'open')
    return {
      kind: 'pending',
      reasons: '',
      comment: null,
      line: open ? `分给 ${open.reviewer_name} 审` : '',
      title: open ? assignedText(open) : undefined,
      rowStatus: open ? 'open' : undefined,
    }
  }
  return resultOf(s)
}

const nodes = computed(() =>
  ordered.value.map((s) => {
    const review = reviewOf(s)
    const current = s.snapshot_id === currentSid.value
    return {
      s,
      current,
      review,
      dot: current ? 'cur' : review?.kind === 'rejected' ? 'rej' : review?.kind === 'approved' ? 'ok' : '',
    }
  }),
)

const PILL: Record<NodeReview['kind'], string> = { approved: 'green', rejected: 'red', pending: 'orange', unassigned: '' }

function pillText(r: NodeReview): string {
  if (r.kind === 'rejected') return r.reasons ? `驳回 · ${r.reasons}` : '驳回'
  return r.kind === 'approved' ? '通过' : r.kind === 'pending' ? '待审' : '待分配'
}

function whoTitle(s: SnapshotItem): string {
  return `${s.created_by_name ?? '系统'} ${formatDateTime(s.created_at)} · ${formatSpec(s)}`
}

// ---------- 对比 ----------

function isComparing(sid: string): boolean {
  return !!props.comparing && props.comparing.includes(sid)
}
const comparingCurrent = computed(() => !!currentSid.value && isComparing(currentSid.value))

function compareWithCurrent(s: SnapshotItem) {
  if (currentSid.value && s.snapshot_id !== currentSid.value) emit('compare', s.snapshot_id, currentSid.value)
}

/** 勾来对比的版本（最多两个）。 */
const picked = ref<string[]>([])
watch(
  () => props.snapshots.map((s) => s.snapshot_id).join(','),
  () => {
    picked.value = []
  },
)

function togglePick(sid: string) {
  const list = picked.value.filter((x) => x !== sid)
  if (list.length === picked.value.length) {
    list.push(sid)
    // 最多两个：再勾第三个时去掉最早勾的那个。
    while (list.length > 2) list.shift()
  }
  picked.value = list
}

const pickedPair = computed(() => {
  if (picked.value.length !== 2) return null
  const a = props.snapshots.find((s) => s.snapshot_id === picked.value[0])
  const b = props.snapshots.find((s) => s.snapshot_id === picked.value[1])
  if (!a || !b) return null
  return a.version_no < b.version_no ? ([a, b] as const) : ([b, a] as const)
})
</script>

<template>
  <section data-testid="version-timeline">
    <h4 class="flex items-center gap-2">
      版本和审核
      <span class="flex-1" />
      <slot name="aside" />
    </h4>
    <div class="mt-1.5">
      <div
        v-for="(n, i) in nodes"
        :key="n.s.snapshot_id"
        class="relative pb-3.5 pl-[22px]"
        :class="isComparing(n.s.snapshot_id) && !n.current ? '-ml-1 rounded-lg pt-1 pr-1 pl-[26px] shadow-[0_0_0_2px_rgba(0,122,255,0.35)]' : ''"
        data-testid="snapshot-item"
        :data-version="n.s.version_no"
        :data-current="n.current ? 'true' : undefined"
        :data-result="n.review?.kind"
        :data-picked="picked.includes(n.s.snapshot_id) ? 'true' : undefined"
        :data-comparing="isComparing(n.s.snapshot_id) ? 'true' : undefined"
      >
        <span
          v-if="i < nodes.length - 1"
          class="absolute -bottom-0.5 w-[1.5px] bg-border"
          :class="isComparing(n.s.snapshot_id) && !n.current ? 'top-[18px] left-[10px]' : 'top-[14px] left-[6px]'"
        />
        <span
          class="absolute size-3 rounded-full"
          :class="[
            isComparing(n.s.snapshot_id) && !n.current ? 'top-[9px] left-[5px]' : 'top-[5px] left-[1px]',
            n.dot === 'cur'
              ? 'bg-primary'
              : n.dot === 'rej'
                ? 'bg-background shadow-[inset_0_0_0_2px_var(--destructive)]'
                : n.dot === 'ok'
                  ? 'bg-background shadow-[inset_0_0_0_2px_var(--ok)]'
                  : 'bg-background shadow-[inset_0_0_0_2px_var(--faint)]',
          ]"
        />
        <div
          :data-testid="n.s.snapshot_id === props.prevRejectSid ? 'prev-reject' : undefined"
          :data-version="n.s.snapshot_id === props.prevRejectSid ? n.s.version_no : undefined"
        >
          <div class="flex min-w-0 items-center gap-1.5">
            <b class="shrink-0 font-semibold">v{{ n.s.version_no }}</b>
            <span class="min-w-0 truncate" :title="snapshotLabel(n.s)">{{ snapshotLabel(n.s) }}</span>
            <span v-if="n.current" class="ui-pill blue">当前</span>
            <span class="flex-1" />
            <span
              v-if="n.review"
              class="ui-pill min-w-0"
              :class="PILL[n.review.kind]"
              :title="pillText(n.review)"
            ><span class="truncate">{{ pillText(n.review) }}</span></span>
            <input
              v-if="props.pickable && nodes.length > 2"
              type="checkbox"
              class="size-3.5 shrink-0 accent-[var(--primary)]"
              :checked="picked.includes(n.s.snapshot_id)"
              :aria-label="`选 v${n.s.version_no} 来对比`"
              data-testid="snapshot-pick"
              @change="togglePick(n.s.snapshot_id)"
            />
          </div>
          <div class="mt-px truncate text-xs text-muted-foreground" :title="whoTitle(n.s)">
            {{ n.s.created_by_name ?? '系统' }} · {{ formatShortDateTime(n.s.created_at) }}
          </div>
          <div
            v-if="n.review && n.review.kind === 'rejected' && n.review.comment"
            class="mt-1.5 rounded-r-[7px] border-l-[2.5px] border-destructive/55 bg-[#fff6f5] px-2 py-1.5 text-[12.5px] [overflow-wrap:anywhere]"
            data-testid="review-record"
            :data-status="n.review.rowStatus ?? 'done'"
            data-result="rejected"
          >
            {{ n.review.comment }}
            <div class="mt-0.5 text-[11.5px] text-muted-foreground" :title="n.review.title">{{ n.review.line }}</div>
          </div>
          <div
            v-else-if="n.review?.line"
            class="mt-0.5 truncate text-xs text-muted-foreground"
            :title="n.review.title"
            data-testid="review-record"
            :data-status="n.review.rowStatus ?? (n.review.kind === 'pending' ? 'open' : 'done')"
            :data-result="n.review.kind === 'approved' || n.review.kind === 'rejected' ? n.review.kind : undefined"
          >{{ n.review.line }}</div>
        </div>
        <template v-if="!n.current">
          <div v-if="isComparing(n.s.snapshot_id)" class="mt-0.5 text-xs text-primary">{{ comparingCurrent ? '正在和当前对比' : '正在对比' }}</div>
          <button
            v-else
            type="button"
            class="mt-0.5 text-xs font-medium text-primary hover:underline"
            data-testid="snapshot-compare"
            @mousedown.prevent
            @click="compareWithCurrent(n.s)"
          >和当前对比</button>
        </template>
      </div>
    </div>
    <button
      v-if="pickedPair"
      type="button"
      class="-mt-1 mb-1 h-7 w-full rounded-[7px] bg-fill text-sm font-medium hover:bg-fill-strong"
      data-testid="compare-picked"
      @mousedown.prevent
      @click="emit('compare', pickedPair[0].snapshot_id, pickedPair[1].snapshot_id)"
    >
      对比 v{{ pickedPair[0].version_no }} 和 v{{ pickedPair[1].version_no }}
    </button>
  </section>
</template>
