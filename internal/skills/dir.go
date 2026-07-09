package skills

import (
	"os"
	"path/filepath"

	"github.com/jaylen/karsa/internal/config"
)

// GetUserSkillsDir returns ~/.karsa/skills
func GetUserSkillsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".karsa/skills"
	}
	return filepath.Join(home, ".karsa", "skills")
}

// GetAgentsSkillsDir returns ~/.agents/skills for compatibility with shared agent skills.
func GetAgentsSkillsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".agents/skills"
	}
	return filepath.Join(home, ".agents", "skills")
}

// GetManagedSkillsDir returns <KARSA_CONFIG_DIR>/skills
func GetManagedSkillsDir() string {
	return filepath.Join(config.GetConfigDir(), "skills")
}

// GetProjectSkillsDirs returns all .karsa/skills directories from cwd up to git root or home
// Stops at git root to prevent parent repo skills from leaking into sub-projects
func GetProjectSkillsDirs(cwd string) ([]string, error) {
	return discoverSkillsDirsUpToRoot(cwd, ".karsa", "skills")
}

// findGitRoot walks up from dir looking for .git
func findGitRoot(dir string) string {
	for {
		gitDir := filepath.Join(dir, ".git")
		if info, err := os.Stat(gitDir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// discoverSkillsDirsUpToRoot walks up from startDir looking for baseDir/subDir
func discoverSkillsDirsUpToRoot(startDir, baseDir, subDir string) ([]string, error) {
	gitRoot := findGitRoot(startDir)
	if gitRoot == "" {
		// No git root found, walk up to home
		home, err := os.UserHomeDir()
		if err != nil {
			home = ""
		}
		gitRoot = home
	}

	var dirs []string
	dir := startDir

	for {
		skillsDir := filepath.Join(dir, baseDir, subDir)
		if info, err := os.Stat(skillsDir); err == nil && info.IsDir() {
			dirs = append(dirs, skillsDir)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		// Stop at git root boundary
		if filepath.Clean(parent) == filepath.Clean(gitRoot) {
			break
		}
		dir = parent
	}

	return dirs, nil
}

// getFileIdentity resolves symlinks to get a canonical file path
func getFileIdentity(filePath string) (string, error) {
	return filepath.EvalSymlinks(filePath)
}
