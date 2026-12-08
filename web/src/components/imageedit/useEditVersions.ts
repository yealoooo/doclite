// 操作栏里这一页的版本（从 OpsPanel 抽出来的，组件只接线；requirements 5.12"编辑器"）：项目里的页才有（本机图片没有）。
// - 进来、换页、重新读了这张图（保存、恢复、批量处理完）时取 snapshots 和归类信息（"件上会标…"用，取不到就不说）；
// - 历史版本（pane 'versions'）：每版的几步（imageops_history）；点一版在中间看它（imageedit_preview），再点、点当前版回到
//   当前；指着一步在图上亮出位置（imageops_compare(上一版, 这一版) 的 right marks，按版本记住），点一下放大过去；
// - "恢复为当前"调 restore 接口（先确认），"对比"交给 onCompare（它和它的上一版）；
// - 有没保存的操作时进历史版本先确认放弃。
// confirm 是操作栏的确认框（标题、说明、按钮、确认后做的）。

import { computed, ref, shallowRef, watch } from 'vue'
import { toast } from 'vue-sonner'

import { getFileCatalog } from '@/api/catalog'
import { getFileSnapshots, restoreFile } from '@/api/files'
import { errorMessage, HANDLE_ALL, handledGlobally, isApiError } from '@/api/http'
import type { CatalogPlacement, EditResponse, SnapshotItem } from '@/api/types'
import { type CompareVersion, markShape, shapesBounds, type VersionSteps } from '@/lib/compare'
import { fetchCompare, fetchHistory } from '@/lib/compare-bridge'
import { EDIT_NOTE } from '@/lib/edit-note'
import { editShellErrorText, type EditTarget } from '@/lib/image-edit'
import { previewSnapshot } from '@/lib/image-edit-bridge'
import { latestOnly } from '@/lib/latest-only'
import { useImageInfoStore } from '@/stores/image-info'

import { lastRejecter, previousOf, restoreNote, saveAfterText } from './ops-panel-rules'
import type { OpsEditor } from './useOpsEditor'

export function useEditVersions(o: {
  ed: OpsEditor
  file: () => EditTarget | null | undefined
  confirm: (title: string, description: string, confirmText: string, action: () => void | Promise<void>) => void
  onRestored: (e: { fileId: string; result: EditResponse }) => void
  onCompare: (left: SnapshotItem, right: SnapshotItem, snapshots: SnapshotItem[]) => void
}) {
  const { ed } = o
  const images = useImageInfoStore()
  const fileId = () => o.file()?.file_id

  const snapshots = ref<SnapshotItem[] | null>(null)
  const placement = ref<CatalogPlacement | null>(null)
  const fileReq = latestOnly()

  async function loadFile() {
    const isLatest = fileReq.next()
    const fid = fileId()
    if (!fid) {
      snapshots.value = null
      placement.value = null
      return
    }
    try {
      const [snaps, cat] = await Promise.all([
        getFileSnapshots(fid, HANDLE_ALL),
        // 只用来说"件上会标…"，取不到就不说。
        getFileCatalog(fid, HANDLE_ALL).then(
          (r) => r.placement,
          () => null,
        ),
      ])
      if (!isLatest()) return
      snapshots.value = snaps.snapshots
      placement.value = cat
      if (pane.value === 'versions') void loadHistory()
    } catch {
      if (isLatest()) snapshots.value = null
    }
  }

  const history = shallowRef<Map<string, VersionSteps> | null>(null)
  /** 每一版的位置（它和它的上一版比；按 snapshot_id 记住）。 */
  const marksCache = new Map<string, Promise<CompareVersion | null>>()

  const pane = ref<'ops' | 'versions'>('ops')
  const viewing = ref<string | null>(null)

  watch(
    () => fileId() ?? null,
    () => {
      snapshots.value = null
      placement.value = null
      pane.value = 'ops'
      viewing.value = null
      history.value = null
      marksCache.clear()
      void loadFile()
    },
    { immediate: true },
  )
  // 重新读了这张图（保存、恢复、批量处理完）：版本也重取。
  watch(
    () => ed.original.value,
    (orig) => {
      if (orig && snapshots.value && o.file()) void loadFile()
    },
  )

  // 编辑器不再显示历史版本了（重新读了这张图、换了页、加了操作……）：列表里也不再标"正在看"。
  watch(
    () => ed.versionView.value,
    (v, old) => {
      if (!v && old) viewing.value = null
    },
  )

  const current = computed(() => snapshots.value?.[snapshots.value.length - 1] ?? null)

  /** 保存会改变什么（状态，不是操作说明）。 */
  const afterText = computed(() => saveAfterText(o.file(), lastRejecter(snapshots.value), placement.value))

  // ---------- 历史版本 ----------

  function openVersions() {
    const go = () => {
      ed.clearOps()
      void ed.reload()
      pane.value = 'versions'
      void loadHistory()
    }
    if (ed.dirty.value) o.confirm('放弃没保存的操作？', '', '放弃', go)
    else {
      pane.value = 'versions'
      void loadHistory()
    }
  }

  function closeVersions() {
    pane.value = 'ops'
    viewing.value = null
    ed.viewVersion(null)
    hoverStep.value = null
    pickedStep.value = null
  }

  // ---------- 历史版本的几步、位置 ----------

  /** 亮着的那一步（中间正在看的那一版的第几步）：指着的，或者点过的。 */
  const hoverStep = ref<number | null>(null)
  const pickedStep = ref<number | null>(null)
  const activeStep = computed(() => hoverStep.value ?? pickedStep.value)
  const historyReq = latestOnly()

  async function loadHistory() {
    const fid = fileId()
    if (!fid) return
    const isLatest = historyReq.next()
    try {
      const h = await fetchHistory(fid)
      if (isLatest() && fileId() === fid) history.value = new Map(h.versions.map((v) => [v.snapshot_id, v]))
    } catch {
      // 取不到就不写几步（历史版本照常）。
      if (isLatest()) history.value = null
    }
  }

  /** 中间正在显示的那一版（点了一版看的是它，否则是当前版本）。 */
  const expanded = computed(() => viewing.value ?? current.value?.snapshot_id ?? null)

  function marksOf(s: SnapshotItem): Promise<CompareVersion | null> {
    const fid = fileId()
    const prev = previousOf(snapshots.value ?? [], s.snapshot_id)
    if (!fid || !prev) return Promise.resolve(null)
    let p = marksCache.get(s.snapshot_id)
    if (!p) {
      p = fetchCompare(fid, prev.snapshot_id, s.snapshot_id).then(
        (c) => c.versions.find((v) => v.snapshot_id === s.snapshot_id) ?? null,
        () => {
          marksCache.delete(s.snapshot_id)
          return null
        },
      )
      marksCache.set(s.snapshot_id, p)
    }
    return p
  }

  /** 把第 index 步的位置画上（没有位置的只亮列表里的那一行）；返回它的外框。 */
  async function showStep(s: SnapshotItem, index: number) {
    const v = await marksOf(s)
    if (activeStep.value !== index || expanded.value !== s.snapshot_id) return null
    const marks = v?.steps[index]?.marks.right ?? []
    ed.versionMarks.value = marks.length ? marks.map((m) => markShape(m, 'strong')) : null
    return shapesBounds(marks)
  }

  function onHoverStep(s: SnapshotItem, index: number | null) {
    if (s.snapshot_id !== expanded.value) return
    hoverStep.value = index
    const i = activeStep.value
    if (i === null) {
      ed.versionMarks.value = null
      return
    }
    void showStep(s, i)
  }

  async function onFocusStep(s: SnapshotItem, index: number) {
    if (s.snapshot_id !== expanded.value) return
    pickedStep.value = index
    const box = await showStep(s, index)
    if (box) ed.requestFocus(box)
  }

  // 中间换了一版：亮着的一步作废。
  watch(expanded, () => {
    hoverStep.value = null
    pickedStep.value = null
    ed.versionMarks.value = null
  })

  function compare(s: SnapshotItem) {
    const prev = previousOf(snapshots.value ?? [], s.snapshot_id)
    if (prev && snapshots.value) o.onCompare(prev, s, snapshots.value)
  }

  const viewReq = latestOnly()
  async function viewVersion(s: SnapshotItem) {
    const fid = fileId()
    if (!fid) return
    const isLatest = viewReq.next()
    if (viewing.value === s.snapshot_id || s.snapshot_id === current.value?.snapshot_id) {
      viewing.value = null
      ed.viewVersion(null)
      return
    }
    viewing.value = s.snapshot_id
    try {
      const p = await previewSnapshot(fid, s.snapshot_id)
      if (isLatest() && viewing.value === s.snapshot_id) ed.viewVersion(p)
    } catch (e) {
      if (!isLatest()) return
      viewing.value = null
      toast.error(editShellErrorText(e), EDIT_NOTE)
    }
  }

  const restoring = ref<string | null>(null)

  function askRestore(s: SnapshotItem) {
    const f = o.file()
    if (!f || restoring.value) return
    o.confirm(`把 v${s.version_no} 恢复为当前版本？`, restoreNote(f), '恢复', () => doRestore(s))
  }

  async function doRestore(s: SnapshotItem) {
    const fid = fileId()
    const cur = current.value
    if (!fid || !cur) return
    restoring.value = s.snapshot_id
    try {
      const res = await restoreFile(fid, { snapshot_id: s.snapshot_id, expected_version_no: cur.version_no }, HANDLE_ALL)
      images.invalidate([fid])
      toast.success(`已恢复，新版本 v${res.version_no}`, EDIT_NOTE)
      viewing.value = null
      o.onRestored({ fileId: fid, result: res })
      await ed.reload({ fresh: true })
    } catch (e) {
      if (isApiError(e, 'conflict')) toast.error(e.message || '这一页已经有新版本，请重新打开', EDIT_NOTE)
      else if (isApiError(e, 'invalid_state')) toast.info('这一版已经是当前版本了', EDIT_NOTE)
      else if (!handledGlobally(e)) toast.error(errorMessage(e), EDIT_NOTE)
      void loadFile()
      void ed.reload({ fresh: true })
    } finally {
      restoring.value = null
    }
  }

  return {
    snapshots,
    pane,
    viewing,
    history,
    restoring,
    expanded,
    activeStep,
    afterText,
    openVersions,
    closeVersions,
    viewVersion,
    askRestore,
    onHoverStep,
    onFocusStep,
    compare,
  }
}
