import { describe, expect, it } from 'vitest'

import { latestOnly } from './latest-only'

describe('latestOnly', () => {
  it('only the last started call stays current', () => {
    const l = latestOnly()
    const a = l.next()
    const b = l.next()
    expect([a(), b()]).toEqual([false, true])
  })

  it('cancel drops the call in flight', () => {
    const l = latestOnly()
    const a = l.next()
    l.cancel()
    expect(a()).toBe(false)
    expect(l.next()()).toBe(true)
  })
})
