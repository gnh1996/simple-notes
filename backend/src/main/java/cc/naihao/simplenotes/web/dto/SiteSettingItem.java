package cc.naihao.simplenotes.web.dto;

import java.util.List;

/**
 * 管理端配置项视图：含类型 / 分组 / 默认值等元信息（元信息来自代码侧注册表，不入库）。
 *
 * <p>{@code fields} / {@code maxItems} 只对 {@code LIST} 类型有值；其余类型的 {@code fields}
 * 为空数组、{@code maxItems} 为 null。
 */
public record SiteSettingItem(
        String key,
        String type,
        String group,
        String label,
        String defaultValue,
        boolean publicReadable,
        List<String> allowedValues,
        List<SiteSettingField> fields,
        Integer maxItems,
        Object value) {
}
