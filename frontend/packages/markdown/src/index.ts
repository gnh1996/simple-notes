import DOMPurify from 'dompurify'
import type Vditor from 'vditor'
import { normalizeListTab } from './list-tab'

/** Vditor 编辑器选项（从 Vditor 构造器推导，避免复制一份类型）。 */
export type VditorEditorOptions = NonNullable<ConstructorParameters<typeof Vditor>[1]>
/** Vditor 静态预览选项。 */
export type VditorPreviewOptions = NonNullable<Parameters<typeof Vditor.preview>[2]>

/**
 * 方言 v2 的单一语义源（docs/markdown-dialect.md）。
 *
 * 允许数学、emoji、安全行内 HTML、脚注/上下标/mark；禁止未收的图表扩展。
 * 编辑器预览与博客发布都从这份配置取，避免两端漂移。
 */
export const vditorMarkdown = {
  autoSpace: false,
  callout: true,
  inlineMath: true,
  paragraphBeginningSpace: false,
  fixTermTypo: false,
  toc: false,
  footnotes: true,
  imageCaption: false,
  codeBlockPreview: true,
  mathBlockPreview: true,
  sanitize: true,
  linkBase: '',
  linkPrefix: '',
  listStyle: false,
  mark: true,
  gfmAutoLink: true,
  sup: true,
  sub: true,
} as const

/** `fillWidth` 时用的等效「无上限」宽度：远大于任何窗口，让 Vditor 只保留最小内边距。 */
const UNBOUNDED_PREVIEW_WIDTH = 100_000

export const vditorHljs = {
  enable: true,
  lineNumber: false,
} as const

export const vditorMath = {
  engine: 'KaTeX',
} as const

/**
 * 桌面端精简工具栏（`docs/desktop-layout.md` §2.7）。
 *
 * Vditor 默认工具栏在约 900px 以下会换行：桌面端 1180 窗口 + 440 资料库时正文只有 738px，
 * 换行会白吃 35px 并出现「计数器掉到第二行」的错位。这里只保留写作高频项，
 * 最窄约 480px 仍单行。record / outline / export / fullscreen / info / help 不保留
 * 也不做等价入口，理由见 `docs/desktop-layout.md` §2.7.3（涉及外部设备 / 文件落盘 /
 * 额外推挤面板的入口一律走受控的 `⋯` 菜单或专门设计，不放工具栏）。
 * admin 仍使用 Vditor 默认全量工具栏，不引用本常量。
 */
export const compactEditorToolbar = [
  'head',
  'bold',
  'italic',
  'strike',
  '|',
  'link',
  'list',
  'ordered-list',
  'check',
  'quote',
  '|',
  'code',
  'inline-code',
  'table',
  '|',
  'upload',
  '|',
  'undo',
  'redo',
  'edit-mode',
] as const

/** 渲染前的 HTML 清洗；KaTeX / Mermaid 在清洗之后生成，不会被误删。 */
export function sanitizeHtml(html: string): string {
  return DOMPurify.sanitize(html, {
    USE_PROFILES: { html: true },
    FORBID_TAGS: ['style', 'form', 'textarea', 'select', 'option', 'button', 'iframe', 'object', 'embed', 'link', 'meta'],
    FORBID_ATTR: ['srcdoc', 'formaction'],
    ADD_ATTR: ['target', 'rel', 'disabled', 'checked', 'type'],
    ALLOW_DATA_ATTR: true,
  })
}

export interface EditorSetup {
  cdn: string
  value: string
  theme: 'light' | 'dark'
  cacheId: string
  placeholder?: string
  height?: number | string
  minHeight?: number
  onInput?: (value: string) => void
  /** 返回插入编辑器的 Markdown 片段（通常是图片语法）。 */
  onUpload?: (files: File[]) => Promise<string | null>
  /** 相对链接 / 图片的解析基准（桌面端本地文件 / 本地笔记使用）。 */
  linkBase?: string
  uploadAccept?: string
  uploadMax?: number
  uploadMultiple?: boolean
  /** 自定义工具栏项；不传则使用 Vditor 全量默认工具栏（admin）。 */
  toolbar?: readonly string[]
  /** 是否显示 Vditor 右下角计数器；默认显示，桌面端关闭（字数由状态栏承担）。 */
  counter?: boolean
  /** 按键回调；默认已包含列表 Tab 缩进修正，传参时两者都会执行。 */
  keydown?: (event: KeyboardEvent) => void
  /**
   * 关闭 Vditor 自带的正文最大宽度（默认 800px，靠左右内边距居中）。
   *
   * 桌面端由 `DocumentView` 的宽度模式（限宽 / 全宽）决定列宽，若保留 Vditor 的
   * 800px 上限，全宽只会把卡片撑宽而正文仍停在 800px（且切换列宽不会重算内边距）。
   */
  fillWidth?: boolean
}

export function createEditorOptions(setup: EditorSetup): VditorEditorOptions {
  const options: VditorEditorOptions = {
    cdn: setup.cdn,
    value: setup.value,
    mode: 'ir',
    height: setup.height ?? '100%',
    minHeight: setup.minHeight,
    placeholder: setup.placeholder,
    lang: 'zh_CN',
    theme: setup.theme === 'dark' ? 'dark' : 'classic',
    cache: { id: setup.cacheId, enable: false },
    toolbarConfig: { pin: true },
    counter: { enable: setup.counter ?? true, type: 'text' },
    preview: {
      delay: 200,
      // `fillWidth` 时给一个大于任何窗口的值，让 Vditor 的居中内边距退化成最小 35px。
      ...(setup.fillWidth ? { maxWidth: UNBOUNDED_PREVIEW_WIDTH } : {}),
      hljs: {
        ...vditorHljs,
        style: setup.theme === 'dark' ? 'github-dark' : 'github',
      },
      math: vditorMath,
      markdown: setup.linkBase ? { ...vditorMarkdown, linkBase: setup.linkBase } : vditorMarkdown,
      theme: { current: setup.theme },
      transform: sanitizeHtml,
    },
  }

  if (setup.onInput) {
    options.input = setup.onInput
  }

  options.keydown = (event) => {
    // 先于 Vditor 自身的列表 Tab 处理执行（v4.0.1 只在首字符 / 有选区时缩进）。
    normalizeListTab(event)
    setup.keydown?.(event)
  }

  if (setup.toolbar) {
    options.toolbar = [...setup.toolbar]
  }

  // 注意：不能把 upload 设为 undefined；Vditor 的 options merge 会因该键存在而初始化失败。
  if (setup.onUpload) {
    options.upload = {
      url: '',
      // Vditor 的 handler 类型把 Promise<string> / Promise<null> 拆成联合，无法直接表达
      // Promise<string | null>；运行时两种返回值都支持，这里只做类型收口。
      handler: ((files: File[]) => setup.onUpload!(files)) as NonNullable<VditorEditorOptions['upload']>['handler'],
      ...(setup.uploadAccept ? { accept: setup.uploadAccept } : {}),
      ...(setup.uploadMax ? { max: setup.uploadMax } : {}),
      ...(setup.uploadMultiple !== undefined ? { multiple: setup.uploadMultiple } : {}),
    }
  }

  return options
}

export function createPreviewOptions(options: {
  cdn: string
  theme: 'light' | 'dark'
}): VditorPreviewOptions {
  return {
    cdn: options.cdn,
    mode: options.theme,
    anchor: 0,
    lang: 'zh_CN',
    icon: 'ant',
    hljs: {
      ...vditorHljs,
      style: options.theme === 'dark' ? 'github-dark' : 'github',
    },
    math: vditorMath,
    markdown: vditorMarkdown,
    theme: { current: options.theme },
    transform: sanitizeHtml,
  }
}

