package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// coverDirPath returns the directory used to store cached cover images.
func (gb *gameBackend) coverDirPath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "covers")
}

// getGameCoverPath returns the local cached cover path for an AppID, or empty if not cached.
func (gb *gameBackend) getGameCoverPath(appid string) string {
	coverDir := gb.coverDirPath()
	if coverDir == "" {
		return ""
	}
	localPath := filepath.Join(coverDir, fmt.Sprintf("%s.jpg", appid))
	if fileExists(localPath) {
		return localPath
	}
	return ""
}

// ensureCover downloads the Steam header image for the given AppID if not already cached.
// It returns the local absolute path to the cached image.
func (gb *gameBackend) ensureCover(client *http.Client, appid string) string {
	coverDir := gb.coverDirPath()
	if coverDir == "" {
		return ""
	}
	localPath := filepath.Join(coverDir, fmt.Sprintf("%s.jpg", appid))
	if fileExists(localPath) {
		return localPath
	}

	// 1. Direct header URLs.
	urls := []string{
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.cloudflare.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://steamcdn-a.akamaihd.net/steam/apps/%s/header.jpg", appid),
	}

	for _, url := range urls {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	// 2. Try the Steam appdetails API for the real header_image file name.
	for _, url := range gb.fetchAppDetailsCover(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	// 3. Try the Steam store page OpenGraph image.
	for _, url := range gb.fetchStorePageCover(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	// 4. Try scraping the Steam search result page for a capsule image.
	for _, url := range gb.fetchSearchPageCovers(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	return ""
}

// tryCacheCover downloads a single cover URL and caches it on success.
func (gb *gameBackend) tryCacheCover(client *http.Client, appid, url, localPath string) string {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return ""
	}
	if resp.StatusCode != http.StatusOK || len(body) < 1024 {
		return ""
	}

	coverDir := gb.coverDirPath()
	if err := os.MkdirAll(coverDir, 0755); err != nil {
		return ""
	}
	if err := os.WriteFile(localPath, body, 0644); err != nil {
		return ""
	}
	gb.logf("cover cached appid=%s path=%s", appid, localPath)
	return localPath
}

// fetchAppDetailsCover queries the unofficial Steam appdetails endpoint and
// returns a CDN URL built from the real header_image file name.
func (gb *gameBackend) fetchAppDetailsCover(client *http.Client, appid string) []string {
	url := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s", appid)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Common struct {
				HeaderImage interface{} `json:"header_image"`
			} `json:"common"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil
	}

	item, ok := data[appid]
	if !ok || !item.Success {
		return nil
	}

	header := item.Data.Common.HeaderImage
	var imgPath string

	// Get app language for header image selection
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	switch v := header.(type) {
	case map[string]interface{}:
		// Try user's language first
		if val, ok := v[steamLang].(string); ok && val != "" {
			imgPath = val
		} else if val, ok := v["schinese"].(string); ok && val != "" {
			imgPath = val
		} else if val, ok := v["english"].(string); ok && val != "" {
			imgPath = val
		} else {
			for _, val := range v {
				if s, ok := val.(string); ok && s != "" {
					imgPath = s
					break
				}
			}
		}
	case string:
		imgPath = v
	}
	if imgPath == "" {
		return nil
	}

	// appdetails may return either a full URL or a relative path.
	if strings.HasPrefix(imgPath, "http") {
		return []string{strings.Split(imgPath, "?")[0]}
	}
	return []string{
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, imgPath),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, imgPath),
	}
}

// fetchSearchPageCovers scrapes the Steam search result page for the given
// AppID and returns a list of candidate cover URLs extracted from the capsule
// image, mirroring the logic in 1.txt.
func (gb *gameBackend) fetchSearchPageCovers(client *http.Client, appid string) []string {
	// Get app language for search
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	url := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&supportedlang=%s&ndl=1", appid, steamLang)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cookie", "birthtime=0; lastagecheckage=1-January-1990")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	// Locate the search result row for this AppID and extract the first image src
	// inside its .search_capsule container.
	rowRe := regexp.MustCompile(`(?s)<a[^>]*data-ds-appid="` + regexp.QuoteMeta(appid) + `"[^>]*>(.*?)</a>`)
	rowMatch := rowRe.FindSubmatch(body)
	if len(rowMatch) < 2 {
		return nil
	}
	row := rowMatch[1]

	capsuleRe := regexp.MustCompile(`(?s)<div[^>]*class="[^"]*search_capsule[^"]*"[^>]*>(.*?)</div>`)
	capsuleMatch := capsuleRe.FindSubmatch(row)
	if len(capsuleMatch) >= 2 {
		row = capsuleMatch[1]
	}

	imgRe := regexp.MustCompile(`<img[^>]*src="([^"]+)"`)
	imgMatch := imgRe.FindSubmatch(row)
	if len(imgMatch) < 2 {
		// Try lazy-loaded images.
		imgRe = regexp.MustCompile(`<img[^>]*data-src="([^"]+)"`)
		imgMatch = imgRe.FindSubmatch(row)
		if len(imgMatch) < 2 {
			return nil
		}
	}

	rawSrc := strings.Split(string(imgMatch[1]), "?")[0]
	pathMatch := regexp.MustCompile(`/apps/\d+/(.*)`).FindStringSubmatch(rawSrc)
	if len(pathMatch) < 2 {
		return []string{rawSrc}
	}

	relativePath := pathMatch[1]
	return []string{
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, relativePath),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, relativePath),
	}
}

// fetchStorePageCover scrapes the Steam store page for an AppID and returns
// the OpenGraph image URL as a last-resort cover source.
func (gb *gameBackend) fetchStorePageCover(client *http.Client, appid string) []string {
	url := fmt.Sprintf("https://store.steampowered.com/app/%s", appid)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cookie", "birthtime=0; lastagecheckage=1-January-1990")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ogRe := regexp.MustCompile(`<meta[^>]*property="og:image"[^>]*content="([^"]+)"`)
	m := ogRe.FindSubmatch(body)
	if len(m) < 2 {
		return nil
	}
	return []string{strings.Split(string(m[1]), "?")[0]}
}
