package cc.naihao.simplenotes.site;

import java.util.List;

/**
 * 单个站点配置项的定义（代码侧契约，不入库）。
 *
 * @param key             配置键，属于 L0 冻结契约，改名即破坏性变更
 * @param type            值类型
 * @param group           管理端分组
 * @param label           展示名
 * @param defaultValue    默认值（空表等价于全部默认值）
 * @param publicReadable  是否随公开接口 / 页面注入下发
 * @param allowedValues   枚举候选（仅 STRING 使用，null = 不限）
 * @param min             数值下限（仅 NUMBER 使用）
 * @param max             数值上限（仅 NUMBER 使用）
 * @param maxLength       字符串长度上限（仅 STRING 使用）
 * @param fields          列表项字段（仅 LIST 使用，其他类型为空）
 * @param maxItems        列表项数量上限（仅 LIST 使用）
 */
public record SettingDefinition(
        String key,
        SettingType type,
        String group,
        String label,
        String defaultValue,
        boolean publicReadable,
        List<String> allowedValues,
        Long min,
        Long max,
        Integer maxLength,
        List<SettingField> fields,
        Integer maxItems) {

    public SettingDefinition {
        fields = fields == null ? List.of() : List.copyOf(fields);
    }

    public static SettingDefinition string(String key, String group, String label, String defaultValue,
            boolean publicReadable) {
        return new SettingDefinition(key, SettingType.STRING, group, label, defaultValue, publicReadable,
                null, null, null, 2000, null, null);
    }

    public static SettingDefinition string(String key, String group, String label, String defaultValue,
            boolean publicReadable, List<String> allowedValues) {
        return new SettingDefinition(key, SettingType.STRING, group, label, defaultValue, publicReadable,
                allowedValues, null, null, 2000, null, null);
    }

    public static SettingDefinition number(String key, String group, String label, long defaultValue,
            boolean publicReadable, long min, long max) {
        return new SettingDefinition(key, SettingType.NUMBER, group, label, Long.toString(defaultValue),
                publicReadable, null, min, max, null, null, null);
    }

    public static SettingDefinition json(String key, String group, String label, String defaultValue,
            boolean publicReadable) {
        return new SettingDefinition(key, SettingType.JSON, group, label, defaultValue, publicReadable,
                null, null, null, null, null, null);
    }

    /** 带形状声明的列表值：管理端按 {@code fields} 渲染编辑器，后端按同一份声明逐项校验 */
    public static SettingDefinition list(String key, String group, String label, String defaultValue,
            boolean publicReadable, List<SettingField> fields, int maxItems) {
        return new SettingDefinition(key, SettingType.LIST, group, label, defaultValue, publicReadable,
                null, null, null, null, fields, maxItems);
    }
}
