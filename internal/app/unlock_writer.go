package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// unlockAppIDOnly writes a minimal lua/AppList entry for the game.
func (a *App) unlockAppIDOnly(req UnlockRequest, steamPath, unlockerType string) UnlockResult {
	if unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(steamPath, []string{req.AppID}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		return UnlockResult{Success: true, Message: "已添加到 GreenLuma"}
	}

	luaDir := stLuaDir(steamPath, unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, req.AppID+".lua")
	content := fmt.Sprintf("addappid(%s)\n", req.AppID)
	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	// 入库双写：把生成的 lua 同步到其余游戏 lua 目录（config\stplug-in 与 config\lua 互备）
	a.mirrorLuaFile(luaPath)
	return UnlockResult{Success: true, Message: "已生成 " + req.AppID + ".lua"}
}

// stLuaDir returns the lua directory for SteamTools or OpenSteamTools.
func stLuaDir(steamPath, unlockerType string) string {
	if unlockerType == "opensteamtools" {
		luaPath := getOstLuaPathFromToml(steamPath)
		if luaPath != "" {
			return luaPath
		}
		return filepath.Join(steamPath, "config", "lua")
	}
	return filepath.Join(steamPath, "config", "stplug-in")
}

// getOstLuaPathsFromToml reads every lua path declared in opensteamtool.toml.
// OpenSteamTools supports multiple lua folders via [lua] paths = [...], so all
// of them are returned. An empty slice means the toml declares no path.
func getOstLuaPathsFromToml(steamPath string) []string {
	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	if !fileExists(tomlPath) {
		return nil
	}
	content, err := os.ReadFile(tomlPath)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(content), "\n")
	inLuaSection := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "[lua]" {
			inLuaSection = true
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inLuaSection = false
			continue
		}
		if inLuaSection && strings.HasPrefix(line, "paths") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				return nil
			}
			pathsStr := strings.TrimSpace(parts[1])
			pathsStr = strings.TrimPrefix(pathsStr, "[")
			pathsStr = strings.TrimSuffix(pathsStr, "]")
			raw := strings.Split(pathsStr, ",")
			var paths []string
			for _, p := range raw {
				p = strings.TrimSpace(p)
				p = strings.Trim(p, "\"")
				p = strings.Trim(p, "'")
				if p != "" {
					paths = append(paths, p)
				}
			}
			return paths
		}
	}
	return nil
}

// getOstLuaPathFromToml returns the first lua path declared in
// opensteamtool.toml, or "" when the toml declares none.
func getOstLuaPathFromToml(steamPath string) string {
	paths := getOstLuaPathsFromToml(steamPath)
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// ostLuaDirs returns every directory OpenSteamTools reads its lua files from.
// Custom paths from opensteamtool.toml take precedence; when the toml is
// missing or declares no path, the default config/lua is used.
func ostLuaDirs(steamPath string) []string {
	if paths := getOstLuaPathsFromToml(steamPath); len(paths) > 0 {
		return paths
	}
	return []string{filepath.Join(steamPath, "config", "lua")}
}

// greenlumaAddAppIDs adds AppIDs to the GreenLuma AppList directory.
func greenlumaAddAppIDs(steamPath string, appids []string) error {
	dir := filepath.Join(steamPath, "AppList")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	existing := make(map[int]int)
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
				continue
			}
			stem := strings.TrimSuffix(e.Name(), ".txt")
			if idx, err := strconv.Atoi(stem); err == nil {
				path := filepath.Join(dir, e.Name())
				content, _ := os.ReadFile(path)
				if v, err := strconv.Atoi(strings.TrimSpace(string(content))); err == nil {
					existing[idx] = v
				}
			}
		}
	}

	nextIdx := 0
	for k := range existing {
		if k >= nextIdx {
			nextIdx = k + 1
		}
	}

	for _, appid := range appids {
		appidInt, _ := strconv.Atoi(appid)
		found := false
		for _, v := range existing {
			if v == appidInt {
				found = true
				break
			}
		}
		if found {
			continue
		}
		path := filepath.Join(dir, fmt.Sprintf("%d.txt", nextIdx))
		if err := os.WriteFile(path, []byte(appid+"\n"), 0644); err != nil {
			return err
		}
		existing[nextIdx] = appidInt
		nextIdx++
	}
	return nil
}

// mergeDepotKeysToConfigVDF merges depot keys into Steam's config.vdf.
func mergeDepotKeysToConfigVDF(steamPath string, depotKeys map[string]string) error {
	path := filepath.Join(steamPath, "config", "config.vdf")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(data)

	if !strings.Contains(content, "\"depots\"") {
		content = strings.TrimSpace(content)
		if !strings.HasSuffix(content, "}") {
			content += "\n"
		}
		content = strings.TrimSuffix(content, "}") + "\n\t\"depots\"\n\t{\n\t}\n}\n"
	}

	depotBlock := ""
	for id, key := range depotKeys {
		depotBlock += fmt.Sprintf("\t\t\"%s\"\n\t\t{\n\t\t\t\"DecryptionKey\"\t\t\"%s\"\n\t\t}\n", id, key)
	}

	// Insert or replace the depots block by finding the first "depots" section.
	re := regexp.MustCompile(`(?s)("depots"\s*\{)(.*?)\n\t\}`)
	content = re.ReplaceAllString(content, "${1}\n"+depotBlock+"\t}")

	return os.WriteFile(path, []byte(content), 0644)
}
