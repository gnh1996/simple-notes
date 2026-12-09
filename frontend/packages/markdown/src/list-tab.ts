/**
 * 列表内 Tab / Shift+Tab 缩进。
 *
 * Vditor 4.0.1 只在「光标位于列表项首字符」或「存在选区」时才把 Tab 交给列表缩进
 * （`fixBrowserBehavior.ts` 的 `fixList`）；光标在句子中间 / 行尾时 Tab 会落回浏览器
 * 默认行为，桌面端表现为「按了没反应」（焦点被 Tab 移出编辑器）。
 *
 * 这里不重写缩进逻辑：在 Vditor 处理按键之前，把光标临时对齐到 Vditor 认可的首字符位置，
 * 让它自己完成 `listIndent` / `listOutdent`，随后把光标恢复到原来的字符偏移。
 * 因此首字符位置的原生行为、任务列表、松散列表、多行列表都由 Vditor 自己保证。
 */

interface CaretPoint {
  node: Node
  offset: number
}

function elementOf(node: Node | null): Element | null {
  if (!node) {
    return null
  }
  return node.nodeType === Node.ELEMENT_NODE ? (node as Element) : node.parentElement
}

/** 光标所在的列表项；只认 IR / WYSIWYG 编辑区，不含预览。 */
function listItemAt(node: Node | null): HTMLElement | null {
  const li = elementOf(node)?.closest('li')
  if (!li || !li.closest('.vditor-ir, .vditor-wysiwyg')) {
    return null
  }
  return li as HTMLElement
}

/** 表格单元格、代码块、预览块有自己的 Tab 语义，不参与列表缩进。 */
function hasOwnTabScope(node: Node, li: HTMLElement): boolean {
  // 编辑区根节点本身就是 <pre class="vditor-reset">，不能把根也算作代码块。
  const blocked = elementOf(node)?.closest(
    'table, pre:not(.vditor-reset), .vditor-ir__preview, .vditor-wysiwyg__preview',
  )
  return Boolean(blocked && li.contains(blocked))
}

/** 只遍历当前列表项自己的文本（嵌套子列表的文本属于子列表项）。 */
function ownTextWalker(li: HTMLElement): TreeWalker {
  return document.createTreeWalker(li, NodeFilter.SHOW_TEXT, {
    acceptNode: (node) =>
      node.parentElement?.closest('li') === li ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_REJECT,
  })
}

/**
 * Vditor `fixList` 认作「首字符」的位置。
 *
 * - 普通 / 有序列表：首个文本节点 offset 0（该文本节点没有前兄弟）；
 * - 文本节点前有内联元素（图片等）：退回到 LI 本身 offset 0，Vditor 同样按首字符处理；
 * - 任务列表：复选框后的第一个空格之后（offset 1）。
 */
function listStartPoint(li: HTMLElement): CaretPoint {
  const first = ownTextWalker(li).nextNode() as Text | null
  if (!first) {
    return { node: li, offset: 0 }
  }
  if (li.classList.contains('vditor-task') && first.previousSibling?.nodeName === 'INPUT') {
    return { node: first, offset: Math.min(1, first.length) }
  }
  if (first.previousSibling) {
    return { node: li, offset: 0 }
  }
  return { node: first, offset: 0 }
}

/** 光标之前、列表项之内的字符数；缩进重排后用它找回光标。 */
function caretOffset(li: HTMLElement, range: Range): number {
  const probe = document.createRange()
  probe.selectNodeContents(li)
  probe.setEnd(range.startContainer, range.startOffset)
  return probe.toString().length
}

function pointAtOffset(li: HTMLElement, offset: number): CaretPoint {
  // 与 `caretOffset` 的 Range 文本顺序保持一致，包含列表项内嵌的子列表文本。
  const walker = document.createTreeWalker(li, NodeFilter.SHOW_TEXT)
  let remaining = offset
  let last: Text | null = null
  for (let node = walker.nextNode() as Text | null; node; node = walker.nextNode() as Text | null) {
    if (remaining <= node.length) {
      return { node, offset: remaining }
    }
    remaining -= node.length
    last = node
  }
  return last ? { node: last, offset: last.length } : { node: li, offset: 0 }
}

function restoreCaret(offset: number): void {
  const selection = document.getSelection()
  if (!selection || selection.rangeCount === 0) {
    return
  }
  const li = listItemAt(selection.getRangeAt(0).startContainer)
  if (!li) {
    return
  }
  const point = pointAtOffset(li, offset)
  const range = document.createRange()
  range.setStart(point.node, point.offset)
  range.collapse(true)
  selection.removeAllRanges()
  selection.addRange(range)
}

/**
 * 作为 Vditor `keydown` 回调使用：先于 Vditor 自己的列表 Tab 逻辑执行。
 * 有选区时保持原样，让 Vditor 的多行缩进逻辑生效。
 */
export function normalizeListTab(event: KeyboardEvent): void {
  if (
    event.key !== 'Tab' ||
    event.defaultPrevented ||
    event.ctrlKey ||
    event.metaKey ||
    event.altKey ||
    event.isComposing
  ) {
    return
  }
  const target = elementOf(event.target as Node)
  // SV 模式的 textarea 不参与；同时避免切到 SV 后误缩进隐藏的 IR 内容。
  if (!target?.closest('.vditor-ir, .vditor-wysiwyg')) {
    return
  }
  const selection = document.getSelection()
  if (!selection || selection.rangeCount === 0) {
    return
  }
  const range = selection.getRangeAt(0)
  if (!range.collapsed) {
    return
  }
  const li = listItemAt(range.startContainer)
  if (!li || hasOwnTabScope(range.startContainer, li)) {
    return
  }

  const offset = caretOffset(li, range)
  const start = listStartPoint(li)
  const normalized = document.createRange()
  normalized.setStart(start.node, start.offset)
  normalized.collapse(true)
  selection.removeAllRanges()
  selection.addRange(normalized)
  // Vditor 同步重排列表，事件处理结束后再把光标放回原字符位置。
  window.setTimeout(() => restoreCaret(offset), 0)
}
