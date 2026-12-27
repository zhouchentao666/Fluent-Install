package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows/registry"
)

// gameBackend reads installed games from SteamTools/OpenSteamTools/GreenLuma files.
type gameBackend struct {
	nameMu      sync.RWMutex
	nameCache   map[string]string
	nameSaveMu  sync.Mutex
	nameDirty   atomic.Bool // true when nameCache has unsaved additions
	appInfo     appInfoCache
	gameNameSub func(appid string, name string)      // optional callback when a name is fetched
	coverSub    func(appid string, localPath string) // optional callback when a cover is fetched
	config      *configManager                       // config manager for language settings
	coverLocks  sync.Map                             // appid -> *sync.Mutex, avoids duplicate cover downloads
}

func newGameBackend(cfg *configManager) *gameBackend {
	return &gameBackend{
		nameCache: loadNameCache(),
		config:    cfg,
	}
}

// lockCover serialises concurrent cover downloads for the same appid so that
// several cards asking for the same image at once only download it once.
func (gb *gameBackend) lockCover(appid string) func() {
	value, _ := gb.coverLocks.LoadOrStore(appid, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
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
	games := gb.scanGames(steamPath, unlockerType)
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
		// Cover requests must fail fast so a blocked node does not keep the whole
		// preload batch (and thus the first paint of the home page) waiting.
		client := gb.newHTTPClientWithTimeout(10 * time.Second)
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		for _, g := range games {
			wg.Add(1)
			sem <- struct{}{}
			go func(g Game) {
				defer wg.Done()
				defer func() { <-sem }()
				appid := g.AppID
				if strings.HasPrefix(g.GameName, "AppID ") {
					// Use auto language detection
					appLang := resolveLanguage(gb.config.Get().Language)
					steamLang := getSteamLanguage(appLang)
					name := gb.fetchGameName(appid, steamLang)
					if name != "" && gb.gameNameSub != nil {
						gb.gameNameSub(appid, name)
					}
				}
				// Only announce newly downloaded covers: emitting for every
				// already-cached cover made the frontend issue a full
				// GetGameCoverBase64 round-trip per game at every startup.
				if gb.getGameCoverPath(appid) == "" {
					if localPath := gb.ensureCover(client, appid); localPath != "" && gb.coverSub != nil {
						gb.coverSub(appid, localPath)
					}
				}
			}(g)
		}
		wg.Wait()
	}()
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

// resolveUnlockerTypeForUnlock maps a detected kernel to a concrete folder type to
// write the manifest into. Unlike detectUnlockerType it never fails: "none" falls
// back to the default kernel, and a "conflict" (multiple kernels detected, which can
// only happen when the user chose "auto") picks the first detected one so that 入库
// (add to library) can always proceed. A forced (non-auto) kernel never reaches here
// as a conflict because detectUnlockerType short-circuits on it.
func (gb *gameBackend) resolveUnlockerTypeForUnlock(steamPath string) string {
	t := gb.detectUnlockerType(steamPath)
	if t == "none" {
		return defaultUnlockerType
	}
	if strings.HasPrefix(t, "conflict:") {
		parts := strings.Split(strings.TrimPrefix(t, "conflict:"), "+")
		for _, p := range parts {
			switch p {
			case "st":
				return "steamtools"
			case "ost":
				return "opensteamtools"
			case "gl":
				return "greenluma"
			}
		}
		return defaultUnlockerType
	}
	return t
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
// lua 目录互备（config\stplug-in 与 config\lua 双写）后同一个游戏可能同时存在
// 两份 lua：优先扫描当前内核对应的目录（先到先得），来源标签与实际使用的内核一致。
func (gb *gameBackend) scanGames(steamPath string, unlockerType string) []Game {
	gameMap := make(map[string]Game)

	stDir := filepath.Join(steamPath, "config", "stplug-in")
	// OpenSteamTools: custom lua paths from opensteamtool.toml, falling back to config/lua/*.lua
	ostDirs := ostLuaDirs(steamPath)

	scanST := func() { gb.scanLuaDir(stDir, SourceSteamTools, gameMap) }
	scanOST := func() {
		for _, dir := range ostDirs {
			gb.scanLuaDir(dir, SourceOpenSteamTools, gameMap)
		}
	}
	// 当前内核是 OpenSteamTools 时先扫 OST 目录，否则先扫 SteamTools 目录
	if unlockerType == "opensteamtools" {
		scanOST()
		scanST()
	} else {
		scanST()
		scanOST()
	}
	// GreenLuma: AppList/*.txt
	gb.scanGreenLumaDir(filepath.Join(steamPath, "AppList"), gameMap)

	// Manifest source listener (9.lua) only exists for SteamTools / OpenSteamTools.
	if entries, err := os.ReadDir(filepath.Join(steamPath, "config", "stplug-in")); err == nil {
		for _, e := range entries {
			if e.Name() == "9.lua" {
				gameMap["__listener__"] = Game{
					AppID:      "9",
					GameName:   "清单源监听",
					SourceType: SourceSteamTools,
					Mode:       ModeAuto,
					IsListener: true,
				}
				break
			}
		}
	}
	if _, ok := gameMap["__listener__"]; !ok {
		for _, dir := range ostLuaDirs(steamPath) {
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					if e.Name() == "9.lua" {
						gameMap["__listener__"] = Game{
							AppID:      "9",
							GameName:   "清单源监听",
							SourceType: SourceOpenSteamTools,
							Mode:       ModeAuto,
							IsListener: true,
						}
						break
					}
				}
			}
			if _, ok := gameMap["__listener__"]; ok {
				break
			}
		}
	}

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
		if !strings.HasSuffix(name, ".lua") || name == "steamtools.lua" || name == "9.lua" {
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

		// lua 目录互备后同一 AppID 可能出现在多个目录：先扫到的
		//（当前内核目录优先）保留，不再被后续目录覆盖来源标签。
		if _, exists := gameMap[appid]; exists {
			continue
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
