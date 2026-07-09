package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
)

func TestConvertContentBlocksToLLMUsesImageSummaryForTextOnlyModel(t *testing.T) {
	blocks := convertContentBlocksToLLM("chat", "", []message.ContentBlock{{
		Type: string(message.ContentBlockTypeImage),
		Image: &message.ImageBlockData{
			Name:     "error.png",
			MimeType: "image/png",
			Summary:  "截图显示 HTTP 400：image_url is only supported by certain models。",
		},
	}}, &llm.ModelSpec{Name: "text-only", Compat: llm.ModelCompatConfig{SupportsVision: false}})

	if len(blocks) != 1 {
		t.Fatalf("blocks len = %d, want 1", len(blocks))
	}
	text, ok := blocks[0].(*llm.TextBlock)
	if !ok {
		t.Fatalf("block type = %T, want *llm.TextBlock", blocks[0])
	}
	if !strings.Contains(text.Text, "Attached image summary") || !strings.Contains(text.Text, "HTTP 400") {
		t.Fatalf("text block = %q, want image summary", text.Text)
	}
}

func TestConvertContentBlocksToLLMOmitsImageWithoutSummaryForTextOnlyModel(t *testing.T) {
	blocks := convertContentBlocksToLLM("chat", "", []message.ContentBlock{{
		Type: string(message.ContentBlockTypeImage),
		Image: &message.ImageBlockData{
			Name:     "error.png",
			MimeType: "image/png",
		},
	}}, &llm.ModelSpec{Name: "text-only", Compat: llm.ModelCompatConfig{SupportsVision: false}})

	if len(blocks) != 1 {
		t.Fatalf("blocks len = %d, want 1", len(blocks))
	}
	text, ok := blocks[0].(*llm.TextBlock)
	if !ok {
		t.Fatalf("block type = %T, want *llm.TextBlock", blocks[0])
	}
	if !strings.Contains(text.Text, "omitted") || !strings.Contains(text.Text, "error.png") {
		t.Fatalf("text block = %q, want omitted image placeholder", text.Text)
	}
}

func TestConvertContentBlocksToLLMSendsImageForVisionModel(t *testing.T) {
	dataDir := t.TempDir()
	chatID := "chat"
	assetsDir := sessions.ResolveSessionAssetsDir(dataDir, chatID)
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "image.png"), []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}

	blocks := convertContentBlocksToLLM(chatID, dataDir, []message.ContentBlock{{
		Type: string(message.ContentBlockTypeImage),
		Image: &message.ImageBlockData{
			Name:         "image.png",
			MimeType:     "image/png",
			AssetRelPath: "assets/image.png",
			Summary:      "summary should not replace original vision input",
		},
	}}, &llm.ModelSpec{Name: "vision", Compat: llm.ModelCompatConfig{SupportsVision: true}})

	if len(blocks) < 1 {
		t.Fatal("blocks empty, want image block")
	}
	image, ok := blocks[0].(*llm.ImageBlock)
	if !ok {
		t.Fatalf("first block type = %T, want *llm.ImageBlock", blocks[0])
	}
	if string(image.Data) != "png" || image.MimeType != "image/png" {
		t.Fatalf("image block = %+v, want original png data", image)
	}
}
