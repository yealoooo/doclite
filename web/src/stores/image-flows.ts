// 处理流程的列表（requirements 5.14"处理流程"）：编辑器、/image 的操作栏最上面的流程按钮，/image 的"···"菜单（存、管理、改）
// 都从这里取。打开编辑器（或进 /image）时重取一次（load）；存、改、删之后也重取。
// - 还没取到过时、取不到时（旧服务器没有流程接口 404、网络不通……）：只有内置的"清理背景"（lib/image-flow 的 BUILTIN_FLOW），
//   state 为 'loading' / 'failed'，不能存、管理（"···"不显示）。
// - 取到过以后再取时先照旧显示上一次的。

import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { HANDLE_ALL } from '@/api/http'
import { type ImageFlow, listImageFlows } from '@/api/image-flows'
import { BUILTIN_FLOW } from '@/lib/image-flow'
import { latestOnly } from '@/lib/latest-only'

export const useImageFlowsStore = defineStore('image-flows', () => {
  /** 服务器上的流程（预置的在前）；还没取到过、取不到时为 null。 */
  const items = shallowRef<ImageFlow[] | null>(null)
  const state = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
  const flowsReq = latestOnly()

  async function load(): Promise<void> {
    const isLatest = flowsReq.next()
    if (state.value !== 'ready') state.value = 'loading'
    try {
      const r = await listImageFlows(HANDLE_ALL)
      if (!isLatest()) return
      items.value = r.items
      state.value = 'ready'
    } catch {
      if (!isLatest()) return
      // 取过一次的照旧用（一时连不上）；没取到过的当成旧服务器：只有内置的清理背景。
      if (!items.value) state.value = 'failed'
    }
  }

  /** 服务器有流程接口（取到过）：能存、管理。 */
  const ready = computed(() => state.value === 'ready' && !!items.value)

  /** 操作栏上的流程按钮（按服务器给的先后）；拿不到服务器的流程时只有内置的清理背景。 */
  const buttons = computed<ImageFlow[]>(() => (items.value ? items.value.filter((f) => f.show_button) : [BUILTIN_FLOW]))

  return { items, state, ready, buttons, load }
})
