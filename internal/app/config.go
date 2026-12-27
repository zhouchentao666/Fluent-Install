package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// AppConfig holds user-editable application settings.
type AppConfig struct {
	Theme                  string  `json:"theme"`                     // light, dark, auto
	AccentColor            string  `json:"accent_color"`              // black, blue, purple, green, orange, red, pink
	WindowEffect           string  `json:"window_effect"`             // none, acrylic, mica, custom, dynamic
	FontSize               string  `json:"font_size"`                 // small, medium, large
	CustomBgPath           string  `json:"custom_bg_path"`            // local path to custom background image
	CustomBgOverlayOpacity float64 `json:"custom_bg_overlay_opacity"` // 0.0 - 1.0
	CustomBgBlur           float64 `json:"custom_bg_blur"`            // blur radius in pixels

	// Dynamic wallpaper (video background) settings.
	DynamicBgPath           string            `json:"dynamic_bg_path"`            // local path to dynamic wallpaper video
	DynamicBgOverlayOpacity float64           `json:"dynamic_bg_overlay_opacity"` // 0.0 - 1.0
	DynamicBgBlur           float64           `json:"dynamic_bg_blur"`            // blur radius in pixels
	DynamicBgMuted          bool              `json:"dynamic_bg_muted"`           // mute the wallpaper audio
	DynamicBgVolume         float64           `json:"dynamic_bg_volume"`          // 0.0 - 1.0
	ForceUnlockerType       string            `json:"force_unlocker_type"`        // auto, opensteamtools, steamtools, greenluma
	Language                string            `json:"language"`                   // system, zh_CN, en_US, zh_TW
	AccountNotes            map[string]string `json:"account_notes"`              // account_name -> note
	AccountUnlockMode       map[string]bool   `json:"account_unlock_mode"`        // account_name -> load unlocker on restart
	AutoStart               bool              `json:"auto_start"`                 // launch on system login
	TrayEnabled             bool              `json:"tray_enabled"`               // show system tray icon
	CloseToTray             bool              `json:"close_to_tray"`              // hide to tray on close button
	AutoCheckUpdate         bool              `json:"auto_check_update"`          // automatically check for updates on startup

	// Version-mode settings (only meaningful for SteamTools / OpenSteamTools).
	StFixed         bool `json:"st_fixed"`          // new ST/OST files default to fixed version
	StFixedManifest bool `json:"st_fixed_manifest"` // auto-repair missing manifests when toggling to fixed version

	// OST kernel version installed from the cloud ("" = never cloud-installed).
	OstInstalledVersion string `json:"ost_installed_version"`

	// OST custom kernel repository ("owner/repo", "" = default pvzcxw/OpenSteamTool-plus).
	OstKernelRepo string `json:"ost_kernel_repo"`

	// Manifest source management.
	ManifestSource  string   `json:"manifest_source"`  // selected manifest source id
	ManifestSources []string `json:"manifest_sources"` // user-added custom manifest sources

	// Manifest source listener (writes/removes the special 9.lua file).
	ManifestListener bool `json:"manifest_listener"` // 清单源监听 (manifest.lua) enabled

	// Manifest monitor: tail Steam's content_log.txt and auto-download the
	// manifests the kernel requests into depotcache.
	ManifestMonitor bool `json:"manifest_monitor"` // 清单监听 (content_log.txt) enabled

	// Manifest source update mode: "auto" (24 hours), "never"
	ManifestSourceUpdateMode string `json:"manifest_source_update_mode"`

	// Sidebar items configuration.
	SidebarItems []SidebarItemConfig `json:"sidebar_items"` // 侧栏项目配置

	// Startup page configuration.
	StartupPage string `json:"startup_page"` // 启动后打开的页面: home, search

	// OnlineFix patch source proxy (empty = follow system proxy).
	OnlineProxy string `json:"online_proxy"` // e.g. http://127.0.0.1:7890
}

// SidebarItemConfig represents a single sidebar item configuration.
type SidebarItemConfig struct {
	ID      string `json:"id"`      // 项目ID
	Visible bool   `json:"visible"` // 是否显示
	Order   int    `json:"order"`   // 排序顺序
}

// DefaultConfig returns the default application configuration.
func DefaultConfig() AppConfig {
	return AppConfig{
		Theme:                   "auto",
		AccentColor:             "blue",
		WindowEffect:            "acrylic",
		FontSize:                "medium",
		CustomBgPath:            "",
		CustomBgOverlayOpacity:  0.4,
		CustomBgBlur:            0,
		DynamicBgPath:           "",
		DynamicBgOverlayOpacity: 0.4,
		DynamicBgBlur:           0,
		DynamicBgMuted:          true,
		DynamicBgVolume:         0.5,
		ForceUnlockerType:       "auto",
		Language:                "system",
		AccountNotes:            make(map[string]string),
		AccountUnlockMode:       make(map[string]bool),
		AutoStart:               false,
		TrayEnabled:             true,
		CloseToTray:             false,
		AutoCheckUpdate:         true,

		StFixed:                  false,
		StFixedManifest:          true,
		ManifestSource:           "",
		ManifestSources:          []string{},
		ManifestListener:         false,
		ManifestSourceUpdateMode: "auto",

		SidebarItems: []SidebarItemConfig{
			{ID: "launcher", Visible: true, Order: 0},
			{ID: "resources", Visible: true, Order: 1},
			{ID: "cloudsave", Visible: true, Order: 2},
			{ID: "drm", Visible: true, Order: 3},
			{ID: "achievements", Visible: true, Order: 4},
			{ID: "steamless", Visible: true, Order: 5},
			{ID: "uplay", Visible: true, Order: 6},
			{ID: "extract", Visible: true, Order: 7},
			{ID: "manifestmon", Visible: true, Order: 8},
			{ID: "donate", Visible: true, Order: 9},
		},

		StartupPage: "home",
	}
}

// configManager provides thread-safe access to the application config file.
type configManager struct {
	mu     sync.RWMutex
	config AppConfig
	path   string
}

func newConfigManager() *configManager {
	cm := &configManager{
		config: DefaultConfig(),
		path:   configFilePath(),
	}
	cm.load()
	return cm
}

func configFilePath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "config.json")
}

// load reads the config from disk, falling back to defaults on error.
func (cm *configManager) load() {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if cm.path == "" {
		return
	}
	data, err := os.ReadFile(cm.path)
	if err != nil {
		return
	}
	var loaded AppConfig
	if err := json.Unmarshal(data, &loaded); err != nil {
		return
	}
	// Booleans default to false when absent; for fields that should default to
	// true (e.g. auto_check_update) detect key presence via a raw map.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err == nil {
		if _, ok := raw["auto_check_update"]; !ok {
			loaded.AutoCheckUpdate = true
		}
		if _, ok := raw["dynamic_bg_muted"]; !ok {
			loaded.DynamicBgMuted = true
		}
		if _, ok := raw["dynamic_bg_volume"]; !ok {
			loaded.DynamicBgVolume = 0.5
		}
		if _, ok := raw["dynamic_bg_overlay_opacity"]; !ok {
			loaded.DynamicBgOverlayOpacity = 0.4
		}
	}
	cm.config = mergeWithDefaults(loaded)
}

// save persists the current config to disk, preserving unknown fields.
func (cm *configManager) save() error {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	if cm.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(cm.path), 0755); err != nil {
		return err
	}

	// Read existing file to keep unrelated fields (e.g. Custom_Steam_Path).
	all := make(map[string]interface{})
	if data, err := os.ReadFile(cm.path); err == nil {
		_ = json.Unmarshal(data, &all)
	}

	// Merge current AppConfig fields.
	all["theme"] = cm.config.Theme
	all["accent_color"] = cm.config.AccentColor
	all["window_effect"] = cm.config.WindowEffect
	all["font_size"] = cm.config.FontSize
	all["custom_bg_path"] = cm.config.CustomBgPath
	all["custom_bg_overlay_opacity"] = cm.config.CustomBgOverlayOpacity
	all["custom_bg_blur"] = cm.config.CustomBgBlur
	all["dynamic_bg_path"] = cm.config.DynamicBgPath
	all["dynamic_bg_overlay_opacity"] = cm.config.DynamicBgOverlayOpacity
	all["dynamic_bg_blur"] = cm.config.DynamicBgBlur
	all["dynamic_bg_muted"] = cm.config.DynamicBgMuted
	all["dynamic_bg_volume"] = cm.config.DynamicBgVolume
	all["force_unlocker_type"] = cm.config.ForceUnlockerType
	all["language"] = cm.config.Language
	all["account_notes"] = cm.config.AccountNotes
	all["account_unlock_mode"] = cm.config.AccountUnlockMode
	all["auto_start"] = cm.config.AutoStart
	all["tray_enabled"] = cm.config.TrayEnabled
	all["close_to_tray"] = cm.config.CloseToTray
	all["auto_check_update"] = cm.config.AutoCheckUpdate
	all["st_fixed"] = cm.config.StFixed
	all["st_fixed_manifest"] = cm.config.StFixedManifest
	all["ost_installed_version"] = cm.config.OstInstalledVersion
	all["ost_kernel_repo"] = cm.config.OstKernelRepo
	all["manifest_source"] = cm.config.ManifestSource
	all["manifest_sources"] = cm.config.ManifestSources
	all["manifest_listener"] = cm.config.ManifestListener
	all["manifest_monitor"] = cm.config.ManifestMonitor
	all["manifest_source_update_mode"] = cm.config.ManifestSourceUpdateMode
	all["sidebar_items"] = cm.config.SidebarItems
	all["startup_page"] = cm.config.StartupPage
	all["online_proxy"] = cm.config.OnlineProxy

	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cm.path, data, 0644)
}

// Get returns a copy of the current configuration.
func (cm *configManager) Get() AppConfig {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.config
}

// Set updates the current configuration and persists it.
func (cm *configManager) Set(config AppConfig) error {
	cm.mu.Lock()
	cm.config = config
	cm.mu.Unlock()
	return cm.save()
}

// GetAccountNote returns the note for the given account, if any.
func (cm *configManager) GetAccountNote(accountName string) string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	if cm.config.AccountNotes == nil {
		return ""
	}
	return cm.config.AccountNotes[accountName]
}

// SetAccountNote sets the note for the given account and persists it.
func (cm *configManager) SetAccountNote(accountName, note string) error {
	cm.mu.Lock()
	if cm.config.AccountNotes == nil {
		cm.config.AccountNotes = make(map[string]string)
	}
	cm.config.AccountNotes[accountName] = note
	cm.mu.Unlock()
	return cm.save()
}

// GetAccountNotes returns a copy of all account notes.
func (cm *configManager) GetAccountNotes() map[string]string {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	out := make(map[string]string, len(cm.config.AccountNotes))
	for k, v := range cm.config.AccountNotes {
		out[k] = v
	}
	return out
}

// GetAccountUnlockMode returns whether the unlocker should be loaded for the
// given account on restart. Defaults to true when unset.
func (cm *configManager) GetAccountUnlockMode(accountName string) bool {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	if cm.config.AccountUnlockMode == nil {
		return true
	}
	return cm.config.AccountUnlockMode[accountName]
}

// SetAccountUnlockMode enables or disables unlocker loading for the given
// account and persists it.
func (cm *configManager) SetAccountUnlockMode(accountName string, enabled bool) error {
	cm.mu.Lock()
	if cm.config.AccountUnlockMode == nil {
		cm.config.AccountUnlockMode = make(map[string]bool)
	}
	cm.config.AccountUnlockMode[accountName] = enabled
	cm.mu.Unlock()
	return cm.save()
}

// GetAccountUnlockModes returns a copy of all account unlock mode preferences.
func (cm *configManager) GetAccountUnlockModes() map[string]bool {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	out := make(map[string]bool, len(cm.config.AccountUnlockMode))
	for k, v := range cm.config.AccountUnlockMode {
		out[k] = v
	}
	return out
}

// mergeWithDefaults fills missing config values with defaults.
func mergeWithDefaults(cfg AppConfig) AppConfig {
	def := DefaultConfig()
	if cfg.Theme == "" {
		cfg.Theme = def.Theme
	}
	if cfg.AccentColor == "" {
		cfg.AccentColor = def.AccentColor
	}
	if cfg.WindowEffect == "" {
		cfg.WindowEffect = def.WindowEffect
	}
	if cfg.FontSize == "" {
		cfg.FontSize = def.FontSize
	}
	if cfg.CustomBgOverlayOpacity == 0 && cfg.CustomBgPath == "" && cfg.CustomBgBlur == 0 {
		cfg.CustomBgOverlayOpacity = def.CustomBgOverlayOpacity
	}
	if cfg.DynamicBgOverlayOpacity == 0 && cfg.DynamicBgPath == "" && cfg.DynamicBgBlur == 0 {
		cfg.DynamicBgOverlayOpacity = def.DynamicBgOverlayOpacity
	}
	if cfg.DynamicBgVolume == 0 && cfg.DynamicBgPath == "" {
		cfg.DynamicBgVolume = def.DynamicBgVolume
	}
	if cfg.ForceUnlockerType == "" {
		cfg.ForceUnlockerType = def.ForceUnlockerType
	}
	if cfg.Language == "" {
		cfg.Language = def.Language
	}
	if cfg.AccountNotes == nil {
		cfg.AccountNotes = make(map[string]string)
	}
	if cfg.AccountUnlockMode == nil {
		cfg.AccountUnlockMode = make(map[string]bool)
	}
	if cfg.ManifestSources == nil {
		cfg.ManifestSources = []string{}
	}
	if len(cfg.SidebarItems) == 0 {
		cfg.SidebarItems = def.SidebarItems
	} else {
		// 旧配置可能缺少后来新增的侧栏项目（如 achievements），补齐并追加到末尾。
		present := make(map[string]bool, len(cfg.SidebarItems))
		maxOrder := -1
		for _, item := range cfg.SidebarItems {
			present[item.ID] = true
			if item.Order > maxOrder {
				maxOrder = item.Order
			}
		}
		for _, item := range def.SidebarItems {
			if present[item.ID] {
				continue
			}
			maxOrder++
			item.Order = maxOrder
			cfg.SidebarItems = append(cfg.SidebarItems, item)
		}
	}
	return cfg
}
