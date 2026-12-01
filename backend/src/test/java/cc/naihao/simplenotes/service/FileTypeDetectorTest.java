package cc.naihao.simplenotes.service;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import cc.naihao.simplenotes.common.ApiException;
import org.junit.jupiter.api.Test;
import org.springframework.mock.web.MockMultipartFile;
import org.springframework.web.multipart.MultipartFile;

class FileTypeDetectorTest {

    @Test
    void detectsPngByMagic() {
        MultipartFile file = new MockMultipartFile("file", "pixel.png", "image/png",
                new byte[] { (byte) 0x89, 'P', 'N', 'G', 1, 2, 3 });

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("image/png");
        assertThat(detected.extension()).isEqualTo("png");
        assertThat(detected.inline()).isTrue();
    }

    @Test
    void detectsSvgByRootElement() {
        MultipartFile file = new MockMultipartFile("file", "icon.png", "image/png",
                "<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>".getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("image/svg+xml");
        assertThat(detected.extension()).isEqualTo("svg");
        assertThat(detected.inline()).isTrue();
        assertThat(FileTypeDetector.isImageMime(detected.mimeType())).isTrue();
    }

    @Test
    void detectsSvgWithDeclarationCommentAndDoctype() {
        String content = """
                <?xml version="1.0" encoding="UTF-8"?>
                <!-- exported from somewhere -->
                <!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
                <svg xmlns="http://www.w3.org/2000/svg"></svg>""";
        MultipartFile file = new MockMultipartFile("file", "icon", "application/octet-stream",
                content.getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("image/svg+xml");
        assertThat(detected.inline()).isTrue();
    }

    @Test
    void rejectsSvgz() {
        MultipartFile file = new MockMultipartFile("file", "icon.svgz", "image/svg+xml",
                "<svg></svg>".getBytes());

        assertThatThrownBy(() -> FileTypeDetector.detect(file))
                .isInstanceOf(ApiException.class)
                .hasMessageContaining("SVGZ");
    }

    @Test
    void htmlWithInlineSvgIsStillHtml() {
        MultipartFile file = new MockMultipartFile("file", "page.html", "text/html",
                "<!doctype html><html><body><svg></svg></body></html>".getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("text/html");
        assertThat(detected.inline()).isFalse();
    }

    @Test
    void declaredSvgWithHtmlContentIsNotInlineSvg() {
        MultipartFile file = new MockMultipartFile("file", "icon.svg", "image/svg+xml",
                "<!doctype html><html><body>x</body></html>".getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("text/html");
        assertThat(detected.inline()).isFalse();
    }

    @Test
    void forcesHtmlDownload() {
        MultipartFile file = new MockMultipartFile("file", "page.html", "text/html",
                "<!doctype html><html><body>x</body></html>".getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("text/html");
        assertThat(detected.inline()).isFalse();
    }

    @Test
    void doesNotTrustFakeImageContentType() {
        MultipartFile file = new MockMultipartFile("file", "fake.png", "image/png",
                "not an image".getBytes());

        FileTypeDetector.DetectedFile detected = FileTypeDetector.detect(file);

        assertThat(detected.mimeType()).isEqualTo("application/octet-stream");
        assertThat(detected.inline()).isFalse();
    }
}
