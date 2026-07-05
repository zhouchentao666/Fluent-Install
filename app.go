package main

import (
	"context"
	"embed"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed build/appicon.png
var appIconFS embed.FS

// App struct
type App struct {
	ctx       context.Context
	app       *application.App
	games     *gameBackend
	config    *configManager
	accounts  *steamAccountManager
	launcher  *launcherService
	resources *resourceBackend

	unlockCancelMu sync.Mutex
	unlockCancel   context.CancelFunc
}

// NewApp creates a new App application struct
func NewApp() *App {
	app := &App{
		games:     newGameBackend(),
		config:    newConfigManager(),
		accounts:  newSteamAccountManager(),
		launcher:  newLauncherService(),
		resources: newResourceBackend(),
	}
	appInstance = app
	return app
}

// SetApplication stores the Wails application instance so that App methods
// can emit events and use dialogs.
func (a *App) SetApplication(app *application.App) {
	a.app = app
}

// ServiceStartup is called when the app starts. The context is saved
// so we can call the runtime methods.
func (a *App) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	a.ctx = ctx

	// Recover any unlocker backups left behind by an interrupted restart.
	a.restoreAnyLeftoverUnlockerBackups()

	// Apply saved window effect.
	a.applyWindowEffect(a.config.Get().WindowEffect)

	// Subscribe to async name/cover updates and emit them to the frontend.
	a.games.gameNameSub = func(appid string, name string) {
		if a.app != nil {
			a.app.Event.Emit("game:name:updated", map[string]string{
				"appid": appid,
				"name":  name,
			})
		}
	}
	a.games.coverSub = func(appid string, localPath string) {
		if a.app != nil {
			a.app.Event.Emit("game:cover:updated", map[string]string{
				"appid":     appid,
				"coverPath": localPath,
			})
		}
	}

	// Preload missing names and covers for installed games in the background.
	go func() {
		result := a.games.getInstalledGames("default")
		if len(result.Games) > 0 {
			a.games.preloadMissingNamesAndCovers(result.Games)
		}
	}()

	return nil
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
	if a.app == nil {
		return
	}
	a.app.Event.Emit("unlock-log", fmt.Sprintf(format, v...))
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
		"goVersion": "1.26+",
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

// GetLanguage returns the effective UI language (resolved from config or system).
func (a *App) GetLanguage() string {
	return resolveLanguage(a.config.Get().Language)
}

// SetConfig updates the user configuration and applies window effect changes.
func (a *App) SetConfig(cfg AppConfig) error {
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	a.applyWindowEffect(cfg.WindowEffect)
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
	return nil
}

// GetAccountNotes returns all saved account notes.
func (a *App) GetAccountNotes() map[string]string {
	return a.config.GetAccountNotes()
}

// SetAccountNote saves a note for the given account.
func (a *App) SetAccountNote(accountName, note string) error {
	return a.config.SetAccountNote(strings.TrimSpace(accountName), strings.TrimSpace(note))
}

// GetAccountUnlockModes returns all saved account unlock mode preferences.
func (a *App) GetAccountUnlockModes() map[string]bool {
	return a.config.GetAccountUnlockModes()
}

// SetAccountUnlockMode saves whether to load the unlocker for the given account.
func (a *App) SetAccountUnlockMode(accountName string, enabled bool) error {
	return a.config.SetAccountUnlockMode(strings.TrimSpace(accountName), enabled)
}
