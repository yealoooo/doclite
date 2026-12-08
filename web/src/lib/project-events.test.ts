import { describe, expect, it } from 'vitest'

import type { ProjectEvent } from '@/api/types'

import { collectEvents, RESYNC, touchedFolders } from './project-events'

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
    { name: 'folders without ids', events: [ev('folders.changed')], key: 'structure' },
  ] as const)('flags $name', ({ events, key }) => {
    expect(collectEvents(events)[key]).toBe(true)
  })

  it('ignores unrelated events', () => {
    const c = collectEvents([ev('export.changed', { task_ids: ['t'], folder_ids: ['a'] })])
    expect(touchedFolders(c).size).toBe(0)
    expect([c.full, c.structure, c.catalog]).toEqual([false, false, false])
  })
})
