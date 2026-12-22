import { Events, System, Window } from '@wailsio/runtime'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export type WindowPlatform = 'windows' | 'darwin' | 'linux' | 'browser'

function detectPlatform(): WindowPlatform {
  if (System.IsWindows()) {
    return 'windows'
  }
  if (System.IsMac()) {
    return 'darwin'
  }
  if (System.IsLinux()) {
    return 'linux'
  }
  return 'browser'
}

/**
 * 自绘窗口标题栏（docs/desktop-layout.md §7.1）：
 *
 * - Windows / Linux：窗口 Frameless，由 AppHeader 承担拖拽，右上角自绘最小化 / 最大化 / 关闭；
 *   双击标题栏非交互区切换最大化（Wails 只在 macOS 上接管双击并发送 `wails:drag:doubleclick`）。
 * - macOS：隐藏原生标题栏但仍保留系统红绿灯，不绘制自定义窗口按钮。
 * - 浏览器预览（pnpm dev:desktop）：无 Wails 运行时，不显示窗口按钮，相关调用全部静默跳过。
 *
 * 注意：Wails v3 在页面加载完成后才通过 `runtime.Core` 注入 `window._wails.environment`
 * （Linux 的 `WindowLoadFinished` / Windows 的 `navigationCompleted`），早于组件 setup 时
 * `System.IsLinux()` 等会返回 false；必须监听 `wails:runtime-config-ready` 重新识别平台。
 */
export function useWindowChrome() {
  const platform = ref<WindowPlatform>(detectPlatform())
  const isMac = computed(() => platform.value === 'darwin')
  const showsWindowControls = computed(() => platform.value === 'windows' || platform.value === 'linux')
  const maximised = ref(false)
  let offEvents: Array<() => void> = []
  let platformTimer: number | undefined
  let mounted = false

  function refreshMaximised(): void {
    if (!showsWindowControls.value) {
      return
    }
    void Window.IsMaximised()
      .then((value) => {
        maximised.value = value
      })
      .catch(() => {
        // 窗口已销毁或浏览器预览时忽略
      })
  }

  function bindWindowEvents(): void {
    if (!showsWindowControls.value || offEvents.length > 0) {
      return
    }
    refreshMaximised()
    offEvents = [
      Events.On('common:WindowMaximise', () => {
        maximised.value = true
      }),
      Events.On('common:WindowUnMaximise', refreshMaximised),
      Events.On('common:WindowRestore', refreshMaximised),
    ]
  }

  function syncPlatform(): void {
    const next = detectPlatform()
    if (next !== platform.value) {
      platform.value = next
    }
    if (mounted) {
      bindWindowEvents()
    }
  }

  onMounted(() => {
    mounted = true
    syncPlatform()
    window.addEventListener('wails:runtime-config-ready', syncPlatform)
    // 兜底：个别平台注入时机早于/晚于该事件时，短暂轮询直到拿到平台。
    if (platform.value === 'browser') {
      let polls = 0
      platformTimer = window.setInterval(() => {
        syncPlatform()
        if (platform.value !== 'browser' || ++polls > 100) {
          window.clearInterval(platformTimer)
          platformTimer = undefined
        }
      }, 50)
    }
  })

  onBeforeUnmount(() => {
    window.removeEventListener('wails:runtime-config-ready', syncPlatform)
    if (platformTimer !== undefined) {
      window.clearInterval(platformTimer)
      platformTimer = undefined
    }
    for (const off of offEvents) {
      off()
    }
    offEvents = []
  })

  function minimise(): void {
    if (!showsWindowControls.value) {
      return
    }
    void Window.Minimise().catch(() => {})
  }

  async function toggleMaximise(): Promise<void> {
    if (!showsWindowControls.value) {
      return
    }
    try {
      await Window.ToggleMaximise()
      maximised.value = await Window.IsMaximised()
    } catch {
      // 窗口已销毁或浏览器预览时忽略
    }
  }

  /** 关闭仍走 Wails 的 WindowClosing 钩子：有未保存文件时由前端确认框接管。 */
  function closeWindow(): void {
    if (!showsWindowControls.value) {
      return
    }
    void Window.Close().catch(() => {})
  }

  function onTitlebarDoubleClick(event: MouseEvent): void {
    if (!showsWindowControls.value) {
      return
    }
    const target = event.target
    if (target instanceof Element && target.closest('button, input, textarea, select, a, .sn-no-drag')) {
      return
    }
    void toggleMaximise()
  }

  return {
    platform,
    isMac,
    showsWindowControls,
    maximised,
    minimise,
    toggleMaximise,
    closeWindow,
    onTitlebarDoubleClick,
  }
}
