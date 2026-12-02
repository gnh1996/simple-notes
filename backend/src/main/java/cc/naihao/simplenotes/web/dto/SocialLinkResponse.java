package cc.naihao.simplenotes.web.dto;

/** 社交链接（公开）：{@code iconUrl} 为媒体库图标解析后的稳定地址，可为空。 */
public record SocialLinkResponse(String type, String label, String url, String iconUrl) {
}
