//go:build windows

package processutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLookPathEnvResolvesPathExt(t *testing.T) {
	dir := t.TempDir()
	// `npx` on Windows is really `npx.cmd`; the bare name must resolve to it.
	bin := filepath.Join(dir, "npx.cmd")
	if err := os.WriteFile(bin, []byte("@echo off\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	env := []string{"Path=" + dir, "PATHEXT=.COM;.EXE;.BAT;.CMD"}
	got, err := LookPathEnv("npx", env)
	if err != nil {
		t.Fatalf("LookPathEnv() error = %v", err)
	}
	if got != bin {
		t.Fatalf("LookPathEnv() = %q, want %q", got, bin)
	}
}

func TestLookPathEnvCaseInsensitivePathKey(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "tool.exe")
	if err := os.WriteFile(bin, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Lower-case "path" key must still be found.
	if _, err := LookPathEnv("tool", []string{"path=" + dir}); err != nil {
		t.Fatalf("LookPathEnv() error = %v", err)
	}
}

func TestLookPathEnvNotFoundWindows(t *testing.T) {
	if _, err := LookPathEnv("definitely-not-real", []string{"Path=" + t.TempDir()}); err == nil {
		t.Fatal("expected error for missing executable, got nil")
	}
}
