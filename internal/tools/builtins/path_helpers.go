package builtins

import "github.com/jaylen/karsa/internal/pathguard"

func expandPath(path string, workingDir string) string {
	return pathguard.ExpandPath(path, workingDir)
}
