import { describe, expect, it } from 'vitest'

import { barWidth, percent, percentText } from './dashboard'

describe('percent', () => {
  it.each([
    [0, 0, null],
    [0, 10, 0],
    [1, 1000, 1],
    [999, 1000, 99],
    [1000, 1000, 100],
    [1, 3, 33],
  ])('%i / %i → %j (never shows 0%% or 100%% wrongly)', (part, total, want) => {
    expect(percent(part, total)).toBe(want)
  })

  it('formats an empty total as a dash and a 0% bar', () => {
    expect(percentText(1, 0)).toBe('—')
    expect(barWidth(1, 0)).toBe('0%')
    expect(barWidth(1, 2)).toBe('50%')
  })
})
