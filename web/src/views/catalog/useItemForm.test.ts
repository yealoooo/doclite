import { describe, expect, it } from 'vitest'
import { ref } from 'vue'

import type { ArchiveItem, ItemFieldDef } from '@/api/types'
import { TITLE_KEY } from '@/lib/catalog'

import { useItemForm } from './useItemForm'

const def = (key: string, over: Partial<ItemFieldDef> = {}) =>
  ({ key, label: key.toUpperCase(), type: 'text', required: false, options: [], max_length: null, default: null, ...over }) as ItemFieldDef
const item = (over: Partial<ArchiveItem> = {}) =>
  ({ id: 'i', row_version: 1, status: 'draft', title: 'T', extra_fields: { a: 'x', old: 'gone' }, ...over }) as ArchiveItem

function setup(defs = [def('a'), def('b', { required: true })]) {
  const locked = ref(false)
  const form = useItemForm(() => defs, () => locked.value)
  form.reset(item())
  return { form, locked }
}

describe('useItemForm', () => {
  it('loads stored values, including fields no longer in the settings', () => {
    const { form } = setup()
    expect({ ...form.values }).toEqual({ a: 'x', b: '', old: 'gone' })
    expect(form.orphanKeys.value).toEqual(['old'])
    expect(form.dirty.value).toBe(false)
  })

  it('submits only changed fields, clearing empty ones and cleared orphans', () => {
    const { form } = setup()
    form.onField('a', '  ')
    form.onField('b', ' y ')
    form.clearOrphan('old')
    expect(form.changedExtra.value).toEqual({ a: null, b: 'y', old: null })
    form.keepOrphan('old')
    expect('old' in form.changedExtra.value).toBe(false)
  })

  it('is not dirty while locked', () => {
    const { form, locked } = setup()
    form.title.value = 'changed'
    expect(form.dirty.value).toBe(true)
    locked.value = true
    expect([form.dirty.value, form.hasEdits.value]).toEqual([false, true])
  })

  it('lists missing required fields and clears an error when the field is edited', () => {
    const { form } = setup()
    form.title.value = ' '
    const missing = form.missingRequired()
    expect(Object.keys(missing).sort()).toEqual(['b', TITLE_KEY])
    form.errors.value = missing
    form.onField('b', 'v')
    expect(Object.keys(form.errors.value)).toEqual([TITLE_KEY])
  })

  it('validates only changed fields', () => {
    const { form } = setup([def('a', { max_length: 2 })])
    expect(form.validateChanged()).toEqual({})
    form.onField('a', 'toolong')
    expect(Object.keys(form.validateChanged())).toEqual(['a'])
  })

  it('keeps the first server error per field', () => {
    const { form } = setup()
    form.setFieldErrors([
      { key: 'a', message: 'first' },
      { key: 'a', message: 'second' },
    ])
    expect(form.errors.value).toEqual({ a: 'first' })
  })

  describe('mergeLatest', () => {
    it.each([
      { name: 'untouched field takes the new value', mine: {}, theirs: { a: 'theirs' }, wantA: 'theirs', conflict: [] },
      { name: 'my change is kept', mine: { a: 'mine' }, theirs: {}, wantA: 'mine', conflict: [] },
      { name: 'both changed is flagged', mine: { a: 'mine' }, theirs: { a: 'theirs' }, wantA: 'mine', conflict: ['a'] },
      { name: 'both made the same change', mine: { a: 'same' }, theirs: { a: 'same' }, wantA: 'same', conflict: [] },
    ])('$name', ({ mine, theirs, wantA, conflict }) => {
      const { form } = setup()
      for (const [k, v] of Object.entries(mine)) form.onField(k, v)
      const note = form.mergeLatest(item({ row_version: 2, extra_fields: { a: 'x', old: 'gone', ...theirs } }))
      expect(form.values.a).toBe(wantA)
      expect(Object.keys(form.theirs.value)).toEqual(conflict)
      expect(form.base.value?.row_version).toBe(2)
      expect(note).toContain('第 2 版')
    })

    it('keeps my title and flags a title both sides changed', () => {
      const { form } = setup()
      form.title.value = 'mine'
      const note = form.mergeLatest(item({ row_version: 2, title: 'theirs' }))
      expect(form.title.value).toBe('mine')
      expect(form.theirs.value).toEqual({ [TITLE_KEY]: 'theirs' })
      expect(note).toContain('题名')
    })

    it('keeps a cleared orphan only while it is still stored', () => {
      const { form } = setup()
      form.clearOrphan('old')
      form.mergeLatest(item({ row_version: 2 }))
      expect([...form.cleared.value]).toEqual(['old'])
      form.mergeLatest(item({ row_version: 3, extra_fields: { a: 'x' } }))
      expect([...form.cleared.value]).toEqual([])
    })
  })
})
