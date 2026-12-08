import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'

import type { FolderFlowRuns, FolderImageFlow } from '@/api/image-flows'
import { api } from '@/test/request'

import { useFolderFlows } from './useFolderFlows'

vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

// 树：root ← a ← b ← c
const PARENT: Record<string, string> = { a: 'root', b: 'a', c: 'b' }
const tree = { rootId: ref<string | null>('root'), parentIdOf: (id: string) => PARENT[id] }

const LIST = 'GET /api/projects/p1/folder-image-flows'
const flowRow = (folder_id: string, flow_id: string | null, flow_name: string | null = flow_id && `流程${flow_id}`): FolderImageFlow => ({ folder_id, flow_id, flow_name })

function deferred<T>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

function runs(over: Partial<FolderFlowRuns> = {}): FolderFlowRuns {
  return { flow: null, counts: { queued: 0, done: 0, unchanged: 0, missing: 0, skipped: 0, failed: 0 }, items: [], ...over }
}

async function loaded(rows: FolderImageFlow[]) {
  api.on(LIST, () => ({ items: rows }))
  const f = useFolderFlows(tree)
  await f.loadRows('p1')
  return f
}

beforeEach(() => api.reset())

describe('folder auto-processing settings', () => {
  it('take the flow from the nearest folder with a row', async () => {
    const f = await loaded([flowRow('a', 'x'), flowRow('c', null)])
    expect(f.effective('b')).toEqual({ flow_id: 'x', flow_name: '流程x', own: false })
    expect(f.effective('a')).toMatchObject({ own: true })
    expect(f.effective('c')).toBeNull()
    expect(f.effective('root')).toBeNull()
  })

  it.each([
    { id: 'a', want: { mode: 'flow', flow_id: 'x' } },
    { id: 'c', want: { mode: 'none', flow_id: null } },
    { id: 'b', want: { mode: 'inherit', flow_id: null } },
    { id: 'root', want: { mode: 'none', flow_id: null } },
  ])('show the own mode of $id', async ({ id, want }) => {
    const f = await loaded([flowRow('a', 'x'), flowRow('c', null)])
    expect(f.modeOf(id)).toEqual(want)
  })

  it('a change wins over a list that was still loading', async () => {
    const slow = deferred<{ items: FolderImageFlow[] }>()
    api.on(LIST, () => slow.promise)
    api.on('PUT /api/folders/b/image-flow', () => ({ folder_id: 'b', mode: 'flow', flow_id: 'y', flow_name: '流程y' }))
    const f = useFolderFlows(tree)
    const loading = f.loadRows('p1')
    await f.set('b', 'flow', 'y')
    slow.resolve({ items: [] })
    await loading
    expect(f.effective('c')).toMatchObject({ flow_id: 'y' })
  })

  it('switching back to inherit drops the row', async () => {
    const f = await loaded([flowRow('b', 'x')])
    api.on('PUT /api/folders/b/image-flow', () => ({ folder_id: 'b', mode: 'inherit', flow_id: null, flow_name: null }))
    await f.set('b', 'inherit')
    expect(f.modeOf('b').mode).toBe('inherit')
  })
})

describe('folder auto-processing results', () => {
  it('keep the answer for the folder chosen last', async () => {
    const slow = deferred<FolderFlowRuns>()
    api.on('GET /api/folders/a/image-flow-runs', () => slow.promise)
    api.on('GET /api/folders/b/image-flow-runs', () => runs({ counts: { ...runs().counts, done: 2 } }))
    const f = useFolderFlows(tree)
    void f.loadRuns('a')
    await f.loadRuns('b')
    slow.resolve(runs({ flow: { flow_id: 'x', flow_name: 'x', from_folder_id: 'a' } }))
    await flushPromises()
    expect(f.runsFolder.value).toBe('b')
    expect(f.runs.value?.counts.done).toBe(2)
    expect(f.showRuns.value).toBe(true)
  })

  it('mark current pages with missing steps or failures only', async () => {
    const it = (file_id: string, o: object) => ({ file_id, status: 'done', missing: [], current: true, ...o })
    api.on('GET /api/folders/a/image-flow-runs', () =>
      runs({ items: [it('f1', { missing: ['seal'] }), it('f2', { status: 'failed' }), it('f3', { missing: ['seal'], current: false }), it('f4', {})] as never }),
    )
    const f = useFolderFlows(tree)
    await f.loadRuns('a')
    expect([...f.marked.value.keys()]).toEqual(['f1', 'f2'])
    expect(f.showRuns.value).toBe(false)
  })
})
