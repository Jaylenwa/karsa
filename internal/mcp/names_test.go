package mcp

import "testing"

func TestSafeToolNameSanitizesAndCollides(t *testing.T) {
	used := map[string]int{}
	first := safeToolName("my server!", "read.file/now", used)
	second := safeToolName("my server!", "read.file/now", used)
	if first != "mcp__my_server__read_file_now" {
		t.Fatalf("first name = %q", first)
	}
	if second != "mcp__my_server__read_file_now_2" {
		t.Fatalf("second name = %q", second)
	}
}

func TestSafeToolNameMaxLength(t *testing.T) {
	name := safeToolName("server-with-a-very-long-name-that-keeps-going", "tool-with-a-very-long-name-that-keeps-going-and-going", nil)
	if len(name) > maxToolNameLen {
		t.Fatalf("name length = %d, want <= %d (%q)", len(name), maxToolNameLen, name)
	}
}
