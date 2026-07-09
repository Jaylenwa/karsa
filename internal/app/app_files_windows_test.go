//go:build windows

package app

import (
	"strings"
	"testing"
)

func TestRecycleBinScriptSelectsFileOrDirectoryAPI(t *testing.T) {
	fileScript := recycleBinScript(`C:\Users\Jaylen\file's.txt`, false)
	if !strings.Contains(fileScript, "DeleteFile") || !strings.Contains(fileScript, `file''s.txt`) {
		t.Fatalf("file script = %q, want DeleteFile with escaped apostrophe", fileScript)
	}

	dirScript := recycleBinScript(`C:\Users\Jaylen\folder`, true)
	if !strings.Contains(dirScript, "DeleteDirectory") || !strings.Contains(dirScript, "folder") {
		t.Fatalf("directory script = %q, want DeleteDirectory", dirScript)
	}
}
