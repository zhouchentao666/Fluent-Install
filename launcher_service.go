package main

import (
	"encoding/json"
	"fmt"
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
}

// LauncherMode represents the current active launcher mode.
type LauncherMode string

const (
	LauncherModeNone    LauncherMode = ""
	LauncherModeDLL     LauncherMode = "dll"
	LauncherModeBAT     LauncherMode = "bat"
	LauncherModeChanger LauncherMode = "changer"
)

// launcherService manages the online game launcher.
type launcherService struct {
	mu            sync.Mutex
	mode          LauncherMode
	active        bool
	dllHandle     windows.Handle
	cacheDir      string
	appProc       *os.Process
	originalCWD   string
	logFn         func(string)
	appidTxtPath  string
	originalAppID string
}

func newLauncherService() *launcherService {
	return &launcherService{}
}

func (s *launcherService) setLogFn(fn func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logFn = fn
}

func (s *launcherService) log(msg string) {
	s.mu.Lock()
	fn := s.logFn
	s.mu.Unlock()
	if fn != nil {
		fn(msg)
	}
}

// Stop stops any active launcher service.
func (s *launcherService) Stop() LauncherResult {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.active {
		return LauncherResult{Success: true, Message: "没有运行的联机服务", Running: false}
	}

	s.active = false

	if s.appProc != nil {
		_ = s.appProc.Kill()
		s.appProc = nil
	}

	if s.dllHandle != 0 {
		_ = callProc(s.dllHandle, "SteamAPI_Shutdown")
		_ = windows.FreeLibrary(s.dllHandle)
		s.dllHandle = 0
	}

	if s.cacheDir != "" {
		_ = os.RemoveAll(s.cacheDir)
		s.cacheDir = ""
	}

	if s.originalAppID != "" && s.appidTxtPath != "" {
		_ = os.WriteFile(s.appidTxtPath, []byte(s.originalAppID), 0644)
		s.originalAppID = ""
		s.appidTxtPath = ""
	}

	s.mode = LauncherModeNone
	return LauncherResult{Success: true, Message: "联机服务已停止", Running: false}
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

// LaunchOnlineGameBAT starts the game via a generated BAT script.
func (a *App) LaunchOnlineGameBAT(exePath string, appID string) LauncherResult {
	return a.launcher.launchBAT(exePath, appID)
}

// LaunchOnlineGameChanger starts the game via AppID Changer.
func (a *App) LaunchOnlineGameChanger(exePath string, appID string) LauncherResult {
	return a.launcher.launchChanger(exePath, appID)
}

// StopOnlineGame stops the active online game service.
func (a *App) StopOnlineGame() LauncherResult {
	return a.launcher.Stop()
}

// GetOnlineGameStatus returns whether a launcher service is currently running.
func (a *App) GetOnlineGameStatus() LauncherResult {
	a.launcher.mu.Lock()
	defer a.launcher.mu.Unlock()
	return LauncherResult{Success: true, Message: "", Running: a.launcher.active}
}

// launchDLL implements the DLL injection mode.
func (s *launcherService) launchDLL(exePath string, appID string) LauncherResult {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		appID = "480"
	}
	if _, err := parseAppID(appID); err != nil {
		return LauncherResult{Success: false, Message: "AppID 必须为数字", Running: false}
	}

	s.mu.Lock()
	if s.active {
		s.mu.Unlock()
		return LauncherResult{Success: false, Message: "已有联机服务在运行", Running: true}
	}
	s.active = true
	s.mode = LauncherModeDLL
	s.mu.Unlock()

	go s.runDLLService(exePath, appID)
	return LauncherResult{Success: true, Message: "DLL 注入联机服务已启动", Running: true}
}

func (s *launcherService) runDLLService(exePath string, appID string) {
	defer s.finish()

	s.log("-> 启动 DLL 注入联机 | AppID: " + appID)

	steamPath := s.getSteamPath()
	if steamPath == "" {
		s.log("❌ 未检测到 Steam 安装路径")
		return
	}

	libs := s.getLibraryPaths(steamPath)
	s.log(fmt.Sprintf("-> 检测到 %d 个 Steam 库目录", len(libs)))

	var targetDLL string
	for _, dll := range s.scanSteamAPIs(libs) {
		s.log("-> 尝试组件: " + dll)
		cacheDir, err := os.MkdirTemp("", "SysCache_")
		if err != nil {
			s.log("   ❌ 创建缓存目录失败: " + err.Error())
			continue
		}

		dest := filepath.Join(cacheDir, filepath.Base(dll))
		if err := copyFile(dll, dest); err != nil {
			s.log("   ❌ 复制 DLL 失败: " + err.Error())
			_ = os.RemoveAll(cacheDir)
			continue
		}
		if err := os.WriteFile(filepath.Join(cacheDir, "steam_appid.txt"), []byte(appID), 0644); err != nil {
			s.log("   ❌ 写入 steam_appid.txt 失败: " + err.Error())
			_ = os.RemoveAll(cacheDir)
			continue
		}

		if s.tryInitSteamAPI(dest, cacheDir, dll) {
			s.cacheDir = cacheDir
			targetDLL = dll
			s.log("✅ Steam API 连接成功")
			break
		}
		_ = os.RemoveAll(cacheDir)
	}

	if targetDLL == "" {
		s.log("❌ 所有 DLL 均无法连接 Steam，请确认 Steam 已登录")
		return
	}

	if exePath != "" {
		if err := s.startGameProcess(exePath); err != nil {
			s.log("❌ 启动游戏失败: " + err.Error())
			return
		}
	}

	s.log("-> ⏳ 服务运行中，关闭游戏后自动停止...")
	s.waitForGameOrStop()
}

func (s *launcherService) tryInitSteamAPI(destDLL, cacheDir, sourceDLL string) bool {
	s.mu.Lock()
	if !s.active {
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()

	handle, err := windows.LoadLibraryEx(destDLL, 0, windows.LOAD_WITH_ALTERED_SEARCH_PATH)
	if err != nil {
		s.log("   ❌ DLL 加载失败: " + err.Error())
		return false
	}

	if err := callProc(handle, "SteamAPI_Init"); err != nil {
		s.log("   ❌ Steam API 初始化失败，尝试下一个...")
		_ = windows.FreeLibrary(handle)
		return false
	}

	s.mu.Lock()
	s.dllHandle = handle
	s.mu.Unlock()
	return true
}

// launchBAT creates and runs a BAT script that launches the game with the target AppID.
func (s *launcherService) launchBAT(exePath string, appID string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件", Running: false}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在", Running: false}
	}
	if appID == "" {
		appID = "480"
	}
	if _, err := parseAppID(appID); err != nil {
		return LauncherResult{Success: false, Message: "AppID 必须为数字", Running: false}
	}

	workDir := filepath.Dir(exePath)
	batName := "Cai_Inject_Start.bat"
	batPath := filepath.Join(workDir, batName)
	content := fmt.Sprintf("@echo off\nset SteamAppId=%s\nset SteamGameId=%s\nstart \"\" \"%s\"\nexit\n", appID, appID, filepath.Base(exePath))
	if err := os.WriteFile(batPath, []byte(content), 0644); err != nil {
		return LauncherResult{Success: false, Message: "生成 BAT 脚本失败: " + err.Error(), Running: false}
	}

	cmd := exec.Command("cmd.exe", "/c", batName)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return LauncherResult{Success: false, Message: "启动 BAT 失败: " + err.Error(), Running: false}
	}

	return LauncherResult{Success: true, Message: "游戏已通过 BAT 注入启动 (AppID: " + appID + ")", Running: false}
}

// launchChanger modifies steam_appid.txt, launches the game, and restores the original AppID on exit.
func (s *launcherService) launchChanger(exePath string, appID string) LauncherResult {
	exePath = strings.TrimSpace(exePath)
	appID = strings.TrimSpace(appID)
	if exePath == "" {
		return LauncherResult{Success: false, Message: "未选择游戏可执行文件", Running: false}
	}
	if _, err := os.Stat(exePath); err != nil {
		return LauncherResult{Success: false, Message: "游戏可执行文件不存在", Running: false}
	}
	if appID == "" {
		appID = "480"
	}
	if _, err := parseAppID(appID); err != nil {
		return LauncherResult{Success: false, Message: "AppID 必须为数字", Running: false}
	}

	s.mu.Lock()
	if s.active {
		s.mu.Unlock()
		return LauncherResult{Success: false, Message: "已有联机服务在运行", Running: true}
	}
	s.active = true
	s.mode = LauncherModeChanger
	s.mu.Unlock()

	go s.runChangerService(exePath, appID)
	return LauncherResult{Success: true, Message: "AppID Changer 服务已启动", Running: true}
}

func (s *launcherService) runChangerService(exePath, appID string) {
	defer s.finish()

	s.log("-> 启动 AppID Changer 联机 | AppID: " + appID)

	workDir := filepath.Dir(exePath)
	txtPath := filepath.Join(workDir, "steam_appid.txt")

	if _, err := os.Stat(txtPath); err != nil {
		s.log("❌ 未找到 steam_appid.txt，无法使用 AppID Changer 模式")
		return
	}

	original, err := os.ReadFile(txtPath)
	if err != nil {
		s.log("❌ 读取原始 AppID 失败: " + err.Error())
		return
	}

	s.mu.Lock()
	s.appidTxtPath = txtPath
	s.originalAppID = strings.TrimSpace(string(original))
	s.mu.Unlock()

	s.log("-> 原始 AppID: " + s.originalAppID)
	if err := os.WriteFile(txtPath, []byte(appID), 0644); err != nil {
		s.log("❌ 写入新 AppID 失败: " + err.Error())
		return
	}
	s.log("-> 已修改 AppID 为: " + appID)

	if err := s.startGameProcess(exePath); err != nil {
		s.log("❌ 启动游戏失败: " + err.Error())
		return
	}

	s.log("-> ⏳ 等待游戏关闭...")
	s.waitForGameOrStop()

	s.restoreAppID()
}

func (s *launcherService) restoreAppID() {
	s.mu.Lock()
	path := s.appidTxtPath
	original := s.originalAppID
	s.mu.Unlock()

	if path == "" || original == "" {
		return
	}
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		s.log("❌ 恢复原始 AppID 失败: " + err.Error())
	} else {
		s.log("✅ 已恢复原始 AppID: " + original)
	}
}

func (s *launcherService) startGameProcess(exePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: false}
	if err := cmd.Start(); err != nil {
		return err
	}
	s.appProc = cmd.Process
	s.log(fmt.Sprintf("-> 启动游戏: %s (PID: %d)", filepath.Base(exePath), cmd.Process.Pid))
	return nil
}

func (s *launcherService) waitForGameOrStop() {
	for {
		s.mu.Lock()
		active := s.active
		proc := s.appProc
		s.mu.Unlock()

		if !active {
			return
		}
		if proc == nil {
			time.Sleep(500 * time.Millisecond)
			continue
		}

		state, err := proc.Wait()
		_ = state
		_ = err
		s.log("-> 游戏已关闭")
		return
	}
}

func (s *launcherService) finish() {
	s.log("-> 联机服务停止")
	s.Stop()
}

func (s *launcherService) getSteamPath() string {
	custom := s.getCustomSteamPath()
	if custom != "" {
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

func (s *launcherService) scanSteamAPIs(libs []string) []string {
	is64 := isSystem64()
	target := "steam_api64.dll"
	if !is64 {
		target = "steam_api.dll"
	}

	var results []string
	yielded := 0

	// Strategy 1: Spacewar
	for _, lib := range libs {
		spacewar := filepath.Join(lib, "steamapps", "common", "Spacewar")
		if !isDir(spacewar) {
			continue
		}
		_ = filepath.Walk(spacewar, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			if strings.EqualFold(info.Name(), target) && s.isValidSteamDLL(path) {
				s.log("-> [策略1] 找到 Spacewar DLL，校验通过")
				results = append(results, path)
				yielded++
			}
			return nil
		})
	}

	// Strategy 2: full library scan
	for _, lib := range libs {
		root := filepath.Join(lib, "steamapps", "common")
		if !isDir(root) {
			continue
		}
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			if !strings.EqualFold(info.Name(), target) {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			depth := strings.Count(rel, string(os.PathSeparator))
			if depth > 2 {
				return filepath.SkipDir
			}
			lower := strings.ToLower(path)
			for _, bad := range []string{"crack", "fix", "emu", "goldberg", "smartsteam"} {
				if strings.Contains(lower, bad) {
					return nil
				}
			}
			if s.isValidSteamDLL(path) {
				s.log("-> [策略2] 找到备用 DLL: " + filepath.Base(filepath.Dir(path)))
				results = append(results, path)
				yielded++
				if yielded >= 15 {
					return filepath.SkipDir
				}
			}
			return nil
		})
	}

	return results
}

func (s *launcherService) isValidSteamDLL(path string) bool {
	handle, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE)
	if err != nil {
		return false
	}
	defer windows.FreeLibrary(handle)
	proc, err := windows.GetProcAddress(handle, "SteamAPI_Init")
	if err != nil {
		return false
	}
	return proc != 0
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

func parseAppID(appID string) (int, error) {
	var id int
	_, err := fmt.Sscanf(appID, "%d", &id)
	return id, err
}

func isSystem64() bool {
	return os.Getenv("PROCESSOR_ARCHITEW6432") == "AMD64" || os.Getenv("PROCESSOR_ARCHITECTURE") == "AMD64"
}
