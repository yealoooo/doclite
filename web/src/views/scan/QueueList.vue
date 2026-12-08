<script setup lang="ts">
// 文件列表（一行一个文件，不要表头和状态图标）：文件名、大小，右边是进度条（上传中）或状态文字
// （已入库灰字、失败红字和"重试"、等重试橙字）。
// - 低 DPI（server 的 warnings 里有 low_dpi）橙字；没带封面的标"无封面"（悬停看原因）；
// - 内容重复的写出已有文件的位置；server 自动改了名的写出入库后的名字；
// - 失败项可以单独重试（父组件调 `upload_retry_failed`）。
import { Button } from '@/components/ui/button'
import { formatBytes } from '@/lib/files'
import type { ProgressEvent, QueueItem } from '@/lib/scan-queue'

import {
  coverNote,
  duplicateOf,
  errorText,
  isLowDpi,
  isRetrying,
  localLabel,
  missingCover,
  progressPercent,
  statusText,
} from '@/views/scan/queue-text'

const props = defineProps<{
  rows: QueueItem[]
  progressOf: (id: number) => ProgressEvent | null
  now: number
  /** 正在重试的 id。 */
  retrying: Set<number>
}>()
const emit = defineEmits<{ retry: [item: QueueItem] }>()

function statusClass(item: QueueItem): string {
  switch (item.status) {
    case 'failed':
      return 'text-destructive'
    case 'queued':
      return isRetrying(item) ? 'text-warn' : 'text-muted-foreground'
    case 'waiting':
      return item.error_code === 'file_locked' ? 'text-warn' : 'text-muted-foreground'
    default:
      return 'text-muted-foreground'
  }
}
</script>

<template>
  <div data-testid="queue-list">
    <div
      v-for="item in props.rows"
      :key="item.id"
      class="ui-row px-5 py-1.5"
      data-testid="queue-row"
      :data-id="item.id"
      :data-status="item.status"
    >
      <!-- 文件 -->
      <div class="min-w-0 flex-1">
        <div class="flex min-w-0 items-center gap-1.5">
          <span v-if="localLabel(item).dir" class="max-w-[45%] shrink truncate text-muted-foreground" :title="item.rel_dir">
            {{ localLabel(item).dir }} /
          </span>
          <span class="truncate font-medium text-foreground" :title="item.local_path">{{ item.file_name }}</span>
          <span class="shrink-0 text-xs text-muted-foreground tabular-nums">{{ formatBytes(item.size) }}</span>
          <span
            v-if="isLowDpi(item)"
            class="shrink-0 text-xs text-warn"
            title="扫描分辨率低于 200 DPI，可能需要重扫"
            data-testid="badge-low-dpi"
          >DPI 低于 200</span>
          <span
            v-else-if="item.warnings.includes('dpi_unknown')"
            class="shrink-0 text-xs text-faint"
            title="文件里没有写分辨率"
          >DPI 未知</span>
          <span
            v-if="missingCover(item)"
            class="shrink-0 text-xs text-faint"
            :title="coverNote(item)"
            data-testid="badge-no-cover"
          >无封面</span>
          <span
            v-if="item.source === 'manual'"
            class="shrink-0 text-xs text-faint"
            title="从文件目录的上传按钮加入的"
          >上传按钮</span>
        </div>
        <div
          v-if="item.status === 'duplicate' && duplicateOf(item)"
          class="truncate text-xs text-muted-foreground"
          :title="duplicateOf(item)!"
          data-testid="duplicate-of"
        >
          与已有的 {{ duplicateOf(item) }} 内容相同
        </div>
        <div
          v-else-if="item.status === 'done' && item.server_file_name && item.server_file_name !== item.file_name"
          class="truncate text-xs text-muted-foreground"
        >
          同名文件已存在，入库为 {{ item.server_file_name }}
        </div>
        <div
          v-else-if="isRetrying(item) && item.error_message"
          class="truncate text-xs text-warn"
          :title="item.error_message"
        >
          {{ errorText(item) }}
        </div>
      </div>

      <!-- 进度（只有上传中的有进度条）和状态 -->
      <div v-if="item.status === 'uploading'" class="ui-bar w-40 shrink-0" :title="`${progressPercent(item, props.progressOf(item.id))}%`">
        <i
          class="transition-[width] duration-200"
          :class="props.progressOf(item.id) ? '' : 'w-1/4 animate-pulse'"
          :style="props.progressOf(item.id) ? { width: `${progressPercent(item, props.progressOf(item.id))}%` } : undefined"
          data-testid="queue-bar"
        />
      </div>
      <span
        class="max-w-[42%] min-w-0 shrink-0 text-right text-xs"
        :class="[statusClass(item), item.status === 'uploading' ? 'w-28' : '', item.status === 'failed' ? 'line-clamp-3 break-words' : 'truncate']"
        :title="item.status === 'failed' ? `${errorText(item)}${item.error_code ? `（${item.error_code}）` : ''}` : undefined"
        data-testid="queue-status"
      >{{ statusText(item, props.progressOf(item.id), props.now) }}</span>
      <Button
        v-if="item.status === 'failed'"
        variant="outline"
        size="xs"
        class="shrink-0"
        :disabled="props.retrying.has(item.id)"
        data-testid="queue-retry"
        @click="emit('retry', item)"
      >
        重试
      </Button>
    </div>
  </div>
</template>
