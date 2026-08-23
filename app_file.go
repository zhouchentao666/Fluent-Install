package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// OpenGameFolder opens the directory that contains the game's unlocker files
// in Windows Explorer. If the specific file exists, it will be selected.
func (a *App) OpenGameFolder(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	var target string
	switch sourceType {
	case "st":
		// 打开具体的lua文件位置
		target = filepath.Join(steamPath, "config", "stplug-in")
		luaFile := filepath.Join(target, appid+".lua")
		if fileExists(luaFile) {
			// 如果文件存在，选中该文件
			return exec.Command("explorer", "/select,", luaFile).Start()
		}
	case "ost":
		target = stLuaDir(steamPath, "opensteamtools")
		luaFile := filepath.Join(target, appid+".lua")
		if fileExists(luaFile) {
			return exec.Command("explorer", "/select,", luaFile).Start()
		}
	case "gl":
		target = filepath.Join(steamPath, "AppList")
		// 尝试找到对应的txt文件
		entries, err := os.ReadDir(target)
		if err == nil {
			for _, entry := range entries {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
					continue
				}
				path := filepath.Join(target, entry.Name())
				content, err := os.ReadFile(path)
				if err != nil {
					continue
				}
				if strings.TrimSpace(string(content)) == appid || strings.TrimSuffix(entry.Name(), ".txt") == appid {
					return exec.Command("explorer", "/select,", path).Start()
				}
			}
		}
	default:
		return fmt.Errorf("不支持的来源类型: %s", sourceType)
	}

	// 默认打开文件夹
	return exec.Command("explorer", target).Start()
}

// OpenLuaFile opens the game's Lua configuration file with the default editor.
func (a *App) OpenLuaFile(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	var luaPath string
	switch sourceType {
	case "st":
		luaPath = filepath.Join(steamPath, "config", "stplug-in", appid+".lua")
	case "ost":
		luaPath = filepath.Join(stLuaDir(steamPath, "opensteamtools"), appid+".lua")
	default:
		return fmt.Errorf("GreenLuma 没有 Lua 配置文件")
	}

	if _, err := os.Stat(luaPath); err != nil {
		return fmt.Errorf("找不到 Lua 文件: %s", luaPath)
	}

	return exec.Command("cmd", "/c", "start", "", luaPath).Start()
}

// RemoveGame deletes the game's unlocker entry from disk.
func (a *App) RemoveGame(appid string, sourceType string) error {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}

	switch sourceType {
	case "st", "ost":
		luaDir := filepath.Join(steamPath, "config", "stplug-in")
		if sourceType == "ost" {
			luaDir = stLuaDir(steamPath, "opensteamtools")
		}

		luaPath := filepath.Join(luaDir, appid+".lua")
		if err := os.Remove(luaPath); err != nil && !os.IsNotExist(err) {
			return err
		}

		// Also remove the addappid line from the bundled steamtools.lua if present.
		bundlePath := filepath.Join(luaDir, "steamtools.lua")
		if err := removeAddAppIDFromLua(bundlePath, appid); err != nil {
			return err
		}

	case "gl":
		appListDir := filepath.Join(steamPath, "AppList")
		entries, err := os.ReadDir(appListDir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".txt") {
				continue
			}
			path := filepath.Join(appListDir, entry.Name())
			content, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if strings.TrimSpace(string(content)) == appid || strings.TrimSuffix(entry.Name(), ".txt") == appid {
				if err := os.Remove(path); err != nil {
					return err
				}
			}
		}
	default:
		return fmt.Errorf("不支持的来源类型: %s", sourceType)
	}

	return nil
}

// removeAddAppIDFromLua removes a line like addappid(appid) from a lua file.
func removeAddAppIDFromLua(path string, appid string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	pattern := regexp.MustCompile(`(?im)^\s*addappid\s*\(\s*` + regexp.QuoteMeta(appid) + `\s*\).*\n?`)
	updated := pattern.ReplaceAll(data, []byte{})

	if string(updated) == string(data) {
		return nil
	}
	return os.WriteFile(path, updated, 0644)
}
