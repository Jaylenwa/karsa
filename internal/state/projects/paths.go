package projects

import (
	"path/filepath"
)

func resolveProjectsDir(dataDir string) string {
	return filepath.Join(dataDir, "projects")
}

func resolveProjectsIndexPath(dataDir string) string {
	return filepath.Join(resolveProjectsDir(dataDir), "projects.json")
}
