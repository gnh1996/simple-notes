/**
 * 构建时间展示（docs/release.md §2）：构建注入的提交时刻（ISO-8601）→ 本地 `YYYY-MM-DD HH:mm`。
 *
 * 空值 / `unknown` / 不可解析的值返回空串，由调用方决定展示"未知"还是省略该行；
 * admin 与桌面端「关于」共用同一份格式化，避免两端显示不一致。
 */
export function formatBuildTime(value: string | null | undefined): string {
  if (!value || value === 'unknown') return ''
  const time = new Date(value)
  if (Number.isNaN(time.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${time.getFullYear()}-${pad(time.getMonth() + 1)}-${pad(time.getDate())} ${pad(time.getHours())}:${pad(time.getMinutes())}`
}
