package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a 1x1 PNG so http.DetectContentType returns image/png.
var pngBytes = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
}

func TestParseOutboundRefs_ImageStrippedAndSent(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "chart.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	cleaned, media := parseOutboundRefs(dir, "Here is the chart ![the chart](chart.png) enjoy")
	if len(media) != 1 {
		t.Fatalf("expected 1 media, got %d", len(media))
	}
	if media[0].Name != "chart.png" || !media[0].IsImage || media[0].MimeType != "image/png" {
		t.Fatalf("media not resolved correctly: %+v", media[0])
	}
	if strings.Contains(cleaned, "chart.png") || strings.Contains(cleaned, "![") {
		t.Fatalf("image markdown should be stripped, got %q", cleaned)
	}
	if !strings.Contains(cleaned, "Here is the chart") || !strings.Contains(cleaned, "enjoy") {
		t.Fatalf("surrounding text should remain, got %q", cleaned)
	}
}

func TestParseOutboundRefs_FileLinkKeepsLabel(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), []byte("hello report"), 0o644); err != nil {
		t.Fatal(err)
	}

	cleaned, media := parseOutboundRefs(dir, "See [the report](report.txt) for details")
	if len(media) != 1 {
		t.Fatalf("expected 1 media, got %d", len(media))
	}
	if media[0].IsImage {
		t.Fatalf("text file should not be flagged as image: %+v", media[0])
	}
	if !strings.Contains(cleaned, "the report") {
		t.Fatalf("link label should be kept, got %q", cleaned)
	}
	if strings.Contains(cleaned, "report.txt") {
		t.Fatalf("link target should be removed, got %q", cleaned)
	}
}

func TestParseOutboundRefs_LeavesExternalAndMissing(t *testing.T) {
	dir := t.TempDir()
	text := "web ![x](https://example.com/a.png) and missing ![y](nope.png)"
	cleaned, media := parseOutboundRefs(dir, text)
	if len(media) != 0 {
		t.Fatalf("external/missing refs should yield no media, got %+v", media)
	}
	if cleaned != text {
		t.Fatalf("text with only external/missing refs should be unchanged, got %q", cleaned)
	}
}

func TestParseOutboundRefs_RejectsEscape(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)
	secret := filepath.Join(parent, "secret.png")
	if err := os.WriteFile(secret, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(secret)

	_, media := parseOutboundRefs(dir, "![x](../secret.png)")
	if len(media) != 0 {
		t.Fatalf("path escaping the working dir must be rejected, got %+v", media)
	}
}

func TestAppendIMGuidance(t *testing.T) {
	out := appendIMGuidance("BASE PROMPT")
	if !strings.HasPrefix(out, "BASE PROMPT") {
		t.Fatalf("guidance should append to the base prompt, got %q", out)
	}
	for _, want := range []string{"![", "working directory", "chat"} {
		if !strings.Contains(out, want) {
			t.Fatalf("guidance should mention %q", want)
		}
	}
}

func TestParseOutboundRefs_RespectsSizeLimit(t *testing.T) {
	dir := t.TempDir()
	big := make([]byte, maxOutboundFileSize+1)
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	_, media := parseOutboundRefs(dir, "[big](big.bin)")
	if len(media) != 0 {
		t.Fatalf("oversize file must be skipped, got %+v", media)
	}
}
