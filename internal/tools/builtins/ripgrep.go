package builtins

import (
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var errRipgrepUnavailable = errors.New("ripgrep unavailable")

const (
	// ripgrepTimeout is the default timeout for ripgrep searches.
	ripgrepTimeout = 20 * time.Second
	// ripgrepWSLTimeout is the timeout on WSL where file I/O is 3-5x slower.
	ripgrepWSLTimeout = 60 * time.Second
)

var (
	cachedRgPath string
	cachedRgOnce sync.Once
	rgTested     bool
	rgTestOnce   sync.Once
)

// resolveRipgrep returns the path to the ripgrep binary. It first probes the
// bundled copy shipped inside the application package (alongside node/sidecar),
// then falls back to the system PATH via exec.LookPath.
func resolveRipgrep() (string, error) {
	cachedRgOnce.Do(func() {
		cachedRgPath, _ = resolveRipgrepImpl()
		if cachedRgPath != "" {
			log.Printf("[karsa] using bundled ripgrep: %s", cachedRgPath)
			codesignRipgrep(cachedRgPath)
			// Verify the bundled rg works (fire-and-forget, doesn't block).
			// If it fails, rgTested will be false and we fall back to system PATH
			// on the next call.
			go func() {
				rgTestOnce.Do(func() {
					rgTested = testRipgrep(cachedRgPath)
					if !rgTested {
						log.Printf("[karsa] bundled ripgrep failed verification, falling back to system PATH on next call")
					}
				})
			}()
		}
	})
	if cachedRgPath != "" && rgTested {
		return cachedRgPath, nil
	}
	// Bundled rg not available or failed verification; use system PATH.
	return exec.LookPath(rgBinaryName())
}

// testRipgrep runs "rg --version" to verify the binary is functional.
// Returns true if rg responded correctly.
func testRipgrep(rgPath string) bool {
	out, err := exec.Command(rgPath, "--version").CombinedOutput()
	if err != nil {
		log.Printf("[karsa] ripgrep verification failed: %v", err)
		return false
	}
	if !strings.HasPrefix(string(out), "ripgrep ") {
		log.Printf("[karsa] ripgrep verification failed: unexpected output: %s", strings.TrimSpace(string(out)))
		return false
	}
	log.Printf("[karsa] ripgrep verified: %s", strings.TrimSpace(string(out)))
	return true
}

func resolveRipgrepImpl() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	exeDir := filepath.Dir(exe)

	candidates := bundledRgCandidates(exeDir)
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", errRipgrepUnavailable
}

func rgBinaryName() string {
	if runtime.GOOS == "windows" {
		return "rg.exe"
	}
	return "rg"
}

// bundledRgCandidates returns platform-specific candidate paths for the
// bundled ripgrep binary, derived from the directory containing the running
// executable.
func bundledRgCandidates(exeDir string) []string {
	switch runtime.GOOS {
	case "darwin":
		// macOS .app layout: Contents/MacOS/Karsa -> Contents/Resources/rg/bin/rg
		resources := filepath.Join(exeDir, "..", "Resources")
		return []string{
			filepath.Join(resources, "rg", "bin", "rg"),
		}
	case "linux":
		// AppImage layout: usr/bin/Karsa -> usr/bin/rg/rg
		// Also try flat layout next to the binary for dev builds.
		return []string{
			filepath.Join(exeDir, "rg", "rg"),
			filepath.Join(exeDir, "rg"),
		}
	case "windows":
		// Windows layout: Karsa.exe next to rg/rg.exe
		return []string{
			filepath.Join(exeDir, "rg", "rg.exe"),
			filepath.Join(exeDir, "rg.exe"),
		}
	default:
		return nil
	}
}

// ripgrepTimeoutDuration returns the appropriate timeout for the current platform.
func ripgrepTimeoutDuration() time.Duration {
	if isWSL() {
		return ripgrepWSLTimeout
	}
	return ripgrepTimeout
}

// isWSL detects whether the process is running under Windows Subsystem for Linux.
func isWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	data, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}

// isEAGAINError checks whether ripgrep failed due to resource exhaustion
// (EAGAIN / "Resource temporarily unavailable"), which can happen in
// resource-constrained environments like Docker or CI.
func isEAGAINError(stderr string) bool {
	return strings.Contains(stderr, "os error 11") ||
		strings.Contains(stderr, "Resource temporarily unavailable")
}

// codesignRipgrep performs an ad-hoc codesign and removes the quarantine
// attribute on the bundled ripgrep binary on macOS. Without this, macOS
// Gatekeeper may block execution of the downloaded binary.
func codesignRipgrep(rgPath string) {
	if runtime.GOOS != "darwin" {
		return
	}

	// Check if already properly signed (not just linker-signed).
	out, _ := exec.Command("codesign", "-vv", "-d", rgPath).CombinedOutput()
	if strings.Contains(string(out), "linker-signed") {
		exec.Command("codesign", "--sign", "-", "--force",
			"--preserve-metadata=entitlements,requirements,flags,runtime",
			rgPath).Run()
	}

	// Remove quarantine attribute.
	exec.Command("xattr", "-d", "com.apple.quarantine", rgPath).Run()
}
