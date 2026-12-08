// 假的壳桥（替换 `@/lib/wails`）：命令按名字查表处理，事件由测试发出。用法：
//
//   vi.mock('@/lib/wails', () => import('@/test/wails'))
//   import { shell } from '@/test/wails'
//   shell.handle('imageops_preview', (args) => ({ … }))
//   shell.emit('imageedit:progress', { … })
//
// 没登记的命令 reject `{kind: 'unsupported'}`（同真的壳）。每个测试前调 shell.reset()。

import type { JSONSocket } from '@/lib/wails'

type Handler = (args: Record<string, unknown>) => unknown

const handlers = new Map<string, Handler>()
const listeners = new Map<string, Set<(payload: unknown) => void>>()
const calls: { cmd: string; args: Record<string, unknown> }[] = []

export const shell = {
  /** 登记一个命令的处理（返回值或 Promise；throw 当作命令失败）。 */
  handle(cmd: string, fn: Handler) {
    handlers.set(cmd, fn)
  },
  /** 发出过的命令（按先后）。 */
  calls,
  /** 某个命令发出过的参数。 */
  argsOf(cmd: string): Record<string, unknown>[] {
    return calls.filter((c) => c.cmd === cmd).map((c) => c.args)
  },
  /** 壳发一个事件。 */
  emit(event: string, payload: unknown) {
    for (const fn of listeners.get(event) ?? []) fn(payload)
  },
  reset() {
    handlers.clear()
    listeners.clear()
    calls.length = 0
  },
}

export async function invoke<T>(cmd: string, args: Record<string, unknown> = {}): Promise<T> {
  calls.push({ cmd, args })
  const fn = handlers.get(cmd)
  if (!fn) throw { kind: 'unsupported', message: `没有命令 ${cmd}` }
  return (await fn(args)) as T
}

export async function listen<T>(event: string, handler: (payload: T) => void): Promise<() => void> {
  const set = listeners.get(event) ?? new Set()
  listeners.set(event, set)
  const fn = handler as (payload: unknown) => void
  set.add(fn)
  return () => set.delete(fn)
}

export async function openShellSocket(): Promise<JSONSocket> {
  throw new Error('测试里没有壳的流')
}
