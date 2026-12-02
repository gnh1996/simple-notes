package cc.naihao.simplenotes.site;

/** 列表型配置项的字段类型（docs/blog-runtime-theme.md §3.5）。 */
public enum SettingFieldType {
    TEXT,
    URL,
    BOOLEAN,
    /** 媒体库图片引用：值为附件 id，由服务层校验存在性与图片类型 */
    MEDIA
}
