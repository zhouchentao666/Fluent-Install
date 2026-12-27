package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// OST 内核（OpenSteamTool）增强：远程查询 / 更新 / 注入模式切换 / 第三方内核检测。
// 参考 Fluent-Steam-Lua 的 IOpenSteamToolService 实现。

// OST 上游发布源
const ostGitHubOwner = "pvzcxw"
const ostGitHubRepo = "OpenSteamTool-plus"

// ZSteamTool 内核（hazjy/ZSteamTool）：基于 OpenSteamTool 的解锁器，
// v1.2.4 起移除 dwmapi 代理，仅由 xinput1_4.dll 加载内核（两 DLL 方案）。
const ztoolGitHubOwner = "hazjy"
const ztoolGitHubRepo = "ZSteamTool"

// 注入入口（classic 三选一/modern 二选一）：
// classic（≤1.5.0）：dwmapi 反作弊友好（默认，根目录），version 用于首载隔离（根目录）
// modern（1.5.1+）：dwmapi 放 Steam\bin\（上游推荐），winmm 放根目录（1.5.4+ 备选）
const ostEntryDwmapi = "dwmapi.dll"
const ostEntryVersion = "version.dll"
const ostEntryWinmm = "winmm.dll"

// modern 形态下 dwmapi.dll 的落盘子目录（相对 Steam 根目录）
const ostSteamBinDir = "bin"

// pvzcxw/OpenSteamTool-plus 1.5.x 内核需要 <Steam>\opensteamtool.toml（示例资源名）
const ostExampleTomlResource = "resources/dlls/opensteamtool.example.toml"
const ostTomlName = "opensteamtool.toml"

// 入口停用用后缀：沿用 OST 出厂约定（出厂的 version.dll.disabled 即由此而来）
const ostEntryDisabledSuffix = ".disabled"

// GitHub 加速镜像（第三方前缀代理，按顺序回退，直连始终优先）。
// 任一镜像失效会自动尝试下一个，仅影响速度不影响正确性。
var ghMirrors = []string{
	"https://gh-proxy.org/",
	"https://ghp.ci/",
	"https://ghfast.top/",
	"https://github.moeyy.xyz/",
	"https://ghproxy.net/",
	"https://gh.llkk.cc/",
}

// ghMirrorURLs 返回「直连 + 全部镜像」形式的候选 URL 列表。
func ghMirrorURLs(raw string) []string {
	urls := make([]string, 0, len(ghMirrors)+1)
	urls = append(urls, raw)
	for _, m := range ghMirrors {
		urls = append(urls, m+raw)
	}
	return urls
}

// 内核本体：核心 + 副加载器
var ostKernelBody = []string{"OpenSteamTool.dll", "xinput1_4.dll"}

// 安装包内允许落盘的文件（含出厂即停用的入口副本）
var ostInstallWhitelist = map[string]bool{
	"dwmapi.dll": true, "version.dll": true, "winmm.dll": true,
	"dwmapi.dll.disabled": true, "version.dll.disabled": true, "winmm.dll.disabled": true,
	"xinput1_4.dll": true, "OpenSteamTool.dll": true,
}

// ostKernelFileSet 返回 OST 内核在 Steam 目录中可能存在的全部文件
// （相对 Steam 根目录），供安装前占用检查与卸载清理使用。
func ostKernelFileSet() []string {
	return []string{
		"OpenSteamTool.dll", "xinput1_4.dll",
		ostEntryDwmapi, ostEntryVersion, ostEntryWinmm,
		ostEntryDwmapi + ostEntryDisabledSuffix, ostEntryVersion + ostEntryDisabledSuffix, ostEntryWinmm + ostEntryDisabledSuffix,
		ostTomlName,
		filepath.Join(ostSteamBinDir, ostEntryDwmapi),
		filepath.Join(ostSteamBinDir, ostEntryDwmapi+ostEntryDisabledSuffix),
	}
}

// 第三方内核指纹（相对 Steam 根目录）：用于检测不适配的第三方内核
var ostForeignFingerprints = []struct{ file, owner string }{
	{"hid.dll", "SteamTools"},
	{"steam.cfg", "SteamTools"},
	{"zlib1.dll", "SteamTools"},
	{"User32.dll", "GreenLuma"},
}

// OSTRemoteInfo 远端最新版本信息。
type OSTRemoteInfo struct {
	LocalVersion  string `json:"local_version"`
	RemoteVersion string `json:"remote_version"`
	DownloadURL   string `json:"download_url"`
	ReleaseURL    string `json:"release_url"`
	HasUpdate     bool   `json:"has_update"`
	Error         string `json:"error"`
}

// ForeignKernelFile 扫描到的第三方内核文件。
type ForeignKernelFile struct {
	RelativePath string `json:"relative_path"`
	Owner        string `json:"owner"`
}

// ForeignKernelResult 第三方内核净化结果。
type ForeignKernelResult struct {
	Found   []ForeignKernelFile `json:"found"`
	Removed int                 `json:"removed"`
	Failed  []string            `json:"failed"`
}

// GetOSTInjectionMode returns the currently active injection entry.
func (a *App) GetOSTInjectionMode() string {
	mode, _ := a.ostInjectionMode()
	return mode
}

func (a *App) ostInjectionMode() (string, error) {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return "", fmt.Errorf("未找到 Steam 安装路径")
	}
	if a.ostKernelDisabled() {
		return "", fmt.Errorf("内核已被禁用")
	}
	if a.ostKernelVariant() == "ztool" {
		return "none", fmt.Errorf("ZSteamTool 内核不提供注入入口 DLL，仅由 xinput1_4.dll 加载")
	}
	switch a.ostEntryState(steamPath) {
	case "version":
		return "version", nil
	case "dwmapi":
		return "dwmapi", nil
	}
	return "dwmapi", nil
}

// ostEntryLayout 判断入口 DLL 形态：
// "classic"（根目录 dwmapi/version 代理，≤1.5.0）、
// "modern"（Steam\bin\dwmapi 或根 winmm，1.5.1+）、""（未装任何入口）。
func ostEntryLayout(steamPath string) string {
	if fileExists(filepath.Join(steamPath, ostEntryDwmapi)) || fileExists(filepath.Join(steamPath, ostEntryVersion)) {
		return "classic"
	}
	if fileExists(filepath.Join(steamPath, ostEntryWinmm)) ||
		fileExists(filepath.Join(steamPath, ostSteamBinDir, ostEntryDwmapi)) {
		return "modern"
	}
	return ""
}

// ostEntryState 返回磁盘上当前激活的入口（mode 名，与切换按钮对应）。
// classic：根 dwmapi / 根 version；modern：根 winmm / bin dwmapi（记作 dwmapi）。
func (a *App) ostEntryState(steamPath string) string {
	version := fileExists(filepath.Join(steamPath, ostEntryVersion))
	dwmapi := fileExists(filepath.Join(steamPath, ostEntryDwmapi))
	winmm := fileExists(filepath.Join(steamPath, ostEntryWinmm))
	if version {
		return "version"
	}
	if dwmapi {
		return "dwmapi"
	}
	if winmm {
		return "winmm"
	}
	if fileExists(filepath.Join(steamPath, ostSteamBinDir, ostEntryDwmapi)) {
		return "dwmapi"
	}
	return "dwmapi"
}

// ostKernelDisabled 是否存在内核本体停用副本（.disabled 即视为停用）。
func (a *App) ostKernelDisabled() bool {
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return false
	}
	for _, dll := range ostKernelBody {
		if fileExists(filepath.Join(steamPath, dll+".disabled")) || fileExists(filepath.Join(steamPath, dll+".off")) {
			return true
		}
	}
	return false
}

// ostLocalVersion 返回当前已安装的 OST 内核版本。优先使用云端安装后
// 持久化的版本（VERSION.txt 随云端拉取更新）；从未云端安装时回退读内置资源。
func (a *App) ostLocalVersion() string {
	if a != nil && a.config != nil {
		if v := strings.TrimSpace(a.config.Get().OstInstalledVersion); v != "" {
			return v
		}
	}
	data, err := ostDLLFS.ReadFile("resources/dlls/VERSION.txt")
	if err != nil {
		return "0.0.0"
	}
	return strings.TrimSpace(string(data))
}

// setOstInstalledVersion 持久化云端安装的内核版本。
func (a *App) setOstInstalledVersion(v string) {
	if a == nil || a.config == nil {
		return
	}
	cur := a.config.Get()
	if strings.TrimSpace(cur.OstInstalledVersion) == strings.TrimSpace(v) {
		return
	}
	cur.OstInstalledVersion = strings.TrimSpace(v)
	_ = a.config.Set(cur)
}

// ztoolLocalVersion 返回已安装 ZSteamTool 内核的版本号：磁盘上
// OpenSteamTool.dll 的版本资源最权威（避免与之前 OST 内核留下的配置值混淆）；
// 读不到时回退用云端安装后持久化的配置值。
func (a *App) ztoolLocalVersion() string {
	steamPath := getSteamInstallPath()
	if steamPath != "" {
		if v := peFileVersion(filepath.Join(steamPath, "OpenSteamTool.dll")); v != "" {
			return v
		}
	}
	if a != nil && a.config != nil {
		return strings.TrimSpace(a.config.Get().OstInstalledVersion)
	}
	return ""
}

// OST 上游仓库（owner/repo）：优先使用配置中的自定义仓库，空则回退默认。
func (a *App) ostKernelRepo() (string, string) {
	owner, repo := ostGitHubOwner, ostGitHubRepo
	if a != nil && a.config != nil {
		raw := strings.TrimSpace(a.config.Get().OstKernelRepo)
		if raw != "" {
			if i := strings.IndexByte(raw, '/'); i > 0 && i < len(raw)-1 {
				owner, repo = raw[:i], raw[i+1:]
			}
		}
	}
	return owner, repo
}

// ── 内核类型（普通 OST / ZSteamTool）────────────────────────────────────────

// ostKernelVariant 返回当前跟随的内核类型："ztool" / "ost"。
// 完全以配置中选中的内核仓库为准（设置页实时切换即生效）：
// 选 hazjy/ZSteamTool 跟随其上游，选其余仓库（含默认 pvzcxw/OpenSteamTool-plus）
// 一律按 OST-plus 处理——即使磁盘上残留 ZSteamTool 两件套也不改判，
// 保证「检查更新/安装」始终实时命中用户所选仓库的 latest 版本。
func (a *App) ostKernelVariant() string {
	if a != nil && a.config != nil {
		if a.config.Get().OstKernelRepo == ztoolGitHubOwner+"/"+ztoolGitHubRepo {
			return "ztool"
		}
	}
	return "ost"
}

// ostRemoteInfo 按内核类型查询远端最新版：ztool 走 hazjy/ZSteamTool，
// 其余沿用 ostKernelRepo()（自定义仓库优先）。
func (a *App) ostRemoteInfo(variant string) (string, string) {
	if variant == "ztool" {
		return ztoolGitHubOwner, ztoolGitHubRepo
	}
	return a.ostKernelRepo()
}

// fetchOstExampleToml 实时拉取 pvzcxw/OpenSteamTool-plus 主分支最新的
// opensteamtool.example.toml（上游直连 + GitHub 镜像回退）。
// 全部失败时返回 nil，由调用方回退到内置嵌入的示例副本。
func (a *App) fetchOstExampleToml() []byte {
	urls := ghMirrorURLs(fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/main/opensteamtool.example.toml", ostGitHubOwner, ostGitHubRepo))
	client := a.games.newHTTPClient()
	client.Timeout = 15 * time.Second
	for _, u := range urls {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "FluentInstall-OST-Updater")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		// 内容合理校验：必须是 opensteamtool.toml 配置（防镜像返回错误页）
		if err == nil && len(body) > 0 && bytes.Contains(body, []byte("opensteamtool.toml")) {
			return body
		}
	}
	return nil
}

// syncOstToml 把 opensteamtool.toml 实时同步为上游最新示例配置：
// 优先拉取上游 main 分支，失败回退内置嵌入副本；两者皆无则不动。
func (a *App) syncOstToml(steamPath string) bool {
	data := a.fetchOstExampleToml()
	if len(data) == 0 {
		var err error
		data, err = ostDLLFS.ReadFile(ostExampleTomlResource)
		if err != nil || len(data) == 0 {
			return false
		}
	}
	return os.WriteFile(filepath.Join(steamPath, ostTomlName), data, 0644) == nil
}

// CheckOSTUpdate queries the remote OpenSteamTool release and compares with the local version.
func (a *App) CheckOSTUpdate() OSTRemoteInfo {
	variant := a.ostKernelVariant()
	info := OSTRemoteInfo{LocalVersion: a.ostLocalVersion()}
	if variant == "ztool" {
		// ZSteamTool 内核版本号取自 DLL 版本资源（若本地可读），否则沿用配置值。
		if v := a.ztoolLocalVersion(); v != "" && v != "0.0.0" {
			info.LocalVersion = v
		}
	}

	client := a.games.newHTTPClient()
	client.Timeout = 10 * time.Second

	// 本地装的是 ZSteamTool 内核时，跟随其上游查询版本与下载地址。
	owner, repo := a.ostRemoteInfo(variant)
	apiURLs := ghMirrorURLs(fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo))

	var data *ostRelease
	var lastErr string
	for _, apiURL := range apiURLs {
		req, err := http.NewRequest(http.MethodGet, apiURL, nil)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "FluentInstall-OST-Updater")
		req.Header.Set("Accept", "application/vnd.github+json")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = "HTTP " + resp.Status
			resp.Body.Close()
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err.Error()
			continue
		}
		var r ostRelease
		if err := json.Unmarshal(body, &r); err != nil {
			lastErr = err.Error()
			continue
		}
		data = &r
		break
	}

	if data == nil {
		info.Error = lastErr
		if info.Error == "" {
			info.Error = "检查 OST 更新失败"
		}
		return info
	}

	remote := strings.TrimPrefix(strings.TrimSpace(data.TagName), "v")
	remote = strings.TrimPrefix(remote, "V")
	info.RemoteVersion = remote
	info.ReleaseURL = data.HTMLURL
	if info.ReleaseURL == "" {
		info.ReleaseURL = fmt.Sprintf("https://github.com/%s/%s/releases", owner, repo)
	}
	for _, asset := range data.Assets {
		name := asset.Name
		lowerName := strings.ToLower(name)
		if !strings.HasSuffix(lowerName, ".zip") {
			continue
		}
		if variant == "ztool" {
			// ZSteamTool 资产名形如 ZSteamTool-v1.2.4.zip，取首个 zip 即可。
			if info.DownloadURL == "" || strings.Contains(strings.ToLower(name), "zsteam") {
				info.DownloadURL = asset.DownloadURL
				if strings.Contains(strings.ToLower(name), "zsteam") {
					break
				}
			}
			continue
		}
		if strings.Contains(name, "-Release") {
			info.DownloadURL = asset.DownloadURL
			break
		}
		if info.DownloadURL == "" {
			info.DownloadURL = asset.DownloadURL
		}
	}
	if info.RemoteVersion != "" && compareVersions(info.LocalVersion, info.RemoteVersion) < 0 {
		info.HasUpdate = true
	}
	return info
}

type ostRelease struct {
	TagName string     `json:"tag_name"`
	HTMLURL string     `json:"html_url"`
	Assets  []ostAsset `json:"assets"`
}

type ostAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
}

// SwitchOSTInjectionMode switches the active injection entry between dwmapi and version.
func (a *App) SwitchOSTInjectionMode(mode string) OSTKernelResult {
	return a.switchOSTInjectionMode(mode)
}

func (a *App) switchOSTInjectionMode(mode string) OSTKernelResult {
	if mode != "dwmapi" && mode != "version" && mode != "winmm" {
		return OSTKernelResult{Success: false, Message: "无效的注入方式"}
	}
	if a.ostKernelVariant() == "ztool" {
		return OSTKernelResult{Success: false, Message: "ZSteamTool 内核不提供注入入口 DLL，仅由 xinput1_4.dll 加载，无需切换注入方式"}
	}
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}
	if a.ostKernelDisabled() {
		return OSTKernelResult{Success: false, Message: "内核已被禁用，请先安装内核后再切换注入方式"}
	}

	// modern 形态（1.5.1+）：入口为 Steam\bin\dwmapi.dll 或根 winmm.dll；
	// 包内没有 version.dll，version 方式仅 classic 形态可用。
	if ostEntryLayout(steamPath) == "modern" {
		if mode == "version" {
			return OSTKernelResult{Success: false, Message: "新版内核（1.5.1+）不含 version.dll，注入方式仅支持 dwmapi（Steam\\bin）与 winmm"}
		}
		return a.switchModernEntry(steamPath, mode)
	}
	if mode == "winmm" {
		return OSTKernelResult{Success: false, Message: "旧版内核不含 winmm.dll 入口，仅支持 dwmapi / version"}
	}

	target := ostEntryDwmapi
	other := ostEntryVersion
	if mode == "version" {
		target = ostEntryVersion
		other = ostEntryDwmapi
	}

	// 目标入口：若只有 .disabled 副本则恢复为激活；同时清理冗余副本
	targetActive := filepath.Join(steamPath, target)
	targetDisabled := filepath.Join(steamPath, target+ostEntryDisabledSuffix)
	if !fileExists(targetActive) {
		if fileExists(targetDisabled) {
			if err := os.Rename(targetDisabled, targetActive); err != nil {
				return OSTKernelResult{Success: false, Message: "激活入口 " + target + " 失败: " + err.Error()}
			}
		} else {
			return OSTKernelResult{Success: false, Message: "入口文件 " + target + " 缺失，请先安装/更新内核"}
		}
	} else if fileExists(targetDisabled) {
		_ = os.Remove(targetDisabled)
	}

	// 另一入口置为停用
	otherActive := filepath.Join(steamPath, other)
	otherDisabled := filepath.Join(steamPath, other+ostEntryDisabledSuffix)
	if fileExists(otherActive) {
		if fileExists(otherDisabled) {
			_ = os.Remove(otherActive)
		} else if err := os.Rename(otherActive, otherDisabled); err != nil {
			return OSTKernelResult{Success: false, Message: "停用入口 " + other + " 失败: " + err.Error()}
		}
	}

	return OSTKernelResult{Success: true, Message: "注入方式已切换为 " + target, Files: []string{target}}
}

// switchModernEntry 在 modern 形态的两个入口间切换：
// dwmapi → Steam\bin\dwmapi.dll（上游推荐），winmm → 根 winmm.dll。
func (a *App) switchModernEntry(steamPath, mode string) OSTKernelResult {
	target, other := filepath.Join(ostSteamBinDir, ostEntryDwmapi), ostEntryWinmm
	if mode == "winmm" {
		target, other = ostEntryWinmm, filepath.Join(ostSteamBinDir, ostEntryDwmapi)
	}

	// 目标入口：若只有 .disabled 副本则恢复为激活；同时清理冗余副本
	targetActive := filepath.Join(steamPath, target)
	targetDisabled := targetActive + ostEntryDisabledSuffix
	if !fileExists(targetActive) {
		if fileExists(targetDisabled) {
			if err := os.Rename(targetDisabled, targetActive); err != nil {
				return OSTKernelResult{Success: false, Message: "激活入口 " + target + " 失败: " + err.Error()}
			}
		} else {
			return OSTKernelResult{Success: false, Message: "入口文件 " + target + " 缺失，请先安装/更新内核"}
		}
	} else if fileExists(targetDisabled) {
		_ = os.Remove(targetDisabled)
	}

	// 另一入口置为停用
	otherActive := filepath.Join(steamPath, other)
	otherDisabled := otherActive + ostEntryDisabledSuffix
	if fileExists(otherActive) {
		if fileExists(otherDisabled) {
			_ = os.Remove(otherActive)
		} else if err := os.Rename(otherActive, otherDisabled); err != nil {
			return OSTKernelResult{Success: false, Message: "停用入口 " + other + " 失败: " + err.Error()}
		}
	}

	return OSTKernelResult{Success: true, Message: "注入方式已切换为 " + target, Files: []string{target}}
}

// ScanForeignKernels detects third-party kernel residual files in the Steam directory.
func (a *App) ScanForeignKernels() ForeignKernelResult {
	steamPath := getSteamInstallPath()
	res := ForeignKernelResult{}
	if steamPath == "" {
		res.Failed = append(res.Failed, "未找到 Steam 安装路径")
		return res
	}

	for _, fp := range ostForeignFingerprints {
		if fileExists(filepath.Join(steamPath, fp.file)) {
			res.Found = append(res.Found, ForeignKernelFile{RelativePath: fp.file, Owner: fp.owner})
		}
	}

	// greenluma*.dll 通配（版号嵌文件名）
	greenLumaRe := regexp.MustCompile(`(?i)^greenluma.*\.dll$`)
	_ = filepath.Walk(steamPath, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		name := filepath.Base(path)
		if greenLumaRe.MatchString(name) && !fileExistsInFound(res.Found, name) {
			res.Found = append(res.Found, ForeignKernelFile{RelativePath: name, Owner: "GreenLuma"})
		}
		return nil
	})
	return res
}

func fileExistsInFound(found []ForeignKernelFile, name string) bool {
	for _, f := range found {
		if strings.EqualFold(f.RelativePath, name) {
			return true
		}
	}
	return false
}

// PurifyForeignKernels permanently removes the given third-party kernel files.
func (a *App) PurifyForeignKernels(paths []string) ForeignKernelResult {
	steamPath := getSteamInstallPath()
	res := ForeignKernelResult{}
	if steamPath == "" {
		res.Failed = append(res.Failed, "未找到 Steam 安装路径")
		return res
	}
	steamFull := filepath.Clean(steamPath)
	for _, rel := range paths {
		base := filepath.Base(rel)
		full := filepath.Join(steamFull, base)
		if base == "" || base == "." || base == ".." || !strings.HasPrefix(full+string(os.PathSeparator), steamFull+string(os.PathSeparator)) {
			res.Failed = append(res.Failed, rel+": 路径非法，已跳过")
			continue
		}
		info, err := os.Lstat(full)
		if err != nil || info.IsDir() {
			res.Failed = append(res.Failed, rel+": 不存在或不是文件")
			continue
		}
		_ = os.Chmod(full, 0666)
		if err := os.Remove(full); err != nil {
			res.Failed = append(res.Failed, rel+": "+err.Error())
		} else {
			res.Removed++
		}
	}
	return res
}

// UpdateOSTKernel downloads and installs the latest OpenSteamTool release.
func (a *App) UpdateOSTKernel(force bool) OSTKernelResult {
	info := a.CheckOSTUpdate()
	if info.Error != "" {
		return OSTKernelResult{Success: false, Message: info.Error}
	}
	if info.DownloadURL == "" {
		return OSTKernelResult{Success: false, Message: "未找到可用的 OST 发行包下载地址"}
	}
	if info.RemoteVersion == "" {
		return OSTKernelResult{Success: false, Message: "无法获取 OST 远端版本号"}
	}

	// 目标文件被 Steam 占用时覆盖必失败，先确认可写
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}
	if isSteamRunning() && !force {
		return OSTKernelResult{Success: false, Message: "Steam 正在运行，请先关闭后再更新"}
	}

	data, err := a.downloadOSTReleaseZip(info)
	if err != nil || len(data) == 0 {
		return OSTKernelResult{Success: false, Message: "下载失败: " + formatErr(err)}
	}

	return a.installFromOSTZip(data, steamPath, info.RemoteVersion)
}

// downloadOSTReleaseZip downloads the OST release package, trying the
// upstream and mirrors in order. It returns an error only when every source
// fails (i.e. the cloud is unresponsive).
func (a *App) downloadOSTReleaseZip(info OSTRemoteInfo) ([]byte, error) {
	client := a.games.newHTTPClient()
	client.Timeout = 0
	urls := ghMirrorURLs(info.DownloadURL)
	var lastErr string
	for _, u := range urls {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "FluentInstall-OST-Updater")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = "HTTP " + resp.Status
			resp.Body.Close()
			continue
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err.Error()
			continue
		}
		return data, nil
	}
	if lastErr == "" {
		lastErr = "远端无响应"
	}
	return nil, fmt.Errorf("%s", lastErr)
}

func formatErr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ostZipIsModern 判断发行包是否为新版形态（1.5.1+，仅 pvzcxw/OpenSteamTool-plus）：
// 含 winmm.dll 入口（1.5.4+），或含 dwmapi.dll 但无 xinput1_4.dll/version.dll
// （1.5.1-1.5.3，dwmapi 需放入 Steam\bin\）。旧形态包（≤1.5.0）含 xinput1_4.dll。
// 注意：Steam\bin / winmm 落盘方案仅 pvzcxw 上游采用，其余仓库一律按 classic 全落根。
func ostZipIsModern(zr *zip.Reader) bool {
	hasWinmm, hasDwmapi, hasLegacy := false, false, false
	for _, f := range zr.File {
		switch filepath.Base(f.Name) {
		case ostEntryWinmm:
			hasWinmm = true
		case ostEntryDwmapi:
			hasDwmapi = true
		case "xinput1_4.dll", ostEntryVersion:
			hasLegacy = true
		}
	}
	return hasWinmm || (hasDwmapi && !hasLegacy)
}

func (a *App) installFromOSTZip(zipData []byte, steamPath, version string) OSTKernelResult {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return OSTKernelResult{Success: false, Message: "解析发行包失败: " + err.Error()}
	}
	variant := a.ostKernelVariant()
	// 仅 pvzcxw/OpenSteamTool-plus 采用 Steam\bin / winmm 落盘方案；
	// 其余仓库（自定义 fork）一律按 classic 全部落盘 Steam 根。
	owner, _ := a.ostRemoteInfo(variant)
	modern := variant != "ztool" && owner == ostGitHubOwner && ostZipIsModern(zr)

	var installed []string
	var failed []string
	extractedEntry := false
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !ostInstallWhitelist[base] {
			continue
		}
		// 落盘位置：modern 包的 dwmapi.dll 进 Steam\bin\，其余进 Steam 根。
		rel := base
		if modern && (base == ostEntryDwmapi || base == ostEntryDwmapi+ostEntryDisabledSuffix) {
			rel = filepath.Join(ostSteamBinDir, base)
		}
		if base == ostEntryDwmapi || base == ostEntryVersion || base == ostEntryWinmm {
			extractedEntry = true
		}
		dest := filepath.Join(steamPath, rel)
		if modern {
			_ = os.MkdirAll(filepath.Dir(dest), 0755)
		}
		rc, err := f.Open()
		if err != nil {
			failed = append(failed, base+" (读取失败)")
			continue
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			failed = append(failed, base+" (写入失败: "+err.Error()+")")
			continue
		}
		_, _ = io.Copy(out, rc)
		out.Close()
		rc.Close()
		installed = append(installed, rel)
	}

	if len(installed) == 0 {
		return OSTKernelResult{Success: false, Message: "发行包中未找到 OST DLL 文件"}
	}

	switch {
	case variant == "ztool":
		// ZSteamTool 新版包只有本体两件套：不算缺失入口；并按其官方升级说明
		// 删除旧的入口 DLL（含 .disabled 副本），保持纯两件套形态。
		// 旧版 ZSteamTool 包若自带入口 DLL 则原样保留。
		if !extractedEntry {
			for _, entry := range []string{ostEntryDwmapi, ostEntryVersion} {
				_ = os.Remove(filepath.Join(steamPath, entry))
				_ = os.Remove(filepath.Join(steamPath, entry+ostEntryDisabledSuffix))
			}
		}
	case modern:
		// modern 形态升级：清理 classic 残留（根目录 dwmapi/version/xinput1_4），
		// 避免双入口并存；再把 bin dwmapi / 根 winmm 收敛为单入口激活。
		for _, entry := range []string{ostEntryDwmapi, ostEntryVersion, "xinput1_4.dll"} {
			_ = os.Remove(filepath.Join(steamPath, entry))
			_ = os.Remove(filepath.Join(steamPath, entry+ostEntryDisabledSuffix))
		}
		if fileExists(filepath.Join(steamPath, ostSteamBinDir, ostEntryDwmapi)) &&
			fileExists(filepath.Join(steamPath, ostEntryWinmm)) {
			_ = a.switchModernEntry(steamPath, "dwmapi")
		}
		// pvzcxw/OpenSteamTool-plus 1.5.x 需要 <Steam>\opensteamtool.toml，
		// 每次安装/更新都实时同步为上游最新示例配置（清理旧内核/旧仓库残留）。
		if owner == ostGitHubOwner {
			if a.syncOstToml(steamPath) {
				installed = append(installed, ostTomlName+"（已同步上游最新）")
			}
		}
	default:
		// classic 形态：删除 opensteamtool.toml，回到默认 config/lua 路径。
		_ = os.Remove(filepath.Join(steamPath, ostTomlName))
		if !extractedEntry {
			failed = append(failed, "缺少注入入口 DLL（dwmapi.dll / version.dll）")
		}
	}
	if version != "" {
		a.setOstInstalledVersion(version)
	}

	msg := fmt.Sprintf("更新成功，共写入 %d 个文件", len(installed))
	if version != "" {
		msg += fmt.Sprintf("（版本 %s）", version)
	}
	if len(failed) > 0 {
		msg += fmt.Sprintf("，%d 个文件未处理", len(failed))
	}
	return OSTKernelResult{Success: len(failed) == 0, Message: msg, Files: installed, Failed: failed}
}
