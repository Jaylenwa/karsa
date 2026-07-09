package app

import (
	"encoding/base64"
	"testing"

	"github.com/jaylen/karsa/internal/channels"
)

func TestInboundAttachmentsToAPI(t *testing.T) {
	if got := inboundAttachmentsToAPI(nil); got != nil {
		t.Fatalf("nil input should map to nil, got %+v", got)
	}

	data := []byte{0x89, 0x50, 0x4e, 0x47} // arbitrary bytes
	atts := []channels.InboundAttachment{
		{Name: "shot.png", MimeType: "image/png", Data: data},
	}
	out := inboundAttachmentsToAPI(atts)
	if len(out) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(out))
	}
	a := out[0]
	if a.Name != "shot.png" || a.MimeType != "image/png" {
		t.Fatalf("name/mime not mapped: %+v", a)
	}
	if a.Size != int64(len(data)) {
		t.Fatalf("size = %d, want %d", a.Size, len(data))
	}
	if a.DataBase64 != base64.StdEncoding.EncodeToString(data) {
		t.Fatalf("data not base64-encoded correctly: %q", a.DataBase64)
	}
}
