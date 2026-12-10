import { describe, expect, it } from 'vitest'

import { markCorners, toFull, toStage, wholeOf } from './stage-geometry'

// 预览 200×100，看到的图 2000×1000（放大 10 倍）。
const P = { width: 200, height: 100, output_width: 2000, output_height: 1000 }

describe('stage geometry', () => {
  it('maps a preview box to full pixels and back', () => {
    const full = toFull({ x: 10, y: 5, w: 20, h: 10 }, P)
    expect(full).toEqual({ x: 100, y: 50, w: 200, h: 100 })
    expect(toStage(full, P)).toEqual({ x: 10, y: 5, w: 20, h: 10 })
  })

  it.each([
    { name: 'past the right edge', r: { x: 190, y: 0, w: 50, h: 10 } },
    { name: 'before the top-left corner', r: { x: -5, y: -5, w: 10, h: 10 } },
    { name: 'too small', r: { x: 0, y: 0, w: 0.01, h: 0.01 } },
  ])('keeps a box $name inside the image and at least 1 pixel', ({ r }) => {
    const b = toFull(r, P)
    expect(b.x).toBeGreaterThanOrEqual(0)
    expect(b.y).toBeGreaterThanOrEqual(0)
    expect(b.w).toBeGreaterThanOrEqual(1)
    expect(b.h).toBeGreaterThanOrEqual(1)
    expect(b.x + b.w).toBeLessThanOrEqual(P.output_width)
    expect(b.y + b.h).toBeLessThanOrEqual(P.output_height)
  })

  it('turns a box mark into four preview corners', () => {
    const m = markCorners({ shape: 'box', removed: false, points: [[0, 0], [100, 50]] }, P)
    expect(m).toEqual({ shape: 'box', corners: [[0, 0], [10, 0], [10, 5], [0, 5]] })
  })

  it('keeps a polygon as a polygon', () => {
    const m = markCorners({ shape: 'polygon', removed: false, points: [[0, 0], [100, 0], [50, 50]] }, P)
    expect(m.shape).toBe('polygon')
    expect(m.corners).toHaveLength(3)
  })

  it('has no corners for a box that was cropped away', () => {
    expect(markCorners(null, P)).toEqual({ corners: null, shape: 'box' })
  })
})

describe('whole page frame', () => {
  it('maps boxes on the uncropped page with full_width and full_height', () => {
    const p = wholeOf({ width: 100, height: 200, output_width: 50, output_height: 50, full_width: 1000, full_height: 2000 })
    expect(toFull({ x: 10, y: 20, w: 50, h: 100 }, p)).toEqual({ x: 100, y: 200, w: 500, h: 1000 })
  })
})
