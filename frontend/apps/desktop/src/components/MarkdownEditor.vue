<script setup lang="ts">
import { compactEditorToolbar, createEditorOptions, sanitizeHtml } from '@simple-notes/markdown'
import { TableColumnResize } from '@simple-notes/markdown/table-resize'
import 'vditor/dist/index.css'
import Vditor from 'vditor'
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

// 桌面端编辑器 POC：与 admin / blog 同源的 Vditor + Lute（方言 v2）。
// 资源由 `pnpm sync:vditor` 自托管到 public/vditor，禁止公共 CDN。
interface MediaContext {
  target: 'file' | 'local' | 'server'
  token?: string
}

const props = defineProps<{
  modelValue: string
  theme: 'light' | 'dark'
  placeholder?: string
  resetKey?: string
  scrollTop?: number
  linkBase?: string
  mediaContext?: MediaContext | null
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  scroll: [top: number]
}>()

const host = ref<HTMLDivElement>()
let editor: Vditor | undefined
let resize: TableColumnResize | undefined
let scrollEl: HTMLElement | undefined
let ready = false
let syncing = false
let restoring = false
let pendingValue: string | undefined

function cdn(): string {
  return `${import.meta.env.BASE_URL}vditor`.replace(/\/$/, '')
}

function bindScroll(): void {
  scrollEl = host.value?.querySelector('.vditor-ir .vditor-reset') as HTMLElement | undefined
  scrollEl?.addEventListener('scroll', onScroll, { passive: true })
}

function unbindScroll(): void {
  scrollEl?.removeEventListener('scroll', onScroll)
  scrollEl = undefined
}

function onScroll(): void {
  if (!syncing && !restoring) {
    emit('scroll', scrollEl?.scrollTop ?? 0)
  }
}

function applyScroll(): void {
  const top = props.scrollTop ?? 0
  if (!scrollEl) {
    return
  }
  restoring = true
  requestAnimationFrame(() => {
    if (scrollEl) {
      scrollEl.scrollTop = top
    }
    requestAnimationFrame(() => {
      restoring = false
    })
  })
}

function applyLinkBase(): void {
  const lute = (editor as unknown as { vditor?: { lute?: { SetLinkBase?: (value: string) => void } } } | undefined)?.vditor
    ?.lute
  lute?.SetLinkBase?.(props.linkBase ?? '')
}

function replaceContent(value: string): void {
  if (!editor) {
    pendingValue = value
    return
  }
  applyLinkBase()
  syncing = true
  // 外部整体替换内容（换标签 / 冲突处理）= 换了一篇文档：清空撤销栈，列宽回到自动布局。
  editor.setValue(value, true)
  resize?.reset()
  syncing = false
  if (!scrollEl || !host.value?.contains(scrollEl)) {
    unbindScroll()
    bindScroll()
  }
  applyScroll()
}

interface ImportedImage {
  ref: string
  url: string
  alt?: string
}

async function uploadImage(file: File): Promise<ImportedImage> {
  const context = props.mediaContext
  if (!context) {
    throw new Error('当前文档不支持插入图片')
  }
  const params = new URLSearchParams({ target: context.target, name: file.name || 'image' })
  if (context.token) {
    params.set('token', context.token)
  }
  const base = import.meta.env.BASE_URL.endsWith('/') ? import.meta.env.BASE_URL : `${import.meta.env.BASE_URL}/`
  const response = await fetch(`${base}__media/import?${params.toString()}`, {
    method: 'POST',
    headers: { 'Content-Type': file.type || 'application/octet-stream' },
    body: file,
  })
  const raw = await response.text()
  let payload: (ImportedImage & { message?: string }) | null = null
  try {
    payload = raw ? JSON.parse(raw) : null
  } catch {
    payload = null
  }
  if (!response.ok) {
    throw new Error(payload?.message || `图片导入失败（HTTP ${response.status}）`)
  }
  if (!payload?.ref) {
    throw new Error('图片导入失败')
  }
  return payload
}

async function insertUploaded(files: File[]): Promise<string | null> {
  const snippets: string[] = []
  try {
    for (const file of files) {
      const item = await uploadImage(file)
      snippets.push(`![${item.alt ?? ''}](${item.ref})`)
    }
  } catch (error) {
    return String(error instanceof Error ? error.message : error)
  }
  if (snippets.length && editor) {
    editor.insertValue(snippets.join('\n'), true)
  }
  return null
}

function create(): void {
  if (!host.value) {
    return
  }
  editor = new Vditor(host.value, {
    ...createEditorOptions({
      cdn: cdn(),
      value: props.modelValue,
      theme: props.theme,
      cacheId: 'simple-notes-desktop',
      placeholder: props.placeholder,
      height: '100%',
      linkBase: props.linkBase,
      onUpload: insertUploaded,
      uploadAccept: 'image/png,image/jpeg,image/gif,image/webp,image/avif',
      uploadMax: 20 * 1024 * 1024,
      uploadMultiple: true,
      // 桌面端正文列宽由 `DocumentView` 的宽度模式控制（限宽 960 / 全宽），
      // 关闭 Vditor 内置的 800px 居中，否则全宽只会加内边距、正文不变宽。
      fillWidth: true,
      // 桌面端正文窄（1180 + 资料库时约 738px），用精简单行工具栏避免换行；
      // 字数只在状态栏显示一次，编辑器不再挂计数器。
      toolbar: compactEditorToolbar,
      counter: false,
      onInput: (value) => {
        if (syncing) {
          return
        }
        emit('update:modelValue', value)
      },
    }),
    after: () => {
      ready = true
      bindScroll()
      applyLinkBase()
      if (pendingValue !== undefined && editor && pendingValue !== editor.getValue()) {
        replaceContent(pendingValue)
      } else if (props.linkBase) {
        // 初始化期间 mediaToken 可能才到位；用最终 linkBase 重渲染一次图片。
        replaceContent(props.modelValue)
      }
      pendingValue = undefined
      applyScroll()
    },
  })
}

onMounted(() => {
  create()
  if (host.value) {
    resize = new TableColumnResize(host.value)
  }
  host.value?.addEventListener('paste', onPaste, true)
})

onBeforeUnmount(() => {
  host.value?.removeEventListener('paste', onPaste, true)
  unbindScroll()
  resize?.destroy()
  resize = undefined
  editor?.destroy()
  editor = undefined
})

watch(
  () => props.modelValue,
  (value) => {
    if (!ready || !editor) {
      pendingValue = value
      return
    }
    if (value === editor.getValue()) {
      return
    }
    replaceContent(value)
  },
)

watch(
  () => props.resetKey,
  async () => {
    await nextTick()
    if (!ready || !editor) {
      return
    }
    // 即使两篇内容相同也要清空撤销栈，避免 A 标签的撤销影响 B。
    replaceContent(props.modelValue)
  },
)

watch(
  () => props.linkBase,
  () => {
    if (!ready || !editor) {
      return
    }
    replaceContent(props.modelValue)
  },
)

watch(
  () => props.theme,
  (theme) => {
    editor?.setTheme(theme === 'dark' ? 'dark' : 'classic', theme, 'github')
  },
)

function onPaste(event: ClipboardEvent): void {
  const html = event.clipboardData?.getData('text/html')
  if (html) {
    event.clipboardData?.setData('text/html', sanitizeHtml(html))
  }
}

/**
 * 右键菜单的「粘贴」只有纯文本（来自 Go 剪贴板），这里合成 paste 事件复用 Vditor
 * 的粘贴管线：与 Ctrl+V 一样按 Markdown 解析、清洗并计入撤销栈，而不是用 insertText
 * 直接插入字面量。返回 false 时由调用方回退到普通文本插入。
 */
function pasteText(text: string): boolean {
  if (!ready || !editor) {
    return false
  }
  const data = new DataTransfer()
  data.setData('text/plain', text)
  const event = new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true })
  if (!event.clipboardData) {
    // 极少数环境不支持合成 clipboardData：退化为 Vditor 的 Markdown 插入。
    editor.insertMD(text)
    return true
  }
  // 真实粘贴的 event.target 是光标所在的最内层元素（代码块 / 段落），
  // Vditor 依赖它判断「粘贴在代码位置」等分支，这里保持一致。
  const anchor = window.getSelection()?.anchorNode
  const caret = anchor instanceof HTMLElement ? anchor : anchor?.parentElement
  const target =
    (caret && host.value?.contains(caret) ? caret : null) ??
    (host.value?.querySelector('.vditor-ir .vditor-reset, .vditor-wysiwyg .vditor-reset, .vditor-sv') as
      | HTMLElement
      | null)
  if (!target) {
    return false
  }
  target.dispatchEvent(event)
  return true
}

// 供导出（后续 PDF / 打印）复用：当前文档手动调整过的表格列宽（百分比，按表格序号）。
// 会话态数据，只存在编辑器的渲染层，getValue() / Markdown 正文不受影响。
defineExpose({
  // Vditor 的 input 回调会按 undoDelay 防抖；保存 / 切换 / 同步前读取实时值，避免最后一段输入丢失。
  getValue: () => editor?.getValue() ?? props.modelValue,
  getTableColumnWidths: () => resize?.getWidths() ?? [],
  getScrollTop: () => scrollEl?.scrollTop ?? 0,
  setScrollTop: (top: number) => {
    if (scrollEl) {
      scrollEl.scrollTop = top
    }
  },
  pasteText,
})
</script>

<template>
  <div ref="host" class="sn-editor" />
</template>

<style scoped>
/* 容器不再裁剪（工具栏气泡 / 下拉面板要能溢出卡片），因此不能给编辑器兜底 min-height，
   否则窗口较矮时编辑器会画到卡片外面去；高度完全由父级 flex 容器决定。 */
.sn-editor {
  height: 100%;
}

.sn-editor.vditor {
  border: 0;
  border-radius: 8px;
}
</style>
