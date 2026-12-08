// 文件目录页的查看原图和原地修图（FilesView 用）：
// - 查看原图（OriginalViewerDialog）第一次打开之后才挂载，之后一直留着，关掉只是隐藏；可以打开时直接进版本对比
//   （详情栏的"版本历史 ›"是默认的两版，旧版本的"和当前对比"是那两版）。
// - 修图（requirements 5.12"入口"）：编辑器盖住这一页的内容区；只在能修图时进（否则提示）。从看原图进的，完成、取消后
//   回到看原图（只看原图，不再自动进对比），出了新版本时看原图跟着换到那一页。

import { ref } from 'vue'

export interface ViewerEditDeps {
  /** 能修图（客户端里、有能力 imageops）。 */
  editAvailable: () => boolean
  /** 不能修图时的提示。 */
  onEditUnavailable: () => void
  /** 编辑器出了新版本：刷新列表和详情。 */
  onEdited: () => void
}

/** 打开时直接进版本对比：'default' 是默认的两版，两个 snapshot_id 是这两版；null 是只看原图。 */
export type ComparePair = readonly [string, string] | 'default' | null

export function useViewerEdit(deps: ViewerEditDeps) {
  const viewerOpen = ref(false)
  /** 第一次打开之后才渲染对话框。 */
  const viewerMounted = ref(false)
  const viewerFileId = ref<string | null>(null)
  const viewerComparePair = ref<ComparePair>(null)

  function show(fileId: string, pair: ComparePair) {
    viewerFileId.value = fileId
    viewerComparePair.value = pair
    viewerMounted.value = true
    viewerOpen.value = true
  }

  /** 看原图。 */
  function viewOriginal(fileId: string) {
    show(fileId, null)
  }

  /** 在看原图里打开版本对比（pair 为 null 是默认的两版）。 */
  function viewCompare(fileId: string, pair: [string, string] | null) {
    show(fileId, pair ?? 'default')
  }

  /** 正在编辑器里修的页（null：没进编辑器）。 */
  const editFileId = ref<string | null>(null)
  /** 从看原图对话框进的。 */
  let fromViewer = false

  function openEdit(fileId: string | null | undefined) {
    if (!fileId) return
    if (!deps.editAvailable()) {
      deps.onEditUnavailable()
      return
    }
    fromViewer = viewerOpen.value
    viewerOpen.value = false
    viewerComparePair.value = null
    editFileId.value = fileId
  }

  function closeEdit() {
    editFileId.value = null
    if (fromViewer) viewerOpen.value = true
    fromViewer = false
  }

  /** 出了新版本（封面由编辑器让图片信息重取）。 */
  function edited(fileId: string) {
    if (fromViewer) viewerFileId.value = fileId
    deps.onEdited()
  }

  return { viewerOpen, viewerMounted, viewerFileId, viewerComparePair, viewOriginal, viewCompare, editFileId, openEdit, closeEdit, edited }
}
