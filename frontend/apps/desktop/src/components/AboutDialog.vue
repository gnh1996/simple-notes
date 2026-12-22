<script setup lang="ts">
import type { VersionInfo } from '../../bindings/cc.naihao/simplenotes/desktop/internal/system/models'
import { formatBuildTime } from '@simple-notes/shared'
import { computed, onMounted, onUnmounted } from 'vue'

const props = defineProps<{
  open: boolean
  /** 桌面端版本（system.Status.version；dev 构建为 0.0.0-dev）。 */
  version: string
  /** 桌面端构建时间（构建注入；dev / 未知时为 unknown）。 */
  buildTime: string
  /** 服务端版本信息；未登录或取不到时为 null。 */
  server: VersionInfo | null
}>()

const emit = defineEmits<{ close: [] }>()

const appVersion = computed(() => `v${props.version || '0.0.0-dev'}`)
const appBuildTime = computed(() => formatBuildTime(props.buildTime) || '未知')
const serverVersion = computed(() => (props.server?.version ? `v${props.server.version}` : '未知（未连接）'))
const serverBuildTime = computed(() => formatBuildTime(props.server?.buildTime) || '未知')

function close(): void {
  emit('close')
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && props.open) {
    close()
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div v-if="open" class="sn-no-drag fixed inset-0 z-[60] flex items-center justify-center bg-black/60 p-6" @click.self="close">
    <div class="w-full max-w-sm rounded-xl border border-app-border bg-app-panel shadow-xl">
      <header class="flex items-center justify-between gap-4 border-b border-app-border px-4 py-3">
        <h3 class="text-sm font-medium">关于 Simple Notes</h3>
        <button class="shrink-0 rounded border border-app-border px-2 py-1 text-xs hover:bg-app-bg" type="button" @click="close">
          关闭
        </button>
      </header>

      <dl class="space-y-2 px-4 py-3 text-xs">
        <div class="flex items-baseline justify-between gap-4">
          <dt class="shrink-0 text-app-muted">桌面端版本</dt>
          <dd class="break-all font-mono">{{ appVersion }}</dd>
        </div>
        <div class="flex items-baseline justify-between gap-4">
          <dt class="shrink-0 text-app-muted">桌面端构建时间</dt>
          <dd class="break-all font-mono">{{ appBuildTime }}</dd>
        </div>
        <div class="my-1 border-t border-app-border" />
        <div class="flex items-baseline justify-between gap-4">
          <dt class="shrink-0 text-app-muted">服务端版本</dt>
          <dd class="break-all font-mono">{{ serverVersion }}</dd>
        </div>
        <div class="flex items-baseline justify-between gap-4">
          <dt class="shrink-0 text-app-muted">服务端构建时间</dt>
          <dd class="break-all font-mono">{{ serverBuildTime }}</dd>
        </div>
      </dl>

      <p class="border-t border-app-border px-4 py-2 text-[10px] leading-relaxed text-app-muted">
        版本来自构建时的 git tag（本地开发为 0.0.0-dev）；此处只做展示。
      </p>
    </div>
  </div>
</template>
