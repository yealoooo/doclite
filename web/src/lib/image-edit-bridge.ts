// 修图调壳的部分（命令、事件、能不能用）；类型、规则、说法在 lib/image-edit.ts，命令的约定也写在那里。

import { CLIENT_TOO_OLD, isShell, SHELL_ONLY, shellHas } from '@/lib/client'
import type { EditPreview, EditProgress, LocalPick, ModelsStatus, Op, OpsPreview, OpsSaveOutcome, SealsStatus, Source } from '@/lib/image-edit'
import { invoke, listen } from '@/lib/wails'

// ---------- 能不能用 ----------

/** 这里能修图：在客户端里、客户端有能力 imageops。 */
export function imageEditAvailable(): boolean {
  return shellHas('imageops')
}

/** 不能修图时给人看的话：浏览器里"请在客户端中使用"，客户端太旧"请升级客户端"。 */
export function imageEditUnavailableText(): string {
  return isShell() ? CLIENT_TOO_OLD : SHELL_ONLY
}

let models: Promise<ModelsStatus> | null = null

/**
 * 修图用的模型能不能用（文字增强要文字检测模型）。第一次调用要等模型加载完（可能一两秒），结果在这次会话里留着；
 * 调用失败（unsupported 等）当成用不了。
 */
export function modelsStatus(): Promise<ModelsStatus> {
  models ??= invoke<ModelsStatus>('imageops_models').then(
    (r) => ({ available: r?.available === true, reason: r?.reason || null }),
    () => ({ available: false, reason: null }),
  )
  return models
}

/** 问一次现在能不能找印章（壳每次都现问服务器，不在整个运行期记死）。调用失败（unsupported 等）当成不能。 */
export function fetchSealsStatus(): Promise<SealsStatus> {
  return invoke<SealsStatus>('imageops_seals').then(
    (r) => ({ available: r?.available === true, reason: r?.reason || null }),
    () => ({ available: false, reason: null }),
  )
}

// ---------- 桥 ----------

/**
 * 预览。fresh：让壳重读这一页的当前版本（它平时把读到的留 10 秒）——界面自己调接口出了新版本（恢复旧版本）之后的第一次
 * 预览带上，不然看到的还是旧的那一版。
 */
export function previewOps(source: Source, ops: Op[], fresh = false, beforeCrop = false) {
  return invoke<OpsPreview>('imageops_preview', { source, ops, ...(fresh ? { fresh: true } : {}), ...(beforeCrop ? { beforeCrop: true } : {}) })
}

/** 保存一页：壳生成、上传，期间的 `imageedit:progress` 转给 onProgress。命令本身失败时抛出 ShellError（带 code）。 */
export async function saveOps(
  args: { fileId: string; expectedVersionNo: number; ops: Op[] },
  onProgress: (p: EditProgress) => void = () => {},
): Promise<OpsSaveOutcome> {
  const unlisten = await listen<EditProgress>('imageedit:progress', (p) => {
    if (p.file_id === args.fileId) onProgress(p)
  }).catch(() => null)
  try {
    return await invoke<OpsSaveOutcome>('imageops_save', { ...args })
  } finally {
    unlisten?.()
  }
}

/** 某个版本本来的样子（历史版本里点一版）。 */
export function previewSnapshot(fileId: string, snapshotId: string) {
  return invoke<EditPreview>('imageedit_preview', { fileId, snapshotId, settings: {} })
}

/** 系统对话框选本机图片（多个文件，或一个文件夹里直接放的）。 */
export function pickLocal(mode: 'files' | 'folder') {
  return invoke<LocalPick>('imageops_pick_local', { mode })
}

/** 取走拖进图像处理页的本机图片（事件 `imageops:drop` 之后调；文件夹换成直接放在里面的文件）。没有时 `cancelled`。 */
export function takeDrop() {
  return invoke<LocalPick>('imageops_take_drop')
}

/** 有文件从系统拖进了图像处理页（落点是写了 `data-file-drop-target="image-local"` 的元素）。返回取消订阅的函数。 */
export function onLocalDrop(handler: () => void) {
  return listen<{ count: number }>('imageops:drop', () => handler())
}

export function clearLocal() {
  return invoke<null>('imageops_local_clear')
}

/** 本机图片的缩略图地址。 */
export function localThumbSrc(localId: string): string {
  return `/shell/img/local/${localId}.jpg`
}

/** 系统对话框选本机的输出文件夹。 */
export function pickOutputDir() {
  return invoke<{ cancelled: boolean; dir_token: string | null; path: string | null }>('imageops_pick_output_dir')
}
