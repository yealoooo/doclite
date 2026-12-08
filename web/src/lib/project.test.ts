import { describe, expect, it } from 'vitest'

import { checkProjectCode, checkProjectName, checkScanDpi, formatScanHint, scanHintFromSettings } from './project'

const ok = (m: string) => m === ''

describe('project fields', () => {
  it.each([
    ['A1', true],
    ['1.a_b-c', true],
    ['.a', false],
    ['中文', false],
    ['a'.repeat(32), true],
    ['a'.repeat(33), false],
  ])('checkProjectCode %j', (v, valid) => {
    expect(ok(checkProjectCode(v))).toBe(valid)
  })

  it.each([
    ['档案 2024', true],
    ['  ', false],
    ['a/b', false],
    ['a.', false],
    ['a\u0001', false],
    ['𠀀'.repeat(100), true],
    ['a'.repeat(101), false],
  ])('checkProjectName %j follows folder-name rules', (v, valid) => {
    expect(ok(checkProjectName(v))).toBe(valid)
  })

  it.each([
    ['', true],
    [' 300 ', true],
    ['99', false],
    ['1201', false],
    ['300.5', false],
  ])('checkScanDpi %j', (v, valid) => {
    expect(ok(checkScanDpi(v))).toBe(valid)
  })
})

describe('scan hint', () => {
  it('reads valid values and drops unknown ones', () => {
    expect(scanHintFromSettings({ scan_hint: { color_mode: 'gray', dpi: 300, format: 'tiff' } })).toEqual({
      color_mode: 'gray',
      dpi: 300,
      format: 'tiff',
    })
    expect(scanHintFromSettings({ scan_hint: { color_mode: 'cmyk', dpi: 50, format: 'heic' } })).toEqual({
      color_mode: null,
      dpi: null,
      format: null,
    })
    expect(scanHintFromSettings({ scan_hint: [1] })).toEqual({ color_mode: null, dpi: null, format: null })
  })

  it('formats only the set parts', () => {
    expect(formatScanHint({ color_mode: 'color', dpi: 300, format: 'jpeg' })).toBe('彩色 · 300 dpi · JPEG')
    expect(formatScanHint({ color_mode: null, dpi: null, format: 'webp' })).toBe('WebP')
    expect(formatScanHint(null)).toBe('')
  })
})
