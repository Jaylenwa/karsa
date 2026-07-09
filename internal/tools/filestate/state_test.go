package filestate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRequireObservedRejectsMissingAndStaleFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}

	state := New()
	if err := state.RequireObserved(file, false); err == nil {
		t.Fatal("RequireObserved succeeded without a read")
	}

	size, modTime, hash, err := Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state.RecordRead(file, size, modTime, hash, 1, 2, true)
	if err := state.RequireObserved(file, false); err != nil {
		t.Fatalf("RequireObserved after read failed: %v", err)
	}

	if err := os.WriteFile(file, []byte("changed\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := state.RequireObserved(file, false); err == nil {
		t.Fatal("RequireObserved succeeded after external change")
	}
}

func TestRequireObservedTextAllowsOnlyReadRanges(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	content := "one\ntwo\nthree\n"
	if err := os.WriteFile(file, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	size, modTime, hash, err := Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state := New()
	state.RecordRead(file, size, modTime, hash, 2, 2, false)

	if err := state.RequireObservedText(file, content, "two", false); err != nil {
		t.Fatalf("RequireObservedText for read line failed: %v", err)
	}
	if err := state.RequireObservedText(file, content, "three", false); err == nil {
		t.Fatal("RequireObservedText succeeded for unread line")
	}
}

func TestRequireObservedRequiresFullReadForOverwrite(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("one\ntwo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	size, modTime, hash, err := Snapshot(file)
	if err != nil {
		t.Fatal(err)
	}
	state := New()
	state.RecordRead(file, size, modTime, hash, 1, 1, false)
	if err := state.RequireObserved(file, true); err == nil {
		t.Fatal("RequireObserved allowed overwrite after partial read")
	}

	state.RecordRead(file, size, modTime, hash, 1, 2, true)
	if err := state.RequireObserved(file, true); err != nil {
		t.Fatalf("RequireObserved rejected full read: %v", err)
	}
}
