package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// --- Version toggle (comment / uncomment setManifestid) ---

// activeSetManifestRegex matches an enabled (fixed-version) setManifestid line.
var activeSetManifestRegex = regexp.MustCompile(`(?m)^(\s*)setManifestid\s*\(`)

// commentedSetManifestRegex matches a commented-out (auto-update) setManifestid line.
var commentedSetManifestRegex = regexp.MustCompile(`(?m)^(\s*)--\s*setManifestid\s*\(`)

// manifestIDRegex extracts the depot id and manifest id from a setManifestid line.
var manifestIDRegex = regexp.MustCompile(`setManifestid\(\s*(\d+)\s*,\s*"([\w]+)"\s*\)`)

// ToggleResult reports the outcome of a version-mode toggle.
type ToggleResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Mode    string `json:"mode"` // new mode: "auto" or "fixed"
}

// luaDirForSource returns the lua directory for a given source type.
func luaDirForSource(steamPath, sourceType string) string {
	if sourceType == "ost" {
		return stLuaDir(steamPath, "opensteamtools")
	}
	return filepath.Join(steamPath, "config", "stplug-in")
}

// ToggleSTVersion switches a SteamTools / OpenSteamTools game between
// auto-update and fixed-version mode. Fixed version means the setManifestid
// lines are active (uncommented); auto-update means they are commented out.
// This mirrors the reference behaviour of controlling physical manifest
// existence via (un)commenting.
func (a *App) ToggleSTVersion(appid, sourceType string) ToggleResult {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return ToggleResult{Success: false, Message: "未找到 Steam 路径"}
	}
	if sourceType != "st" && sourceType != "ost" {
		return ToggleResult{Success: false, Message: "仅 SteamTools / OpenSteamTools 支持切换版本"}
	}

	luaPath := filepath.Join(luaDirForSource(steamPath, sourceType), appid+".lua")
	data, err := os.ReadFile(luaPath)
	if err != nil {
		return ToggleResult{Success: false, Message: "找不到 Lua 文件: " + appid + ".lua"}
	}

	content := string(data)
	isFixed := activeSetManifestRegex.MatchString(content)

	var newLines []string
	var toDelete [][2]string // [depotID, manifestID]

	if isFixed {
		// Switch to auto-update: comment out every setManifestid line.
		for _, line := range strings.Split(content, "\n") {
			if activeSetManifestRegex.MatchString(line) {
				if m := manifestIDRegex.FindStringSubmatch(line); m != nil {
					toDelete = append(toDelete, [2]string{m[1], m[2]})
				}
				newLines = append(newLines, activeSetManifestRegex.ReplaceAllString(line, "${1}--setManifestid("))
			} else {
				newLines = append(newLines, line)
			}
		}
	} else {
		// Switch to fixed version: uncomment every --setManifestid line.
		for _, line := range strings.Split(content, "\n") {
			if commentedSetManifestRegex.MatchString(line) {
				newLines = append(newLines, commentedSetManifestRegex.ReplaceAllString(line, "${1}setManifestid("))
			} else {
				newLines = append(newLines, line)
			}
		}
	}

	if err := os.WriteFile(luaPath, []byte(strings.Join(newLines, "\n")), 0644); err != nil {
		return ToggleResult{Success: false, Message: err.Error()}
	}

	// lua 目录互备：同步切换结果到其余游戏 lua 目录，保持两侧版本状态一致
	a.mirrorLuaFile(luaPath)

	if isFixed {
		deleted := a.deletePhysicalManifests(steamPath, toDelete)
		return ToggleResult{
			Success: true,
			Message: fmt.Sprintf("已切换为自动更新，清除 %d 个物理清单", deleted),
			Mode:    "auto",
		}
	}
	return ToggleResult{
		Success: true,
		Message: "已切换为固定版本（已启用 setManifestid）",
		Mode:    "fixed",
	}
}

// deletePhysicalManifests removes the <depot>_<manifest>.manifest files from the
// Steam depotcache directories.
func (a *App) deletePhysicalManifests(steamPath string, items [][2]string) int {
	cacheDirs := []string{
		filepath.Join(steamPath, "config", "depotcache"),
		filepath.Join(steamPath, "depotcache"),
	}
	count := 0
	for _, item := range items {
		fname := fmt.Sprintf("%s_%s.manifest", item[0], item[1])
		for _, dir := range cacheDirs {
			target := filepath.Join(dir, fname)
			if fileExists(target) {
				if err := os.Remove(target); err == nil {
					count++
				}
			}
		}
	}
	return count
}

// --- Manifest source listener (manifest.lua) ---

const listenerLuaName = "manifest.lua"

// manifestListenerContent is the lua body written when the listener is enabled.
// It registers the 苏大妈 (20770407.xyz) custom manifest source so the active kernel can
// resolve manifest codes from it.
const manifestListenerContent = `function fetch_manifest_code_ex(app_id, depot_id, gid)
    local url = "https://20770407.xyz/manifest/" .. depot_id .. "/" .. gid
    local body, st = http_get(url)
    if st == 200 and body and body:match("^%d+$") then
        return body
    end
    return nil
end

-- addappid(SHIKIKAWAII)
`

// SetManifestListener enables or disables the manifest source listener.
// When enabled, the special manifest.lua file is written into the active kernel's lua
// folder; when disabled, the file is removed. Only SteamTools / OpenSteamTools
// support the listener (GreenLuma has no lua folder).
func (a *App) SetManifestListener(enabled bool) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	kernel := a.games.resolveUnlockerTypeForUnlock(steamPath)
	if kernel == "greenluma" {
		return fmt.Errorf("清单源监听仅支持 SteamTools / OpenSteamTools")
	}

	luaDir := importTargetDir(steamPath, kernel)
	listenerPath := filepath.Join(luaDir, listenerLuaName)

	if enabled {
		if err := os.MkdirAll(luaDir, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(listenerPath, []byte(manifestListenerContent), 0644); err != nil {
			return err
		}
	} else {
		if fileExists(listenerPath) {
			if err := os.Remove(listenerPath); err != nil {
				return err
			}
		}
	}

	// Persist the preference.
	cfg := a.config.Get()
	cfg.ManifestListener = enabled
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
	return nil
}

// ensureManifestListener reapplies the manifest.lua file based on the saved config.
// It is called on startup so the listener stays in sync with the setting even
// if the file was deleted externally.
func (a *App) ensureManifestListener() {
	cfg := a.config.Get()
	if !cfg.ManifestListener {
		return
	}
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return
	}
	kernel := a.games.resolveUnlockerTypeForUnlock(steamPath)
	if kernel == "greenluma" {
		return
	}
	luaDir := importTargetDir(steamPath, kernel)
	listenerPath := filepath.Join(luaDir, listenerLuaName)
	if !fileExists(listenerPath) {
		_ = os.MkdirAll(luaDir, 0755)
		_ = os.WriteFile(listenerPath, []byte(manifestListenerContent), 0644)
	}
}
