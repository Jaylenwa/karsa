package secret

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	b := New(filepath.Join(t.TempDir(), ".key"))
	enc, err := b.Encrypt("super-secret", "app-123")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == "super-secret" {
		t.Fatalf("ciphertext must not equal plaintext")
	}
	got, err := b.Decrypt(enc, "app-123")
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != "super-secret" {
		t.Fatalf("round-trip mismatch: %q", got)
	}
}

func TestDecryptFailsOnWrongAAD(t *testing.T) {
	b := New(filepath.Join(t.TempDir(), ".key"))
	enc, _ := b.Encrypt("s", "app-123")
	if _, err := b.Decrypt(enc, "app-OTHER"); err == nil {
		t.Fatalf("decrypt with wrong aad must fail (tamper/cross-paste protection)")
	}
}

func TestDecryptPersistsAcrossInstances(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, ".key")
	enc, err := New(keyPath).Encrypt("v", "a")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	// A fresh Box using the same key file decrypts prior ciphertext.
	got, err := New(keyPath).Decrypt(enc, "a")
	if err != nil || got != "v" {
		t.Fatalf("decrypt across instances failed: %q err=%v", got, err)
	}
}

func TestKeyFileCreateOncePermsAndStability(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, ".key")
	b := New(keyPath)
	if _, err := b.Encrypt("x", "a"); err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("key file missing: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("key file perms = %v, want 0600", info.Mode().Perm())
	}
	keyBefore, _ := os.ReadFile(keyPath)
	// A second Box must reuse the existing key, not overwrite it.
	if _, err := New(keyPath).Encrypt("y", "a"); err != nil {
		t.Fatalf("second Encrypt: %v", err)
	}
	keyAfter, _ := os.ReadFile(keyPath)
	if string(keyBefore) != string(keyAfter) {
		t.Fatalf("key file must be create-once (stable across boxes)")
	}
}
