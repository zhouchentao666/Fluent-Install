package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows/registry"
)

// applyWindowEffect changes the window backdrop type at runtime.
// Because Wails does not expose runtime backdrop switching, we simulate the
// effect by changing the background colour seen through transparent pixels.
func (a *App) applyWindowEffect(effect string) {
	if a.app == nil {
		return
	}
	window := a.app.Window.Current()
	if window == nil {
		return
	}

	cfg := a.config.Get()
	isDark := cfg.Theme == "dark" || (cfg.Theme == "auto" && isSystemDark())

	switch effect {
	case "none":
		// Opaque solid colour hides the acrylic blur. Match the frontend's
		// light/dark grey main background so the window looks like a normal app.
		if isDark {
			window.SetBackgroundColour(application.NewRGBA(26, 26, 26, 255))
		} else {
			window.SetBackgroundColour(application.NewRGBA(242, 242, 242, 255))
		}
	case "custom":
		// Fully transparent so the frontend custom background shows through.
		window.SetBackgroundColour(application.NewRGBA(0, 0, 0, 0))
	default:
		// Acrylic relies on the OS acrylic material; use a fully transparent
		// background so the OS-provided light/dark acrylic shows through.
		window.SetBackgroundColour(application.NewRGBA(0, 0, 0, 0))
	}
}

// SelectCustomBackground opens a file dialog for the user to pick a background image,
// copies it into the application config directory, updates the config, and returns
// a base64 data URL for immediate preview.
func (a *App) SelectCustomBackground() string {
	if a.app == nil {
		return ""
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择自定义背景图片",
		CanChooseFiles: true,
		Filters: []application.FileFilter{
			{DisplayName: "图片文件", Pattern: "*.png;*.jpg;*.jpeg;*.webp;*.bmp"},
		},
	}).PromptForSingleSelection()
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
	a.app.Event.Emit("config:changed", cfg)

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

// ApplyWindowEffect re-applies the current window effect. Called by the
// frontend when the system theme changes while the app is in "auto" mode.
func (a *App) ApplyWindowEffect() {
	if a.app == nil {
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
