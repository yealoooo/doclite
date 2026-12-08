// 归类页工具栏的"修改中 n 件"（CatalogView 用；`GET archive-items:modifying`，最多 500 件，按解除封存的时间倒序）：
// 进入页面、catalog.changed / folders.changed（去抖后）、自己解除封存、重新归档、撤销归档之后重取。取不到就保留上一次的。

import { ref } from 'vue'

import { listModifyingItems } from '@/api/catalog'
import { HANDLE_ALL } from '@/api/http'
import type { ModifyingItem } from '@/api/types'
import { latestOnly } from '@/lib/latest-only'

export function useModifying(projectId: () => string | null) {
  const modifyingItems = ref<ModifyingItem[]>([])
  /** 修改中的真实件数（清单最多 500 件）。 */
  const modifyingTotal = ref(0)
  const req = latestOnly()

  async function loadModifying() {
    const pid = projectId()
    if (!pid) return
    const isLatest = req.next()
    try {
      const list = await listModifyingItems(pid, HANDLE_ALL)
      if (isLatest() && projectId() === pid) {
        modifyingItems.value = list.items
        modifyingTotal.value = list.total
      }
    } catch {
      // 取不到就保留上一次的。
    }
  }

  /** 换项目：清空。 */
  function clear() {
    modifyingItems.value = []
    modifyingTotal.value = 0
  }

  return { modifyingItems, modifyingTotal, loadModifying, clear, cancel: () => req.cancel() }
}
