// 说明气泡（OpsBubble）什么时候弹出：鼠标停在按钮上约 0.3 秒弹出，已经弹着时换一个立刻换；移出去稍等一下再收（从一个按钮移到
// 旁边的按钮时不闪）；键盘聚焦时立刻弹。T 是指着的东西，气泡写什么由调用方按它算。
// 操作栏（OpsPanel）把 enter、leave 提供给里面的组件（清单的行、工具板、流程按钮）：useBubbleHint 给一个元素绑上鼠标、聚焦的
// 事件，指着它时气泡写 get() 的。

import { inject, type InjectionKey, onScopeDispose, ref, shallowRef } from 'vue'

import type { Bubble } from './ops-panel-rules'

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

/** 操作栏提供的气泡：指着的东西是"算气泡内容的函数"。 */
export interface BubbleHost {
  enter: (get: () => Bubble, e: Event, focus?: boolean) => void
  leave: () => void
}

export const BUBBLE_HOST: InjectionKey<BubbleHost> = Symbol('ops-bubble')

/** 给元素绑气泡的事件：v-bind="hint(() => 气泡)"。host 为 null 时什么都不绑。 */
export function bubbleHint(host: BubbleHost | null) {
  return (get: () => Bubble) =>
    host
      ? {
          onPointerenter: (e: PointerEvent) => host.enter(get, e),
          onPointerleave: () => host.leave(),
          onFocusin: (e: FocusEvent) => host.enter(get, e, true),
          onFocusout: () => host.leave(),
        }
      : {}
}

/** 操作栏里面的组件用：绑到操作栏提供的气泡上（没有操作栏时什么都不绑）。 */
export function useBubbleHint() {
  return bubbleHint(inject(BUBBLE_HOST, null))
}
