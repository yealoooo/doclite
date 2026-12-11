import { describe, expect, it } from 'vitest'

import { dropIndex, dropLine, moveKey } from './reorder'

describe('reorder', () => {
  it.each([
    { name: 'down one', key: 1, to: 1, want: [2, 1, 3] },
    { name: 'to the top', key: 3, to: 0, want: [3, 1, 2] },
    { name: 'out of range', key: 1, to: 3, want: null },
    { name: 'in place', key: 2, to: 1, want: null },
  ])('move a key $name', ({ key, to, want }) => {
    expect(moveKey([1, 2, 3], key, to)).toEqual(want)
  })

  it('drop below itself lands one place earlier', () => {
    expect(dropIndex(0, 2)).toBe(1)
    expect(dropIndex(2, 0)).toBe(0)
  })

  it.each([
    { name: 'no drag', drag: null, before: 0, key: 1, want: null },
    { name: 'in place', drag: 1, before: 1, key: 2, want: null },
    { name: 'above a row', drag: 3, before: 0, key: 1, want: 'top' },
    { name: 'after the last', drag: 1, before: 3, key: 3, want: 'bottom' },
  ])('drop line: $name', ({ drag, before, key, want }) => {
    expect(dropLine([1, 2, 3], key, drag, before)).toBe(want)
  })
})
