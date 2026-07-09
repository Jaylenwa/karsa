package builtins

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jaylen/karsa/internal/attachments"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/pathguard"
	"github.com/jaylen/karsa/internal/tools"
)

// ViewImageTool reads a local image file and makes it visible to the vision
// model. Because tool results are text-only, the image is delivered by copying
// it into the session assets directory and injecting a user message that
// carries the image content block.
type ViewImageTool struct {
	tools.ToolDefaults
}

// Name returns the unique name of the tool.
func (t *ViewImageTool) Name() string {
	return "ViewImage"
}

// Description returns a description of the tool.
func (t *ViewImageTool) Description(ctx context.Context) (string, error) {
	return `Loads a local image into YOUR OWN vision context so that you can analyze its contents yourself. Only use this when you actually need to see the image to answer or act.

IMPORTANT: Images already attached to the conversation are ALREADY in your vision context — do NOT call ViewImage to look at them again, you can see them directly. Only use this tool for image files on disk that are NOT already visible in the conversation.

Do NOT use this tool merely to show an image to the user. If the user only wants an image displayed in the conversation, reference it with markdown image syntax (![alt](path)) in your reply instead — the UI renders local image paths directly, no tool call needed.

Usage:
- Use this only for image files (PNG, JPEG, WEBP, GIF) you need to visually inspect or analyze.
- image_path may be absolute, relative to the session working directory, or use ~ — never invent a path; pass a real path that exists on disk.
- The image is added to the conversation; describe or analyze it in your next reply.
- Maximum image size is 10MB.`, nil
}

// Category returns the tool category.
func (t *ViewImageTool) Category() tools.ToolCategory {
	return tools.CategoryFile
}

// Call loads the image and injects it as a viewable user message.
func (t *ViewImageTool) Call(ctx context.Context, input map[string]interface{}, opts *tools.CallOptions) (*tools.ToolResult, error) {
	if opts == nil {
		opts = tools.DefaultCallOptions()
	}

	imagePath, ok := input["image_path"]
	if !ok {
		return nil, fmt.Errorf("missing required parameter: image_path")
	}
	imagePathStr, ok := imagePath.(string)
	if !ok {
		return nil, fmt.Errorf("parameter 'image_path' must be a string")
	}
	imagePathStr = pathguard.ExpandPath(imagePathStr, opts.WorkingDir)

	chatID, _ := opts.Context["chatID"].(string)
	dataDir, _ := opts.Context["dataDir"].(string)
	if chatID == "" || dataDir == "" {
		return tools.NewToolError("image viewing is not available in this context"), nil
	}

	block, err := attachments.PrepareImageFromPath(dataDir, chatID, imagePathStr)
	if err != nil {
		return tools.NewToolError(err.Error()), nil
	}

	img := block.Image
	output := fmt.Sprintf("Displayed image %s (%s, %s).", img.Name, img.MimeType, humanizeBytes(img.SizeBytes))

	result := &tools.ToolResult{
		Output:  output,
		IsError: false,
		InjectedMessages: []*tools.InjectedMessage{
			{
				Type:          "user",
				IsMeta:        true,
				ContentBlocks: []message.ContentBlock{block},
			},
		},
	}

	// Carry a renderable data URL to the frontend so the UI can show the image
	// inline (as a thumbnail) instead of a bare tool-call row. This metadata is
	// not sent to the model — only the injected image block above is.
	if dataURL, err := attachments.BuildHistoryDataURL(dataDir, chatID, img.AssetRelPath, img.MimeType); err == nil {
		result.Metadata = map[string]interface{}{
			"viewImageImages": []map[string]interface{}{
				{"name": img.Name, "dataUrl": dataURL},
			},
		}
	}

	return result, nil
}

// Schema returns the JSON schema for the tool's input.
func (t *ViewImageTool) Schema(ctx context.Context) (json.RawMessage, error) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"image_path": map[string]interface{}{
				"type":        "string",
				"description": "The path to the image file to view (PNG, JPEG, WEBP, or GIF)",
			},
		},
		"required": []string{"image_path"},
	}
	return json.Marshal(schema)
}

// IsConcurrencySafe returns true.
func (t *ViewImageTool) IsConcurrencySafe(input map[string]interface{}) bool {
	return true
}

func (t *ViewImageTool) PermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	return imagePermissionSpec(input, workingDir)
}

func extractImagePath(input map[string]interface{}) string {
	if v, ok := input["image_path"].(string); ok && v != "" {
		return v
	}
	return ""
}

func humanizeBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
