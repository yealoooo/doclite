// 说明气泡（OpsBubble）什么时候弹出：鼠标停在按钮上约 0.3 秒弹出，已经弹着时换一个立刻换；移出去稍等一下再收（从一个按钮移到
// 旁边的按钮时不闪）；键盘聚焦时立刻弹。T 是指着的东西（按钮、流程、滑杆），气泡写什么由调用方按它算。

import { onScopeDispose, ref, shallowRef } from 'vue'

const SHOW_DELAY = 300
const HIDE_DELAY = 80

export function useHoverBubble<T>() {
  /** 指着的东西和它的元素（还在等弹出时也有）。 */
  const hover = shallowRef<{ target: T; el: HTMLElement } | null>(null)
  /** 气泡弹出来了。 */
  const shown = ref(false)
  let showTimer: ReturnType<typeof setTimeout> | undefined
  let hideTimer: ReturnType<typeof setTimeout> | undefined

  /** 鼠标进来：等一会儿弹出；已经弹着时立刻换成这一个。focus：键盘聚焦，立刻弹。 */
  function enter(target: T, e: Event, focus = false) {
    clearTimeout(showTimer)
    clearTimeout(hideTimer)
    hover.value = { target, el: e.currentTarget as HTMLElement }
    if (shown.value || focus) shown.value = true
    else showTimer = setTimeout(() => (shown.value = true), SHOW_DELAY)
  }

  /** 鼠标出去：稍等一下再收。 */
  function leave() {
    clearTimeout(showTimer)
    clearTimeout(hideTimer)
    hideTimer = setTimeout(hide, HIDE_DELAY)
  }

  function hide() {
    clearTimeout(showTimer)
    shown.value = false
    hover.value = null
  }

  onScopeDispose(() => {
    clearTimeout(showTimer)
    clearTimeout(hideTimer)
  })

  return { hover, shown, enter, leave, hide }
}
