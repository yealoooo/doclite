// 文件目录页的文件名搜索（FilesView 用）：搜索框的字去抖 300 ms 后成为关键字（清空时马上回到列表）；点了一个结果跳到
// 它的文件夹，列表出来后选中、滚到这个文件（结果列表是 FileSearchResults）。

import { watchDebounced } from '@vueuse/core'
import { computed, ref, watch } from 'vue'

import type { FolderSearchHit } from '@/api/types'
import { fileKey } from '@/components/files/entries'

import { searchQueryOf } from './files-view-rules'

export interface FileSearchDeps {
  /** 打开着的文件夹（null：还没打开）。 */
  folderId: () => string | null
  /** 当前文件夹列表里的条目（按 key）；列表还没出来时 null。变了就看要不要选中点过的结果。 */
  entries: () => ReadonlyMap<string, unknown> | null
  /** 进入一个文件夹。 */
  navigate: (folderId: string) => void
  /** 选中并滚到这个条目。 */
  focus: (key: string) => void
}

export function useFileSearch(deps: FileSearchDeps) {
  /** 搜索框里的字。 */
  const input = ref('')
  /** 搜的关键字（去抖后的）。 */
  const query = ref('')
  watchDebounced(input, (v) => (query.value = searchQueryOf(v)), { debounce: 300 })
  watch(input, (v) => {
    if (!v.trim()) query.value = ''
  })
  /** 正在显示搜索结果（替换文件列表）。 */
  const searching = computed(() => !!query.value && !!deps.folderId())

  function clear() {
    input.value = ''
    query.value = ''
  }

  /** 点过的结果，等它的文件夹列表出来再选中。 */
  let pending: { folderId: string; key: string } | null = null

  function pick(hit: FolderSearchHit) {
    clear()
    pending = { folderId: hit.folder_id, key: fileKey(hit.file_id) }
    if (deps.folderId() === hit.folder_id) applyPending()
    else deps.navigate(hit.folder_id)
  }

  function applyPending() {
    const p = pending
    const list = deps.entries()
    if (!p || deps.folderId() !== p.folderId || !list) return
    pending = null
    if (list.has(p.key)) deps.focus(p.key)
  }
  watch(deps.entries, applyPending)

  return { input, query, searching, clear, pick }
}
