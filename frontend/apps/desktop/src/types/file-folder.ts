import type { FolderEntry, FolderRoot } from '../../bindings/cc.naihao/simplenotes/desktop/internal/localfile/models'

export type { FolderEntry, FolderRoot }

/** 资料库「文件夹」页签里的一行；目录可展开，空 / 提示行不可交互（docs/desktop-local-file.md §3.10）。 */
export interface FolderTreeNode extends FolderEntry {
  depth: number
  expanded: boolean
  loading: boolean
  error?: string
  /** 空目录 / 截断 / 层级过深等提示行。 */
  hint?: boolean
  /** 目录加载失败或层级上限的说明。 */
  message?: string
}
