package cc.naihao.simplenotes.site;

import cc.naihao.simplenotes.common.ApiException;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * 站点配置注册表（docs/blog-runtime-theme.md §3.5 / §6.2）：键、类型、默认值、校验与公开范围的唯一来源。
 *
 * <p>新增配置 = 本表加一条定义（纯增量，不升契约）；改名 / 删除属于 L0 破坏性变更。
 */
public final class SiteSettingCatalog {

    /** 内置导航项标识（顺序即管理端下拉顺序）；路径由服务端派生，配置里不写死。 */
    private static final List<String> NAV_KEYS = List.of(
            "home", "archives", "tags", "search", "about");

    private static final Map<String, String> NAV_PATHS = Map.of(
            "home", "/",
            "archives", "/archives",
            "tags", "/tags",
            "search", "/search",
            "about", "/about");

    /** 列表值形态版本：写入时统一改写为当前版本，未知版本拒绝。 */
    public static final int SHAPE_VERSION = 1;

    private static final String DEFAULT_NAV = """
            {"v":1,"items":[
              {"key":"home","label":"首页","visible":true},
              {"key":"archives","label":"归档","visible":true},
              {"key":"tags","label":"标签","visible":true},
              {"key":"search","label":"搜索","visible":true},
              {"key":"about","label":"关于","visible":true}
            ]}""";

    private static final String DEFAULT_SOCIAL = """
            {"v":1,"items":[]}""";

    private static final List<SettingField> SOCIAL_FIELDS = List.of(
            SettingField.text("type", "类型", 30),
            SettingField.text("label", "显示名", 50),
            SettingField.url("url", "链接", 500),
            SettingField.media("iconAttachmentId", "图标"));

    private static final List<SettingField> NAV_FIELDS = List.of(
            SettingField.select("key", "页面", NAV_KEYS),
            SettingField.requiredText("label", "名称", 20),
            SettingField.bool("visible", "显示", true));

    /**
     * 由系统内部维护、管理端不可直接编辑的键：写入只允许走各自的业务接口。
     *
     * <p>{@code theme.id} 必须与 {@code site_theme.active_version_id} 一起变更（见
     * {@link ThemeService#activate}），因此不能作为普通站点配置提交。
     */
    private static final Set<String> MANAGED_KEYS = Set.of("theme.id");

    /**
     * 主题可覆盖的 CSS 变量（docs/blog-runtime-theme.md §3.6）；来自生成的
     * {@code theme-contract.json}，不再手写镜像。
     */
    public static final Set<String> THEME_OVERRIDE_KEYS = ThemeContract.CSS_VARS;

    /** CSS 变量值的保守白名单：不允许分号 / 花括号 / 协议冒号 / url() 等可逃逸写法。 */
    private static final Pattern SAFE_CSS_VALUE = Pattern.compile(
            "^[\\p{L}\\p{N}#\\s,.'\"()%+*/_-]+$");

    private static final Map<String, SettingDefinition> DEFINITIONS = build();

    private SiteSettingCatalog() {
    }

    public static Map<String, SettingDefinition> definitions() {
        return DEFINITIONS;
    }

    public static Optional<SettingDefinition> find(String key) {
        return Optional.ofNullable(DEFINITIONS.get(key));
    }

    /** 是否为系统托管键：管理端只读，写入由对应业务接口负责 */
    public static boolean isManaged(String key) {
        return MANAGED_KEYS.contains(key);
    }

    /**
     * 校验 {@code theme.overrides}：只允许 §3.6 的变量名，值为安全的颜色 / 长度 / 字体族 token。
     *
     * @param value 管理端提交的 JSON 反序列化值，必须是扁平 map
     */
    public static void validateThemeOverrides(Object value) {
        if (!(value instanceof Map<?, ?> map)) {
            throw ApiException.badRequest("theme.overrides 必须是对象");
        }
        for (Map.Entry<?, ?> entry : map.entrySet()) {
            String key = String.valueOf(entry.getKey());
            if (!THEME_OVERRIDE_KEYS.contains(key)) {
                throw ApiException.badRequest("theme.overrides 含未知变量：" + key);
            }
            if (!(entry.getValue() instanceof String raw)) {
                throw ApiException.badRequest("theme.overrides." + key + " 必须是字符串");
            }
            String valueText = raw.trim();
            if (valueText.isEmpty() || valueText.length() > 200) {
                throw ApiException.badRequest("theme.overrides." + key + " 为空或超出长度上限");
            }
            String lower = valueText.toLowerCase(java.util.Locale.ROOT);
            if (!SAFE_CSS_VALUE.matcher(valueText).matches()
                    || lower.contains("url(") || lower.contains("expression(")
                    || lower.contains("javascript:") || lower.contains("var(")) {
                throw ApiException.badRequest("theme.overrides." + key + " 含非法 CSS 值");
            }
        }
    }

    /** 内置导航 key 对应的路径；未知 key 返回 null（由调用方过滤） */
    public static String navPath(String key) {
        return NAV_PATHS.get(key);
    }

    /**
     * 校验并规范化列表型配置：接受 {@code {"v":1,"items":[…]}}，逐项按注册表字段声明校验。
     *
     * <p>输出固定为当前形态版本：缺省字段补默认值、未知字段拒绝、版本只允许缺省或当前版本。
     * 校验失败抛 400，不允许“结构写错 -> 前台静默空”。
     */
    public static Map<String, Object> validateList(SettingDefinition definition, Object value) {
        if (definition.type() != SettingType.LIST) {
            throw new IllegalArgumentException("不是列表型配置：" + definition.key());
        }
        if (!(value instanceof Map<?, ?> root)) {
            throw ApiException.badRequest(definition.key() + " 必须是 JSON 对象");
        }
        Object version = root.get("v");
        if (version != null && !(version instanceof Number number && number.intValue() == SHAPE_VERSION)) {
            throw ApiException.badRequest(definition.key() + " 不支持的形态版本：" + version);
        }
        if (!(root.get("items") instanceof List<?> items)) {
            throw ApiException.badRequest(definition.key() + ".items 必须是数组");
        }
        if (items.size() > definition.maxItems()) {
            throw ApiException.badRequest(definition.key() + " 最多 " + definition.maxItems() + " 项");
        }
        Set<String> fieldKeys = HashSet.newHashSet(definition.fields().size());
        definition.fields().forEach(field -> fieldKeys.add(field.key()));
        List<Map<String, Object>> normalized = new ArrayList<>();
        Set<String> uniqueValues = new HashSet<>();
        for (int index = 0; index < items.size(); index++) {
            if (!(items.get(index) instanceof Map<?, ?> item)) {
                throw ApiException.badRequest(definition.key() + " 第 " + (index + 1) + " 项必须是对象");
            }
            for (Object fieldKey : item.keySet()) {
                if (!fieldKeys.contains(String.valueOf(fieldKey))) {
                    throw ApiException.badRequest(definition.key() + " 第 " + (index + 1)
                            + " 项含未登记字段：" + fieldKey);
                }
            }
            Map<String, Object> row = new LinkedHashMap<>();
            for (SettingField field : definition.fields()) {
                Object fieldValue = validateField(definition, field, item.get(field.key()), index);
                row.put(field.key(), fieldValue);
                if (field.unique() && fieldValue instanceof String text && !text.isEmpty()
                        && !uniqueValues.add(text)) {
                    throw ApiException.badRequest(definition.key() + "." + field.key() + " 重复：" + text);
                }
            }
            normalized.add(row);
        }
        Map<String, Object> result = new LinkedHashMap<>();
        result.put("v", SHAPE_VERSION);
        result.put("items", normalized);
        return result;
    }

    private static Object validateField(SettingDefinition definition, SettingField field, Object value,
            int index) {
        String path = definition.key() + "[" + (index + 1) + "]." + field.key();
        if (value == null) {
            if (field.required()) {
                throw ApiException.badRequest(path + " 必填");
            }
            return switch (field.type()) {
                case BOOLEAN -> Boolean.parseBoolean(field.defaultValue());
                case TEXT, URL, MEDIA -> field.defaultValue();
            };
        }
        return switch (field.type()) {
            case BOOLEAN -> {
                if (!(value instanceof Boolean bool)) {
                    throw ApiException.badRequest(path + " 必须是布尔值");
                }
                yield bool;
            }
            case TEXT, URL, MEDIA -> {
                if (!(value instanceof String text)) {
                    throw ApiException.badRequest(path + " 必须是字符串");
                }
                String trimmed = text.trim();
                if (field.required() && trimmed.isEmpty()) {
                    throw ApiException.badRequest(path + " 必填");
                }
                if (trimmed.length() > field.maxLength()) {
                    throw ApiException.badRequest(path + " 超出长度上限（" + field.maxLength() + "）");
                }
                if (!field.allowedValues().isEmpty() && !trimmed.isEmpty()
                        && !field.allowedValues().contains(trimmed)) {
                    throw ApiException.badRequest(path + " 取值不在允许范围：" + trimmed);
                }
                if (field.type() == SettingFieldType.URL && !trimmed.isEmpty()
                        && !isHttpUrl(trimmed)) {
                    throw ApiException.badRequest(path + " 必须是 http / https 地址");
                }
                yield trimmed;
            }
        };
    }

    private static boolean isHttpUrl(String value) {
        String scheme;
        if (value.startsWith("http://")) {
            scheme = "http://";
        } else if (value.startsWith("https://")) {
            scheme = "https://";
        } else {
            return false;
        }
        return value.length() > scheme.length() && value.chars().noneMatch(Character::isWhitespace);
    }

    private static Map<String, SettingDefinition> build() {
        Map<String, SettingDefinition> map = new LinkedHashMap<>();

        map.put("site.name", SettingDefinition.string(
                "site.name", "品牌", "站点名称", "Simple Notes", true));
        map.put("site.tagline", SettingDefinition.string(
                "site.tagline", "品牌", "副标题", "随手记，也认真写博客", true));
        map.put("site.description", SettingDefinition.string(
                "site.description", "品牌", "站点描述", "", true));
        map.put("site.baseUrl", SettingDefinition.string(
                "site.baseUrl", "品牌", "公开地址", "", true));
        map.put("site.logoUrl", SettingDefinition.string(
                "site.logoUrl", "品牌", "Logo 地址", "", true));
        map.put("site.faviconUrl", SettingDefinition.string(
                "site.faviconUrl", "品牌", "Favicon 地址", "", true));
        map.put("site.icp", SettingDefinition.string(
                "site.icp", "品牌", "ICP 备案号", "", true));
        map.put("site.policeRecord", SettingDefinition.string(
                "site.policeRecord", "品牌", "公安备案号", "", true));

        map.put("author.name", SettingDefinition.string(
                "author.name", "作者", "展示名", "", true));
        map.put("author.avatarUrl", SettingDefinition.string(
                "author.avatarUrl", "作者", "头像地址", "", true));
        map.put("author.bio", SettingDefinition.string(
                "author.bio", "作者", "一句话简介", "", true));

        map.put("social.links", SettingDefinition.list(
                "social.links", "作者", "社交链接", DEFAULT_SOCIAL, true, SOCIAL_FIELDS, 20));

        map.put("nav.items", SettingDefinition.list(
                "nav.items", "导航", "导航项", DEFAULT_NAV, true, NAV_FIELDS, NAV_KEYS.size()));

        map.put("home.pageSize", SettingDefinition.number(
                "home.pageSize", "首页", "每页文章数", 10, true, 1, 50));

        map.put("footer.text", SettingDefinition.string(
                "footer.text", "页脚", "页脚文案", "", true));

        map.put("theme.id", SettingDefinition.string(
                "theme.id", "主题", "当前主题", "", true));
        map.put("theme.mode", SettingDefinition.string(
                "theme.mode", "主题", "默认明暗", "system", true,
                List.of("system", "light", "dark")));
        map.put("theme.overrides", SettingDefinition.json(
                "theme.overrides", "主题", "Token 覆盖", "{}", true));

        return java.util.Collections.unmodifiableMap(map);
    }
}
