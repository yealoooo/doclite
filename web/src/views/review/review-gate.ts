// 审核台能不能审、为什么不能审、下一张待审（从 ReviewView 抽出来的规则，组件只接线）。
//
// 审的必须是看到的那一版（验收第 1 轮，用户决定；design §4.4"审核台"）：
// - 原图和封面都没显示出来时不能审；原图加载失败、只显示了封面时先确认再审；原图太大或看不了、只显示了封面时可以审
//   （画面上醒目标出"只看了封面"）；
// - 对比时当前版没在看的不能审：老样子的对比右边不是当前版本、同位切换正在看左边（上一轮）；M22-2 的版本对比（rich）
//   当前版不在两边之一；
// - 这个文件的审核请求在途时不接受新的操作。

import type { MyReviewItem } from '@/api/types'
import type { CompareMode, CompareSideKey } from '@/components/viewer/CompareViewer.vue'
import type { ViewerStatus } from '@/components/viewer/ImageViewer.vue'

/**
 * 当前这一版看到了什么：
 * - original：原图画出来了；
 * - cover：原图太大或看不了（too_large、unsupported），封面显示出来了：可以审，画面上醒目标出"只看了封面"；
 * - cover-confirm：原图加载失败（网络、502、503、tiles_failed、地址取不到……），封面显示出来了：可以审，但先确认；
 * - none：原图和封面都没显示出来：不能审；
 * - loading：原图还在加载（或者状态还没到）：不能审。
 */
export type Seen = 'loading' | 'original' | 'cover' | 'cover-confirm' | 'none'

/** 查看器的状态 → 看到了什么（null：这一张的状态还没到）。 */
export function seenOf(status: Pick<ViewerStatus, 'phase' | 'cover'> | null): Seen {
  if (!status) return 'loading'
  const coverShown = status.cover === 'loaded'
  switch (status.phase) {
    case 'ready':
      return 'original'
    case 'too_large':
    case 'unsupported':
      return coverShown ? 'cover' : 'none'
    case 'failed':
      return coverShown ? 'cover-confirm' : 'none'
    default:
      return 'loading'
  }
}

/** 对比的样子（没在对比时 sides 为 null）。 */
export interface CompareState {
  /** 左、右两边的版本（snapshot_id）。 */
  sides: readonly [string, string] | null
  /** M22-2 的版本对比（客户端里）：四种看法，当前版在哪一边都行。 */
  rich: boolean
  mode: CompareMode
  /** 同位切换正在显示的那一边。 */
  showing: CompareSideKey
}

/** 对比里没有当前版本（在快照时间线上挑了两个旧版本，或对比期间重扫出了新版本）。 */
export function compareHidesCurrent(c: CompareState, current: string | null | undefined): boolean {
  if (!c.sides) return false
  return c.rich ? c.sides[0] !== current && c.sides[1] !== current : c.sides[1] !== current
}

/** 同位切换正在显示左边（旧版本）：当前版本没在看。 */
export function compareShowsOld(c: CompareState): boolean {
  return !!c.sides && c.mode === 'toggle' && c.showing === 'left'
}

/** M22-2：在滑动、洋葱皮、差异里（当前版没有完整显示），按通过先切回并排。 */
export function compareNotSide(c: CompareState): boolean {
  return c.rich && !!c.sides && c.mode !== 'side'
}

export interface GateInput {
  item: Pick<MyReviewItem, 'status'> | null
  /** 这个文件的审核请求在途。 */
  busy: boolean
  /** 当前文件的图片信息（还没取到时 undefined）。 */
  info: { snapshot_id: string } | null | undefined
  compare: CompareState
  seen: Seen
}

/** 能不能通过、驳回当前文件。 */
export function canAct(g: GateInput): boolean {
  if (!g.item || g.item.status !== 'open' || g.busy) return false
  const cur = g.info?.snapshot_id
  if (!cur || compareHidesCurrent(g.compare, cur) || compareShowsOld(g.compare)) return false
  return g.seen === 'original' || g.seen === 'cover' || g.seen === 'cover-confirm'
}

/** 图上方小条里的一句：现在为什么不能审（null：能审，或者不用说）。warn：要人留意的（橙色），其余是灰字。 */
export function actionHint(g: GateInput): { text: string; warn?: boolean } | null {
  if (!g.item || g.item.status !== 'open') return null
  if (g.busy) return { text: '正在提交…' }
  if (!g.info) return null
  if (compareHidesCurrent(g.compare, g.info.snapshot_id)) {
    return { text: g.compare.rich ? '当前版不在对比里：把一边选成当前版，或退出对比再审' : '右边不是当前版本，退出对比再审', warn: true }
  }
  if (compareShowsOld(g.compare)) return { text: '正在看上一轮，切回当前版本再审', warn: true }
  if (g.seen === 'loading') return { text: '原图加载中' }
  if (g.seen === 'none') return { text: '没看到这一版，不能审', warn: true }
  return null
}

type Row = Pick<MyReviewItem, 'file_id' | 'status'>

/** [from, to) 里第一张待审（请求在途的不算）。 */
export function pendingIn(items: readonly Row[], from: number, to: number, busy: ReadonlySet<string>): string | null {
  for (let k = from; k < to; k++) {
    const it = items[k]!
    if (it.status === 'open' && !busy.has(it.file_id)) return it.file_id
  }
  return null
}

/**
 * 第 index 张之后的下一张待审：先往后找；后面没有而且也没有没加载的页了（hasMore 为 false），才从头找跳过的（不含它自己）。
 * 后面还有页没加载时返回 null（调用方先加载，验收第 1 轮：不能先回绕到前面）。
 */
export function nextPendingAfter(items: readonly Row[], index: number, hasMore: boolean, busy: ReadonlySet<string>): string | null {
  const after = pendingIn(items, index + 1, items.length, busy)
  if (after || hasMore) return after
  return pendingIn(items, 0, Math.max(0, index), busy)
}
