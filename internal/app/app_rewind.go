package app

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jaylen/karsa/internal/agent"
	"github.com/jaylen/karsa/internal/config"
	"github.com/jaylen/karsa/internal/filehistory"
	"github.com/jaylen/karsa/internal/message"
	"github.com/jaylen/karsa/internal/state"
)

// RewindCode restores files to the state at the given message.
func (a *App) RewindCode(chatID, messageID string) map[string]interface{} {
	unlock, err := a.beginRewind(chatID)
	if err != nil {
		return map[string]interface{}{"error": err.Error(), "restored": 0, "deleted": 0}
	}
	defer unlock()
	result, err := a.rewindCodeOnly(chatID, messageID)
	if err != nil {
		return map[string]interface{}{"error": err.Error(), "restored": 0, "deleted": 0}
	}
	return rewindResultMap(result)
}

// RewindConversation removes the target user message and all subsequent messages.
func (a *App) RewindConversation(chatID, messageID string) map[string]interface{} {
	unlock, err := a.beginRewind(chatID)
	if err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	defer unlock()
	if err := a.rewindConversationOnly(chatID, messageID); err != nil {
		return map[string]interface{}{"error": err.Error()}
	}
	return map[string]interface{}{"success": true}
}

// Rewind performs code, conversation, or combined rewind.
func (a *App) Rewind(chatID, messageID, mode string) map[string]interface{} {
	if mode == "" {
		mode = "both"
	}
	out := map[string]interface{}{"mode": mode}
	if mode != "code" && mode != "conversation" && mode != "both" {
		out["error"] = "invalid rewind mode"
		return out
	}
	unlock, err := a.beginRewind(chatID)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	defer unlock()
	if mode == "both" {
		result, err := a.rewindBoth(chatID, messageID)
		if err != nil {
			out["error"] = err.Error()
			if result != nil {
				for k, v := range rewindResultMap(result) {
					out[k] = v
				}
			}
			return out
		}
		for k, v := range rewindResultMap(result) {
			out[k] = v
		}
		out["conversationRewound"] = true
		return out
	}
	if mode == "code" || mode == "both" {
		result, err := a.rewindCodeOnly(chatID, messageID)
		if err != nil {
			out["error"] = err.Error()
			return out
		}
		for k, v := range rewindResultMap(result) {
			out[k] = v
		}
	}
	if mode == "conversation" || mode == "both" {
		if err := a.rewindConversationOnly(chatID, messageID); err != nil {
			out["error"] = err.Error()
			return out
		}
		out["conversationRewound"] = true
	}
	return out
}

func (a *App) beginRewind(chatID string) (func(), error) {
	if err := ensureNoActiveRunForRewind(chatID); err != nil {
		return nil, err
	}
	unlock := a.lockChatForRewind(chatID)
	if err := ensureNoActiveRunForRewind(chatID); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func (a *App) lockChatForRewind(chatID string) func() {
	if a == nil || a.store == nil || chatID == "" {
		return func() {}
	}
	lock := a.store.GetChatLock(chatID)
	lock.Lock()
	return lock.Unlock
}

func ensureNoActiveRunForRewind(chatID string) error {
	if chatID != "" && agent.GlobalRunRegistry.HasActiveRun(chatID) {
		return fmt.Errorf("cannot rewind while this chat has an active run")
	}
	return nil
}

func rewindResultMap(result *filehistory.RestoreResult) map[string]interface{} {
	if result == nil {
		return map[string]interface{}{}
	}
	return map[string]interface{}{
		"restored":      result.Restored,
		"deleted":       result.Deleted,
		"skipped":       result.Skipped,
		"transactionId": result.TransactionID,
		"rolledBack":    result.RolledBack,
	}
}

func (a *App) rewindCodeOnly(chatID, messageID string) (*filehistory.RestoreResult, error) {
	if _, _, err := a.conversationMessagesForRewind(chatID, messageID); err != nil {
		return nil, err
	}
	s, err := a.store.GetState()
	if err != nil {
		return nil, err
	}
	fhState, ok := s.FileHistory[chatID]
	if !ok || fhState == nil {
		return &filehistory.RestoreResult{}, nil
	}
	mgr := a.newFileHistoryManager(fhState, chatID)
	plan, snap, err := mgr.BuildRestorePlanFrom(messageID)
	if err != nil {
		if errors.Is(err, filehistory.ErrSnapshotNotFound) {
			return &filehistory.RestoreResult{}, nil
		}
		return nil, err
	}
	rollback, err := newRewindFileRollback(config.GetDataDir(), chatID, plan, snap)
	if err != nil {
		return nil, err
	}
	defer rollback.cleanup()

	result, err := mgr.RewindFrom(messageID)
	if err != nil {
		if errors.Is(err, filehistory.ErrSnapshotNotFound) {
			return &filehistory.RestoreResult{}, nil
		}
		return nil, err
	}
	if err := a.pruneFileHistorySnapshotsFrom(chatID, messageID); err != nil {
		if rollbackErr := rollback.restore(); rollbackErr != nil {
			return result, fmt.Errorf("%w; additionally failed to roll back file restore: %v", err, rollbackErr)
		}
		return nil, err
	}
	a.garbageCollectFileHistoryObjects(chatID)
	return result, nil
}

func (a *App) rewindBoth(chatID, messageID string) (*filehistory.RestoreResult, error) {
	if _, _, err := a.conversationMessagesForRewind(chatID, messageID); err != nil {
		return nil, err
	}

	s, err := a.store.GetState()
	if err != nil {
		return nil, err
	}
	fhState := s.FileHistory[chatID]
	var mgr *filehistory.Manager
	var rollback *rewindFileRollback
	var result *filehistory.RestoreResult
	if fhState != nil {
		mgr = a.newFileHistoryManager(fhState, chatID)
		plan, snap, err := mgr.BuildRestorePlanFrom(messageID)
		if err != nil {
			if !errors.Is(err, filehistory.ErrSnapshotNotFound) {
				return nil, err
			}
			plan = &filehistory.RestorePlan{}
			snap = nil
		}
		rollback, err = newRewindFileRollback(config.GetDataDir(), chatID, plan, snap)
		if err != nil {
			return nil, err
		}
		defer rollback.cleanup()

		result, err = mgr.RewindFrom(messageID)
		if err != nil {
			if errors.Is(err, filehistory.ErrSnapshotNotFound) {
				result = &filehistory.RestoreResult{}
			} else {
				return nil, err
			}
		}
	}
	if result == nil {
		result = &filehistory.RestoreResult{}
	}
	if err := a.rewindConversationOnly(chatID, messageID); err != nil {
		if rollback != nil {
			if rollbackErr := rollback.restore(); rollbackErr != nil {
				return result, fmt.Errorf("%w; additionally failed to roll back file restore: %v", err, rollbackErr)
			}
		}
		return result, err
	}
	a.garbageCollectFileHistoryObjects(chatID)
	return result, nil
}

type rewindFileRollback struct {
	dir     string
	entries []rewindFileRollbackEntry
}

type rewindFileRollbackEntry struct {
	path   string
	backup string
	exists bool
	mode   os.FileMode
}

func newRewindFileRollback(baseDir, chatID string, plan *filehistory.RestorePlan, snap *filehistory.Snapshot) (*rewindFileRollback, error) {
	rb := &rewindFileRollback{}
	if plan == nil || snap == nil || (len(plan.ToRestore) == 0 && len(plan.ToDelete) == 0) {
		return rb, nil
	}
	rb.dir = filepath.Join(filehistory.BackupDir(baseDir, chatID), "transactions", "pre-both-"+uuid.NewString())
	paths := append([]string{}, plan.ToRestore...)
	paths = append(paths, plan.ToDelete...)
	for _, rel := range paths {
		path := filepath.Join(snap.RootPath, filepath.FromSlash(rel))
		entry := rewindFileRollbackEntry{path: path}
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			rb.entries = append(rb.entries, entry)
			continue
		}
		if err != nil {
			return nil, err
		}
		entry.exists = true
		entry.mode = info.Mode().Perm()
		entry.backup = filepath.Join(rb.dir, rel)
		if err := os.MkdirAll(filepath.Dir(entry.backup), 0o755); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(entry.backup, data, entry.mode); err != nil {
			return nil, err
		}
		rb.entries = append(rb.entries, entry)
	}
	return rb, nil
}

func (rb *rewindFileRollback) restore() error {
	if rb == nil {
		return nil
	}
	var restoreErr error
	for i := len(rb.entries) - 1; i >= 0; i-- {
		entry := rb.entries[i]
		if !entry.exists {
			if err := os.Remove(entry.path); err != nil && !os.IsNotExist(err) && restoreErr == nil {
				restoreErr = err
			}
			continue
		}
		data, err := os.ReadFile(entry.backup)
		if err != nil {
			if restoreErr == nil {
				restoreErr = err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(entry.path), 0o755); err != nil {
			if restoreErr == nil {
				restoreErr = err
			}
			continue
		}
		if err := os.WriteFile(entry.path, data, entry.mode); err != nil && restoreErr == nil {
			restoreErr = err
		}
	}
	return restoreErr
}

func (rb *rewindFileRollback) cleanup() {
	if rb == nil || rb.dir == "" {
		return
	}
	if err := os.RemoveAll(rb.dir); err != nil {
		slog.Warn("filehistory: failed to cleanup rewind rollback", "dir", rb.dir, "error", err)
	}
}

func (a *App) pruneFileHistorySnapshotsFrom(chatID, messageID string) error {
	var prunedMessageIDs []string
	var pruneErr error
	if err := a.store.SetState(func(cur *state.AppState) *state.AppState {
		fh := cur.FileHistory[chatID]
		if fh == nil {
			return cur
		}
		idx := -1
		for i, snap := range fh.Snapshots {
			if snap.MessageID == messageID {
				idx = i
				break
			}
		}
		if idx < 0 {
			pruneErr = fmt.Errorf("snapshot not found")
			return cur
		}
		for _, snap := range fh.Snapshots[idx:] {
			prunedMessageIDs = append(prunedMessageIDs, snap.MessageID)
		}
		fh.Snapshots = fh.Snapshots[:idx]
		fh.SnapshotSeq = len(fh.Snapshots)
		cur.LastModified = time.Now()
		return cur
	}); err != nil {
		return err
	}
	if pruneErr != nil {
		return pruneErr
	}
	if persister, ok := a.store.(state.FileHistorySnapshotPersistence); ok {
		if err := persister.RemoveFileHistorySnapshots(chatID, prunedMessageIDs); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) rewindConversationOnly(chatID, messageID string) error {
	sourceMessages, idx, err := a.conversationMessagesForRewind(chatID, messageID)
	if err != nil {
		return err
	}
	if err := a.ensureChatInStateForRewind(chatID); err != nil {
		return err
	}
	truncatedMessages := sourceMessages[:idx]
	keptIDs := make(map[string]struct{}, len(truncatedMessages))
	for _, msg := range truncatedMessages {
		keptIDs[msg.ID] = struct{}{}
	}

	// Persist first for disk-backed sessions. This avoids updating in-memory
	// chat state if the transcript replacement cannot be written.
	if ss, ok := a.store.(*state.SessionStore); ok {
		if err := ss.ReplaceMessages(chatID, truncatedMessages); err != nil {
			return err
		}
	}

	var rewindErr error
	if err := a.store.SetState(func(cur *state.AppState) *state.AppState {
		chat, ok := cur.Chats[chatID]
		if !ok {
			rewindErr = fmt.Errorf("chat not found")
			return cur
		}
		chat.Messages = truncatedMessages
		if fh := cur.FileHistory[chatID]; fh != nil {
			filtered := make([]filehistory.Snapshot, 0, len(fh.Snapshots))
			for _, snap := range fh.Snapshots {
				if _, ok := keptIDs[snap.MessageID]; ok {
					filtered = append(filtered, snap)
				}
			}
			fh.Snapshots = filtered
			fh.SnapshotSeq = len(filtered)
		}
		chat.UpdatedAt = time.Now()
		cur.LastModified = time.Now()
		return cur
	}); err != nil {
		return err
	}
	if rewindErr != nil {
		return rewindErr
	}
	a.garbageCollectFileHistoryObjects(chatID)
	return nil
}

func (a *App) ensureChatInStateForRewind(chatID string) error {
	s, err := a.store.GetState()
	if err != nil {
		return err
	}
	if s.Chats[chatID] == nil {
		return fmt.Errorf("chat not found")
	}
	return nil
}

func (a *App) conversationMessagesForRewind(chatID, messageID string) ([]*message.AgentMessage, int, error) {
	var sourceMessages []*message.AgentMessage
	if persister, ok := a.store.(state.MessagePersistence); ok {
		msgs, err := persister.GetMessages(chatID)
		if err != nil {
			return nil, -1, err
		}
		sourceMessages = msgs
	} else {
		s, err := a.store.GetState()
		if err != nil {
			return nil, -1, err
		}
		chat, ok := s.Chats[chatID]
		if !ok {
			return nil, -1, fmt.Errorf("chat not found")
		}
		sourceMessages = chat.Messages
	}

	idx := -1
	for i, msg := range sourceMessages {
		if msg.ID == messageID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, -1, fmt.Errorf("message not found")
	}
	return sourceMessages, idx, nil
}

func (a *App) garbageCollectFileHistoryObjects(chatID string) {
	s, err := a.store.GetState()
	if err != nil {
		slog.Warn("filehistory: failed to load state for gc", "chatID", chatID, "error", err)
		return
	}
	fhState := s.FileHistory[chatID]
	result, err := filehistory.GarbageCollectObjects(config.GetDataDir(), chatID, fhState)
	if err != nil {
		slog.Warn("filehistory: object gc failed", "chatID", chatID, "error", err)
		return
	}
	if result.Removed > 0 {
		slog.Info("filehistory: object gc complete", "chatID", chatID, "removed", result.Removed, "referenced", result.Referenced)
	}
}

// GetRewindDiffStats returns statistics about what would change if rewinding to the given message.
func (a *App) GetRewindDiffStats(chatID, messageID string) map[string]interface{} {
	s, err := a.store.GetState()
	if err != nil {
		return map[string]interface{}{"error": err.Error()}
	}

	fhState, ok := s.FileHistory[chatID]
	if !ok {
		return emptyRewindDiffStatsMap()
	}

	mgr := a.newFileHistoryManager(fhState, chatID)
	stats, err := mgr.GetDiffStatsFrom(messageID)
	if err != nil {
		if errors.Is(err, filehistory.ErrSnapshotNotFound) {
			return emptyRewindDiffStatsMap()
		}
		return map[string]interface{}{"error": err.Error()}
	}

	return map[string]interface{}{
		"filesChanged": stats.FilesChanged,
		"insertions":   stats.Insertions,
		"deletions":    stats.Deletions,
		"skipped":      stats.Skipped,
	}
}

func emptyRewindDiffStatsMap() map[string]interface{} {
	return map[string]interface{}{
		"filesChanged": nil,
		"insertions":   0,
		"deletions":    0,
		"skipped":      nil,
	}
}

func (a *App) newFileHistoryManager(fhState *filehistory.State, chatID string) *filehistory.Manager {
	mgr := filehistory.NewManager(fhState, config.GetDataDir(), chatID)
	if a.configMgr != nil {
		mgr.SetIgnorePatterns(a.configMgr.GetStringSlice("workspace_journal_ignore_patterns"))
	}
	return mgr
}
