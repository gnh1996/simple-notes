package cc.naihao.simplenotes.site;

/** 站点配置值类型（docs/blog-runtime-theme.md §3.5）。 */
public enum SettingType {
    STRING,
    NUMBER,
    BOOLEAN,
    /** 无形状约束的 JSON 值（如 {@code theme.overrides}） */
    JSON,
    /** 带注册表声明字段的列表值，存储为 {@code {"v":1,"items":[…]}} */
    LIST
}
