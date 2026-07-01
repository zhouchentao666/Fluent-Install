package main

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
	WindowEffect           string  `json:"window_effect"`             // none, acrylic, custom
	FontSize               string  `json:"font_size"`                 // small, medium, large
	CustomBgPath           string  `json:"custom_bg_path"`            // local path to custom background image
	CustomBgOverlayOpacity float64 `json:"custom_bg_overlay_opacity"` // 0.0 - 1.0
	CustomBgBlur           float64 `json:"custom_bg_blur"`            // blur radius in pixels
	ForceUnlockerType      string  `json:"force_unlocker_type"`       // auto, opensteamtools, steamtools, greenluma
	Language               string  `json:"language"`                  // system, zh_CN, en_US, zh_TW
}

// DefaultConfig returns the default application configuration.
func DefaultConfig() AppConfig {
	return AppConfig{
		Theme:                  "light",
		AccentColor:            "blue",
		WindowEffect:           "acrylic",
		FontSize:               "medium",
		CustomBgPath:           "",
		CustomBgOverlayOpacity: 0.4,
		CustomBgBlur:           0,
		ForceUnlockerType:      "auto",
		Language:               "system",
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
	all["force_unlocker_type"] = cm.config.ForceUnlockerType
	all["language"] = cm.config.Language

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
	if cfg.ForceUnlockerType == "" {
		cfg.ForceUnlockerType = def.ForceUnlockerType
	}
	if cfg.Language == "" {
		cfg.Language = def.Language
	}
	return cfg
}
