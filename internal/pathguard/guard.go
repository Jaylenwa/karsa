package pathguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jaylen/karsa/internal/types"
)

// ErrPathOutOfBounds indicates the path is outside workspace directories.
var ErrPathOutOfBounds = errors.New("path is outside workspace directories")

// ErrNullByte indicates the path contains a null byte.
var ErrNullByte = errors.New("path contains null byte")

type PathAccess struct {
	Scope      types.PermissionScope
	WorkingDir string
}

type ScopeAccessKind string

const (
	ScopeAccessOutside   ScopeAccessKind = "outside"
	ScopeAccessWorkspace ScopeAccessKind = "workspace"
	ScopeAccessScratch   ScopeAccessKind = "scratch"
	ScopeAccessAssets    ScopeAccessKind = "assets"
	ScopeAccessReadOnly  ScopeAccessKind = "read_only"
)

type ScopeAccessResult struct {
	Kind ScopeAccessKind
	Root string
	Path string
}

// ValidateWritePath checks whether a write operation targeting the given path
// is allowed under the PathAccess constraints.
//
// Security checks performed:
//  1. Null byte injection — reject paths containing \x00
//  2. Path expansion — resolve ~ and relative paths
//  3. Symlink resolution — resolve symlinks to their real targets
//  4. Case normalization on macOS — normalize for case-insensitive comparison
//  5. Boundary check — verify the resolved path is under a workspace dir
func ValidateWritePath(path string, access *PathAccess) error {
	result, err := ResolveScopeAccess(path, access)
	if err != nil {
		return err
	}
	switch result.Kind {
	case ScopeAccessWorkspace, ScopeAccessScratch:
		return nil
	default:
		return fmt.Errorf("path is outside writable permission scope: resolved=%q scope=%+v", result.Path, access.Scope)
	}
}

func ValidateReadPath(path string, access *PathAccess) error {
	result, err := ResolveScopeAccess(path, access)
	if err != nil {
		return err
	}
	if result.Kind == ScopeAccessOutside {
		return fmt.Errorf("path is outside readable permission scope: resolved=%q scope=%+v", result.Path, access.Scope)
	}
	return nil
}

func ResolveScopeAccess(path string, access *PathAccess) (ScopeAccessResult, error) {
	if access == nil {
		return ScopeAccessResult{Kind: ScopeAccessOutside}, ErrPathOutOfBounds
	}
	resolved, err := ResolvePathForComparison(path, access.WorkingDir)
	if err != nil {
		return ScopeAccessResult{Kind: ScopeAccessOutside}, err
	}
	for _, root := range access.Scope.WorkspaceRoots {
		if rootContainsPath(root.Path, resolved) {
			return ScopeAccessResult{Kind: ScopeAccessWorkspace, Root: root.Path, Path: resolved}, nil
		}
	}
	for _, root := range access.Scope.ScratchRoots {
		if rootContainsPath(root.Path, resolved) {
			return ScopeAccessResult{Kind: ScopeAccessScratch, Root: root.Path, Path: resolved}, nil
		}
	}
	for _, root := range access.Scope.AssetRoots {
		if rootContainsPath(root.Path, resolved) {
			return ScopeAccessResult{Kind: ScopeAccessAssets, Root: root.Path, Path: resolved}, nil
		}
	}
	for _, root := range access.Scope.ExplicitReadRoots {
		if rootContainsPath(root.Path, resolved) {
			return ScopeAccessResult{Kind: ScopeAccessReadOnly, Root: root.Path, Path: resolved}, nil
		}
	}
	return ScopeAccessResult{Kind: ScopeAccessOutside, Path: resolved}, nil
}

func IsPathInReadableScope(path string, access *PathAccess) bool {
	return ValidateReadPath(path, access) == nil
}

func IsPathInWritableScope(path string, access *PathAccess) bool {
	return ValidateWritePath(path, access) == nil
}

func ResolvePathForComparison(path string, workingDir string) (string, error) {
	if strings.Contains(path, "\x00") {
		return "", ErrNullByte
	}
	resolved := ExpandPath(path, workingDir)
	if resolved == "" {
		return "", ErrPathOutOfBounds
	}
	symlinkResolved, err := resolveSymlinks(resolved)
	if err != nil {
		resolved = resolveExistingParent(resolved)
	} else {
		resolved = symlinkResolved
	}
	return resolved, nil
}

func rootContainsPath(rootPath string, resolvedPath string) bool {
	if rootPath == "" || resolvedPath == "" {
		return false
	}
	rootResolved, err := ResolvePathForComparison(rootPath, "")
	if err != nil {
		rootResolved = ExpandPath(rootPath, "")
	}
	rootNormalized := normalizeForComparison(rootResolved)
	pathNormalized := normalizeForComparison(resolvedPath)
	return pathNormalized == rootNormalized || strings.HasPrefix(pathNormalized, rootNormalized+string(filepath.Separator))
}

// ExpandPath expands ~ to home directory and resolves relative paths.
// This is the centralized version of the expandPath logic previously
// duplicated in file_read.go, file_write.go, etc.
func ExpandPath(path string, workingDir string) string {
	// Resolve "." to workingDir if provided
	if path == "." {
		if workingDir != "" {
			return workingDir
		}
		if cwd, err := os.Getwd(); err == nil {
			return cwd
		}
		return "."
	}

	// Expand ~ to home directory
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			return filepath.Join(home, path[2:])
		}
	}

	// Resolve relative paths against workingDir
	if !filepath.IsAbs(path) && workingDir != "" {
		return filepath.Join(workingDir, path)
	}

	return filepath.Clean(path)
}

// resolveExistingParent walks up the directory tree until it finds an existing
// parent, resolves its symlinks, then reconstructs the full path.
// This handles the case where a write target's parent directories don't exist yet.
func resolveExistingParent(path string) string {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	parts := []string{base}

	for {
		resolved, err := resolveSymlinks(dir)
		if err == nil {
			return filepath.Join(append([]string{resolved}, parts...)...)
		}
		parts = append([]string{filepath.Base(dir)}, parts...)
		parent := filepath.Dir(dir)
		if parent == dir {
			// Reached root without finding an existing directory
			return path
		}
		dir = parent
	}
}

// resolveSymlinks resolves all symlinks in a path using filepath.EvalSymlinks.
// On macOS, it also handles /private/var ↔ /var and /private/tmp ↔ /tmp
// normalization.
func resolveSymlinks(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}

	// macOS: /var and /tmp are symlinks to /private/var and /private/tmp.
	// Normalize both directions so comparisons work correctly.
	if runtime.GOOS == "darwin" {
		resolved = normalizeDarwinPrivatePaths(resolved)
	}

	return resolved, nil
}

// normalizeDarwinPrivatePaths handles macOS /private ↔ / normalization.
// On macOS, /var → /private/var and /tmp → /private/tmp, but users
// may reference either form. We normalize to the /private form for
// consistent comparison.
func normalizeDarwinPrivatePaths(path string) string {
	if strings.HasPrefix(path, "/var/") {
		return "/private" + path
	}
	if strings.HasPrefix(path, "/tmp/") {
		return "/private" + path
	}
	if path == "/var" {
		return "/private/var"
	}
	if path == "/tmp" {
		return "/private/tmp"
	}
	return path
}

// normalizeForComparison normalizes a path for comparison purposes.
// On macOS (case-insensitive filesystem), it lowercases the path.
// On other platforms, it returns the path unchanged.
func normalizeForComparison(path string) string {
	// Clean the path first
	path = filepath.Clean(path)

	if runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

func DefaultScratchRoots(sessionScratchRoot string) []types.PermissionScopeRoot {
	roots := make([]types.PermissionScopeRoot, 0, 6)
	add := func(path string, source types.PermissionRuleSource) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if !containsScopePath(roots, path) {
			roots = append(roots, types.PermissionScopeRoot{Path: path, Kind: types.PermissionScopeScratch, Source: source})
		}
	}
	add(sessionScratchRoot, types.RuleSourceSession)
	add(os.TempDir(), types.RuleSourcePolicySettings)
	for _, path := range platformScratchRoots() {
		add(path, types.RuleSourcePolicySettings)
	}
	return roots
}

func platformScratchRoots() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"}
	case "windows":
		return []string{os.Getenv("TEMP"), os.Getenv("TMP"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Temp")}
	default:
		roots := []string{"/tmp", "/var/tmp"}
		if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
			roots = append(roots, runtimeDir)
		}
		return roots
	}
}

func containsScopePath(roots []types.PermissionScopeRoot, path string) bool {
	resolved, err := ResolvePathForComparison(path, "")
	if err != nil {
		resolved = ExpandPath(path, "")
	}
	normalized := normalizeForComparison(resolved)
	for _, root := range roots {
		rootResolved, err := ResolvePathForComparison(root.Path, "")
		if err != nil {
			rootResolved = ExpandPath(root.Path, "")
		}
		if normalizeForComparison(rootResolved) == normalized {
			return true
		}
	}
	return false
}
