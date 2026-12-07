// 处理流程（M20-1，requirements 5.14"处理流程"）：把图像处理里的一串操作组合起来、起个名字。全局一份（不分项目）。
// 读只要登录；增、改、删要菜单 image.flows（"管理处理流程"）。每个函数的最后一个参数可以传 `handle`（见 http.ts）。
// - 列表预置的（"清理背景"）在前，其余按建的先后。
// - steps 是操作列表（lib/imageedit 的 Op）；存进 jsonb 后键的顺序会变，比较时按内容比。
// - PATCH 的 expected_updated_at 原样传回读到的 updated_at；和现在的不一样（别人刚改过）、重名都是 409 `conflict`
//   （重名时 details.field 是 flow_name）。名字、步骤不对 400 `invalid_input`（details.field：flow_name、steps）。
// - 预置的不能删：409 `invalid_state`。

import type { Op } from '@/lib/imageedit'

import { type Handle, request } from './http'

const BASE = '/api/image-flows'

export interface ImageFlow {
  id: string
  flow_name: string
  steps: Op[]
  show_button: boolean
  is_preset: boolean
  created_at: string
  updated_at: string
}

export function listImageFlows(handle?: Handle) {
  return request<{ items: ImageFlow[] }>(BASE, { handle })
}

export function createImageFlow(body: { flow_name: string; steps: Op[]; show_button: boolean }, handle?: Handle) {
  return request<ImageFlow>(BASE, { method: 'POST', body, handle })
}

export interface UpdateImageFlowBody {
  flow_name?: string
  steps?: Op[]
  show_button?: boolean
  expected_updated_at: string
}

export function updateImageFlow(id: string, body: UpdateImageFlowBody, handle?: Handle) {
  return request<ImageFlow>(`${BASE}/${id}`, { method: 'PATCH', body, handle })
}

export function deleteImageFlow(id: string, handle?: Handle) {
  return request<void>(`${BASE}/${id}`, { method: 'DELETE', handle })
}
