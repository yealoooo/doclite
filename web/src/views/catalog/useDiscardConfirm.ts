// 著录有未保存的修改时先确认（CatalogView 用：换件、换节点、离开页面、在切换器里换项目）。确认框关掉（或者又问了一次）
// 算不放弃。
//
//   const discard = useDiscardConfirm(() => detailRef.value?.isDirty() ?? false)
//   onBeforeRouteLeave(() => discard.confirm())
//   <ConfirmDialog v-model:open="discard.ask.open" @confirm="discard.resolve(true)" />

import { useConfirmDialog } from '@/composables/useConfirmDialog'

export function useDiscardConfirm(isDirty: () => boolean) {
  const { ask, confirm, answer, dispose } = useConfirmDialog({})
  return {
    ask,
    /** 没有未保存的修改时直接放行；有时打开确认框，等用户选。 */
    confirm: (): Promise<boolean> => (isDirty() ? confirm() : Promise.resolve(true)),
    resolve: answer,
    /** 卸载：在等的算不放弃。 */
    dispose,
  }
}
