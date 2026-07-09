package builtins

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/karsa/internal/attachments"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/tools"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatalf("write png: %v", err)
	}
}

func TestViewImageToolDisplaysImage(t *testing.T) {
	dataDir := t.TempDir()
	srcDir := t.TempDir()
	imgPath := filepath.Join(srcDir, "frame_001.png")
	writeTestPNG(t, imgPath)

	chatID := "chat-test"
	tool := &ViewImageTool{}
	res, err := tool.Call(context.Background(), map[string]interface{}{
		"image_path": imgPath,
	}, &tools.CallOptions{
		WorkingDir: srcDir,
		Context: map[string]interface{}{
			"chatID":  chatID,
			"dataDir": dataDir,
		},
	})
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if res.IsError {
		t.Fatalf("unexpected tool error: %v", res.Output)
	}
	out, _ := res.Output.(string)
	if !strings.Contains(out, "frame_001.png") {
		t.Fatalf("output missing image name: %q", out)
	}

	if len(res.InjectedMessages) != 1 {
		t.Fatalf("expected 1 injected message, got %d", len(res.InjectedMessages))
	}
	inj := res.InjectedMessages[0]
	if inj.Type != "user" || !inj.IsMeta {
		t.Fatalf("injected message should be a meta user message, got type=%q meta=%v", inj.Type, inj.IsMeta)
	}
	if len(inj.ContentBlocks) != 1 {
		t.Fatalf("expected 1 content block, got %d", len(inj.ContentBlocks))
	}
	block := inj.ContentBlocks[0]
	if block.Type != string(message.ContentBlockTypeImage) || block.Image == nil {
		t.Fatalf("content block is not an image: %+v", block)
	}
	if block.Image.MimeType != "image/png" {
		t.Fatalf("mime type = %q, want image/png", block.Image.MimeType)
	}
	if block.Image.SizeBytes <= 0 {
		t.Fatalf("size bytes = %d, want > 0", block.Image.SizeBytes)
	}

	// The asset must have been copied into the session assets dir and be readable.
	raw, err := attachments.ReadRelativeFile(dataDir, chatID, block.Image.AssetRelPath)
	if err != nil {
		t.Fatalf("read persisted asset: %v", err)
	}
	if len(raw) == 0 {
		t.Fatalf("persisted asset is empty")
	}
}

func TestViewImageToolRejectsNonImage(t *testing.T) {
	dataDir := t.TempDir()
	srcDir := t.TempDir()
	txtPath := filepath.Join(srcDir, "notes.txt")
	if err := os.WriteFile(txtPath, []byte("hello"), 0644); err != nil {
		t.Fatalf("write txt: %v", err)
	}

	tool := &ViewImageTool{}
	res, err := tool.Call(context.Background(), map[string]interface{}{
		"image_path": txtPath,
	}, &tools.CallOptions{
		WorkingDir: srcDir,
		Context: map[string]interface{}{
			"chatID":  "chat-test",
			"dataDir": dataDir,
		},
	})
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool error for non-image file")
	}
}

func TestViewImageToolMissingFile(t *testing.T) {
	tool := &ViewImageTool{}
	res, err := tool.Call(context.Background(), map[string]interface{}{
		"image_path": filepath.Join(t.TempDir(), "does-not-exist.png"),
	}, &tools.CallOptions{
		Context: map[string]interface{}{
			"chatID":  "chat-test",
			"dataDir": t.TempDir(),
		},
	})
	if err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	if !res.IsError {
		t.Fatalf("expected tool error for missing file")
	}
}

func TestRejectBinaryFileImageHint(t *testing.T) {
	dir := t.TempDir()

	imgPath := filepath.Join(dir, "frame.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 0x50, 0x00, 0x01, 0x02}, 0644); err != nil {
		t.Fatalf("write png: %v", err)
	}
	if err := rejectBinaryFile(imgPath); err == nil || !strings.Contains(err.Error(), "ViewImage") {
		t.Fatalf("expected ViewImage hint for image, got: %v", err)
	}

	binPath := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02}, 0644); err != nil {
		t.Fatalf("write bin: %v", err)
	}
	if err := rejectBinaryFile(binPath); err == nil || !strings.Contains(err.Error(), "binary file cannot be read as text") {
		t.Fatalf("expected generic binary error for .bin, got: %v", err)
	}
}
