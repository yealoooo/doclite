<script setup lang="ts">
// 一个文件"归到了哪件档案"（只读，用户决定 Q10）：`GET /api/files/{fid}/catalog`（能进项目即可）。
// 只显示档号（为空时"第 n 件"）、题名、第几页；没归档时显示"未归档"。/review 右栏、/files 详情面板用。
// - 换文件后去抖 150 ms 再取（方向键、快速翻页时不连发）；`refreshToken` 变了重新取（SSE：这个文件的
//   `files.changed`，或任何 `catalog.changed`——档号、题名、页序变了），刷新期间先保留旧内容；换文件时马上清空，
//   在途的请求作废。
// - 文件已删除（404）时显示"文件已不存在"，不弹提示。
// 截图脚本用的属性：data-testid=catalog-info（data-state：loading、ready、error；data-placed：true / false；
// data-archive-no、data-page-no、data-item-id）。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed } from 'vue'

import { getFileCatalog } from '@/api/catalog'
import { errorMessage, HANDLE_ALL, isApiError } from '@/api/http'
import type { CatalogPlacement } from '@/api/types'
import { useFileLoad } from '@/composables/useFileLoad'
import { placementNo } from '@/lib/catalog'

const props = withDefaults(
  defineProps<{
    fileId: string | null
    /** 变了就重新取。 */
    refreshToken?: number
  }>(),
  { refreshToken: 0 },
)

const {
  data: placement,
  loadedFor,
  loading,
  error: loadError,
} = useFileLoad<CatalogPlacement | null>({
  fileId: () => props.fileId,
  refresh: () => props.refreshToken,
  fetch: async (fileId) => (await getFileCatalog(fileId, HANDLE_ALL)).placement,
  errorText: (e) => (isApiError(e, 'not_found') ? '文件已不存在' : errorMessage(e)),
  clearErrorOnStart: false,
})

const ready = computed(() => loadedFor.value !== null && loadedFor.value === props.fileId)
const state = computed(() => (loadError.value ? 'error' : ready.value ? 'ready' : 'loading'))
</script>

<template>
  <section
    class="rounded-lg bg-sealed-soft/50 px-3 py-2 text-xs leading-5 text-foreground ring-1 ring-sealed/15"
    data-testid="catalog-info"
    :data-state="state"
    :data-placed="ready ? String(!!placement) : undefined"
    :data-archive-no="ready && placement ? placementNo(placement) : undefined"
    :data-page-no="ready && placement ? placement.page_no : undefined"
    :data-item-id="ready && placement ? placement.item_id : undefined"
  >
    <div class="flex items-center gap-1.5 text-2xs text-sealed">
      <span>归类信息（只读）</span>
      <LoaderCircleIcon v-if="loading" class="ml-auto size-3 animate-spin" />
    </div>
    <p v-if="loadError" class="text-destructive">{{ loadError }}</p>
    <template v-else-if="ready">
      <template v-if="placement">
        <div class="flex flex-wrap items-baseline gap-x-2" :title="`已归档：${placementNo(placement)} 第 ${placement.page_no} 页`">
          <b
            class="min-w-0 font-medium [overflow-wrap:anywhere] text-foreground"
            :class="placement.archive_no ? 'font-mono text-xs leading-5' : ''"
            data-testid="catalog-info-no"
          >
            {{ placementNo(placement) }}
          </b>
          <span class="shrink-0 whitespace-nowrap text-foreground" data-testid="catalog-info-page">第 {{ placement.page_no }} 页</span>
        </div>
        <div class="[overflow-wrap:anywhere] text-foreground" data-testid="catalog-info-title">
          {{ placement.title || '（还没填题名）' }}
        </div>
      </template>
      <div v-else class="text-muted-foreground" data-testid="catalog-info-none">未归档</div>
    </template>
    <div v-else class="text-muted-foreground">正在取…</div>
  </section>
</template>
