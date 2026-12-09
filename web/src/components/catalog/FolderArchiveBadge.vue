<script setup lang="ts">
// 文件夹的归档状态徽标（requirements 5.9"界面 /catalog"，Mockup v3.1 的 folderBadge）：/catalog 左栏和 /files 的
// 子文件夹都用它。
// - 已封存："🔒 办公室 0003"（浅紫；已锁定的是实心紫，见 ARCHIVE_STATE）；
// - 修改中："✎ 修改中 · 办公室 0003"（浅青）；
// - 不是任何条目的来源：什么都不显示。
// 件号补零的位数从档号末尾猜（/files 不取 catalog-settings）。
// 截图脚本用的属性：data-testid=folder-archive-badge（data-state：sealed、modifying；data-item-id）。
import { computed } from 'vue'

import type { FolderArchive } from '@/api/types'
import { StatusBadge } from '@/components/ui/status-badge'
import { folderArchiveState, folderArchiveTitle, itemNoWidthFrom, itemShortLabel } from '@/lib/catalog'

const props = defineProps<{
  archive: FolderArchive | null | undefined
}>()

const label = computed(() => {
  const a = props.archive
  if (!a) return ''
  return itemShortLabel(a, itemNoWidthFrom(a.archive_no, a.item_no))
})

const state = computed(() => folderArchiveState(props.archive))

const title = computed(() => (props.archive ? folderArchiveTitle(props.archive) : ''))
</script>

<template>
  <StatusBadge
    v-if="props.archive"
    :status="state"
    :title="title"
    data-testid="folder-archive-badge"
    :data-state="props.archive.source_status === 'modifying' ? 'modifying' : 'sealed'"
    :data-item-id="props.archive.item_id"
  >{{ props.archive.source_status === 'modifying' ? `修改中 · ${label}` : label }}</StatusBadge>
</template>
