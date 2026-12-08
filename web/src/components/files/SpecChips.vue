<script setup lang="ts">
// 规格的一排小标签（M22-6，设计稿 doclite-compare-sidebar.html）：尺寸、dpi、色彩、格式 · 大小。dpi 低于 lowDpi 时那一个标橙色，
// 后面写"不足"，悬停提示"分辨率不足（低于 n dpi）"。审核台详情栏、文件目录 ⓘ 详情栏用。
// 截图脚本用的属性：data-testid=spec-chips；dpi 不足的那一个是 lowTestid（审核台 review-low-dpi）。
import { computed } from 'vue'

import type { SnapshotImageFields } from '@/api/types'
import { colorModeLabel, formatBytes } from '@/lib/files'

const props = defineProps<{
  spec: Pick<SnapshotImageFields, 'width_px' | 'height_px' | 'dpi' | 'color_mode' | 'mime_type' | 'file_size'>
  lowDpi: number
  /** dpi 不足那一个小标签的 data-testid。 */
  lowTestid?: string
}>()

const FORMAT: Record<string, string> = {
  'image/jpeg': 'JPEG',
  'image/png': 'PNG',
  'image/tiff': 'TIFF',
  'image/bmp': 'BMP',
  'image/gif': 'GIF',
  'image/webp': 'WebP',
}

const low = computed(() => props.spec.dpi != null && props.spec.dpi < props.lowDpi)
const format = computed(() => FORMAT[props.spec.mime_type] ?? (props.spec.mime_type || '—'))
</script>

<template>
  <div class="flex flex-wrap gap-1" data-testid="spec-chips">
    <span v-if="props.spec.width_px && props.spec.height_px" class="chip">{{ props.spec.width_px }} × {{ props.spec.height_px }}</span>
    <span
      v-if="low"
      class="chip warn"
      :title="`分辨率不足（低于 ${props.lowDpi} dpi）`"
      :data-testid="props.lowTestid"
    >{{ props.spec.dpi }} dpi · 不足（低于 {{ props.lowDpi }}）</span>
    <span v-else class="chip">{{ props.spec.dpi != null ? `${props.spec.dpi} dpi` : 'DPI 未知' }}</span>
    <span class="chip">{{ colorModeLabel(props.spec.color_mode) }}</span>
    <span class="chip">{{ format }} · {{ formatBytes(props.spec.file_size) }}</span>
  </div>
</template>

<style scoped>
.chip {
  border-radius: 5px;
  background: var(--fill);
  padding: 1px 7px;
  font-size: 12px;
  line-height: 18px;
  color: var(--foreground);
  white-space: nowrap;
}
.chip.warn {
  background: rgba(255, 149, 0, 0.13);
  color: #b25f00;
}
</style>
