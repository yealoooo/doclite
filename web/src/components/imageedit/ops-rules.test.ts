import { describe, expect, it } from 'vitest'

import { AREAS_MAX, ERASE_MAX, type Op, type OpResult, type OpsPreview, PHOTOS_MAX } from '@/lib/image-edit'

import {
  actSkip,
  areaOpOf,
  areaRoom,
  areaTargetOf,
  clampSlider,
  diffCount,
  eraseRoom,
  type FlowStep,
  flowReport,
  flowStepCount,
  frameReady,
  marksEditOp,
  marksRoom,
  type OpRow,
  pickFlowRows,
  planFlow,
  reorder,
  sliderValue,
  stable,
  stepSkip,
  withSlider,
} from './ops-rules'
import type { StageMark } from './stage-geometry'

const GRAY: Op = { type: 'grayscale' }
const ORIENT: Op = { type: 'orient' }
const HOLES: Op = { type: 'holes' }
const BOX = { x: 0, y: 0, w: 10, h: 10 }

const row = (key: number, op: Op, slot?: 'brightness' | 'contrast'): OpRow => ({ key, op, ...(slot ? { slot } : {}) })
const result = (status: OpResult['status'], reason?: string): OpResult => ({ status, value: null, ...(reason ? { reason } : {}) })
const counter = (start = 100) => {
  let n = start
  return () => n++
}

function preview(settings: Record<string, unknown>): OpsPreview {
  const p = { url: '', width: 100, height: 100, full_width: 1000, full_height: 1000, output_width: 1000, output_height: 1000, format: 'jpeg', color_mode: 'color', dpi: null } as const
  return { version_no: 1, snapshot_id: 's', changed: true, settings_before: {}, settings_after: settings, results: [], preview: p }
}

describe('stable', () => {
  it('ignores key order and empty values', () => {
    expect(stable({ b: 1, a: [1, { y: null, x: 2 }] })).toBe(stable({ a: [1, { x: 2 }], b: 1, c: undefined }))
    expect(stable({ a: 1 })).not.toBe(stable({ a: 2 }))
  })
})

describe('actSkip', () => {
  const after = { grayscale: true }
  it.each([
    { name: 'records an applied op that changes settings', r: result('applied'), before: {}, keepNothing: false, base: [], skip: null },
    { name: 'skips when the auto op found nothing', r: result('nothing'), before: {}, keepNothing: false, base: [], skip: '方向' },
    { name: 'keepNothing records a found-nothing op', r: result('nothing'), before: after, keepNothing: true, base: [], skip: null },
    { name: 'keepNothing skips a found-nothing op already in the list', r: result('nothing'), before: {}, keepNothing: true, base: [row(1, ORIENT)], skip: '已经是这样了' },
    { name: 'skips an op that does not apply', r: result('not_applicable'), before: {}, keepNothing: true, base: [], skip: '这张图用不上' },
    { name: 'skips with the reason when it cannot be measured', r: result('unavailable', '找不了'), before: {}, keepNothing: false, base: [], skip: '找不了' },
    { name: 'skips when the settings would not change', r: result('applied'), before: { grayscale: true }, keepNothing: false, base: [], skip: '已经是这样了' },
    { name: 'does not compare settings when the preview is stale', r: result('applied'), before: null, keepNothing: false, base: [], skip: null },
  ])('$name', ({ r, before, keepNothing, base, skip }) => {
    const why = actSkip(ORIENT, r, { keepNothing, base, before, after })
    if (skip === null) expect(why).toBeNull()
    else expect(why).toContain(skip)
  })
})

describe('stepSkip', () => {
  it.each([
    { name: 'keeps a step whose own setting changed', before: { rotate: 0, grayscale: true }, after: { rotate: 90, grayscale: true }, op: ORIENT, skip: null },
    { name: 'skips a step whose own setting did not change', before: { grayscale: true }, after: { grayscale: true, rotate: 90 }, op: GRAY, skip: '已经是这样了' },
    { name: 'keeps every step when the preview was stale', before: null, after: { grayscale: true }, op: GRAY, skip: null },
  ])('$name', ({ before, after, op, skip }) => {
    expect(stepSkip(op, result('applied'), false, before, after)).toBe(skip)
  })

  it('keeps a found-nothing step only with keepNothing', () => {
    expect(stepSkip(HOLES, result('nothing'), true, null, {})).toBeNull()
    expect(stepSkip(HOLES, result('nothing'), false, null, {})).toBe('没找到装订孔')
  })
})

describe('sliders', () => {
  it.each([
    { kind: 'angle' as const, raw: 1.26, want: 1.3 },
    { kind: 'angle' as const, raw: 99, want: 15 },
    { kind: 'brightness' as const, raw: -0.2, want: 0 },
    { kind: 'contrast' as const, raw: -500, want: -100 },
  ])('clamp $kind $raw to $want', ({ kind, raw, want }) => {
    expect(clampSlider(kind, raw)).toBe(want)
    expect(Object.is(clampSlider(kind, raw), -0)).toBe(false)
  })

  it('keep one row per slider and drop it at zero', () => {
    const key = counter()
    let rows = withSlider([], 'brightness', 10, key)
    rows = withSlider(rows, 'brightness', 20, key)
    rows = withSlider(rows, 'contrast', 5, key)
    expect(rows.map((r) => r.slot)).toEqual(['brightness', 'contrast'])
    expect(sliderValue(rows, 'brightness')).toBe(20)
    expect(sliderValue(rows, 'contrast')).toBe(5)
    rows = withSlider(rows, 'brightness', 0, key)
    expect(rows.map((r) => r.slot)).toEqual(['contrast'])
    expect(sliderValue(withSlider(rows, 'angle', -2.5, key), 'angle')).toBe(-2.5)
  })
})

describe('diffCount', () => {
  const applied = [row(1, ORIENT), row(2, GRAY), row(3, HOLES)]
  const DESPECKLE: Op = { type: 'despeckle', level: 'medium' }
  it.each([
    { name: 'nothing changed', to: applied, want: 0 },
    { name: 'a row removed', to: [applied[0]!, applied[2]!], want: 1 },
    { name: 'a row added', to: [...applied, row(4, DESPECKLE)], want: 1 },
    { name: 'a row changed', to: [applied[0]!, applied[1]!, row(3, { type: 'despeckle', level: 'large' })], want: 1 },
    { name: 'changed and changed back', to: [applied[0]!, { ...applied[1]! }, applied[2]!], want: 0 },
    { name: 'two rows swapped', to: [applied[1]!, applied[0]!, applied[2]!], want: 1 },
    { name: 'removed, added and changed', to: [row(1, { type: 'rotate', by: 90 }), applied[2]!, row(5, DESPECKLE)], want: 3 },
  ])('$name: $want', ({ to, want }) => {
    expect(diffCount(applied, to)).toBe(want)
  })
})

describe('reorder', () => {
  const rows = [row(1, ORIENT), row(2, GRAY), row(3, HOLES)]
  it('moves only the listed rows into the given order', () => {
    expect(reorder(rows, [3, 1])!.map((r) => r.key)).toEqual([3, 2, 1])
  })
  it.each([
    { name: 'unknown key', keys: [1, 9] },
    { name: 'same order', keys: [1, 3] },
  ])('returns null for $name', ({ keys }) => {
    expect(reorder(rows, keys)).toBeNull()
  })
})

describe('flows', () => {
  const step = (op: Op, off: string | null = null, group?: number): FlowStep => ({ op, off, ...(group !== undefined ? { group } : {}) })

  it('plans only steps of new kinds and gives rows to the doable ones', () => {
    const plan = planFlow([row(1, GRAY)], [step(GRAY), step(ORIENT), step({ type: 'sharpen', level: 'medium' }, '黑白图做不了')], counter())
    expect(plan.existed).toBe(true)
    expect(plan.todo.map((s) => s.op.type)).toEqual(['orient', 'sharpen'])
    expect(plan.added.map((r) => r.op.type)).toEqual(['orient'])
  })

  it('does not count an area row as the same kind as the whole-page step', () => {
    const area = row(1, { type: 'sharpen', level: 'medium', boxes: [BOX] })
    expect(planFlow([area], [step({ type: 'sharpen', level: 'medium' })], counter()).added).toHaveLength(1)
  })

  it('keeps the rows the preview applied and explains the rest in step order', () => {
    const plan = planFlow([], [step(ORIENT), step({ type: 'seal', level: 'medium' }, '灰度图做不了'), step(HOLES)], counter())
    const { kept, skipped } = pickFlowRows(plan, [result('nothing'), result('applied')], 0, { keepNothing: false, before: null, after: {} })
    expect(kept.map((r) => r.op.type)).toEqual(['holes'])
    expect(skipped).toEqual([expect.stringContaining('自动摆正'), '印章增强（灰度图做不了）'])
  })

  it('counts brightness and contrast of one step as one', () => {
    const plan = planFlow([], [step({ type: 'adjust', brightness: 5, contrast: 0 }, null, 0), step({ type: 'adjust', brightness: 0, contrast: 5 }, null, 0), step(GRAY, null, 1)], counter())
    expect(flowStepCount(plan.added, plan.groupOf)).toBe(2)
  })

  it.each([
    { n: 2, skipped: ['锐化（x）'], existed: false, keep: false, want: '清理：做了 2 步；没做：锐化（x）' },
    { n: 1, skipped: [], existed: false, keep: true, want: '清理：加了 1 步' },
    { n: 0, skipped: [], existed: true, keep: false, want: '清理：已经是这样了' },
    { n: 0, skipped: ['锐化（x）'], existed: false, keep: true, want: '清理：没有可加的；没加：锐化（x）' },
    { n: 0, skipped: ['锐化（x）'], existed: false, keep: false, want: '清理：这一页不用处理' },
  ])('reports "$want"', ({ n, skipped, existed, keep, want }) => {
    expect(flowReport('清理', n, skipped, existed, keep)).toBe(want)
  })
})

describe('frames', () => {
  it('leave room for erase boxes up to the limit', () => {
    expect(eraseRoom(null)).toBe(ERASE_MAX)
    expect(eraseRoom(preview({ erase: [BOX, BOX] }))).toBe(ERASE_MAX - 2)
  })

  it('count area boxes of all kinds but not the row being redrawn', () => {
    const p = preview({ areas: { sharpen: [BOX, BOX], adjust: [BOX] } })
    expect(areaRoom(p, undefined)).toBe(AREAS_MAX - 3)
    expect(areaRoom(p, row(1, { type: 'sharpen', level: 'small', boxes: [BOX, BOX] }))).toBe(AREAS_MAX - 1)
  })

  it('do not count removed photo boxes', () => {
    const mark = (removed: boolean): StageMark => ({ box: BOX, corners: null, shape: 'box', removed })
    expect(marksRoom('photos', [mark(false), mark(true)])).toBe(PHOTOS_MAX - 1)
  })

  it('turn the slider row into one area row with both values', () => {
    const t = areaTargetOf(row(4, { type: 'adjust', brightness: 30, contrast: 0 }, 'brightness'))
    expect(t).toEqual({ key: 4, type: 'adjust', brightness: 30, contrast: 0 })
    expect(areaOpOf(t, { type: 'adjust', brightness: 30, contrast: 0 }, [BOX])).toEqual({ type: 'adjust', brightness: 30, contrast: 0, boxes: [BOX] })
  })

  it('keep the level of a level row', () => {
    const cur: Op = { type: 'despeckle', level: 'large' }
    expect(areaOpOf(areaTargetOf(row(1, cur)), cur, [BOX])).toEqual({ type: 'despeckle', level: 'large', boxes: [BOX] })
  })

  it('record photo and seal box edits only when something changed', () => {
    expect(marksEditOp('photos', [], [])).toBeNull()
    expect(marksEditOp('seals', [], [BOX])).toEqual({ type: 'seal_boxes', remove: [BOX] })
  })

  it.each([
    { mode: 'crop' as const, s: { crop: false, boxes: 0, area: null }, want: false },
    { mode: 'crop' as const, s: { crop: true, boxes: 0, area: null }, want: true },
    { mode: 'erase' as const, s: { crop: false, boxes: 1, area: null }, want: true },
    { mode: 'area' as const, s: { crop: false, boxes: 1, area: { key: 1, type: 'adjust' as const, brightness: 0, contrast: 0 } }, want: false },
    { mode: 'area' as const, s: { crop: false, boxes: 1, area: { key: 1, type: 'sharpen' as const } }, want: true },
    { mode: 'photos' as const, s: { crop: false, boxes: 0, area: null }, want: true },
    { mode: null, s: { crop: true, boxes: 1, area: null }, want: false },
  ])('$mode is ready=$want', ({ mode, s, want }) => {
    expect(frameReady(mode, s)).toBe(want)
  })
})
