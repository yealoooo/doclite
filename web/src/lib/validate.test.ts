import { describe, expect, it } from 'vitest'

import {
  checkDescription,
  checkDisplayName,
  checkEntryName,
  checkPassword,
  checkRemark,
  checkRoleCode,
  checkUsername,
  isWindowsReservedName,
} from './validate'

const ok = (msg: string) => msg === ''

describe('user and role fields', () => {
  it.each([
    ['plain', 'zhang', true],
    ['trimmed', '  zhang ', true],
    ['blank', '   ', false],
    ['inner space', 'zh ang', false],
    ['control char', 'zh\u0007', false],
    ['64 astral chars', '𠀀'.repeat(64), true],
    ['65 chars', 'a'.repeat(65), false],
  ])('checkUsername: %s', (_n, v, valid) => {
    expect(ok(checkUsername(v))).toBe(valid)
  })

  it('display name allows inner spaces but not control chars', () => {
    expect(ok(checkDisplayName('张 三'))).toBe(true)
    expect(ok(checkDisplayName('张\u0000'))).toBe(false)
  })

  it.each([
    ['12345', false],
    ['123456', true],
    ['      ', true],
    ['x'.repeat(128), true],
    ['x'.repeat(129), false],
  ])('checkPassword %j keeps whitespace as-is', (v, valid) => {
    expect(ok(checkPassword(v))).toBe(valid)
  })

  it.each([
    ['scanner_2', true],
    ['2scan', false],
    ['Scan', false],
    ['a'.repeat(32), true],
    ['a'.repeat(33), false],
  ])('checkRoleCode %s', (v, valid) => {
    expect(ok(checkRoleCode(v))).toBe(valid)
  })

  it('description counts trimmed code points', () => {
    expect(ok(checkDescription(` ${'𠀀'.repeat(500)} `))).toBe(true)
    expect(ok(checkDescription('a'.repeat(501)))).toBe(false)
  })
})

describe('entry names', () => {
  it.each([
    ['CON', true],
    ['con.txt', true],
    ['Com1.tar.gz', true],
    ['LPT9 ', true],
    ['aux .txt', true],
    ['COM0', false],
    ['console', false],
    ['NUL_x', false],
  ])('isWindowsReservedName(%j) → %s', (name, reserved) => {
    expect(isWindowsReservedName(name)).toBe(reserved)
  })

  it.each([
    ['page-001.tif', true],
    ['', false],
    ['.', false],
    ['..', false],
    ['a/b', false],
    ['a"b', false],
    ['a\tb', false],
    [' a', false],
    ['a ', false],
    ['a.', false],
    ['nul.jpg', false],
    ['𠀀'.repeat(255), true],
    ['a'.repeat(256), false],
  ])('checkEntryName(%j) valid=%s', (name, valid) => {
    expect(ok(checkEntryName(name, 'file'))).toBe(valid)
  })

  it('names the kind in the message', () => {
    expect(checkEntryName('', 'folder')).toContain('文件夹名')
    expect(checkEntryName('', 'file')).toContain('文件名')
  })

  it('reports the first forbidden char', () => {
    expect(checkEntryName('a*b?', 'file')).toMatch(/^文件名不能包含 \*/)
  })
})

describe('checkRemark', () => {
  it.each([
    ['multi-line remark', '第一行\r\n第二行\t', true],
    ['control char', 'a\u0001', false],
    ['500 chars after trim', ` ${'a'.repeat(500)}\n`, true],
    ['501 chars', 'a'.repeat(501), false],
  ])('%s', (_n, v, valid) => {
    expect(ok(checkRemark(v))).toBe(valid)
  })
})
