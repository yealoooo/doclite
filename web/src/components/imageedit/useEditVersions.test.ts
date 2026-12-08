import { flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { type EffectScope, effectScope, shallowRef } from 'vue'

import { ApiError } from '@/api/http'
import type { SnapshotItem } from '@/api/types'
import type { EditPreview, EditTarget } from '@/lib/image-edit'
import { api } from '@/test/request'
import { toast } from '@/test/toast'
import { shell } from '@/test/wails'

import { useEditVersions } from './useEditVersions'
import { useOpsEditor } from './useOpsEditor'

vi.mock('vue-sonner', () => import('@/test/toast'))
vi.mock('@/lib/wails', () => import('@/test/wails'))
vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: (await import('@/test/request')).fakeRequest }))

const snap = (id: string, version_no: number) => ({ snapshot_id: id, version_no }) as SnapshotItem
const target = (id: string): EditTarget => ({ file_id: id, file_name: `${id}.jpg` })
const shot = (url: string) => ({ url }) as EditPreview

function deferred<T = void>() {
  let resolve!: (v: T) => void
  const promise = new Promise<T>((r) => (resolve = r))
  return { promise, resolve }
}

/** 这个文件的版本列表（归类信息取不到：不说"件上会标…"）。 */
function answerFile(id: string, list: SnapshotItem[], gate?: Promise<void>) {
  api.on(`GET /api/files/${id}/snapshots`, async () => {
    await gate
    return { snapshots: list }
  })
  api.on(`GET /api/files/${id}/catalog`, () => {
    throw new ApiError(404, 'not_found', '没有')
  })
}

let scope: EffectScope
function setup(file: EditTarget | null) {
  const current = shallowRef(file)
  const confirm = vi.fn((_t: string, _d: string, _c: string, action: () => void | Promise<void>) => void action())
  const onRestored = vi.fn()
  const { ed, v } = scope.run(() => {
    const ed = useOpsEditor()
    return { ed, v: useEditVersions({ ed, file: () => current.value, confirm, onRestored, onCompare: vi.fn() }) }
  })!
  return { current, ed, v, confirm, onRestored }
}

const ids = (list: SnapshotItem[] | null) => list?.map((s) => s.snapshot_id)

beforeEach(() => {
  scope = effectScope()
  setActivePinia(createPinia())
  api.reset()
  shell.reset()
  vi.clearAllMocks()
})
afterEach(() => scope.stop())

describe('useEditVersions', () => {
  it('keeps the versions of the page shown now when an older answer arrives late', async () => {
    const gate = deferred()
    answerFile('f1', [snap('a', 1)], gate.promise)
    answerFile('f2', [snap('x', 1), snap('y', 2)])
    const { current, v } = setup(target('f1'))
    current.value = target('f2')
    await flushPromises()
    expect(ids(v.snapshots.value)).toEqual(['x', 'y'])
    gate.resolve()
    await flushPromises()
    expect(ids(v.snapshots.value)).toEqual(['x', 'y'])
  })

  it('shows the last clicked version and toggles back to the current one', async () => {
    const list = [snap('a', 1), snap('b', 2), snap('c', 3)]
    answerFile('f1', list)
    const slow = deferred()
    shell.handle('imageedit_preview', async (args) => {
      if (args.snapshotId === 'a') await slow.promise
      return shot(String(args.snapshotId))
    })
    const { ed, v } = setup(target('f1'))
    await flushPromises()

    void v.viewVersion(list[0]!)
    await v.viewVersion(list[1]!)
    expect(ed.versionView.value?.url).toBe('b')
    slow.resolve()
    await flushPromises()
    expect(ed.versionView.value?.url).toBe('b')
    expect(v.expanded.value).toBe('b')

    await v.viewVersion(list[1]!)
    expect(ed.versionView.value).toBeNull()
    expect(v.expanded.value).toBe('c')
  })

  it('reports a restore conflict and reads the versions again', async () => {
    answerFile('f1', [snap('a', 1), snap('b', 2)])
    api.on('POST /api/files/f1/restore', () => {
      throw new ApiError(409, 'conflict', '')
    })
    const { v, onRestored } = setup(target('f1'))
    await flushPromises()
    const before = api.calls('GET /api/files/f1/snapshots').length

    v.askRestore(snap('a', 1))
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('这一页已经有新版本，请重新打开', expect.anything())
    expect(onRestored).not.toHaveBeenCalled()
    expect(api.calls('GET /api/files/f1/snapshots').length).toBe(before + 1)
    expect(v.restoring.value).toBeNull()
  })

  it('restores, reports the new version and tells the page', async () => {
    answerFile('f1', [snap('a', 1), snap('b', 2)])
    api.on('POST /api/files/f1/restore', (opts) => {
      expect(opts.body).toEqual({ snapshot_id: 'a', expected_version_no: 2 })
      return { version_no: 3 }
    })
    const { v, onRestored } = setup(target('f1'))
    await flushPromises()

    v.askRestore(snap('a', 1))
    await flushPromises()
    expect(toast.success).toHaveBeenCalledWith('已恢复，新版本 v3', expect.anything())
    expect(onRestored).toHaveBeenCalledWith({ fileId: 'f1', result: { version_no: 3 } })
  })

  it('opens the versions directly, or after confirming when there are unsaved ops', async () => {
    answerFile('f1', [snap('a', 1)])
    shell.handle('imageops_history', () => ({ versions: [] }))
    const { ed, v, confirm } = setup(target('f1'))
    await flushPromises()
    v.openVersions()
    expect(confirm).not.toHaveBeenCalled()
    expect(v.pane.value).toBe('versions')

    v.closeVersions()
    ed.rows.value = [{ key: 1, op: { type: 'grayscale' } }]
    v.openVersions()
    expect(confirm).toHaveBeenCalledOnce()
    expect(ed.rows.value).toEqual([])
    expect(v.pane.value).toBe('versions')
  })
})
