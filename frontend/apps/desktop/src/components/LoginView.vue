<script setup lang="ts">
import { Service as AuthService } from '../../bindings/cc.naihao/simplenotes/desktop/internal/auth'
import type { Session } from '../../bindings/cc.naihao/simplenotes/desktop/internal/auth/models'
import { describeError } from '../lib/errors'
import { logError } from '../lib/logger'
import { onBeforeUnmount, onMounted, ref } from 'vue'

const emit = defineEmits<{
  'logged-in': [session: Session]
  cancel: []
}>()

/** 关闭后保留服务器地址与用户名（不含密码），避免误关一次就要重填。 */
const DRAFT_KEY = 'sn.desktop.login'

const serverUrl = ref('http://localhost:8080')
const username = ref('')
const password = ref('')
const busy = ref(false)
const error = ref('')

function loadDraft(): void {
  try {
    const raw = localStorage.getItem(DRAFT_KEY)
    if (!raw) {
      return
    }
    const draft: unknown = JSON.parse(raw)
    if (!draft || typeof draft !== 'object') {
      return
    }
    const { serverUrl: url, username: name } = draft as Record<string, unknown>
    if (typeof url === 'string') {
      serverUrl.value = url
    }
    if (typeof name === 'string') {
      username.value = name
    }
  } catch {
    // 草稿损坏或存储不可用时忽略，继续使用默认值。
  }
}

function saveDraft(): void {
  try {
    localStorage.setItem(DRAFT_KEY, JSON.stringify({ serverUrl: serverUrl.value, username: username.value }))
  } catch {
    // 存储不可用时不阻塞关闭。
  }
}

/** 登录请求进行中不允许关闭，避免"已经关了却又登录成功"。 */
function cancel(): void {
  if (busy.value) {
    return
  }
  emit('cancel')
}

/** 应用级 Esc 已消费的浮层（右键菜单 / 快速打开等）会 preventDefault，这里不再重复关闭。 */
function onKeydown(event: KeyboardEvent): void {
  if (event.key !== 'Escape' || event.defaultPrevented || busy.value) {
    return
  }
  event.preventDefault()
  emit('cancel')
}

onMounted(() => {
  loadDraft()
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  saveDraft()
  window.removeEventListener('keydown', onKeydown)
})

async function submit(): Promise<void> {
  if (busy.value) {
    return
  }
  busy.value = true
  error.value = ''
  try {
    const session = await AuthService.Login({
      serverUrl: serverUrl.value,
      username: username.value,
      password: password.value,
    })
    if (!session) {
      error.value = '登录失败：未返回会话'
      return
    }
    emit('logged-in', session)
  } catch (err) {
    const info = describeError(err, '登录失败')
    logError('auth.login', err, info.message)
    error.value = info.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="w-full text-app-fg">
    <form
      class="relative w-full max-w-md rounded-xl border border-app-border bg-app-panel p-6 shadow-sm"
      @submit.prevent="submit"
    >
      <button
        class="absolute right-2 top-2 rounded p-1.5 text-app-muted hover:bg-app-bg hover:text-app-fg disabled:opacity-40"
        type="button"
        title="关闭"
        aria-label="关闭登录"
        :disabled="busy"
        @click="cancel"
      >
        ✕
      </button>

      <h1 class="pr-8 text-lg font-semibold">登录并同步</h1>
      <p class="mt-1 text-xs text-app-muted">
        登录后只同步索引（标题 / 文件夹），打开某篇才拉取正文；本地笔记与文件不受影响。
      </p>

      <label class="mt-5 block text-xs text-app-muted">
        服务器地址
        <input
          v-model="serverUrl"
          class="mt-1 w-full rounded border border-app-border bg-app-bg px-3 py-2 text-sm text-app-fg outline-none focus:border-brand-400"
          placeholder="http://localhost:8080"
          autocomplete="off"
          spellcheck="false"
        />
      </label>

      <label class="mt-3 block text-xs text-app-muted">
        用户名
        <input
          v-model="username"
          class="mt-1 w-full rounded border border-app-border bg-app-bg px-3 py-2 text-sm text-app-fg outline-none focus:border-brand-400"
          autocomplete="username"
        />
      </label>

      <label class="mt-3 block text-xs text-app-muted">
        密码
        <input
          v-model="password"
          type="password"
          class="mt-1 w-full rounded border border-app-border bg-app-bg px-3 py-2 text-sm text-app-fg outline-none focus:border-brand-400"
          autocomplete="current-password"
        />
      </label>

      <button
        class="mt-5 w-full rounded bg-brand-500 px-3 py-2 text-sm font-medium text-white hover:bg-brand-400 disabled:opacity-60"
        type="submit"
        :disabled="busy"
      >
        {{ busy ? '登录中…' : '登录' }}
      </button>

      <p v-if="error" class="mt-3 text-xs text-red-400">{{ error }}</p>

      <button
        class="mt-3 w-full rounded border border-app-border px-3 py-2 text-xs text-app-muted hover:bg-app-bg disabled:opacity-60"
        type="button"
        :disabled="busy"
        @click="cancel"
      >
        继续使用本地模式
      </button>

      <p class="mt-4 text-[11px] leading-relaxed text-app-muted">
        地址可填 <code>http://host:port</code>，会自动补 <code>/api</code>；令牌只存本地
        SQLite，不会进入页面脚本。
      </p>
    </form>
  </div>
</template>
