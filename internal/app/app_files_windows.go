//go:build windows

package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/jaylen/karsa/internal/processutil"
)

// revealInFileManager opens Explorer with the file selected. explorer.exe
// returns a non-zero exit code even on success, so only a failure to start the
// process is treated as an error.
func revealInFileManager(filePath string) error {
	cmd := exec.Command("explorer", "/select,"+filePath)
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return nil
		}
		return err
	}
	return nil
}

// moveToTrash sends the file or directory to the Windows Recycle Bin via the
// Microsoft.VisualBasic file APIs (the supported way to recycle from a script).
func moveToTrash(filePath string) error {
	info, err := os.Stat(filePath)
	if err != nil {
		return err
	}
	script := recycleBinScript(filePath, info.IsDir())
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	processutil.ConfigureBackgroundProcess(cmd)
	return cmd.Run()
}

func recycleBinScript(filePath string, isDir bool) string {
	escaped := strings.ReplaceAll(filePath, "'", "''")
	method := "DeleteFile"
	if isDir {
		method = "DeleteDirectory"
	}
	return fmt.Sprintf(
		"Add-Type -AssemblyName Microsoft.VisualBasic; "+
			"[Microsoft.VisualBasic.FileIO.FileSystem]::%s('%s','OnlyErrorDialogs','SendToRecycleBin')",
		method,
		escaped,
	)
}
