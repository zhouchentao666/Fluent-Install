package app

import (
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// ostDLLFS OST 内核 DLL 资源，由 main 包启动时通过 SetAssets 注入。
var ostDLLFS embed.FS

var ostKernelDLLs = []string{"OpenSteamTool.dll", "dwmapi.dll", "xinput1_4.dll"}

// OSTKernelStatus reports the current OST kernel installation state.
type OSTKernelStatus struct {
	Installed     bool     `json:"installed"`
	SteamPath     string   `json:"steam_path"`
	SteamRunning  bool     `json:"steam_running"`
	LockedFiles   []string `json:"locked_files"`
	ExistingFiles []string `json:"existing_files"`
	InjectionMode string   `json:"injection_mode"`
	Version       string   `json:"version"`
}

// OSTKernelResult reports the result of an install/uninstall operation.
type OSTKernelResult struct {
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Files   []string `json:"files"`
	Failed  []string `json:"failed"`
}

// GetOSTKernelStatus returns the current OST kernel installation status.
func (a *App) GetOSTKernelStatus() OSTKernelStatus {
	return a.getOSTKernelStatus()
}

func (a *App) getOSTKernelStatus() OSTKernelStatus {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelStatus{}
	}
	status := OSTKernelStatus{SteamPath: steamPath}
	for _, dll := range ostKernelDLLs {
		dest := filepath.Join(steamPath, dll)
		if fileExists(dest) {
			status.ExistingFiles = append(status.ExistingFiles, dll)
			if dll == "OpenSteamTool.dll" {
				status.Installed = true
			}
			if isFileLocked(dest) {
				status.LockedFiles = append(status.LockedFiles, dll)
			}
		}
	}
	status.SteamRunning = isSteamRunning()
	status.InjectionMode = a.ostEntryState(steamPath)
	status.Version = a.ostLocalVersion()
	return status
}

// InstallOSTKernel installs the OST kernel DLLs into the Steam directory.
// It prefers to automatically download and install the latest version from
// the cloud; the bundled resources are used only when the cloud is unresponsive.
func (a *App) InstallOSTKernel(force bool) OSTKernelResult {
	return a.installOSTKernel(force)
}

func (a *App) installOSTKernel(force bool) OSTKernelResult {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}

	var locked []string
	for _, dll := range ostKernelDLLs {
		dest := filepath.Join(steamPath, dll)
		if fileExists(dest) && isFileLocked(dest) {
			locked = append(locked, dll)
		}
	}
	if len(locked) > 0 {
		if !force {
			return OSTKernelResult{Success: false, Message: "文件被占用，Steam 可能正在运行", Failed: locked}
		}
		if !terminateSteamProcesses() {
			return OSTKernelResult{Success: false, Message: "无法关闭 Steam 进程，请手动关闭后重试"}
		}
		time.Sleep(1000 * time.Millisecond)
	}

	// 安装默认删除 Steam 根目录下的 opensteamtool.toml，回到默认 config/lua 路径。
	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	if fileExists(tomlPath) {
		_ = os.Remove(tomlPath)
	}

	// 云端优先：自动下载并安装最新版。
	info := a.CheckOSTUpdate()
	if info.Error == "" && info.DownloadURL != "" && info.RemoteVersion != "" {
		zipData, err := a.downloadOSTReleaseZip(info)
		if err == nil && len(zipData) > 0 {
			result := a.installFromOSTZip(zipData, steamPath, info.RemoteVersion)
			result.Message = "已自动下载并安装最新版 OST 内核（版本 " + info.RemoteVersion + "）"
			return result
		}
	}

	// 云端无响应：回退到内置资源。
	return a.installOSTKernelLocal()
}

func (a *App) installOSTKernelLocal() OSTKernelResult {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}

	var missing []string
	for _, dll := range ostKernelDLLs {
		src := "resources/dlls/" + dll
		if _, err := ostDLLFS.Open(src); err != nil {
			missing = append(missing, dll)
		}
	}
	if len(missing) > 0 {
		return OSTKernelResult{Success: false, Message: "缺少内置源文件（云端不可用时回退资源缺失）: " + strings.Join(missing, ", ")}
	}

	var installed []string
	var failed []string
	for _, dll := range ostKernelDLLs {
		src := "resources/dlls/" + dll
		dest := filepath.Join(steamPath, dll)
		data, err := ostDLLFS.ReadFile(src)
		if err != nil {
			failed = append(failed, dll+" (读取源文件失败: "+err.Error()+")")
			continue
		}
		if err := os.WriteFile(dest, data, 0644); err != nil {
			failed = append(failed, dll+" (写入失败: "+err.Error()+")")
			continue
		}
		installed = append(installed, dll)
	}

	if len(installed) == 0 {
		return OSTKernelResult{Success: false, Message: "安装失败", Failed: failed}
	}
	msg := fmt.Sprintf("云端不可用，已回退使用内置资源，成功安装 %d 个文件", len(installed))
	if len(failed) > 0 {
		msg += fmt.Sprintf(" (%d 个失败)", len(failed))
	}
	return OSTKernelResult{Success: true, Message: msg, Files: installed, Failed: failed}
}

// UninstallOSTKernel removes the OST kernel DLLs from the Steam directory.
func (a *App) UninstallOSTKernel(force bool) OSTKernelResult {
	return a.uninstallOSTKernel(force)
}

func (a *App) uninstallOSTKernel(force bool) OSTKernelResult {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}

	var locked []string
	for _, dll := range ostKernelDLLs {
		dest := filepath.Join(steamPath, dll)
		if fileExists(dest) && isFileLocked(dest) {
			locked = append(locked, dll)
		}
	}
	if len(locked) > 0 {
		if !force {
			return OSTKernelResult{Success: false, Message: "文件被占用，Steam 可能正在运行", Failed: locked}
		}
		if !terminateSteamProcesses() {
			return OSTKernelResult{Success: false, Message: "无法关闭 Steam 进程，请手动关闭后重试"}
		}
		time.Sleep(1000 * time.Millisecond)
	}

	var deleted []string
	var failed []string
	for _, dll := range ostKernelDLLs {
		dest := filepath.Join(steamPath, dll)
		if !fileExists(dest) {
			continue
		}
		if err := os.Remove(dest); err != nil {
			failed = append(failed, dll+" ("+err.Error()+")")
		} else {
			deleted = append(deleted, dll)
		}
	}

	tomlDest := filepath.Join(steamPath, "opensteamtool.toml")
	if fileExists(tomlDest) {
		if err := os.Remove(tomlDest); err != nil {
			failed = append(failed, "opensteamtool.toml ("+err.Error()+")")
		} else {
			deleted = append(deleted, "opensteamtool.toml")
		}
	}

	if len(deleted) == 0 && len(failed) == 0 {
		return OSTKernelResult{Success: true, Message: "已是干净状态，没有需要清理的内容"}
	}
	msg := fmt.Sprintf("成功清理 %d 个文件", len(deleted))
	if len(failed) > 0 {
		msg += fmt.Sprintf(" (%d 个失败)", len(failed))
	}
	return OSTKernelResult{Success: len(failed) == 0, Message: msg, Files: deleted, Failed: failed}
}

func getSteamInstallPath() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	path, _, err := k.GetStringValue("SteamPath")
	if err != nil {
		return ""
	}
	path = filepath.Clean(path)
	if !fileExists(filepath.Join(path, "steam.exe")) {
		return ""
	}
	return path
}

func isFileLocked(path string) bool {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return true
	}
	_ = f.Close()
	return false
}

func isSteamRunning() bool {
	names := []string{"steam", "steamservice", "steamwebhelper"}
	for _, name := range names {
		if processesRunning(name) {
			return true
		}
	}
	return false
}

func processesRunning(name string) bool {
	cmd := exec.Command("tasklist", "/FI", "IMAGENAME eq "+name+".exe", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), name+".exe")
}

func terminateSteamProcesses() bool {
	names := []string{"steam", "steamservice", "steamwebhelper"}
	for _, name := range names {
		cmd := exec.Command("taskkill", "/F", "/IM", name+".exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
	}
	return true
}
