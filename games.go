package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// gameBackend reads installed games from SteamTools/OpenSteamTools/GreenLuma files.
type gameBackend struct {
	nameCache   map[string]string
	gameNameSub func(appid string, name string)        // optional callback when a name is fetched
	coverSub    func(appid string, localPath string)    // optional callback when a cover is fetched
}

func newGameBackend() *gameBackend {
	return &gameBackend{
		nameCache: loadNameCache(),
	}
}

// getInstalledGames scans Steam configuration files and returns installed games.
func (gb *gameBackend) getInstalledGames(sortMode string) InstalledGamesResult {
	steamPath := gb.getSteamPath()
	if steamPath == "" {
		return InstalledGamesResult{
			Games:        []Game{},
			UnlockerType: "none",
		}
	}

	unlockerType := gb.detectUnlockerType(steamPath)
	games := gb.scanGames(steamPath)
	sortGames(games, sortMode)

	return InstalledGamesResult{
		Games:        games,
		UnlockerType: unlockerType,
	}
}

// preloadMissingNamesAndCovers fetches missing game names and covers asynchronously.
// It runs in a background goroutine and notifies subscribers on completion.
func (gb *gameBackend) preloadMissingNamesAndCovers(games []Game) {
	go func() {
		client := gb.newHTTPClient()
		for _, g := range games {
			appid := g.AppID
			if strings.HasPrefix(g.GameName, "AppID ") {
				name := gb.fetchGameName(appid, "schinese")
				if name != "" && gb.gameNameSub != nil {
					gb.gameNameSub(appid, name)
				}
			}
			if localPath := gb.ensureCover(client, appid); localPath != "" && gb.coverSub != nil {
				gb.coverSub(appid, localPath)
			}
		}
	}()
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

	urls := []string{
		fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.cloudflare.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://steamcdn-a.akamaihd.net/steam/apps/%s/header.jpg", appid),
	}

	for _, url := range urls {
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

		resp, err := client.Do(req)
		if err != nil {
			gb.logf("cover network error appid=%s url=%s: %v", appid, url, err)
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK || len(body) < 1024 {
			continue
		}

		if err := os.MkdirAll(coverDir, 0755); err != nil {
			continue
		}
		if err := os.WriteFile(localPath, body, 0644); err != nil {
			continue
		}
		gb.logf("cover cached appid=%s path=%s", appid, localPath)
		return localPath
	}
	return ""
}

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

// getSteamPath returns the Steam installation path.
// Priority: 1. Custom_Steam_Path in config.json 2. Windows registry.
func (gb *gameBackend) getSteamPath() string {
	customPath := gb.getCustomSteamPath()
	if customPath != "" {
		return customPath
	}

	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()

	steamPath, _, err := key.GetStringValue("SteamPath")
	if err != nil {
		return ""
	}
	return steamPath
}

// getCustomSteamPath reads Custom_Steam_Path from the FluentInstall config.json.
func (gb *gameBackend) getCustomSteamPath() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}

	configPath := filepath.Join(dir, "config", "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}

	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		return ""
	}

	val, ok := config["Custom_Steam_Path"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

// detectUnlockerType checks which unlocker folders/DLLs exist in the Steam directory.
// It honours the "force_unlocker_type" config value when set to a non-auto value.
func (gb *gameBackend) detectUnlockerType(steamPath string) string {
	force := gb.getForceUnlockerType()
	if force != "" && force != "auto" {
		return force
	}

	isST := isDir(filepath.Join(steamPath, "config", "stplug-in"))
	isOST := fileExists(filepath.Join(steamPath, "OpenSteamTool.dll"))
	isGL := fileExists(filepath.Join(steamPath, "GreenLuma_2026_x64.dll")) ||
		fileExists(filepath.Join(steamPath, "GreenLuma_2026_x86.dll"))

	var active []string
	if isST {
		active = append(active, "st")
	}
	if isOST {
		active = append(active, "ost")
	}
	if isGL {
		active = append(active, "gl")
	}

	if len(active) > 1 {
		return "conflict:" + strings.Join(active, "+")
	}
	if isST {
		return "steamtools"
	}
	if isOST {
		return "opensteamtools"
	}
	if isGL {
		return "greenluma"
	}
	return "none"
}

// getForceUnlockerType reads force_unlocker_type from the FluentInstall config.json.
func (gb *gameBackend) getForceUnlockerType() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	configPath := filepath.Join(dir, "config", "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}
	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		return ""
	}
	val, ok := config["force_unlocker_type"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

// scanGames reads game entries from SteamTools, OpenSteamTools and GreenLuma directories.
func (gb *gameBackend) scanGames(steamPath string) []Game {
	gameMap := make(map[string]Game)

	// SteamTools: config/stplug-in/*.lua
	gb.scanLuaDir(filepath.Join(steamPath, "config", "stplug-in"), SourceSteamTools, gameMap)
	// OpenSteamTools: config/lua/*.lua
	gb.scanLuaDir(filepath.Join(steamPath, "config", "lua"), SourceOpenSteamTools, gameMap)
	// GreenLuma: AppList/*.txt
	gb.scanGreenLumaDir(filepath.Join(steamPath, "AppList"), gameMap)

	games := make([]Game, 0, len(gameMap))
	for _, g := range gameMap {
		games = append(games, g)
	}
	return games
}

var setManifestidRegex = regexp.MustCompile(`(?m)^\s*setManifestid\s*\(`)
var addAppidRegex = regexp.MustCompile(`addappid\s*\(\s*(\d+)\s*\)`)

// scanLuaDir scans a SteamTools/OpenSteamTools lua directory.
func (gb *gameBackend) scanLuaDir(dir string, source GameSource, gameMap map[string]Game) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	// Parse individual appid.lua files
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".lua") || name == "steamtools.lua" {
			continue
		}

		appid := strings.TrimSuffix(name, ".lua")
		if !isDigits(appid) {
			continue
		}

		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}

		mode := ModeAuto
		if setManifestidRegex.Match(content) {
			mode = ModeFixed
		}

		gameMap[appid] = Game{
			AppID:      appid,
			GameName:   gb.getGameName(appid),
			SourceType: source,
			Mode:       mode,
		}
	}

	// Parse steamtools.lua for unlocked appids without their own lua file
	steamtoolsLua := filepath.Join(dir, "steamtools.lua")
	content, err := os.ReadFile(steamtoolsLua)
	if err != nil {
		return
	}
	matches := addAppidRegex.FindAllStringSubmatch(string(content), -1)
	for _, m := range matches {
		appid := m[1]
		if _, exists := gameMap[appid]; exists {
			continue
		}
		gameMap[appid] = Game{
			AppID:      appid,
			GameName:   gb.getGameName(appid),
			SourceType: source,
			Mode:       ModeAuto,
		}
	}
}

// scanGreenLumaDir scans the GreenLuma AppList directory.
func (gb *gameBackend) scanGreenLumaDir(dir string, gameMap map[string]Game) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".txt") {
			continue
		}

		path := filepath.Join(dir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}

		appid := strings.TrimSpace(string(content))
		if !isDigits(appid) {
			appid = strings.TrimSuffix(entry.Name(), ".txt")
		}
		if !isDigits(appid) {
			continue
		}

		gameMap[appid] = Game{
			AppID:      appid,
			GameName:   gb.getGameName(appid),
			SourceType: SourceGreenLuma,
			Mode:       ModeAuto,
		}
	}
}

// getGameName returns the cached Chinese name for an AppID, falling back to "AppID {appid}".
func (gb *gameBackend) getGameName(appid string) string {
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

	// 1. 小黑盒API，优先获取中文名
	if lang == "schinese" {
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

// newHTTPClient creates an HTTP client that honours the system proxy settings.
func (gb *gameBackend) newHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	// If the user has set a proxy URL in config.json, use it explicitly.
	if proxyURL := gb.getProxyURL(); proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
	}
}

// getProxyURL reads Proxy_URL from the local config.json.
func (gb *gameBackend) getProxyURL() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "config", "config.json"))
	if err != nil {
		return ""
	}
	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		return ""
	}
	val, ok := config["Proxy_URL"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

// logf writes a message to the application log file.
func (gb *gameBackend) logf(format string, v ...interface{}) {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	logPath := filepath.Join(dir, "logs", "fluentinstall.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	logger := log.New(f, "", log.LstdFlags)
	logger.Printf(format, v...)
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

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// sortGames sorts games according to the requested sort mode.
func sortGames(games []Game, sortMode string) {
	switch sortMode {
	case "az":
		sort.Slice(games, func(i, j int) bool {
			return games[i].GameName < games[j].GameName
		})
	case "za":
		sort.Slice(games, func(i, j int) bool {
			return games[i].GameName > games[j].GameName
		})
	default:
		sort.Slice(games, func(i, j int) bool {
			a, _ := strconv.Atoi(games[i].AppID)
			b, _ := strconv.Atoi(games[j].AppID)
			return a > b
		})
	}
}
