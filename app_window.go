package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows/registry"
)

// backdropTypeForEffect maps a window effect name to the OS DWM backdrop type.
func backdropTypeForEffect(effect string) application.BackdropType {
	switch effect {
	case "mica":
		return application.Mica
	case "acrylic":
		return application.Acrylic
	default:
		// "none" / "custom": no OS material; the frontend handles the look.
		return application.None
	}
}

// applyWindowEffect changes the window backdrop material and background colour
// at runtime so the effect can be switched without restarting the app.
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

	// Switch the OS backdrop material (Mica / Acrylic / none).
	applyBackdrop(window, backdropTypeForEffect(effect))

	switch effect {
	case "none":
		// Opaque solid colour hides any blur. Match the frontend's light/dark
		// grey main background so the window looks like a normal app.
		if isDark {
			window.SetBackgroundColour(application.NewRGBA(26, 26, 26, 255))
		} else {
			window.SetBackgroundColour(application.NewRGBA(242, 242, 242, 255))
		}
	default:
		// Mica / Acrylic / custom all need a fully transparent background so the
		// OS material (or the frontend custom background) shows through.
		window.SetBackgroundColour(application.NewRGBA(0, 0, 0, 0))
	}
}

// applyBackdrop switches the window's DWM backdrop material at runtime using the
// same logic Wails applies at window creation.
func applyBackdrop(window application.Window, backdrop application.BackdropType) {
	hwnd := uintptr(window.NativeWindow())
	if !w32.SupportsBackdropTypes() {
		// Fallback for systems without DWM backdrop support: classic blur.
		var accent = w32.ACCENT_POLICY{
			AccentState: w32.ACCENT_ENABLE_BLURBEHIND,
		}
		var data w32.WINDOWCOMPOSITIONATTRIBDATA
		data.Attrib = w32.WCA_ACCENT_POLICY
		data.PvData = w32.PVOID(&accent)
		data.CbData = unsafe.Sizeof(accent)
		w32.SetWindowCompositionAttribute(w32.HWND(hwnd), &data)
		return
	}
	w32.EnableTranslucency(hwnd, uint32(backdrop))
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
