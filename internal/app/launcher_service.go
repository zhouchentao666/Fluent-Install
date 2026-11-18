package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// LauncherResult is returned by online game launcher methods.
type LauncherResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Running bool   `json:"running"`
	Mode    string `json:"mode"`
	PID     int    `json:"pid"`
}

// LauncherLogEntry is one line of the online launcher log. It is both emitted
// as an event and kept in memory so a freshly opened page can hydrate.
type LauncherLogEntry struct {
	Time    string `json:"time"`
	Message string `json:"message"`
	Level   string `json:"level"`
}

// LauncherMode represents the current active launcher mode.
type LauncherMode string

const (
	LauncherModeNone     LauncherMode = ""
	LauncherModeDLL      LauncherMode = "dll"
	LauncherModeBAT      LauncherMode = "bat"
	LauncherModeChanger  LauncherMode = "changer"
	LauncherModeGoldberg LauncherMode = "goldberg"
	LauncherModeArgs     LauncherMode = "args"
)

// goldbergRestoreItem records a steam_api DLL that Goldberg replaced so it can
// be restored when the game exits (or when the user asks explicitly).
type goldbergRestoreItem struct {
	Target      string
	Backup      string
	HadOriginal bool
}

// launcherService manages the online game launcher. Only one service can run at
// a time; every exported launcher mode funnels through begin/finish so the
// running state, logs and cleanup stay consistent.
type launcherService struct {
	mu            sync.Mutex
	mode          LauncherMode
	active        bool
	dllHandle     windows.Handle
	cacheDir      string
	appProc       *os.Process
	logFn         func(LauncherLogEntry)
	stateFn       func(LauncherResult)
	logs          []LauncherLogEntry
	appidTxtPath  string
	originalAppID string
	appidTxtNew   bool
	goldbergItems []goldbergRestoreItem
}

func newLauncherService() *launcherService {
	return &launcherService{}
}

func (s *launcherService) setLogFn(fn func(LauncherLogEntry)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logFn = fn
}

func (s *launcherService) setStateFn(fn func(LauncherResult)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stateFn = fn
}

// log records a log line, keeps the last 500 lines and forwards it to the UI.
func (s *launcherService) log(msg, level string) {
	if level == "" {
		level = "info"
	}
	entry := LauncherLogEntry{
		Time:    time.Now().Format("15:04:05"),
		Message: msg,
		Level:   level,
	}
	s.mu.Lock()
	s.logs = append(s.logs, entry)
	if len(s.logs) > 500 {
		s.logs = append([]LauncherLogEntry(nil), s.logs[len(s.logs)-500:]...)
	}
	fn := s.logFn
	s.mu.Unlock()
	if fn != nil {
		fn(entry)
	}
}

func (s *launcherService) snapshot() LauncherResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	pid := 0
	if s.appProc != nil {
		pid = s.appProc.Pid
	}
	return LauncherResult{
		Success: true,
		Message: "",
		Running: s.active,
		Mode:    string(s.mode),
		PID:     pid,
	}
}

func (s *launcherService) emitState() {
	s.mu.Lock()
	fn := s.stateFn
	s.mu.Unlock()
	if fn != nil {
		fn(s.snapshot())
	}
}

func (s *launcherService) isActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// begin marks the service as running. It refuses to start a second service.
func (s *launcherService) begin(mode LauncherMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active {
		return errors.New("已有联机服务在运行，请先停止")
	}
	s.active = true
	s.mode = mode
	s.logs = nil
	return nil
}

// Stop stops any active launcher service and restores every temporary change.
func (s *launcherService) Stop() LauncherResult {
	s.mu.Lock()
	wasActive := s.active
	mode := s.mode
	s.active = false
	proc := s.appProc
	handle := s.dllHandle
	cache := s.cacheDir
	appidPath := s.appidTxtPath
	originalAppID := s.originalAppID
	appidNew := s.appidTxtNew
	goldbergItems := s.goldbergItems

	s.appProc = nil
	s.dllHandle = 0
	s.cacheDir = ""
	s.appidTxtPath = ""
	s.originalAppID = ""
	s.appidTxtNew = false
	s.goldbergItems = nil
	s.mode = LauncherModeNone
	s.mu.Unlock()

	if !wasActive {
		return LauncherResult{Success: true, Message: "没有运行的联机服务", Running: false}
	}

	if proc != nil {
		// Kill never blocks; it simply fails when the process already exited,
		// which is the normal path when finish() is reached after the game
		// closed. Do NOT call Wait here: it would block the UI until the game
		// exits on a manual stop.
		_ = proc.Kill()
	}

	if handle != 0 {
		_ = callProc(handle, "SteamAPI_Shutdown")
		_ = windows.FreeLibrary(handle)
	}

	if cache != "" {
		_ = os.RemoveAll(cache)
	}

	// Restore steam_appid.txt touched by AppID Changer mode.
	if appidPath != "" {
		if appidNew {
			if err := os.Remove(appidPath); err != nil && !os.IsNotExist(err) {
				s.log("恢复原始 AppID 失败: "+err.Error(), "error")
			}
		} else if originalAppID != "" {
			if err := os.WriteFile(appidPath, []byte(originalAppID), 0644); err != nil {
				s.log("恢复原始 AppID 失败: "+err.Error(), "error")
			} else {
				s.log("已恢复原始 AppID: "+originalAppID, "success")
			}
		}
	}

	for _, item := range goldbergItems {
		if item.HadOriginal {
			if err := copyFile(item.Backup, item.Target); err != nil {
				s.log("恢复 "+filepath.Base(item.Target)+" 失败: "+err.Error(), "error")
			} else {
				_ = os.Remove(item.Backup)
				s.log("已还原 "+filepath.Base(item.Target), "success")
			}
		} else if err := os.Remove(item.Target); err != nil && !os.IsNotExist(err) {
			s.log("移除 Goldberg DLL 失败: "+err.Error(), "error")
		}
	}

	s.log("联机服务已停止", "info")
	s.emitState()
	return LauncherResult{
		Success: true,
		Message: "联机服务已停止",
		Running: false,
		Mode:    string(mode),
	}
}

// SelectGameExecutable opens a file dialog for choosing the game executable.
func (a *App) SelectGameExecutable() string {
	if a.app == nil {
		return ""
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择游戏可执行文件",
		CanChooseFiles: true,
		Filters: []application.FileFilter{
			{DisplayName: "可执行文件", Pattern: "*.exe"},
		},
	}).PromptForSingleSelection()
	if err != nil || selection == "" {
		return ""
	}
	return selection
}

// LaunchOnlineGameDLL starts the DLL injection online service.
func (a *App) LaunchOnlineGameDLL(exePath string, appID string) LauncherResult {
	return a.launcher.launchDLL(exePath, appID)
}

// LaunchOnlineGameBAT starts the game via generated BAT-script environment variables.
func (a *App) LaunchOnlineGameBAT(exePath string, appID string) LauncherResult {
	return a.launcher.launchBAT(exePath, appID)
}

// LaunchOnlineGameChanger starts the game via AppID Changer.
func (a *App) LaunchOnlineGameChanger(exePath string, appID string) LauncherResult {
	return a.launcher.launchChanger(exePath, appID)
}

// LaunchOnlineGameGoldberg deploys the bundled Goldberg LAN emulator, launches
// the game and restores the original steam_api DLL once it exits.
func (a *App) LaunchOnlineGameGoldberg(exePath string, appID string, useExperimental bool) LauncherResult {
	return a.launcher.launchGoldberg(exePath, appID, useExperimental)
}

// LaunchOnlineGameArgs launches the game with custom arguments (for example
// -onlinefix) and the target AppID environment variables.
func (a *App) LaunchOnlineGameArgs(exePath string, appID string, args string) LauncherResult {
	return a.launcher.launchArgs(exePath, appID, args)
}

// RestoreGoldbergOnline restores steam_api DLLs previously replaced by the
// Goldberg online mode. It is safe to call when nothing was replaced.
func (a *App) RestoreGoldbergOnline(exePath string) LauncherResult {
	return a.launcher.restoreGoldbergAt(exePath)
}

// StopOnlineGame stops the active online game service.
func (a *App) StopOnlineGame() LauncherResult {
	return a.launcher.Stop()
}

// GetOnlineGameStatus returns whether a launcher service is currently running.
func (a *App) GetOnlineGameStatus() LauncherResult {
	return a.launcher.snapshot()
}

// GetOnlineLauncherLogs returns the buffered launcher log so a freshly mounted
// page can show history that was emitted before it subscribed.
func (a *App) GetOnlineLauncherLogs() []LauncherLogEntry {
	a.launcher.mu.Lock()
	defer a.launcher.mu.Unlock()
	out := make([]LauncherLogEntry, len(a.launcher.logs))
	copy(out, a.launcher.logs)
	return out
}

// DetectGameAppID tries to read the AppID from a game's steam_appid.txt (either
// next to the executable or inside steam_settings). Returns "" when unknown.
func (a *App) DetectGameAppID(exePath string) string {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return ""
	}
	dir := exePath
	if info, err := os.Stat(exePath); err == nil && !info.IsDir() {
		dir = filepath.Dir(exePath)
	}
	candidates := []string{
		filepath.Join(dir, "steam_appid.txt"),
		filepath.Join(dir, "steam_settings", "steam_appid.txt"),
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		id := strings.TrimSpace(string(data))
		if isDigits(id) {
			return id
		}
	}
	return ""
}

// wireLauncherEvents forwards launcher logs and state changes to the frontend.
func (a *App) wireLauncherEvents() {
	a.launcher.setLogFn(func(entry LauncherLogEntry) {
		if a.app != nil {
			a.app.Event.Emit("online:launcher:log", entry)
		}
	})
	a.launcher.setStateFn(func(result LauncherResult) {
		if a.app != nil {
			a.app.Event.Emit("online:launcher:state", result)
		}
	})
}

// wireOnlineFixEvents forwards OnlineFix log lines to the frontend.
func (a *App) wireOnlineFixEvents() {
	a.onlinefix.setLogFn(func(entry OnlineFixLogEntry) {
		if a.app != nil {
			a.app.Event.Emit("onlinefix:log", entry)
		}
	})
}

// launchDLL implements the DLL injection mode.
func (s *launcherService) launchDLL(exePath string, appID string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "请先选择游戏可执行文件"}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在"}
	}
	if appID == "" {
		appID = "480"
	}
	if !isDigits(appID) {
		return LauncherResult{Success: false, Message: "AppID 必须为数字"}
	}

	if err := s.begin(LauncherModeDLL); err != nil {
		return LauncherResult{Success: false, Message: err.Error(), Running: true}
	}
	s.emitState()
	go s.runDLLService(exePath, appID)
	return LauncherResult{
		Success: true,
		Message: "DLL 注入联机服务已启动",
		Running: true,
		Mode:    string(LauncherModeDLL),
	}
}

func (s *launcherService) runDLLService(exePath string, appID string) {
	defer s.finish()
	s.log("-> 启动 DLL 注入联机 | AppID: "+appID, "info")

	steamPath := s.getSteamPath()
	if steamPath == "" {
		s.log("❌ 未检测到 Steam 安装路径，请确认 Steam 已安装", "error")
		return
	}

	libs := s.getLibraryPaths(steamPath)
	s.log(fmt.Sprintf("-> 检测到 %d 个 Steam 库目录", len(libs)), "info")

	targets := s.scanSteamAPIs(libs)
	if len(targets) == 0 {
		s.log("❌ 未找到可用的 steam_api(64).dll，请确认 Steam 已安装 Spacewar 或任意 Steam 游戏", "error")
		return
	}
	s.log(fmt.Sprintf("-> 找到 %d 个候选联机组件", len(targets)), "info")

	originalCWD, _ := os.Getwd()
	initialized := false
	for _, dll := range targets {
		if !s.isActive() {
			return
		}
		s.log("-> 尝试组件: "+dll, "info")

		cacheDir, err := os.MkdirTemp("", "FluentInstall_Online_")
		if err != nil {
			s.log("   ❌ 创建缓存目录失败: "+err.Error(), "error")
			continue
		}
		dest := filepath.Join(cacheDir, filepath.Base(dll))
		if err := copyFile(dll, dest); err != nil {
			s.log("   ❌ 复制 DLL 失败: "+err.Error(), "error")
			_ = os.RemoveAll(cacheDir)
			continue
		}
		if err := os.WriteFile(filepath.Join(cacheDir, "steam_appid.txt"), []byte(appID), 0644); err != nil {
			s.log("   ❌ 写入 steam_appid.txt 失败: "+err.Error(), "error")
			_ = os.RemoveAll(cacheDir)
			continue
		}

		handle, err := s.initSteamAPI(dest, cacheDir, dll, steamPath)
		if err != nil {
			s.log("   ❌ "+err.Error(), "warning")
			_ = os.RemoveAll(cacheDir)
			continue
		}

		s.mu.Lock()
		if !s.active {
			s.mu.Unlock()
			_ = callProc(handle, "SteamAPI_Shutdown")
			_ = windows.FreeLibrary(handle)
			_ = os.RemoveAll(cacheDir)
			return
		}
		s.dllHandle = handle
		s.cacheDir = cacheDir
		s.mu.Unlock()
		s.log("✅ Steam API 连接成功", "success")
		initialized = true
		break
	}

	if originalCWD != "" {
		_ = os.Chdir(originalCWD)
	}
	if !initialized {
		s.log("❌ 所有 DLL 均无法连接 Steam，请确认 Steam 已登录后重试", "error")
		return
	}

	if err := s.startGameProcess(exePath, appID, nil); err != nil {
		s.log("❌ 启动游戏失败: "+err.Error(), "error")
		return
	}

	s.log("-> ⏳ 服务运行中，关闭游戏后自动停止...", "info")
	s.waitForGameOrStop()
}

// initSteamAPI loads the cached steam_api DLL with the cache directory as the
// working directory so SteamAPI_Init reads the steam_appid.txt written there.
//
// Two details matter:
//   - SteamAPI_Init resolves steam_appid.txt against the process CWD, so the
//     old code (which never changed directory) always connected with the wrong
//     AppID.
//   - Some third-party steam_api builds load sibling DLLs dynamically, so the
//     original game directory and the Steam root are added to the DLL search
//     path while loading.
func (s *launcherService) initSteamAPI(destDLL, cacheDir, sourceDLL, steamPath string) (windows.Handle, error) {
	originalCWD, _ := os.Getwd()
	_ = windows.SetDllDirectory(filepath.Dir(sourceDLL))
	defer windows.SetDllDirectory("")

	// steam_api64.dll loads steamclient64.dll from the Steam root. PATH is part
	// of the default LoadLibrary search order, so prepend both directories.
	originalPath := os.Getenv("PATH")
	searchDirs := []string{filepath.Dir(sourceDLL)}
	if steamPath != "" && isDir(steamPath) {
		searchDirs = append(searchDirs, steamPath)
	}
	if originalPath != "" {
		searchDirs = append(searchDirs, originalPath)
	}
	_ = os.Setenv("PATH", strings.Join(searchDirs, string(os.PathListSeparator)))
	defer func() { _ = os.Setenv("PATH", originalPath) }()

	if err := os.Chdir(cacheDir); err != nil {
		return 0, fmt.Errorf("切换工作目录失败: %w", err)
	}
	defer func() {
		if originalCWD != "" {
			_ = os.Chdir(originalCWD)
		}
	}()

	handle, err := windows.LoadLibraryEx(destDLL, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		return 0, fmt.Errorf("DLL 加载失败: %w", err)
	}
	if err := callProc(handle, "SteamAPI_Init"); err != nil {
		_ = windows.FreeLibrary(handle)
		return 0, errors.New("Steam API 初始化失败，尝试下一个组件")
	}
	return handle, nil
}

// launchBAT starts the game with SteamAppId/SteamGameId environment variables.
// A convenience .bat file is still written next to the executable.
func (s *launcherService) launchBAT(exePath string, appID string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件"}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在"}
	}
	if appID == "" {
		appID = "480"
	}
	if !isDigits(appID) {
		return LauncherResult{Success: false, Message: "AppID 必须为数字"}
	}

	workDir := filepath.Dir(exePath)
	batPath := filepath.Join(workDir, "Cai_Inject_Start.bat")
	content := fmt.Sprintf("@echo off\r\nset SteamAppId=%s\r\nset SteamGameId=%s\r\nstart \"\" \"%s\"\r\nexit\r\n",
		appID, appID, filepath.Base(exePath))
	if err := os.WriteFile(batPath, []byte(content), 0644); err != nil {
		return LauncherResult{Success: false, Message: "生成 BAT 脚本失败: " + err.Error()}
	}

	if err := s.begin(LauncherModeBAT); err != nil {
		return LauncherResult{Success: false, Message: err.Error(), Running: true}
	}
	s.emitState()
	go s.runBATService(exePath, appID)
	return LauncherResult{
		Success: true,
		Message: "游戏已通过 BAT 环境变量启动 (AppID: " + appID + ")",
		Running: true,
		Mode:    string(LauncherModeBAT),
	}
}

func (s *launcherService) runBATService(exePath, appID string) {
	defer s.finish()
	s.log("-> 启动 BAT 环境变量联机 | AppID: "+appID, "info")
	s.log("-> 已生成启动脚本: "+filepath.Join(filepath.Dir(exePath), "Cai_Inject_Start.bat"), "info")
	if err := s.startGameProcess(exePath, appID, nil); err != nil {
		s.log("❌ 启动游戏失败: "+err.Error(), "error")
		return
	}
	s.log("-> ⏳ 等待游戏关闭...", "info")
	s.waitForGameOrStop()
}

// launchChanger modifies steam_appid.txt, launches the game, and restores the
// original AppID on exit. When the file is missing it is created temporarily
// instead of failing outright.
func (s *launcherService) launchChanger(exePath string, appID string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件"}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在"}
	}
	if appID == "" {
		appID = "480"
	}
	if !isDigits(appID) {
		return LauncherResult{Success: false, Message: "AppID 必须为数字"}
	}

	if err := s.begin(LauncherModeChanger); err != nil {
		return LauncherResult{Success: false, Message: err.Error(), Running: true}
	}
	s.emitState()
	go s.runChangerService(exePath, appID)
	return LauncherResult{
		Success: true,
		Message: "AppID Changer 服务已启动",
		Running: true,
		Mode:    string(LauncherModeChanger),
	}
}

func (s *launcherService) runChangerService(exePath, appID string) {
	defer s.finish()
	s.log("-> 启动 AppID Changer 联机 | AppID: "+appID, "info")

	workDir := filepath.Dir(exePath)
	txtPath := filepath.Join(workDir, "steam_appid.txt")

	original, err := os.ReadFile(txtPath)
	created := false
	if err != nil {
		if !os.IsNotExist(err) {
			s.log("❌ 读取原始 AppID 失败: "+err.Error(), "error")
			return
		}
		created = true
		s.log("-> 未找到 steam_appid.txt，已创建临时文件", "warning")
	}

	s.mu.Lock()
	s.appidTxtPath = txtPath
	s.originalAppID = strings.TrimSpace(string(original))
	s.appidTxtNew = created
	s.mu.Unlock()

	if !created {
		s.log("-> 原始 AppID: "+s.originalAppID, "info")
	}
	if err := os.WriteFile(txtPath, []byte(appID), 0644); err != nil {
		s.log("❌ 写入新 AppID 失败: "+err.Error(), "error")
		return
	}
	s.log("-> 已修改 AppID 为: "+appID, "success")

	if err := s.startGameProcess(exePath, appID, nil); err != nil {
		s.log("❌ 启动游戏失败: "+err.Error(), "error")
		return
	}

	s.log("-> ⏳ 等待游戏关闭...", "info")
	s.waitForGameOrStop()
}

// launchGoldberg deploys the bundled Goldberg emulator and launches the game.
func (s *launcherService) launchGoldberg(exePath string, appID string, useExperimental bool) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件"}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在"}
	}
	if appID == "" {
		appID = "480"
	}
	if !isDigits(appID) {
		return LauncherResult{Success: false, Message: "AppID 必须为数字"}
	}
	if len(goldbergRegularX64) == 0 && len(goldbergRegularX86) == 0 {
		return LauncherResult{Success: false, Message: "内置 Goldberg 模拟器不可用"}
	}

	if err := s.begin(LauncherModeGoldberg); err != nil {
		return LauncherResult{Success: false, Message: err.Error(), Running: true}
	}
	s.emitState()
	go s.runGoldbergService(exePath, appID, useExperimental)
	return LauncherResult{
		Success: true,
		Message: "Goldberg 局域网联机服务已启动",
		Running: true,
		Mode:    string(LauncherModeGoldberg),
	}
}

func (s *launcherService) runGoldbergService(exePath, appID string, useExperimental bool) {
	defer s.finish()
	modeText := "常规"
	if useExperimental {
		modeText = "实验"
	}
	s.log("-> 启动 Goldberg 局域网联机 | AppID: "+appID+" | 模式: "+modeText, "info")

	is64, err := peIs64Bit(exePath)
	if err != nil {
		// Fall back to the OS architecture when the exe cannot be parsed.
		is64 = isSystem64()
	}
	dllName := "steam_api.dll"
	data := goldbergRegularX86
	if useExperimental {
		data = goldbergExperimentalX86
	}
	if is64 {
		dllName = "steam_api64.dll"
		data = goldbergRegularX64
		if useExperimental {
			data = goldbergExperimentalX64
		}
	}
	if len(data) == 0 {
		s.log("❌ 对应架构的 Goldberg DLL 不可用", "error")
		return
	}

	workDir := filepath.Dir(exePath)
	target := filepath.Join(workDir, dllName)
	backup := target + ".fi_backup"
	hadOriginal := fileExists(target)
	if hadOriginal && !fileExists(backup) {
		if err := copyFile(target, backup); err != nil {
			s.log("❌ 备份 "+dllName+" 失败: "+err.Error(), "error")
			return
		}
		s.log("-> 已备份原 "+dllName, "info")
	}
	if err := os.WriteFile(target, data, 0644); err != nil {
		s.log("❌ 写入 Goldberg DLL 失败: "+err.Error(), "error")
		return
	}
	s.mu.Lock()
	s.goldbergItems = append(s.goldbergItems, goldbergRestoreItem{
		Target:      target,
		Backup:      backup,
		HadOriginal: hadOriginal,
	})
	s.mu.Unlock()
	s.log("✅ 已应用 Goldberg 模拟器: "+dllName, "success")

	// Goldberg reads the AppID from steam_appid.txt next to the game or inside
	// steam_settings. Write both so retail scripts and emulator builds agree.
	if err := os.WriteFile(filepath.Join(workDir, "steam_appid.txt"), []byte(appID), 0644); err != nil {
		s.log("⚠ 写入 steam_appid.txt 失败: "+err.Error(), "warning")
	}
	settingsDir := filepath.Join(workDir, "steam_settings")
	if err := os.MkdirAll(settingsDir, 0755); err == nil {
		if err := os.WriteFile(filepath.Join(settingsDir, "steam_appid.txt"), []byte(appID), 0644); err != nil {
			s.log("⚠ 写入 steam_settings/steam_appid.txt 失败: "+err.Error(), "warning")
		}
	}

	if err := s.startGameProcess(exePath, appID, nil); err != nil {
		s.log("❌ 启动游戏失败: "+err.Error(), "error")
		return
	}
	s.log("-> ⏳ 等待游戏关闭，退出后将自动还原原始 DLL...", "info")
	s.waitForGameOrStop()
}

// launchArgs launches the game with custom command-line arguments.
func (s *launcherService) launchArgs(exePath string, appID string, args string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	args = strings.TrimSpace(args)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件"}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在"}
	}
	if appID == "" {
		appID = "480"
	}
	if !isDigits(appID) {
		return LauncherResult{Success: false, Message: "AppID 必须为数字"}
	}

	if err := s.begin(LauncherModeArgs); err != nil {
		return LauncherResult{Success: false, Message: err.Error(), Running: true}
	}
	s.emitState()
	go s.runArgsService(exePath, appID, splitCommandLine(args))
	return LauncherResult{
		Success: true,
		Message: "已使用自定义参数启动游戏",
		Running: true,
		Mode:    string(LauncherModeArgs),
	}
}

func (s *launcherService) runArgsService(exePath, appID string, args []string) {
	defer s.finish()
	s.log("-> 启动参数联机 | AppID: "+appID+" | 参数: "+strings.Join(args, " "), "info")
	if err := s.startGameProcess(exePath, appID, args); err != nil {
		s.log("❌ 启动游戏失败: "+err.Error(), "error")
		return
	}
	s.log("-> ⏳ 等待游戏关闭...", "info")
	s.waitForGameOrStop()
}

// restoreGoldbergAt restores steam_api DLLs left behind by an interrupted
// Goldberg session.
func (s *launcherService) restoreGoldbergAt(exePath string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件"}
	}
	dir := exePath
	if info, err := os.Stat(exePath); err == nil && !info.IsDir() {
		dir = filepath.Dir(exePath)
	}
	restored := 0
	for _, name := range []string{"steam_api64.dll", "steam_api.dll"} {
		target := filepath.Join(dir, name)
		backup := target + ".fi_backup"
		if !fileExists(backup) {
			continue
		}
		if err := copyFile(backup, target); err != nil {
			return LauncherResult{Success: false, Message: "还原 " + name + " 失败: " + err.Error()}
		}
		_ = os.Remove(backup)
		restored++
		s.log("✅ 已还原 "+name, "success")
	}
	if restored == 0 {
		return LauncherResult{Success: true, Message: "没有需要还原的 Goldberg DLL"}
	}
	return LauncherResult{Success: true, Message: fmt.Sprintf("已还原 %d 个 Steam API DLL", restored)}
}

// startGameProcess launches the game with the online environment variables.
func (s *launcherService) startGameProcess(exePath string, appID string, args []string) error {
	if !s.isActive() {
		return errors.New("联机服务已停止")
	}
	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	cmd.Env = append(os.Environ(), "SteamAppId="+appID, "SteamGameId="+appID)
	if err := cmd.Start(); err != nil {
		return err
	}

	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		_ = cmd.Process.Kill()
		return errors.New("联机服务已停止")
	}
	s.appProc = cmd.Process
	s.mu.Unlock()
	s.log(fmt.Sprintf("-> 启动游戏: %s (PID: %d)", filepath.Base(exePath), cmd.Process.Pid), "success")
	s.emitState()
	return nil
}

// waitForGameOrStop waits until the game exits or the user stops the service.
func (s *launcherService) waitForGameOrStop() {
	s.mu.Lock()
	proc := s.appProc
	s.mu.Unlock()

	if proc == nil {
		// Service-only mode (no game yet): stay alive until Stop is called.
		for s.isActive() {
			time.Sleep(300 * time.Millisecond)
		}
		return
	}

	_, _ = proc.Wait()
	if s.isActive() {
		s.log("-> 游戏已关闭", "info")
	}
}

func (s *launcherService) finish() {
	s.log("-> 联机服务停止", "info")
	s.Stop()
}

// getSteamPath returns the configured or registry Steam installation path.
func (s *launcherService) getSteamPath() string {
	if custom := s.getCustomSteamPath(); custom != "" && isDir(custom) {
		return custom
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	path, _, err := key.GetStringValue("SteamPath")
	if err != nil {
		return ""
	}
	return path
}

func (s *launcherService) getCustomSteamPath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(cwd, "config", "config.json"))
	if err != nil {
		return ""
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	val, ok := cfg["Custom_Steam_Path"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

func (s *launcherService) getLibraryPaths(steamPath string) []string {
	paths := make(map[string]struct{})
	if steamPath != "" && isDir(steamPath) {
		paths[steamPath] = struct{}{}
	}

	candidates := []string{
		filepath.Join(steamPath, "config", "libraryfolders.vdf"),
		filepath.Join(steamPath, "steamapps", "libraryfolders.vdf"),
	}
	for _, vdf := range candidates {
		data, err := os.ReadFile(vdf)
		if err != nil {
			continue
		}
		re := regexp.MustCompile(`"path"\s+"(.+?)"`)
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			p := strings.ReplaceAll(m[1], "\\\\", "\\")
			if isDir(p) {
				paths[p] = struct{}{}
			}
		}
		break
	}

	out := make([]string, 0, len(paths))
	for p := range paths {
		out = append(out, p)
	}
	return out
}

// scanSteamAPIs finds steam_api DLLs exporting SteamAPI_Init. Strategy 1
// prefers Spacewar (the official 480 test app), strategy 2 scans installed
// games up to a shallow depth as a fallback.
func (s *launcherService) scanSteamAPIs(libs []string) []string {
	target := "steam_api64.dll"
	if !isSystem64() {
		target = "steam_api.dll"
	}

	seen := make(map[string]struct{})
	results := make([]string, 0, 15)
	add := func(path string) bool {
		key := strings.ToLower(path)
		if _, ok := seen[key]; ok {
			return false
		}
		if !peHasExport(path, "SteamAPI_Init") {
			return false
		}
		seen[key] = struct{}{}
		results = append(results, path)
		return true
	}

	// Strategy 1: Spacewar, the canonical 480 component.
	for _, lib := range libs {
		spacewar := filepath.Join(lib, "steamapps", "common", "Spacewar")
		if !isDir(spacewar) {
			continue
		}
		_ = filepath.WalkDir(spacewar, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(d.Name(), target) && add(path) {
				s.log("-> [策略1] 找到 Spacewar 联机组件", "info")
			}
			if len(results) >= 15 {
				return filepath.SkipAll
			}
			return nil
		})
		if len(results) >= 15 {
			return results
		}
	}

	// Strategy 2: shallow scan of installed games.
	skipWords := []string{"crack", "fix", "emu", "goldberg", "smartsteam"}
	for _, lib := range libs {
		root := filepath.Join(lib, "steamapps", "common")
		if !isDir(root) {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			if d.IsDir() {
				if rel == "." {
					return nil
				}
				if strings.Count(rel, string(os.PathSeparator)) >= 3 {
					return filepath.SkipDir
				}
				lower := strings.ToLower(rel)
				for _, bad := range skipWords {
					if strings.Contains(lower, bad) {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !strings.EqualFold(d.Name(), target) {
				return nil
			}
			if strings.Count(rel, string(os.PathSeparator)) > 3 {
				return nil
			}
			if add(path) {
				s.log("-> [策略2] 找到备用联机组件: "+filepath.Base(filepath.Dir(path)), "info")
			}
			if len(results) >= 15 {
				return filepath.SkipAll
			}
			return nil
		})
		if len(results) >= 15 {
			break
		}
	}

	return results
}

func callProc(handle windows.Handle, name string) error {
	proc, err := windows.GetProcAddress(handle, name)
	if err != nil {
		return err
	}
	r1, _, _ := syscall.SyscallN(proc)
	if r1 == 0 {
		return fmt.Errorf("%s returned 0", name)
	}
	return nil
}

func isSystem64() bool {
	return os.Getenv("PROCESSOR_ARCHITEW6432") == "AMD64" || os.Getenv("PROCESSOR_ARCHITECTURE") == "AMD64"
}

// splitCommandLine splits a Windows-style command line into arguments,
// honouring double quotes and escaped quotes.
func splitCommandLine(s string) []string {
	var args []string
	var current strings.Builder
	inQuotes := false
	flush := func() {
		if current.Len() > 0 {
			args = append(args, current.String())
			current.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '"':
			inQuotes = !inQuotes
		case ch == '\\' && i+1 < len(s) && s[i+1] == '"':
			current.WriteByte('"')
			i++
		case !inQuotes && (ch == ' ' || ch == '\t'):
			flush()
		default:
			current.WriteByte(ch)
		}
	}
	flush()
	return args
}
