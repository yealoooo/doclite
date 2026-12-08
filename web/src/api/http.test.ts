import { beforeEach, describe, expect, it, vi } from 'vitest'

import { fetchReplies } from '@/test/request'
import { toast } from '@/test/toast'

import { ApiError, HANDLE_ALL, request, setHttpHandlers } from './http'

vi.mock('vue-sonner', () => import('@/test/toast'))

const handlers = {
  onUnauthorized: vi.fn(),
  onForbidden: vi.fn(),
  onAdminRequired: vi.fn(),
  onUpgradeRequired: vi.fn(),
  onLicenseBlocked: vi.fn(),
}

function reply(status: number, body?: unknown) {
  const r = fetchReplies({ status, body: typeof body === 'string' ? body : body === undefined ? '' : JSON.stringify(body) })
  vi.stubGlobal('fetch', r.fetch)
  return r
}

async function failure(p: Promise<unknown>): Promise<ApiError> {
  const e = await p.then(
    () => null,
    (err: unknown) => err,
  )
  expect(e).toBeInstanceOf(ApiError)
  return e as ApiError
}

beforeEach(() => setHttpHandlers(handlers))

describe('request', () => {
  it('sends JSON and drops empty query values', async () => {
    const r = reply(200, { ok: 1 })
    await expect(request('/api/x', { method: 'POST', body: { a: 1 }, query: { q: 'k', e: '', n: null, p: 2 } })).resolves.toEqual({ ok: 1 })
    expect(r.requests[0]!.url).toBe('/api/x?q=k&p=2')
    expect(r.requests[0]!.init).toMatchObject({ method: 'POST', body: '{"a":1}', credentials: 'same-origin' })
    expect((r.requests[0]!.init.headers as Record<string, string>)['Content-Type']).toBe('application/json')
  })

  it.each([204, 200])('returns undefined for an empty %i body', async (status) => {
    reply(status)
    await expect(request('/api/x', { method: 'DELETE' })).resolves.toBeUndefined()
  })

  it('turns a non-JSON 502 into a generic error and toasts it', async () => {
    reply(502, '<html>Bad Gateway</html>')
    const e = await failure(request('/api/x'))
    expect([e.status, e.code, e.message]).toEqual([502, 'http_502', '服务器返回错误（HTTP 502）'])
    expect(toast.error).toHaveBeenCalledWith('服务器返回错误（HTTP 502）')
  })

  it('reports an unreachable server as network', async () => {
    vi.stubGlobal('fetch', fetchReplies().fetch)
    const e = await failure(request('/api/x'))
    expect([e.status, e.code]).toEqual([0, 'network'])
    expect(toast.error).toHaveBeenCalledOnce()
  })

  it.each([
    { name: 'listed code', handle: ['conflict'], toasts: false },
    { name: 'HANDLE_ALL', handle: HANDLE_ALL, toasts: false },
    { name: 'other code', handle: ['not_found'], toasts: true },
    { name: 'no handle', handle: undefined, toasts: true },
  ] as const)('toast suppression: $name', async ({ handle, toasts }) => {
    reply(409, { code: 'conflict', message: '冲突了', details: { at: 1 } })
    const e = await failure(request('/api/x', { handle }))
    expect([e.code, e.message, e.details, e.handledGlobally]).toEqual(['conflict', '冲突了', { at: 1 }, false])
    expect(toast.error).toHaveBeenCalledTimes(toasts ? 1 : 0)
  })
})

describe('global error routing', () => {
  type Case = {
    name: string
    status: number
    code: string
    path?: string
    opts?: Parameters<typeof request>[1]
    handler: keyof typeof handlers | null
    global: boolean
    toasts: boolean
  }
  const cases: Case[] = [
    { name: '401 goes to login', status: 401, code: 'unauthorized', handler: 'onUnauthorized', global: true, toasts: false },
    { name: '401 without authRedirect', status: 401, code: 'unauthorized', opts: { authRedirect: false }, handler: null, global: true, toasts: false },
    { name: '401 on the login call itself', status: 401, code: 'bad_credentials', path: '/api/auth/login', handler: null, global: false, toasts: true },
    { name: '403 forbidden', status: 403, code: 'forbidden', handler: 'onForbidden', global: true, toasts: false },
    { name: '403 forbidden quiet403', status: 403, code: 'forbidden', opts: { quiet403: true }, handler: null, global: false, toasts: true },
    { name: '403 admin_required still toasts', status: 403, code: 'admin_required', handler: 'onAdminRequired', global: false, toasts: true },
    { name: '403 license_expired', status: 403, code: 'license_expired', handler: 'onLicenseBlocked', global: true, toasts: false },
    { name: '403 license_missing on login', status: 403, code: 'license_missing', path: '/api/auth/login', handler: null, global: false, toasts: true },
    { name: '426 upgrade', status: 426, code: 'client_upgrade_required', handler: 'onUpgradeRequired', global: true, toasts: false },
  ]
  it.each(cases)('$name', async ({ status, code, path = '/api/x', opts, handler, global, toasts }) => {
    reply(status, { code, message: 'm' })
    const e = await failure(request(path, opts))
    expect(e.handledGlobally).toBe(global)
    for (const [name, fn] of Object.entries(handlers)) expect(fn, name).toHaveBeenCalledTimes(name === handler ? 1 : 0)
    expect(toast.error).toHaveBeenCalledTimes(toasts ? 1 : 0)
  })

  it('tells the license handler whether to redirect', async () => {
    reply(403, { code: 'license_expired', message: 'm' })
    await failure(request('/api/auth/me', { authRedirect: false }))
    expect(handlers.onLicenseBlocked).toHaveBeenCalledWith(expect.any(ApiError), false)
  })
})
