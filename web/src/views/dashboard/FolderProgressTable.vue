<script setup lang="ts">
// 按文件夹的表（M3-7，用户决定 Q6"按文件夹逐层展开"；2026-10-19 简化，Mockup v2）：每行一个文件夹整棵子树——页数、
// 审核（细进度条 + x/y）、归档、锁定（M17-5：列表行 `.ui-row`，状态是灰字，修改中是橙色文字）。行由页面按 catalog-summary 的 children 拼好传进来；点箭头展开下一层
// （页面去取那个文件夹的 catalog-summary）。有子文件夹、又直接放了文件的文件夹，展开后多一行"直接放在这里的文件"，
// 各行加起来才等于上一层。
// - 已归档、已锁定：文件夹自己归档成了一件（children 的 archive）→ 档号（为空时"第 n 件"，修改中加标记）、"已锁定"或"—"；
//   有下级文件夹的（盒子等）→ 下面的合计"n 件 · m 页"、"a 件"；别的（没归档的文件夹、直接放的文件）有件时同盒子，没有时"—"。
// 截图脚本用的属性：data-testid=folder-progress（data-rows）；folder-row（data-folder-id、data-kind：folder / direct、
// data-depth、data-expanded、data-total、data-approved、data-items、data-cataloged、data-locked-items，自己归档了的另有
// data-archive-no（档号或"第 n 件"）、data-archive-locked、data-archive-modifying）；folder-toggle。
import { ChevronRightIcon, FileIcon, LoaderCircleIcon, LockIcon } from '@lucide/vue'
import FolderGlyph from '@/components/files/FolderGlyph.vue'

import type { CatalogCounts, FolderArchive } from '@/api/types'
import { placementNo } from '@/lib/catalog'

import { formatCount } from '@/lib/format'

import { barWidth } from './dashboard'

export interface ProgressRow {
  /** 行的唯一键：文件夹 id，或 `direct:<文件夹 id>`。 */
  key: string
  kind: 'folder' | 'direct'
  folderId: string
  name: string
  depth: number
  counts: CatalogCounts
  /** 文件夹自己的归档信息（没归档、直接放的文件为 null）。 */
  archive: FolderArchive | null
  /** 有下级文件夹（显示箭头，已归档、已锁定写合计）。 */
  hasChildren: boolean
  expanded: boolean
  /** 展开了、还在取下一层。 */
  loading: boolean
}

const props = defineProps<{ rows: ProgressRow[] }>()

const emit = defineEmits<{ toggle: [folderId: string] }>()

/** 已归档、已锁定两列写合计（"n 件 · m 页"、"a 件"）。 */
function showTotals(r: ProgressRow): boolean {
  return !r.archive && (r.hasChildren || r.counts.items.total > 0)
}

function archiveTitle(a: FolderArchive): string {
  const where = a.category_names.length ? `${a.category_names.join(' › ')}\n` : ''
  const mod = a.source_status === 'modifying' ? '\n修改中：解除了封存，改完要重新归档' : ''
  return `${where}${placementNo(a)} ${a.title}${mod}`
}

</script>

<template>
  <div class="min-w-0" data-testid="folder-progress" :data-rows="props.rows.length">
    <div class="ui-row head px-7">
      <span class="min-w-0 flex-1">文件夹</span>
      <span class="w-16 shrink-0 text-right">页数</span>
      <span class="w-48 shrink-0">审核</span>
      <span class="w-44 shrink-0">归档</span>
      <span class="w-20 shrink-0">锁定</span>
    </div>
    <div
      v-for="r in props.rows"
      :key="r.key"
      class="ui-row px-7 hover:bg-muted/60"
      data-testid="folder-row"
      :data-folder-id="r.folderId"
      :data-kind="r.kind"
      :data-depth="r.depth"
      :data-expanded="r.kind === 'folder' ? String(r.expanded) : undefined"
      :data-total="r.counts.total"
      :data-approved="r.counts.review.approved"
      :data-items="r.counts.items.total"
      :data-cataloged="r.counts.catalog.cataloged"
      :data-locked-items="r.counts.items.locked"
      :data-archive-no="r.archive ? placementNo(r.archive) : undefined"
      :data-archive-locked="r.archive ? String(r.archive.locked) : undefined"
      :data-archive-modifying="r.archive ? String(r.archive.source_status === 'modifying') : undefined"
    >
      <div class="flex min-w-0 flex-1 items-center gap-1.5" :style="{ paddingLeft: `${r.depth * 18}px` }">
        <template v-if="r.kind === 'folder'">
          <button
            v-if="r.hasChildren"
            type="button"
            class="-ml-5 flex size-5 shrink-0 items-center justify-center rounded text-faint hover:bg-fill hover:text-foreground"
            :aria-label="r.expanded ? '收起' : '展开'"
            :aria-expanded="r.expanded"
            data-testid="folder-toggle"
            @click="emit('toggle', r.folderId)"
          >
            <LoaderCircleIcon v-if="r.loading" class="size-3.5 animate-spin" />
            <ChevronRightIcon v-else class="size-3.5 transition-transform" :class="r.expanded ? 'rotate-90' : ''" />
          </button>
          <span v-else class="-ml-5 size-5 shrink-0" />
          <FolderGlyph :open="r.expanded" class="size-4" />
          <span class="min-w-0 truncate font-medium text-foreground" :title="r.name">{{ r.name }}</span>
        </template>
        <template v-else>
          <span class="-ml-5 size-5 shrink-0" />
          <FileIcon class="size-4 shrink-0 text-faint" :stroke-width="1.5" />
          <span class="min-w-0 truncate text-muted-foreground">直接放在这里的文件</span>
        </template>
      </div>
      <span class="w-16 shrink-0 text-right text-muted-foreground tabular-nums">{{ formatCount(r.counts.total) }}</span>
      <div class="flex w-48 shrink-0 items-center gap-2.5">
        <div class="ui-bar w-[110px] shrink-0"><i :style="{ width: barWidth(r.counts.review.approved, r.counts.total) }" /></div>
        <span class="truncate text-xs text-muted-foreground tabular-nums">{{ formatCount(r.counts.review.approved) }}/{{ formatCount(r.counts.total) }}</span>
      </div>
      <!-- 归档 -->
      <span v-if="r.archive" class="flex w-44 shrink-0 items-center gap-1.5 text-muted-foreground" :title="archiveTitle(r.archive)">
        <span class="truncate tabular-nums">{{ placementNo(r.archive) }}</span>
        <span v-if="r.archive.source_status === 'modifying'" class="shrink-0 text-xs text-warn" data-testid="archive-modifying">修改中</span>
      </span>
      <span v-else-if="showTotals(r)" class="w-44 shrink-0 truncate text-muted-foreground tabular-nums">
        {{ formatCount(r.counts.items.total) }} 件 · {{ formatCount(r.counts.catalog.cataloged) }} 页
      </span>
      <span v-else class="w-44 shrink-0 text-faint">—</span>
      <!-- 锁定 -->
      <span v-if="r.archive?.locked" class="flex w-20 shrink-0 items-center gap-1 text-muted-foreground">
        <LockIcon class="size-3.5" />已锁定
      </span>
      <span v-else-if="showTotals(r)" class="w-20 shrink-0 truncate text-muted-foreground tabular-nums">{{ formatCount(r.counts.items.locked) }} 件</span>
      <span v-else class="w-20 shrink-0 text-faint">—</span>
    </div>
    <div v-if="props.rows.length === 0" class="px-7 py-10 text-center text-muted-foreground">项目里还没有文件夹</div>
  </div>
</template>
