<script setup lang="ts">
// 工作台的总数（2026-10-19 简化；M17-5 改版，requirements 5.13）：整个项目一行五个数，按流程从左到右——大数字、
// 下面一行灰字（名称和单位）、再一行更淡的小字；不带进度条。
// 审核按页（`total`、`review.*`）；归档、锁定、导出按件（`items.*`），页数做补充（已归档的页 `catalog.cataloged`）。
//   已上传 total 页 → 审核通过 review.approved / total 页 → 已归档 items.total 件 · catalog.cataloged 页 →
//   已锁定 items.locked / items.total 件 → 可导出 items.exportable 件 · items.exportable_pages 页。
// 截图脚本用的属性：data-testid=flow-step（data-kind：uploaded、approved、archived、locked、exportable；data-value 是大字
// 的主数字，另有 data-total、data-pages、data-unassigned、data-pending、data-rejected、data-modifying，见各步）。
import { computed } from 'vue'

import type { CatalogCounts } from '@/api/types'

import { formatCount } from '@/lib/format'

import { exportableText, percentText } from './dashboard'

const props = defineProps<{
  counts: CatalogCounts
  requireLocked: boolean
}>()

interface Step {
  kind: string
  label: string
  /** 大字是主数字；下面一行灰字是名称接单位。 */
  value: number
  unit: string
  /** 最下面一行小字（`warn` 的部分要人留意，橙色）。 */
  rest: { text: string; warn?: boolean }[]
  title?: string
  data: Record<string, number>
}

const steps = computed<Step[]>(() => {
  const c = props.counts
  const it = c.items
  const ex = exportableText(props.requireLocked)
  const list: Step[] = [
    {
      kind: 'uploaded',
      label: '已上传',
      value: c.total,
      unit: '（页）',
      rest: [],
      data: {},
    },
    {
      kind: 'approved',
      label: '审核通过',
      value: c.review.approved,
      unit: ` / ${formatCount(c.total)} 页 · ${percentText(c.review.approved, c.total)}`,
      rest: [
        { text: '待分配 ' },
        { text: formatCount(c.review.unassigned) },
        { text: ' · 待审 ' },
        { text: formatCount(c.review.pending) },
        { text: ' · 驳回 ' },
        { text: formatCount(c.review.rejected) },
      ],
      data: { total: c.total, unassigned: c.review.unassigned, pending: c.review.pending, rejected: c.review.rejected },
    },
    {
      kind: 'archived',
      label: '已归档',
      value: it.total,
      unit: `（件）· ${formatCount(c.catalog.cataloged)} 页`,
      rest: [
        { text: `${formatCount(c.catalog.cataloged)} / ${formatCount(c.total)} 页 · ${percentText(c.catalog.cataloged, c.total)}` },
        ...(it.modifying ? [{ text: ' · ' }, { text: `修改中 ${formatCount(it.modifying)} 件`, warn: true }] : []),
      ],
      data: { pages: c.catalog.cataloged, modifying: it.modifying },
    },
    {
      kind: 'locked',
      label: '已锁定',
      value: it.locked,
      unit: ` / ${formatCount(it.total)} 件`,
      rest: [{ text: '未锁定 ' }, { text: formatCount(it.total - it.locked) }, { text: ' 件' }],
      data: { total: it.total },
    },
    {
      kind: 'exportable',
      label: '可导出',
      value: it.exportable,
      unit: `（件）· ${formatCount(it.exportable_pages)} 页`,
      rest: [{ text: ex.short }],
      title: ex.long,
      data: { pages: it.exportable_pages },
    },
  ]
  return list
})
</script>

<template>
  <div class="flex px-7 pt-7 pb-6" data-testid="flow-steps">
    <div
      v-for="s in steps"
      :key="s.kind"
      class="min-w-0 flex-1 pr-4"
      :title="s.title"
      data-testid="flow-step"
      :data-kind="s.kind"
      :data-value="s.value"
      v-bind="Object.fromEntries(Object.entries(s.data).map(([k, v]) => [`data-${k}`, v]))"
    >
      <div class="text-[30px] leading-tight font-semibold tracking-[-0.6px] text-foreground tabular-nums" data-testid="flow-value">
        {{ formatCount(s.value) }}
      </div>
      <div class="truncate text-muted-foreground tabular-nums">{{ s.label }}{{ s.unit }}</div>
      <div v-if="s.rest.length" class="mt-0.5 truncate text-xs text-faint tabular-nums">
        <template v-for="(r, j) in s.rest" :key="j"><span v-if="r.warn" class="text-warn">{{ r.text }}</span><template v-else>{{ r.text }}</template></template>
      </div>
    </div>
  </div>
</template>
