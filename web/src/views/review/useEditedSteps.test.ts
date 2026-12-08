import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, reactive } from 'vue'

import type { VersionSteps } from '@/lib/compare'

import { type EditedSource, useEditedSteps } from './useEditedSteps'

const SETTLE = 100

function version(sid: string): VersionSteps {
  return { snapshot_id: sid, version_no: 2, snapshot_type: 'edit', base_snapshot_id: 's1', parent_version_no: 1, restored_from: null, inferred: false, steps: [] }
}

let scope = effectScope()
beforeEach(() => vi.useFakeTimers())
afterEach(() => {
  scope.stop()
  scope = effectScope()
  vi.useRealTimers()
})

function setup(fetch = vi.fn(async (_fid: string, sid: string) => ({ versions: [version(sid)] }))) {
  const src = reactive<EditedSource>({ fileId: 'f1', snapshotId: 's2', on: true })
  const text = scope.run(() => useEditedSteps(() => src, fetch, SETTLE))!
  return { src, text, fetch }
}

describe('useEditedSteps', () => {
  it('asks only for the page the user settles on', async () => {
    const { src, text, fetch } = setup()
    await vi.advanceTimersByTimeAsync(SETTLE / 2)
    src.fileId = 'f2'
    src.snapshotId = 's9'
    await nextTick()
    await vi.advanceTimersByTimeAsync(SETTLE)
    expect(fetch.mock.calls).toEqual([['f2', 's9']])
    expect(text.value).toBe('没有改动')
  })

  it('shows nothing for another version or a page that is not edited', async () => {
    const { src, text, fetch } = setup()
    await vi.advanceTimersByTimeAsync(SETTLE)
    expect(text.value).not.toBeNull()
    src.snapshotId = 's3'
    await nextTick()
    expect(text.value).toBeNull()
    src.on = false
    await nextTick()
    await vi.advanceTimersByTimeAsync(SETTLE)
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('does not ask again for the version it already knows', async () => {
    const { src, fetch } = setup()
    await vi.advanceTimersByTimeAsync(SETTLE)
    src.on = false
    await nextTick()
    src.on = true
    await nextTick()
    await vi.advanceTimersByTimeAsync(SETTLE)
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('stays empty when the history cannot be fetched', async () => {
    const { text } = setup(vi.fn(() => Promise.reject(new Error('no shell'))))
    await vi.advanceTimersByTimeAsync(SETTLE)
    expect(text.value).toBeNull()
  })
})
