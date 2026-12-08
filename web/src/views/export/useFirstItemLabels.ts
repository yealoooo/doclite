// 条目范围的导出任务的标题（useExportTasks 建，导出页的行用）：任务接口不带条目的档号，看得到的条目范围的任务取一次明细的
// 第一页（limit 1）拿第一件的档号；冻结的数据不会变，取到就一直用。同时最多取 2 个。

import { shallowRef } from 'vue'

import { listExportTaskFiles } from '@/api/export'
import { HANDLE_ALL } from '@/api/http'
import { itemName } from '@/lib/export'

export function useFirstItemLabels(projectId: () => string | null) {
  /** 任务 id → 第一件的称呼（档号，没有时"第 n 件"）；null 表示取过了但没有。 */
  const labels = shallowRef(new Map<string, string | null>())
  const queue = new Set<string>()
  let running = false
  /** 代次：clear 时加一，之前在途的结果不用。 */
  let gen = 0
  let alive = true

  function request(id: string) {
    if (labels.value.has(id) || queue.has(id)) return
    queue.add(id)
    void run()
  }

  async function run() {
    if (running || !alive) return
    running = true
    const my = gen
    try {
      while (queue.size && alive && my === gen) {
        const ids = [...queue].slice(0, 2)
        await Promise.all(
          ids.map(async (id) => {
            let label: string | null = null
            try {
              const res = await listExportTaskFiles(id, { limit: 1 }, HANDLE_ALL)
              const f = res.items[0]
              label = f ? itemName(f.archive_no, f.item_no) : null
            } catch {
              label = null
            }
            queue.delete(id)
            if (my !== gen || !projectId()) return
            const next = new Map(labels.value)
            next.set(id, label)
            labels.value = next
          }),
        )
      }
    } finally {
      running = false
    }
  }

  function clear() {
    gen++
    queue.clear()
    labels.value = new Map()
  }

  function dispose() {
    alive = false
    clear()
  }

  return { labels, request, clear, dispose }
}
