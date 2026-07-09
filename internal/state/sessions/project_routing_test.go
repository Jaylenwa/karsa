package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jaylen/karsa/internal/projectpaths"
)

// TestProjectSessionLandsUnderProject verifies that a project session's
// transcript, rules, and assets live under the project directory (a sibling of
// the project's memory/), while a chat session stays in the global sessions dir.
func TestProjectSessionLandsUnderProject(t *testing.T) {
	dataDir := t.TempDir()
	mgr, err := NewManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	projectPath := "/Users/jaylen/go/src/karsa"
	projectDir := projectpaths.ProjectDir(dataDir, projectPath)

	// Project session.
	if _, err := mgr.CreateSession("proj1", "P", "", "project", "pid", projectPath, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage("proj1", &TranscriptMessage{Type: "user", Role: "user", Content: "hi"}); err != nil {
		t.Fatal(err)
	}

	wantTranscript := filepath.Join(projectDir, "sessions", "proj1", "session.jsonl")
	if _, err := os.Stat(wantTranscript); err != nil {
		t.Errorf("project transcript not at %s: %v", wantTranscript, err)
	}
	// memory/ and sessions/ must be siblings under the same projects/<encoded>/.
	if got := filepath.Dir(filepath.Dir(filepath.Dir(wantTranscript))); got != projectDir {
		t.Errorf("sessions not a sibling of memory under %s, got %s", projectDir, got)
	}

	// Round-trip read goes through the project-aware resolver.
	msgs, err := mgr.GetMessages("proj1")
	if err != nil || len(msgs) != 1 || msgs[0].Content != "hi" {
		t.Errorf("GetMessages round-trip failed: %v / %+v", err, msgs)
	}

	// Rules and assets follow the session into the project dir.
	if err := SaveSessionRules(dataDir, &SessionRules{ChatID: "proj1"}); err != nil {
		t.Fatal(err)
	}
	wantRules := filepath.Join(projectDir, "sessions", "proj1", "session_rules.json")
	if _, err := os.Stat(wantRules); err != nil {
		t.Errorf("project rules not at %s: %v", wantRules, err)
	}
	wantAssets := filepath.Join(projectDir, "sessions", "proj1", "assets")
	if got := ResolveSessionAssetsDir(dataDir, "proj1"); got != wantAssets {
		t.Errorf("assets dir = %s, want %s", got, wantAssets)
	}

	// Chat session stays in the global sessions directory.
	if _, err := mgr.CreateSession("chat1", "C", "", "chat", "", "", "/sandbox/chat1"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AppendMessage("chat1", &TranscriptMessage{Type: "user", Role: "user", Content: "yo"}); err != nil {
		t.Fatal(err)
	}
	wantChat := filepath.Join(dataDir, "sessions", "chat1", "session.jsonl")
	if _, err := os.Stat(wantChat); err != nil {
		t.Errorf("chat transcript not at %s: %v", wantChat, err)
	}
}

// TestSessionsIndexAtTopLevel verifies the index lives at <dataDir>/sessions.json
// (alongside config.json), not inside the sessions/ directory.
func TestSessionsIndexAtTopLevel(t *testing.T) {
	dataDir := t.TempDir()
	mgr, err := NewManager(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateSession("c1", "C", "", "chat", "", "", ""); err != nil {
		t.Fatal(err)
	}
	mgr.Close()

	if _, err := os.Stat(filepath.Join(dataDir, "sessions.json")); err != nil {
		t.Errorf("index should be at <dataDir>/sessions.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "sessions", "sessions.json")); !os.IsNotExist(err) {
		t.Errorf("index should NOT be inside sessions/ dir, stat err=%v", err)
	}
}
