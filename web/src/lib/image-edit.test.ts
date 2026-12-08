import { describe, expect, it } from 'vitest'

import {
  angleText,
  changesGeometry,
  editShellErrorText,
  isAreaOp,
  isManualOp,
  nothingText,
  type Op,
  opLabel,
  signedText,
} from '@/lib/image-edit'

const box = { x: 0, y: 0, w: 1, h: 1 }

describe('op predicates', () => {
  it.each<[string, Op, { area: boolean; manual: boolean; geometry: boolean }]>([
    ['whole-page despeckle', { type: 'despeckle', level: 'medium' }, { area: false, manual: false, geometry: false }],
    ['boxed despeckle', { type: 'despeckle', level: 'medium', boxes: [box] }, { area: true, manual: true, geometry: false }],
    ['boxed adjust', { type: 'adjust', brightness: 1, contrast: 0, boxes: [box] }, { area: true, manual: true, geometry: false }],
    ['whiten never boxed', { type: 'whiten', level: 'small' }, { area: false, manual: false, geometry: false }],
    ['erase', { type: 'erase', boxes: [box] }, { area: false, manual: true, geometry: false }],
    ['photo boxes', { type: 'photo_boxes', add: [box] }, { area: false, manual: true, geometry: false }],
    ['hand angle', { type: 'deskew_by', angle: 2 }, { area: false, manual: true, geometry: true }],
    ['crop cut', { type: 'crop', mode: 'cut', ...box }, { area: false, manual: true, geometry: true }],
    ['crop fill', { type: 'crop', mode: 'fill', ...box }, { area: false, manual: true, geometry: false }],
    ['auto crop fill', { type: 'crop_auto', mode: 'fill' }, { area: false, manual: false, geometry: false }],
    ['dewarp', { type: 'dewarp' }, { area: false, manual: false, geometry: true }],
  ])('%s', (_n, op, want) => {
    expect({ area: isAreaOp(op), manual: isManualOp(op), geometry: changesGeometry(op) }).toEqual(want)
  })
})

describe('labels', () => {
  it.each<[Op, string]>([
    [{ type: 'rotate', by: 90 }, '右转'],
    [{ type: 'rotate', by: 270 }, '左转'],
    [{ type: 'adjust', brightness: 10, contrast: 0 }, '亮度'],
    [{ type: 'adjust', brightness: 0, contrast: 10 }, '对比度'],
    [{ type: 'adjust', brightness: 10, contrast: 10 }, '亮度'],
    [{ type: 'adjust', brightness: 0, contrast: 10, boxes: [box] }, '亮度对比度'],
    [{ type: 'seal_boxes' }, '章框'],
  ])('opLabel %j → %s', (op, label) => {
    expect(opLabel(op)).toBe(label)
  })

  it('nothingText tells "already fine" from "cannot detect"', () => {
    expect(nothingText('orient', 0)).not.toBe(nothingText('orient', null))
    expect(nothingText('deskew', 0)).not.toBe(nothingText('deskew', null))
    expect(nothingText('grayscale', null)).toBe('没有可做的')
  })

  it.each([
    [-3.25, '−3.3°'],
    [2, '2°'],
    [0.04, '0°'],
  ])('angleText(%d) → %s', (a, t) => {
    expect(angleText(a)).toBe(t)
  })

  it('signedText uses a real minus sign', () => {
    expect([signedText(20), signedText(-10), signedText(0)]).toEqual(['+20', '−10', '0'])
  })

  it('editShellErrorText maps codes and falls back to the message', () => {
    expect(editShellErrorText({ kind: 'internal', message: 'x', code: 'busy' })).toContain('正在保存另一页')
    expect(editShellErrorText({ kind: 'internal', message: '原话' })).toBe('原话')
    expect(editShellErrorText(new Error('e'))).toBe('e')
  })
})
