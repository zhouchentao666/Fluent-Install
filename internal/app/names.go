package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// getGameName returns the cached name for an AppID using the app's configured
// language. It is fully offline: after the memory cache it falls back to the
// local appcache/appinfo.vdf name table, so listing hundreds of installed games
// no longer depends on online API round-trips.
func (gb *gameBackend) getGameName(appid string) string {
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)
	key := cacheKey(appid, steamLang)

	// Official local Chinese name wins for Chinese UIs over a stale English
	// cache entry left by an older online lookup.
	if strings.HasPrefix(appLang, "zh") {
		if name := gb.localAppNameForUI(appid); name != "" {
			gb.setCachedName(key, name)
			return name
		}
	}
	if name, ok := gb.cachedName(key); ok {
		return name
	}
	// Fallback to schinese cache for backward compatibility.
	if strings.HasPrefix(appLang, "zh") {
		if name, ok := gb.cachedName(fmt.Sprintf("%s_schinese", appid)); ok {
			return name
		}
	}
	if name := gb.localAppNameForUI(appid); name != "" {
		gb.setCachedName(key, name)
		return name
	}
	return fmt.Sprintf("AppID %s", appid)
}

// fetchGameName fetches the game name from local Steam metadata first, then
// from the online sources, and caches the result locally.
func (gb *gameBackend) fetchGameName(appid string, lang string) string {
	return gb.fetchGameNameInternal(appid, lang, true)
}

// fetchGameNameInternal is fetchGameName with optional cache persistence, so a
// batch can save the name cache only once after resolving many AppIDs.
func (gb *gameBackend) fetchGameNameInternal(appid string, lang string, persist bool) string {
	key := cacheKey(appid, lang)
	// appinfo.vdf is local and authoritative; prefer it over a possibly stale
	// online cache entry (e.g. an old English name for a Chinese UI), so local
	// lookups are instant and consistent with getGameName.
	if name := gb.localAppNameForLang(appid, lang); name != "" {
		if cached, ok := gb.cachedName(key); !ok || cached != name {
			gb.setCachedName(key, name)
			if persist {
				gb.saveNameCache()
			}
		}
		return name
	}
	if name, ok := gb.cachedName(key); ok {
		return name
	}

	name := gb.fetchGameNameFromAPI(appid, lang)
	if name != "" {
		gb.setCachedName(key, name)
		if persist {
			gb.saveNameCache()
		}
	}
	return name
}

func (gb *gameBackend) cachedName(key string) (string, bool) {
	gb.nameMu.RLock()
	defer gb.nameMu.RUnlock()
	name, ok := gb.nameCache[key]
	return name, ok && strings.TrimSpace(name) != ""
}

func (gb *gameBackend) setCachedName(key, name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	gb.nameMu.Lock()
	if gb.nameCache == nil {
		gb.nameCache = make(map[string]string)
	}
	gb.nameCache[key] = name
	gb.nameMu.Unlock()
	gb.nameDirty.Store(true)
}

// fetchGameNameFromAPI races all enabled name sources instead of walking them
// serially. Each source has a short timeout, so one blocked endpoint can no
// longer stretch a single lookup to tens of seconds.
func (gb *gameBackend) fetchGameNameFromAPI(appid string, lang string) string {
	gb.logf("Fetch game name for appid=%s lang=%s", appid, lang)

	useChinese := lang == "schinese" || lang == "tchinese"
	const sourceTimeout = 4 * time.Second

	type nameResult struct {
		name     string
		priority int
	}
	results := make(chan nameResult, 4)
	ctx, cancel := context.WithTimeout(context.Background(), sourceTimeout+500*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	start := func(priority int, fetch func(client *http.Client) string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			client := gb.newHTTPClientWithTimeout(sourceTimeout)
			if name := strings.TrimSpace(fetch(client)); name != "" {
				select {
				case results <- nameResult{name: name, priority: priority}:
				case <-ctx.Done():
				}
			}
		}()
	}

	// 中文优先小黑盒，其次带语言的商店 API，最后 steamCMD；非中文商店优先。
	storeURL := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s&l=%s", appid, lang)
	if useChinese {
		start(0, func(client *http.Client) string { return gb.fetchNameFromXiaoheihe(client, appid) })
		start(1, func(client *http.Client) string { return gb.fetchNameFromSteamStore(client, storeURL, appid) })
		start(2, func(client *http.Client) string { return gb.fetchNameFromSteamCMD(client, appid) })
	} else {
		start(0, func(client *http.Client) string { return gb.fetchNameFromSteamStore(client, storeURL, appid) })
		start(1, func(client *http.Client) string { return gb.fetchNameFromSteamCMD(client, appid) })
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	best := 99
	bestName := ""
	for {
		select {
		case result := <-results:
			if result.priority < best {
				best = result.priority
				bestName = result.name
			}
			// 最高优先级已返回，无需继续等待较慢的源。
			if best == 0 {
				gb.logf("Got name from fastest source: %s", bestName)
				return bestName
			}
		case <-done:
			if bestName != "" {
				gb.logf("Got name from name source: %s", bestName)
			} else {
				gb.logf("All name sources failed or timed out for appid=%s", appid)
			}
			return bestName
		case <-ctx.Done():
			if bestName != "" {
				gb.logf("Got name from name source (timeout): %s", bestName)
			} else {
				gb.logf("All name sources timed out for appid=%s", appid)
			}
			return bestName
		}
	}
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

// saveNameCache persists the current name cache to disk. It is called after
// every batch/chunk, so it only rewrites the file when new names were added
// since the previous save.
func (gb *gameBackend) saveNameCache() {
	path := gb.nameCachePath()
	if path == "" {
		return
	}
	if !gb.nameDirty.CompareAndSwap(true, false) {
		return
	}

	// Snapshot under the read lock, serialise writes so concurrent batches can
	// never interleave a partially written JSON file.
	gb.nameMu.RLock()
	snapshot := make(map[string]string, len(gb.nameCache))
	for k, v := range gb.nameCache {
		snapshot[k] = v
	}
	gb.nameMu.RUnlock()

	data, err := json.Marshal(snapshot)
	if err != nil {
		gb.nameDirty.Store(true)
		return
	}

	gb.nameSaveMu.Lock()
	defer gb.nameSaveMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		gb.nameDirty.Store(true)
		return
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		gb.nameDirty.Store(true)
	}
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
