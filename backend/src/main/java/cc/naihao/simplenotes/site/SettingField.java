package cc.naihao.simplenotes.site;

import java.util.List;

/**
 * 列表型配置项（{@link SettingType#LIST}）的字段定义：管理端据此渲染行编辑器，后端据此逐项校验。
 *
 * <p>字段类型只覆盖站点配置实际需要的三种；新增字段类型属于契约增量，需同步
 * {@code docs/blog-runtime-theme.md} §3.5 与管理端编辑器。
 *
 * @param key          字段名（仅限 {@code [a-zA-Z][a-zA-Z0-9]*}，由注册表硬编码保证）
 * @param label        管理端展示名
 * @param type         值类型
 * @param required     是否必填（非空）
 * @param defaultValue 缺省值（字符串形式；BOOLEAN 用 {@code "true"/"false"}）
 * @param maxLength    字符串长度上限（BOOLEAN 忽略）
 * @param allowedValues 枚举候选（空 = 不限）
 * @param unique       同一列表内是否禁止重复（按字符串比较；空值不参与）
 */
public record SettingField(
        String key,
        String label,
        SettingFieldType type,
        boolean required,
        String defaultValue,
        int maxLength,
        List<String> allowedValues,
        boolean unique) {

    public SettingField {
        allowedValues = allowedValues == null ? List.of() : List.copyOf(allowedValues);
    }

    /** 可空文本 */
    public static SettingField text(String key, String label, int maxLength) {
        return new SettingField(key, label, SettingFieldType.TEXT, false, "", maxLength, null, false);
    }

    /** 必填文本 */
    public static SettingField requiredText(String key, String label, int maxLength) {
        return new SettingField(key, label, SettingFieldType.TEXT, true, "", maxLength, null, false);
    }

    /** 可空外链（非空时只接受 http / https 绝对地址） */
    public static SettingField url(String key, String label, int maxLength) {
        return new SettingField(key, label, SettingFieldType.URL, false, "", maxLength, null, false);
    }

    public static SettingField bool(String key, String label, boolean defaultValue) {
        return new SettingField(key, label, SettingFieldType.BOOLEAN, false,
                Boolean.toString(defaultValue), 0, null, false);
    }

    /** 媒体库图片引用（附件 id）；可空，非空时由服务层校验附件存在且是图片 */
    public static SettingField media(String key, String label) {
        return new SettingField(key, label, SettingFieldType.MEDIA, false, "", 36, null, false);
    }

    /** 枚举选择（必填 + 列表内唯一） */
    public static SettingField select(String key, String label, List<String> allowedValues) {
        return new SettingField(key, label, SettingFieldType.TEXT, true, "",
                64, allowedValues, true);
    }
}
