package app

// D加密授权后端
// 从原项目 backend/drm_backend.py 与 backend/cw_extractor_core.py 提取核心逻辑，
// 移植到 Go，供前端 DrmPage 调用。仅供学习使用。

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows/registry"
)

// ── 常量 ───────────────────────────────────────────────────────────────────

// drmFixedKeySource 与原始 Python 实现保持一致（AES-256-CBC 固定密钥源）。
const drmFixedKeySource = "af0a3329787c9e6a6f3a1b69f841fd09a67cdfcade8b182d67a4442357815f60"

// drmSpecialAppList 部分游戏需要额外写入特殊 DLC 的 ticket。
var drmSpecialAppList = map[string][]int64{
	"2054970": {2593180, 2593190, 2593200, 2593210, 2593220, 2593230, 2593240, 2593250, 2593260},
}

func drmAESKey() []byte {
	h := sha256.Sum256([]byte(drmFixedKeySource))
	return h[:]
}

// ── 数据结构 ───────────────────────────────────────────────────────────────

// CwInfo 是解密后的 CW 授权结果，返回给前端并用于后续授权。
type CwInfo struct {
	AppID              int64  `json:"appid"`
	SteamID            int64  `json:"steam_id"`
	ValidFrom          string `json:"valid_from"`
	ValidTo            string `json:"valid_to"`
	TicketB64          string `json:"ticket_b64"`
	EncryptedTicketB64 string `json:"encrypted_ticket_b64"`
	RawDlcs            string `json:"raw_dlcs"`
	HasLua             bool   `json:"has_lua"`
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

func drmTsToStr(ts int64) string {
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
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

// ── AES-CBC ────────────────────────────────────────────────────────────────

func aesCBCDecrypt(key, iv, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("密文长度不是块大小的整数倍")
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(data))
	mode.CryptBlocks(plain, data)
	return pkcs7Unpad(plain, aes.BlockSize)
}

func aesCBCEncrypt(key, iv, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	mode := cipher.NewCBCEncrypter(block, iv)
	padded := pkcs7Pad(data, aes.BlockSize)
	out := make([]byte, len(padded))
	mode.CryptBlocks(out, padded)
	return out, nil
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("空数据")
	}
	pad := int(data[len(data)-1])
	if pad < 1 || pad > blockSize {
		return nil, fmt.Errorf("无效的填充")
	}
	return data[:len(data)-pad], nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	return append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

// ── CWPS 本地文件解密 ──────────────────────────────────────────────────────

// DecryptCwFile 解密本地 .cw 文件（CWPS 二进制格式）。
func (a *App) DecryptCwFile(path string) (*CwInfo, error) {
	a.drmLog("gbe", fmt.Sprintf("正在解密 CW 文件: %s", path))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 16+4 {
		return nil, fmt.Errorf("文件过小，不是合法的 CW 文件")
	}
	iv := data[:16]
	plain, err := aesCBCDecrypt(drmAESKey(), iv, data[16:])
	if err != nil {
		return nil, fmt.Errorf("解密失败: %v", err)
	}
	if len(plain) < 4 || string(plain[:4]) != "CWPS" {
		return nil, fmt.Errorf("无效文件头 (不是 CWPS 格式)")
	}

	pos := 4
	if len(plain) < pos+40 {
		return nil, fmt.Errorf("CW 数据损坏")
	}
	timeoutStart := int64(binary.LittleEndian.Uint64(plain[pos:]))
	pos += 8
	timeoutEnd := int64(binary.LittleEndian.Uint64(plain[pos:]))
	pos += 8
	appid := int32(binary.LittleEndian.Uint32(plain[pos:]))
	pos += 4
	ticketLen := int32(binary.LittleEndian.Uint32(plain[pos:]))
	pos += 4
	encryptedLen := int32(binary.LittleEndian.Uint32(plain[pos:]))
	pos += 4
	steamID := int64(binary.LittleEndian.Uint64(plain[pos:]))
	pos += 8

	// 尝试读取 lua_len（40 字节头）；若空间不足则回退到 36 字节头（无 lua_len）。
	hasLua := pos+4+int(ticketLen)+int(encryptedLen) <= len(plain)
	if hasLua {
		pos += 4
	}

	if pos+int(ticketLen)+int(encryptedLen) > len(plain) {
		return nil, fmt.Errorf("CW 数据长度不一致")
	}
	ticket := plain[pos : pos+int(ticketLen)]
	pos += int(ticketLen)
	encryptedTicket := plain[pos : pos+int(encryptedLen)]

	rawDlcs := ""
	if startIdx := bytes.Index(plain, []byte("[app::dlcs]")); startIdx != -1 {
		rest := plain[startIdx:]
		if endIdx := bytes.Index(rest[11:], []byte("\n[")); endIdx != -1 {
			rawDlcs = string(rest[:11+endIdx])
		} else {
			rawDlcs = string(rest)
		}
	}

	return &CwInfo{
		AppID:              int64(appid),
		SteamID:            steamID,
		ValidFrom:          drmTsToStr(timeoutStart),
		ValidTo:            drmTsToStr(timeoutEnd),
		TicketB64:          base64.StdEncoding.EncodeToString(ticket),
		EncryptedTicketB64: base64.StdEncoding.EncodeToString(encryptedTicket),
		RawDlcs:            rawDlcs,
		HasLua:             hasLua,
	}, nil
}

// ── CWSQ 在线/本地提取文件解密 ────────────────────────────────────────────

// parseCWSQ 解析 CWSQ（JSON）格式的 CW 明文。
func parseCWSQ(plain []byte) (*CwInfo, error) {
	if len(plain) < 16 || string(plain[:4]) != "CWSQ" {
		return nil, fmt.Errorf("不是合法 CW 文件")
	}
	pos := 4
	pos += 8 // 跳过头部 timeout_start (uint64)
	jsonLen := int32(binary.LittleEndian.Uint32(plain[pos:]))
	pos += 4
	if pos+int(jsonLen) > len(plain) {
		return nil, fmt.Errorf("CW 数据损坏")
	}
	jsonBytes := plain[pos : pos+int(jsonLen)]

	var js struct {
		Metadata struct {
			AppID            int64   `json:"appid"`
			SteamID          int64   `json:"steam_id"`
			CreatedTimestamp float64 `json:"created_timestamp"`
			ExpiresTimestamp float64 `json:"expires_timestamp"`
		} `json:"metadata"`
		AuthData struct {
			AppTicket       string `json:"app_ticket"`
			EncryptedTicket string `json:"encrypted_ticket"`
		} `json:"auth_data"`
		Extensions struct {
			Dlcs string `json:"dlcs"`
		} `json:"extensions"`
	}
	if err := json.Unmarshal(jsonBytes, &js); err != nil {
		return nil, fmt.Errorf("解析 CW JSON 失败: %v", err)
	}

	appTicket, _ := hex.DecodeString(js.AuthData.AppTicket)
	encTicket, _ := hex.DecodeString(js.AuthData.EncryptedTicket)

	return &CwInfo{
		AppID:              js.Metadata.AppID,
		SteamID:            js.Metadata.SteamID,
		ValidFrom:          drmTsToStr(int64(js.Metadata.CreatedTimestamp)),
		ValidTo:            drmTsToStr(int64(js.Metadata.ExpiresTimestamp)),
		TicketB64:          base64.StdEncoding.EncodeToString(appTicket),
		EncryptedTicketB64: base64.StdEncoding.EncodeToString(encTicket),
		RawDlcs:            js.Extensions.Dlcs,
	}, nil
}

// DownloadCwByAuthCode 通过授权码从远程下载并解密 CW 文件。
func (a *App) DownloadCwByAuthCode(code string) (*CwInfo, error) {
	a.drmLog("gbe", fmt.Sprintf("正在使用授权码 '%s' 下载 CW ...", code))
	if code == "" {
		return nil, fmt.Errorf("授权码为空")
	}

	client := drmInsecureClient()

	a.drmLog("gbe", "正在获取远程 API 域名 ...")
	resp, err := client.Get("https://api.ksmlc.cn/SteamUnlockFileManager/version.json")
	if err != nil {
		return nil, fmt.Errorf("获取 API 域名失败: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var ver struct {
		CwWeb string `json:"cw_web"`
	}
	if err := json.Unmarshal(body, &ver); err != nil || ver.CwWeb == "" {
		return nil, fmt.Errorf("解析 API 域名失败")
	}
	domain := ver.CwWeb
	a.drmLog("gbe", fmt.Sprintf("API 域名: %s", domain))

	a.drmLog("gbe", "开始下载授权文件 ...")
	rsp, err := client.Get(fmt.Sprintf("https://%s/api/auth/%s/download", domain, code))
	if err != nil {
		return nil, fmt.Errorf("下载失败: %v", err)
	}
	data, _ := io.ReadAll(rsp.Body)
	rsp.Body.Close()
	if len(data) == 0 {
		return nil, fmt.Errorf("授权码无效或已过期")
	}

	if len(data) < 16 {
		return nil, fmt.Errorf("不是合法 CW 文件")
	}
	iv := data[:16]
	plain, err := aesCBCDecrypt(drmAESKey(), iv, data[16:])
	if err != nil {
		return nil, fmt.Errorf("解密失败: %v", err)
	}
	info, err := parseCWSQ(plain)
	if err != nil {
		return nil, err
	}
	a.drmLog("gbe", fmt.Sprintf("下载成功，AppID: %d", info.AppID))
	return info, nil
}

func drmInsecureClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}

// ── 文件选择（供前端调用） ──────────────────────────────────────────────────

// SelectCwFile 打开文件对话框选择 .cw 授权文件，返回路径。
func (a *App) SelectCwFile() string {
	if a.app == nil {
		return ""
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择 CW 文件",
		CanChooseFiles: true,
		Filters: []application.FileFilter{
			{DisplayName: "CW Files", Pattern: "*.cw"},
			{DisplayName: "All Files", Pattern: "*.*"},
		},
	}).PromptForSingleSelection()
	if err != nil || selection == "" {
		return ""
	}
	return selection
}

// ── INI 生成（与原始 make_ini_from_cw_result 一致） ────────────────────────

func (info *CwInfo) dlcEntries() []string {
	var out []string
	for _, line := range strings.Split(info.RawDlcs, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func (info *CwInfo) makeIni() string {
	lines := []string{
		"[user::general]",
		fmt.Sprintf("account_name=User%d", info.SteamID%10000),
		fmt.Sprintf("account_steamid=%d", info.SteamID),
		"[user::sockets]",
		"connect=0",
		"[app::dlcs]",
		"unlock_all=0",
	}
	for _, e := range info.dlcEntries() {
		lines = append(lines, e)
	}
	return strings.Join(lines, "\n")
}

// ── GBE 模式授权 ───────────────────────────────────────────────────────────

// AuthorizeGbeMode 生成免 Steam 补丁到桌面。
func (a *App) AuthorizeGbeMode(info CwInfo, gameExe string, dlcIDs string, useLua bool) DrmResult {
	a.drmLog("gbe", "开始GBE模式授权...")

	appidStr := strconv.FormatInt(info.AppID, 10)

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
	os.WriteFile(filepath.Join(settingsDir, "configs.user.ini"), []byte(info.makeIni()), 0644)

	// ColdClientLoader.ini
	cold := fmt.Sprintf("[SteamClient]\nExe = %s\nAppId = %s\nSteamClientDll = steamclient.dll\nSteamClient64Dll = steamclient64.dll\n\n[Injection]\nexample:\nDllsToInjectFolder=extra_dlls\n", gameExe, appidStr)
	os.WriteFile(filepath.Join(patchDir, "ColdClientLoader.ini"), []byte(cold), 0644)

	// configs.app.ini（DLC）
	appIni := strings.Join([]string{"[app::dlcs]", "unlock_all=0"}, "\n")
	if entries := info.dlcEntries(); len(entries) > 0 {
		appIni = "[app::dlcs]\nunlock_all=0\n" + strings.Join(entries, "\n") + "\n"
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
func (a *App) AuthorizeGlMode(info CwInfo) DrmResult {
	a.drmLog("gl", "开始GreenLuma模式授权...")

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DrmResult{false, "未能在注册表找到Steam安装路径"}
	}

	a.killSteamProcesses()
	if !a.deployCwTickets(info, steamPath) {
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

func (a *App) deployCwTickets(info CwInfo, steamPath string) bool {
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
	for _, entry := range info.dlcEntries() {
		idx := strings.Index(entry, "=")
		if idx <= 0 {
			continue
		}
		id := strings.TrimSpace(entry[:idx])
		if isAllDigits(id) {
			ids = append(ids, id)
		}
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
func (a *App) AuthorizeOstMode(info CwInfo) DrmResult {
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

// ── CW 提取工具 ────────────────────────────────────────────────────────────

// ExtractAuthCode 提取票证并提交到服务器换取 Tools 授权码。
func (a *App) ExtractAuthCode(appid int64) DrmResult {
	a.drmLog("extractor", fmt.Sprintf("正在为 AppID %d 提取授权码...", appid))
	api, err := a.newSteamAPI(func(m string) { a.drmLog("extractor", m) })
	if err != nil {
		return DrmResult{false, err.Error()}
	}
	defer api.shutdown()

	if err := api.initialize(appid); err != nil {
		return DrmResult{false, err.Error()}
	}
	res, err := api.getTicket()
	if err != nil {
		return DrmResult{false, err.Error()}
	}
	ticketHex := strings.ToUpper(hex.EncodeToString(res.ticket))
	a.drmLog("extractor", "票证提取成功，正在提交到服务器 (drm.steam.run) ...")

	resp, err := drmInsecureClient().PostForm("https://drm.steam.run/api/submit_encrypted_ticket.php", url.Values{
		"appid":       {strconv.FormatInt(appid, 10)},
		"steamid":     {strconv.FormatUint(res.steamID, 10)},
		"ticket_data": {ticketHex},
		"usage_limit": {"-1"},
	})
	if err != nil {
		return DrmResult{false, fmt.Sprintf("提交服务器失败: %v", err)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var js struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			AuthCode string `json:"auth_code"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &js); err != nil {
		return DrmResult{false, fmt.Sprintf("解析服务器响应失败: %v", err)}
	}
	if !js.Success {
		return DrmResult{false, js.Message}
	}
	now := time.Now().Add(8 * time.Hour)
	expire := now.Add(30 * time.Minute)
	a.drmLog("extractor", fmt.Sprintf("授权有效期至：%s (北京时间)", expire.Format("2006-01-02 15:04")))
	return DrmResult{true, fmt.Sprintf("授权码: %s", js.Data.AuthCode)}
}

// ExtractCwFile 在本地离线生成 CW 文件（CWSQ 格式）。
func (a *App) ExtractCwFile(appid int64) DrmResult {
	a.drmLog("extractor", fmt.Sprintf("正在为 AppID %d 本地提取 CW 文件...", appid))

	if unsafe.Sizeof(uintptr(0)) != 8 {
		return DrmResult{false, "CW 提取需要 64 位进程"}
	}
	if !processesRunning("steam") {
		return DrmResult{false, "请先启动 Steam 并登录拥有该游戏的账号"}
	}
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DrmResult{false, "未能在注册表找到 Steam 安装路径"}
	}

	// 所有权票据必须通过 steamclient64.dll 的 GetAppOwnershipTicketData 获取：
	// steam_api64 的 GetAuthSessionTicket 返回的是连接会话票据，无法用于授权。
	payload, err := runDenuvoTicketWorker(context.Background(), appid, steamPath)
	if err != nil {
		return DrmResult{false, err.Error()}
	}
	appTicket, decErr := base64.StdEncoding.DecodeString(payload.AppTicketBase64)
	if decErr != nil || len(appTicket) < 20 {
		return DrmResult{false, "提取的所有权票据无效（过短）"}
	}
	encTicket, decErr := base64.StdEncoding.DecodeString(payload.ETicketBase64)
	if decErr != nil || len(encTicket) == 0 {
		return DrmResult{false, "提取结果缺少加密票据"}
	}
	steamID := int64(binary.LittleEndian.Uint64(appTicket[8:]))

	// DLC 列表仍由 steam_api64 的 SteamApps 接口读取
	owned := []string{}
	if api, apiErr := a.newSteamAPI(func(m string) { a.drmLog("extractor", m) }); apiErr != nil {
		a.drmLog("extractor", "扫描 DLC 失败: "+apiErr.Error())
	} else {
		if initErr := api.initialize(appid); initErr != nil {
			a.drmLog("extractor", "扫描 DLC 失败: "+initErr.Error())
		} else {
			a.drmLog("extractor", "正在扫描已拥有的 DLC...")
			owned = api.getOwnedDLCs()
		}
		api.shutdown()
	}
	dlcText := "[app::dlcs]\n"
	if len(owned) > 0 {
		dlcText += strings.Join(owned, "\n") + "\n"
	}

	now := time.Now().Add(8 * time.Hour)
	startTs := now.Unix()
	expireTs := now.Add(30 * time.Minute).Unix()

	exeDir := "."
	if e, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(e)
	}
	outDir := filepath.Join(exeDir, strconv.FormatInt(appid, 10))
	os.MkdirAll(outDir, 0755)
	outPath := filepath.Join(outDir, fmt.Sprintf("%d.cw", appid))

	if err := writeCWSQFile(outPath, appid, steamID, startTs, expireTs, encTicket, appTicket, dlcText); err != nil {
		return DrmResult{false, fmt.Sprintf("生成 CW 文件失败: %v", err)}
	}
	a.drmLog("extractor", fmt.Sprintf("已生成 CW 文件: %s (DLC 数: %d)", outPath, len(owned)))
	return DrmResult{true, fmt.Sprintf("已生成 CW 文件: %s", outPath)}
}

func writeCWSQFile(path string, appid, steamID, startTs, expireTs int64, encryptedTicket, appTicket []byte, dlcText string) error {
	cw := map[string]interface{}{
		"format_version": "3.0",
		"metadata": map[string]interface{}{
			"appid":             appid,
			"steam_id":          steamID,
			"created_timestamp": startTs,
			"expires_timestamp": expireTs,
		},
		"auth_data": map[string]interface{}{
			"app_ticket":       strings.ToUpper(hex.EncodeToString(appTicket)),
			"encrypted_ticket": strings.ToUpper(hex.EncodeToString(encryptedTicket)),
			"ticket_sizes": map[string]int{
				"app_ticket":       len(appTicket),
				"encrypted_ticket": len(encryptedTicket),
			},
		},
		"lua_script": map[string]interface{}{"enabled": false, "content": ""},
		"extensions": map[string]interface{}{"dlcs": dlcText},
	}
	jsonBytes, err := json.Marshal(cw)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	buf.WriteString("CWSQ")
	binary.Write(&buf, binary.LittleEndian, uint64(startTs))
	binary.Write(&buf, binary.LittleEndian, int32(len(jsonBytes)))
	buf.Write(jsonBytes)
	raw := buf.Bytes()

	iv := make([]byte, 16)
	if _, err := rand.Read(iv); err != nil {
		return err
	}
	enc, err := aesCBCEncrypt(drmAESKey(), iv, raw)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(iv, enc...), 0644)
}
