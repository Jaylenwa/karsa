package sessions

import (
	"path/filepath"

	"github.com/jaylen/karsa/internal/projectpaths"
)

// resolveSessionsDir returns <dataDir>/sessions
func resolveSessionsDir(dataDir string) string {
	return filepath.Join(dataDir, "sessions")
}

// resolveSessionsIndexPath returns <dataDir>/sessions.json.
//
// The index is a global catalog of every session (project and chat), so it
// lives at the top level alongside config.json rather than inside the sessions/
// directory (which now holds only chat-session data).
func resolveSessionsIndexPath(dataDir string) string {
	return filepath.Join(dataDir, "sessions.json")
}

// sessionDirForEntry returns the on-disk directory for a session given its index
// entry. Project sessions are isolated under their project directory (a sibling
// of the project's memory/), while chat sessions and any session without a
// project path live in the global sessions directory.
//
//	project session -> <dataDir>/projects/<encoded-path>/sessions/<chatID>
//	otherwise        -> <dataDir>/sessions/<chatID>
func sessionDirForEntry(dataDir string, entry *SessionEntry, chatID string) string {
	if entry != nil && entry.SessionType == "project" && entry.ProjectPath != "" {
		return filepath.Join(projectpaths.ProjectDir(dataDir, entry.ProjectPath), "sessions", chatID)
	}
	return filepath.Join(resolveSessionsDir(dataDir), chatID)
}

// resolveSessionDir returns the directory for a session, project-aware via entry.
func resolveSessionDir(dataDir string, entry *SessionEntry, chatID string) string {
	return sessionDirForEntry(dataDir, entry, chatID)
}

// resolveSessionTranscriptPath returns <sessionDir>/session.jsonl
func resolveSessionTranscriptPath(dataDir string, entry *SessionEntry, chatID string) string {
	return filepath.Join(sessionDirForEntry(dataDir, entry, chatID), "session.jsonl")
}

// resolveSessionRulesPath returns <sessionDir>/session_rules.json
func resolveSessionRulesPath(dataDir string, entry *SessionEntry, chatID string) string {
	return filepath.Join(sessionDirForEntry(dataDir, entry, chatID), "session_rules.json")
}

// lookupEntry reads the global sessions index to find a session entry by chatID.
// It is used by the exported, index-less helpers so external callers that only
// hold (dataDir, chatID) still resolve to the project-aware directory.
func lookupEntry(dataDir, chatID string) *SessionEntry {
	index, err := LoadIndex(resolveSessionsIndexPath(dataDir))
	if err != nil {
		return nil
	}
	return index[normalizeChatID(chatID)]
}

// ResolveSessionDir exposes the session directory path for callers that manage
// session-scoped assets. It consults the global index to stay project-aware.
func ResolveSessionDir(dataDir, chatID string) string {
	return sessionDirForEntry(dataDir, lookupEntry(dataDir, chatID), chatID)
}

// ResolveSessionAssetsDir returns <sessionDir>/assets, project-aware.
func ResolveSessionAssetsDir(dataDir, chatID string) string {
	return filepath.Join(ResolveSessionDir(dataDir, chatID), "assets")
}
