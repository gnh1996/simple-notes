import type { SiteSettingField } from '@simple-notes/api'

/** 列表型配置的字段视图模型：把契约里可选的字段收敛为必填，供表单与校验展示使用。 */
export interface SettingFieldRow {
  key: string
  label: string
  type: string
  required: boolean
  defaultValue: string
  maxLength: number | null
  allowedValues: string[]
}

export type SettingListRow = Record<string, string | boolean>

export function toSettingField(field: SiteSettingField): SettingFieldRow {
  return {
    key: field.key ?? '',
    label: field.label ?? field.key ?? '',
    type: field.type ?? 'TEXT',
    required: field.required ?? false,
    defaultValue: field.defaultValue ?? '',
    maxLength: field.maxLength ?? null,
    allowedValues: field.allowedValues ?? [],
  }
}

function toListRow(fields: SettingFieldRow[], raw: unknown): SettingListRow {
  const source = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const row: SettingListRow = {}
  for (const field of fields) {
    const value = source[field.key]
    if (field.type === 'BOOLEAN') {
      row[field.key] = typeof value === 'boolean' ? value : field.defaultValue === 'true'
    } else {
      row[field.key] = typeof value === 'string' ? value : field.defaultValue
    }
  }
  return row
}

/**
 * 把服务端值投影到注册表声明的字段：历史遗留字段（如 nav 的 `order`）在这里丢弃，
 * 与编辑器“只序列化声明字段”的语义保持一致，避免旧数据原样提交时被后端按未知字段拒绝。
 */
export function normalizeListValue(fields: SettingFieldRow[], raw: unknown): SettingListRow[] {
  const source = (raw && typeof raw === 'object' ? raw : {}) as { items?: unknown }
  return Array.isArray(source.items) ? source.items.map((item) => toListRow(fields, item)) : []
}

export function serializeList(rows: SettingListRow[]): string {
  return JSON.stringify({ v: 1, items: rows }, null, 2)
}
