package app

// D加密授权后端（明文授权）
// 授权数据统一来自明文 tickets.txt（appid / appticket / eticket），
// 解析实现见 denuvo_ticket.go 的 parseDenuvoTicketsFile。
// 支持 GBE / GL / OST 三种授权模式。仅供学习使用。

import (
	"archive/zip"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// ── 常量 ───────────────────────────────────────────────────────────────────

// drmSpecialAppList 部分游戏需要额外写入特殊 DLC 的 ticket。
var drmSpecialAppList = map[string][]int64{
	"2054970": {2593180, 2593190, 2593200, 2593210, 2593220, 2593230, 2593240, 2593250, 2593260},
}

// ── 数据结构 ───────────────────────────────────────────────────────────────

// DrmAuthInfo 是从明文 tickets.txt 解析出的授权信息，供 GBE / GL / OST 授权模式使用。
type DrmAuthInfo struct {
	AppID              int64  `json:"appid"`
	SteamID            int64  `json:"steam_id"`
	TicketB64          string `json:"ticket_b64"`
	EncryptedTicketB64 string `json:"encrypted_ticket_b64"`
}

// DrmResult 是授权/操作的结果。
type DrmResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ── 工具函数 ───────────────────────────────────────────────────────────────

func (a *App) drmLog(page, msg string) {
	fmt.Printf("[DRM:%s] %s\n", page, msg)
	if a.app != nil {
		a.app.Event.Emit("drm:log", map[string]string{"page": page, "message": msg})
	}
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		return copyFile(path, target)
	})
}

// drmBaseDir 解析 DRM 资源根目录 resources/DRM（兼容开发模式与打包后的 exe 目录）。
func (a *App) drmBaseDir() string {
	base := ""
	if exe, err := os.Executable(); err == nil {
		base = filepath.Dir(exe)
	}
	candidates := []string{
		filepath.Join(base, "resources", "DRM"),
		filepath.Join(base, "..", "resources", "DRM"),
		filepath.Join(base, "DRM"),
	}
	for _, c := range candidates {
		if dirExists(c) {
			return c
		}
	}
	return candidates[0]
}

// drmResourceDir 返回 DRM 资源根目录下的子目录。
func (a *App) drmResourceDir(name string) string {
	return filepath.Join(a.drmBaseDir(), name)
}

func (a *App) getDesktop() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Desktop")
	}
	return "."
}

// ── 明文 tickets.txt 解析 ──────────────────────────────────────────────────

// ParseTicketsTxt 解析明文 tickets.txt（appid / appticket / eticket），返回授权信息。
// 作为 GBE / GL / OST 授权模式的统一数据源，替代原先的加密 CW 文件。
func (a *App) ParseTicketsTxt(path string) (*DrmAuthInfo, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("未提供 tickets.txt 文件路径")
	}
	parsed, err := parseDenuvoTicketsFile(path)
	if err != nil {
		return nil, err
	}
	a.drmLog("denuvo", fmt.Sprintf("tickets.txt 解析成功：AppID %d，AppTicket %dB，ETicket %dB",
		parsed.AppID, len(parsed.AppTicket), len(parsed.ETicket)))
	return &DrmAuthInfo{
		AppID:              parsed.AppID,
		SteamID:            int64(parsed.SteamID),
		TicketB64:          base64.StdEncoding.EncodeToString(parsed.AppTicket),
		EncryptedTicketB64: base64.StdEncoding.EncodeToString(parsed.ETicket),
	}, nil
}

// drmParseDlcIDs 将逗号/空白分隔的 DLC AppID 解析为去重后的 "appid=1" 条目，
// 用于生成 Goldberg 的 configs.app.ini 与 GreenLuma 的 AppList 入库项。
func drmParseDlcIDs(dlcIDs string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.FieldsFunc(dlcIDs, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	}) {
		id := strings.TrimSpace(part)
		if !isAllDigits(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id+"=1")
	}
	return out
}

// ── INI 生成 ────────────────────────────────────────────────────────────────

// drmMakeIni 生成 Goldberg 的 configs.user.ini 内容。
func drmMakeIni(steamID int64, dlcEntries []string) string {
	lines := []string{
		"[user::general]",
		fmt.Sprintf("account_name=User%d", steamID%10000),
		fmt.Sprintf("account_steamid=%d", steamID),
		"[user::sockets]",
		"connect=0",
		"[app::dlcs]",
		"unlock_all=0",
	}
	lines = append(lines, dlcEntries...)
	return strings.Join(lines, "\n")
}

// ── GBE 模式授权 ───────────────────────────────────────────────────────────

// AuthorizeGbeMode 生成免 Steam 补丁到桌面。
func (a *App) AuthorizeGbeMode(info DrmAuthInfo, gameExe string, dlcIDs string) DrmResult {
	a.drmLog("gbe", "开始GBE模式授权...")

	appidStr := strconv.FormatInt(info.AppID, 10)
	dlcEntries := drmParseDlcIDs(dlcIDs)

	srcRes := a.drmResourceDir("免steam补丁")
	if !dirExists(srcRes) {
		return DrmResult{false, fmt.Sprintf("未找到 '免steam补丁' 文件夹\n预计路径: %s", srcRes)}
	}

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DrmResult{false, "未找到 Steam 安装路径"}
	}

	steamid3 := info.SteamID - 76561197960265728
	officialDir := filepath.Join(steamPath, "userdata", strconv.FormatInt(steamid3, 10), appidStr)
	if !dirExists(officialDir) {
		return DrmResult{false, fmt.Sprintf("未找到原存档路径：%s\n\n请确认该游戏在此设备上至少成功运行过一次！", officialDir)}
	}

	var digitFiles []string
	filepath.Walk(officialDir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		if isAllDigits(fi.Name()[:len(fi.Name())-len(filepath.Ext(p))]) {
			digitFiles = append(digitFiles, p)
		}
		return nil
	})
	if len(digitFiles) == 0 {
		return DrmResult{false, "在 userdata 最底层未找到纯数字授权文件！\n\n请确认该游戏产生过正常存档数据！"}
	}

	desktop := a.getDesktop()
	patchDir := filepath.Join(desktop, fmt.Sprintf("【%s临时授权文件】", appidStr))
	if dirExists(patchDir) {
		os.RemoveAll(patchDir)
	}
	if err := os.MkdirAll(patchDir, 0755); err != nil {
		return DrmResult{false, fmt.Sprintf("创建补丁目录失败: %v", err)}
	}

	// 拷贝基础文件（跳过 steam_stubbed.dll 与 controller.zip）
	skip := map[string]bool{"steam_stubbed.dll": true, "controller.zip": true}
	entries, _ := os.ReadDir(srcRes)
	for _, e := range entries {
		if skip[strings.ToLower(e.Name())] {
			continue
		}
		src := filepath.Join(srcRes, e.Name())
		dst := filepath.Join(patchDir, e.Name())
		if e.IsDir() {
			if err := copyDir(src, dst); err != nil {
				a.drmLog("gbe", fmt.Sprintf("拷贝 %s 失败: %v", e.Name(), err))
			}
		} else {
			if err := copyFile(src, dst); err != nil {
				a.drmLog("gbe", fmt.Sprintf("拷贝 %s 失败: %v", e.Name(), err))
			}
		}
	}

	// steam_settings
	settingsDir := filepath.Join(patchDir, "steam_settings")
	os.MkdirAll(settingsDir, 0755)
	a.extractBIAO(settingsDir)

	os.WriteFile(filepath.Join(settingsDir, "steam_appid.txt"), []byte(appidStr), 0644)
	os.WriteFile(filepath.Join(settingsDir, "configs.user.ini"), []byte(drmMakeIni(info.SteamID, dlcEntries)), 0644)

	// ColdClientLoader.ini
	cold := fmt.Sprintf("[SteamClient]\nExe = %s\nAppId = %s\nSteamClientDll = steamclient.dll\nSteamClient64Dll = steamclient64.dll\n\n[Injection]\nexample:\nDllsToInjectFolder=extra_dlls\n", gameExe, appidStr)
	os.WriteFile(filepath.Join(patchDir, "ColdClientLoader.ini"), []byte(cold), 0644)

	// configs.app.ini（DLC）
	appIni := strings.Join([]string{"[app::dlcs]", "unlock_all=0"}, "\n")
	if len(dlcEntries) > 0 {
		appIni = "[app::dlcs]\nunlock_all=0\n" + strings.Join(dlcEntries, "\n") + "\n"
	}
	os.WriteFile(filepath.Join(settingsDir, "configs.app.ini"), []byte(appIni), 0644)

	// steam_stubbed.dll -> load_dlls
	stubSrc := filepath.Join(srcRes, "steam_stubbed.dll")
	if fileExists(stubSrc) {
		loadDir := filepath.Join(settingsDir, "load_dlls")
		os.MkdirAll(loadDir, 0755)
		copyFile(stubSrc, filepath.Join(loadDir, "steam_stubbed.dll"))
	}

	// 拷贝 userdata 纯数字文件（保留相对路径，避免不同子目录的同名文件互相覆盖）
	userDataDir := filepath.Join(patchDir, "userdata", strconv.FormatInt(steamid3, 10), appidStr)
	os.MkdirAll(userDataDir, 0755)
	for _, f := range digitFiles {
		rel, relErr := filepath.Rel(officialDir, f)
		if relErr != nil {
			rel = filepath.Base(f)
		}
		dst := filepath.Join(userDataDir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			a.drmLog("gbe", fmt.Sprintf("创建 userdata 目录失败: %v", err))
			continue
		}
		if err := copyFile(f, dst); err != nil {
			a.drmLog("gbe", fmt.Sprintf("拷贝 userdata %s 失败: %v", rel, err))
		}
	}

	// steamclient_extra_x64.dll 必须位于 extra_dlls 目录（ColdClientLoader.ini 依赖）
	extraDLL := filepath.Join(patchDir, "steamclient_extra_x64.dll")
	if fileExists(extraDLL) {
		extraDir := filepath.Join(patchDir, "extra_dlls")
		os.MkdirAll(extraDir, 0755)
		extraDst := filepath.Join(extraDir, "steamclient_extra_x64.dll")
		if err := os.Rename(extraDLL, extraDst); err != nil {
			if copyErr := copyFile(extraDLL, extraDst); copyErr == nil {
				os.Remove(extraDLL)
			} else {
				a.drmLog("gbe", fmt.Sprintf("移动 steamclient_extra_x64.dll 失败: %v", copyErr))
			}
		}
		a.drmLog("gbe", "已将 steamclient_extra_x64.dll 移入 extra_dlls")
	} else {
		a.drmLog("gbe", "警告: 未找到 steamclient_extra_x64.dll，extra_dlls 将为空")
	}

	a.drmLog("gbe", fmt.Sprintf("GBE授权文件已生成: %s", patchDir))
	return DrmResult{true, fmt.Sprintf("免Steam补丁已生成在桌面：\n%s\n\n打开文件夹后双击 steamclient_loader_x64.exe 即可启动游戏。", patchDir)}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (a *App) extractBIAO(settingsDir string) {
	// BIAO.zip 位于 resources/DRM 或 resources/DRM/免steam补丁 下
	biaoZip := filepath.Join(a.drmBaseDir(), "BIAO.zip")
	if !fileExists(biaoZip) {
		biaoZip = filepath.Join(a.drmResourceDir("免steam补丁"), "BIAO.zip")
	}
	if !fileExists(biaoZip) {
		a.drmLog("gbe", "未找到 BIAO.zip，跳过解压")
		return
	}
	r, err := zip.OpenReader(biaoZip)
	if err != nil {
		a.drmLog("gbe", fmt.Sprintf("解压 BIAO.zip 失败: %v", err))
		return
	}
	defer r.Close()
	for _, f := range r.File {
		dst := filepath.Join(settingsDir, f.Name)
		if f.FileInfo().IsDir() {
			os.MkdirAll(dst, f.Mode())
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		out, err := os.Create(dst)
		if err != nil {
			rc.Close()
			continue
		}
		io.Copy(out, rc)
		out.Close()
		rc.Close()
	}
	a.drmLog("gbe", "已解压 BIAO.zip")
}

// ── GL 模式授权 ────────────────────────────────────────────────────────────

// AuthorizeGlMode 将 ticket 写入 SteamTools 目录并注入 GreenLuma。
func (a *App) AuthorizeGlMode(info DrmAuthInfo, dlcIDs string) DrmResult {
	a.drmLog("gl", "开始GreenLuma模式授权...")

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DrmResult{false, "未能在注册表找到Steam安装路径"}
	}

	a.killSteamProcesses()
	if !a.deployDrmTickets(info, steamPath, dlcIDs) {
		a.restoreGlFiles(steamPath)
		return DrmResult{false, "部署授权文件失败"}
	}
	if !a.injectGl(steamPath) {
		a.restoreGlFiles(steamPath)
		return DrmResult{false, "注入GreenLuma失败"}
	}

	dllInjector := filepath.Join(steamPath, "DLLInjector.exe")
	if fileExists(dllInjector) {
		cmd := exec.Command(dllInjector)
		cmd.Dir = steamPath
		if err := cmd.Start(); err != nil {
			a.restoreGlFiles(steamPath)
			return DrmResult{false, fmt.Sprintf("启动DLLInjector失败: %v", err)}
		}
		a.drmLog("gl", "已启动 DLLInjector")
	} else {
		a.drmLog("gl", "未找到 DLLInjector.exe，请手动启动 Steam")
	}

	return DrmResult{true, "GreenLuma授权成功！Steam正在启动..."}
}

func (a *App) deployDrmTickets(info DrmAuthInfo, steamPath string, dlcIDs string) bool {
	ticket, err1 := base64.StdEncoding.DecodeString(info.TicketB64)
	encTicket, err2 := base64.StdEncoding.DecodeString(info.EncryptedTicketB64)
	if err1 != nil || err2 != nil || len(ticket) == 0 || len(encTicket) == 0 {
		a.drmLog("gl", "ticket 解码失败")
		return false
	}

	ownDir := filepath.Join(steamPath, "AppOwnershipTickets")
	encDir := filepath.Join(steamPath, "EncryptedAppTickets")
	os.MkdirAll(ownDir, 0755)
	os.MkdirAll(encDir, 0755)

	appidStr := strconv.FormatInt(info.AppID, 10)
	ownTicket := filepath.Join(ownDir, "Ticket."+appidStr)
	encTicketPath := filepath.Join(encDir, "EncryptedTicket."+appidStr)
	if err := os.WriteFile(ownTicket, ticket, 0644); err != nil {
		a.drmLog("gl", fmt.Sprintf("写入 %s 失败: %v", filepath.Base(ownTicket), err))
	}
	if err := os.WriteFile(encTicketPath, encTicket, 0644); err != nil {
		a.drmLog("gl", fmt.Sprintf("写入 %s 失败: %v", filepath.Base(encTicketPath), err))
	}
	a.drmLog("gl", fmt.Sprintf("已生成 Ticket.%s & EncryptedTicket.%s", appidStr, appidStr))

	// 需要入库的 AppID：主游戏 + DLC 条目 + 特殊 DLC
	ids := []string{appidStr}
	for _, entry := range drmParseDlcIDs(dlcIDs) {
		ids = append(ids, strings.TrimSuffix(entry, "=1"))
	}
	if dlcs, ok := drmSpecialAppList[appidStr]; ok {
		for _, dlc := range dlcs {
			ids = append(ids, strconv.FormatInt(dlc, 10))
		}
	}

	// GreenLuma 读取 AppList/<idx>.txt，文件内容必须是 AppID（不是 "1"）
	appListDir := filepath.Join(steamPath, "AppList")
	os.MkdirAll(appListDir, 0755)
	writer := newAppListWriter(appListDir)
	for _, id := range uniqueStrings(ids) {
		if writer.add(id) {
			a.drmLog("gl", fmt.Sprintf("AppList 已添加入库项: %s", id))
		}
	}
	return true
}

// appListWriter 负责按 GreenLuma 的 <idx>.txt 约定写入 AppList 条目。
type appListWriter struct {
	dir   string
	next  int
	known map[string]bool
}

func newAppListWriter(dir string) *appListWriter {
	w := &appListWriter{dir: dir, known: map[string]bool{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return w
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".txt") {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if idx, convErr := strconv.Atoi(stem); convErr == nil && idx >= w.next {
			w.next = idx + 1
		}
		if content, readErr := os.ReadFile(filepath.Join(dir, e.Name())); readErr == nil {
			if v := strings.TrimSpace(string(content)); v != "" {
				w.known[v] = true
			}
		}
	}
	return w
}

// add 登记一个 AppID；已存在时返回 false。
func (w *appListWriter) add(appid string) bool {
	if w.known[appid] {
		return false
	}
	for {
		path := filepath.Join(w.dir, fmt.Sprintf("%d.txt", w.next))
		w.next++
		if fileExists(path) {
			continue
		}
		if err := os.WriteFile(path, []byte(appid), 0644); err != nil {
			return false
		}
		w.known[appid] = true
		return true
	}
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (a *App) injectGl(steamPath string) bool {
	srcGl := a.drmResourceDir("GreenLuma")
	if !dirExists(srcGl) {
		a.drmLog("gl", fmt.Sprintf("未找到GreenLuma目录: %s", srcGl))
		return false
	}

	// 备份注入过程中可能被覆盖的 Steam 原始文件
	a.backupFile(filepath.Join(steamPath, "xinput1_4.dll"))
	a.backupFile(filepath.Join(steamPath, "dwmapi.dll"))
	a.backupFile(filepath.Join(steamPath, "bin", "x86launcher.exe"))

	fileList := []string{
		"GreenLuma2026_Files", "DLLInjector.exe", "DLLInjector.ini",
		"GreenLuma_2026_x64.dll", "GreenLuma_2026_x86.dll",
		"GreenLumaSettings_2026.exe", "x86launcher.exe",
	}
	for _, item := range fileList {
		src := filepath.Join(srcGl, item)
		dst := filepath.Join(steamPath, item)
		if dirExists(src) {
			if err := copyDir(src, dst); err != nil {
				a.drmLog("gl", fmt.Sprintf("拷贝 %s 失败: %v", item, err))
			}
		} else if fileExists(src) {
			if err := copyFile(src, dst); err != nil {
				a.drmLog("gl", fmt.Sprintf("拷贝 %s 失败: %v", item, err))
			}
		} else {
			a.drmLog("gl", fmt.Sprintf("警告: GL文件不存在 %s", src))
		}
	}

	// x86launcher.exe 需要放在 bin 目录下才能接管 Steam 启动
	launcherSrc := filepath.Join(steamPath, "x86launcher.exe")
	launcherDst := filepath.Join(steamPath, "bin", "x86launcher.exe")
	if fileExists(launcherSrc) {
		os.MkdirAll(filepath.Dir(launcherDst), 0755)
		if err := os.Rename(launcherSrc, launcherDst); err != nil {
			if copyErr := copyFile(launcherSrc, launcherDst); copyErr == nil {
				os.Remove(launcherSrc)
			} else {
				a.drmLog("gl", fmt.Sprintf("移动 x86launcher.exe 失败: %v", copyErr))
			}
		}
	}

	a.drmLog("gl", "GreenLuma注入完成")
	return true
}

func (a *App) backupFile(file string) {
	if !fileExists(file) {
		return
	}
	backup := file + ".bak"
	if !fileExists(backup) {
		copyFile(file, backup)
		a.drmLog("gl", fmt.Sprintf("已备份: %s", filepath.Base(file)))
	}
}

func (a *App) restoreGlFiles(steamPath string) {
	restore := func(original, backup string) bool {
		if !fileExists(backup) {
			return false
		}
		if fileExists(original) {
			os.Remove(original)
		}
		if err := os.Rename(backup, original); err == nil {
			a.drmLog("gl", fmt.Sprintf("已恢复: %s", filepath.Base(original)))
			return true
		}
		return false
	}

	// xinput1_4.dll / dwmapi.dll：有备份则还原，无备份说明是 GreenLuma 生成的，直接删除
	for _, name := range []string{"xinput1_4.dll", "dwmapi.dll"} {
		original := filepath.Join(steamPath, name)
		if !restore(original, original+".bak") && fileExists(original) {
			os.Remove(original)
		}
	}
	restore(filepath.Join(steamPath, "bin", "x86launcher.exe"),
		filepath.Join(steamPath, "bin", "x86launcher.exe.bak"))

	glItems := []string{
		"GreenLuma2026_Files", "DLLInjector.exe", "DLLInjector.ini",
		"GreenLuma_2026_x64.dll", "GreenLuma_2026_x86.dll",
		"GreenLumaSettings_2026.exe", "x86launcher.exe", "hid.dll", "x64launcher.exe",
	}
	for _, item := range glItems {
		p := filepath.Join(steamPath, item)
		if dirExists(p) {
			os.RemoveAll(p)
		} else if fileExists(p) {
			os.Remove(p)
		}
	}
	a.drmLog("gl", "GreenLuma环境已清理")
}

func (a *App) killSteamProcesses() {
	for _, name := range []string{"steam.exe", "steamwebhelper.exe"} {
		cmd := exec.Command("taskkill", "/F", "/IM", name)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Run()
	}
	a.drmLog("gl", "已结束Steam进程")
}

// ── OST 模式授权 ───────────────────────────────────────────────────────────

// AuthorizeOstMode 将 AppTicket / ETicket 以 OpenSteamTools 可识别的
// setAppTicket / setETicket 语句写入对应 lua 配置并重启 Steam。
func (a *App) AuthorizeOstMode(info DrmAuthInfo) DrmResult {
	a.drmLog("ost", "开始OST模式授权...")

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DrmResult{false, "未能在注册表找到Steam安装路径"}
	}

	appTicket, err1 := base64.StdEncoding.DecodeString(info.TicketB64)
	encTicket, err2 := base64.StdEncoding.DecodeString(info.EncryptedTicketB64)
	if err1 != nil || err2 != nil || len(appTicket) == 0 || len(encTicket) == 0 {
		return DrmResult{false, "ticket 解码失败"}
	}

	luaDir := stLuaDir(steamPath, "opensteamtools")
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return DrmResult{false, fmt.Sprintf("创建 lua 目录失败: %v", err)}
	}
	luaPath := filepath.Join(luaDir, fmt.Sprintf("%d.lua", info.AppID))

	// 保留原有的 addappid 入库配置，只替换与本次 AppID 相关的旧授权语句
	var kept []string
	if fileExists(luaPath) {
		raw, readErr := os.ReadFile(luaPath)
		if readErr != nil {
			return DrmResult{false, fmt.Sprintf("读取 lua 失败: %v", readErr)}
		}
		legacyRe := denuvoLegacyLineRe(info.AppID)
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			if legacyRe.MatchString(line) {
				continue
			}
			kept = append(kept, line)
		}
	}

	ticketLines := fmt.Sprintf(
		"-- D加密授权 (OpenSteamTools)\nsetAppTicket(%d, \"%s\")\nsetETicket(%d, \"%s\")\n",
		info.AppID, strings.ToUpper(hex.EncodeToString(appTicket)),
		info.AppID, strings.ToUpper(hex.EncodeToString(encTicket)),
	)
	content := ticketLines
	if body := strings.TrimSpace(strings.Join(kept, "\n")); body != "" {
		content = ticketLines + body + "\n"
	}
	if err := writeTextAtomic(luaPath, content); err != nil {
		return DrmResult{false, fmt.Sprintf("写入 lua 失败: %v", err)}
	}
	a.drmLog("ost", fmt.Sprintf("已写入 lua: %s", filepath.Base(luaPath)))

	a.killSteamProcesses()
	a.restartSteam(steamPath)

	return DrmResult{true, "OST模式授权成功！Steam 正在重启..."}
}

func (a *App) restartSteam(steamPath string) {
	steamExe := filepath.Join(steamPath, "steam.exe")
	if fileExists(steamExe) {
		cmd := exec.Command(steamExe)
		cmd.Dir = steamPath
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Start()
		a.drmLog("ost", "已重新启动 Steam")
	}
}

// ── e0 错误修复 ────────────────────────────────────────────────────────────

// FixE0Error 写入注册表修复 e0 错误。
func (a *App) FixE0Error(appid int64, steamid int64) DrmResult {
	if appid <= 0 || steamid <= 0 {
		return DrmResult{false, "AppID 或 SteamID 格式非法"}
	}
	keyPath := fmt.Sprintf(`Software\Valve\Steam\Apps\%d`, appid)
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath,
		registry.SET_VALUE|registry.WRITE|regWOW64Key64)
	if err != nil {
		return DrmResult{false, fmt.Sprintf("修复失败: %v", err)}
	}
	defer key.Close()
	if err := key.SetQWordValue("steamID", uint64(steamid)); err != nil {
		return DrmResult{false, fmt.Sprintf("修复失败: %v", err)}
	}
	// OpenSteamTool 优先读取 REG_SZ 的 SteamID，同步写入以免落到旧账号
	if err := key.SetStringValue("SteamID", strconv.FormatInt(steamid, 10)); err != nil {
		a.drmLog("extractor", fmt.Sprintf("写入 SteamID(REG_SZ) 失败: %v", err))
	}
	msg := fmt.Sprintf("已写入注册表: HKCU\\%s -> steamID = %d", keyPath, steamid)
	a.drmLog("extractor", msg)
	return DrmResult{true, "尝试修复成功，不包100%！"}
}
