// 著录有未保存的修改时先确认（CatalogView 用：换件、换节点、离开页面、在切换器里换项目）。确认框关掉（或者又问了一次）
// 算不放弃。
//
//   const discard = useDiscardConfirm(() => detailRef.value?.isDirty() ?? false)
//   onBeforeRouteLeave(() => discard.confirm())
//   <ConfirmDialog v-model:open="discard.ask.open" @confirm="discard.resolve(true)" />

import { reactive, watch } from 'vue'

export function useDiscardConfirm(isDirty: () => boolean) {
  const ask = reactive({ open: false, resolve: null as ((ok: boolean) => void) | null })

  /** 没有未保存的修改时直接放行；有时打开确认框，等用户选。 */
  function confirm(): Promise<boolean> {
    if (!isDirty()) return Promise.resolve(true)
    return new Promise((resolve) => {
      ask.resolve?.(false)
      ask.resolve = resolve
      ask.open = true
    })
  }

  function resolve(ok: boolean) {
    const r = ask.resolve
    ask.resolve = null
    ask.open = false
    r?.(ok)
  }

  watch(
    () => ask.open,
    (v) => {
      if (!v) resolve(false)
    },
  )

  /** 卸载：在等的算不放弃。 */
  function dispose() {
    ask.resolve?.(false)
  }

  return { ask, confirm, resolve, dispose }
}
