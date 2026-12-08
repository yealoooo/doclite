import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref, shallowRef } from 'vue'

import type { FolderSearchHit } from '@/api/types'
import { fileKey } from '@/components/files/entries'

import { useFileSearch } from './useFileSearch'

const hit = (folderId: string, fileId: string): FolderSearchHit => ({
  folder_file_id: `ff-${fileId}`,
  file_id: fileId,
  file_name: `${fileId}.jpg`,
  folder_id: folderId,
  folder_path: '项目/盒 1',
  sort_no: 1,
})

function setup() {
  const folderId = ref<string | null>('d1')
  const entries = shallowRef<Map<string, unknown> | null>(new Map([[fileKey('f1'), {}]]))
  const navigate = vi.fn()
  const focus = vi.fn()
  const scope = effectScope()
  const s = scope.run(() => useFileSearch({ folderId: () => folderId.value, entries: () => entries.value, navigate, focus }))!
  return { s, folderId, entries, navigate, focus, scope }
}

describe('useFileSearch', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('searches 300 ms after typing stops and clears at once', async () => {
    const { s } = setup()
    s.input.value = ' 盒 '
    await nextTick()
    vi.advanceTimersByTime(299)
    expect(s.searching.value).toBe(false)
    vi.advanceTimersByTime(1)
    expect(s.query.value).toBe('盒')
    expect(s.searching.value).toBe(true)
    s.input.value = '  '
    await nextTick()
    expect(s.searching.value).toBe(false)
  })

  it('selects a hit in the open folder right away', () => {
    const { s, focus, navigate } = setup()
    s.input.value = 'x'
    s.pick(hit('d1', 'f1'))
    expect(s.input.value).toBe('')
    expect(focus).toHaveBeenCalledWith(fileKey('f1'))
    expect(navigate).not.toHaveBeenCalled()
  })

  it('opens the hit folder and selects the file once its list arrives', async () => {
    const { s, folderId, entries, focus, navigate } = setup()
    s.pick(hit('d2', 'f2'))
    expect(navigate).toHaveBeenCalledWith('d2')
    folderId.value = 'd2'
    entries.value = null
    await nextTick()
    expect(focus).not.toHaveBeenCalled()
    entries.value = new Map([[fileKey('f2'), {}]])
    await nextTick()
    expect(focus).toHaveBeenCalledWith(fileKey('f2'))
  })

  it('gives up quietly when the file is no longer in its folder', async () => {
    const { s, folderId, entries, focus } = setup()
    s.pick(hit('d2', 'gone'))
    folderId.value = 'd2'
    entries.value = new Map()
    await nextTick()
    entries.value = new Map([[fileKey('gone'), {}]])
    await nextTick()
    expect(focus).not.toHaveBeenCalled()
  })
})
