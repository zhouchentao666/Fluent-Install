package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SearchResult represents a single game returned by the search API.
type SearchResult struct {
	AppID       string `json:"appid"`
	Name        string `json:"name"`
	HeaderImage string `json:"header_image"`
}

// UnlockerStatus reports the current unlocker / Steam environment.
type UnlockerStatus struct {
	SteamPath       string `json:"steam_path"`
	UnlockerType    string `json:"unlocker_type"`
	ForceUnlocker   string `json:"force_unlocker"`
}

// GetUnlockerStatus returns the detected Steam path and unlocker for diagnostics.
func (a *App) GetUnlockerStatus() UnlockerStatus {
	steamPath := a.games.getSteamPath()
	return UnlockerStatus{
		SteamPath:     steamPath,
		UnlockerType:  a.games.detectUnlockerType(steamPath),
		ForceUnlocker: a.games.getForceUnlockerType(),
	}
}

// UnlockRequest is passed from the frontend to add a game to the library.
type UnlockRequest struct {
	AppID           string `json:"appid"`
	Name            string `json:"name"`
	Source          string `json:"source"` // "sudama", "auto", "appid"
	UseAutoUpdate   bool   `json:"use_auto_update"`
	AddAllDLC       bool   `json:"add_all_dlc"`
	PatchDepotKey   bool   `json:"patch_depot_key"`
}

// UnlockResult reports whether the unlock operation succeeded.
type UnlockResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// SearchGames searches Steam Store and Xiaoheihe for games matching the query.
// If the query is numeric, it is treated as an AppID and a single result is returned.
func (a *App) SearchGames(query string) []SearchResult {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}

	if isDigits(query) {
		name := a.FetchGameName(query, "schinese")
		if name == "" || strings.HasPrefix(name, "AppID ") {
			name = a.FetchGameName(query, "english")
		}
		return []SearchResult{{
			AppID:       query,
			Name:        name,
			HeaderImage: headerImageURL(query),
		}}
	}

	client := a.games.newHTTPClient()
	seen := make(map[string]struct{})
	var results []SearchResult

	// 1. 小黑盒搜索（国内快，优先）
	if xhhResults := a.searchXiaoheihe(client, query); xhhResults != nil {
		for _, r := range xhhResults {
			if _, ok := seen[r.AppID]; !ok {
				seen[r.AppID] = struct{}{}
				results = append(results, r)
			}
		}
	}

	// 2. CaiGames 在线 API 保底
	if len(results) == 0 {
		if caiResults := a.searchCaiGames(client, query); caiResults != nil {
			for _, r := range caiResults {
				if _, ok := seen[r.AppID]; !ok {
					seen[r.AppID] = struct{}{}
					results = append(results, r)
				}
			}
		}
	}

	// 3. 最后保底：Steam 商店 HTML 搜索
	if len(results) == 0 {
		if steamResults := a.searchSteamStore(client, query); steamResults != nil {
			for _, r := range steamResults {
				if _, ok := seen[r.AppID]; !ok {
					seen[r.AppID] = struct{}{}
					results = append(results, r)
				}
			}
		}
	}

	return results
}

func headerImageURL(appid string) string {
	return fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid)
}

func (a *App) searchSteamStore(client *http.Client, gameName string) []SearchResult {
	encoded := url.QueryEscape(gameName)
	reqURL := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&supportedlang=schinese&ndl=1", encoded)
	req, err := http.NewRequest("GET", reqURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("Steam store search error: %v", err)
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

	pattern := regexp.MustCompile(`data-ds-appid="(\d+)"[^>]*>.*?<span class="title">(.*?)</span>`)
	var results []SearchResult
	seen := make(map[string]struct{})
	for _, m := range pattern.FindAllSubmatch(body, -1) {
		appid := string(m[1])
		if _, ok := seen[appid]; ok {
			continue
		}
		seen[appid] = struct{}{}
		name := stripHTML(string(m[2]))
		if name != "" {
			results = append(results, SearchResult{
				AppID:       appid,
				Name:        name,
				HeaderImage: headerImageURL(appid),
			})
		}
	}
	return results
}

func (a *App) searchXiaoheihe(client *http.Client, gameName string) []SearchResult {
	reqURL := "https://api.xiaoheihe.cn/game/search/"
	req, err := http.NewRequest("GET", reqURL, nil)
	if err != nil {
		return nil
	}
	q := req.URL.Query()
	q.Set("q", gameName)
	q.Set("limit", "20")
	q.Set("offset", "0")
	req.URL.RawQuery = q.Encode()
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("Xiaoheihe search error: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data struct {
		Status string `json:"status"`
		Result struct {
			Games []struct {
				Appid int    `json:"appid"`
				Name  string `json:"name"`
			} `json:"games"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil
	}
	if data.Status != "ok" {
		return nil
	}

	var results []SearchResult
	for _, g := range data.Result.Games {
		if g.Appid == 0 || g.Name == "" {
			continue
		}
		appid := strconv.Itoa(g.Appid)
		results = append(results, SearchResult{
			AppID:       appid,
			Name:        strings.TrimSpace(g.Name),
			HeaderImage: headerImageURL(appid),
		})
	}
	return results
}

func stripHTML(s string) string {
	r := regexp.MustCompile(`<[^>]+>`)
	return strings.TrimSpace(r.ReplaceAllString(s, ""))
}

func (a *App) searchCaiGames(client *http.Client, gameName string) []SearchResult {
	req, err := http.NewRequest("GET", "https://api.9178666.xyz/search", nil)
	if err != nil {
		return nil
	}
	q := req.URL.Query()
	q.Set("term", gameName)
	req.URL.RawQuery = q.Encode()
	req.Header.Set("X-Client-Auth", "CaiGames")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("CaiGames search error: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data struct {
		Status string `json:"status"`
		Data   []struct {
			Appid  string `json:"appid"`
			Name   string `json:"name"`
			Image  string `json:"image"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		a.games.logf("CaiGames search decode error: %v", err)
		return nil
	}
	if data.Status != "ok" && len(data.Data) == 0 {
		return nil
	}

	var results []SearchResult
	seen := make(map[string]struct{})
	for _, item := range data.Data {
		if item.Appid == "" || item.Name == "" {
			continue
		}
		if _, ok := seen[item.Appid]; ok {
			continue
		}
		seen[item.Appid] = struct{}{}
		image := item.Image
		if image == "" {
			image = headerImageURL(item.Appid)
		}
		results = append(results, SearchResult{
			AppID:       item.Appid,
			Name:        strings.TrimSpace(item.Name),
			HeaderImage: image,
		})
	}
	return results
}

// UnlockGame adds the requested game to the current unlocker configuration.
func (a *App) UnlockGame(req UnlockRequest) UnlockResult {
	if req.AppID == "" || !isDigits(req.AppID) {
		return UnlockResult{Success: false, Message: "AppID 无效"}
	}

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return UnlockResult{Success: false, Message: "未找到 Steam 路径"}
	}

	unlockerType := a.games.detectUnlockerType(steamPath)
	if unlockerType == "none" {
		return UnlockResult{Success: false, Message: "未检测到解锁工具"}
	}
	if strings.HasPrefix(unlockerType, "conflict:") {
		return UnlockResult{Success: false, Message: "检测到多个解锁工具冲突，请先强制指定内核"}
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.setUnlockCancel(cancel)
	defer func() {
		cancel()
		a.clearUnlockCancel()
	}()

	return a.unlockBySource(ctx, req, steamPath, unlockerType)
}

// unlockAppIDOnly writes a minimal lua/AppList entry for the game.
func (a *App) unlockAppIDOnly(req UnlockRequest, steamPath, unlockerType string) UnlockResult {
	if unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(steamPath, []string{req.AppID}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		return UnlockResult{Success: true, Message: "已添加到 GreenLuma"}
	}

	luaDir := stLuaDir(steamPath, unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, req.AppID+".lua")
	content := fmt.Sprintf("addappid(%s)\n", req.AppID)
	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	return UnlockResult{Success: true, Message: "已生成 " + req.AppID + ".lua"}
}

// unlockSudama uses the Sudama depot key database to build an unlock config.
func (ctx *unlockContext) unlockSudama() UnlockResult {
	req := ctx.req
	ctx.logf("UnlockGame sudama appid=%s unlocker=%s", req.AppID, ctx.unlockerType)

	depotManifestMap, err := ctx.getDepotsAndManifests(req.AppID)
	if err != nil {
		ctx.logf("UnlockGame getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "获取 depot 信息失败: " + err.Error()}
	}
	ctx.logf("UnlockGame depots=%d", len(depotManifestMap))
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "未找到该 AppID 的 depot 信息"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("UnlockGame sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "获取 Sudama 密钥失败: " + err.Error()}
	}
	ctx.logf("UnlockGame sudama keys=%d", len(sudamaKeys))
	if len(sudamaKeys) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 密钥库为空"}
	}

	validDepots := make(map[string]string)
	for depotID := range depotManifestMap {
		if key, ok := sudamaKeys[depotID]; ok && strings.TrimSpace(key) != "" {
			validDepots[depotID] = strings.TrimSpace(key)
		}
	}
	ctx.logf("UnlockGame valid depots=%d", len(validDepots))
	if len(validDepots) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 中未找到该游戏有效的 depot 密钥"}
	}

	if ctx.unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(ctx.steamPath, []string{req.AppID}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		if err := mergeDepotKeysToConfigVDF(ctx.steamPath, validDepots); err != nil {
			return UnlockResult{Success: false, Message: "合并 depot key 失败: " + err.Error()}
		}
		return UnlockResult{Success: true, Message: "已添加到 GreenLuma 并合并密钥"}
	}

	luaDir := stLuaDir(ctx.steamPath, ctx.unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, req.AppID+".lua")

	lines := []string{fmt.Sprintf("addappid(%s)", req.AppID)}
	var depotIDs []string
	for id := range validDepots {
		depotIDs = append(depotIDs, id)
	}
	sort.Strings(depotIDs)
	for _, id := range depotIDs {
		lines = append(lines, fmt.Sprintf("addappid(%s, 1, \"%s\")", id, validDepots[id]))
	}

	var manifestLines []string
	for _, id := range depotIDs {
		if manifestID, ok := depotManifestMap[id]; ok {
			if req.UseAutoUpdate {
				manifestLines = append(manifestLines, fmt.Sprintf("--setManifestid(%s, \"%s\")", id, manifestID))
			} else {
				manifestLines = append(manifestLines, fmt.Sprintf("setManifestid(%s, \"%s\")", id, manifestID))
			}
		}
	}

	content := strings.Join(lines, "\n") + "\n"
	if len(manifestLines) > 0 {
		content += "\n-- Manifests\n" + strings.Join(manifestLines, "\n") + "\n"
	}

	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	if req.AddAllDLC {
		_ = ctx.addFreeDLCsToLua(req.AppID, luaPath)
	}

	return UnlockResult{Success: true, Message: fmt.Sprintf("已生成 %s.lua（%d 个 depot）", req.AppID, len(validDepots))}
}

// getDepotsAndManifests queries CaiGames and SteamCMD for depot/manifest mappings.
func (ctx *unlockContext) getDepotsAndManifests(appid string) (map[string]string, error) {
	result := make(map[string]string)

	// Try CaiGames API first.
	depots, err := ctx.fetchDepotsFromCaiGames(appid)
	if err != nil {
		ctx.logf("getDepotsAndManifests CaiGames appid=%s error: %v", appid, err)
	} else if len(depots) > 0 {
		ctx.logf("getDepotsAndManifests CaiGames appid=%s depots=%d", appid, len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	// Fallback to SteamCMD API.
	depots, err = ctx.fetchDepotsFromSteamCMD(appid)
	if err != nil {
		ctx.logf("getDepotsAndManifests SteamCMD appid=%s error: %v", appid, err)
	} else if len(depots) > 0 {
		ctx.logf("getDepotsAndManifests SteamCMD appid=%s depots=%d", appid, len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	return result, nil
}

type depotInfo struct {
	DepotID    string
	ManifestID string
}

func (ctx *unlockContext) fetchDepotsFromCaiGames(appid string) ([]depotInfo, error) {
	req, err := http.NewRequest("GET", "https://api.9178666.xyz/cmd/"+appid, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Client-Auth", "CaiGames")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Accept", "application/json")

	resp, err := ctx.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data struct {
		Data map[string]struct {
			Depots map[string]json.RawMessage `json:"depots"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}

	var out []depotInfo
	for id, rawDepot := range info.Depots {
		if !isDigits(id) {
			continue // skip branches, workshopdepot, etc.
		}
		var depot struct {
			Manifests map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(rawDepot, &depot); err != nil {
			ctx.logf("fetchDepotsFromCaiGames skip depot %s: %v", id, err)
			continue
		}
		for branch, manifest := range depot.Manifests {
			if branch == "public" || manifest.Gid != "" {
				out = append(out, depotInfo{DepotID: id, ManifestID: manifest.Gid})
				break
			}
		}
	}
	return out, nil
}

func (ctx *unlockContext) fetchDepotsFromSteamCMD(appid string) ([]depotInfo, error) {
	resp, err := ctx.client.Get("https://api.steamcmd.net/v1/info/" + appid)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data struct {
		Data map[string]struct {
			Depots map[string]json.RawMessage `json:"depots"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}
	var out []depotInfo
	for id, rawDepot := range info.Depots {
		if !isDigits(id) {
			continue
		}
		var depot struct {
			Manifests map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(rawDepot, &depot); err != nil {
			ctx.logf("fetchDepotsFromSteamCMD skip depot %s: %v", id, err)
			continue
		}
		for branch, manifest := range depot.Manifests {
			if branch == "public" || manifest.Gid != "" {
				out = append(out, depotInfo{DepotID: id, ManifestID: manifest.Gid})
				break
			}
		}
	}
	return out, nil
}

// getCachedSudamaKeys downloads and caches the Sudama depot key database.
func (ctx *unlockContext) getCachedSudamaKeys() (map[string]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cachePath := filepath.Join(cwd, "config", "sudama_cache.json")

	if data, err := os.ReadFile(cachePath); err == nil {
		var cache struct {
			Timestamp float64                `json:"timestamp"`
			Data      map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(data, &cache); err == nil {
			if time.Since(time.Unix(int64(cache.Timestamp), 0)) < 24*time.Hour {
				return normalizeStringMap(cache.Data), nil
			}
		}
	}

	resp, err := ctx.client.Get("https://api.993499094.xyz/depotkeys.json")
	if err != nil {
		return fallbackSudamaCache(cachePath)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fallbackSudamaCache(cachePath)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fallbackSudamaCache(cachePath)
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return fallbackSudamaCache(cachePath)
	}

	cacheData := struct {
		Timestamp float64                `json:"timestamp"`
		Data      map[string]interface{} `json:"data"`
	}{
		Timestamp: float64(time.Now().Unix()),
		Data:      raw,
	}
	if cached, err := json.Marshal(cacheData); err == nil {
		_ = os.MkdirAll(filepath.Dir(cachePath), 0755)
		_ = os.WriteFile(cachePath, cached, 0644)
	}

	return normalizeStringMap(raw), nil
}

func fallbackSudamaCache(cachePath string) (map[string]string, error) {
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, err
	}
	var cache struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, err
	}
	return normalizeStringMap(cache.Data), nil
}

func normalizeStringMap(in map[string]interface{}) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string:
			out[k] = val
		case float64:
			out[k] = strconv.FormatInt(int64(val), 10)
		}
	}
	return out
}

// stLuaDir returns the lua directory for SteamTools or OpenSteamTools.
func stLuaDir(steamPath, unlockerType string) string {
	if unlockerType == "opensteamtools" {
		return filepath.Join(steamPath, "config", "lua")
	}
	return filepath.Join(steamPath, "config", "stplug-in")
}

// greenlumaAddAppIDs adds AppIDs to the GreenLuma AppList directory.
func greenlumaAddAppIDs(steamPath string, appids []string) error {
	dir := filepath.Join(steamPath, "AppList")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	existing := make(map[int]int)
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
				continue
			}
			stem := strings.TrimSuffix(e.Name(), ".txt")
			if idx, err := strconv.Atoi(stem); err == nil {
				path := filepath.Join(dir, e.Name())
				content, _ := os.ReadFile(path)
				if v, err := strconv.Atoi(strings.TrimSpace(string(content))); err == nil {
					existing[idx] = v
				}
			}
		}
	}

	nextIdx := 0
	for k := range existing {
		if k >= nextIdx {
			nextIdx = k + 1
		}
	}

	for _, appid := range appids {
		appidInt, _ := strconv.Atoi(appid)
		found := false
		for _, v := range existing {
			if v == appidInt {
				found = true
				break
			}
		}
		if found {
			continue
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.txt", nextIdx))
		if err := os.WriteFile(path, []byte(appid+"\n"), 0644); err != nil {
			return err
		}
		existing[nextIdx] = appidInt
		nextIdx++
	}
	return nil
}

// mergeDepotKeysToConfigVDF merges depot keys into Steam's config.vdf.
func mergeDepotKeysToConfigVDF(steamPath string, depotKeys map[string]string) error {
	path := filepath.Join(steamPath, "config", "config.vdf")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(data)

	if !strings.Contains(content, "\"depots\"") {
		content = strings.TrimSpace(content)
		if !strings.HasSuffix(content, "}") {
			content += "\n"
		}
		content = strings.TrimSuffix(content, "}") + "\n\t\"depots\"\n\t{\n\t}\n}\n"
	}

	depotBlock := ""
	for id, key := range depotKeys {
		depotBlock += fmt.Sprintf("\t\t\"%s\"\n\t\t{\n\t\t\t\"DecryptionKey\"\t\t\"%s\"\n\t\t}\n", id, key)
	}

	// Insert or replace the depots block by finding the first "depots" section.
	re := regexp.MustCompile(`(?s)("depots"\s*\{)(.*?)\n\t\}`)
	content = re.ReplaceAllString(content, "${1}\n"+depotBlock+"\t}")

	return os.WriteFile(path, []byte(content), 0644)
}

// addFreeDLCsToLua appends free DLC AppIDs to the generated lua file.
func (ctx *unlockContext) addFreeDLCsToLua(appid, luaPath string) error {
	dlcIDs, err := ctx.fetchDLCIDs(appid)
	if err != nil || len(dlcIDs) == 0 {
		return err
	}

	data, err := os.ReadFile(luaPath)
	if err != nil {
		return err
	}
	existing := make(map[string]struct{})
	for _, m := range regexp.MustCompile(`addappid\((\d+)`).FindAllStringSubmatch(string(data), -1) {
		existing[m[1]] = struct{}{}
	}

	var additions []string
	for _, id := range dlcIDs {
		if _, ok := existing[id]; !ok {
			additions = append(additions, fmt.Sprintf("addappid(%s)", id))
			existing[id] = struct{}{}
		}
	}
	if len(additions) == 0 {
		return nil
	}
	content := string(data) + "\n-- DLCs\n" + strings.Join(additions, "\n") + "\n"
	return os.WriteFile(luaPath, []byte(content), 0644)
}

func (ctx *unlockContext) fetchDLCIDs(appid string) ([]string, error) {
	resp, err := ctx.client.Get(fmt.Sprintf("https://store.steampowered.com/dlc/%s/ajaxgetdlclist/?l=schinese&cc=us&start=0", appid))
	if err == nil && resp.StatusCode == http.StatusOK {
		defer resp.Body.Close()
		var data struct {
			Success bool `json:"success"`
			Dlcs    []struct {
				Appid int `json:"appid"`
			} `json:"dlcs"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&data); err == nil && data.Success {
			var ids []string
			for _, d := range data.Dlcs {
				ids = append(ids, strconv.Itoa(d.Appid))
			}
			return ids, nil
		}
	}

	resp2, err := ctx.client.Get("https://api.steamcmd.net/v1/info/" + appid)
	if err != nil {
		return nil, err
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steamcmd status %d", resp2.StatusCode)
	}
	var data struct {
		Data map[string]struct {
			Extended struct {
				ListOfDLC string `json:"listofdlc"`
			} `json:"extended"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&data); err != nil {
		return nil, err
	}
	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}
	dlcStr := info.Extended.ListOfDLC
	if dlcStr == "" {
		return nil, nil
	}
	var ids []string
	for _, s := range strings.Split(dlcStr, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			ids = append(ids, s)
		}
	}
	return ids, nil
}

// processZipManifest is a placeholder for other ZIP-based manifest sources.
func (a *App) processZipManifest(appid, downloadURL string) ([]byte, error) {
	client := a.games.newHTTPClient()
	resp, err := client.Get(downloadURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".lua") {
			rc, err := f.Open()
			if err != nil {
				continue
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				continue
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("no lua found in archive")
}
