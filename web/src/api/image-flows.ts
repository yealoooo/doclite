// 处理流程（requirements 5.14"处理流程"）：把图像处理里的一串操作组合起来、起个名字。全局一份（不分项目）。
// 读只要登录；增、改、删、排序要菜单 image.flows（"管理处理流程"）。每个函数的最后一个参数可以传 `handle`（见 http.ts）。
// - 列表按先后（操作栏上按钮的先后）；新建的排最后。PUT image-flows/order 一次传未删除的全部流程的新先后，回排好的列表；
//   和现在的不一致（别人刚加了、删了）409 `conflict`。
// - 增、删、改、排序后服务器给所有项目的实时通道发 `image_flows.changed`（stores/image-flows 收到后重取）。
// - steps 是操作列表（lib/image-edit 的 Op）；存进 jsonb 后键的顺序会变，比较时按内容比。
// - PATCH 的 expected_updated_at 原样传回读到的 updated_at；和现在的不一样（别人刚改过）、重名都是 409 `conflict`
//   （重名时 details.field 是 flow_name）。名字、步骤不对 400 `invalid_input`（details.field：flow_name、steps）。
// - 预置的不能删：409 `invalid_state`；有文件夹在用的也不能删：409 `invalid_state`，details.folders 列出在用的文件夹。
// 文件夹自动处理（requirements 5.14"文件夹自动处理"）：
// - GET projects/{pid}/folder-image-flows（image）：项目里有设置行的文件夹（flow_id 为 null = 明确不自动处理；没有行 = 跟上级，
//   根文件夹没有行 = 不自动处理）。
// - PUT folders/{id}/image-flow（image.flows）：mode flow（带 flow_id）/ inherit / none。流程不存在或已删除 400 invalid_input。
// - GET folders/{id}/image-flow-runs（image）：生效的流程、这个文件夹直接放着的页各自最近一次处理的统计，items 只列有没做的步骤、
//   跳过、失败的页（missing 和 done、unchanged 重叠）。没做的步骤只记要人看的：自动摆正、自动纠斜测不出（nothing）和
//   做不了的（unavailable，带原因）；本来就没有、已经是正的不记。current：这条记录说的还是这一页现在的版本，之后有人修过、
//   恢复过、重扫过就是 false。

import type { Op } from '@/lib/image-edit'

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
  /** 用它自动处理的文件夹数（旧服务器没有）。 */
  folder_count?: number
}

/** 删在用的流程时 409 的 details.folders 的一项。 */
export interface FlowInUseFolder {
  project_id: string
  project_name: string
  folder_id: string
  folder_path: string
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

export function reorderImageFlows(flowIds: string[], handle?: Handle) {
  return request<{ items: ImageFlow[] }>(`${BASE}/order`, { method: 'PUT', body: { flow_ids: flowIds }, handle })
}

export function deleteImageFlow(id: string, handle?: Handle) {
  return request<void>(`${BASE}/${id}`, { method: 'DELETE', handle })
}

// ---------- 文件夹自动处理 ----------

/** 有设置行的文件夹：flow_id 为 null = 明确不自动处理。 */
export interface FolderImageFlow {
  folder_id: string
  flow_id: string | null
  flow_name: string | null
}

export function listFolderImageFlows(projectId: string, handle?: Handle) {
  return request<{ items: FolderImageFlow[] }>(`/api/projects/${projectId}/folder-image-flows`, { handle })
}

export type FolderFlowMode = 'flow' | 'inherit' | 'none'

export function setFolderImageFlow(folderId: string, body: { mode: FolderFlowMode; flow_id?: string }, handle?: Handle) {
  return request<{ folder_id: string; mode: FolderFlowMode; flow_id: string | null; flow_name: string | null }>(`/api/folders/${folderId}/image-flow`, {
    method: 'PUT',
    body,
    handle,
  })
}

export type FlowRunStatus = 'queued' | 'done' | 'unchanged' | 'skipped' | 'failed'

/** 要人看的没做的一步：nothing（自动摆正、自动纠斜测不出）、unavailable（做不了，带 reason）。 */
export interface FlowRunMissing {
  type: string
  status: 'nothing' | 'unavailable'
  reason?: string
}

export interface FlowRunItem {
  file_id: string
  run_id: string
  status: FlowRunStatus
  missing: FlowRunMissing[]
  reason?: string
  finished_at: string | null
  /** 还是这一页现在的版本（旧服务器没有，当作 true）。 */
  current?: boolean
}

export interface FolderFlowRuns {
  /** 生效的流程（from_folder_id 是设它的文件夹：自己或上级）；不自动处理时为 null。 */
  flow: { flow_id: string; flow_name: string; from_folder_id: string } | null
  counts: { queued: number; done: number; unchanged: number; missing: number; skipped: number; failed: number }
  items: FlowRunItem[]
}

export function getFolderFlowRuns(folderId: string, handle?: Handle) {
  return request<FolderFlowRuns>(`/api/folders/${folderId}/image-flow-runs`, { handle })
}
