package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// dynamicWallpaperPrefix is the file-name prefix used for stored wallpaper
// videos. Each selection gets a unique name so an in-use file is never
// overwritten while the WebView is still streaming it.
const dynamicWallpaperPrefix = "dynamic_bg_"

// wallpaperServer is a loopback-only HTTP server that streams the dynamic
// wallpaper video. The Wails asset server buffers whole responses in memory on
// Windows, which is unsuitable for large videos; a real HTTP server streams the
// file and supports the range requests the <video> element needs for looping.
type wallpaperServer struct {
	httpServer *http.Server
	baseURL    string
	token      string
}

// startWallpaperServer binds the streaming server to a random loopback port.
func (a *App) startWallpaperServer() {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return
	}

	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		_ = listener.Close()
		return
	}

	ws := &wallpaperServer{
		baseURL: "http://" + listener.Addr().String(),
		token:   hex.EncodeToString(tokenBytes),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/wallpaper", a.serveDynamicWallpaper)
	mux.HandleFunc("/cover", a.serveCover)
	ws.httpServer = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	a.wallpaper = ws

	go func() {
		_ = ws.httpServer.Serve(listener)
	}()
}

// stopWallpaperServer shuts the streaming server down on application exit.
func (a *App) stopWallpaperServer() {
	if a.wallpaper != nil && a.wallpaper.httpServer != nil {
		_ = a.wallpaper.httpServer.Close()
	}
}

// SelectDynamicBackground opens a file dialog for the user to pick a video,
// copies it into the application config directory, updates the config and
// returns the URL used to play it.
func (a *App) SelectDynamicBackground() string {
	if a.app == nil {
		return ""
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择动态壁纸视频",
		CanChooseFiles: true,
		Filters: []application.FileFilter{
			{DisplayName: "视频文件", Pattern: "*.mp4;*.webm;*.m4v;*.ogv;*.ogg;*.mov"},
		},
	}).PromptForSingleSelection()
	if err != nil || selection == "" {
		return ""
	}

	src, err := os.Open(selection)
	if err != nil {
		return ""
	}
	defer src.Close()

	ext := strings.ToLower(filepath.Ext(selection))
	if ext == "" {
		ext = ".mp4"
	}
	destPath := filepath.Join(a.dynamicBackgroundDir(), fmt.Sprintf("%s%d%s", dynamicWallpaperPrefix, time.Now().UnixNano(), ext))
	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return ""
	}

	dst, err := os.Create(destPath)
	if err != nil {
		return ""
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		_ = os.Remove(destPath)
		return ""
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(destPath)
		return ""
	}

	// Drop previously stored wallpapers. A file still in use by the WebView may
	// refuse deletion on Windows; it is cleaned up on the next selection.
	a.removeStaleDynamicBackgrounds(destPath)

	cfg := a.config.Get()
	cfg.DynamicBgPath = destPath
	_ = a.config.Set(cfg)
	a.app.Event.Emit("config:changed", cfg)

	return a.dynamicWallpaperURL(destPath)
}

// RemoveDynamicBackground clears the configured dynamic wallpaper and deletes
// the stored video file.
func (a *App) RemoveDynamicBackground() {
	cfg := a.config.Get()
	a.removeStaleDynamicBackgrounds("")
	cfg.DynamicBgPath = ""
	_ = a.config.Set(cfg)
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
}

// GetDynamicBackgroundURL returns a cache-busted URL for the configured
// dynamic wallpaper video, or an empty string when none is configured.
func (a *App) GetDynamicBackgroundURL() string {
	cfg := a.config.Get()
	if cfg.DynamicBgPath == "" {
		return ""
	}
	if _, err := os.Stat(cfg.DynamicBgPath); err != nil {
		return ""
	}
	return a.dynamicWallpaperURL(cfg.DynamicBgPath)
}

// serveDynamicWallpaper streams the configured video with range support.
func (a *App) serveDynamicWallpaper(w http.ResponseWriter, r *http.Request) {
	if a.wallpaper == nil || r.URL.Path != "/wallpaper" || r.URL.Query().Get("token") != a.wallpaper.token {
		http.NotFound(w, r)
		return
	}
	cfg := a.config.Get()
	if cfg.DynamicBgPath == "" {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(cfg.DynamicBgPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", videoMIME(filepath.Ext(cfg.DynamicBgPath)))
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// serveCover streams a locally cached cover image. Serving covers through the
// loopback HTTP server (instead of base64 data URLs) keeps the image payload
// out of the frontend JS heap entirely: the WebView fetches and decodes it in
// its own image cache, which can be evicted under memory pressure.
func (a *App) serveCover(w http.ResponseWriter, r *http.Request) {
	if a.wallpaper == nil || r.URL.Query().Get("token") != a.wallpaper.token {
		http.NotFound(w, r)
		return
	}
	path := a.games.getGameCoverPath(r.URL.Query().Get("appid"))
	if path == "" {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	// The cache-busting v= query parameter guarantees a fresh URL whenever the
	// cover is re-downloaded, so a long max-age is safe here.
	w.Header().Set("Cache-Control", "public, max-age=2592000")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// coverURL returns a cache-busted loopback URL for the locally cached cover of
// the given AppID, or an empty string when no cover is cached.
func (a *App) coverURL(appid string) string {
	if a.wallpaper == nil {
		return ""
	}
	path := a.games.getGameCoverPath(appid)
	if path == "" {
		return ""
	}
	version := int64(0)
	if info, err := os.Stat(path); err == nil {
		version = info.ModTime().UnixNano()
	}
	return fmt.Sprintf("%s/cover?appid=%s&token=%s&v=%d",
		a.wallpaper.baseURL, url.QueryEscape(appid), a.wallpaper.token, version)
}

// dynamicBackgroundDir returns the directory used to store wallpaper videos.
func (a *App) dynamicBackgroundDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "backgrounds")
}

// removeStaleDynamicBackgrounds deletes stored wallpaper videos, keeping the
// file at keepPath when it is non-empty.
func (a *App) removeStaleDynamicBackgrounds(keepPath string) {
	dir := a.dynamicBackgroundDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), dynamicWallpaperPrefix) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if keepPath != "" && strings.EqualFold(path, keepPath) {
			continue
		}
		_ = os.Remove(path)
	}
}

// dynamicWallpaperURL builds a cache-busted streaming URL for the given file.
func (a *App) dynamicWallpaperURL(path string) string {
	if a.wallpaper == nil {
		return ""
	}
	version := int64(0)
	if info, err := os.Stat(path); err == nil {
		version = info.ModTime().UnixNano()
	}
	return fmt.Sprintf("%s/wallpaper?token=%s&v=%d", a.wallpaper.baseURL, a.wallpaper.token, version)
}

// videoMIME maps a video file extension to a MIME type.
func videoMIME(ext string) string {
	switch strings.ToLower(ext) {
	case ".webm":
		return "video/webm"
	case ".ogv", ".ogg":
		return "video/ogg"
	case ".m4v":
		return "video/x-m4v"
	case ".mov":
		return "video/quicktime"
	default:
		return "video/mp4"
	}
}