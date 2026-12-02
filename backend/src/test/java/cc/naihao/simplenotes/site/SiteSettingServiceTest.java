package cc.naihao.simplenotes.site;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

import cc.naihao.simplenotes.common.ApiException;
import cc.naihao.simplenotes.domain.SiteSetting;
import cc.naihao.simplenotes.repository.SiteSettingRepository;
import cc.naihao.simplenotes.service.AttachmentService;
import cc.naihao.simplenotes.service.MediaUrlResolver;
import cc.naihao.simplenotes.web.dto.UpdateSiteSettingsRequest;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.DisplayName;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import tools.jackson.databind.ObjectMapper;

/** 站点配置保存：列表值经注册表校验 / 规范化后落库，非法结构返回 400。 */
class SiteSettingServiceTest {

    private SiteSettingRepository repository;
    private AttachmentService attachmentService;
    private MediaUrlResolver mediaUrlResolver;

    @BeforeEach
    void setUp() {
        repository = mock(SiteSettingRepository.class);
        attachmentService = mock(AttachmentService.class);
        mediaUrlResolver = mock(MediaUrlResolver.class);
        when(repository.findAll()).thenReturn(List.of());
        when(repository.findById(anyString())).thenReturn(Optional.empty());
    }

    private SiteSettingService service() {
        return new SiteSettingService(repository, new ObjectMapper(), attachmentService, mediaUrlResolver);
    }

    @Test
    @DisplayName("保存社交链接：补齐字段、重写形态版本后再落库")
    void storesNormalizedSocialLinks() {
        service().update(new UpdateSiteSettingsRequest(0L, Map.of(
                "social.links", Map.of(
                        "items", List.of(Map.of("url", "https://github.com/example"))))));

        ArgumentCaptor<SiteSetting> captor = ArgumentCaptor.forClass(SiteSetting.class);
        verify(repository).save(captor.capture());
        String stored = captor.getValue().getSettingValue();
        assertThat(stored).contains("\"v\":1")
                .contains("\"url\":\"https://github.com/example\"")
                .contains("\"type\":\"\"")
                .contains("\"label\":\"\"")
                .contains("\"iconAttachmentId\":\"\"");
    }

    @Test
    @DisplayName("保存导航：数组顺序即渲染顺序，未知字段不会被静默保存")
    void storesNavItemsInArrayOrder() {
        service().update(new UpdateSiteSettingsRequest(0L, Map.of(
                "nav.items", Map.of("items", List.of(
                        Map.of("key", "tags", "label", "标签"),
                        Map.of("key", "home", "label", "首页", "visible", false))))));

        ArgumentCaptor<SiteSetting> captor = ArgumentCaptor.forClass(SiteSetting.class);
        verify(repository).save(captor.capture());
        String stored = captor.getValue().getSettingValue();
        assertThat(stored.indexOf("\"tags\"")).isLessThan(stored.indexOf("\"home\""));
        assertThat(stored).contains("\"visible\":false");
    }

    @Test
    @DisplayName("社交图标引用：保存时校验附件，公开输出解析成稳定媒体 URL")
    void resolvesIconAttachmentToMediaUrl() {
        SiteSetting row = new SiteSetting();
        row.setSettingKey("social.links");
        row.setSettingValue("""
                {"v":1,"items":[{"type":"github","label":"GitHub",
                "url":"https://github.com/example","iconAttachmentId":"att-1"}]}""");
        when(repository.findAll()).thenReturn(List.of(row));
        when(mediaUrlResolver.mediaPath("att-1")).thenReturn("/api/media/att-1");

        assertThat(service().publicSite().social()).singleElement()
                .satisfies(link -> assertThat(link.iconUrl()).isEqualTo("/api/media/att-1"));
    }

    @Test
    @DisplayName("图标附件不存在 / 不是图片：返回 400，不写入任何行")
    void rejectsInvalidIconAttachment() {
        when(attachmentService.validateImage("missing"))
                .thenThrow(ApiException.badRequest("附件不存在"));

        assertThatThrownBy(() -> service().update(new UpdateSiteSettingsRequest(0L, Map.of(
                "social.links", Map.of("items", List.of(Map.of(
                        "label", "GitHub", "url", "https://github.com/example",
                        "iconAttachmentId", "missing")))))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("附件不存在");

        verify(repository, never()).save(any());
    }

    @Test
    @DisplayName("非法列表值返回 400，不写入任何行")
    void rejectsInvalidList() {
        assertThatThrownBy(() -> service().update(new UpdateSiteSettingsRequest(0L, Map.of(
                "social.links", Map.of(
                        "items", List.of(Map.of("url", "javascript:alert(1)")))))))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("http");

        verify(repository, never()).save(any());
    }

    @Test
    @DisplayName("空列表等于默认值：删除行而不是写回默认内容")
    void emptyListIsTreatedAsDefault() {
        SiteSetting row = new SiteSetting();
        row.setSettingKey("social.links");
        row.setSettingValue("{\"v\":1,\"items\":[{\"type\":\"\",\"label\":\"x\",\"url\":\"\"}]}");
        when(repository.findById("social.links")).thenReturn(Optional.of(row));

        service().update(new UpdateSiteSettingsRequest(0L, Map.of(
                "social.links", Map.of("items", List.of()))));

        verify(repository).delete(row);
        verify(repository, never()).save(any());
    }
}
