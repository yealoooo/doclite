// 编辑器里冒烟脚本（scripts/shots/image-edit.mjs）也要比对的几句话。这个文件不 import 别的，Node 能直接读。

/** 一键处理的清单上，还没算过的一步写的字。 */
export const DOC_PART_UNAPPLIED = '点"应用"后显示'

/** 有改了还没应用的参数时不能保存、批量、存为流程（存的会是没预览过的参数）。 */
export const PENDING_BLOCKED = '还有没应用的改动，先应用或放弃'
