package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	latestReleaseURL = "https://api.github.com/repos/Jaylenwa/karsa/releases/latest"
	releasesPageURL  = "https://github.com/Jaylenwa/karsa/releases"
	repositoryURL    = "https://github.com/Jaylenwa/karsa"
)

var updateHTTPClient = &http.Client{Timeout: 8 * time.Second}

// UpdateInfo is returned to the frontend after checking GitHub Releases.
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	Available      bool   `json:"available"`
	ReleaseName    string `json:"releaseName"`
	ReleaseNotes   string `json:"releaseNotes"`
	ReleaseURL     string `json:"releaseUrl"`
	PublishedAt    string `json:"publishedAt"`
}

// OpenRepositoryPage opens Karsa's official open-source repository.
func (a *App) OpenRepositoryPage() {
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, repositoryURL)
	}
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
}

// CheckForUpdates checks the latest stable, published GitHub release.
func (a *App) CheckForUpdates() (UpdateInfo, error) {
	current := normalizeVersion(a.version)
	if current == "" {
		current = "0.0.0"
	}

	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Karsa/"+current)

	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("check for updates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("check for updates: GitHub returned %s", resp.Status)
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return UpdateInfo{}, fmt.Errorf("check for updates: decode response: %w", err)
	}
	latest := normalizeVersion(release.TagName)
	if latest == "" {
		return UpdateInfo{}, fmt.Errorf("check for updates: invalid release tag %q", release.TagName)
	}

	return UpdateInfo{
		CurrentVersion: current,
		LatestVersion:  latest,
		Available:      compareVersions(latest, current) > 0,
		ReleaseName:    strings.TrimSpace(release.Name),
		ReleaseNotes:   strings.TrimSpace(release.Body),
		ReleaseURL:     release.HTMLURL,
		PublishedAt:    release.PublishedAt,
	}, nil
}

// OpenUpdatePage opens only a trusted Karsa GitHub Release URL.
func (a *App) OpenUpdatePage(rawURL string) {
	target := releasesPageURL
	if parsed, err := url.Parse(rawURL); err == nil &&
		parsed.Scheme == "https" &&
		strings.EqualFold(parsed.Hostname(), "github.com") &&
		strings.HasPrefix(strings.ToLower(parsed.EscapedPath()), "/jaylenwa/karsa/releases") {
		target = parsed.String()
	}
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, target)
	}
}

func normalizeVersion(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "v"))
	if i := strings.IndexAny(value, "+-"); i >= 0 {
		value = value[:i]
	}
	parts := strings.Split(value, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return ""
	}
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	for _, part := range parts {
		if part == "" {
			return ""
		}
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return ""
		}
	}
	return strings.Join(parts, ".")
}

func compareVersions(left, right string) int {
	l := strings.Split(normalizeVersion(left), ".")
	r := strings.Split(normalizeVersion(right), ".")
	if len(l) != 3 || len(r) != 3 {
		return 0
	}
	for i := 0; i < 3; i++ {
		lv, _ := strconv.ParseUint(l[i], 10, 64)
		rv, _ := strconv.ParseUint(r[i], 10, 64)
		if lv < rv {
			return -1
		}
		if lv > rv {
			return 1
		}
	}
	return 0
}
