package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// HideToTray hides the main window. Used when "close to tray" is enabled so
// the close button (or native close) minimises to the system tray instead of
// quitting the application.
func (a *App) HideToTray() {
	if a.app == nil {
		return
	}
	if w := a.primaryWindow(); w != nil {
		w.Hide()
	}
}

// RegisterFileDropHandler installs the OS file-drop handler on the given window.
// When the user drags files from the OS onto the window, Wails delivers their
// paths through the WindowFilesDropped event (the frontend element must carry
// the `data-file-drop-target` attribute and EnableFileDrop must be true).
func (a *App) RegisterFileDropHandler(window application.Window) {
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
		if event.Context() == nil {
			return
		}
		files := event.Context().DroppedFiles()
		if len(files) == 0 {
			return
		}
		go a.handleDroppedFiles(files)
	})
}

// steamAppIDRegex matches Steam store/community links and the steam:// protocol.
var steamAppIDRegex = regexp.MustCompile(`(?:store\.steampowered\.com/app/|steamcommunity\.com/app/|steam://(?:run|app|store)/)(\d+)`)

// bareAppIDRegex matches a standalone numeric AppID (>= 4 digits).
var bareAppIDRegex = regexp.MustCompile(`^\d{4,}$`)

// extractAppIDFromText pulls an AppID out of a Steam link or bare digits.
func extractAppIDFromText(text string) string {
	if m := steamAppIDRegex.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	if s := strings.TrimSpace(text); s != "" && bareAppIDRegex.MatchString(s) {
		return s
	}
	return ""
}

// importTargetDir returns the folder a kernel uses for lua/manifest files.
func importTargetDir(steamPath, kernel string) string {
	switch kernel {
	case "opensteamtools":
		return stLuaDir(steamPath, "opensteamtools")
	case "greenluma":
		return filepath.Join(steamPath, "AppList")
	default:
		return filepath.Join(steamPath, "config", "stplug-in")
	}
}

// kernelLabel returns a human readable name for a kernel folder.
func kernelLabel(kernel string) string {
	switch kernel {
	case "opensteamtools":
		return "OpenSteamTools"
	case "greenluma":
		return "GreenLuma"
	default:
		return "SteamTools"
	}
}

// handleDroppedFiles processes OS file drops:
//   - .lua / .manifest files are copied into the active kernel's folder.
//   - .url / link files have their AppID extracted and a search is opened.
func (a *App) handleDroppedFiles(files []string) {
	// tickets.txt belongs to the plaintext authorization flow: hand it to the
	// frontend so it can preview/import it, instead of the lua/manifest copy path.
	var ticketDrops []string
	remaining := make([]string, 0, len(files))
	for _, src := range files {
		if strings.EqualFold(filepath.Base(src), "tickets.txt") {
			ticketDrops = append(ticketDrops, src)
			continue
		}
		remaining = append(remaining, src)
	}
	if len(ticketDrops) > 0 {
		if a.app != nil {
			a.app.Event.Emit("denuvo:tickets-dropped", ticketDrops[0])
		}
		if len(remaining) == 0 {
			return
		}
		files = remaining
	}

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		a.emitDropToast("error", "未找到 Steam 目录，无法导入文件")
		return
	}

	kernel := a.games.resolveUnlockerTypeForUnlock(steamPath)

	var copied []string
	var copyErrors []string
	var appids []string

	for _, src := range files {
		ext := strings.ToLower(filepath.Ext(src))
		switch ext {
		case ".lua", ".manifest":
			destDir := importTargetDir(steamPath, kernel)
			if err := os.MkdirAll(destDir, 0755); err != nil {
				copyErrors = append(copyErrors, filepath.Base(src)+": "+err.Error())
				continue
			}
			dest := filepath.Join(destDir, filepath.Base(src))
			if err := copyFile(src, dest); err != nil {
				copyErrors = append(copyErrors, filepath.Base(src)+": "+err.Error())
				continue
			}
			copied = append(copied, filepath.Base(src))
		case ".url":
			if data, err := os.ReadFile(src); err == nil {
				if id := extractAppIDFromText(string(data)); id != "" {
					appids = append(appids, id)
				}
			}
		default:
			// Fallback: try to extract an AppID from the file name (e.g. a
			// shortcut whose name embeds a Steam link).
			if id := extractAppIDFromText(filepath.Base(src)); id != "" {
				appids = append(appids, id)
			}
		}
	}

	if len(copied) > 0 {
		msg := "已复制 " + strings.Join(copied, "、") + " 到 " + kernelLabel(kernel)
		if len(copyErrors) > 0 {
			msg += "（失败：" + strings.Join(copyErrors, "；") + "）"
		}
		a.emitDropToast("success", msg)
	}
	for _, id := range appids {
		a.app.Event.Emit("open-search-appid", id)
	}
	if len(copied) == 0 && len(appids) == 0 {
		if len(copyErrors) > 0 {
			a.emitDropToast("error", strings.Join(copyErrors, "；"))
		} else {
			a.emitDropToast("info", "未识别的内容，仅支持 .lua / .manifest 文件或 Steam 链接 / AppID")
		}
	}
}

// emitDropToast sends a transient notification to the frontend.
func (a *App) emitDropToast(kind, message string) {
	if a.app == nil {
		return
	}
	a.app.Event.Emit("drop-toast", map[string]string{
		"type":    kind,
		"message": message,
	})
}
