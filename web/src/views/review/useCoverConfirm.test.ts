import { afterEach, describe, expect, it } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'

import type { Seen } from './review-gate'
import { useCoverConfirm } from './useCoverConfirm'

let scope = effectScope()
afterEach(() => {
  scope.stop()
  scope = effectScope()
})

function setup(initial: Seen = 'cover-confirm') {
  const seen = ref<Seen>(initial)
  const key = ref('f1|s1')
  const c = scope.run(() => useCoverConfirm(() => seen.value, () => key.value))!
  return { seen, key, c }
}

describe('useCoverConfirm', () => {
  it.each<[Seen, boolean]>([
    ['cover-confirm', true],
    ['cover', false],
    ['original', false],
  ])('asks first when only the cover is seen after a failure (%s → %s)', (seen, want) => {
    expect(setup(seen).c.needed()).toBe(want)
  })

  it('remembers a confirmation for the same file and version', () => {
    const { key, c } = setup()
    c.ask('reject')
    expect(c.dialog).toMatchObject({ open: true, action: 'reject' })
    expect(c.confirm()).toBe('reject')
    expect(c.dialog.open).toBe(false)
    expect(c.needed()).toBe(false)
    key.value = 'f1|s2'
    expect(c.needed()).toBe(true)
  })

  it('closes and ignores the confirmation when the file changes meanwhile', async () => {
    const { key, c } = setup()
    c.ask('approve')
    key.value = 'f2|s1'
    await nextTick()
    expect(c.dialog.open).toBe(false)
    expect(c.confirm()).toBeNull()
    expect(c.needed()).toBe(true)
  })
})
