// 防旧响应（只认最后一次）：同一件事连着发了几次请求，只用最后一次的结果，前面的回来了也丢掉。代替手写的 `++seq` 计数器。
//
//   const settingsReq = latestOnly()
//   async function load() {
//     const isLatest = settingsReq.next()   // 之前在途的都作废
//     const res = await get()
//     if (isLatest()) settings.value = res
//   }
//   settingsReq.cancel()                   // 不再要在途的（换了文件、卸载）

export interface LatestOnly {
  /** 开始新的一次（之前在途的都作废），返回"这一次还是最新的吗"。 */
  next(): () => boolean
  /** 作废在途的（之后回来的都不用）。 */
  cancel(): void
}

export function latestOnly(): LatestOnly {
  let seq = 0
  return {
    next() {
      const my = ++seq
      return () => my === seq
    },
    cancel() {
      seq++
    },
  }
}
