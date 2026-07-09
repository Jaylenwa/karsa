package memory

import (
	"context"
	"strings"
	"testing"
)

func TestExtractWritesAndDeletes(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir, "/some/project")
	// Seed an existing project memory that the model will choose to delete.
	if _, _, err := store.Write("", Memory{Filename: "old", Name: "Old", Description: "stale", Type: TypeProject, Body: "x"}); err != nil {
		t.Fatal(err)
	}

	fake := func(ctx context.Context, system, user string) (string, error) {
		// The transcript and existing memories should be visible to the model.
		if !strings.Contains(user, "Existing memories") || !strings.Contains(user, "old") {
			t.Errorf("user prompt missing context: %s", user)
		}
		return "```json\n" + `{"operations":[
			{"action":"write","filename":"user_role.md","name":"User role","description":"senior Go engineer","type":"user","content":"Ten years of Go."},
			{"action":"delete","filename":"old.md"}
		]}` + "\n```", nil
	}

	res, err := Extract(context.Background(), store, "User: I've written Go for ten years.", fake)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(res.Written) != 1 || res.Written[0] != "user_role.md" {
		t.Errorf("unexpected written: %+v", res.Written)
	}
	if len(res.Deleted) != 1 || res.Deleted[0] != "old.md" {
		t.Errorf("unexpected deleted: %+v", res.Deleted)
	}

	// A user-type memory must route to the global layer, not the project one.
	m, err := store.Read("user_role.md")
	if err != nil {
		t.Fatalf("read written memory: %v", err)
	}
	if m.Scope != ScopeGlobal {
		t.Errorf("user memory should land in global scope, got %s", m.Scope)
	}
	if m.Type != TypeUser || !strings.Contains(m.Body, "Ten years") {
		t.Errorf("written memory wrong: %+v", m)
	}
}

func TestExtractSkipsInvalidOps(t *testing.T) {
	store := NewStore(t.TempDir(), "")
	fake := func(ctx context.Context, system, user string) (string, error) {
		return `{"operations":[
			{"action":"write","filename":"bad.md","name":"x","type":"bogus","content":"y"},
			{"action":"write","filename":"","name":"x","type":"user","content":"y"},
			{"action":"noop"}
		]}`, nil
	}
	res, err := Extract(context.Background(), store, "User: hi", fake)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if res.Changed() {
		t.Errorf("invalid ops should produce no changes, got %+v", res)
	}
}

func TestExtractEmptyTranscript(t *testing.T) {
	store := NewStore(t.TempDir(), "")
	called := false
	fake := func(ctx context.Context, system, user string) (string, error) {
		called = true
		return "{}", nil
	}
	if _, err := Extract(context.Background(), store, "   ", fake); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Error("LLM should not be called for an empty transcript")
	}
}

func TestExtractHandlesNonJSON(t *testing.T) {
	store := NewStore(t.TempDir(), "")
	fake := func(ctx context.Context, system, user string) (string, error) {
		return "I could not find anything worth saving.", nil
	}
	res, err := Extract(context.Background(), store, "User: hello", fake)
	if err != nil {
		t.Fatalf("Extract should tolerate non-JSON: %v", err)
	}
	if res.Changed() {
		t.Errorf("expected no changes, got %+v", res)
	}
}

func TestExtractRoutesScopeOverride(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir, "/some/project")
	fake := func(ctx context.Context, system, user string) (string, error) {
		// A project-type memory explicitly forced into the global layer.
		return `{"operations":[
			{"action":"write","filename":"note.md","name":"Note","description":"d","type":"project","scope":"global","content":"c"}
		]}`, nil
	}
	if _, err := Extract(context.Background(), store, "User: hi", fake); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	m, err := store.Read("note.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if m.Scope != ScopeGlobal {
		t.Errorf("explicit scope override ignored, got %s", m.Scope)
	}
}
