// 只看了封面时审之前先确认（ReviewView 用）：原图加载失败、只显示了封面（seen 为 cover-confirm）时，通过、驳回前弹确认框；
// 同一个文件的同一版确认过一次就不再问；确认框开着时换了文件或版本就关掉，确认也不算数。

import { reactive, watch } from 'vue'

import type { Seen } from './review-gate'

export type CoverAction = 'approve' | 'reject'

/** key：当前文件和版本（`<file_id>|<snapshot_id>`）。 */
export function useCoverConfirm(seen: () => Seen, key: () => string) {
  const dialog = reactive({ open: false, action: 'approve' as CoverAction, key: '' })
  let confirmedKey = ''

  /** 现在审之前要不要先确认。 */
  function needed(): boolean {
    return seen() === 'cover-confirm' && confirmedKey !== key()
  }

  /** 打开确认框。 */
  function ask(action: CoverAction) {
    Object.assign(dialog, { open: true, action, key: key() })
  }

  /** 点了确认：关掉，返回要做的事（期间换了文件或版本时 null，不做）。 */
  function confirm(): CoverAction | null {
    dialog.open = false
    if (dialog.key !== key()) return null
    confirmedKey = dialog.key
    return dialog.action
  }

  watch(key, () => {
    if (dialog.open) dialog.open = false
  })

  return { dialog, needed, ask, confirm }
}
