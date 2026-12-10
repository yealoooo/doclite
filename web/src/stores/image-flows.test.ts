import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import type { ProjectEvent } from '@/api/types'
import { api } from '@/test/request'

import { useImageFlowsStore } from './image-flows'

vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

// 旁听的实时事件：测试里直接发给登记的函数。
const listeners = new Set<(e: ProjectEvent) => void>()
vi.mock('@/composables/useProjectStream', () => ({
  onProjectEvent: (fn: (e: ProjectEvent) => void) => {
    listeners.add(fn)
    return () => listeners.delete(fn)
  },
}))
const emit = (type: string) => listeners.forEach((fn) => fn({ type, project_id: 'p1' }))

const LIST = 'GET /api/image-flows'
const flow = (id: string) => ({ id, flow_name: id, steps: [], show_button: true, is_preset: false, created_at: '', updated_at: '' })

beforeEach(() => {
  setActivePinia(createPinia())
  listeners.clear()
  api.reset()
})

describe('image flows store', () => {
  it('reloads on image_flows.changed and resync once loaded, not before', async () => {
    let items = [flow('a'), flow('b')]
    api.on(LIST, () => ({ items }))
    const store = useImageFlowsStore()

    emit('image_flows.changed')
    expect(api.calls(LIST)).toHaveLength(0) // 还没打开过编辑器、/image：不取

    await store.load()
    expect(store.buttons.map((f) => f.id)).toEqual(['a', 'b'])

    items = [flow('b'), flow('a')]
    emit('image_flows.changed')
    await vi.waitFor(() => expect(store.buttons.map((f) => f.id)).toEqual(['b', 'a']))
    emit('resync')
    emit('files.changed')
    expect(api.calls(LIST)).toHaveLength(3)
  })

  it('setItems wins over a load still in flight', async () => {
    let answer!: (v: unknown) => void
    api.on(LIST, () => new Promise((r) => (answer = r)))
    const store = useImageFlowsStore()
    const pending = store.load()
    store.setItems([flow('x')])
    answer({ items: [flow('old')] })
    await pending
    expect(store.items?.map((f) => f.id)).toEqual(['x'])
  })
})
