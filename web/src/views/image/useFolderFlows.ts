// /image 的文件夹自动处理（requirements 5.14"文件夹自动处理"）：项目里各文件夹的设置（树上的"自动"、右键菜单）和
// 当前文件夹的结果（左下角、缩略图上的点）。
// - 设置：GET projects/{pid}/folder-image-flows 只给有行的文件夹；没有行 = 跟上级，根文件夹没有行 = 不自动处理。生效的 = 自己或
//   最近的有行的上级（沿着树上的父文件夹找：树上看得到的文件夹，它的上级都加载过）。
// - 结果：GET folders/{id}/image-flow-runs（这个文件夹直接放着的页）；换文件夹、改了设置、这个文件夹的页有变化（files.changed，由
//   页面合批后调 refreshRuns）时重取。旧服务器（没有这些接口）时什么都不显示。
// - 标点的页（marked）：记录说的还是现在的版本（current；旧服务器没有这一项，当作是），并且有没做的步骤或失败了；跳过的只算数、
//   不标点。

import { computed, ref, shallowRef } from 'vue'

import { HANDLE_ALL } from '@/api/http'
import { type FolderFlowMode, type FolderFlowRuns, type FolderImageFlow, getFolderFlowRuns, listFolderImageFlows, setFolderImageFlow } from '@/api/image-flows'
import type { FolderTreeState } from '@/composables/useFolderTree'
import { latestOnly } from '@/lib/latest-only'

/** 一个文件夹生效的自动处理：own 是自己设的（不是跟上级）。 */
export interface EffectiveFlow {
  flow_id: string
  flow_name: string
  own: boolean
}

export function useFolderFlows(tree: Pick<FolderTreeState, 'parentIdOf' | 'rootId'>) {
  /** 有设置行的文件夹（flow_id 为 null = 明确不自动处理）。 */
  const rows = shallowRef<ReadonlyMap<string, FolderImageFlow>>(new Map())
  const rowsReq = latestOnly()

  async function loadRows(projectId: string | null) {
    const isLatest = rowsReq.next()
    if (!projectId) {
      rows.value = new Map()
      return
    }
    try {
      const r = await listFolderImageFlows(projectId, HANDLE_ALL)
      if (isLatest()) rows.value = new Map(r.items.map((x) => [x.folder_id, x]))
    } catch {
      if (isLatest()) rows.value = new Map()
    }
  }

  /** 生效的流程：自己或最近的有行的上级；都没有行、有行但不自动处理时为 null。 */
  function effective(folderId: string): EffectiveFlow | null {
    let cur: string | undefined = folderId
    while (cur) {
      const r = rows.value.get(cur)
      if (r) return r.flow_id && r.flow_name !== null ? { flow_id: r.flow_id, flow_name: r.flow_name, own: cur === folderId } : null
      cur = tree.parentIdOf(cur)
    }
    return null
  }

  /** 自己的设置：flow（带流程）、none（明确不自动处理；根文件夹没有行也是）、inherit（跟上级）。 */
  function modeOf(folderId: string): { mode: FolderFlowMode; flow_id: string | null } {
    const r = rows.value.get(folderId)
    if (r) return r.flow_id ? { mode: 'flow', flow_id: r.flow_id } : { mode: 'none', flow_id: null }
    return { mode: folderId === tree.rootId.value ? 'none' : 'inherit', flow_id: null }
  }

  /** 改设置（错误抛给调用方）；改好后更新这一行。 */
  async function set(folderId: string, mode: FolderFlowMode, flowId?: string) {
    const r = await setFolderImageFlow(folderId, mode === 'flow' ? { mode, flow_id: flowId } : { mode }, HANDLE_ALL)
    rowsReq.cancel() // 正在取的列表作废（可能是改之前的）
    const next = new Map(rows.value)
    if (r.mode === 'inherit') next.delete(folderId)
    else next.set(folderId, { folder_id: folderId, flow_id: r.flow_id, flow_name: r.flow_name })
    rows.value = next
  }

  // ---------- 当前文件夹的结果 ----------

  const runs = shallowRef<FolderFlowRuns | null>(null)
  const runsFolder = ref<string | null>(null)
  const runsReq = latestOnly()

  async function loadRuns(folderId: string | null) {
    const isLatest = runsReq.next()
    if (folderId !== runsFolder.value) runs.value = null
    runsFolder.value = folderId
    if (!folderId) return
    try {
      const r = await getFolderFlowRuns(folderId, HANDLE_ALL)
      if (isLatest()) runs.value = r
    } catch {
      if (isLatest()) runs.value = null
    }
  }

  function refreshRuns() {
    if (runsFolder.value) void loadRuns(runsFolder.value)
  }

  /** 左下角要不要显示：生效的流程不为空，或者有处理记录。 */
  const showRuns = computed(() => {
    const r = runs.value
    if (!r) return false
    const c = r.counts
    return !!r.flow || c.queued + c.done + c.unchanged + c.skipped + c.failed > 0
  })

  /** 要标点的页（还是现在的版本，有没做的步骤或失败了）：file_id → 那一条。 */
  const marked = computed(
    () => new Map((runs.value?.items ?? []).filter((it) => it.current !== false && (it.missing.length > 0 || it.status === 'failed')).map((it) => [it.file_id, it])),
  )

  return { loadRows, effective, modeOf, set, runs, runsFolder, loadRuns, refreshRuns, showRuns, marked }
}
