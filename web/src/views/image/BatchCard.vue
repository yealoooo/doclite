<script setup lang="ts">
// 图像处理页右栏下面的批次卡片（M12-4，requirements 5.12"执行""撤销这次批量"，Mockup 第 2 节"上一次批量"）：
// 这个项目最近开始的一批（本机记录），不管做到哪一步都显示在这里。
// - 处理中：按页的进度条、完成 / 跳过 / 失败 / 还剩的数字，"暂停"。暂停了：写清楚为什么停（自己暂停、客户端关掉、登录失效、
//   换过服务器地址），"继续"接着做。
// - 跳过的列出页名和原因，失败的列出页名和原因，"重试失败的"（imageedit_batch_resume retryFailed）。
// - "撤销这次批量"（没在处理时）：先确认（每页恢复到批量之前的版本；之后又被人改过的页不动）；撤销中有进度、能暂停；撤销后列出
//   没撤销的页（之后又被改过的、撤销失败的），撤销失败的可以再撤销一次。
// 截图脚本用的属性：data-testid=batch-card（data-state、data-batch-id、data-paused-reason）、batch-card-title、batch-progress
// （data-pct）、batch-counts、batch-paused、batch-pause、batch-resume、batch-retry、batch-undo；batch-skipped、batch-failed、
// batch-undo-skipped、batch-undo-failed（列表，每项 batch-item：data-file-id）。
import { LoaderCircleIcon, PauseIcon, PlayIcon, RotateCcwIcon, Undo2Icon } from '@lucide/vue'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'

import ConfirmDialog from '@/components/app/ConfirmDialog.vue'
import { type BatchPage, batchErrorText, batchTime, opsSummary, pausedReasonText, skipReasonText } from '@/lib/imagebatch'

import type { ImageBatch } from './useImageBatch'

const props = defineProps<{
  batch: ImageBatch
  /** 页名（file_id → 名字）。 */
  nameOf: (fileId: string, index: number) => string
}>()

const s = computed(() => props.batch.status.value)
const c = computed(() => s.value?.counts ?? null)
const undoPhase = computed(() => {
  const st = s.value?.state
  return st === 'undoing' || st === 'undo_paused' || st === 'undone'
})

const title = computed(() => {
  switch (s.value?.state) {
    case 'running':
      return '正在处理'
    case 'paused':
      return '已暂停'
    case 'finished':
      return '上一次批量'
    case 'undoing':
      return '正在撤销'
    case 'undo_paused':
      return '撤销已暂停'
    case 'undone':
      return '上一次批量（已撤销）'
    default:
      return ''
  }
})

const progress = computed(() => {
  const n = c.value
  if (!n) return 0
  if (undoPhase.value) {
    const base = n.done || 1
    return Math.round(((n.undo_done + n.undo_skipped + n.undo_failed) / base) * 100)
  }
  return n.total ? Math.round(((n.done + n.skipped + n.failed) / n.total) * 100) : 0
})

const countsText = computed(() => {
  const n = c.value
  if (!n) return ''
  if (undoPhase.value) {
    const parts = [`已撤销 ${n.undo_done} 页`]
    if (n.undo_skipped) parts.push(`没动 ${n.undo_skipped} 页`)
    if (n.undo_failed) parts.push(`失败 ${n.undo_failed} 页`)
    const left = n.done - n.undo_done - n.undo_skipped - n.undo_failed
    if (s.value?.state !== 'undone' && left > 0) parts.push(`还剩 ${left} 页`)
    return parts.join(' · ')
  }
  const parts = [`完成 ${n.done} 页`, `跳过 ${n.skipped} 页`]
  if (n.failed) parts.push(`失败 ${n.failed} 页`)
  const left = n.pending + n.processing
  if (left) parts.push(`还剩 ${left} 页`)
  return parts.join(' · ')
})

/** 这一批里满足条件的页（按开始时的顺序，i 是第几个）。 */
const pagesIn = (pred: (p: BatchPage) => boolean) =>
  computed(() =>
    props.batch.order.value
      .map((id, i) => ({ page: props.batch.pages.get(id), i }))
      .filter((x): x is { page: BatchPage; i: number } => !!x.page && pred(x.page)),
  )

const skipped = pagesIn((p) => p.state === 'skipped')
const failed = pagesIn((p) => p.state === 'failed')
const undoSkipped = pagesIn((p) => p.undo === 'skipped')
const undoFailed = pagesIn((p) => p.undo === 'failed')

const canUndo = computed(() => {
  const st = s.value?.state
  return (st === 'paused' || st === 'finished' || st === 'undo_paused') && (c.value?.done ?? 0) > 0
})

async function run(fn: () => Promise<unknown>) {
  if (props.batch.acting.value) return
  try {
    await fn()
  } catch (e) {
    toast.error(batchErrorText(e))
    void props.batch.reload()
  }
}

const askUndo = ref(false)
const undoText = computed(() => {
  const n = c.value
  if (!n) return ''
  const parts = [
    `这一批处理完的 ${n.done} 页每页恢复到批量之前的版本（再加一个版本，已有的版本不删）；之后又被人改过的页不动，撤销后会列出来。`,
  ]
  if (s.value?.state === 'paused' && n.pending + n.failed > 0) parts.push(`还没做完的 ${n.pending + n.failed} 页不再处理。`)
  parts.push('已驳回的页恢复后会回去再审。')
  return parts.join('')
})

function doUndo() {
  askUndo.value = false
  void run(props.batch.undo)
}
</script>

<template>
  <div
    v-if="s"
    class="image-batch grp"
    data-testid="batch-card"
    :data-state="s.state"
    :data-batch-id="s.batch_id"
    :data-paused-reason="s.paused_reason ?? undefined"
  >
    <h5>
      <span data-testid="batch-card-title">{{ title }}</span>
      <span class="hint min-w-0 truncate font-normal" :title="`${s.label} · ${opsSummary(s.ops)}`">{{ batchTime(s.created_at) }} · {{ s.label }}</span>
    </h5>
    <p class="hint truncate" data-testid="batch-ops">{{ opsSummary(s.ops) }} · 共 {{ c?.total ?? 0 }} 页</p>
    <div class="prog" data-testid="batch-progress" :data-pct="progress"><b :style="{ width: `${progress}%` }" /></div>
    <div class="row">
      <span data-testid="batch-counts">{{ countsText }}</span>
    </div>

    <p
      v-if="s.state === 'paused' || s.state === 'undo_paused'"
      class="mt-1 rounded-md bg-warn-soft px-2.5 py-1.5 text-xs leading-relaxed text-warn"
      data-testid="batch-paused"
    >
      {{ pausedReasonText(s.paused_reason, s.state === 'undo_paused') }}
    </p>

    <div class="mt-1.5 flex flex-wrap items-center gap-1.5">
      <button
        v-if="s.state === 'running' || s.state === 'undoing'"
        type="button"
        class="tool"
        :disabled="!!props.batch.acting.value"
        data-testid="batch-pause"
        @click="run(props.batch.pause)"
      >
        <LoaderCircleIcon v-if="props.batch.acting.value === 'pause'" class="size-3 animate-spin" /><PauseIcon v-else class="size-3" />暂停
      </button>
      <button
        v-if="s.state === 'paused'"
        type="button"
        class="tool"
        :disabled="!!props.batch.acting.value"
        data-testid="batch-resume"
        @click="run(props.batch.resume)"
      >
        <LoaderCircleIcon v-if="props.batch.acting.value === 'resume'" class="size-3 animate-spin" /><PlayIcon v-else class="size-3" />继续
      </button>
      <button
        v-if="s.state === 'undo_paused' || (s.state === 'undone' && (c?.undo_failed ?? 0) > 0)"
        type="button"
        class="tool"
        :disabled="!!props.batch.acting.value"
        data-testid="batch-resume-undo"
        @click="run(props.batch.undo)"
      >
        <LoaderCircleIcon v-if="props.batch.acting.value === 'undo'" class="size-3 animate-spin" /><PlayIcon v-else class="size-3" />{{ s.state === 'undone' ? '再撤销一次失败的' : '继续撤销' }}
      </button>
      <button
        v-if="(s.state === 'paused' || s.state === 'finished') && (c?.failed ?? 0) > 0"
        type="button"
        class="tool"
        :disabled="!!props.batch.acting.value"
        data-testid="batch-retry"
        @click="run(props.batch.retryFailed)"
      >
        <LoaderCircleIcon v-if="props.batch.acting.value === 'retry'" class="size-3 animate-spin" /><RotateCcwIcon v-else class="size-3" />重试失败的
      </button>
      <span class="flex-1" />
      <button
        v-if="canUndo && s.state !== 'undo_paused'"
        type="button"
        class="tool"
        :disabled="!!props.batch.acting.value"
        data-testid="batch-undo"
        @click="askUndo = true"
      >
        <Undo2Icon class="size-3" />撤销这次批量
      </button>
    </div>

    <div v-if="!undoPhase && skipped.length" class="mt-2" data-testid="batch-skipped">
      <p class="hint font-medium text-foreground">跳过的 {{ skipped.length }} 页</p>
      <ul class="max-h-36 overflow-y-auto text-xs">
        <li v-for="x in skipped" :key="x.page.file_id" class="flex gap-2 py-0.5" data-testid="batch-item" :data-file-id="x.page.file_id">
          <span class="min-w-0 flex-1 truncate" :title="props.nameOf(x.page.file_id, x.i)">{{ props.nameOf(x.page.file_id, x.i) }}</span>
          <span class="shrink-0 text-muted-foreground">{{ skipReasonText(x.page.reason) }}</span>
        </li>
      </ul>
    </div>
    <div v-if="!undoPhase && failed.length" class="mt-2" data-testid="batch-failed">
      <p class="hint font-medium text-destructive">失败的 {{ failed.length }} 页</p>
      <ul class="max-h-36 overflow-y-auto text-xs">
        <li v-for="x in failed" :key="x.page.file_id" class="py-0.5" data-testid="batch-item" :data-file-id="x.page.file_id">
          <div class="truncate" :title="props.nameOf(x.page.file_id, x.i)">{{ props.nameOf(x.page.file_id, x.i) }}</div>
          <div class="truncate text-destructive" :title="x.page.error?.message">{{ x.page.error?.message ?? '失败' }}</div>
        </li>
      </ul>
    </div>
    <div v-if="undoPhase && undoSkipped.length" class="mt-2" data-testid="batch-undo-skipped">
      <p class="hint font-medium text-foreground">没撤销的 {{ undoSkipped.length }} 页：批量之后又被改过（或已删除），没动</p>
      <ul class="max-h-36 overflow-y-auto text-xs">
        <li v-for="x in undoSkipped" :key="x.page.file_id" class="truncate py-0.5" data-testid="batch-item" :data-file-id="x.page.file_id">
          {{ props.nameOf(x.page.file_id, x.i) }}
        </li>
      </ul>
    </div>
    <div v-if="undoPhase && undoFailed.length" class="mt-2" data-testid="batch-undo-failed">
      <p class="hint font-medium text-destructive">撤销失败的 {{ undoFailed.length }} 页</p>
      <ul class="max-h-36 overflow-y-auto text-xs">
        <li v-for="x in undoFailed" :key="x.page.file_id" class="py-0.5" data-testid="batch-item" :data-file-id="x.page.file_id">
          <div class="truncate">{{ props.nameOf(x.page.file_id, x.i) }}</div>
          <div class="truncate text-destructive">{{ x.page.error?.message ?? '失败' }}</div>
        </li>
      </ul>
    </div>
    <p v-if="s.state === 'finished' || s.state === 'paused'" class="hint mt-2 leading-relaxed">
      撤销 = 每页恢复到批量之前的版本；之后又被人改过的页不动，并列出来。批次记录在这台电脑上，只能在这里撤销。
    </p>

    <ConfirmDialog v-model:open="askUndo" title="撤销这次批量？" :description="undoText" confirm-text="撤销这次批量" destructive @confirm="doUndo" />
  </div>
</template>
