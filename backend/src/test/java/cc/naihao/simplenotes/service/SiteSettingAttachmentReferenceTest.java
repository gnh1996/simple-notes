package cc.naihao.simplenotes.service;

import static org.assertj.core.api.Assertions.assertThat;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.when;

import cc.naihao.simplenotes.domain.SiteSetting;
import cc.naihao.simplenotes.repository.SiteSettingRepository;
import java.util.Optional;
import org.junit.jupiter.api.Test;
import tools.jackson.databind.ObjectMapper;

/** 媒体删除保护：解析 social.links 中的图标附件引用。 */
class SiteSettingAttachmentReferenceTest {

    private final SiteSettingRepository repository = mock(SiteSettingRepository.class);
    private final SiteSettingAttachmentReference reference =
            new SiteSettingAttachmentReference(repository, new ObjectMapper());

    private void social(String json) {
        SiteSetting row = new SiteSetting();
        row.setSettingKey("social.links");
        row.setSettingValue(json);
        when(repository.findById("social.links")).thenReturn(Optional.of(row));
    }

    @Test
    void detectsIconReference() {
        social("""
                {"v":1,"items":[
                  {"label":"GitHub","iconAttachmentId":"att-1"},
                  {"label":"Blog","iconAttachmentId":"att-2"}
                ]}""");

        assertThat(reference.isReferenced("att-1")).isTrue();
        assertThat(reference.isReferenced("att-2")).isTrue();
        assertThat(reference.isReferenced("att-3")).isFalse();
    }

    @Test
    void ignoresMissingOrMalformedConfig() {
        when(repository.findById("social.links")).thenReturn(Optional.empty());
        assertThat(reference.isReferenced("att-1")).isFalse();

        social("{not-json");
        assertThat(reference.isReferenced("att-1")).isFalse();

        social("{\"v\":1,\"items\":[]}");
        assertThat(reference.isReferenced("att-1")).isFalse();
    }
}
