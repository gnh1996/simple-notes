package cc.naihao.simplenotes.service;

import cc.naihao.simplenotes.domain.SiteSetting;
import cc.naihao.simplenotes.repository.SiteSettingRepository;
import lombok.RequiredArgsConstructor;
import lombok.extern.slf4j.Slf4j;
import org.springframework.stereotype.Component;
import org.springframework.transaction.annotation.Transactional;
import tools.jackson.databind.JsonNode;
import tools.jackson.databind.ObjectMapper;

/**
 * 站点配置对附件的引用检查（供媒体删除保护使用）。
 *
 * <p>当前只有 {@code social.links} 的 {@code iconAttachmentId} 会引用媒体库图片；
 * 站点配置是 KV + JSON，没有外键，删除前在这里解析一次。
 */
@Component
@RequiredArgsConstructor
@Slf4j
public class SiteSettingAttachmentReference {

    private static final String SOCIAL_KEY = "social.links";

    private final SiteSettingRepository repository;
    private final ObjectMapper objectMapper;

    @Transactional(readOnly = true)
    public boolean isReferenced(String attachmentId) {
        if (attachmentId == null || attachmentId.isBlank()) {
            return false;
        }
        return repository.findById(SOCIAL_KEY)
                .map(SiteSetting::getSettingValue)
                .map(json -> references(json, attachmentId))
                .orElse(false);
    }

    private boolean references(String json, String attachmentId) {
        try {
            JsonNode root = objectMapper.readTree(json);
            JsonNode items = root == null ? null : root.path("items");
            if (items == null || !items.isArray()) {
                return false;
            }
            for (JsonNode item : items) {
                if (attachmentId.equals(item.path("iconAttachmentId").asText(null))) {
                    return true;
                }
            }
            return false;
        } catch (RuntimeException e) {
            log.warn("social.links 解析失败，跳过图标引用检查：{}", e.getMessage());
            return false;
        }
    }
}
