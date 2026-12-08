// 图像处理页下面那一排（requirements 5.12"图像处理页 /image"）：选中的文件夹的页。选有下级文件夹的文件夹 = 整个子树的页，
// 界面逐层取 children（不为子树合计加接口）：同时最多取 4 个文件夹，按"文件夹自己的页，再按顺序是各个下级文件夹"排。
// 最多放 LOAD_CAP 页（一批的上限；再多就停下不取了，页面写明"只放前 n 页"）。
//
// - `load(id)`：换一个文件夹（之前的结果作废）；
// - `refresh(ids)`：这些文件夹变了（SSE 的 folders.changed、files.changed，修图后）：已经取过的重新取，新出现的下级文件夹接着取。

import { computed, ref, shallowReactive } from 'vue'

import { listChildren } from '@/api/folders'
import { errorMessage, isApiError } from '@/api/http'
import type { FileEntry } from '@/api/types'
import { MAX_BATCH_PAGES } from '@/lib/image-batch'

/** 最多放这么多页（一批的上限）。 */
export const LOAD_CAP = MAX_BATCH_PAGES
/** 同时取几个文件夹的 children。 */
const CONCURRENCY = 4

export interface PageRow {
  file: FileEntry
  folderId: string
  /** 所在文件夹的路径（相对选中的文件夹，用 / 连接；就是选中的文件夹时为空）。 */
  folderPath: string
  /** 在所在文件夹里是第几页（按扫描顺序）。 */
  pageNo: number
}

interface Node {
  name: string
  files: FileEntry[]
  /** 下级文件夹（按顺序）。 */
  folders: { id: string; name: string }[]
}

export function useSubtreePages() {
  const rootId = ref<string | null>(null)
  const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const error = ref<string | null>(null)
  const nodes = shallowReactive(new Map<string, Node>())
  /** 因为超过 LOAD_CAP 没取的下级文件夹还有。 */
  const capped = ref(false)
  let gen = 0

  function totalFiles(): number {
    let n = 0
    for (const node of nodes.values()) n += node.files.length
    return n
  }

  /** 按层取：start 里的文件夹和它们下面所有没取过的。 */
  function walk(start: { id: string; name: string }[], my: number): Promise<void> {
    const queue = [...start]
    let total = totalFiles()
    let active = 0
    return new Promise<void>((resolve, reject) => {
      let done = false
      const finish = (e?: unknown) => {
        if (done) return
        done = true
        if (e === undefined) resolve()
        else reject(e)
      }
      const pump = () => {
        if (my !== gen) return finish()
        while (active < CONCURRENCY && queue.length && total <= LOAD_CAP) {
          const item = queue.shift()!
          active++
          listChildren(item.id, ['not_found']).then(
            (res) => {
              active--
              if (my !== gen) return finish()
              nodes.set(item.id, { name: item.name, files: res.files, folders: res.folders.map((f) => ({ id: f.id, name: f.folder_name })) })
              total += res.files.length
              for (const f of res.folders) if (!nodes.has(f.id)) queue.push({ id: f.id, name: f.folder_name })
              pump()
            },
            (e) => {
              active--
              if (my !== gen) return finish()
              // 下级文件夹刚被删掉：跳过它；选中的文件夹本身不在了才算失败。
              if (isApiError(e, 'not_found') && item.id !== rootId.value) {
                nodes.delete(item.id)
                pump()
                return
              }
              finish(e)
            },
          )
        }
        if (active === 0) {
          capped.value = queue.length > 0
          finish()
        }
      }
      pump()
    })
  }

  async function load(id: string | null) {
    const my = ++gen
    rootId.value = id
    nodes.clear()
    capped.value = false
    error.value = null
    if (!id) {
      state.value = 'idle'
      return
    }
    state.value = 'loading'
    try {
      await walk([{ id, name: '' }], my)
      if (my === gen) state.value = 'ready'
    } catch (e) {
      if (my !== gen) return
      state.value = 'error'
      error.value = isApiError(e, 'not_found') ? '这个文件夹已不存在（可能刚被删除）' : errorMessage(e)
    }
  }

  /** 这些文件夹变了：取过的重新取（下级文件夹有新的就接着取）。 */
  async function refresh(ids: Iterable<string>) {
    const my = gen
    const targets = [...new Set(ids)].filter((id) => nodes.has(id))
    if (!targets.length || state.value !== 'ready') return
    await Promise.all(
      targets.map(async (id) => {
        try {
          const res = await listChildren(id, ['not_found'])
          if (my !== gen) return
          const old = nodes.get(id)
          nodes.set(id, { name: old?.name ?? '', files: res.files, folders: res.folders.map((f) => ({ id: f.id, name: f.folder_name })) })
          const fresh = res.folders.filter((f) => !nodes.has(f.id)).map((f) => ({ id: f.id, name: f.folder_name }))
          if (fresh.length) await walk(fresh, my)
        } catch (e) {
          if (my !== gen) return
          if (isApiError(e, 'not_found')) {
            if (id === rootId.value) {
              state.value = 'error'
              error.value = '这个文件夹已不存在（可能刚被删除）'
            } else nodes.delete(id)
          }
        }
      }),
    )
  }

  /** 按显示顺序：文件夹自己的页，再按顺序是各个下级文件夹的。最多 LOAD_CAP 页。 */
  const rows = computed<PageRow[]>(() => {
    const out: PageRow[] = []
    const root = rootId.value
    if (!root) return out
    const visit = (id: string, path: string) => {
      const node = nodes.get(id)
      if (!node) return
      node.files.forEach((file, i) => {
        if (out.length < LOAD_CAP) out.push({ file, folderId: id, folderPath: path, pageNo: i + 1 })
      })
      for (const f of node.folders) {
        if (out.length >= LOAD_CAP) return
        visit(f.id, path ? `${path}/${f.name}` : f.name)
      }
    }
    visit(root, '')
    return out
  })

  /** 列出的不是全部：超过 LOAD_CAP，或还有没取的下级文件夹。 */
  const truncated = computed(() => capped.value || totalFiles() > LOAD_CAP)
  /** 取到的文件夹数（含自己）。 */
  const folderCount = computed(() => nodes.size)
  /** 页在哪个文件夹（SSE 事件只带 file_ids 时找文件夹用）。 */
  const folderOf = computed(() => new Map(rows.value.map((r) => [r.file.file_id, r.folderId])))

  return { rootId, state, error, rows, truncated, folderCount, folderOf, load, refresh, loadedIds: () => [...nodes.keys()] }
}
