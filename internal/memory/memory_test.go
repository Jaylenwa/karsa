package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodeKey(t *testing.T) {
	cases := map[string]string{
		"/Users/jaylen/go/src/karsa": "Users-jaylen-go-src-karsa",
		"/":                          "root",
		"relative/path":              "relative-path",
	}
	for in, want := range cases {
		if got := EncodeKey(in); got != want {
			t.Errorf("EncodeKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveDir(t *testing.T) {
	dataDir := "/data/.karsa"

	// Chat sandbox lives under dataDir -> global store.
	sandbox := filepath.Join(dataDir, "sandbox", "chat123")
	if got := ResolveDir(dataDir, sandbox); got != GlobalDir(dataDir) {
		t.Errorf("sandbox should map to global dir, got %q", got)
	}

	// Empty working dir -> global store.
	if got := ResolveDir(dataDir, ""); got != GlobalDir(dataDir) {
		t.Errorf("empty working dir should map to global dir, got %q", got)
	}

	// Project path -> isolated store.
	project := "/Users/jaylen/go/src/karsa"
	want := filepath.Join(dataDir, "projects", EncodeKey(project), "memory")
	if got := ResolveDir(dataDir, project); got != want {
		t.Errorf("ResolveDir project = %q, want %q", got, want)
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	body := "User is a senior Go engineer.\n\n**Why:** stated directly."
	filename, err := Write(dir, Memory{
		Filename:    "user_role",
		Name:        "User role",
		Description: "senior Go engineer",
		Type:        TypeUser,
		Body:        body,
	})
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if filename != "user_role.md" {
		t.Fatalf("filename = %q, want user_role.md", filename)
	}

	m, err := Read(dir, "user_role.md")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if m.Name != "User role" || m.Type != TypeUser || m.Description != "senior Go engineer" {
		t.Errorf("frontmatter not preserved: %+v", m)
	}
	if strings.TrimSpace(m.Body) != strings.TrimSpace(body) {
		t.Errorf("body = %q, want %q", m.Body, body)
	}
}

func TestIndexRegeneration(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, Memory{Filename: "a", Name: "Alpha", Description: "hook a", Type: TypeProject, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, Memory{Filename: "b", Name: "Beta", Description: "hook b", Type: TypeFeedback, Body: "y"}); err != nil {
		t.Fatal(err)
	}

	idx := ReadIndex(dir)
	if !strings.Contains(idx, "[Alpha](a.md) — hook a") || !strings.Contains(idx, "[Beta](b.md) — hook b") {
		t.Errorf("index missing entries:\n%s", idx)
	}

	// Deleting one removes its line.
	if err := Delete(dir, "a.md"); err != nil {
		t.Fatal(err)
	}
	idx = ReadIndex(dir)
	if strings.Contains(idx, "Alpha") {
		t.Errorf("deleted memory still in index:\n%s", idx)
	}
	if !strings.Contains(idx, "Beta") {
		t.Errorf("remaining memory missing from index:\n%s", idx)
	}

	// Deleting the last memory removes the index file entirely.
	if err := Delete(dir, "b.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, IndexFile)); !os.IsNotExist(err) {
		t.Errorf("index file should be removed when empty, err=%v", err)
	}
}

func TestWriteValidation(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, Memory{Filename: "x", Name: "X", Type: "bogus", Body: "b"}); err == nil {
		t.Error("expected error for invalid type")
	}
	if _, err := Write(dir, Memory{Filename: "MEMORY.md", Name: "X", Type: TypeUser, Body: "b"}); err == nil {
		t.Error("expected error for reserved index filename")
	}
	if _, err := Write(dir, Memory{Filename: "x", Name: "", Type: TypeUser, Body: "b"}); err == nil {
		t.Error("expected error for empty name")
	}
}

func TestStoreRoutingAndLayering(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir, "/some/project")
	if !store.HasProject() {
		t.Fatal("project session should have a project layer")
	}

	// user/feedback default to global; project/reference default to project.
	if _, sc, err := store.Write("", Memory{Filename: "u", Name: "U", Type: TypeUser, Body: "b"}); err != nil || sc != ScopeGlobal {
		t.Fatalf("user write scope=%s err=%v", sc, err)
	}
	if _, sc, err := store.Write("", Memory{Filename: "p", Name: "P", Type: TypeProject, Body: "b"}); err != nil || sc != ScopeProject {
		t.Fatalf("project write scope=%s err=%v", sc, err)
	}

	// Both layers are visible via the store's List.
	mems, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(mems) != 2 {
		t.Fatalf("expected 2 memories across layers, got %d", len(mems))
	}

	// The global memory lands in the shared dir, not the project dir.
	if _, err := Read(store.GlobalDir(), "u.md"); err != nil {
		t.Errorf("user memory should be in global dir: %v", err)
	}
	if _, err := Read(store.ProjectDir(), "p.md"); err != nil {
		t.Errorf("project memory should be in project dir: %v", err)
	}

	// A chat (global-only) store collapses project writes to global.
	chat := NewStore(dataDir, "")
	if chat.HasProject() {
		t.Fatal("chat session should not have a project layer")
	}
	if _, sc, err := chat.Write("project", Memory{Filename: "r", Name: "R", Type: TypeReference, Body: "b"}); err != nil || sc != ScopeGlobal {
		t.Fatalf("chat project write should collapse to global, scope=%s err=%v", sc, err)
	}
}

func TestPromptSectionLayered(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir, "/some/project")
	if _, _, err := store.Write("", Memory{Filename: "u", Name: "User", Description: "global hook", Type: TypeUser, Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Write("", Memory{Filename: "p", Name: "Proj", Description: "project hook", Type: TypeProject, Body: "b"}); err != nil {
		t.Fatal(err)
	}
	sec := PromptSection(dataDir, "/some/project")
	if !strings.Contains(sec, "Global (personal) memory") || !strings.Contains(sec, "global hook") {
		t.Errorf("missing global layer:\n%s", sec)
	}
	if !strings.Contains(sec, "Project memory") || !strings.Contains(sec, "project hook") {
		t.Errorf("missing project layer:\n%s", sec)
	}
}

func TestPromptSection(t *testing.T) {
	dataDir := t.TempDir()
	// No memories yet: still returns instructions.
	sec := PromptSection(dataDir, "/some/project")
	if !strings.Contains(sec, "Long-term memory") || !strings.Contains(sec, "No memories recorded yet") {
		t.Errorf("unexpected empty prompt section:\n%s", sec)
	}

	// After writing, the index content shows up.
	dir := ResolveDir(dataDir, "/some/project")
	if _, err := Write(dir, Memory{Filename: "u", Name: "User", Description: "likes terse replies", Type: TypeUser, Body: "b"}); err != nil {
		t.Fatal(err)
	}
	sec = PromptSection(dataDir, "/some/project")
	if !strings.Contains(sec, "likes terse replies") {
		t.Errorf("prompt section missing index content:\n%s", sec)
	}
}
