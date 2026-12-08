import { describe, expect, it } from 'vitest'

import type { ProjectEvent } from '@/api/types'

import {
  collectCatalogEvents,
  collectEvents,
  knownFileFolders,
  knownStructureFolders,
  RESYNC,
  touchedFolders,
} from './project-events'

const ev = (type: string, extra: Partial<ProjectEvent> = {}): ProjectEvent => ({ type, project_id: 'p', ...extra })

describe('collectEvents', () => {
  it('merges file and folder ids across events', () => {
    const c = collectEvents([
      ev('files.changed', { file_ids: ['f1'], folder_ids: ['a'] }),
      ev('files.changed', { file_ids: ['f2', 'f1'], folder_ids: ['b'] }),
      ev('folders.changed', { folder_ids: ['c'] }),
    ])
    expect([...c.files]).toEqual(['f1', 'f2'])
    expect([...touchedFolders(c)]).toEqual(['a', 'b', 'c'])
    expect([...c.structureFolders]).toEqual(['c'])
    expect(c.structure).toBe(true)
    expect([c.full, c.catalog, c.filesWithoutFolders]).toEqual([false, false, false])
    expect(c.folderOnly.size).toBe(0)
  })

  it('keeps folders of oversized file events (no file_ids) apart', () => {
    const c = collectEvents([ev('files.changed', { folder_ids: ['a'] }), ev('files.changed', { file_ids: [], folder_ids: ['b'] })])
    expect([...c.folderOnly]).toEqual(['a', 'b'])
    expect(c.files.size).toBe(0)
  })

  it.each([
    { name: 'resync', events: [RESYNC], key: 'full' },
    { name: 'catalog', events: [ev('catalog.changed', { category_ids: ['x'] })], key: 'catalog' },
    { name: 'files without folders', events: [ev('files.changed', { file_ids: ['f'] })], key: 'filesWithoutFolders' },
    { name: 'files without ids', events: [ev('files.changed', { folder_ids: ['a'] })], key: 'filesWithoutIds' },
    { name: 'folders without ids', events: [ev('folders.changed')], key: 'structure' },
    { name: 'folders event without folder ids', events: [ev('folders.changed', { folder_ids: [] })], key: 'structureWithoutFolders' },
  ] as const)('flags $name', ({ events, key }) => {
    expect(collectEvents(events)[key]).toBe(true)
  })

  it('ignores unrelated events', () => {
    const c = collectEvents([ev('export.changed', { task_ids: ['t'], folder_ids: ['a'] })])
    expect(touchedFolders(c).size).toBe(0)
    expect([c.full, c.structure, c.catalog]).toEqual([false, false, false])
  })
})

describe('known folders', () => {
  it.each([
    { name: 'all events name folders', events: [ev('files.changed', { file_ids: ['f'], folder_ids: ['a'] })], files: ['a'] },
    { name: 'one event without folders', events: [ev('files.changed', { folder_ids: ['a'] }), ev('files.changed', { file_ids: ['f'] })], files: null },
  ])('files: $name', ({ events, files }) => {
    const got = knownFileFolders(collectEvents(events))
    expect(got && [...got]).toEqual(files)
  })

  it.each([
    { name: 'all events name folders', events: [ev('folders.changed', { folder_ids: ['a'] })], folders: ['a'] },
    { name: 'one event without folders', events: [ev('folders.changed', { folder_ids: ['a'] }), ev('folders.changed')], folders: null },
  ])('structure: $name', ({ events, folders }) => {
    const got = knownStructureFolders(collectEvents(events))
    expect(got && [...got]).toEqual(folders)
  })
})

describe('collectCatalogEvents', () => {
  const sorted = (s: Set<string>) => [...s].sort()

  it.each([
    {
      name: 'item ids name the changed items and their categories',
      event: ev('catalog.changed', { category_ids: ['c1'], item_ids: ['i1', 'i2'] }),
      want: { categories: ['c1'], itemCategories: ['c1'], items: ['i1', 'i2'], subtrees: [], structureCategories: [] },
    },
    {
      name: 'empty item ids mean only the categories changed',
      event: ev('catalog.changed', { category_ids: ['c1'], item_ids: [] }),
      want: { categories: ['c1'], itemCategories: [], items: [], subtrees: [], structureCategories: ['c1'] },
    },
    {
      name: 'missing item ids make the categories subtree roots',
      event: ev('catalog.changed', { category_ids: ['c1'] }),
      want: { categories: ['c1'], itemCategories: [], items: [], subtrees: ['c1'], structureCategories: ['c1'] },
    },
    {
      name: 'missing category ids still flag catalog',
      event: ev('catalog.changed', { item_ids: ['i1'] }),
      want: { categories: [], itemCategories: [], items: ['i1'], subtrees: [], structureCategories: [] },
    },
  ])('$name', ({ event, want }) => {
    const c = collectCatalogEvents([event])
    expect(c.catalog).toBe(true)
    expect({
      categories: sorted(c.categories),
      itemCategories: sorted(c.itemCategories),
      items: sorted(c.items),
      subtrees: sorted(c.subtrees),
      structureCategories: sorted(c.structureCategories),
    }).toEqual(want)
  })

  it('merges catalog events with the project changes of the same batch', () => {
    const c = collectCatalogEvents([
      ev('catalog.changed', { category_ids: ['c1'], item_ids: ['i1'] }),
      ev('catalog.changed', { category_ids: ['c2'] }),
      ev('files.changed', { file_ids: ['f1'], folder_ids: ['a'] }),
      ev('folders.changed', { folder_ids: ['b'] }),
    ])
    expect(sorted(c.categories)).toEqual(['c1', 'c2'])
    expect([...c.items]).toEqual(['i1'])
    expect([...c.subtrees]).toEqual(['c2'])
    expect([...c.files]).toEqual(['f1'])
    expect(c.structure).toBe(true)
    expect(c.full).toBe(false)
  })

  it('flags resync like collectEvents', () => {
    expect(collectCatalogEvents([RESYNC]).full).toBe(true)
  })
})
