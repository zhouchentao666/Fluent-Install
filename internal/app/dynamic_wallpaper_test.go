package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVideoMIME(t *testing.T) {
	cases := map[string]string{
		".mp4":     "video/mp4",
		".webm":    "video/webm",
		".ogv":     "video/ogg",
		".mov":     "video/quicktime",
		".m4v":     "video/x-m4v",
		".unknown": "video/mp4",
	}
	for ext, want := range cases {
		if got := videoMIME(ext); got != want {
			t.Fatalf("videoMIME(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestServeDynamicWallpaperRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wallpaper.mp4")
	content := []byte("0123456789abcdef")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	cfg := &configManager{config: DefaultConfig()}
	cfg.config.DynamicBgPath = path
	a := &App{
		config:    cfg,
		wallpaper: &wallpaperServer{token: "test-token"},
	}

	req := httptest.NewRequest(http.MethodGet, "/wallpaper?token=test-token", nil)
	req.Header.Set("Range", "bytes=4-7")
	rec := httptest.NewRecorder()
	a.serveDynamicWallpaper(rec, req)

	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusPartialContent)
	}
	if got := rec.Body.String(); got != "4567" {
		t.Fatalf("body = %q, want %q", got, "4567")
	}
	if got := rec.Header().Get("Content-Type"); got != "video/mp4" {
		t.Fatalf("Content-Type = %q, want video/mp4", got)
	}
}

func TestServeDynamicWallpaperRejectsBadToken(t *testing.T) {
	cfg := &configManager{config: DefaultConfig()}
	cfg.config.DynamicBgPath = filepath.Join(t.TempDir(), "wallpaper.mp4")
	a := &App{
		config:    cfg,
		wallpaper: &wallpaperServer{token: "test-token"},
	}

	req := httptest.NewRequest(http.MethodGet, "/wallpaper?token=wrong", nil)
	rec := httptest.NewRecorder()
	a.serveDynamicWallpaper(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
