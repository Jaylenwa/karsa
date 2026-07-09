package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jaylen/karsa/internal/llm"
	"github.com/jaylen/karsa/internal/memory"
)

const (
	// memExtractMaxMessages caps how many recent messages feed the extractor.
	memExtractMaxMessages = 40
	// memExtractMaxTranscriptChars caps the transcript size sent to the model.
	memExtractMaxTranscriptChars = 24000
	// memExtractTimeout bounds the background extraction call.
	memExtractTimeout = 90 * time.Second
)

// ResetMemory deletes all long-term memory stores: the shared global layer and
// every isolated project layer under Karsa's data directory.
func (a *App) ResetMemory() map[string]interface{} {
	if strings.TrimSpace(a.dataDir) == "" {
		return map[string]interface{}{"success": false, "error": "data directory is not configured"}
	}

	targets := []string{memory.GlobalDir(a.dataDir)}
	projectsDir := filepath.Join(a.dataDir, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil && !os.IsNotExist(err) {
		return map[string]interface{}{"success": false, "error": err.Error()}
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		targets = append(targets, filepath.Join(projectsDir, entry.Name(), "memory"))
	}

	cleanDataDir := filepath.Clean(a.dataDir)
	for _, target := range targets {
		cleanTarget := filepath.Clean(target)
		if cleanTarget != cleanDataDir && !strings.HasPrefix(cleanTarget, cleanDataDir+string(filepath.Separator)) {
			return map[string]interface{}{"success": false, "error": "refusing to delete memory outside data directory"}
		}
		if err := os.RemoveAll(cleanTarget); err != nil {
			return map[string]interface{}{"success": false, "error": err.Error()}
		}
	}
	a.resetEngine()
	return map[string]interface{}{"success": true}
}

// triggerMemoryExtraction launches a best-effort background pass that distills
// durable memories from a finished conversation turn. The runtime-driven memory
// tools handle in-conversation saves, while this catches anything the agent did
// not record itself.
//
// It is fire-and-forget: failures are logged and never surface to the user.
func (a *App) triggerMemoryExtraction(chatID, workingDir string) {
	if chatID == "" {
		return
	}
	if a.configMgr == nil || !a.configMgr.GetBool("memory_auto_extract", false) {
		return
	}
	// Skip if an extraction for this chat is already running.
	if _, busy := a.memExtractInflight.LoadOrStore(chatID, true); busy {
		return
	}

	go func() {
		defer a.memExtractInflight.Delete(chatID)

		transcript := a.buildMemoryTranscript(chatID)
		if strings.TrimSpace(transcript) == "" {
			return
		}

		client, modelName := a.resolveMemoryClient(chatID)
		if client == nil {
			return
		}

		store := memory.NewStore(a.dataDir, workingDir)
		ctx, cancel := context.WithTimeout(context.Background(), memExtractTimeout)
		defer cancel()

		call := func(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
			return completeOnce(ctx, client, modelName, systemPrompt, userPrompt)
		}

		result, err := memory.Extract(ctx, store, transcript, call)
		if err != nil {
			slog.Debug("memory: extraction failed", "chatID", chatID, "error", err)
			return
		}
		if result.Changed() {
			slog.Info("memory: extraction updated store",
				"chatID", chatID,
				"written", result.Written,
				"deleted", result.Deleted)
		}
	}()
}

// buildMemoryTranscript renders the recent user/assistant turns of a chat into a
// plain-text transcript for the extractor. Tool-result and system/meta messages
// are skipped to keep the signal high.
func (a *App) buildMemoryTranscript(chatID string) string {
	appState, err := a.store.GetState()
	if err != nil || appState == nil {
		return ""
	}
	chat, ok := appState.Chats[chatID]
	if !ok {
		return ""
	}

	msgs := chat.Messages
	if len(msgs) > memExtractMaxMessages {
		msgs = msgs[len(msgs)-memExtractMaxMessages:]
	}

	var sb strings.Builder
	for _, m := range msgs {
		if m == nil || m.IsMeta {
			continue
		}
		var role string
		switch m.Type {
		case "user":
			role = "User"
		case "assistant":
			role = "Assistant"
		default:
			continue
		}
		text := strings.TrimSpace(m.Content)
		if text == "" {
			continue
		}
		sb.WriteString(role)
		sb.WriteString(": ")
		sb.WriteString(text)
		sb.WriteString("\n\n")
	}

	transcript := sb.String()
	if len(transcript) > memExtractMaxTranscriptChars {
		// Keep the most recent content.
		transcript = "…(earlier conversation omitted)\n\n" + transcript[len(transcript)-memExtractMaxTranscriptChars:]
	}
	return transcript
}

// resolveMemoryClient returns an LLM client and model reference to use for the
// extraction pass, based on the chat's configured model.
func (a *App) resolveMemoryClient(chatID string) (llm.Client, string) {
	modelName := a.GetSessionModel(chatID)
	if modelName == "" {
		return nil, ""
	}
	client, _, err := llm.NewClientFromCatalog(a.catalog, modelName)
	if err != nil {
		slog.Debug("memory: could not resolve client for extraction", "chatID", chatID, "model", modelName, "error", err)
		return nil, ""
	}
	return client, modelName
}

// completeOnce performs a single non-streaming completion by draining the
// client's stream and concatenating its text blocks.
func completeOnce(ctx context.Context, client llm.Client, modelName, systemPrompt, userPrompt string) (string, error) {
	msgs := []llm.Message{
		llm.NewSimpleMessage("mem-extract", llm.RoleUser, userPrompt),
	}
	stream, err := client.Chat(ctx, msgs, &llm.ChatOptions{
		Model:        modelName,
		SystemPrompt: systemPrompt,
		Temperature:  0,
	})
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	for {
		block, err := stream.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return "", err
		}
		if tb, ok := block.(*llm.TextBlock); ok {
			sb.WriteString(tb.Text)
		}
	}
	return sb.String(), nil
}
