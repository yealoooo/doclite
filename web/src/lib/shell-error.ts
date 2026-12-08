// 壳的命令失败时 reject 的值（ShellError）和它的说法。纯的（不碰壳），修图、对比的纯规则也能用；lib/shell.ts 原样转出。

/** unsupported：这个版本的客户端没有这个功能（客户端比网页旧），提示升级客户端。 */
export type ShellErrorKind = 'not_configured' | 'invalid_request' | 'network' | 'internal' | 'unsupported'

export interface ShellError {
  kind: ShellErrorKind
  message: string
  /** 更细的错误码（修图的两条命令带，见 client/BRIDGE.md 的"修图"）；没有时不带。 */
  code?: string
}

export function isShellError(e: unknown): e is ShellError {
  return (
    typeof e === 'object' &&
    e !== null &&
    typeof (e as ShellError).kind === 'string' &&
    typeof (e as ShellError).message === 'string'
  )
}

/** 命令失败时给人看的一句话。 */
export function shellErrorMessage(e: unknown): string {
  if (isShellError(e)) return e.message
  if (e instanceof Error) return e.message
  return String(e)
}
