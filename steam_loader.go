package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// SteamLoaderRequest Steam Loader 模式请求参数
type SteamLoaderRequest struct {
	GamePath   string `json:"game_path"`
	TargetDll  string `json:"target_dll"`
	BypassMode string `json:"bypass_mode"`
	HookTimeN  []int  `json:"hook_time_n"`
}

// SteamLoaderResult Steam Loader 模式返回结果
type SteamLoaderResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// SteamAPICheckBypass 配置
type SteamAPICheckBypassConfig struct {
	Mode          string `json:"mode"`
	To            string `json:"to"`
	FileMustExist bool   `json:"file_must_exist"`
	HookTimeN     []int  `json:"hook_time_n,omitempty"`
}

// 内嵌的 SteamAPICheckBypass DLL
//
//go:embed resources/steam_loader/SteamAPICheckBypass_x64.dll
var steamApiCheckBypassX64 []byte

//go:embed resources/steam_loader/SteamAPICheckBypass_x86.dll
var steamApiCheckBypassX86 []byte

// SteamLoaderAvailable 检查 Steam Loader 是否可用
func (a *App) SteamLoaderAvailable() bool {
	return len(steamApiCheckBypassX64) > 0 || len(steamApiCheckBypassX86) > 0
}

// ApplySteamLoader 应用 Steam Loader 绕过
func (a *App) ApplySteamLoader(req SteamLoaderRequest) SteamLoaderResult {
	logFn := func(m string) {
		if a.app != nil {
			a.app.Event.Emit("steam_loader:log", m)
		}
	}

	if req.GamePath == "" {
		return SteamLoaderResult{Success: false, Message: "未选择游戏文件"}
	}

	var targetDir string
	var isX64 bool
	if info, err := os.Stat(req.GamePath); err == nil && !info.IsDir() {
		targetDir = filepath.Dir(req.GamePath)
		isX64 = isPe64Bit(req.GamePath)
	} else {
		targetDir = req.GamePath
		isX64 = true
	}

	bypassDlls := []string{"winmm.dll", "version.dll", "winhttp.dll"}
	targetDllName := req.TargetDll
	if targetDllName == "" {
		targetDllName = "winmm.dll"
	}

	for _, dll := range bypassDlls {
		checkPath := filepath.Join(targetDir, dll)
		if fileExists(checkPath) {
			logFn(fmt.Sprintf("[!] 已存在 %s，跳过应用 Steam Loader", dll))
			return SteamLoaderResult{Success: false, Message: fmt.Sprintf("已存在 %s，请先删除后再应用", dll)}
		}
	}

	var bypassData []byte
	if isX64 {
		bypassData = steamApiCheckBypassX64
	} else {
		bypassData = steamApiCheckBypassX86
	}

	if len(bypassData) == 0 {
		return SteamLoaderResult{Success: false, Message: "内嵌的 SteamAPICheckBypass DLL 不可用"}
	}

	targetDllPath := filepath.Join(targetDir, targetDllName)
	if err := os.WriteFile(targetDllPath, bypassData, 0644); err != nil {
		return SteamLoaderResult{Success: false, Message: fmt.Sprintf("写入 %s 失败: %v", targetDllName, err)}
	}
	logFn(fmt.Sprintf("[+] 已写入 %s", targetDllName))

	exeName := filepath.Base(req.GamePath)
	config := map[string]interface{}{
		exeName: SteamAPICheckBypassConfig{
			Mode:          "file_redirect",
			To:            exeName + ".bak",
			FileMustExist: true,
			HookTimeN:     req.HookTimeN,
		},
	}

	if req.BypassMode == "all" || req.BypassMode == "" {
		apiDlls := []string{"steam_api.dll", "steam_api64.dll"}
		for _, api := range apiDlls {
			apiPath := filepath.Join(targetDir, api)
			if fileExists(apiPath) {
				backupPath := apiPath + ".bak"
				if !fileExists(backupPath) {
					if err := copyFile(apiPath, backupPath); err != nil {
						logFn(fmt.Sprintf("[!] 备份 %s 失败: %v", api, err))
						continue
					}
					logFn(fmt.Sprintf("[+] 已备份 %s", api))
				}

				apiConfig := SteamAPICheckBypassConfig{
					Mode:          "file_redirect",
					To:            api + ".orig",
					FileMustExist: true,
				}
				config[api] = apiConfig
			}
		}
	}

	jsonPath := filepath.Join(targetDir, "SteamAPICheckBypass.json")
	jsonData, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return SteamLoaderResult{Success: false, Message: fmt.Sprintf("生成配置失败: %v", err)}
	}
	if err := os.WriteFile(jsonPath, jsonData, 0644); err != nil {
		return SteamLoaderResult{Success: false, Message: fmt.Sprintf("写入配置失败: %v", err)}
	}
	logFn(fmt.Sprintf("[+] 已生成 SteamAPICheckBypass.json"))

	logFn("[+] Steam Loader 应用完成")
	return SteamLoaderResult{Success: true, Message: "Steam Loader 已成功应用"}
}

// isPe64Bit 检查 PE 文件是否为 64 位
func isPe64Bit(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return true
	}
	if len(data) < 0x3C+6 {
		return true
	}
	peOffset := int(data[0x3C]) | int(data[0x3C+1])<<8 | int(data[0x3C+2])<<16 | int(data[0x3C+3])<<24
	if peOffset+6 > len(data) {
		return true
	}
	machine := int(data[peOffset+4]) | int(data[peOffset+5])<<8
	return machine == 0x8664
}
