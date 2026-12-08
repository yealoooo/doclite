import { describe, expect, it } from 'vitest'
import { computed, shallowRef } from 'vue'

import type { MyReviewItem, ProjectEvent } from '@/api/types'
import { collectEvents, RESYNC } from '@/lib/project-events'

import { applyReviewEvents, goneText } from './review-events'
import { REFRESH_FILES_MAX } from './useMyReviews'

const ev = (type: string, extra: Partial<ProjectEvent> = {}): ProjectEvent => ({ type, project_id: 'p', ...extra })
const item = (id: string, folder = 'a', status: MyReviewItem['status'] = 'open') =>
  ({ file_id: id, folder_id: folder, file_name: `${id}.jpg`, status }) as MyReviewItem

/** 假的列表和页面：记下做了什么。refreshFiles 把 removes 里的从列表拿掉，返回 need。 */
function setup(rows: MyReviewItem[], opts: { current?: string | null; removes?: string[]; need?: string | null } = {}) {
  const log: string[] = []
  const items = shallowRef(rows)
  const indexOf = computed(() => new Map(items.value.map((it, i) => [it.file_id, i])))
  const deps = {
    list: {
      items,
      indexOf,
      get: (id: string) => items.value[indexOf.value.get(id) ?? -1],
      async reload() {
        log.push('reload')
      },
      async refreshFiles(ids: string[]) {
        log.push(`refresh:${ids.join(',')}`)
        items.value = items.value.filter((it) => !opts.removes?.includes(it.file_id))
        return opts.need ?? null
      },
      checkCounts: () => log.push('checkCounts'),
    },
    invalidate: (ids?: Iterable<string>) => log.push(ids ? `invalidate:${[...ids].join(',')}` : 'invalidate:*'),
    currentId: () => (opts.current === undefined ? 'f1' : opts.current),
    reloadDetail: (fid: string) => log.push(`detail:${fid}`),
    refreshCatalog: () => log.push('catalog'),
    notify: (text: string) => log.push(`notify:${text}`),
  }
  return { log, deps }
}

describe('applyReviewEvents', () => {
  const rows = [item('f1'), item('f2'), item('f3', 'b', 'done')]

  it.each([
    { name: 'resync reloads everything', events: [RESYNC], want: ['catalog', 'invalidate:*', 'reload', 'detail:f1'] },
    { name: 'a folder structure change reloads everything', events: [ev('folders.changed', { folder_ids: ['x'] })], want: ['catalog', 'invalidate:*', 'reload', 'detail:f1'] },
    { name: 'a change to the current file refreshes it and its detail', events: [ev('files.changed', { file_ids: ['f1'], folder_ids: ['a'] })], want: ['invalidate:f1', 'refresh:f1', 'detail:f1', 'catalog'] },
    { name: 'a change to another listed file refreshes only that row', events: [ev('files.changed', { file_ids: ['f2'], folder_ids: ['a'] })], want: ['invalidate:f2', 'refresh:f2'] },
    { name: 'a file outside the list checks the counts', events: [ev('files.changed', { file_ids: ['z'], folder_ids: ['q'] })], want: ['invalidate:z', 'checkCounts'] },
    { name: 'an oversized event on my folder reloads it', events: [ev('files.changed', { folder_ids: ['b'] })], want: ['invalidate:f3', 'reload'] },
    { name: 'an oversized event elsewhere checks the counts', events: [ev('files.changed', { folder_ids: ['q'] })], want: ['checkCounts'] },
    { name: 'a catalog change refreshes the catalog info only', events: [ev('catalog.changed')], want: ['catalog'] },
  ])('$name', async ({ events, want }) => {
    const { log, deps } = setup(rows)
    await applyReviewEvents(collectEvents(events), deps)
    expect(log).toEqual(want)
  })

  it('reloads instead of refreshing too many files one by one', async () => {
    const many = Array.from({ length: REFRESH_FILES_MAX + 1 }, (_, i) => item(`m${i}`))
    const { log, deps } = setup(many, { current: null })
    await applyReviewEvents(collectEvents([ev('files.changed', { file_ids: many.map((i) => i.file_id), folder_ids: ['a'] })]), deps)
    expect(log.filter((l) => !l.startsWith('invalidate'))).toEqual(['reload'])
  })

  it('tells the user about pending files that were taken away and reloads when asked to', async () => {
    const { log, deps } = setup(rows, { current: null, removes: ['f2', 'f3'], need: 'moved' })
    await applyReviewEvents(collectEvents([ev('files.changed', { file_ids: ['f2', 'f3'], folder_ids: ['a', 'b'] })]), deps)
    expect(log).toEqual(['invalidate:f2,f3', 'refresh:f2,f3', `notify:${goneText([rows[1]!])}`, 'reload'])
  })
})

describe('goneText', () => {
  it.each([
    { gone: [], want: null },
    { gone: [{ file_name: 'a.jpg' }], want: '「a.jpg」已不再分给你（改派给别人或被删除），已从待办里移除' },
    { gone: [{ file_name: 'a.jpg' }, { file_name: 'b.jpg' }], want: '2 页待审已不再分给你（改派给别人或被删除），已从待办里移除' },
  ])('$gone.length files', ({ gone, want }) => {
    expect(goneText(gone)).toBe(want)
  })
})
