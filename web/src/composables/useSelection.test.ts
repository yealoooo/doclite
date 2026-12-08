import { describe, expect, it } from 'vitest'

import { useSelection } from './useSelection'

const KEYS = ['a', 'b', 'c', 'd', 'e']
const sel = (keys = KEYS) => useSelection(() => keys)
const picked = (s: ReturnType<typeof useSelection>) => [...s.selected.value].sort().join('')

describe('useSelection', () => {
  it('plain click selects only that one', () => {
    const s = sel()
    s.click('a')
    s.click('c')
    expect(picked(s)).toBe('c')
    expect(s.focus.value).toBe('c')
  })

  it('ctrl click toggles and moves the anchor', () => {
    const s = sel()
    s.click('a')
    s.click('c', { ctrl: true })
    s.click('a', { ctrl: true })
    expect(picked(s)).toBe('c')
    expect(s.anchor.value).toBe('a')
  })

  it('shift click replaces with a range from the anchor; ctrl+shift adds to it', () => {
    const s = sel()
    s.click('b')
    s.click('d', { shift: true })
    expect(picked(s)).toBe('bcd')
    s.click('a', { shift: true })
    expect(picked(s)).toBe('ab')
    s.click('e', { ctrl: true })
    s.click('d', { ctrl: true, shift: true })
    expect(picked(s)).toBe('abde')
  })

  it('prune drops keys that left the list', () => {
    const keys = [...KEYS]
    const s = sel(keys)
    s.selectAll()
    keys.splice(1, 2)
    s.prune()
    expect(picked(s)).toBe('ade')
  })
})
