// 等用户回答的确认框：`confirm()` 打开 ConfirmDialog，返回的 Promise 在点确认时是 true；关掉对话框、又问了一次
// （前一次算 false）、`dispose()` 都是 false。`ask` 里除了 open 是这一次的显示内容（每次从 defaults 开始）。
//
//   const { ask, confirm, answer } = useConfirmDialog({ title: '', destructive: false })
//   if (await confirm({ title: '放弃这次的操作？', destructive: true })) …
//   <ConfirmDialog v-model:open="ask.open" :title="ask.title" :destructive="ask.destructive" @confirm="answer(true)" />

import { reactive, watch } from 'vue'

export function useConfirmDialog<T extends object>(defaults: T) {
  const ask = reactive({ ...defaults, open: false })
  let pending: ((ok: boolean) => void) | null = null

  function confirm(content: Partial<T> = {}): Promise<boolean> {
    pending?.(false)
    return new Promise((resolve) => {
      pending = resolve
      Object.assign(ask, defaults, content, { open: true })
    })
  }

  function answer(ok: boolean) {
    const r = pending
    pending = null
    ask.open = false
    r?.(ok)
  }

  watch(
    () => ask.open,
    (open) => {
      if (!open) answer(false)
    },
  )

  /** 卸载：在等的算 false。 */
  function dispose() {
    answer(false)
  }

  return { ask, confirm, answer, dispose }
}
