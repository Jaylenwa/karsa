package filewatch

import (
	"path/filepath"
	"testing"
)

func TestResolveChildPathRejectsEscapes(t *testing.T) {
	root := t.TempDir()

	if _, err := ResolveChildPath(root, "../outside"); err == nil {
		t.Fatal("expected parent directory escape to be rejected")
	}
	if _, err := ResolveChildPath(root, filepath.Join("nested", "..", "..", "outside")); err == nil {
		t.Fatal("expected cleaned parent directory escape to be rejected")
	}
	if _, err := ResolveChildPath(root, filepath.Join(root, "absolute")); err == nil {
		t.Fatal("expected absolute child path to be rejected")
	}
}

func TestResolveChildPathAllowsRootAndChildren(t *testing.T) {
	root := t.TempDir()

	resolvedRoot, err := ResolveChildPath(root, "")
	if err != nil {
		t.Fatalf("expected empty relative path to resolve root: %v", err)
	}
	if resolvedRoot != root {
		t.Fatalf("expected root %q, got %q", root, resolvedRoot)
	}

	child, err := ResolveChildPath(root, filepath.Join("dir", "file.txt"))
	if err != nil {
		t.Fatalf("expected child path to resolve: %v", err)
	}
	expected := filepath.Join(root, "dir", "file.txt")
	if child != expected {
		t.Fatalf("expected child %q, got %q", expected, child)
	}
}
