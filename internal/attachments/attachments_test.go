package attachments

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/message"
)

func TestPrepareAttachmentsAllowsImagesWhenCurrentModelDoesNotSupportVision(t *testing.T) {
	raw := []byte("png")
	items, err := PrepareAttachments(context.Background(), t.TempDir(), "chat", []api.ChatStreamAttachment{{
		Name:       "error.png",
		MimeType:   "image/png",
		Size:       int64(len(raw)),
		DataBase64: base64.StdEncoding.EncodeToString(raw),
	}}, false)
	if err != nil {
		t.Fatalf("PrepareAttachments returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items len = %d, want 1", len(items))
	}
	if items[0].Block.Type != string(message.ContentBlockTypeImage) || items[0].Block.Image == nil {
		t.Fatalf("block = %#v, want image block", items[0].Block)
	}
	if items[0].Block.Image.AssetRelPath == "" {
		t.Fatal("image asset path is empty")
	}
}
