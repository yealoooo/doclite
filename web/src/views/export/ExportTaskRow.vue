<script setup lang="ts">
// 导出任务列表的一行（左边范围和一行灰字"格式 · 件数 · 页数 · 时间"，右边进度或"下载"）。
// 点一行看明细；"交付后有 n 件变更"是行里可点的字；明细、交付后变更、按原来的范围重新导出、取消在行尾的"…"菜单里
// （生成中、排队中的另有一个"取消"按钮）。发起人、"只导出审核通过的"、"按条目"在灰字的提示和"…"菜单的第一行。
//
// - 状态：排队中（失败过的显示"等待重试"和原因）；生成中（进度条，progress_done/progress_total 页，双层 PDF 还有页在识别时前面写"识别文字"）；完成（大小、保留到
//   哪天；过期后"已过期"，可以按原来的范围重新导出）；失败（error_message，可能有几十行，可以展开）；已取消（清理中
//   显示"正在清理"）。
// - 行进入可视区时告诉页面（`visible`）：done 的任务这时才取"交付后变更 n"，条目范围的任务这时才取第一件的档号。
// - 截图脚本用的属性：data-testid=export-task（data-task-id、data-status、data-progress-done、data-progress-total、
//   data-cleaning-up、data-expired、data-retrying、data-changes、data-changes-state、data-scope）；"…"菜单 task-more，
//   菜单项 task-files、task-changes-menu、task-reexport、task-cancel-menu（菜单打开后才在页面里）。
import { ChevronDownIcon, ChevronRightIcon, EllipsisIcon, LoaderCircleIcon } from '@lucide/vue'
import { useIntersectionObserver } from '@vueuse/core'
import { computed, onBeforeUnmount, ref, watch } from 'vue'

import { MAX_SCOPE_IDS } from '@/api/export'
import type { ExportTask } from '@/api/types'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { formatBytes } from '@/lib/files'
import { formatDateTime } from '@/lib/format'
import {
  formatLabel,
  isCancelable,
  isExpired,
  isWaitingRetry,
  progressPercent,
  progressText,
  scopeTitle,
  taskStatusOf,
} from '@/lib/export'

import type { ChangesEntry } from './useChangeCounts'

const props = defineProps<{
  task: ExportTask
  /** 现在的时间（毫秒，页面每 30 秒更新一次；判断过期用）。 */
  now: number
  /** 交付后变更的缓存（done 的任务）。 */
  changes: ChangesEntry | undefined
  /** 条目范围的第一件档号（取到了才有）。 */
  firstItem: string | null | undefined
  /** 补交的源任务的范围标题（列表里有它时）。 */
  resubmitSource: string | null
  downloading: boolean
  highlighted: boolean
}>()

const emit = defineEmits<{
  visible: [visible: boolean]
  download: []
  files: []
  changes: []
  cancel: []
  reexport: []
}>()

const el = ref<HTMLElement | null>(null)
const visible = ref(false)
const { stop } = useIntersectionObserver(el, ([entry]) => {
  visible.value = !!entry?.isIntersecting
})
watch(visible, (v) => emit('visible', v), { immediate: true })
onBeforeUnmount(() => {
  stop()
  if (visible.value) emit('visible', false)
})

const t = computed(() => props.task)
const status = computed(() => taskStatusOf(t.value.status))
const expired = computed(() => t.value.status === 'done' && isExpired(t.value, props.now))
const retrying = computed(() => isWaitingRetry(t.value))
const percent = computed(() => progressPercent(t.value))
const title = computed(() => scopeTitle(t.value, props.firstItem))

/** 错误信息的第一行（列表里只显示一行，可以展开看全部）。 */
const errorFirstLine = computed(() => (t.value.error_message ?? '').split('\n')[0] ?? '')
const errorMultiline = computed(() => (t.value.error_message ?? '').includes('\n') || (t.value.error_message ?? '').length > 80)
const errorOpen = ref(false)

const changedCount = computed(() => (props.changes?.data ? props.changes.data.changed_count : null))
/**
 * none：还没取；loading：取着（有旧值时照常显示旧值）；ready：最新；stale：项目里有了变化、可能已过时（列表行最多
 * 20 秒后重取）；error：最近一次取失败（有旧值时显示旧值并标出来）。
 */
const changesState = computed(() => {
  const c = props.changes
  if (!c) return 'none'
  if (c.state === 'loading') return 'loading'
  if (c.state === 'error') return 'error'
  return c.stale ? 'stale' : 'ready'
})

/** 可以按原来的范围重新导出：过期了的、失败的、取消的。 */
const canReexport = computed(() => expired.value || t.value.status === 'failed' || (t.value.status === 'canceled' && !t.value.cleaning_up))
/** 补交的条目超过手选范围的上限（5000 件）：不能按条目重新导出，要在原任务里重新补交。 */
const tooManyToReexport = computed(() => t.value.scope_ids.length > MAX_SCOPE_IDS)

const resubmitText = computed(() => `补交自${props.resubmitSource ? `「${props.resubmitSource}」` : '一个已完成的导出'}`)
/** 发起人和选项（灰字的提示、"…"菜单的第一行）。 */
const byLine = computed(() =>
  [
    t.value.created_by_name ?? '—',
    formatDateTime(t.value.created_at),
    t.value.scope_type === 'item' && !t.value.resubmit_of ? '按条目' : '',
    t.value.only_approved ? '只导出审核通过的' : '',
  ]
    .filter(Boolean)
    .join(' · '),
)
</script>

<template>
  <div
    ref="el"
    class="cursor-default border-b px-7 py-2.5 transition-colors"
    :class="props.highlighted ? 'bg-fill' : 'hover:bg-muted/60'"
    data-testid="export-task"
    :data-task-id="t.id"
    :data-status="t.status"
    :data-progress-done="t.progress_done"
    :data-progress-total="t.progress_total"
    :data-cleaning-up="t.cleaning_up ? 'true' : undefined"
    :data-expired="expired ? 'true' : undefined"
    :data-retrying="retrying ? 'true' : undefined"
    :data-changes="changedCount ?? undefined"
    :data-changes-state="t.status === 'done' ? changesState : undefined"
    :data-scope="title"
    :data-resubmit-of="t.resubmit_of ?? undefined"
    @click="emit('files')"
  >
    <div class="flex min-h-10 items-center gap-3">
      <!-- 范围，下面一行灰字 -->
      <div class="min-w-0 flex-1">
        <div class="truncate font-medium text-foreground" :title="title" data-testid="export-task-scope">{{ title }}</div>
        <div class="mt-0.5 truncate text-xs text-muted-foreground tabular-nums" :title="byLine">
          <span data-testid="export-task-format">{{ formatLabel(t.export_format) }}</span>
          <span data-testid="export-task-counts" :data-items="t.item_count" :data-pages="t.page_count">
            · {{ t.item_count.toLocaleString() }} 件 · {{ t.page_count.toLocaleString() }} 页
          </span>
          · {{ formatDateTime(t.created_at) }}
          <template v-if="t.status === 'done' && !expired">
            · {{ formatBytes(t.output_size) }} · 保留到 {{ formatDateTime(t.expires_at).slice(5) }}
          </template>
          <span v-if="t.skipped_item_count" class="text-warn" :title="`建任务时只导出了就绪的，跳过了 ${t.skipped_item_count} 件不就绪的`">
            · 跳过 {{ t.skipped_item_count }} 件
          </span>
          <span v-if="t.resubmit_of" :title="`${resubmitText}（任务 ${t.resubmit_of}）`">· {{ resubmitText }}</span>
        </div>
      </div>

      <!-- 状态：进度、交付后变更，或一个灰字 -->
      <div class="flex shrink-0 items-center gap-3 text-xs" data-testid="export-task-status">
        <template v-if="t.status === 'running'">
          <span class="text-muted-foreground tabular-nums" data-testid="export-task-progress" :data-stage="t.progress_stage ?? undefined">
            {{ progressText(t) }}<template v-if="t.attempts > 1"> · 第 {{ t.attempts }} 次执行</template>
          </span>
          <div class="ui-bar w-[110px]" role="progressbar" :aria-valuenow="percent" aria-valuemin="0" aria-valuemax="100">
            <i class="transition-[width] duration-500" :style="{ width: `${percent}%` }" />
          </div>
        </template>
        <span v-else-if="retrying" class="text-warn">等待重试 · 已执行 {{ t.attempts }} / {{ t.max_attempts }} 次</span>
        <span v-else-if="t.status === 'canceled' && t.cleaning_up" class="flex items-center gap-1.5 text-muted-foreground" data-testid="export-task-cleaning">
          <LoaderCircleIcon class="size-3 animate-spin" />已取消，正在清理
        </span>
        <span
          v-else-if="expired"
          class="text-muted-foreground"
          :title="`导出物已于 ${formatDateTime(t.expires_at)} 删除`"
          data-testid="export-task-expired"
        >已过期</span>
        <template v-else-if="t.status === 'done'">
          <button
            v-if="changedCount !== null"
            type="button"
            class="hover:underline"
            :class="[changedCount > 0 ? 'text-warn' : 'text-muted-foreground', changesState === 'stale' && 'opacity-60']"
            :title="changesState === 'stale' ? '项目里有了新的审核、扫描或归类变化，这个数字可能已过时，最迟约 20 秒后更新；点开看最新的' : undefined"
            data-testid="task-changes"
            :data-count="changedCount"
            @click.stop="emit('changes')"
          >{{ changedCount > 0 ? `交付后有 ${changedCount.toLocaleString()} 件变更` : '交付后没有变更' }}</button>
          <button
            v-if="changedCount !== null && changesState === 'error'"
            type="button"
            class="-ml-1.5 text-destructive hover:underline"
            :title="`最近一次取交付后变更失败：${props.changes?.error ?? ''}`"
            data-testid="task-changes-error"
            @click.stop="emit('changes')"
          >可能已过时，重试</button>
          <span v-else-if="changedCount !== null && changesState === 'stale'" class="sr-only" data-testid="task-changes-stale">可能已过时</span>
          <LoaderCircleIcon
            v-else-if="changesState === 'loading' || changesState === 'none'"
            class="size-3 animate-spin text-faint"
            data-testid="task-changes-loading"
          />
          <button
            v-else-if="changesState === 'error'"
            type="button"
            class="text-destructive hover:underline"
            :title="props.changes?.error"
            data-testid="task-changes-error"
            @click.stop="emit('changes')"
          >交付后变更取不到，重试</button>
        </template>
        <span v-else :class="t.status === 'failed' ? 'text-destructive' : 'text-muted-foreground'" :title="t.status === 'canceled' ? formatDateTime(t.finished_at) : undefined">
          {{ status.label }}
        </span>
      </div>

      <Button
        v-if="t.status === 'done' && !expired"
        variant="outline"
        size="sm"
        :disabled="props.downloading"
        data-testid="task-download"
        @click.stop="emit('download')"
      >
        <LoaderCircleIcon v-if="props.downloading" class="animate-spin" />下载
      </Button>
      <Button v-else-if="isCancelable(t)" variant="outline" size="sm" data-testid="task-cancel" @click.stop="emit('cancel')">取消</Button>

      <DropdownMenu>
        <DropdownMenuTrigger as-child>
          <Button variant="ghost" size="icon-sm" title="更多" aria-label="更多" data-testid="task-more" @click.stop><EllipsisIcon /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent class="max-w-80" @click.stop>
          <DropdownMenuLabel class="font-normal">{{ byLine }}</DropdownMenuLabel>
          <DropdownMenuSeparator />
          <DropdownMenuItem data-testid="task-files" @select="emit('files')">明细</DropdownMenuItem>
          <DropdownMenuItem v-if="t.status === 'done'" data-testid="task-changes-menu" @select="emit('changes')">交付后变更</DropdownMenuItem>
          <DropdownMenuItem
            v-if="canReexport"
            :disabled="tooManyToReexport"
            data-testid="task-reexport"
            :data-disabled="tooManyToReexport ? 'true' : undefined"
            @select="emit('reexport')"
          >{{ t.resubmit_of ? '按这次补交的条目重新导出' : '按原来的范围重新导出' }}</DropdownMenuItem>
          <div v-if="canReexport && tooManyToReexport" class="px-2.5 pb-1.5 text-xs text-muted-foreground">
            这次补交有 {{ t.scope_ids.length.toLocaleString() }} 件，超过手选范围的上限 {{ MAX_SCOPE_IDS.toLocaleString() }} 件；请在原任务的交付后变更里重新补交
          </div>
          <template v-if="isCancelable(t)">
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" data-testid="task-cancel-menu" @select="emit('cancel')">取消任务</DropdownMenuItem>
          </template>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>

    <!-- 失败、等待重试的原因（可能有几十行：问题页清单） -->
    <div
      v-if="(t.status === 'failed' || retrying) && t.error_message"
      class="mt-0.5 flex items-start gap-1 pb-1 text-xs"
      :class="t.status === 'failed' ? 'text-destructive' : 'text-warn'"
      data-testid="export-task-error"
      :data-open="errorOpen ? 'true' : undefined"
      @click.stop
    >
      <button
        v-if="errorMultiline"
        type="button"
        class="mt-px shrink-0 rounded hover:bg-fill"
        :aria-label="errorOpen ? '收起' : '展开全部'"
        data-testid="export-task-error-toggle"
        @click="errorOpen = !errorOpen"
      >
        <ChevronDownIcon v-if="errorOpen" class="size-3.5" /><ChevronRightIcon v-else class="size-3.5" />
      </button>
      <div
        v-if="errorOpen"
        class="max-h-64 min-w-0 flex-1 overflow-auto font-mono leading-5 whitespace-pre-wrap select-text"
        data-testid="export-task-error-full"
      >{{ t.error_message }}</div>
      <div v-else class="min-w-0 flex-1 truncate" :title="t.error_message">{{ errorFirstLine }}</div>
    </div>
  </div>
</template>
