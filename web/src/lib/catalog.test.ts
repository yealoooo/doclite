import { describe, expect, it } from 'vitest'

import type { ItemFieldDef } from '@/api/types'

import {
  checkCategoryCode,
  checkFieldValue,
  DEFAULT_ARCHIVE_NO_TEMPLATE,
  DEFAULT_TEXT_MAX_LENGTH,
  describeArchiveNoTemplate,
  isValidDateValue,
  itemNoWidthFrom,
  normalizeItemFields,
  parseArchiveNoTemplate,
  type ParsedTemplate,
  renderArchiveNo,
} from './catalog'

function parsed(src: string): ParsedTemplate {
  const r = parseArchiveNoTemplate(src)
  if (!r.ok) throw new Error(r.error)
  return r.template
}

describe('parseArchiveNoTemplate', () => {
  it('parses the default template', () => {
    const t = parsed(DEFAULT_ARCHIVE_NO_TEMPLATE)
    expect(t.types).toEqual(['fonds', 'category', 'year', 'retention', 'org'])
    expect(t.itemNoWidth).toBe(4)
    expect(t.separators).toEqual(['-', '·'])
    expect(describeArchiveNoTemplate(t)).toBe('全宗-门类·年度-保管期限-机构-件号')
  })

  it.each([
    ['{item_no}', 0],
    ['{item_no:01}', 1],
    ['{item_no:010}', 10],
  ])('item_no width %s → %i', (src, width) => {
    expect(parsed(src).itemNoWidth).toBe(width)
  })

  it.each([
    ['empty', ''],
    ['too long', 'x'.repeat(200) + '{item_no}'],
    ['no item_no', '{fonds}-x'],
    ['two item_no', '{item_no}-{item_no}'],
    ['bad width 004', '{item_no:004}'],
    ['bad width 00', '{item_no:00}'],
    ['width over 10', '{item_no:011}'],
    ['format on a category', '{fonds:04}-{item_no}'],
    ['unknown placeholder', '{foo}-{item_no}'],
    ['duplicate category', '{fonds}-{fonds}-{item_no}'],
    ['adjacent placeholders', '{fonds}{item_no}'],
    ['only alnum between placeholders', '{fonds}a1{item_no}'],
    ['unclosed brace', '{fonds-{item_no}'],
    ['stray close brace', 'a}{item_no}'],
    ['whitespace in literal', 'a b-{item_no}'],
    ['file name char', 'a/b-{item_no}'],
  ])('rejects %s', (_name, src) => {
    const r = parseArchiveNoTemplate(src)
    expect(r.ok).toBe(false)
    if (!r.ok) expect(r.error).toMatch(/^档号模板不对：/)
  })

  it('counts length in code points, not UTF-16 units', () => {
    // 𠀀 是一个码点、两个 UTF-16 单元：190 个加 {item_no}（9 个）= 199 个字符，不超过 200。
    expect(parseArchiveNoTemplate('𠀀'.repeat(190) + '{item_no}').ok).toBe(true)
  })

  it('quotes the fragment like the server does in unclosed-brace errors', () => {
    const r = parseArchiveNoTemplate('{item_no}-{fonds')
    expect(r.ok ? '' : r.error).toContain('"{fonds" 里的 { 没有对应的 }')
  })
})

describe('renderArchiveNo', () => {
  const t = parsed('{fonds}-{year}-{item_no:04}')

  it('fills codes and zero-pads the item number', () => {
    expect(renderArchiveNo(t, { fonds: 'A1', year: '2024' }, 7)).toEqual({ value: 'A1-2024-0007', missing: [] })
  })

  it('keeps all digits when the number is wider than the padding', () => {
    expect(renderArchiveNo(t, { fonds: 'A1', year: '2024' }, 123456).value).toBe('A1-2024-123456')
  })

  it('returns null and the missing levels when a code is absent', () => {
    expect(renderArchiveNo(t, { fonds: 'A1' }, 1)).toEqual({ value: null, missing: ['year'] })
  })
})

describe('itemNoWidthFrom', () => {
  it.each([
    ['A-2024-0007', 7, 4],
    ['A-2024-7', 7, 1],
    ['A-2024-0008', 7, 0],
    ['A-2024-x', 7, 0],
    [null, 7, 0],
  ] as const)('%s / %i → %i', (no, itemNo, width) => {
    expect(itemNoWidthFrom(no, itemNo)).toBe(width)
  })
})

describe('isValidDateValue', () => {
  it.each([
    ['2024', true],
    ['2024-02', true],
    ['2024-02-29', true],
    ['2023-02-29', false],
    ['1900-02-29', false],
    ['2000-02-29', true],
    ['0000', false],
    ['2024-13', false],
    ['2024-04-31', false],
    ['2024-1-1', false],
    ['2024/01/01', false],
  ])('%s → %s', (v, ok) => {
    expect(isValidDateValue(v)).toBe(ok)
  })
})

describe('checkFieldValue', () => {
  const def = (d: Partial<ItemFieldDef>): ItemFieldDef => ({
    key: 'k',
    label: '责任者',
    type: 'text',
    required: false,
    options: [],
    max_length: null,
    default: null,
    ...d,
  })

  it.each([
    ['text within limit', def({ max_length: 3 }), '𠀀𠀀𠀀', true],
    ['text over limit (code points)', def({ max_length: 2 }), '𠀀𠀀𠀀', false],
    ['text default limit', def({}), 'x'.repeat(DEFAULT_TEXT_MAX_LENGTH + 1), false],
    ['text with newline and tab', def({}), 'a\nb\tc\r', true],
    ['text with control char', def({}), 'a\u0001', false],
    ['date ok', def({ type: 'date' }), '2024-05', true],
    ['date bad', def({ type: 'date' }), '2024-5', false],
    ['enum option', def({ type: 'enum', options: ['甲', '乙'] }), '乙', true],
    ['enum other', def({ type: 'enum', options: ['甲', '乙'] }), '丙', false],
  ])('%s', (_name, d, v, ok) => {
    const why = checkFieldValue(d, v)
    if (ok) expect(why).toBeNull()
    else expect(why).toMatch(/^责任者/)
  })

  it('lists at most 10 enum options and says how many there are', () => {
    const options = Array.from({ length: 12 }, (_, i) => `o${i}`)
    const why = checkFieldValue(def({ type: 'enum', options }), 'x')!
    expect(why).toContain('o9')
    expect(why).not.toContain('o10')
    expect(why).toContain('等 12 项')
  })
})

describe('normalizeItemFields', () => {
  it('returns [] for non-arrays', () => {
    expect(normalizeItemFields(null)).toEqual([])
    expect(normalizeItemFields({})).toEqual([])
  })

  it('skips malformed entries and fills defaults', () => {
    const out = normalizeItemFields([
      null,
      'x',
      { key: ' ', label: 'a', type: 'text' },
      { key: 'a', label: 'A', type: 'number' },
      { key: 't', label: 'T', type: 'text' },
      { key: 'u', label: 'U', type: 'text', max_length: 20, required: true, default: 'd' },
      { key: 'big', label: 'B', type: 'text', max_length: 999999 },
      { key: 'd', label: 'D', type: 'date', max_length: 20, options: ['x'] },
      { key: 'e', label: 'E', type: 'enum', options: ['甲', 1, '乙'] },
    ])
    expect(out.map((f) => f.key)).toEqual(['t', 'u', 'big', 'd', 'e'])
    const [t, u, big, d, e] = out
    expect(t).toMatchObject({ required: false, options: [], max_length: DEFAULT_TEXT_MAX_LENGTH, default: null })
    expect(u).toMatchObject({ required: true, max_length: 20, default: 'd' })
    expect(big!.max_length).toBe(DEFAULT_TEXT_MAX_LENGTH)
    expect(d).toMatchObject({ options: [], max_length: null })
    expect(e!.options).toEqual(['甲', '乙'])
  })
})

describe('checkCategoryCode', () => {
  const rules = { category_code_max_chars: 4, category_code_forbidden_chars: ['-', '{', '}'] }
  it.each([
    ['A1', true],
    ['𠀀𠀀𠀀𠀀', true],
    ['', false],
    ['ABCDE', false],
    ['A B', false],
    ['A-1', false],
  ])('%s → %s', (code, ok) => {
    expect(checkCategoryCode(code, rules) === null).toBe(ok)
  })

  it('names each forbidden char once', () => {
    expect(checkCategoryCode('-{-', rules)).toContain('- {（')
  })
})
