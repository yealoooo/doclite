import { describe, expect, it } from 'vitest'

import { safeRedirect } from './redirect'

describe('safeRedirect', () => {
  it.each([
    ['/files?x=1', '/files?x=1'],
    ['/', '/'],
    ['//evil.com', null],
    ['https://evil.com', null],
    ['files', null],
    ['/login?redirect=/x', null],
    [undefined, null],
    [['/files'], null],
  ])('%j → %j', (v, want) => {
    expect(safeRedirect(v)).toBe(want)
  })
})
