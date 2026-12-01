package cc.naihao.simplenotes.web.dto;

import java.util.List;

/**
 * 列表型配置项的字段描述（来自代码侧注册表）：管理端据此渲染行编辑器，保存时后端按同一份声明校验。
 */
public record SiteSettingField(
        String key,
        String label,
        String type,
        boolean required,
        String defaultValue,
        Integer maxLength,
        List<String> allowedValues) {
}
