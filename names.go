package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// getGameName returns the cached name for an AppID using the app's configured language.
func (gb *gameBackend) getGameName(appid string) string {
	// Get app language
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	cacheKey := fmt.Sprintf("%s_%s", appid, steamLang)
	if name, ok := gb.nameCache[cacheKey]; ok {
		return name
	}

	// Fallback to schinese cache for backward compatibility
	if name, ok := gb.nameCache[fmt.Sprintf("%s_schinese", appid)]; ok {
		return name
	}

	return fmt.Sprintf("AppID %s", appid)
}

// fetchGameName fetches the game name from the Steam Store API and caches it locally.
func (gb *gameBackend) fetchGameName(appid string, lang string) string {
	if name, ok := gb.nameCache[cacheKey(appid, lang)]; ok {
		return name
	}

	name := gb.fetchGameNameFromAPI(appid, lang)
	if name != "" {
		gb.nameCache[cacheKey(appid, lang)] = name
		gb.saveNameCache()
	}
	return name
}

// fetchGameNameFromAPI queries multiple sources and returns the game name.
// Priority: xiaoheihe (Chinese) > steamCMD API > Steam official API.
func (gb *gameBackend) fetchGameNameFromAPI(appid string, lang string) string {
	gb.logf("Fetch game name for appid=%s lang=%s", appid, lang)

	client := gb.newHTTPClient()

	// 1. 小黑盒API，优先获取中文名（仅当语言为中文时）
	if lang == "schinese" || lang == "tchinese" {
		if name := gb.fetchNameFromXiaoheihe(client, appid); name != "" {
			gb.logf("Got name from xiaoheihe: %s", name)
			return name
		}
	}

	// 2. steamCMD API
	if name := gb.fetchNameFromSteamCMD(client, appid); name != "" {
		gb.logf("Got name from steamCMD: %s", name)
		return name
	}

	// 3. Steam官方API保底
	urls := []string{
		fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s&l=%s", appid, lang),
		fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s&l=english", appid),
		fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s", appid),
	}
	for _, url := range urls {
		if name := gb.fetchNameFromSteamStore(client, url, appid); name != "" {
			gb.logf("Got name from steam store: %s", name)
			return name
		}
	}
	gb.logf("All name sources failed for appid=%s", appid)
	return ""
}

// fetchNameFromXiaoheihe returns the Chinese game name from the Xiaoheihe API.
func (gb *gameBackend) fetchNameFromXiaoheihe(client *http.Client, appid string) string {
	req, err := http.NewRequest("GET", fmt.Sprintf("https://api.xiaoheihe.cn/game/web/get_game_detail/?appid=%s", appid), nil)
	if err != nil {
		gb.logf("xiaoheihe request error appid=%s: %v", appid, err)
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		gb.logf("xiaoheihe network error appid=%s: %v", appid, err)
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		gb.logf("xiaoheihe status error appid=%s: %d", appid, resp.StatusCode)
		return ""
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		gb.logf("xiaoheihe read error appid=%s: %v", appid, err)
		return ""
	}

	var result struct {
		Status string `json:"status"`
		Result struct {
			Name    string `json:"name"`
			NameEng string `json:"name_en"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		gb.logf("xiaoheihe json error appid=%s: %v", appid, err)
		return ""
	}
	if result.Status != "ok" {
		gb.logf("xiaoheihe status not ok appid=%s", appid)
		return ""
	}
	name := strings.TrimSpace(result.Result.Name)
	if name == "" {
		name = strings.TrimSpace(result.Result.NameEng)
	}
	return name
}

// fetchNameFromSteamCMD returns the game name from the steamCMD proxy API.
func (gb *gameBackend) fetchNameFromSteamCMD(client *http.Client, appid string) string {
	req, err := http.NewRequest("GET", fmt.Sprintf("https://api.9178666.xyz/cmd/%s", appid), nil)
	if err != nil {
		gb.logf("steamcmd request error appid=%s: %v", appid, err)
		return ""
	}
	req.Header.Set("X-Client-Auth", "CaiGames")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		gb.logf("steamcmd network error appid=%s: %v", appid, err)
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		gb.logf("steamcmd status error appid=%s: %d", appid, resp.StatusCode)
		return ""
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		gb.logf("steamcmd read error appid=%s: %v", appid, err)
		return ""
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		gb.logf("steamcmd json error appid=%s: %v", appid, err)
		return ""
	}
	if !result.Success {
		gb.logf("steamcmd success=false appid=%s", appid)
		return ""
	}
	return strings.TrimSpace(result.Data.Name)
}

// fetchNameFromSteamStore returns the game name from the Steam Store API.
func (gb *gameBackend) fetchNameFromSteamStore(client *http.Client, url string, appid string) string {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		gb.logf("steamstore request error appid=%s: %v", appid, err)
		return ""
	}
	req.Header.Set("User-Agent", "Cai-Install-Manager/1.0")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		gb.logf("steamstore network error appid=%s url=%s: %v", appid, url, err)
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		gb.logf("steamstore status error appid=%s url=%s: %d", appid, url, resp.StatusCode)
		return ""
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		gb.logf("steamstore read error appid=%s: %v", appid, err)
		return ""
	}

	var result map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		gb.logf("steamstore json error appid=%s: %v", appid, err)
		return ""
	}

	entry, ok := result[appid]
	if !ok || !entry.Success {
		gb.logf("steamstore no data appid=%s", appid)
		return ""
	}
	return strings.TrimSpace(entry.Data.Name)
}

// cacheKey returns the cache key used in name_cache.json.
func cacheKey(appid string, lang string) string {
	return fmt.Sprintf("%s_%s", appid, lang)
}

// saveNameCache persists the current name cache to disk.
func (gb *gameBackend) saveNameCache() {
	path := gb.nameCachePath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	data, err := json.Marshal(gb.nameCache)
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0644)
}

// nameCachePath returns the path to the local name cache file.
func (gb *gameBackend) nameCachePath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "name_cache.json")
}

// loadNameCache loads the name cache from known locations.
func loadNameCache() map[string]string {
	candidates := []string{}

	gb := &gameBackend{}
	if localPath := gb.nameCachePath(); localPath != "" {
		candidates = append(candidates, localPath)
	}

	if cwd, err := os.Getwd(); err == nil {
		// Also check the original FluentInstall project config
		candidates = append(candidates,
			filepath.Join(cwd, "..", "Fluent-Install-Not-open-source-main", "config", "name_cache.json"),
		)
	}

	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cache map[string]string
		if err := json.Unmarshal(data, &cache); err == nil {
			return cache
		}
	}
	return make(map[string]string)
}
