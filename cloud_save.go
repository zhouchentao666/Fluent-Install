package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const cloudRedirectVersion = "v2.6.5"
const cloudRedirectDLL = "cloud_redirect.dll"
const cloudRedirectBaseURL = "https://github.com/Selectively11/CloudRedirect/releases/download/" + cloudRedirectVersion
const cloudConfigDirName = "CloudRedirect"
const cloudConfigFileName = "config.json"
const cloudBackupDirName = "app_tab_backup"

type CloudSaveStatus struct {
	Enabled   bool   `json:"enabled"`
	SyncPath  string `json:"sync_path"`
	DllExists bool   `json:"dll_exists"`
	CanEnable bool   `json:"can_enable"`
}

type CloudSaveResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type RedirectedApp struct {
	AppID        int    `json:"app_id"`
	SaveDir      string `json:"save_dir"`
	LastSaveTime string `json:"last_save_time"`
}

type MigrateResult struct {
	MovedFiles  int      `json:"moved_files"`
	MovedBytes  int64    `json:"moved_bytes"`
	FailedFiles []string `json:"failed_files"`
}

type DeleteTarget struct {
	Kind       string `json:"kind"`
	AccountID  string `json:"account_id"`
	Path       string `json:"path"`
	FileCount  int    `json:"file_count"`
	TotalBytes int64  `json:"total_bytes"`
}

type DeletePreview struct {
	AppID     int            `json:"app_id"`
	Targets   []DeleteTarget `json:"targets"`
	BackupDir string         `json:"backup_dir"`
}

type cloudSaveConfig struct {
	Provider         string `json:"provider"`
	SyncPath         string `json:"sync_path"`
	SyncAchievements bool   `json:"sync_achievements"`
	SyncPlaytime     bool   `json:"sync_playtime"`
	AutoUpdateDLL    bool   `json:"auto_update_dll"`
}

func (a *App) getCloudConfigDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, _ := os.UserHomeDir()
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return filepath.Join(appData, cloudConfigDirName)
}

func (a *App) getCloudConfigPath() string {
	return filepath.Join(a.getCloudConfigDir(), cloudConfigFileName)
}

func (a *App) readCloudConfig() (*cloudSaveConfig, error) {
	configPath := a.getCloudConfigPath()
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	var cfg cloudSaveConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (a *App) writeCloudConfig(cfg *cloudSaveConfig) error {
	configDir := a.getCloudConfigDir()
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("创建配置目录失败: %v", err)
	}
	configPath := a.getCloudConfigPath()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := configPath + ".new"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath)
}

func (a *App) getCloudSyncPath() string {
	cfg, err := a.readCloudConfig()
	if err == nil && cfg.SyncPath != "" {
		return cfg.SyncPath
	}
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return ""
	}
	return filepath.Join(steamPath, "Cloud_Archiving")
}

func (a *App) getCloudDLLCacheDir() string {
	cwd, _ := os.Getwd()
	return filepath.Join(cwd, "bin", "cloud_redirect")
}

func (a *App) getCloudDLLCachePath() string {
	return filepath.Join(a.getCloudDLLCacheDir(), cloudRedirectDLL)
}

func (a *App) downloadCloudRedirectDLL(progressCb func(string)) error {
	dllDir := a.getCloudDLLCacheDir()
	dllPath := a.getCloudDLLCachePath()
	markerPath := filepath.Join(dllDir, ".version")

	if existingVersion, err := os.ReadFile(markerPath); err == nil {
		if strings.TrimSpace(string(existingVersion)) == cloudRedirectVersion {
			if fileExists(dllPath) {
				return nil
			}
		}
	}

	if err := os.MkdirAll(dllDir, 0755); err != nil {
		return fmt.Errorf("创建缓存目录失败: %v", err)
	}

	if progressCb != nil {
		progressCb("正在下载云存档 DLL...")
	}

	client := &http.Client{Timeout: 60 * time.Second}
	url := cloudRedirectBaseURL + "/" + cloudRedirectDLL
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("下载 DLL 失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 DLL 失败: HTTP %d", resp.StatusCode)
	}

	if progressCb != nil {
		progressCb("正在验证 DLL 签名...")
	}

	dllBytes, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return fmt.Errorf("读取 DLL 数据失败: %v", err)
	}

	shaURL := cloudRedirectBaseURL + "/" + cloudRedirectDLL + ".sha256"
	shaResp, err := client.Get(shaURL)
	if err != nil {
		return fmt.Errorf("获取 SHA256 失败: %v", err)
	}
	defer shaResp.Body.Close()

	expectedSHA := ""
	if shaResp.StatusCode == http.StatusOK {
		shaBytes, _ := io.ReadAll(io.LimitReader(shaResp.Body, 256))
		raw := strings.TrimSpace(string(shaBytes))
		// GitHub .sha256 文件格式为 "hash  filename"，取第一个 token
		expectedSHA = strings.SplitN(raw, " ", 2)[0]
	}

	if expectedSHA != "" {
		hash := sha256.Sum256(dllBytes)
		actualSHA := hex.EncodeToString(hash[:])
		if !strings.EqualFold(actualSHA, expectedSHA) {
			return fmt.Errorf("DLL SHA256 校验失败: 期望 %s, 得到 %s", expectedSHA, actualSHA)
		}
	}

	tmpPath := dllPath + ".new"
	if err := os.WriteFile(tmpPath, dllBytes, 0644); err != nil {
		return fmt.Errorf("写入 DLL 失败: %v", err)
	}
	if err := os.Rename(tmpPath, dllPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("重命名 DLL 失败: %v", err)
	}

	if err := os.WriteFile(markerPath, []byte(cloudRedirectVersion), 0644); err != nil {
		fmt.Println("[cloudSave] 写入版本标记失败:", err)
	}

	if progressCb != nil {
		progressCb("DLL 下载完成")
	}
	return nil
}

func (a *App) ensureCloudDLLDeployed(steamPath string) error {
	dllPath := a.getCloudDLLCachePath()
	if !fileExists(dllPath) {
		if err := a.downloadCloudRedirectDLL(nil); err != nil {
			return err
		}
	}

	target := filepath.Join(steamPath, cloudRedirectDLL)
	if fileExists(target) {
		srcData, _ := os.ReadFile(dllPath)
		dstData, _ := os.ReadFile(target)
		srcHash := sha256.Sum256(srcData)
		dstHash := sha256.Sum256(dstData)
		if hex.EncodeToString(srcHash[:]) == hex.EncodeToString(dstHash[:]) {
			return nil
		}
	}

	srcData, err := os.ReadFile(dllPath)
	if err != nil {
		return fmt.Errorf("读取缓存 DLL 失败: %v", err)
	}

	tmp := target + ".new"
	if err := os.WriteFile(tmp, srcData, 0644); err != nil {
		return fmt.Errorf("部署 DLL 失败: %v (文件可能被占用，请关闭 Steam)", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("部署 DLL 失败: %v (文件可能被占用，请关闭 Steam)", err)
	}
	return nil
}

func (a *App) cloudTomlSectionSet(steamPath string, key string, value string) error {
	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	var lines []string
	if fileExists(tomlPath) {
		data, err := os.ReadFile(tomlPath)
		if err != nil {
			return err
		}
		lines = strings.Split(string(data), "\n")
	}

	sectionName := "[cloud]"
	sectionStart := -1
	sectionEnd := len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == sectionName {
			sectionStart = i
			continue
		}
		if sectionStart >= 0 && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sectionEnd = i
			break
		}
	}

	fullLine := key + " = " + value

	if sectionStart < 0 {
		if len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, "")
		}
		lines = append(lines, sectionName)
		lines = append(lines, fullLine)
	} else {
		keyLine := -1
		for i := sectionStart + 1; i < sectionEnd; i++ {
			trimmed := strings.TrimSpace(lines[i])
			if strings.HasPrefix(trimmed, key+" ") || strings.HasPrefix(trimmed, key+"=") {
				keyLine = i
				break
			}
		}
		if keyLine >= 0 {
			lines[keyLine] = fullLine
		} else {
			newLines := make([]string, 0, len(lines)+1)
			newLines = append(newLines, lines[:sectionEnd]...)
			newLines = append(newLines, fullLine)
			newLines = append(newLines, lines[sectionEnd:]...)
			lines = newLines
		}
	}

	content := strings.Join(lines, "\n")
	return os.WriteFile(tomlPath, []byte(content), 0644)
}

func (a *App) cloudTomlSectionGet(steamPath string, key string) (string, bool) {
	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	if !fileExists(tomlPath) {
		return "", false
	}
	data, err := os.ReadFile(tomlPath)
	if err != nil {
		return "", false
	}
	lines := strings.Split(string(data), "\n")
	inCloud := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "[cloud]" {
			inCloud = true
			continue
		}
		if inCloud && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inCloud = false
			continue
		}
		if inCloud && (strings.HasPrefix(trimmed, key+" ") || strings.HasPrefix(trimmed, key+"=")) {
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) == 2 {
				return strings.TrimSpace(parts[1]), true
			}
		}
	}
	return "", false
}

func (a *App) GetCloudSaveStatus() CloudSaveStatus {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}

	enabledStr, _ := a.cloudTomlSectionGet(steamPath, "enabled")
	enabled := enabledStr == "true"

	syncPath := a.getCloudSyncPath()

	dllExists := fileExists(a.getCloudDLLCachePath())
	if !dllExists && steamPath != "" {
		dllExists = fileExists(filepath.Join(steamPath, cloudRedirectDLL))
	}

	canEnable := steamPath != "" && dllExists

	return CloudSaveStatus{
		Enabled:   enabled,
		SyncPath:  syncPath,
		DllExists: dllExists,
		CanEnable: canEnable || (steamPath != ""),
	}
}

func (a *App) EnableCloudSave(syncPath string) CloudSaveResult {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return CloudSaveResult{Success: false, Message: "未检测到 Steam 路径"}
	}

	if err := a.downloadCloudRedirectDLL(nil); err != nil {
		return CloudSaveResult{Success: false, Message: "下载云存档 DLL 失败: " + err.Error()}
	}

	if err := a.ensureCloudDLLDeployed(steamPath); err != nil {
		return CloudSaveResult{Success: false, Message: "部署云存档 DLL 失败: " + err.Error()}
	}

	if syncPath == "" {
		syncPath = a.getCloudSyncPath()
	}
	if syncPath == "" {
		syncPath = filepath.Join(steamPath, "Cloud_Archiving")
	}

	if err := os.MkdirAll(syncPath, 0755); err != nil {
		return CloudSaveResult{Success: false, Message: "创建同步目录失败: " + err.Error()}
	}

	cfg := &cloudSaveConfig{
		Provider:         "folder",
		SyncPath:         syncPath,
		SyncAchievements: true,
		SyncPlaytime:     true,
		AutoUpdateDLL:    false,
	}
	if err := a.writeCloudConfig(cfg); err != nil {
		return CloudSaveResult{Success: false, Message: "写入重定向配置失败: " + err.Error()}
	}

	if err := a.cloudTomlSectionSet(steamPath, "enabled", "true"); err != nil {
		return CloudSaveResult{Success: false, Message: "写入内核开关失败: " + err.Error()}
	}

	return CloudSaveResult{Success: true, Message: "云存档已启用（" + syncPath + "）"}
}

func (a *App) DisableCloudSave() CloudSaveResult {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return CloudSaveResult{Success: false, Message: "未检测到 Steam 路径"}
	}

	if err := a.cloudTomlSectionSet(steamPath, "enabled", "false"); err != nil {
		return CloudSaveResult{Success: false, Message: "写入内核开关失败: " + err.Error()}
	}

	return CloudSaveResult{Success: true, Message: "云存档已关闭"}
}

func (a *App) SetCloudSyncPath(path string) CloudSaveResult {
	if path == "" {
		return CloudSaveResult{Success: false, Message: "请选择本地重定向目录"}
	}

	if err := os.MkdirAll(path, 0755); err != nil {
		return CloudSaveResult{Success: false, Message: "目录不可用: " + err.Error()}
	}

	cfg, err := a.readCloudConfig()
	if err != nil {
		cfg = &cloudSaveConfig{
			Provider:         "folder",
			SyncAchievements: true,
			SyncPlaytime:     true,
			AutoUpdateDLL:    false,
		}
	}
	cfg.SyncPath = path
	if cfg.Provider == "" {
		cfg.Provider = "folder"
	}

	if err := a.writeCloudConfig(cfg); err != nil {
		return CloudSaveResult{Success: false, Message: "写入配置失败: " + err.Error()}
	}

	return CloudSaveResult{Success: true, Message: "重定向目录已切换为 " + path}
}

func (a *App) ResetCloudSyncPath() CloudSaveResult {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return CloudSaveResult{Success: false, Message: "未检测到 Steam 路径"}
	}

	defaultPath := filepath.Join(steamPath, "Cloud_Archiving")
	return a.SetCloudSyncPath(defaultPath)
}

func (a *App) GetCloudDefaultSyncPath() string {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return ""
	}
	return filepath.Join(steamPath, "Cloud_Archiving")
}

func (a *App) GetRedirectedApps() []RedirectedApp {
	syncPath := a.getCloudSyncPath()
	if syncPath == "" || !fileExists(syncPath) {
		return nil
	}

	found := make(map[int]RedirectedApp)
	entries, err := os.ReadDir(syncPath)
	if err != nil {
		return nil
	}

	for _, accountEntry := range entries {
		if !accountEntry.IsDir() {
			continue
		}
		accountDir := filepath.Join(syncPath, accountEntry.Name())
		if _, err := strconv.ParseUint(accountEntry.Name(), 10, 64); err != nil {
			continue
		}

		appEntries, err := os.ReadDir(accountDir)
		if err != nil {
			continue
		}
		for _, appEntry := range appEntries {
			if !appEntry.IsDir() {
				continue
			}
			appID, err := strconv.Atoi(appEntry.Name())
			if err != nil || appID == 0 {
				continue
			}
			if _, exists := found[appID]; exists {
				continue
			}
			appDir := filepath.Join(accountDir, appEntry.Name())
			lastSave := ""
			cnFile := filepath.Join(appDir, "cn.cloudredirect")
			if info, err := os.Stat(cnFile); err == nil {
				lastSave = info.ModTime().Format("2006-01-02 15:04:05")
			}
			found[appID] = RedirectedApp{
				AppID:        appID,
				SaveDir:      appDir,
				LastSaveTime: lastSave,
			}
		}
	}

	result := make([]RedirectedApp, 0, len(found))
	for _, app := range found {
		result = append(result, app)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].AppID < result[j].AppID
	})
	return result
}

func (a *App) OpenCloudSaveFolder(appID int) CloudSaveResult {
	apps := a.GetRedirectedApps()
	for _, app := range apps {
		if app.AppID == appID {
			cmd := exec.Command("explorer", app.SaveDir)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			if err := cmd.Start(); err != nil {
				return CloudSaveResult{Success: false, Message: "打开目录失败: " + err.Error()}
			}
			return CloudSaveResult{Success: true, Message: ""}
		}
	}
	return CloudSaveResult{Success: false, Message: "存档目录不存在"}
}

func countDirFiles(dir string) (int, int64) {
	count := 0
	var totalBytes int64
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		count++
		totalBytes += info.Size()
		return nil
	})
	return count, totalBytes
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func (a *App) PreviewDeleteAppSaves(appID int) *DeletePreview {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return nil
	}

	accountIDs := make(map[string]bool)
	var targets []DeleteTarget

	syncPath := a.getCloudSyncPath()
	if syncPath != "" && fileExists(syncPath) {
		entries, err := os.ReadDir(syncPath)
		if err == nil {
			for _, accEntry := range entries {
				if !accEntry.IsDir() {
					continue
				}
				accountID := accEntry.Name()
				if _, err := strconv.ParseUint(accountID, 10, 64); err != nil {
					continue
				}
				appDir := filepath.Join(syncPath, accountID, strconv.Itoa(appID))
				if fileExists(appDir) {
					accountIDs[accountID] = true
					count, bytes := countDirFiles(appDir)
					targets = append(targets, DeleteTarget{
						Kind:       "sync",
						AccountID:  accountID,
						Path:       appDir,
						FileCount:  count,
						TotalBytes: bytes,
					})
				}
			}
		}
	}

	cacheRoot := filepath.Join(steamPath, "cloud_redirect", "storage")
	if fileExists(cacheRoot) {
		entries, err := os.ReadDir(cacheRoot)
		if err == nil {
			for _, accEntry := range entries {
				if !accEntry.IsDir() {
					continue
				}
				accountID := accEntry.Name()
				if _, err := strconv.ParseUint(accountID, 10, 64); err != nil {
					continue
				}
				appDir := filepath.Join(cacheRoot, accountID, strconv.Itoa(appID))
				if fileExists(appDir) {
					accountIDs[accountID] = true
					count, bytes := countDirFiles(appDir)
					targets = append(targets, DeleteTarget{
						Kind:       "cache",
						AccountID:  accountID,
						Path:       appDir,
						FileCount:  count,
						TotalBytes: bytes,
					})
				}
			}
		}
	}

	for accountID := range accountIDs {
		userdataDir := filepath.Join(steamPath, "userdata", accountID, strconv.Itoa(appID))
		if fileExists(userdataDir) {
			count, bytes := countDirFiles(userdataDir)
			targets = append(targets, DeleteTarget{
				Kind:       "userdata",
				AccountID:  accountID,
				Path:       userdataDir,
				FileCount:  count,
				TotalBytes: bytes,
			})
		}
	}

	stamp := time.Now().Format("20060102_150405")
	backupDir := filepath.Join(steamPath, "cloud_redirect", cloudBackupDirName, fmt.Sprintf("%d_%s", appID, stamp))

	return &DeletePreview{
		AppID:     appID,
		Targets:   targets,
		BackupDir: backupDir,
	}
}

func (a *App) DeleteAppSaves(appID int) CloudSaveResult {
	preview := a.PreviewDeleteAppSaves(appID)
	if preview == nil || len(preview.Targets) == 0 {
		return CloudSaveResult{Success: false, Message: "没有可删除的存档"}
	}

	if err := os.MkdirAll(preview.BackupDir, 0755); err != nil {
		return CloudSaveResult{Success: false, Message: "创建备份目录失败: " + err.Error()}
	}

	type backupInfo struct {
		target     DeleteTarget
		backupPath string
	}
	var backups []backupInfo
	var failedPaths []string

	for _, target := range preview.Targets {
		relPath := fmt.Sprintf("%s_%s_%s", target.Kind, target.AccountID, filepath.Base(target.Path))
		backupPath := filepath.Join(preview.BackupDir, relPath)

		if err := copyDir(target.Path, backupPath); err != nil {
			failedPaths = append(failedPaths, target.Path)
			continue
		}
		backups = append(backups, backupInfo{target, backupPath})
	}

	if len(failedPaths) > 0 {
		return CloudSaveResult{Success: false, Message: fmt.Sprintf("备份失败: %s", strings.Join(failedPaths, ", "))}
	}

	for _, b := range backups {
		if err := os.RemoveAll(b.target.Path); err != nil {
			failedPaths = append(failedPaths, b.target.Path)
		}
	}

	if len(failedPaths) > 0 {
		return CloudSaveResult{
			Success: false,
			Message: fmt.Sprintf("部分删除失败（备份已保存至 %s）: %s", preview.BackupDir, strings.Join(failedPaths, ", ")),
		}
	}

	return CloudSaveResult{
		Success: true,
		Message: fmt.Sprintf("已删除全部存档，备份位于: %s", preview.BackupDir),
	}
}

func (a *App) MigrateCloudSaves(oldPath string, newPath string) MigrateResult {
	var failedFiles []string
	var movedFiles int
	var movedBytes int64

	allFiles, err := collectFiles(oldPath)
	if err != nil {
		return MigrateResult{FailedFiles: []string{err.Error()}}
	}
	if len(allFiles) == 0 {
		return MigrateResult{}
	}

	oldRoot := filepath.Clean(oldPath) + string(filepath.Separator)
	newRoot := filepath.Clean(newPath) + string(filepath.Separator)
	if strings.HasPrefix(newRoot, oldRoot) || strings.HasPrefix(oldRoot, newRoot) {
		return MigrateResult{FailedFiles: []string{"新旧目录存在嵌套关系，无法迁移"}}
	}

	if err := os.MkdirAll(newPath, 0755); err != nil {
		return MigrateResult{FailedFiles: []string{err.Error()}}
	}

	for _, src := range allFiles {
		relPath, _ := filepath.Rel(filepath.Clean(oldPath), src)
		dest := filepath.Join(newPath, relPath)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			failedFiles = append(failedFiles, filepath.Base(src))
			continue
		}
		srcData, err := os.ReadFile(src)
		if err != nil {
			failedFiles = append(failedFiles, filepath.Base(src))
			continue
		}
		if err := os.WriteFile(dest, srcData, 0644); err != nil {
			failedFiles = append(failedFiles, filepath.Base(src))
			continue
		}
		movedBytes += int64(len(srcData))
		movedFiles++
	}

	if len(failedFiles) == 0 {
		os.RemoveAll(oldPath)
	}

	return MigrateResult{
		MovedFiles:  movedFiles,
		MovedBytes:  movedBytes,
		FailedFiles: failedFiles,
	}
}

func collectFiles(root string) ([]string, error) {
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}
