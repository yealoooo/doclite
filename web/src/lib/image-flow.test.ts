import { describe, expect, it } from 'vitest'

import type { Op } from './image-edit'
import { flowTip, stepValue } from './image-flow'

describe('one-click step in a flow', () => {
  it.each<[string, Op, string]>([
    ['defaults', { type: 'doc' }, ''],
    ['background keep', { type: 'doc', flatten: 50 }, '背景保留 50%'],
    ['parts turned off, in checklist order', { type: 'doc', skip: ['holes', 'deskew'] }, '不做纠斜、去装订孔'],
    ['both', { type: 'doc', flatten: 70, skip: ['spine'] }, '背景保留 30%，不做去书脊阴影'],
  ])('%s', (_name, op, want) => {
    expect(stepValue(op)).toBe(want)
  })

  it('shows the parts that are off in the flow tip', () => {
    expect(flowTip([{ type: 'doc', skip: ['deskew'] }])).toContain('一键处理（不做纠斜）')
  })
})
