package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type SteamPathConfig struct {
	CustomSteamPath string `json:"custom_steam_path"`
	OstLuaPath      string `json:"ost_lua_path"`
}

type SteamPathInfo struct {
	SteamPath     string `json:"steam_path"`
	CustomPath    string `json:"custom_path"`
	OstLuaPath    string `json:"ost_lua_path"`
	OstTomlPath   string `json:"ost_toml_path"`
	OstTomlExists bool   `json:"ost_toml_exists"`
	HasOstKernel  bool   `json:"has_ost_kernel"`
}

type OstTomlConfig struct {
	Lua LuaConfig `toml:"lua"`
}

type LuaConfig struct {
	Paths []string `toml:"paths"`
}

func (a *App) GetSteamPathInfo() SteamPathInfo {
	steamPath := getSteamInstallPath()
	customPath := a.getCustomSteamPath()
	ostLuaPath := a.getOstLuaPath()

	var ostTomlPath string
	var ostTomlExists bool

	if steamPath != "" {
		ostTomlPath = filepath.Join(steamPath, "opensteamtool.toml")
		ostTomlExists = fileExists(ostTomlPath)
	}

	hasOstKernel := false
	for _, dll := range ostKernelDLLs {
		if dll == "OpenSteamTool.dll" && fileExists(filepath.Join(steamPath, dll)) {
			hasOstKernel = true
			break
		}
	}

	return SteamPathInfo{
		SteamPath:     steamPath,
		CustomPath:    customPath,
		OstLuaPath:    ostLuaPath,
		OstTomlPath:   ostTomlPath,
		OstTomlExists: ostTomlExists,
		HasOstKernel:  hasOstKernel,
	}
}

func (a *App) getCustomSteamPath() string {
	configPath := configFilePath()
	if configPath == "" {
		return ""
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return ""
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return ""
	}

	if customPath, ok := raw["Custom_Steam_Path"].(string); ok {
		return customPath
	}
	return ""
}

func (a *App) getOstLuaPath() string {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		return ""
	}

	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	if !fileExists(tomlPath) {
		return filepath.Join(steamPath, "config", "lua")
	}

	content, err := os.ReadFile(tomlPath)
	if err != nil {
		return filepath.Join(steamPath, "config", "lua")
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
			if len(parts) == 2 {
				pathsStr := strings.TrimSpace(parts[1])
				pathsStr = strings.TrimPrefix(pathsStr, "[")
				pathsStr = strings.TrimSuffix(pathsStr, "]")
				paths := strings.Split(pathsStr, ",")
				if len(paths) > 0 {
					firstPath := strings.TrimSpace(paths[0])
					firstPath = strings.Trim(firstPath, "\"")
					firstPath = strings.Trim(firstPath, "'")
					if firstPath != "" {
						return firstPath
					}
				}
			}
		}
	}

	return filepath.Join(steamPath, "config", "lua")
}

func (a *App) getEffectiveSteamPath() string {
	customPath := a.getCustomSteamPath()
	if customPath != "" && fileExists(filepath.Join(customPath, "steam.exe")) {
		return customPath
	}
	return getSteamInstallPath()
}

func (a *App) SetCustomSteamPath(path string) error {
	configPath := configFilePath()
	if configPath == "" {
		return fmt.Errorf("无法获取配置文件路径")
	}

	if path != "" && !fileExists(filepath.Join(path, "steam.exe")) {
		return fmt.Errorf("路径下未找到 steam.exe")
	}

	all := make(map[string]interface{})
	if data, err := os.ReadFile(configPath); err == nil {
		_ = json.Unmarshal(data, &all)
	}

	if path == "" {
		delete(all, "Custom_Steam_Path")
	} else {
		all["Custom_Steam_Path"] = path
	}

	data, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return err
	}

	return os.WriteFile(configPath, data, 0644)
}

func (a *App) SetOstLuaPath(newPath string) error {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		return fmt.Errorf("未找到 Steam 安装路径")
	}

	hasOstKernel := false
	for _, dll := range ostKernelDLLs {
		if dll == "OpenSteamTool.dll" && fileExists(filepath.Join(steamPath, dll)) {
			hasOstKernel = true
			break
		}
	}
	if !hasOstKernel {
		return fmt.Errorf("未安装 OST 内核")
	}

	oldLuaPath := a.getOstLuaPath()
	if oldLuaPath == "" {
		oldLuaPath = filepath.Join(steamPath, "config", "lua")
	}

	if newPath == "" {
		newPath = filepath.Join(steamPath, "config", "lua")
	}

	if err := os.MkdirAll(newPath, 0755); err != nil {
		return fmt.Errorf("创建目录失败: %v", err)
	}

	luaFiles, err := filepath.Glob(filepath.Join(oldLuaPath, "*.lua"))
	if err != nil {
		return fmt.Errorf("读取lua文件失败: %v", err)
	}

	var movedFiles []string
	var failedFiles []string

	for _, src := range luaFiles {
		filename := filepath.Base(src)
		dst := filepath.Join(newPath, filename)

		if src == dst {
			continue
		}

		if fileExists(dst) {
			if err := os.Remove(dst); err != nil {
				failedFiles = append(failedFiles, filename)
				continue
			}
		}

		if err := os.Rename(src, dst); err != nil {
			data, readErr := os.ReadFile(src)
			if readErr != nil {
				failedFiles = append(failedFiles, filename)
				continue
			}
			if err := os.WriteFile(dst, data, 0644); err != nil {
				failedFiles = append(failedFiles, filename)
				continue
			}
			os.Remove(src)
		}
		movedFiles = append(movedFiles, filename)
	}

	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	tomlContent := fmt.Sprintf("[lua]\npaths = [\"%s\"]\n", strings.ReplaceAll(newPath, "\\", "/"))

	if err := os.WriteFile(tomlPath, []byte(tomlContent), 0644); err != nil {
		return fmt.Errorf("写入配置文件失败: %v", err)
	}

	if len(failedFiles) > 0 {
		return fmt.Errorf("移动了 %d 个文件，%d 个失败: %s", len(movedFiles), len(failedFiles), strings.Join(failedFiles, ", "))
	}

	return nil
}

func (a *App) SelectSteamFolder() (string, error) {
	if a.app == nil {
		return "", nil
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "选择 Steam 安装目录",
		CanChooseFiles:       false,
		CanChooseDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return selection, nil
}

func (a *App) SelectFolder() (string, error) {
	if a.app == nil {
		return "", nil
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                "选择目录",
		CanChooseFiles:       false,
		CanChooseDirectories: true,
	}).PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return selection, nil
}
