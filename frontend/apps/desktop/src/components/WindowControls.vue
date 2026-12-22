<script setup lang="ts">
defineProps<{
  /** 最大化状态：决定显示「最大化」还是「还原」图标。 */
  maximised: boolean
}>()

const emit = defineEmits<{
  minimise: []
  'toggle-maximise': []
  close: []
}>()
</script>

<template>
  <div class="sn-no-drag -mr-3 flex h-11 shrink-0 items-stretch">
    <button
      class="flex h-11 w-11 items-center justify-center text-app-muted transition-colors hover:bg-app-panel hover:text-app-fg"
      type="button"
      title="最小化"
      aria-label="最小化"
      @click="emit('minimise')"
    >
      <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
        <path d="M1.5 6h9" fill="none" stroke="currentColor" stroke-width="1" stroke-linecap="round" />
      </svg>
    </button>
    <button
      class="flex h-11 w-11 items-center justify-center text-app-muted transition-colors hover:bg-app-panel hover:text-app-fg"
      type="button"
      :title="maximised ? '还原' : '最大化'"
      :aria-label="maximised ? '还原' : '最大化'"
      @click="emit('toggle-maximise')"
    >
      <svg v-if="maximised" width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
        <rect x="1.5" y="3.5" width="7" height="7" fill="none" stroke="currentColor" stroke-width="1" />
        <path d="M3.5 3.5V1.5h7v7h-2" fill="none" stroke="currentColor" stroke-width="1" />
      </svg>
      <svg v-else width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
        <rect x="1.5" y="1.5" width="9" height="9" fill="none" stroke="currentColor" stroke-width="1" />
      </svg>
    </button>
    <button
      class="flex h-11 w-11 items-center justify-center text-app-muted transition-colors hover:bg-red-600 hover:text-white"
      type="button"
      title="关闭"
      aria-label="关闭"
      @click="emit('close')"
    >
      <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
        <path d="M2 2l8 8M10 2l-8 8" fill="none" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" />
      </svg>
    </button>
  </div>
</template>
