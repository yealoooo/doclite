import { describe, expect, it, vi } from 'vitest'

import { useViewerEdit } from './useViewerEdit'

function setup(available = true) {
  const deps = { editAvailable: () => available, onEditUnavailable: vi.fn(), onEdited: vi.fn() }
  return { v: useViewerEdit(deps), deps }
}

describe('useViewerEdit', () => {
  it('mounts the viewer on first open and opens compare when asked', () => {
    const { v } = setup()
    expect(v.viewerMounted.value).toBe(false)
    v.viewCompare('f1', null)
    expect([v.viewerMounted.value, v.viewerOpen.value, v.viewerFileId.value, v.viewerComparePair.value]).toEqual([true, true, 'f1', 'default'])
    v.viewOriginal('f2')
    expect(v.viewerComparePair.value).toBeNull()
  })

  it('returns to the viewer, without compare, after editing from it', () => {
    const { v, deps } = setup()
    v.viewCompare('f1', ['s1', 's2'])
    v.openEdit('f1')
    expect([v.viewerOpen.value, v.editFileId.value, v.viewerComparePair.value]).toEqual([false, 'f1', null])
    v.edited('f2')
    expect(v.viewerFileId.value).toBe('f2')
    expect(deps.onEdited).toHaveBeenCalledOnce()
    v.closeEdit()
    expect([v.viewerOpen.value, v.editFileId.value]).toEqual([true, null])
  })

  it('stays on the list after editing from the list', () => {
    const { v } = setup()
    v.openEdit('f1')
    v.edited('f3')
    v.closeEdit()
    expect([v.viewerOpen.value, v.viewerFileId.value]).toEqual([false, null])
  })

  it('only hints when editing is not available', () => {
    const { v, deps } = setup(false)
    v.openEdit('f1')
    expect(v.editFileId.value).toBeNull()
    expect(deps.onEditUnavailable).toHaveBeenCalledOnce()
  })
})
