package app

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
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows/registry"
)

// appIconFS 应用图标资源，由 main 包启动时通过 SetAssets 注入。
var appIconFS embed.FS

// App struct
type App struct {
	ctx          context.Context
	app          *application.App
	games        *gameBackend
	config       *configManager
	accounts     *steamAccountManager
	accountBox   *accountBoxManager
	launcher     *launcherService
	onlinefix    *onlineFixService
	resources    *resourceBackend
	achievements *achievementManager
	tray         *application.SystemTray
	wallpaper    *wallpaperServer

	// mainWindow is the primary UI window. Tracking it explicitly lets other
	// entry points (tray menu, single-instance wake-up) restore the main window
	// instead of whichever window happens to be "current".
	mainWindowMu sync.RWMutex
	mainWindow   application.Window

	unlockCancelMu sync.Mutex
	unlockCancel   context.CancelFunc
}

// NewApp creates a new App application struct
func NewApp() *App {
	cfg := newConfigManager()
	app := &App{
		games:        newGameBackend(cfg),
		config:       cfg,
		accounts:     newSteamAccountManager(),
		accountBox:   newAccountBoxManager(),
		launcher:     newLauncherService(),
		onlinefix:    newOnlineFixService(cfg),
		resources:    newResourceBackend(),
		achievements: newAchievementManager(),
	}
	app.startWallpaperServer()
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

	// Clean up wallpaper videos left over from earlier selections and drop a
	// stale config entry if the file was removed externally.
	wallpaperCfg := a.config.Get()
	if wallpaperCfg.DynamicBgPath != "" {
		if _, err := os.Stat(wallpaperCfg.DynamicBgPath); err != nil {
			wallpaperCfg.DynamicBgPath = ""
			_ = a.config.Set(wallpaperCfg)
		}
	}
	a.removeStaleDynamicBackgrounds(wallpaperCfg.DynamicBgPath)

	// Re-apply the manifest source listener (manifest.lua) based on saved config.
	a.ensureManifestListener()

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
				"coverUrl":  a.coverURL(appid),
			})
		}
	}

	// Forward online launcher / patch logs and state changes to the frontend.
	a.wireLauncherEvents()
	a.wireOnlineFixEvents()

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

// CancelUnlock cancels every currently running unlock task. It is retained for
// backward compatibility; the per-task CancelUnlockTask should be preferred.
func (a *App) CancelUnlock() bool {
	cancelled := false
	for _, t := range unlockTasks.running() {
		unlockTasks.cancelTask(t.appid)
		cancelled = true
	}
	return cancelled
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
	IsListener bool       `json:"is_listener"` // true for the special 9.lua manifest listener entry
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
// Store API and caches the result locally. The lang parameter defaults to the app's configured language.
func (a *App) FetchGameName(appid string, lang string) string {
	if appid == "" {
		return ""
	}
	if lang == "" {
		// Use app's configured language as default
		appLang := resolveLanguage(a.config.Get().Language)
		lang = getSteamLanguage(appLang)
	}
	name := a.games.fetchGameName(appid, lang)
	if name == "" {
		name = fmt.Sprintf("AppID %s", appid)
	}
	return name
}

// FetchGameNameAuto returns the game name for the given AppID using the app's configured language.
// This is the preferred method for getting game names in the UI.
func (a *App) FetchGameNameAuto(appid string) string {
	if appid == "" {
		return ""
	}

	// Get app language and convert to Steam API language
	appLang := resolveLanguage(a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	name := a.games.fetchGameName(appid, steamLang)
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

// GetGameCoverURL returns a loopback HTTP URL that streams the locally cached
// cover for the AppID. Using an HTTP URL (instead of a base64 data URL) keeps
// the image payload out of the frontend JS heap; the WebView decodes and caches
// it in its own image cache. An empty string means no cover is cached yet.
func (a *App) GetGameCoverURL(appid string) string {
	return a.coverURL(appid)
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
	return coverDataURL(data)
}

// EnsureGameCover downloads the cover for the given appid (using multiple CDN
// nodes plus the Xiaoheihe domestic source) and returns a loopback HTTP URL
// that streams the cached file. An empty string means the cover could not be
// fetched. A base64 data URL is used only as a defensive fallback when the
// loopback streaming server is unavailable.
func (a *App) EnsureGameCover(appid string) string {
	appid = strings.TrimSpace(appid)
	if appid == "" {
		return ""
	}
	client := a.games.newHTTPClientWithTimeout(10 * time.Second)
	if localPath := a.games.ensureCover(client, appid); localPath != "" {
		if a.games.coverSub != nil {
			a.games.coverSub(appid, localPath)
		}
		if u := a.coverURL(appid); u != "" {
			return u
		}
		if data, err := os.ReadFile(localPath); err == nil {
			return coverDataURL(data)
		}
	}
	return ""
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
	oldLang := a.config.Get().Language
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	a.applyWindowEffect(cfg.WindowEffect)
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
	// Recreate tray with updated labels when language changes while tray is active.
	if a.tray != nil && oldLang != cfg.Language {
		a.destroyTray()
		_ = a.initTray()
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

// GetAppIconBytes returns the embedded app icon as raw bytes for the system tray.
func (a *App) GetAppIconBytes() []byte {
	if data, err := appIconFS.ReadFile("build/appicon.png"); err == nil {
		return data
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	paths := []string{
		filepath.Join(cwd, "build", "appicon.png"),
		filepath.Join(cwd, "..", "build", "appicon.png"),
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err == nil {
			return data
		}
	}
	return nil
}

// RegisterWindowCloseHandler attaches the close-button behaviour (hide to tray
// or quit) to the given window.
func (a *App) RegisterWindowCloseHandler(window application.Window) {
	window.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		cfg := a.config.Get()
		if cfg.TrayEnabled && cfg.CloseToTray {
			event.Cancel()
			window.Hide()
			return
		}
	})
}

// SetAutoStart enables or disables launching the app on system login.
func (a *App) SetAutoStart(enabled bool) error {
	if a.app == nil {
		return fmt.Errorf("application not initialised")
	}

	if enabled {
		if err := a.app.Autostart.Enable(); err != nil {
			return a.setWindowsAutoStart(true)
		}
	} else {
		if err := a.app.Autostart.Disable(); err != nil {
			return a.setWindowsAutoStart(false)
		}
	}
	cfg := a.config.Get()
	cfg.AutoStart = enabled
	return a.config.Set(cfg)
}

// GetAutoStartStatus returns whether the app is registered to start on login.
func (a *App) GetAutoStartStatus() bool {
	if a.app == nil {
		return false
	}
	enabled, err := a.app.Autostart.IsEnabled()
	if err != nil {
		enabled, _ = a.getWindowsAutoStart()
	}
	return enabled
}

func (a *App) setWindowsAutoStart(enabled bool) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()

	if enabled {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		return key.SetStringValue("FluentInstall", exe)
	}
	return key.DeleteValue("FluentInstall")
}

func (a *App) getWindowsAutoStart() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false, err
	}
	defer key.Close()

	_, _, err = key.GetStringValue("FluentInstall")
	return err == nil, nil
}

// SetTrayEnabled creates or destroys the system tray icon.
func (a *App) SetTrayEnabled(enabled bool) error {
	cfg := a.config.Get()
	cfg.TrayEnabled = enabled
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}

	if enabled {
		return a.initTray()
	}
	a.destroyTray()
	return nil
}

// SetCloseToTray updates whether the close button hides the window to tray.
func (a *App) SetCloseToTray(enabled bool) error {
	cfg := a.config.Get()
	cfg.CloseToTray = enabled
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
	return nil
}

// initTray creates the system tray icon and context menu.
func (a *App) initTray() error {
	if a.app == nil {
		return fmt.Errorf("application not initialised")
	}
	if a.tray != nil {
		return nil
	}

	labels := a.trayLabels(resolveLanguage(a.config.Get().Language))

	tray := a.app.SystemTray.New()
	if icon := a.GetAppIconBytes(); icon != nil {
		tray.SetIcon(icon)
	}
	tray.SetTooltip("FluentInstall")

	menu := a.app.NewMenu()
	menu.Add(labels.showMain).OnClick(func(ctx *application.Context) {
		a.RestoreMainWindow()
	})
	menu.AddSeparator()
	menu.Add(labels.docs).OnClick(func(ctx *application.Context) {
		a.app.Browser.OpenURL("https://zhouchentao666.github.io/Fluent-Install/")
	})
	menu.Add(labels.qqChannel).OnClick(func(ctx *application.Context) {
		a.app.Browser.OpenURL("https://pd.qq.com/s/fg1vd0v17")
	})
	menu.Add(labels.telegram).OnClick(func(ctx *application.Context) {
		a.app.Browser.OpenURL("https://t.me/+vTrqXKpRJE9kNmVl")
	})
	menu.Add(labels.donate).OnClick(func(ctx *application.Context) {
		a.app.Browser.OpenURL("https://zhouchentao666.github.io/Fluent-Install/donate")
	})
	menu.AddSeparator()
	menu.Add(labels.exit).OnClick(func(ctx *application.Context) {
		a.app.Quit()
	})
	tray.SetMenu(menu)

	tray.OnDoubleClick(func() {
		a.RestoreMainWindow()
	})

	tray.Run()
	a.tray = tray
	return nil
}

type trayMenuLabels struct {
	showMain  string
	docs      string
	qqChannel string
	telegram  string
	donate    string
	exit      string
}

func (a *App) trayLabels(lang string) trayMenuLabels {
	switch lang {
	case "en_US":
		return trayMenuLabels{
			showMain:  "Show main window",
			docs:      "Documentation",
			qqChannel: "QQ Channel",
			telegram:  "Telegram Group",
			donate:    "Donate",
			exit:      "Exit",
		}
	case "zh_TW":
		return trayMenuLabels{
			showMain:  "顯示主界面",
			docs:      "文檔",
			qqChannel: "QQ 頻道",
			telegram:  "TG 群組",
			donate:    "捐贈",
			exit:      "退出",
		}
	default:
		return trayMenuLabels{
			showMain:  "显示主界面",
			docs:      "文档",
			qqChannel: "QQ 频道",
			telegram:  "TG 群组",
			donate:    "捐赠",
			exit:      "退出",
		}
	}
}

// destroyTray removes the system tray icon.
func (a *App) destroyTray() {
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}