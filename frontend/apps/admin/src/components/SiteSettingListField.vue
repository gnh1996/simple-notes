<script setup lang="ts">
import { ArrowDown, ArrowUp, Delete, Plus } from '@element-plus/icons-vue'
import type { AttachmentResponse } from '@simple-notes/api'
import { computed, ref } from 'vue'

import MediaPickerDialog from '@/components/MediaPickerDialog.vue'
import { useAuthStore } from '@/stores/auth'
import {
  normalizeListValue,
  serializeList,
  type SettingFieldRow,
  type SettingListRow,
} from '@/utils/site-setting'

/**
 * 列表型站点配置的行编辑器：字段、默认值与数量上限全部来自后端注册表，
 * 组件只负责结构化编辑，序列化回 `{ v: 1, items: [...] }`；保存时后端按同一份声明校验。
 * 未知字段（例如历史遗留的 order）在读取时丢弃，避免旧数据导致保存被拒。
 */
const props = defineProps<{
  modelValue: string
  fields: SettingFieldRow[]
  maxItems?: number | null
}>()

const emit = defineEmits<{ (event: 'update:modelValue', value: string): void }>()

const auth = useAuthStore()
const canPickMedia = computed(() => auth.can('admin:media'))

const pickerOpen = ref(false)
const pickerTarget = ref<{ index: number; key: string } | null>(null)
const pickerTitle = ref('选择图片')

function mediaUrl(id: unknown): string {
  return `/api/media/${String(id ?? '')}`
}

function openMediaPicker(index: number, field: SettingFieldRow): void {
  pickerTarget.value = { index, key: field.key }
  pickerTitle.value = `选择「${field.label}」`
  pickerOpen.value = true
}

function applyMedia(item: AttachmentResponse): void {
  const target = pickerTarget.value
  if (!target) return
  updateRow(target.index, target.key, item.id ?? '')
}

function fieldDefault(field: SettingFieldRow): string | boolean {
  return field.type === 'BOOLEAN' ? field.defaultValue === 'true' : field.defaultValue
}

const rows = computed<SettingListRow[]>(() => {
  try {
    const parsed = JSON.parse(props.modelValue || '{}') as unknown
    return normalizeListValue(props.fields, parsed)
  } catch {
    return []
  }
})

const maxRows = computed(() => props.maxItems ?? Number.POSITIVE_INFINITY)

function usedValues(field: SettingFieldRow): Set<string> {
  return new Set(rows.value.map((row) => String(row[field.key] ?? '')))
}

function firstUnused(field: SettingFieldRow): string {
  const used = usedValues(field)
  return field.allowedValues.find((value) => !used.has(value)) ?? field.allowedValues[0] ?? ''
}

const canAdd = computed(() => {
  if (rows.value.length >= maxRows.value) return false
  // 枚举字段按“列表内唯一”处理：没有剩余候选时不再允许添加，避免保存时才报重复
  return props.fields.every(
    (field) => !field.allowedValues.length || field.allowedValues.some((value) => !usedValues(field).has(value)),
  )
})

function emitRows(next: SettingListRow[]): void {
  emit('update:modelValue', serializeList(next))
}

function addRow(): void {
  if (!canAdd.value) return
  const row: SettingListRow = {}
  for (const field of props.fields) {
    row[field.key] = field.allowedValues.length ? firstUnused(field) : fieldDefault(field)
  }
  emitRows([...rows.value, row])
}

function updateRow(index: number, key: string, value: unknown): void {
  const next = rows.value.map((row, i) =>
    i === index ? { ...row, [key]: value as string | boolean } : { ...row },
  )
  emitRows(next)
}

function move(index: number, delta: number): void {
  const target = index + delta
  if (target < 0 || target >= rows.value.length) return
  const next = rows.value.map((row) => ({ ...row }))
  ;[next[index], next[target]] = [next[target]!, next[index]!]
  emitRows(next)
}

function remove(index: number): void {
  emitRows(rows.value.filter((_, i) => i !== index).map((row) => ({ ...row })))
}
</script>

<template>
  <div class="w-full space-y-3">
    <div
      v-for="(row, index) in rows"
      :key="index"
      class="rounded-lg border border-[var(--el-border-color-lighter)] p-3"
    >
      <div class="mb-2 flex items-center justify-between gap-2">
        <span class="text-xs text-[var(--el-text-color-secondary)]">第 {{ index + 1 }} 项</span>
        <div class="flex items-center gap-1">
          <el-button
            link
            size="small"
            :icon="ArrowUp"
            :disabled="index === 0"
            aria-label="上移"
            @click="move(index, -1)"
          />
          <el-button
            link
            size="small"
            :icon="ArrowDown"
            :disabled="index === rows.length - 1"
            aria-label="下移"
            @click="move(index, 1)"
          />
          <el-button link size="small" type="danger" :icon="Delete" aria-label="删除" @click="remove(index)" />
        </div>
      </div>
      <div class="flex flex-wrap items-end gap-3">
        <div
          v-for="field in fields"
          :key="field.key"
          :class="
            field.type === 'BOOLEAN'
              ? 'w-24 shrink-0'
              : field.type === 'MEDIA'
                ? 'w-64 shrink-0'
                : 'min-w-0 flex-1 basis-40'
          "
        >
          <span class="mb-1 block text-xs text-[var(--el-text-color-secondary)]">
            {{ field.label }}<span v-if="field.required" class="text-[var(--el-color-danger)]"> *</span>
          </span>
          <el-switch
            v-if="field.type === 'BOOLEAN'"
            :model-value="Boolean(row[field.key])"
            @update:model-value="(value) => updateRow(index, field.key, value)"
          />
          <div v-else-if="field.type === 'MEDIA'" class="flex items-center gap-2">
            <img
              v-if="row[field.key]"
              :src="mediaUrl(row[field.key])"
              alt=""
              class="h-10 w-10 shrink-0 rounded border border-[var(--el-border-color-lighter)] object-contain p-1"
            />
            <span
              v-else
              class="flex h-10 w-10 shrink-0 items-center justify-center rounded border border-dashed border-[var(--el-border-color)] text-xs text-[var(--el-text-color-placeholder)]"
            >
              无
            </span>
            <el-button
              size="small"
              :disabled="!canPickMedia"
              :title="canPickMedia ? '' : '需要媒体库查看权限'"
              @click="openMediaPicker(index, field)"
            >
              选择
            </el-button>
            <el-button
              v-if="row[field.key]"
              link
              type="danger"
              size="small"
              @click="updateRow(index, field.key, '')"
            >
              移除
            </el-button>
          </div>
          <el-select
            v-else-if="field.allowedValues.length"
            :model-value="String(row[field.key] ?? '')"
            class="w-full"
            @update:model-value="(value) => updateRow(index, field.key, value)"
          >
            <el-option v-for="option in field.allowedValues" :key="option" :label="option" :value="option" />
          </el-select>
          <el-input
            v-else
            :model-value="String(row[field.key] ?? '')"
            :maxlength="field.maxLength ?? undefined"
            :placeholder="field.type === 'URL' ? 'https://…' : ''"
            clearable
            @update:model-value="(value: string) => updateRow(index, field.key, value)"
          />
        </div>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <el-button :icon="Plus" size="small" :disabled="!canAdd" @click="addRow">添加一项</el-button>
      <span class="text-xs text-[var(--el-text-color-secondary)]">
        共 {{ rows.length }} 项<template v-if="maxItems"> / 最多 {{ maxItems }} 项</template>
      </span>
    </div>

    <MediaPickerDialog v-model="pickerOpen" :title="pickerTitle" @select="applyMedia" />
  </div>
</template>
