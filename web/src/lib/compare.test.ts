import { describe, expect, it } from 'vitest'

import {
  alignOf,
  applyAlign,
  causeKey,
  type CompareVersion,
  type DiffRegion,
  diffShapes,
  focusSpan,
  invertAlign,
  manualAlign,
  shapesBounds,
  type StepInfo,
  stepsSummary,
  stepText,
  type VersionSteps,
} from '@/lib/compare'

const step = (s: Partial<StepInfo>): StepInfo => ({ type: 'deskew', status: 'applied', change: 'added', page: true, detail: {}, extra: false, ...s })

describe('stepText', () => {
  it.each<[string, Partial<StepInfo>, { label?: string; value?: string; muted?: boolean; removed?: boolean }]>([
    ['deskew angle', { type: 'deskew', detail: { angle: -3 } }, { label: '自动纠斜', value: '−3.0°' }],
    ['orient left', { type: 'orient', detail: { rotate: -90 } }, { value: '左转 90°' }],
    ['undetected orient', { type: 'orient', status: 'nothing', undetected: true }, { value: '测不出方向', muted: true }],
    ['old nothing without undetected', { type: 'orient', status: 'nothing' }, { value: '不用转', muted: true }],
    ['unknown nothing', { type: 'grayscale', status: 'nothing' }, { value: '没有可做的', muted: true }],
    ['not applicable', { status: 'not_applicable' }, { value: '用不上', muted: true }],
    ['removed step', { type: 'holes', change: 'removed', detail: {} }, { label: '去掉去装订孔', removed: true }],
    ['only removed erase boxes', { type: 'erase', detail: { removed: 2 } }, { label: '去掉擦除', value: '2 处', removed: true }],
    ['added and removed boxes', { type: 'holes', detail: { added: 1, removed: 2 } }, { value: '加 1 个 · 去掉 2 个', removed: false }],
    ['seal level keeps it not removed', { type: 'seal', detail: { level: 'large', removed: 1 } }, { value: '重 · 1 个章', removed: false }],
    ['binarize auto threshold', { type: 'binarize', detail: { threshold: 0, added: 2 } }, { value: '自动 · 照片框 2 个' }],
    ['page adjust with areas', { type: 'adjust', page: true, detail: { brightness: 10, added: 1 } }, { value: '亮度 +10 · 框选 1 处' }],
    ['area-only adjust hides page values', { type: 'adjust', page: false, detail: { brightness: 10, added: 1 } }, { value: '框选 1 处' }],
    ['area-only despeckle', { type: 'despeckle', page: false, detail: { level: 'small', removed: 1 } }, { value: '去掉框选 1 处' }],
  ])('%s', (_n, s, want) => {
    expect(stepText(step(s))).toMatchObject(want)
  })
})

describe('stepsSummary', () => {
  const version = (steps: StepInfo[], extra: Partial<VersionSteps> = {}): VersionSteps => ({
    snapshot_id: 's',
    version_no: 2,
    snapshot_type: 'edit',
    base_snapshot_id: 'b',
    parent_version_no: 1,
    restored_from: null,
    inferred: false,
    steps,
    ...extra,
  })

  it('lists steps that took effect, counts only for box steps', () => {
    const v = version([
      step({ type: 'deskew', detail: { angle: 2 } }),
      step({ type: 'holes', detail: { added: 2 } }),
      step({ type: 'orient', status: 'nothing' }),
      step({ type: 'despeckle', status: null, change: 'none' }),
    ])
    expect(stepsSummary(v)).toBe('自动纠斜、去装订孔 2 个')
  })

  it('says no change when nothing took effect, and names restores', () => {
    expect(stepsSummary(version([step({ status: 'nothing' })]))).toBe('没有改动')
    expect(stepsSummary(version([], { snapshot_type: 'restore', restored_from: 1 }))).toBe('恢复为 v1')
  })
})

describe('causeKey', () => {
  const versions = [
    { version_no: 3, steps: [step({ type: 'erase' }), step({ type: 'deskew' }), step({ type: 'erase' })] },
  ] as unknown as CompareVersion[]
  const region = (cause: DiffRegion['cause']) => ({ cause }) as DiffRegion
  it('points at the last step of that type in that version', () => {
    expect(causeKey(region({ version_no: 3, type: 'erase' }), versions)).toBe('3:2')
    expect(causeKey(region({ version_no: 4, type: 'erase' }), versions)).toBeNull()
    expect(causeKey(region(null), versions)).toBeNull()
  })
})

describe('shapes', () => {
  it('bounds all points with at least 1px size', () => {
    expect(shapesBounds([])).toBeNull()
    expect(shapesBounds([{ shape: 'box', removed: false, points: [[5, 5]] }])).toEqual({ x: 5, y: 5, w: 1, h: 1 })
    expect(
      shapesBounds([
        { shape: 'box', removed: false, points: [[10, 20], [30, 25]] },
        { shape: 'polygon', removed: true, points: [[0, 40]] },
      ]),
    ).toEqual({ x: 0, y: 20, w: 30, h: 20 })
  })

  it('numbers diff regions and emphasises the current one', () => {
    const r = { x: 1, y: 2, w: 3, h: 4, kind: 'less' } as DiffRegion
    const shapes = diffShapes([r, { ...r, kind: 'more' }], 2)
    expect(shapes.map((s) => [s.label, s.tone, s.emphasis])).toEqual([
      ['1', 'red', 'dim'],
      ['2', 'blue', 'strong'],
    ])
    expect(shapes[0]!.points).toEqual([[1, 2], [4, 6]])
  })

  it.each([
    [10, 1000],
    [800, 1000],
    [1, 10000],
  ])('focusSpan(%i, %i) shows more than the region and at least 12%% of the page', (d, full) => {
    const span = focusSpan(d, full)
    expect(span).toBeGreaterThan(d)
    expect(span).toBeGreaterThanOrEqual(full * 0.12)
  })
})

describe('alignment', () => {
  const close = (a: [number, number], b: [number, number]) => {
    expect(a[0]).toBeCloseTo(b[0], 6)
    expect(a[1]).toBeCloseTo(b[1], 6)
  }

  it('invertAlign undoes the transform', () => {
    const m = alignOf({ a: 0, b: 2, c: -2, d: 0, e: 5, f: 7 }, null)
    expect(m.rotation).toBeCloseTo(90)
    expect(m.scale).toBeCloseTo(2)
    const inv = invertAlign(m)
    close(applyAlign(inv, ...applyAlign(m, 3, 4)), [3, 4])
    expect(inv.rotation).toBeCloseTo(-90)
    expect(inv.scale).toBeCloseTo(0.5)
  })

  it('alignOf keeps the rotation the client gave', () => {
    expect(alignOf({ a: 1, b: 0, c: 0, d: 1, e: 0, f: 0 }, 0.5).rotation).toBe(0.5)
  })

  it('manualAlign maps centre to centre, scales by DPI and adds the nudge', () => {
    const left = { width: 100, height: 200, dpi: 150 }
    const right = { width: 400, height: 800, dpi: 300 }
    const m = manualAlign(left, right, { dx: 0, dy: 0, angle: 0 })
    expect(m.scale).toBe(2)
    close(applyAlign(m, 50, 100), [200, 400])
    close(applyAlign(m, 0, 0), [100, 200])

    const nudged = manualAlign(left, right, { dx: 5, dy: -3, angle: 90 })
    close(applyAlign(nudged, 50, 100), [205, 397])
  })

  it('manualAlign does not scale when a DPI is unknown', () => {
    expect(manualAlign({ width: 1, height: 1, dpi: null }, { width: 1, height: 1, dpi: 300 }, { dx: 0, dy: 0, angle: 0 }).scale).toBe(1)
  })
})
