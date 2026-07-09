package attachments

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/api"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state/sessions"
)

const (
	MaxAttachmentsPerMessage = 10
	MaxImageBytes            = 10 * 1024 * 1024
	MaxFileBytes             = 100 * 1024 * 1024
)

var (
	allowedImageMIMEs = map[string]bool{
		"image/png":  true,
		"image/jpeg": true,
		"image/webp": true,
		"image/gif":  true,
	}
)

type PreparedAttachment struct {
	Block          message.ContentBlock
	Name           string
	MimeType       string
	SizeBytes      int64
	PreviewDataURL string
}

func PrepareAttachments(ctx context.Context, dataDir string, chatID string, inputs []api.ChatStreamAttachment, supportsVision bool) ([]PreparedAttachment, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > MaxAttachmentsPerMessage {
		return nil, fmt.Errorf("too many attachments: maximum %d per message", MaxAttachmentsPerMessage)
	}

	assetsDir := sessions.ResolveSessionAssetsDir(dataDir, chatID)
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		return nil, fmt.Errorf("create assets dir: %w", err)
	}

	prepared := make([]PreparedAttachment, 0, len(inputs))
	for _, input := range inputs {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		item, err := prepareOne(assetsDir, input, supportsVision)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, item)
	}
	return prepared, nil
}

func prepareOne(assetsDir string, input api.ChatStreamAttachment, supportsVision bool) (PreparedAttachment, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return PreparedAttachment{}, errors.New("attachment name is required")
	}
	mimeType := strings.ToLower(strings.TrimSpace(input.MimeType))
	if mimeType == "" {
		return PreparedAttachment{}, fmt.Errorf("attachment %q is missing mime type", name)
	}
	raw, err := base64.StdEncoding.DecodeString(input.DataBase64)
	if err != nil {
		return PreparedAttachment{}, fmt.Errorf("decode attachment %q: %w", name, err)
	}
	sizeBytes := int64(len(raw))
	if input.Size > 0 && input.Size != sizeBytes {
		sizeBytes = input.Size
	}

	attachmentID := uuid.New().String()
	ext := sanitizeExt(filepath.Ext(name), mimeType)
	assetFilename := attachmentID + ext
	assetPath := filepath.Join(assetsDir, assetFilename)
	if err := os.WriteFile(assetPath, raw, 0644); err != nil {
		return PreparedAttachment{}, fmt.Errorf("save attachment %q: %w", name, err)
	}
	assetRelPath := filepath.ToSlash(filepath.Join("assets", assetFilename))

	if allowedImageMIMEs[mimeType] {
		if sizeBytes > MaxImageBytes {
			return PreparedAttachment{}, fmt.Errorf("image %q exceeds %dMB limit", name, MaxImageBytes/(1024*1024))
		}
		return PreparedAttachment{
			Block: message.ContentBlock{
				Type: string(message.ContentBlockTypeImage),
				Image: &message.ImageBlockData{
					AttachmentID: attachmentID,
					Name:         name,
					MimeType:     mimeType,
					SizeBytes:    sizeBytes,
					AssetRelPath: assetRelPath,
				},
			},
			Name:           name,
			MimeType:       mimeType,
			SizeBytes:      sizeBytes,
			PreviewDataURL: makeDataURL(mimeType, raw),
		}, nil
	}

	if sizeBytes > MaxFileBytes {
		return PreparedAttachment{}, fmt.Errorf("file %q exceeds %dMB limit", name, MaxFileBytes/(1024*1024))
	}

	return PreparedAttachment{
		Block: message.ContentBlock{
			Type: string(message.ContentBlockTypeFile),
			File: &message.FileBlockData{
				AttachmentID: attachmentID,
				Name:         name,
				MimeType:     mimeType,
				SizeBytes:    sizeBytes,
				AssetRelPath: assetRelPath,
			},
		},
		Name:      name,
		MimeType:  mimeType,
		SizeBytes: sizeBytes,
	}, nil
}

// PrepareImageFromPath reads a local image file, copies it into the session's
// assets directory, and returns an image content block that the vision model
// can see. It mirrors the image branch of prepareOne, but sources the bytes
// from a path on disk rather than a base64 upload. Used by the ViewImage tool.
func PrepareImageFromPath(dataDir, chatID, srcPath string) (message.ContentBlock, error) {
	if strings.TrimSpace(srcPath) == "" {
		return message.ContentBlock{}, errors.New("image path is required")
	}

	info, err := os.Stat(srcPath)
	if err != nil {
		if os.IsNotExist(err) {
			return message.ContentBlock{}, fmt.Errorf("file not found: %s", srcPath)
		}
		return message.ContentBlock{}, fmt.Errorf("error accessing file: %w", err)
	}
	if info.IsDir() {
		return message.ContentBlock{}, fmt.Errorf("path is a directory, not a file: %s", srcPath)
	}

	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return message.ContentBlock{}, fmt.Errorf("read image %q: %w", srcPath, err)
	}

	name := filepath.Base(srcPath)
	mimeType := imageMIMEFromExt(filepath.Ext(name))
	if mimeType == "" {
		return message.ContentBlock{}, fmt.Errorf("unsupported image type for %q: supported types are PNG, JPEG, WEBP, GIF", name)
	}
	sizeBytes := int64(len(raw))
	if sizeBytes > MaxImageBytes {
		return message.ContentBlock{}, fmt.Errorf("image %q exceeds %dMB limit", name, MaxImageBytes/(1024*1024))
	}

	assetsDir := sessions.ResolveSessionAssetsDir(dataDir, chatID)
	if err := os.MkdirAll(assetsDir, 0755); err != nil {
		return message.ContentBlock{}, fmt.Errorf("create assets dir: %w", err)
	}

	attachmentID := uuid.New().String()
	ext := sanitizeExt(filepath.Ext(name), mimeType)
	assetFilename := attachmentID + ext
	if err := os.WriteFile(filepath.Join(assetsDir, assetFilename), raw, 0644); err != nil {
		return message.ContentBlock{}, fmt.Errorf("save image %q: %w", name, err)
	}
	assetRelPath := filepath.ToSlash(filepath.Join("assets", assetFilename))

	return message.ContentBlock{
		Type: string(message.ContentBlockTypeImage),
		Image: &message.ImageBlockData{
			AttachmentID: attachmentID,
			Name:         name,
			MimeType:     mimeType,
			SizeBytes:    sizeBytes,
			AssetRelPath: assetRelPath,
		},
	}, nil
}

// imageMIMEFromExt maps a file extension to a supported image MIME type, or ""
// if the extension is not a supported image type.
func imageMIMEFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return ""
	}
}

func ReadRelativeFile(dataDir, chatID, relPath string) ([]byte, error) {
	if relPath == "" {
		return nil, errors.New("relative path is required")
	}
	sessionDir := sessions.ResolveSessionDir(dataDir, chatID)
	absPath := filepath.Join(sessionDir, filepath.FromSlash(relPath))
	return os.ReadFile(absPath)
}

func BuildHistoryDataURL(dataDir, chatID, relPath, mimeType string) (string, error) {
	data, err := ReadRelativeFile(dataDir, chatID, relPath)
	if err != nil {
		return "", err
	}
	return makeDataURL(mimeType, data), nil
}

// AbsolutePath resolves a session-relative asset path to an absolute path on
// disk. It is used to hand attached file locations to the model so it can read
// or parse them on demand with its tools.
func AbsolutePath(dataDir, chatID, relPath string) string {
	if relPath == "" {
		return ""
	}
	sessionDir := sessions.ResolveSessionDir(dataDir, chatID)
	return filepath.Join(sessionDir, filepath.FromSlash(relPath))
}

func sanitizeExt(ext, mimeType string) string {
	if ext != "" {
		return ext
	}
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "application/pdf":
		return ".pdf"
	default:
		return ".bin"
	}
}

func makeDataURL(mimeType string, raw []byte) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(raw)
}
