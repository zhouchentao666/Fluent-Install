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
	EntryKind     string   `json:"entry_kind"` // "classic"（根目录 dwmapi/version）/"modern"（bin dwmapi / winmm）/""（无入口）
	Version       string   `json:"version"`
}

// ostKernelScanFiles 返回状态/占用检查需要扫描的内核文件（相对 Steam 根目录）。
func ostKernelScanFiles() []string {
	return []string{
		"OpenSteamTool.dll", "xinput1_4.dll",
		ostEntryDwmapi, ostEntryVersion, ostEntryWinmm,
		filepath.Join(ostSteamBinDir, ostEntryDwmapi),
	}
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
	for _, dll := range ostKernelScanFiles() {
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
	// ZSteamTool 内核没有注入入口 DLL，注入方式标记为 none；版本号读其 DLL 版本资源。
	if a.ostKernelVariant() == "ztool" {
		status.InjectionMode = "none"
		if v := a.ztoolLocalVersion(); v != "" {
			status.Version = v
		} else {
			status.Version = a.ostLocalVersion()
		}
	} else {
		status.InjectionMode = a.ostEntryState(steamPath)
		status.EntryKind = ostEntryLayout(steamPath)
		status.Version = a.ostLocalVersion()
	}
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
	for _, dll := range ostKernelScanFiles() {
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

	// 云端优先：自动下载并安装最新版。
	// 注：classic 形态包会在安装时删除 opensteamtool.toml（回到默认 config/lua
	// 路径），modern 形态包（1.5.1+）则保留/补写该文件，见 installFromOSTZip。
	info := a.CheckOSTUpdate()
	if info.Error == "" && info.DownloadURL != "" && info.RemoteVersion != "" {
		zipData, err := a.downloadOSTReleaseZip(info)
		if err == nil && len(zipData) > 0 {
			result := a.installFromOSTZip(zipData, steamPath, info.RemoteVersion)
			result.Message = "已自动下载并安装最新版 OST 内核（版本 " + info.RemoteVersion + "）"
			return result
		}
	}

	// ZSteamTool 内核只能从其上游云端获取；内置资源是 OST-plus 内核，
	// 回退安装会与所选仓库不符（还会带回入口 DLL），直接失败提示。
	if a.ostKernelVariant() == "ztool" {
		msg := "云端不可用，无法安装 ZSteamTool 内核（其发行包不含在内置资源中）"
		if info.Error != "" {
			msg += "：" + info.Error
		}
		return OSTKernelResult{Success: false, Message: msg}
	}
	// 已装 modern 形态（1.5.1+，dwmapi 在 Steam\bin\ 或 winmm 在根目录）时，
	// 内置 classic 资源会把入口装回根目录打乱形态，直接失败提示。
	if ostEntryLayout(steamPath) == "modern" {
		msg := "云端不可用，无法更新新版内核（内置资源为旧版形态，不适用于当前安装）"
		if info.Error != "" {
			msg += "：" + info.Error
		}
		return OSTKernelResult{Success: false, Message: msg}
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
	for _, dll := range ostKernelScanFiles() {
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
	// 全量清理：根目录内核/入口/停用副本 + Steam\bin\dwmapi.dll + opensteamtool.toml
	for _, rel := range ostKernelFileSet() {
		dest := filepath.Join(steamPath, rel)
		if !fileExists(dest) {
			continue
		}
		if err := os.Remove(dest); err != nil {
			failed = append(failed, rel+" ("+err.Error()+")")
		} else {
			deleted = append(deleted, rel)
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
