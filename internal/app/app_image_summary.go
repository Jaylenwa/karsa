package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/attachments"
	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

const imageSummaryPrompt = `Create a short, factual summary of this image so a text-only model can continue the conversation without seeing the image.

Requirements:
- Use concise, readable English.
- Preserve exact visible text when important, including errors, code, button labels, URLs, and model names.
- Cover key visible text, error messages, code snippets, UI state, and notable objects.
- Do not infer information outside the image. Do not give advice or analyze causes.
- Keep the summary under 120 words.`

type imageSummaryTarget struct {
	AttachmentID string
	Name         string
	MimeType     string
	AssetRelPath string
}

func (a *App) imageSummaryAutoGenerateEnabled() bool {
	return a != nil && a.configMgr != nil && a.configMgr.GetBool("image_summary_auto_generate", false)
}

func hasPreparedImageAttachments(items []attachments.PreparedAttachment) bool {
	for _, item := range items {
		if item.Block.Image != nil {
			return true
		}
	}
	return false
}

func (a *App) scheduleImageSummaryBackfill(ctx context.Context, chatID, messageID, modelName string, items []attachments.PreparedAttachment) {
	if a == nil || a.catalog == nil || a.store == nil || len(items) == 0 || strings.TrimSpace(messageID) == "" || strings.TrimSpace(modelName) == "" {
		return
	}
	spec, err := a.catalog.ResolveModel(modelName)
	if err != nil || !llm.ModelSupportsVision(spec) {
		return
	}
	targets := make([]imageSummaryTarget, 0, len(items))
	for _, item := range items {
		image := item.Block.Image
		if image == nil || strings.TrimSpace(image.Summary) != "" {
			continue
		}
		targets = append(targets, imageSummaryTarget{
			AttachmentID: image.AttachmentID,
			Name:         image.Name,
			MimeType:     image.MimeType,
			AssetRelPath: image.AssetRelPath,
		})
	}
	if len(targets) == 0 {
		return
	}
	client, _, err := llm.NewClientFromCatalog(a.catalog, modelName)
	if err != nil {
		slog.Warn("image_summary: failed to create vision client", "chatID", chatID, "model", modelName, "error", err)
		return
	}
	go func() {
		summaries := make(map[string]string, len(targets))
		for _, target := range targets {
			summary, err := a.generateImageSummary(ctx, chatID, client, modelName, target)
			if err != nil {
				slog.Warn("image_summary: failed to summarize image", "chatID", chatID, "image", target.Name, "error", err)
				continue
			}
			summaries[target.AttachmentID] = summary
		}
		if len(summaries) == 0 {
			return
		}
		lock := a.store.GetChatLock(chatID)
		lock.Lock()
		defer lock.Unlock()
		if err := a.persistImageSummaries(chatID, messageID, summaries); err != nil {
			slog.Warn("image_summary: failed to persist image summaries", "chatID", chatID, "messageID", messageID, "error", err)
		}
	}()
}

func (a *App) generateImageSummary(ctx context.Context, chatID string, client llm.Client, modelName string, image imageSummaryTarget) (string, error) {
	if strings.TrimSpace(image.AssetRelPath) == "" {
		return "", fmt.Errorf("image asset path is empty")
	}
	raw, err := attachments.ReadRelativeFile(a.dataDir, chatID, image.AssetRelPath)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	msg := llm.NewRichMessage("image-summary-request", llm.RoleUser, []llm.ContentBlock{
		&llm.ImageBlock{MimeType: image.MimeType, Data: raw, Name: image.Name},
		&llm.TextBlock{Text: imageSummaryPrompt},
	})
	stream, err := client.Chat(reqCtx, []llm.Message{msg}, &llm.ChatOptions{
		Model:           modelName,
		MaxOutputTokens: 512,
		Temperature:     0.2,
	})
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for {
		block, err := stream.Next(reqCtx)
		if err != nil {
			if err == io.EOF {
				break
			}
			return "", err
		}
		if text, ok := block.(*llm.TextBlock); ok {
			out.WriteString(text.Text)
		}
	}
	summary := strings.TrimSpace(out.String())
	if summary == "" {
		return "", fmt.Errorf("empty image summary")
	}
	return summary, nil
}

func (a *App) persistImageSummaries(chatID, messageID string, summaries map[string]string) error {
	if len(summaries) == 0 {
		return nil
	}
	if persister, ok := a.store.(state.MessagePersistence); ok {
		msgs, err := persister.GetMessages(chatID)
		if err != nil {
			return err
		}
		for _, msg := range msgs {
			if msg == nil || msg.ID != messageID {
				continue
			}
			updated, changed := messageWithImageSummaries(msg, summaries)
			if !changed {
				return nil
			}
			if err := persister.UpdateMessage(chatID, messageID, updated); err != nil {
				return err
			}
			break
		}
	}
	return a.store.SetState(func(s *state.AppState) *state.AppState {
		updatedState := s.Copy()
		chat := updatedState.Chats[chatID]
		if chat == nil {
			return updatedState
		}
		for i, msg := range chat.Messages {
			if msg == nil || msg.ID != messageID {
				continue
			}
			updatedMsg, changed := messageWithImageSummaries(msg, summaries)
			if changed {
				chat.Messages[i] = updatedMsg
			}
			break
		}
		return updatedState
	})
}

func messageWithImageSummaries(msg *message.AgentMessage, summaries map[string]string) (*message.AgentMessage, bool) {
	if msg == nil || len(msg.ContentBlocks) == 0 || len(summaries) == 0 {
		return msg, false
	}
	updated := *msg
	updated.ContentBlocks = append([]message.ContentBlock(nil), msg.ContentBlocks...)
	changed := false
	for i, block := range updated.ContentBlocks {
		if block.Image == nil || strings.TrimSpace(block.Image.Summary) != "" {
			continue
		}
		summary := strings.TrimSpace(summaries[block.Image.AttachmentID])
		if summary == "" {
			continue
		}
		image := *block.Image
		image.Summary = summary
		block.Image = &image
		updated.ContentBlocks[i] = block
		changed = true
	}
	if !changed {
		return msg, false
	}
	return &updated, true
}
