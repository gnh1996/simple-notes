<script setup lang="ts">
import { formatBuildTime } from '@simple-notes/shared'
import { computed } from 'vue'

import { APP_BUILD_TIME, APP_VERSION, type VersionResponse } from '@/utils/version'

/** 关于（docs/release.md §2）：只展示管理端 / 服务端版本与构建时间，不做检查更新。 */
const visible = defineModel<boolean>({ required: true })
const props = defineProps<{ server: VersionResponse | null }>()

const appVersion = computed(() => `v${APP_VERSION}`)
const appBuildTime = computed(() => formatBuildTime(APP_BUILD_TIME) || '未知')
const serverVersion = computed(() => (props.server?.version ? `v${props.server.version}` : '未知（未连接）'))
const serverBuildTime = computed(() => formatBuildTime(props.server?.buildTime) || '未知')
</script>

<template>
  <el-dialog v-model="visible" title="关于 Simple Notes" width="420px" align-center>
    <el-descriptions :column="1" border size="small">
      <el-descriptions-item label="管理端版本">{{ appVersion }}</el-descriptions-item>
      <el-descriptions-item label="管理端构建时间">{{ appBuildTime }}</el-descriptions-item>
      <el-descriptions-item label="服务端版本">{{ serverVersion }}</el-descriptions-item>
      <el-descriptions-item label="服务端构建时间">{{ serverBuildTime }}</el-descriptions-item>
    </el-descriptions>
    <p class="mt-3 text-xs text-[var(--el-text-color-secondary)]">
      版本来自构建时的 git tag（本地开发为 0.0.0-dev）；此处只做展示。
    </p>
  </el-dialog>
</template>
