<script setup lang="ts">
import type { FolderTreeNode } from '../types/file-folder'
import { fileKey } from '../types/document'

defineProps<{
  nodes: FolderTreeNode[]
  hasRoot: boolean
  rootExists: boolean
  loading: boolean
  error: string
  openKeys: string[]
  dirtyKeys: string[]
}>()

const emit = defineEmits<{
  select: [node: FolderTreeNode]
  toggle: [node: FolderTreeNode]
  contextmenu: [node: FolderTreeNode, event: MouseEvent]
}>()

function indent(depth: number): string {
  // 侧栏只有 280px：最多 5 级缩进，更深的层级走 tooltip。
  return `${(Math.min(depth, 5) - 1) * 10 + 4}px`
}

function onClick(node: FolderTreeNode): void {
  if (node.hint) {
    return
  }
  if (node.isDir) {
    emit('toggle', node)
    return
  }
  emit('select', node)
}

function onContextMenu(node: FolderTreeNode, event: MouseEvent): void {
  if (node.hint) {
    return
  }
  emit('contextmenu', node, event)
}
</script>

<template>
  <div class="px-1.5 py-2 text-[11px]">
    <p v-if="!hasRoot" class="px-1.5 py-2 leading-relaxed text-app-muted">
      还没有打开的文件夹；从左侧「打开文件夹…」开始。
    </p>
    <p v-else-if="error" class="px-1.5 py-2 leading-relaxed text-red-400">{{ error }}</p>
    <p v-else-if="!rootExists" class="px-1.5 py-2 leading-relaxed text-app-muted">
      文件夹不存在或无法访问，请检查路径或移除。
    </p>
    <p v-else-if="loading && !nodes.length" class="px-1.5 py-2 text-app-muted">正在读取…</p>
    <p v-else-if="!nodes.length" class="px-1.5 py-2 text-app-muted">此目录暂无 Markdown。</p>

    <div
      v-for="node in nodes"
      :key="node.path"
      class="group flex items-center gap-1 rounded pr-1"
      :class="node.hint ? 'text-app-muted' : 'cursor-pointer hover:bg-app-bg'"
      :style="{ paddingLeft: indent(node.depth) }"
      :title="node.hint ? node.message || node.name : node.path"
      @click="onClick(node)"
      @contextmenu.prevent="onContextMenu(node, $event)"
    >
      <button
        v-if="node.isDir"
        class="shrink-0 rounded px-0.5 text-[10px] text-app-muted hover:text-brand-400"
        type="button"
        :title="node.expanded ? '收起' : '展开'"
        @click.stop="emit('toggle', node)"
      >
        {{ node.expanded ? '▾' : '▸' }}
      </button>
      <span v-else class="w-[11px] shrink-0" />
      <span class="min-w-0 flex-1 truncate py-1.5 text-xs" :class="node.hint ? 'italic' : ''">
        {{ node.name }}
        <span v-if="node.tooLarge" class="ml-1 text-[10px] text-amber-400" title="超过 5 MB">大</span>
      </span>
      <span v-if="node.loading" class="shrink-0 text-[10px] text-app-muted" title="读取中">…</span>
      <span
        v-else-if="!node.isDir && dirtyKeys.includes(fileKey(node.path))"
        class="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-400"
        title="未保存"
      />
      <span
        v-else-if="!node.isDir && openKeys.includes(fileKey(node.path))"
        class="shrink-0 text-[10px] text-brand-400"
        title="已打开"
      >
        ●
      </span>
    </div>
  </div>
</template>
