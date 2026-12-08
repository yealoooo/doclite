// 假的接口（替换 `@/api/http` 的 request，其余照旧）：按 "方法 路径" 查表回答，记下发出过的请求。用法：
//
//   vi.mock('@/api/http', async (orig) => ({ ...(await orig<object>()), request: fakeRequest }))
//   import { api, fakeRequest } from '@/test/request'
//   api.on('POST /api/projects/p1/files/info', (opts) => ({ items: [] }))
//
// 没登记的请求 throw（测试写漏了一眼能看出来）。每个测试前调 api.reset()。

import type { RequestOptions } from '@/api/http'

type Handler = (opts: RequestOptions, path: string) => unknown

const routes = new Map<string, Handler>()
const sent: { key: string; path: string; opts: RequestOptions }[] = []

export const api = {
  /** 登记一个接口的回答：key 是 "GET /api/…"（不带查询参数）；返回值或 Promise，throw 当作接口出错。 */
  on(key: string, fn: Handler) {
    routes.set(key, fn)
  },
  /** 发出过的请求（按先后）。 */
  sent,
  /** 某个接口发出过的请求。 */
  calls(key: string) {
    return sent.filter((s) => s.key === key)
  },
  reset() {
    routes.clear()
    sent.length = 0
  },
}

export async function fakeRequest<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const key = `${opts.method ?? 'GET'} ${path}`
  sent.push({ key, path, opts })
  const fn = routes.get(key)
  if (!fn) throw new Error(`测试没有登记这个请求：${key}`)
  return (await fn(opts, path)) as T
}

/** 假的 fetch（测 api/http.ts 本身用）：按顺序回答，记下请求。 */
export function fetchReplies(...replies: { status: number; body?: string }[]) {
  const requests: { url: string; init: RequestInit }[] = []
  const fetch = async (url: string, init: RequestInit) => {
    requests.push({ url, init })
    const r = replies.shift()
    if (!r) throw new TypeError('network down')
    return new Response(r.status === 204 ? null : (r.body ?? ''), { status: r.status })
  }
  return { fetch, requests }
}
