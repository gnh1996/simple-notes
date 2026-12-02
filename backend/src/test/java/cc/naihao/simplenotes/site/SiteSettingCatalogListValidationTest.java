package cc.naihao.simplenotes.site;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import cc.naihao.simplenotes.common.ApiException;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.DisplayName;
import org.junit.jupiter.api.Test;

/** 列表型配置的注册表校验：形状版本、字段白名单、必填 / 唯一 / URL 与数量上限。 */
class SiteSettingCatalogListValidationTest {

    private static final SettingDefinition SOCIAL = SiteSettingCatalog.find("social.links").orElseThrow();
    private static final SettingDefinition NAV = SiteSettingCatalog.find("nav.items").orElseThrow();

    @Test
    @DisplayName("合法列表按注册表字段规范化：补齐缺省字段并重写形态版本")
    void normalizesValidList() {
        Map<String, Object> value = Map.of(
                "v", 1,
                "items", List.of(Map.of("label", "GitHub", "url", "https://github.com/example")));

        @SuppressWarnings("unchecked")
        Map<String, Object> result = SiteSettingCatalog.validateList(SOCIAL, value);

        assertThat(result).containsEntry("v", SiteSettingCatalog.SHAPE_VERSION);
        @SuppressWarnings("unchecked")
        List<Map<String, Object>> items = (List<Map<String, Object>>) result.get("items");
        assertThat(items).containsExactly(Map.of(
                "type", "",
                "label", "GitHub",
                "url", "https://github.com/example",
                "iconAttachmentId", ""));
    }

    @Test
    @DisplayName("缺省版本可按当前形状写入（服务端补 v:1）")
    void missingVersionIsNormalized() {
        @SuppressWarnings("unchecked")
        Map<String, Object> result = SiteSettingCatalog.validateList(
                SOCIAL, Map.of("items", List.of()));

        assertThat(result).containsEntry("v", 1);
    }

    @Test
    @DisplayName("未知形态版本 / 缺失 items / 非对象根节点直接拒绝")
    void rejectsBrokenEnvelope() {
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of("v", 2, "items", List.of())))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("形态版本");
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of("v", 1)))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("items");
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, "not-an-object"))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("JSON 对象");
    }

    @Test
    @DisplayName("未知字段 / 非对象行 / 超量都拒绝，不再静默丢弃")
    void rejectsUnknownOrOversizedItems() {
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of(
                "items", List.of(Map.of("nickname", "x")))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("未登记字段");

        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of(
                "items", List.of("https://github.com/example"))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("必须是对象");

        List<Map<String, Object>> tooMany = new ArrayList<>();
        for (int i = 0; i <= SOCIAL.maxItems(); i++) {
            tooMany.add(Map.of("label", "link " + i));
        }
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of("items", tooMany)))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("最多");
    }

    @Test
    @DisplayName("社交链接只接受 http / https 绝对地址，长度与类型同样校验")
    void validatesSocialUrl() {
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of(
                "items", List.of(Map.of("url", "javascript:alert(1)")))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("http");
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of(
                "items", List.of(Map.of("label", "x".repeat(51))))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("长度上限");
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(SOCIAL, Map.of(
                "items", List.of(Map.of("url", 42)))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("字符串");
    }

    @Test
    @DisplayName("导航：key 必填且只允许内置页面，列表内不可重复，visible 缺省为 true")
    void validatesNavItems() {
        assertThatThrownBy(() -> SiteSettingCatalog.validateList(NAV, Map.of(
                "items", List.of(Map.of("label", "首页")))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("必填");

        assertThatThrownBy(() -> SiteSettingCatalog.validateList(NAV, Map.of(
                "items", List.of(Map.of("key", "nope", "label", "未知")))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("允许范围");

        assertThatThrownBy(() -> SiteSettingCatalog.validateList(NAV, Map.of(
                "items", List.of(
                        Map.of("key", "home", "label", "首页"),
                        Map.of("key", "home", "label", "再来一个")))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("重复");

        @SuppressWarnings("unchecked")
        Map<String, Object> result = SiteSettingCatalog.validateList(NAV, Map.of(
                "items", List.of(Map.of("key", "home", "label", "首页"))));
        @SuppressWarnings("unchecked")
        List<Map<String, Object>> items = (List<Map<String, Object>>) result.get("items");
        assertThat(items).containsExactly(Map.of("key", "home", "label", "首页", "visible", true));
    }

    @Test
    @DisplayName("旧结构里的 order 字段被拒绝，导航顺序改由数组顺序决定")
    void legacyOrderFieldIsRejected() {
        Map<String, Object> row = new LinkedHashMap<>();
        row.put("key", "home");
        row.put("label", "首页");
        row.put("order", 10);

        assertThatThrownBy(() -> SiteSettingCatalog.validateList(NAV, Map.of("items", List.of(row))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("未登记字段");
    }
}
