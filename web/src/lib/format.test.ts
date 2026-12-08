import { describe, expect, it } from 'vitest'

import { formatClock, formatCount, formatDateTime, formatShortDateTime } from './format'
import { batchTime } from '@/lib/image-batch'

// 本地时间构造（测试不依赖时区）。
const at = (y: number, mo: number, d: number, h = 9, mi = 5, s = 7) => new Date(y, mo - 1, d, h, mi, s)
const NOW = at(2026, 12, 9, 15, 0)

describe('date formatting', () => {
  it.each([
    ['Date', at(2026, 3, 4), {}, '2026-03-04 09:05'],
    ['with seconds', at(2026, 3, 4), { seconds: true }, '2026-03-04 09:05:07'],
    ['epoch ms', at(2026, 3, 4).getTime(), {}, '2026-03-04 09:05'],
    ['empty', '', {}, '—'],
    ['null', null, {}, '—'],
    ['unparsable is kept', 'soon', {}, 'soon'],
  ] as const)('formatDateTime: %s', (_, v, opts, want) => {
    expect(formatDateTime(v, opts)).toBe(want)
  })

  it.each([
    ['this year drops the year', at(2026, 3, 4), '03-04 09:05'],
    ['other years keep it', at(2025, 3, 4), '2025-03-04 09:05'],
    ['empty', undefined, '—'],
  ] as const)('formatShortDateTime: %s', (_, v, want) => {
    expect(formatShortDateTime(v, NOW)).toBe(want)
  })

  it('formatClock gives a local time or nothing', () => {
    expect(formatClock(at(2026, 1, 1, 7, 8, 9))).toBe('07:08:09')
    expect(formatClock('bad')).toBe('')
  })

  it('formatCount shows loading for missing numbers', () => {
    expect(formatCount(null)).toBe('…')
    expect(formatCount(0)).toBe('0')
  })
})

describe('batchTime', () => {
  it.each([
    ['today', at(2026, 12, 9, 8, 3).getTime(), '今天 08:03'],
    ['earlier this year', at(2026, 10, 31, 14, 20).getTime(), '10-31 14:20'],
    ['last year', at(2025, 12, 31, 23, 59).getTime(), '2025-12-31 23:59'],
    ['none', null, ''],
  ] as const)('%s', (_, ms, want) => {
    expect(batchTime(ms, NOW)).toBe(want)
  })
})
