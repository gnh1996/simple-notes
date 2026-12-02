<script setup lang="ts">
import { Upload } from '@element-plus/icons-vue'
import type { AttachmentResponse } from '@simple-notes/api'
import { ElMessage, type UploadRequestOptions } from 'element-plus'
import { computed, ref, watch } from 'vue'

import { mediaApi } from '@/api'
import { useAuthStore } from '@/stores/auth'
import { notifyError } from '@/utils/feedback'

/** 媒体库图片选择器：只列图片，支持搜索、上传与分页；选中后把附件 id 交给调用方。 */
const props = defineProps<{
  modelValue: boolean
  title?: string
}>()

const emit = defineEmits<{
  (event: 'update:modelValue', value: boolean): void
  (event: 'select', item: AttachmentResponse): void
}>()

const PAGE_SIZE = 24

const auth = useAuthStore()
const canUpload = computed(() => auth.can('admin:media:upload'))

const open = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

const items = ref<AttachmentResponse[]>([])
const total = ref(0)
const page = ref(1)
const keyword = ref('')
const loading = ref(false)
const uploading = ref(false)
const selected = ref<AttachmentResponse | null>(null)

watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) return
    page.value = 1
    keyword.value = ''
    selected.value = null
    void load()
  },
)

async function load(): Promise<void> {
  loading.value = true
  try {
    const data = await mediaApi.list({
      page: page.value,
      size: PAGE_SIZE,
      keyword: keyword.value || undefined,
      imageOnly: true,
    })
    items.value = data.items ?? []
    total.value = data.total ?? 0
  } catch (error) {
    notifyError(error, '媒体库加载失败')
  } finally {
    loading.value = false
  }
}

function search(): void {
  page.value = 1
  void load()
}

function choose(item: AttachmentResponse): void {
  selected.value = item
}

function confirm(): void {
  if (!selected.value) return
  emit('select', selected.value)
  open.value = false
}

async function upload(options: UploadRequestOptions): Promise<void> {
  uploading.value = true
  try {
    const item = await mediaApi.upload(options.file)
    ElMessage.success('已上传')
    page.value = 1
    await load()
    selected.value = item
  } catch (error) {
    notifyError(error, '上传失败')
  } finally {
    uploading.value = false
  }
}
</script>

<template>
  <el-dialog v-model="open" :title="title || '选择图片'" width="min(880px, 94vw)" destroy-on-close>
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <el-input
        v-model="keyword"
        class="max-w-60"
        placeholder="搜索文件名"
        clearable
        @keyup.enter="search"
        @clear="search"
      />
      <el-button @click="search">搜索</el-button>
      <el-upload
        v-if="canUpload"
        class="ml-auto"
        :show-file-list="false"
        :http-request="upload"
        accept="image/*,.svg"
      >
        <el-button type="primary" :icon="Upload" :loading="uploading">上传图片</el-button>
      </el-upload>
    </div>

    <div
      v-loading="loading"
      class="grid max-h-[52vh] grid-cols-3 gap-3 overflow-y-auto sm:grid-cols-4 md:grid-cols-6"
    >
      <button
        v-for="item in items"
        :key="item.id"
        type="button"
        class="rounded-lg border p-2 text-left transition hover:border-[var(--el-color-primary)]"
        :class="
          selected?.id === item.id
            ? 'border-[var(--el-color-primary)] bg-[var(--el-color-primary-light-9)]'
            : 'border-[var(--el-border-color-lighter)]'
        "
        @click="choose(item)"
      >
        <img
          :src="`/api/media/${item.id ?? ''}`"
          alt=""
          class="mb-1 h-16 w-full rounded object-contain"
        />
        <span class="block truncate text-xs text-[var(--el-text-color-regular)]">
          {{ item.originalName }}
        </span>
      </button>
    </div>

    <p
      v-if="!loading && !items.length"
      class="py-8 text-center text-sm text-[var(--el-text-color-secondary)]"
    >
      媒体库里还没有图片<template v-if="canUpload">，先上传一张</template>。
    </p>

    <div class="mt-3 flex items-center justify-between gap-3">
      <span class="text-xs text-[var(--el-text-color-secondary)]">共 {{ total }} 张图片</span>
      <el-pagination
        v-if="total > PAGE_SIZE"
        v-model:current-page="page"
        :page-size="PAGE_SIZE"
        :total="total"
        layout="prev, pager, next"
        small
        @current-change="load"
      />
    </div>

    <template #footer>
      <el-button @click="open = false">取消</el-button>
      <el-button type="primary" :disabled="!selected" @click="confirm">使用这张图</el-button>
    </template>
  </el-dialog>
</template>
