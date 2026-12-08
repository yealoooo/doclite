import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/api/http'
import type { ModifyingItem, ModifyingList } from '@/api/types'
import { api } from '@/test/request'

import { useModifying } from './useModifying'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const LIST = (pid: string) => `GET /api/projects/${pid}/archive-items:modifying`
const list = (total: number): ModifyingList => ({ items: [{ item_id: `i${total}` } as ModifyingItem], total })

describe('useModifying', () => {
  beforeEach(() => api.reset())

  it('keeps only the latest answer for the current project', async () => {
    let pid: string | null = 'p1'
    const m = useModifying(() => pid)
    const replies: ((v: ModifyingList) => void)[] = []
    api.on(LIST('p1'), () => new Promise<ModifyingList>((r) => replies.push(r)))
    const a = m.loadModifying()
    const b = m.loadModifying()
    replies[1]!(list(2))
    replies[0]!(list(1))
    await Promise.all([a, b])
    expect(m.modifyingTotal.value).toBe(2)

    const c = m.loadModifying()
    pid = 'p2'
    replies[2]!(list(3))
    await c
    expect(m.modifyingTotal.value).toBe(2)
  })

  it('keeps the last list when loading fails', async () => {
    const m = useModifying(() => 'p1')
    api.on(LIST('p1'), () => list(4))
    await m.loadModifying()
    api.on(LIST('p1'), () => {
      throw new ApiError(500, 'internal', 'boom')
    })
    await m.loadModifying()
    expect(m.modifyingTotal.value).toBe(4)
    m.clear()
    expect([m.modifyingTotal.value, m.modifyingItems.value.length]).toEqual([0, 0])
  })
})
