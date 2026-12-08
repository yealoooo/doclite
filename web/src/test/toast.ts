// 假的 vue-sonner（`vi.mock('vue-sonner', () => import('@/test/toast'))`）：toast 的各方法记下调用，不渲染。

import { vi } from 'vitest'

const fn = () => vi.fn<(message: unknown, opts?: unknown) => string | number>(() => 0)

export const toast = Object.assign(fn(), {
  success: fn(),
  error: fn(),
  info: fn(),
  warning: fn(),
  message: fn(),
  loading: fn(),
  dismiss: vi.fn(),
  promise: vi.fn(),
})

export const Toaster = { name: 'Toaster', render: () => null }
