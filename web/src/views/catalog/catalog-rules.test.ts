import { describe, expect, it } from 'vitest'

import { MAX_ARCHIVE_FOLDERS } from '@/api/catalog'
import type { CatalogSettings } from '@/api/types'
import { parseArchiveNoTemplate } from '@/lib/catalog'

import { archiveTargetProblem, itemLabel, modifyingResealLabel, patchQuery, templateHint, templateLabel } from './catalog-rules'

describe('patchQuery', () => {
  it.each<{ name: string; query: Record<string, unknown>; patch: Record<string, string | null>; want: Record<string, string> }>([
    { name: 'keeps other keys', query: { folder: 'f', category: 'c' }, patch: { item: 'i' }, want: { folder: 'f', category: 'c', item: 'i' } },
    { name: 'removes null and empty values', query: { folder: 'f', category: 'c' }, patch: { folder: null, category: '' }, want: {} },
    { name: 'drops the item without a category', query: { category: 'c', item: 'i' }, patch: { category: null }, want: {} },
    { name: 'drops array values', query: { folder: ['a', 'b'], category: 'c' }, patch: {}, want: { category: 'c' } },
  ])('$name', ({ query, patch, want }) => {
    expect(patchQuery(query, patch)).toEqual(want)
  })
})

describe('archiveTargetProblem', () => {
  it.each([
    { name: 'a normal node', id: 'c', count: 1, level: null },
    { name: 'the root', id: 'root', count: 1, level: 'info' },
    { name: 'too many folders', id: 'c', count: MAX_ARCHIVE_FOLDERS + 1, level: 'error' },
    { name: 'exactly the maximum', id: 'c', count: MAX_ARCHIVE_FOLDERS, level: null },
  ])('$name', ({ id, count, level }) => {
    expect(archiveTargetProblem(id, 'root', count)?.level ?? null).toBe(level)
  })
})

describe('labels', () => {
  it.each([
    { node: '办公室', no: 3, want: '办公室 0003' },
    { node: null, no: 3, want: '第 0003 件' },
  ])('itemLabel($node, $no)', ({ node, no, want }) => {
    expect(itemLabel(node, no, 4)).toBe(want)
  })

  it.each([
    { names: ['文书', '办公室'], want: '办公室 0003' },
    { names: [], want: '第 3 件' },
  ])('modifyingResealLabel($names)', ({ names, want }) => {
    expect(modifyingResealLabel({ category_names: names, item_no: 3 }, 4)).toBe(want)
  })
})

describe('template label and hint', () => {
  const settings = (template: string, lockRequiresApproved = false) =>
    ({ archive_no_template: template, lock_requires_approved: lockRequiresApproved }) as CatalogSettings

  it('shows the raw template when it does not parse', () => {
    const s = settings('{bogus')
    const parsed = parseArchiveNoTemplate(s.archive_no_template)
    expect(parsed.ok).toBe(false)
    expect(templateLabel(s, parsed)).toBe('{bogus')
    expect(templateHint(s, parsed)).toBe('项目设置里的档号模板：{bogus')
  })

  it('describes a parsed template with an example and the lock rule', () => {
    const s = settings('{fonds}-{year}-{item_no:04}', true)
    const parsed = parseArchiveNoTemplate(s.archive_no_template)
    expect(parsed.ok).toBe(true)
    expect(templateLabel(s, parsed)).not.toBe(s.archive_no_template)
    const lines = templateHint(s, parsed).split('\n')
    expect(lines[0]).toMatch(/^档号规则：/)
    expect(lines[1]).toMatch(/^例如：/)
    expect(lines).toContain('件号 4 位，不足补 0')
    expect(lines.at(-1)).toBe('锁定要求全部页审核通过')
  })

  it('is empty without settings', () => {
    expect([templateLabel(null, null), templateHint(null, null)]).toEqual(['', ''])
  })
})
