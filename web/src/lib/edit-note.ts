// 编辑器（原地编辑器、/image）的提示出在哪：大图区域（EditCanvas）的底部中间，不挡顶上中间的撤销、重做，也不挡 /image 大图下面的缩略图。
// 全局只有 App.vue 一个 Toaster，不另放一个：vue-sonner 的每个 Toaster 都收下所有提示、只在画的时候按 toasterId 筛，
// 发给另一个的那些一直留在自己的列表里。别处的提示不用 bottom-left，编辑器的用它：EditCanvas 在的时候把大图区域的位置写进
// editNoteSpot，App.vue 的 Toaster 带上 --edit-note-left、--edit-note-bottom、--edit-note-width，style.css 里只有 bottom-left 那一列
// 按它们摆、定宽（区域比提示窄时收窄：窗口最窄 1024、两边面板都开着时大图区域只有 340 宽）。没有大图区域时按 style.css 的默认值，
// 在窗口底部中间。
import { ref } from 'vue'
import type { ExternalToast } from 'vue-sonner'

/** vue-sonner 的提示宽度（它的 TOAST_WIDTH）。 */
const TOAST_WIDTH = 356
/** 提示离大图区域底边多远：让开右下角的缩放条、左下角的预览出错。 */
const ABOVE_CANVAS = 48
/** 区域窄时提示两边各留这么多（左上角的 ✕ 伸出提示 6 像素）。 */
const SIDE = 12

/** 大图区域在窗口里的位置（像素；bottom 是它的底边到窗口底边的距离）。owner 是写它的那个 EditCanvas。 */
export interface EditNoteSpot {
  owner: symbol
  left: number
  width: number
  bottom: number
}

export const editNoteSpot = ref<EditNoteSpot | null>(null)

/** 编辑器的提示带上它。 */
export const EDIT_NOTE: ExternalToast = { position: 'bottom-left' }

/** App.vue 的 Toaster 带的 CSS 变量：bottom-left 的提示落在大图区域底部中间，区域窄时收窄。 */
export function editNoteVars(spot: EditNoteSpot | null): Record<string, string> {
  if (!spot) return {}
  const width = Math.round(Math.max(200, Math.min(TOAST_WIDTH, spot.width - 2 * SIDE)))
  return {
    '--edit-note-left': `${Math.round(spot.left + (spot.width - width) / 2)}px`,
    '--edit-note-bottom': `${Math.round(spot.bottom + ABOVE_CANVAS)}px`,
    '--edit-note-width': `${width}px`,
  }
}
