//go:build !windows

package processutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLookPathEnvFindsExecutableInEnvPath(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "npx")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// PATH that points at our temp dir; deliberately not the process PATH.
	env := []string{"PATH=" + dir}
	got, err := LookPathEnv("npx", env)
	if err != nil {
		t.Fatalf("LookPathEnv() error = %v", err)
	}
	if got != bin {
		t.Fatalf("LookPathEnv() = %q, want %q", got, bin)
	}
}

func TestLookPathEnvNotFound(t *testing.T) {
	if _, err := LookPathEnv("definitely-not-a-real-binary", []string{"PATH=" + t.TempDir()}); err == nil {
		t.Fatal("expected error for missing executable, got nil")
	}
}

func TestLookPathEnvAbsolutePathPassThrough(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "tool")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := LookPathEnv(bin, nil)
	if err != nil {
		t.Fatalf("LookPathEnv() error = %v", err)
	}
	if got != bin {
		t.Fatalf("LookPathEnv() = %q, want %q", got, bin)
	}
}

func TestLookPathEnvNonExecutableSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "npx"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LookPathEnv("npx", []string{"PATH=" + dir}); err == nil {
		t.Fatal("expected error for non-executable file, got nil")
	}
}
