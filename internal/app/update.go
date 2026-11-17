package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// githubRepo is the owner/name of the upstream repository whose releases back
// the "检查更新" (check for updates) feature.
const githubRepo = "zhouchentao666/Fluent-Install"

// UpdateCheckResult is returned to the frontend after checking for updates.
type UpdateCheckResult struct {
	HasUpdate      bool   `json:"has_update"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	ReleaseName    string `json:"release_name"`
	ReleaseBody    string `json:"release_body"`
	ReleaseURL     string `json:"release_url"`
	Error          string `json:"error"`
}

// githubRelease is the subset of the GitHub releases API we care about.
type githubRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
}

// CheckForUpdate queries the upstream GitHub releases (with Chinese mirror
// fallbacks) and reports whether a newer version than the running one exists.
func (a *App) CheckForUpdate() UpdateCheckResult {
	result := UpdateCheckResult{CurrentVersion: AppVersion}

	apiURLs := []string{
		"https://api.github.com/repos/" + githubRepo + "/releases/latest",
		"https://gh-proxy.org/https://api.github.com/repos/" + githubRepo + "/releases/latest",
		"https://cdn.gh-proxy.org/https://api.github.com/repos/" + githubRepo + "/releases/latest",
		"https://ghp.ci/https://api.github.com/repos/" + githubRepo + "/releases/latest",
	}

	client := a.games.newHTTPClient()
	client.Timeout = 8 * time.Second

	var release *githubRelease
	var lastErr string
	for _, apiURL := range apiURLs {
		req, err := http.NewRequest(http.MethodGet, apiURL, nil)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "FluentInstall-Updater")
		req.Header.Set("Accept", "application/vnd.github+json")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = "HTTP " + strconv.Itoa(resp.StatusCode)
			resp.Body.Close()
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err.Error()
			continue
		}
		var r githubRelease
		if err := json.Unmarshal(body, &r); err != nil {
			lastErr = err.Error()
			continue
		}
		release = &r
		break
	}

	if release == nil {
		result.Error = lastErr
		if result.Error == "" {
			result.Error = "检查更新失败"
		}
		a.games.logf("检查更新失败: %s", result.Error)
		return result
	}

	latest := strings.TrimSpace(release.TagName)
	latest = strings.TrimPrefix(latest, "v")
	latest = strings.TrimPrefix(latest, "V")
	result.LatestVersion = latest
	result.ReleaseName = release.Name
	result.ReleaseBody = release.Body
	result.ReleaseURL = release.HTMLURL
	if result.ReleaseURL == "" {
		result.ReleaseURL = "https://github.com/" + githubRepo + "/releases"
	}

	if latest != "" && compareVersions(AppVersion, latest) < 0 {
		result.HasUpdate = true
		a.games.logf("发现新版本: %s (当前: %s)", latest, AppVersion)
	} else {
		a.games.logf("当前已是最新版本 (%s)", AppVersion)
	}
	return result
}

// compareVersions compares two dotted version strings numerically.
// Returns -1 if v1 < v2, 1 if v1 > v2, 0 if equal.
func compareVersions(v1, v2 string) int {
	p1 := strings.Split(splitVersionCore(v1), ".")
	p2 := strings.Split(splitVersionCore(v2), ".")
	n := len(p1)
	if len(p2) > n {
		n = len(p2)
	}
	for i := 0; i < n; i++ {
		var a, b int
		if i < len(p1) {
			a, _ = strconv.Atoi(strings.TrimSpace(p1[i]))
		}
		if i < len(p2) {
			b, _ = strconv.Atoi(strings.TrimSpace(p2[i]))
		}
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
	}
	return 0
}

// splitVersionCore strips any pre-release suffix (e.g. "1.2.3-beta" -> "1.2.3").
func splitVersionCore(v string) string {
	v = strings.TrimSpace(v)
	if idx := strings.IndexAny(v, "-+ "); idx >= 0 {
		v = v[:idx]
	}
	return v
}
