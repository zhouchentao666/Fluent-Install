package main

import (
	"context"
	"embed"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows/registry"
)

//go:embed build/appicon.png
var appIconFS embed.FS

// App struct
type App struct {
	ctx      context.Context
	games    *gameBackend
	config   *configManager

	unlockCancelMu sync.Mutex
	unlockCancel   context.CancelFunc
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{
		games:  newGameBackend(),
		config: newConfigManager(),
	}
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Apply saved window effect.
	a.applyWindowEffect(a.config.Get().WindowEffect)

	// Subscribe to async name/cover updates and emit them to the frontend.
	a.games.gameNameSub = func(appid string, name string) {
		runtime.EventsEmit(ctx, "game:name:updated", map[string]string{
			"appid": appid,
			"name":  name,
		})
	}
	a.games.coverSub = func(appid string, localPath string) {
		runtime.EventsEmit(ctx, "game:cover:updated", map[string]string{
			"appid":     appid,
			"coverPath": localPath,
		})
	}

	// Preload missing names and covers for installed games in the background.
	go func() {
		result := a.games.getInstalledGames("default")
		if len(result.Games) > 0 {
			a.games.preloadMissingNamesAndCovers(result.Games)
		}
	}()
}

// Greet returns a greeting for the given name
func (a *App) Greet(name string) string {
	return fmt.Sprintf("Hello %s, It's show time!", name)
}

// GetVersion 返回当前应用程序版本号
func (a *App) GetVersion() string {
	return AppVersion
}

// GetAppVersion 返回应用版本号（前端调用）
func (a *App) GetAppVersion() string {
	return AppVersion
}

// emitUnlockLog sends a real-time log line to the frontend during unlock.
func (a *App) emitUnlockLog(format string, v ...interface{}) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "unlock-log", fmt.Sprintf(format, v...))
}

func (a *App) setUnlockCancel(cancel context.CancelFunc) {
	a.unlockCancelMu.Lock()
	defer a.unlockCancelMu.Unlock()
	a.unlockCancel = cancel
}

func (a *App) clearUnlockCancel() {
	a.unlockCancelMu.Lock()
	defer a.unlockCancelMu.Unlock()
	a.unlockCancel = nil
}

// CancelUnlock cancels an ongoing unlock operation, if any.
func (a *App) CancelUnlock() bool {
	a.unlockCancelMu.Lock()
	defer a.unlockCancelMu.Unlock()
	if a.unlockCancel != nil {
		a.unlockCancel()
		a.unlockCancel = nil
		return true
	}
	return false
}

// GetAppIconBase64 返回应用图标 build/appicon.png 的 base64 data URL。
func (a *App) GetAppIconBase64() string {
	if data, err := appIconFS.ReadFile("build/appicon.png"); err == nil {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	paths := []string{
		filepath.Join(cwd, "build", "appicon.png"),
		filepath.Join(cwd, "..", "build", "appicon.png"),
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	}
	return ""
}

// GetBuildInfo 返回构建信息
func (a *App) GetBuildInfo() map[string]string {
	return map[string]string{
		"version":   AppVersion,
		"buildDate": "2025-06-19",
		"goVersion": "1.21+",
	}
}

// GameSource represents the source type of an installed game.
type GameSource string

const (
	SourceSteamTools     GameSource = "st"
	SourceOpenSteamTools GameSource = "ost"
	SourceGreenLuma      GameSource = "gl"
)

// GameMode represents the update mode of an installed game.
type GameMode string

const (
	ModeAuto  GameMode = "auto"
	ModeFixed GameMode = "fixed"
)

// Game represents an installed Steam game.
type Game struct {
	AppID      string     `json:"appid"`
	GameName   string     `json:"game_name"`
	SourceType GameSource `json:"source_type"`
	Mode       GameMode   `json:"mode"`
}

// InstalledGamesResult is the response returned by GetInstalledGames.
type InstalledGamesResult struct {
	Games        []Game `json:"games"`
	UnlockerType string `json:"unlocker_type"`
}

// GetInstalledGames returns the list of installed games and the active unlocker,
// sorted according to sortMode ("default", "az" or "za").
// It reads SteamTools / OpenSteamTools / GreenLuma configuration files directly.
func (a *App) GetInstalledGames(sortMode string) InstalledGamesResult {
	return a.games.getInstalledGames(sortMode)
}

// RefreshInstalledGames reloads the game list from disk.
// It simulates a small async delay to match the original UI behavior.
func (a *App) RefreshInstalledGames(sortMode string) InstalledGamesResult {
	time.Sleep(600 * time.Millisecond)
	return a.GetInstalledGames(sortMode)
}

// FetchGameName returns the game name for the given AppID. It queries the Steam
// Store API and caches the result locally. The lang parameter defaults to schinese.
func (a *App) FetchGameName(appid string, lang string) string {
	if appid == "" {
		return ""
	}
	if lang == "" {
		lang = "schinese"
	}
	name := a.games.fetchGameName(appid, lang)
	if name == "" {
		name = fmt.Sprintf("AppID %s", appid)
	}
	return name
}

// GetGameCoverPath returns the local cached cover path for an AppID.
// If the cover has not been downloaded yet, it returns an empty string.
func (a *App) GetGameCoverPath(appid string) string {
	return a.games.getGameCoverPath(appid)
}

// GetGameCoverBase64 returns the cached cover image as a base64 data URL.
// If the cover has not been downloaded yet, it returns an empty string.
func (a *App) GetGameCoverBase64(appid string) string {
	path := a.games.getGameCoverPath(appid)
	if path == "" {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}

// GetConfig returns the current user configuration.
func (a *App) GetConfig() AppConfig {
	return a.config.Get()
}

// SetConfig updates the user configuration and applies window effect changes.
func (a *App) SetConfig(cfg AppConfig) error {
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	a.applyWindowEffect(cfg.WindowEffect)
	runtime.EventsEmit(a.ctx, "config:changed", cfg)
	return nil
}

// applyWindowEffect changes the window backdrop type at runtime.
// Because Wails does not expose runtime backdrop switching, we simulate the
// effect by changing the background colour seen through transparent pixels.
func (a *App) applyWindowEffect(effect string) {
	cfg := a.config.Get()
	isDark := cfg.Theme == "dark" || (cfg.Theme == "auto" && isSystemDark())

	switch effect {
	case "none":
		// Opaque solid colour hides the acrylic blur. Match the frontend's
		// light/dark grey main background so the window looks like a normal app.
		if isDark {
			runtime.WindowSetBackgroundColour(a.ctx, 26, 26, 26, 255)
		} else {
			runtime.WindowSetBackgroundColour(a.ctx, 242, 242, 242, 255)
		}
	case "custom":
		// Fully transparent so the frontend custom background shows through.
		runtime.WindowSetBackgroundColour(a.ctx, 0, 0, 0, 0)
	default:
		// Acrylic relies on the OS acrylic material; use a fully transparent
		// background so the OS-provided light/dark acrylic shows through.
		runtime.WindowSetBackgroundColour(a.ctx, 0, 0, 0, 0)
	}
}

// SelectCustomBackground opens a file dialog for the user to pick a background image,
// copies it into the application config directory, updates the config, and returns
// a base64 data URL for immediate preview.
func (a *App) SelectCustomBackground() string {
	if a.ctx == nil {
		return ""
	}
	selection, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择自定义背景图片",
		Filters: []runtime.FileFilter{
			{DisplayName: "图片文件", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.bmp"},
		},
	})
	if err != nil || selection == "" {
		return ""
	}

	data, err := os.ReadFile(selection)
	if err != nil {
		return ""
	}

	ext := filepath.Ext(selection)
	if ext == "" {
		ext = ".jpg"
	}

	destPath := a.customBackgroundPath(ext)
	if destPath == "" {
		return ""
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return ""
	}
	if err := os.WriteFile(destPath, data, 0644); err != nil {
		return ""
	}

	cfg := a.config.Get()
	cfg.CustomBgPath = destPath
	_ = a.config.Set(cfg)
	runtime.EventsEmit(a.ctx, "config:changed", cfg)

	return dataURLFromImageData(data, ext)
}

// GetCustomBackgroundBase64 returns the currently configured custom background
// image as a base64 data URL, or an empty string if none is set.
func (a *App) GetCustomBackgroundBase64() string {
	cfg := a.config.Get()
	if cfg.CustomBgPath == "" {
		return ""
	}
	data, err := os.ReadFile(cfg.CustomBgPath)
	if err != nil {
		return ""
	}
	return dataURLFromImageData(data, filepath.Ext(cfg.CustomBgPath))
}

// customBackgroundPath returns the absolute path used to store the custom background.
func (a *App) customBackgroundPath(ext string) string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "backgrounds", "custom_bg"+ext)
}

// dataURLFromImageData builds a base64 data URL from image bytes based on extension.
func dataURLFromImageData(data []byte, ext string) string {
	mime := "image/jpeg"
	switch strings.ToLower(ext) {
	case ".png":
		mime = "image/png"
	case ".gif":
		mime = "image/gif"
	case ".webp":
		mime = "image/webp"
	case ".bmp":
		mime = "image/bmp"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// OpenGameFolder opens the directory that contains the game's unlocker files
// in Windows Explorer. If the specific file exists, it will be selected.
func (a *App) OpenGameFolder(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	var target string
	switch sourceType {
	case "st":
		// 打开具体的lua文件位置
		target = filepath.Join(steamPath, "config", "stplug-in")
		luaFile := filepath.Join(target, appid+".lua")
		if fileExists(luaFile) {
			// 如果文件存在，选中该文件
			return exec.Command("explorer", "/select,", luaFile).Start()
		}
	case "ost":
		target = filepath.Join(steamPath, "config", "lua")
		luaFile := filepath.Join(target, appid+".lua")
		if fileExists(luaFile) {
			return exec.Command("explorer", "/select,", luaFile).Start()
		}
	case "gl":
		target = filepath.Join(steamPath, "AppList")
		// 尝试找到对应的txt文件
		entries, err := os.ReadDir(target)
		if err == nil {
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
					continue
				}
				path := filepath.Join(target, entry.Name())
				content, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				if strings.TrimSpace(string(content)) == appid || strings.TrimSuffix(entry.Name(), ".txt") == appid {
					return exec.Command("explorer", "/select,", path).Start()
				}
			}
		}
	default:
		return fmt.Errorf("不支持的来源类型: %s", sourceType)
	}

	// 默认打开文件夹
	return exec.Command("explorer", target).Start()
}

// OpenLuaFile opens the game's Lua configuration file with the default editor.
func (a *App) OpenLuaFile(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	var luaPath string
	switch sourceType {
	case "st":
		luaPath = filepath.Join(steamPath, "config", "stplug-in", appid+".lua")
	case "ost":
		luaPath = filepath.Join(steamPath, "config", "lua", appid+".lua")
	default:
		return fmt.Errorf("GreenLuma 没有 Lua 配置文件")
	}

	if _, err := os.Stat(luaPath); err != nil {
		return fmt.Errorf("找不到 Lua 文件: %s", luaPath)
	}

	return exec.Command("cmd", "/c", "start", "", luaPath).Start()
}

// RemoveGame deletes the game's unlocker entry from disk.
func (a *App) RemoveGame(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	switch sourceType {
	case "st", "ost":
		luaDir := filepath.Join(steamPath, "config", "stplug-in")
		if sourceType == "ost" {
			luaDir = filepath.Join(steamPath, "config", "lua")
		}

		luaPath := filepath.Join(luaDir, appid+".lua")
		if err := os.Remove(luaPath); err != nil && !os.IsNotExist(err) {
			return err
		}

		// Also remove the addappid line from the bundled steamtools.lua if present.
		bundlePath := filepath.Join(luaDir, "steamtools.lua")
		if err := removeAddAppIDFromLua(bundlePath, appid); err != nil {
			return err
		}

	case "gl":
		appListDir := filepath.Join(steamPath, "AppList")
		entries, err := os.ReadDir(appListDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
				continue
			}
			path := filepath.Join(appListDir, entry.Name())
			content, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if strings.TrimSpace(string(content)) == appid || strings.TrimSuffix(entry.Name(), ".txt") == appid {
				if err := os.Remove(path); err != nil {
					return err
				}
			}
		}
	default:
		return fmt.Errorf("不支持的来源类型: %s", sourceType)
	}

	return nil
}

// removeAddAppIDFromLua removes a line like addappid(appid) from a lua file.
func removeAddAppIDFromLua(path string, appid string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	pattern := regexp.MustCompile(`(?im)^\s*addappid\s*\(\s*` + regexp.QuoteMeta(appid) + `\s*\).*\n?`)
	updated := pattern.ReplaceAll(data, []byte{})

	if string(updated) == string(data) {
		return nil
	}
	return os.WriteFile(path, updated, 0644)
}

// ApplyWindowEffect re-applies the current window effect. Called by the
// frontend when the system theme changes while the app is in "auto" mode.
func (a *App) ApplyWindowEffect() {
	if a.ctx == nil {
		return
	}
	a.applyWindowEffect(a.config.Get().WindowEffect)
}

// isSystemDark reads the Windows registry to determine whether apps are
// currently using the dark theme. It defaults to light on any error.
func isSystemDark() bool {
	key, err := registry.OpenKey(
		registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`,
		registry.QUERY_VALUE,
	)
	if err != nil {
		return false
	}
	defer key.Close()

	val, _, err := key.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return false
	}
	return val == 0
}
