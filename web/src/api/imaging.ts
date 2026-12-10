// 服务端图像接口的能力查询（requirements 5.14、5.11"双层 PDF"）：网页只用它看服务器能不能识别文字（新建导出时"双层 PDF"能不能选）。
// 修图、找印章的能力由客户端经壳问（client/BRIDGE.md），不走这里。

import { HANDLE_ALL, request } from './http'

/** 一项能力能不能用；不能用时 `reason` 是给人看的原因。 */
export interface Availability {
  available: boolean
  reason?: string
}

export interface ImagingCapabilities {
  /** 文字识别（导出双层 PDF 用，M27-2）；旧服务端没有这一项。 */
  ocr?: Availability & { version?: string }
}

/** GET /api/imaging/capabilities（菜单 image、files、scan、review、export 任一）。错误由调用方处理（不弹提示，403 也不走全局处理）。 */
export function fetchImagingCapabilities() {
  return request<ImagingCapabilities>('/api/imaging/capabilities', { handle: HANDLE_ALL, quiet403: true })
}
