<script setup lang="ts">
import type { SitePageResponse, SiteSettingItem, ThemeSummary } from '@simple-notes/api'
import { ElMessage, ElMessageBox } from 'element-plus'
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'

import { siteApi, themeApi } from '@/api'
import SiteSettingListField from '@/components/SiteSettingListField.vue'
import { useAuthStore } from '@/stores/auth'
import { notifyError } from '@/utils/feedback'
import { type SettingFieldRow, normalizeListValue, serializeList, toSettingField } from '@/utils/site-setting'

const auth = useAuthStore()
const router = useRouter()

const activeTab = ref<'settings' | 'pages'>('settings')

// 生成类型里的 key / group 等为可选（契约允许可空），页面内统一收敛为必填视图模型
interface SettingRow {
  key: string
  type: string
  group: string
  label: string
  defaultValue: string
  publicReadable: boolean
  allowedValues: string[] | null
  fields: SettingFieldRow[]
  maxItems: number | null
  value: unknown
}

function toRow(item: SiteSettingItem): SettingRow {
  return {
    key: item.key ?? '',
    type: item.type ?? 'STRING',
    group: item.group ?? '其他',
    label: item.label ?? item.key ?? '',
    defaultValue: item.defaultValue ?? '',
    publicReadable: item.publicReadable ?? false,
    allowedValues: item.allowedValues ?? null,
    fields: (item.fields ?? []).map(toSettingField),
    maxItems: item.maxItems ?? null,
    value: item.value,
  }
}

// ---- 站点配置 ----

const loading = ref(false)
const saving = ref(false)
const version = ref(0)
const items = ref<SettingRow[]>([])
const drafts = reactive<Record<string, any>>({})

const groups = computed(() => {
  const map = new Map<string, SettingRow[]>()
  for (const item of items.value) {
    const group = item.group || '其他'
    if (!map.has(group)) map.set(group, [])
    map.get(group)!.push(item)
  }
  return [...map.entries()].map(([name, rows]) => ({ name, rows }))
})

// 分组说明只做展示辅助：分组名与归属仍以后端注册表为准，未知分组自动省略说明
const GROUP_HINTS: Record<string, string> = {
  品牌: '站点名称、描述、公开地址与备案信息，用于页面标题、分享卡片与页脚。',
  作者: '作者展示名、头像、简介与社交链接（图标可从媒体库选择），用于文章署名、关于页与页脚。',
  导航: '顶部导航项、显示与顺序；按列表顺序渲染。',
  首页: '首页文章列表的默认展示数量。',
  页脚: '页脚补充文案。',
  主题: '默认明暗与主题 Token 覆盖；当前主题请在主题管理中切换。',
}

function groupHint(name: string): string | null {
  return GROUP_HINTS[name] ?? null
}

// ---- 当前主题（只读） ----
// 主题切换 / 回滚的唯一入口是主题管理的「应用」，这里只展示当前线上主题名称。
const canManageTheme = computed(() => auth.can('admin:theme'))
const activeTheme = ref<ThemeSummary | null>(null)
const themeLoading = ref(false)
const themeReadable = ref(false)

const activeThemeLabel = computed(() => {
  if (!canManageTheme.value) return '由主题管理维护（无查看权限）'
  if (themeLoading.value) return '加载中…'
  if (!themeReadable.value) return '由主题管理维护'
  if (!activeTheme.value) return '内置默认主题'
  const version = activeTheme.value.activeVersionNo ? ` · v${activeTheme.value.activeVersionNo}` : ''
  return `${activeTheme.value.name}${version}`
})

async function loadActiveTheme(): Promise<void> {
  if (!canManageTheme.value) return
  themeLoading.value = true
  try {
    const themes = await themeApi.list()
    themeReadable.value = true
    activeTheme.value = themes.find((theme) => theme.isActiveSiteTheme) ?? null
  } catch {
    // 无 admin:theme 权限时后端返回 403：只降级展示，不影响其余配置
    themeReadable.value = false
    activeTheme.value = null
  } finally {
    themeLoading.value = false
  }
}

function openThemes(): void {
  void router.push('/themes')
}

function normalize(item: SettingRow): unknown {
  if (item.value === null || item.value === undefined) return ''
  if (item.type === 'LIST') return serializeList(normalizeListValue(item.fields, item.value))
  if (item.type === 'JSON') return JSON.stringify(item.value, null, 2)
  return item.value
}

async function loadSettings(): Promise<void> {
  loading.value = true
  try {
    const result = await siteApi.settings()
    version.value = result.version ?? 0
    items.value = (result.items ?? [])
      .map(toRow)
      // theme.id 由主题管理维护（旧后端仍可能返回），不进入表单与保存载荷
      .filter((item) => item.key !== 'theme.id')
    for (const key of Object.keys(drafts)) delete drafts[key]
    for (const item of items.value) drafts[item.key] = normalize(item)
  } catch (error) {
    notifyError(error, '站点设置加载失败')
  } finally {
    loading.value = false
  }
}

async function saveSettings(): Promise<void> {
  const values: Record<string, unknown> = {}
  for (const item of items.value) {
    let value = drafts[item.key]
    if (item.type === 'JSON' || item.type === 'LIST') {
      try {
        value = JSON.parse(String(value ?? 'null'))
      } catch {
        ElMessage.error(`${item.label} 不是合法 JSON`)
        return
      }
    }
    values[item.key] = value
  }
  saving.value = true
  try {
    const result = await siteApi.updateSettings({ version: version.value, values })
    version.value = result.version ?? 0
    items.value = (result.items ?? []).map(toRow)
    for (const item of items.value) drafts[item.key] = normalize(item)
    ElMessage.success('已保存')
  } catch (error) {
    notifyError(error, '保存失败')
    await loadSettings()
  } finally {
    saving.value = false
  }
}

// ---- 独立页面 ----

const pages = ref<SitePageResponse[]>([])
const pageDialog = ref(false)
const pageSaving = ref(false)
const pageForm = reactive({
  id: '',
  slug: '',
  title: '',
  content: '',
  visible: true,
  sort: 0,
})

async function loadPages(): Promise<void> {
  try {
    pages.value = await siteApi.pages()
  } catch (error) {
    notifyError(error, '页面列表加载失败')
  }
}

function openCreatePage(): void {
  pageForm.id = ''
  pageForm.slug = ''
  pageForm.title = ''
  pageForm.content = ''
  pageForm.visible = true
  pageForm.sort = 0
  pageDialog.value = true
}

function openEditPage(page: any): void {
  pageForm.id = page.id
  pageForm.slug = page.slug
  pageForm.title = page.title
  pageForm.content = page.content
  pageForm.visible = page.visible
  pageForm.sort = page.sort
  pageDialog.value = true
}

async function savePage(): Promise<void> {
  pageSaving.value = true
  const body = {
    slug: pageForm.slug.trim(),
    title: pageForm.title.trim(),
    content: pageForm.content,
    visible: pageForm.visible,
    sort: pageForm.sort,
  }
  try {
    if (pageForm.id) {
      await siteApi.updatePage(pageForm.id, body)
    } else {
      await siteApi.createPage(body)
    }
    ElMessage.success('已保存')
    pageDialog.value = false
    await loadPages()
  } catch (error) {
    notifyError(error, '保存失败')
  } finally {
    pageSaving.value = false
  }
}

async function removePage(page: any): Promise<void> {
  try {
    await ElMessageBox.confirm(`删除页面「${page.title}」？该操作保存即生效。`, '确认删除', {
      type: 'warning',
    })
  } catch {
    return
  }
  try {
    await siteApi.removePage(page.id)
    ElMessage.success('已删除')
    await loadPages()
  } catch (error) {
    notifyError(error, '删除失败')
  }
}

onMounted(async () => {
  await Promise.all([loadSettings(), loadPages(), loadActiveTheme()])
})
</script>

<template>
  <div class="space-y-4">
    <el-tabs v-model="activeTab">
      <el-tab-pane label="站点配置" name="settings">
        <el-card shadow="never">
          <template #header>
            <div class="flex flex-wrap items-center justify-between gap-3">
              <span>配置项</span>
              <div class="flex items-center gap-2">
                <el-button size="small" :loading="loading" @click="loadSettings">重新加载</el-button>
                <el-button type="primary" size="small" :loading="saving" @click="saveSettings">
                  保存
                </el-button>
              </div>
            </div>
          </template>

          <el-skeleton v-if="loading" :rows="6" animated />

          <el-form v-else label-position="top" class="space-y-4" @submit.prevent>
            <section
              v-for="group in groups"
              :key="group.name"
              class="rounded-lg border border-[var(--el-border-color-lighter)] p-4"
            >
              <header
                class="mb-4 flex flex-wrap items-start justify-between gap-2 border-b border-[var(--el-border-color-lighter)] pb-2.5"
              >
                <div>
                  <h3 class="text-sm font-semibold text-[var(--el-text-color-primary)]">
                    {{ group.name }}
                  </h3>
                  <p
                    v-if="groupHint(group.name)"
                    class="mt-1 text-xs text-[var(--el-text-color-secondary)]"
                  >
                    {{ groupHint(group.name) }}
                  </p>
                </div>
                <span class="ml-auto shrink-0 text-xs text-[var(--el-text-color-placeholder)]">
                  {{ group.rows.length }} 项
                </span>
              </header>

              <div class="grid gap-x-6 gap-y-5 md:grid-cols-2">
                <el-form-item
                  v-if="group.name === '主题'"
                  label="当前主题"
                  class="!mb-0 md:col-span-2"
                >
                  <div class="flex min-h-8 flex-wrap items-center gap-2">
                    <span class="text-sm text-[var(--el-text-color-primary)]">
                      {{ activeThemeLabel }}
                    </span>
                    <el-button v-if="canManageTheme" link type="primary" @click="openThemes">
                      去主题管理预览 / 切换
                    </el-button>
                  </div>
                  <p class="mt-1 text-xs text-[var(--el-text-color-secondary)]">
                    切换与回滚只通过主题管理的「应用」操作，站点设置不直接修改当前主题。
                  </p>
                </el-form-item>

                <el-form-item
                  v-for="item in group.rows"
                  :key="item.key"
                  :label="item.label"
                  :class="['!mb-0', item.type === 'JSON' || item.type === 'LIST' ? 'md:col-span-2' : '']"
                >
                  <el-select
                    v-if="item.allowedValues?.length"
                    v-model="drafts[item.key]"
                    class="w-full"
                  >
                    <el-option
                      v-for="option in item.allowedValues"
                      :key="option"
                      :label="option"
                      :value="option"
                    />
                  </el-select>
                  <el-input-number
                    v-else-if="item.type === 'NUMBER'"
                    v-model="drafts[item.key]"
                    class="w-full"
                    :min="1"
                    :max="50"
                  />
                  <SiteSettingListField
                    v-else-if="item.type === 'LIST' && item.fields.length"
                    v-model="drafts[item.key]"
                    :fields="item.fields"
                    :max-items="item.maxItems"
                  />
                  <el-input
                    v-else-if="item.type === 'JSON'"
                    v-model="drafts[item.key]"
                    type="textarea"
                    :rows="6"
                    :placeholder="item.defaultValue"
                  />
                  <el-input v-else v-model="drafts[item.key]" clearable />
                  <div
                    class="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-[var(--el-text-color-secondary)]"
                  >
                    <code
                      class="rounded bg-[var(--el-fill-color-light)] px-1 py-0.5 text-[11px]"
                    >{{ item.key }}</code>
                    <span v-if="item.type === 'JSON'">JSON 结构，默认使用内置模板</span>
                    <span v-else-if="item.type === 'LIST'">逐项编辑；字段与校验由服务端注册表定义</span>
                    <span v-else-if="item.defaultValue">默认：{{ item.defaultValue }}</span>
                    <span v-else>默认：空</span>
                  </div>
                </el-form-item>
              </div>
            </section>
          </el-form>
        </el-card>
      </el-tab-pane>

      <el-tab-pane label="独立页面" name="pages">
        <el-card shadow="never">
          <template #header>
            <div class="flex items-center justify-between">
              <span>页面（保存即线上）</span>
              <el-button type="primary" size="small" @click="openCreatePage">新建页面</el-button>
            </div>
          </template>

          <el-table :data="pages" size="small">
            <el-table-column prop="title" label="标题" min-width="160" />
            <el-table-column prop="slug" label="slug" width="140" />
            <el-table-column label="可见" width="80">
              <template #default="{ row }">
                <el-tag :type="row.visible ? 'success' : 'info'" size="small">
                  {{ row.visible ? '可见' : '仅直链' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="sort" label="排序" width="80" />
            <el-table-column label="操作" width="160" fixed="right">
              <template #default="{ row }">
                <el-button link type="primary" @click="openEditPage(row)">编辑</el-button>
                <el-button link type="danger" @click="removePage(row)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>

    <el-dialog
      v-model="pageDialog"
      :title="pageForm.id ? '编辑页面' : '新建页面'"
      width="min(760px, 92vw)"
    >
      <el-form label-position="top">
        <div class="grid gap-3 md:grid-cols-2">
          <el-form-item label="标题">
            <el-input v-model="pageForm.title" />
          </el-form-item>
          <el-form-item label="slug（小写字母 / 数字 / 连字符）">
            <el-input v-model="pageForm.slug" placeholder="about" />
          </el-form-item>
        </div>
        <el-form-item label="内容（Markdown）">
          <el-input v-model="pageForm.content" type="textarea" :rows="14" />
        </el-form-item>
        <div class="flex flex-wrap items-center gap-6">
          <el-form-item label="可见">
            <el-switch v-model="pageForm.visible" />
          </el-form-item>
          <el-form-item label="排序">
            <el-input-number v-model="pageForm.sort" :min="0" />
          </el-form-item>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="pageDialog = false">取消</el-button>
        <el-button type="primary" :loading="pageSaving" @click="savePage">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>
