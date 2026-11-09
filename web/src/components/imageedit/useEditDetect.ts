// 修图窗口的自动检测（client/BRIDGE.md 的 imageedit_detect）：点的"自动"（转正、纠斜、弯曲矫正、去黑边、找装订孔）、弯曲矫正的
// 自动重测（M14）和"自动"的提示行。
//
// - 点的"自动"（run）：测的时候 detecting 是这一项，修图窗口不能改参数（测完要按结果改参数）。
// - 弯曲矫正的网格是在某个方向、纠斜上测的（dewarpBasis）。开着时方向、纠斜变了（dewarpStale），停 300 毫秒后自动重测一次
//   （redetecting），测出就换上，测不出、出错就关掉并提示。重测不锁面板（拖着纠斜滑块停一下不会被打断，重测时照样能转、能拖），
//   只挡保存和要在矫正后的图上测的几项（去黑边、找装订孔、弯曲矫正的"自动"）：看 dewarpReady。
// - 结果作废：settings 每次改都整个替换（拖滑块、点按钮、换页、关窗、保存或恢复后重新载入），测完参数对象已经换了就不要这次的
//   结果；重测作废了、网格还对不上就再排一次（点的"自动"在测时重测完的也不要，等它测完再测）。reset（换页、关窗、卸载）之后
//   在途的结果、定时器都不要了。
import { computed, reactive, ref, shallowRef, watch, type Ref } from 'vue'

import { isShellError } from '@/lib/shell'
import {
  bridgeSettings,
  type DetectItem,
  detectEdit,
  type EditDetect,
  type EditDewarp,
  type EditSettings,
  editShellErrorText,
  normalizeDewarp,
} from '@/lib/imageedit'

/** 提示行写在哪一项上（找装订孔的写在擦除上）。 */
export type NoteItem = 'orient' | 'deskew' | 'dewarp' | 'erase' | 'crop'
const NOTE_ITEMS: readonly NoteItem[] = ['orient', 'deskew', 'dewarp', 'erase', 'crop']

export interface AutoNote {
  text: string
  tone: 'info' | 'warn' | 'error'
  /** 测的时候的参数：参数又变了（手动拖、框选、旋转）就不再显示。 */
  key: string
}

/** 弯曲矫正的网格是在哪个方向、纠斜上测的。 */
interface Geom {
  rotate: number
  angle: number
}

function geomOf(s: EditSettings): Geom {
  return { rotate: s.rotate ?? 0, angle: s.deskew?.angle ?? 0 }
}

/** 这几项在弯曲矫正之后的图上测：网格对不上时不能测。 */
const AFTER_DEWARP: ReadonlySet<DetectItem> = new Set(['dewarp', 'crop', 'holes'])

/** 方向、纠斜停下这么久再重测（拖纠斜滑块时只在停下后测）。 */
const DEWARP_SETTLE_MS = 300

function noteKey(item: NoteItem, s: EditSettings): string {
  const g = geomOf(s)
  switch (item) {
    case 'orient':
      return JSON.stringify([g.rotate])
    case 'deskew':
      return JSON.stringify([g.rotate, s.deskew ?? null])
    case 'dewarp':
      return JSON.stringify([g.rotate, g.angle, s.dewarp ?? null])
    case 'erase':
      return JSON.stringify([g.rotate, g.angle, (s.erase ?? []).map((b) => [b.x, b.y, b.w, b.h])])
    default: {
      const c = s.crop
      return JSON.stringify([g.rotate, g.angle, c ? [c.x, c.y, c.w, c.h] : null])
    }
  }
}

export function detectErrorText(e: unknown): string {
  if (isShellError(e) && e.kind === 'unsupported') return '这个版本的客户端没有自动检测，请升级客户端'
  return editShellErrorText(e)
}

export function useEditDetect(o: {
  settings: Ref<EditSettings>
  /** 测哪一张：原图（没载入好为 null）。 */
  target: () => { fileId: string; snapshotId: string } | null
  /** 能测：载入好了、没在保存或恢复、没冲突（点的"自动"另外看 detecting）。 */
  idle: () => boolean
}) {
  const settings = o.settings
  /** 点的"自动"正在测哪一项。 */
  const detecting = ref<DetectItem | null>(null)
  /** 弯曲矫正正在自动重测。 */
  const redetecting = ref(false)
  /** 现在的网格是按哪个方向、纠斜测的（没开弯曲矫正时不看）。 */
  const dewarpBasis = shallowRef<Geom | null>(null)
  /** 开着弯曲矫正、方向或纠斜变了：网格对不上了，要重测（重测完之前不取预览、不能保存）。 */
  const dewarpStale = computed(() => {
    const s = settings.value
    const b = dewarpBasis.value
    const g = geomOf(s)
    return !!s.dewarp && (!b || b.rotate !== g.rotate || b.angle !== g.angle)
  })
  /** 网格和现在的方向、纠斜对得上（没开、不等重测、没在重测）：能保存、能在矫正后的图上测。 */
  const dewarpReady = computed(() => !dewarpStale.value && !redetecting.value)

  const notes = reactive<Record<NoteItem, AutoNote | null>>({ orient: null, deskew: null, dewarp: null, erase: null, crop: null })
  /** 现在显示的提示：参数从测的时候起没变过的。 */
  const shownNotes = computed(() => {
    const s = settings.value
    const out = {} as Record<NoteItem, AutoNote | null>
    for (const k of NOTE_ITEMS) out[k] = notes[k]?.key === noteKey(k, s) ? notes[k] : null
    return out
  })

  function setNote(item: NoteItem, text: string, tone: AutoNote['tone']) {
    notes[item] = { text, tone, key: noteKey(item, settings.value) }
  }

  /** 换上（或关掉）网格：就是按现在的方向、纠斜测的。 */
  function setDewarp(grid: EditDewarp | null) {
    settings.value = { ...settings.value, dewarp: grid }
    dewarpBasis.value = grid ? geomOf(settings.value) : null
  }

  /** reset 时加一：之前在途的结果不要了。 */
  let gen = 0
  let timer: ReturnType<typeof setTimeout> | null = null

  function clearTimer() {
    if (timer) clearTimeout(timer)
    timer = null
  }

  /** 壳只用 rotate、deskew、dewarp（找黑边、装订孔在弯曲矫正之后的图上找；测弯曲时不看 dewarp）。 */
  function call(items: DetectItem[], s: EditSettings): Promise<EditDetect> | null {
    const t = o.target()
    if (!t) return null
    return detectEdit({ ...t, settings: bridgeSettings({ rotate: s.rotate, deskew: s.deskew, dewarp: s.dewarp }), detect: items })
  }

  /** 点的"自动"：测完参数没被换掉才给结果；作废、出错时为 null（出错提示在这一项上）。 */
  async function run(item: DetectItem): Promise<EditDetect | null> {
    if (detecting.value || !o.idle() || (AFTER_DEWARP.has(item) && !dewarpReady.value)) return null
    const s = settings.value
    const p = call([item], s)
    if (!p) return null
    const my = gen
    detecting.value = item
    try {
      const r = await p
      return my === gen && settings.value === s ? r : null
    } catch (e) {
      if (my === gen && settings.value === s) setNote(item === 'holes' ? 'erase' : item, detectErrorText(e), 'error')
      return null
    } finally {
      if (my === gen) detecting.value = null
    }
  }

  function scheduleRedetect(delay: number) {
    clearTimer()
    timer = setTimeout(() => {
      timer = null
      void redetect()
    }, delay)
  }

  /** 网格对不上了（转了方向、改了纠斜）：按现在的方向、纠斜重测一次，测出就换上，测不出、出错就关掉。 */
  async function redetect() {
    // 点的"自动"、保存占着：等它们完了（下面的 watch 再排）。
    if (!dewarpStale.value || redetecting.value || detecting.value || !o.idle()) return
    const s = settings.value
    const p = call(['dewarp'], s)
    if (!p) return
    const my = gen
    const old = dewarpBasis.value
    const what = old?.rotate === geomOf(s).rotate ? '改了纠斜' : '转了方向'
    redetecting.value = true
    let grid: EditDewarp | null = null
    let error: { e: unknown } | null = null
    try {
      grid = normalizeDewarp((await p).dewarp?.grid)
    } catch (e) {
      error = { e }
    } finally {
      if (my === gen) redetecting.value = false
    }
    if (my !== gen) return
    if (settings.value !== s || detecting.value) {
      // 测的时候参数又变了，或者点了"自动"在测（测完多半要改方向、纠斜，换上网格又会让它的结果作废）：这次的不要；还对不上
      // 就再测（还在拖的等停下的定时器，点的"自动"等它测完，见下面的 watch）。
      if (dewarpStale.value && !timer && !detecting.value) scheduleRedetect(0)
      return
    }
    if (grid) {
      setDewarp(grid)
      setNote('dewarp', `${what}，弯曲矫正已重测`, 'info')
      return
    }
    setDewarp(null)
    if (error) setNote('dewarp', `${what}，弯曲矫正没能重测，已关掉：${detectErrorText(error.e)}`, 'error')
    else setNote('dewarp', `${what}，弯曲矫正测不出，已关掉`, 'warn')
  }

  // 开着时方向、纠斜变了：停下 300 毫秒后重测（又变了就重新等）。
  watch([dewarpStale, () => settings.value.rotate ?? 0, () => settings.value.deskew?.angle ?? 0], ([stale]) => {
    clearTimer()
    if (stale) scheduleRedetect(DEWARP_SETTLE_MS)
  })
  // 当时点的"自动"、保存占着：它们完了再等一会儿测（自动转正、自动纠斜测完还要改参数）。
  watch(
    () => !detecting.value && o.idle(),
    (free) => {
      if (free && dewarpStale.value && !timer && !redetecting.value) scheduleRedetect(DEWARP_SETTLE_MS)
    },
  )

  /** 换页、关窗：在途的结果、定时器、提示都不要了。 */
  function reset() {
    gen++
    clearTimer()
    detecting.value = null
    redetecting.value = false
    dewarpBasis.value = null
    for (const k of NOTE_ITEMS) notes[k] = null
  }

  return reactive({ detecting, redetecting, dewarpStale, dewarpReady, notes: shownNotes, setNote, setDewarp, run, reset })
}

export type EditDetector = ReturnType<typeof useEditDetect>
