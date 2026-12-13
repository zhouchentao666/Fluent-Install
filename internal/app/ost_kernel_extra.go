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

// 注入入口（二选一）：dwmapi 反作弊友好（默认），version 用于首载隔离
const ostEntryDwmapi = "dwmapi.dll"
const ostEntryVersion = "version.dll"

// 入口停用用后缀：沿用 OST 出厂约定（出厂的 version.dll.disabled 即由此而来）
const ostEntryDisabledSuffix = ".disabled"

// 内核本体：核心 + 副加载器
var ostKernelBody = []string{"OpenSteamTool.dll", "xinput1_4.dll"}

// 安装包内允许落盘的文件（含出厂即停用的入口副本）
var ostInstallWhitelist = map[string]bool{
	"dwmapi.dll": true, "version.dll": true,
	"dwmapi.dll.disabled": true, "version.dll.disabled": true,
	"xinput1_4.dll": true, "OpenSteamTool.dll": true,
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
	switch a.ostEntryState(steamPath) {
	case "version":
		return "version", nil
	case "dwmapi":
		return "dwmapi", nil
	}
	return "dwmapi", nil
}

// ostEntryState 返回磁盘上两个入口 DLL 的激活组合。
func (a *App) ostEntryState(steamPath string) string {
	dwmapi := fileExists(filepath.Join(steamPath, ostEntryDwmapi))
	version := fileExists(filepath.Join(steamPath, ostEntryVersion))
	if dwmapi && version {
		return "version"
	}
	if dwmapi {
		return "dwmapi"
	}
	if version {
		return "version"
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

// CheckOSTUpdate queries the remote OpenSteamTool release and compares with the local version.
func (a *App) CheckOSTUpdate() OSTRemoteInfo {
	info := OSTRemoteInfo{LocalVersion: a.ostLocalVersion()}

	client := a.games.newHTTPClient()
	client.Timeout = 10 * time.Second

	owner, repo := a.ostKernelRepo()
	apiURLs := []string{
		fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", owner, repo),
		fmt.Sprintf("https://gh-proxy.org/https://api.github.com/repos/%s/%s/releases/latest", owner, repo),
		fmt.Sprintf("https://ghp.ci/https://api.github.com/repos/%s/%s/releases/latest", owner, repo),
	}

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
		owner, repo := a.ostKernelRepo()
		info.ReleaseURL = fmt.Sprintf("https://github.com/%s/%s/releases", owner, repo)
	}
	for _, asset := range data.Assets {
		name := asset.Name
		if strings.Contains(name, "-Release") && strings.HasSuffix(strings.ToLower(name), ".zip") {
			info.DownloadURL = asset.DownloadURL
			break
		}
		if strings.HasSuffix(strings.ToLower(name), ".zip") && info.DownloadURL == "" {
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
	if mode != "dwmapi" && mode != "version" {
		return OSTKernelResult{Success: false, Message: "无效的注入方式"}
	}
	steamPath := getSteamInstallPath()
	if steamPath == "" {
		return OSTKernelResult{Success: false, Message: "未找到 Steam 安装路径"}
	}
	if a.ostKernelDisabled() {
		return OSTKernelResult{Success: false, Message: "内核已被禁用，请先安装内核后再切换注入方式"}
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
	urls := []string{
		info.DownloadURL,
		"https://gh-proxy.org/" + info.DownloadURL,
		"https://ghp.ci/" + info.DownloadURL,
	}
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

func (a *App) installFromOSTZip(zipData []byte, steamPath, version string) OSTKernelResult {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return OSTKernelResult{Success: false, Message: "解析发行包失败: " + err.Error()}
	}

	var installed []string
	var failed []string
	extractedEntry := false
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !ostInstallWhitelist[base] {
			continue
		}
		if base == ostEntryDwmapi || base == ostEntryVersion {
			extractedEntry = true
		}
		dest := filepath.Join(steamPath, base)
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
		installed = append(installed, base)
	}

	if len(installed) == 0 {
		return OSTKernelResult{Success: false, Message: "发行包中未找到 OST DLL 文件"}
	}
	if !extractedEntry {
		failed = append(failed, "缺少注入入口 DLL（dwmapi.dll / version.dll）")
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
