import { describe, expect, it } from 'vitest'

import {
  type DraftField,
  draftFromSettings,
  draftSignature,
  fieldIndexOfError,
  fieldProblems,
  fieldToSetting,
  newField,
  settingsWithDraft,
} from './catalog-draft'

const field = (f: Partial<DraftField>): DraftField => ({ ...newField(), key: 'k', label: 'L', ...f })

describe('catalog draft round trip', () => {
  const settings = {
    other: { keep: true },
    archive_no: { template: '{fonds}-{item_no}', extra: 1 },
    catalog: { lock_requires_approved: false, extra: 2 },
    item_fields: [
      { key: 'author', label: '责任者', type: 'text', max_length: 50 },
      { key: 'kind', label: '类型', type: 'enum', options: ['甲', '乙'], default: '甲' },
      { bad: true },
    ],
  }

  it('reads fields and counts the unreadable ones', () => {
    const d = draftFromSettings(settings)
    expect(d.template).toBe('{fonds}-{item_no}')
    expect(d.lockRequiresApproved).toBe(false)
    expect(d.skippedFields).toBe(1)
    expect(d.fields.map((f) => [f.key, f.maxLength, f.optionsText, f.defaultValue])).toEqual([
      ['author', '50', '', ''],
      ['kind', '', '甲\n乙', '甲'],
    ])
  })

  it('defaults lock_requires_approved to true', () => {
    expect(draftFromSettings({}).lockRequiresApproved).toBe(true)
  })

  it('writes back only its three keys and keeps the rest', () => {
    const d = draftFromSettings(settings)
    d.template = '{year}-{item_no}'
    const out = settingsWithDraft(settings, d)
    expect(out.other).toEqual({ keep: true })
    expect(out.archive_no).toEqual({ template: '{year}-{item_no}', extra: 1 })
    expect(out.catalog).toEqual({ lock_requires_approved: false, extra: 2 })
    expect((out.item_fields as unknown[]).length).toBe(2)
  })

  it('signature ignores ui-only state and sees real edits', () => {
    const a = draftFromSettings(settings)
    const b = draftFromSettings(settings)
    expect(draftSignature(a)).toBe(draftSignature(b))
    b.fields[0]!.label = '作者'
    expect(draftSignature(a)).not.toBe(draftSignature(b))
  })
})

describe('fieldToSetting', () => {
  it.each([
    ['blank max length → null', field({ maxLength: ' ' }), null],
    ['numeric max length', field({ maxLength: '20' }), 20],
    ['non-integer passed through for the server to reject', field({ maxLength: '2.5' }), '2.5'],
    ['non-text has no max length', field({ type: 'date', maxLength: '20' }), null],
  ])('%s', (_n, f, ml) => {
    expect(fieldToSetting(f).max_length).toBe(ml)
  })

  it('trims enum options and drops blank lines; keeps text defaults verbatim', () => {
    expect(fieldToSetting(field({ type: 'enum', optionsText: ' 甲 \n\n乙', defaultValue: ' 甲 ' }))).toMatchObject({ options: ['甲', '乙'], default: '甲' })
    expect(fieldToSetting(field({ defaultValue: ' x ' })).default).toBe(' x ')
  })
})

describe('fieldProblems', () => {
  it.each<[string, Partial<DraftField>, RegExp | null]>([
    ['valid text', {}, null],
    ['empty key', { key: ' ' }, /key 不能为空/],
    ['title key', { key: 'title' }, /title/],
    ['empty label', { label: '' }, /名称不能为空/],
    ['enum without options', { type: 'enum', optionsText: '\n' }, /至少要有一个/],
    ['duplicate option', { type: 'enum', optionsText: '甲\n 甲' }, /选项「甲」重复/],
    ['option whitespace note', { type: 'enum', optionsText: ' 甲' }, /首尾的空白/],
    ['bad max length', { maxLength: '0' }, /最大长度/],
    ['default too long', { maxLength: '2', defaultValue: 'abc' }, /默认值最长/],
    ['bad date default', { type: 'date', defaultValue: '2024-13' }, /合法的日期/],
    ['enum default not an option', { type: 'enum', optionsText: '甲', defaultValue: '乙' }, /不在选项里/],
  ])('%s', (_n, f, want) => {
    const out = fieldProblems(field(f), [])
    if (want === null) expect(out).toEqual([])
    else expect(out.join('；')).toMatch(want)
  })

  it('flags a duplicate key against the other rows', () => {
    const a = field({ key: 'x' })
    const b = field({ key: ' x ' })
    expect(fieldProblems(a, [a, b])).toEqual(['key「x」重复'])
  })

  it('finds the field index in server messages', () => {
    expect(fieldIndexOfError('settings 不对：item_fields[2].key 重复')).toBe(2)
    expect(fieldIndexOfError('settings 不对：模板')).toBeNull()
  })
})
