package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// SteamPurgeResult 返回净化Steam操作的结果
type SteamPurgeResult struct {
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Kept    []string `json:"kept"`
	Removed []string `json:"removed"`
	Failed  []string `json:"failed"`
}

// 需要保留的文件和文件夹列表（根据截图）
var steamKeepItems = []string{
	"appcache",
	"config",
	"logs",
	"package",
	"steam",
	"steamapps",
	"userdata",
	".crash",
	"steam.exe",
}

// PurgeSteam 净化Steam目录：只保留指定文件/文件夹，删除其余内容，然后启动steam.exe
func (a *App) PurgeSteam() SteamPurgeResult {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		return SteamPurgeResult{Success: false, Message: "未找到 Steam 安装路径"}
	}

	// 先关闭 Steam
	a.killSteam()

	// 等待 Steam 完全关闭
	time.Sleep(2000 * time.Millisecond)

	var kept []string
	var removed []string
	var failed []string

	// 读取 Steam 目录下的所有内容
	entries, err := os.ReadDir(steamPath)
	if err != nil {
		return SteamPurgeResult{Success: false, Message: "读取 Steam 目录失败: " + err.Error()}
	}

	// 构建保留项的映射（小写用于比较）
	keepMap := make(map[string]bool)
	for _, item := range steamKeepItems {
		keepMap[strings.ToLower(item)] = true
	}

	for _, entry := range entries {
		name := entry.Name()
		lowerName := strings.ToLower(name)
		fullPath := filepath.Join(steamPath, name)

		// 检查是否在保留列表中
		if keepMap[lowerName] {
			kept = append(kept, name)
			continue
		}

		// 删除文件或文件夹
		if err := os.RemoveAll(fullPath); err != nil {
			failed = append(failed, name+" ("+err.Error()+")")
		} else {
			removed = append(removed, name)
		}
	}

	// 启动 Steam
	steamExe := filepath.Join(steamPath, "steam.exe")
	if fileExists(steamExe) {
		cmd := exec.Command(steamExe)
		cmd.Dir = steamPath
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Start(); err != nil {
			return SteamPurgeResult{
				Success: false,
				Message: "净化完成，但启动 Steam 失败: " + err.Error(),
				Kept:    kept,
				Removed: removed,
				Failed:  failed,
			}
		}
	}

	msg := fmt.Sprintf("净化完成，保留 %d 项，删除 %d 项", len(kept), len(removed))
	if len(failed) > 0 {
		msg += fmt.Sprintf("，%d 项删除失败", len(failed))
	}
	msg += "，Steam 已启动"

	return SteamPurgeResult{
		Success: true,
		Message: msg,
		Kept:    kept,
		Removed: removed,
		Failed:  failed,
	}
}

// GetSteamPurgePreview 返回Steam目录中将被删除和保留的内容预览
func (a *App) GetSteamPurgePreview() map[string]interface{} {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		return map[string]interface{}{
			"success": false,
			"message": "未找到 Steam 安装路径",
		}
	}

	keepMap := make(map[string]bool)
	for _, item := range steamKeepItems {
		keepMap[strings.ToLower(item)] = true
	}

	entries, err := os.ReadDir(steamPath)
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"message": "读取目录失败: " + err.Error(),
		}
	}

	var willKeep []string
	var willRemove []string

	for _, entry := range entries {
		name := entry.Name()
		lowerName := strings.ToLower(name)
		if keepMap[lowerName] {
			willKeep = append(willKeep, name)
		} else {
			willRemove = append(willRemove, name)
		}
	}

	return map[string]interface{}{
		"success":     true,
		"steam_path":  steamPath,
		"will_keep":   willKeep,
		"will_remove": willRemove,
	}
}
