import { describe, expect, it } from 'vitest'

import type { ProjectEvent } from '@/api/types'
import { collectCatalogEvents } from '@/lib/project-events'

import { type CatalogViewState, planCatalogRefresh } from './catalog-refresh'

const ev = (type: string, extra: Partial<ProjectEvent> = {}): ProjectEvent => ({ type, project_id: 'p', ...extra })

// 树：top ⊃ mid ⊃ leaf；other 是另一棵。
const PARENT: Record<string, string | undefined> = { mid: 'top', leaf: 'mid' }
function ancestorsOf(id: string): string[] {
  const out: string[] = []
  for (let cur = PARENT[id]; cur; cur = PARENT[cur]) out.unshift(cur)
  return out
}
function isUnder(id: string, root: string): boolean | null {
  if (!['top', 'mid', 'leaf', 'other'].includes(id) || !['top', 'mid', 'leaf', 'other'].includes(root)) return null
  return id === root || ancestorsOf(id).includes(root)
}

/** 打开着 leaf 节点的列表（两件：i1 来自 fa 有页，i2 来自 fb 没页），详情是 i1（页 f1，来源 fa）。 */
function view(over: Partial<CatalogViewState> = {}): CatalogViewState {
  return {
    category: 'leaf',
    item: 'i1',
    detail: { category_id: 'leaf', source_folder_id: 'fa', pages: [{ file_id: 'f1' }] },
    rows: [
      { id: 'i1', source_folder_id: 'fa', page_count: 1 },
      { id: 'i2', source_folder_id: 'fb', page_count: 0 },
    ],
    ancestorsOf,
    isUnder,
    ...over,
  }
}

const plan = (events: ProjectEvent[], over: Partial<CatalogViewState> = {}) =>
  planCatalogRefresh(collectCatalogEvents(events), view(over))

describe('planCatalogRefresh', () => {
  it.each([
    { name: 'items of the current category changed', events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: ['x'] })], list: 'reload' },
    { name: 'a listed item changed elsewhere', events: [ev('catalog.changed', { category_ids: ['other'], item_ids: ['i2'] })], list: 'reload' },
    { name: 'an ancestor subtree changed wholesale', events: [ev('catalog.changed', { category_ids: ['top'] })], list: 'reload' },
    { name: 'another category changed', events: [ev('catalog.changed', { category_ids: ['other'], item_ids: ['x'] })], list: null },
    { name: 'only the category itself changed', events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: [] })], list: null },
    { name: 'source folder of a listed item changed', events: [ev('folders.changed', { folder_ids: ['fb'] })], list: 'reload' },
    { name: 'unknown folders changed', events: [ev('folders.changed')], list: 'reload' },
    { name: 'unrelated folder changed', events: [ev('folders.changed', { folder_ids: ['fz'] })], list: null },
    { name: 'unknown files changed with paged items listed', events: [ev('files.changed', { folder_ids: ['fz'] })], list: 'reload' },
    { name: 'files in a listed source folder changed', events: [ev('files.changed', { file_ids: ['f9'], folder_ids: ['fa'] })], list: 'placements' },
    { name: 'files without folders changed', events: [ev('files.changed', { file_ids: ['f9'] })], list: 'placements' },
    { name: 'files in an unlisted folder changed', events: [ev('files.changed', { file_ids: ['f9'], folder_ids: ['fz'] })], list: null },
    { name: 'files only in a folder of a pageless item', events: [ev('files.changed', { file_ids: ['f9'], folder_ids: ['fb'] })], list: null },
  ])('list: $name → $list', ({ events, list }) => {
    expect(plan(events).list).toBe(list)
  })

  it('leaves the list alone when no category is open', () => {
    const p = plan([ev('catalog.changed', { category_ids: ['leaf'] }), ev('folders.changed'), ev('files.changed', { folder_ids: ['fa'] })], {
      category: null,
    })
    expect(p.list).toBe(null)
  })

  it.each([
    { name: 'an ancestor of its category changed', events: [ev('catalog.changed', { category_ids: ['mid'], item_ids: ['x'] })], forPath: true, detail: false },
    { name: 'its category itself changed', events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: [] })], forPath: true, detail: false },
    { name: 'the open item changed', events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: ['i1'] })], forPath: false, detail: true },
    { name: 'a page of the open item changed', events: [ev('files.changed', { file_ids: ['f1'], folder_ids: ['fa'] })], forPath: false, detail: true },
    { name: 'unknown files changed', events: [ev('files.changed', { folder_ids: ['fz'] })], forPath: false, detail: true },
    { name: 'its source folder changed', events: [ev('folders.changed', { folder_ids: ['fa'] })], forPath: false, detail: true },
    { name: 'another file changed', events: [ev('files.changed', { file_ids: ['f9'], folder_ids: ['fa'] })], forPath: false, detail: false },
    { name: 'another item changed', events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: ['i2'] })], forPath: false, detail: false },
    {
      name: 'both its path and its content changed (path refresh covers it)',
      events: [ev('catalog.changed', { category_ids: ['leaf'], item_ids: [] }), ev('catalog.changed', { category_ids: ['leaf'], item_ids: ['i1'] })],
      forPath: true,
      detail: false,
    },
  ])('detail: $name', ({ events, forPath, detail }) => {
    const p = plan(events)
    expect([p.detailForPath, p.detail]).toEqual([forPath, detail])
  })

  it('refreshes the detail when the current category sits in a changed subtree', () => {
    const p = plan([ev('catalog.changed', { category_ids: ['top'] })], { detail: { category_id: 'other', source_folder_id: 'fa', pages: [] } })
    expect(p.detail).toBe(true)
  })

  it('ignores the detail when no item is open', () => {
    const p = plan([ev('catalog.changed', { category_ids: ['leaf'], item_ids: [] }), ev('files.changed', { file_ids: ['f1'] })], { item: null })
    expect([p.detailForPath, p.detail]).toEqual([false, false])
  })

  it.each([
    { name: 'catalog', events: [ev('catalog.changed', { category_ids: ['other'], item_ids: [] })], tree: true, modifying: true },
    { name: 'folders', events: [ev('folders.changed', { folder_ids: ['fz'] })], tree: false, modifying: true },
    { name: 'files', events: [ev('files.changed', { file_ids: ['f9'], folder_ids: ['fz'] })], tree: false, modifying: false },
  ])('tree and modifying after $name events', ({ events, tree, modifying }) => {
    const p = plan(events)
    expect([p.tree, p.modifying]).toEqual([tree, modifying])
  })

  it.each([
    { name: 'no folder or file events', events: [ev('catalog.changed', { category_ids: ['x'] })], folders: undefined, files: undefined },
    { name: 'known folders', events: [ev('folders.changed', { folder_ids: ['a'] }), ev('files.changed', { file_ids: ['f'], folder_ids: ['b'] })], folders: ['a'], files: ['b'] },
    { name: 'unknown folders', events: [ev('folders.changed'), ev('files.changed', { file_ids: ['f'] })], folders: null, files: null },
  ])('pane: $name', ({ events, folders, files }) => {
    const p = plan(events)
    const list = (s: Set<string> | null | undefined) => (s ? [...s] : s)
    expect(list(p.paneFolders)).toEqual(folders)
    expect(list(p.paneFiles)).toEqual(files)
  })
})
