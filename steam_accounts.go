package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// SteamAccount represents a Steam login account read from loginusers.vdf.
type SteamAccount struct {
	SteamID          string `json:"steamid"`
	AccountName      string `json:"account_name"`
	PersonaName      string `json:"persona_name"`
	MostRecent       bool   `json:"most_recent"`
	RememberPassword bool   `json:"remember_password"`
	AllowAutoLogin   bool   `json:"allow_auto_login"`
	WantsOfflineMode bool   `json:"wants_offline_mode"`
}

// SteamAccountResult is returned by account-related binding methods.
type SteamAccountResult struct {
	Success  bool           `json:"success"`
	Message  string         `json:"message"`
	Accounts []SteamAccount `json:"accounts"`
	Active   string         `json:"active"`
}

// steamAccountManager provides access to saved Steam accounts.
type steamAccountManager struct {
	mu sync.RWMutex
}

func newSteamAccountManager() *steamAccountManager {
	return &steamAccountManager{}
}

// getSteamPath returns the Steam installation path from the registry.
func (m *steamAccountManager) getSteamPath() string {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()

	steamPath, _, err := key.GetStringValue("SteamPath")
	if err != nil {
		return ""
	}
	return steamPath
}

// getLoginUsersPath returns the path to Steam's loginusers.vdf.
func (m *steamAccountManager) getLoginUsersPath() string {
	steamPath := m.getSteamPath()
	if steamPath == "" {
		return ""
	}
	return filepath.Join(steamPath, "config", "loginusers.vdf")
}

// getSteamExe returns the path to steam.exe.
func (m *steamAccountManager) getSteamExe() string {
	steamPath := m.getSteamPath()
	if steamPath == "" {
		return ""
	}
	return filepath.Join(steamPath, "steam.exe")
}

// parseLoginUsersVDF parses Steam's loginusers.vdf into a list of accounts.
// Accounts are sorted so that the most recently used account appears first.
func (m *steamAccountManager) parseLoginUsersVDF() ([]SteamAccount, string, error) {
	path := m.getLoginUsersPath()
	if path == "" {
		return nil, "", fmt.Errorf("未找到 Steam 路径")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, "", fmt.Errorf("未找到 loginusers.vdf: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("读取 loginusers.vdf 失败: %w", err)
	}

	users, err := parseVDFUsers(string(data))
	if err != nil {
		return nil, "", fmt.Errorf("解析 loginusers.vdf 失败: %w", err)
	}

	var accounts []SteamAccount
	var active string
	for steamID, info := range users {
		acc := SteamAccount{
			SteamID:          steamID,
			AccountName:      info["AccountName"],
			PersonaName:      info["PersonaName"],
			MostRecent:       info["MostRecent"] == "1",
			RememberPassword: info["RememberPassword"] == "1",
			AllowAutoLogin:   info["AllowAutoLogin"] == "1",
			WantsOfflineMode: info["WantsOfflineMode"] == "1",
		}
		if acc.MostRecent && active == "" {
			active = acc.AccountName
		}
		accounts = append(accounts, acc)
	}

	sort.Slice(accounts, func(i, j int) bool {
		if accounts[i].MostRecent != accounts[j].MostRecent {
			return accounts[i].MostRecent && !accounts[j].MostRecent
		}
		return accounts[i].AccountName < accounts[j].AccountName
	})

	return accounts, active, nil
}

// readLoginUsersRaw reads loginusers.vdf and returns the raw users block.
func (m *steamAccountManager) readLoginUsersRaw() (map[string]map[string]string, error) {
	path := m.getLoginUsersPath()
	if path == "" {
		return nil, fmt.Errorf("未找到 Steam 路径")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 loginusers.vdf 失败: %w", err)
	}
	return parseVDFUsers(string(data))
}

// writeLoginUsersRaw writes the users block back to loginusers.vdf.
func (m *steamAccountManager) writeLoginUsersRaw(users map[string]map[string]string) error {
	path := m.getLoginUsersPath()
	if path == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}
	return os.WriteFile(path, []byte(buildLoginUsersVDF(users)), 0644)
}

// parseVDFUsers performs a minimal parse of the "users" block in loginusers.vdf.
func parseVDFUsers(content string) (map[string]map[string]string, error) {
	users := make(map[string]map[string]string)

	usersIdx := strings.Index(content, `"users"`)
	if usersIdx == -1 {
		return users, nil
	}

	// Split into lines to walk the structure.
	lines := strings.Split(content[usersIdx:], "\n")
	depth := 0
	var currentUser string
	var currentBlock map[string]string
	inBlock := false

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		if line == "{" {
			depth++
			if depth == 2 {
				inBlock = true
				currentBlock = make(map[string]string)
			}
			continue
		}

		if line == "}" {
			if depth == 2 && inBlock {
				if currentUser != "" {
					users[currentUser] = currentBlock
				}
				inBlock = false
				currentUser = ""
				currentBlock = nil
			}
			depth--
			if depth <= 0 {
				break
			}
			continue
		}

		if depth == 1 && !inBlock {
			parts := splitVDFKeyValue(line)
			if len(parts) >= 1 {
				currentUser = parts[0]
			}
			continue
		}

		if depth == 2 && inBlock {
			parts := splitVDFKeyValue(line)
			if len(parts) >= 2 {
				currentBlock[parts[0]] = parts[1]
			}
		}
	}

	return users, nil
}

// splitVDFKeyValue extracts quoted key/value pairs from a VDF line.
func splitVDFKeyValue(line string) []string {
	var parts []string
	var current strings.Builder
	inQuote := false
	escaped := false
	for _, r := range line {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '"' {
			if inQuote {
				parts = append(parts, current.String())
				current.Reset()
			}
			inQuote = !inQuote
			continue
		}
		if inQuote {
			current.WriteRune(r)
		}
	}
	return parts
}

// buildLoginUsersVDF rebuilds the users block of loginusers.vdf.
func buildLoginUsersVDF(users map[string]map[string]string) string {
	var b strings.Builder
	b.WriteString("\"users\"\n")
	b.WriteString("{\n")
	for steamID, info := range users {
		b.WriteString(fmt.Sprintf("\t\"%s\"\n", escapeVDF(steamID)))
		b.WriteString("\t{\n")
		for _, key := range orderedVDFKeys(info) {
			b.WriteString(fmt.Sprintf("\t\t\"%s\"\t\t\"%s\"\n", escapeVDF(key), escapeVDF(info[key])))
		}
		b.WriteString("\t}\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// orderedVDFKeys returns a stable order for VDF keys.
func orderedVDFKeys(info map[string]string) []string {
	order := []string{
		"AccountName",
		"PersonaName",
		"RememberPassword",
		"WantsOfflineMode",
		"AllowAutoLogin",
		"MostRecent",
		"Timestamp",
	}
	seen := make(map[string]bool)
	var keys []string
	for _, k := range order {
		if _, ok := info[k]; ok {
			keys = append(keys, k)
			seen[k] = true
		}
	}
	var remaining []string
	for k := range info {
		if !seen[k] {
			remaining = append(remaining, k)
		}
	}
	sort.Strings(remaining)
	keys = append(keys, remaining...)
	return keys
}

func escapeVDF(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return s
}

// GetSteamAccounts returns all Steam accounts and the currently active one.
func (a *App) GetSteamAccounts() SteamAccountResult {
	accounts, active, err := a.accounts.parseLoginUsersVDF()
	if err != nil {
		return SteamAccountResult{Success: false, Message: err.Error(), Accounts: []SteamAccount{}}
	}
	return SteamAccountResult{Success: true, Accounts: accounts, Active: active}
}

// SwitchSteamAccount switches to the given account and restarts Steam.
func (a *App) SwitchSteamAccount(accountName string) SteamAccountResult {
	accountName = strings.TrimSpace(accountName)
	if accountName == "" {
		return SteamAccountResult{Success: false, Message: "账号名不能为空"}
	}

	accounts, active, err := a.accounts.parseLoginUsersVDF()
	if err != nil {
		return SteamAccountResult{Success: false, Message: err.Error()}
	}

	var target SteamAccount
	found := false
	for _, acc := range accounts {
		if strings.EqualFold(acc.AccountName, accountName) {
			target = acc
			found = true
			break
		}
	}
	if !found {
		return SteamAccountResult{Success: false, Message: "未找到账号: " + accountName}
	}

	if err := a.updateLoginUsersForAccount(target); err != nil {
		return SteamAccountResult{Success: false, Message: "更新 loginusers.vdf 失败: " + err.Error()}
	}

	if err := a.setSteamAutoLoginUser(accountName, target.RememberPassword); err != nil {
		return SteamAccountResult{Success: false, Message: "写入注册表失败: " + err.Error()}
	}

	if err := a.restartSteamWithAccount(accountName); err != nil {
		return SteamAccountResult{Success: false, Message: "重启 Steam 失败: " + err.Error()}
	}

	return SteamAccountResult{Success: true, Message: "已切换到 " + accountName + " 并重启 Steam", Accounts: accounts, Active: active}
}

// RestartSteam stops and restarts Steam with the current active account.
func (a *App) RestartSteam() SteamAccountResult {
	accounts, active, err := a.accounts.parseLoginUsersVDF()
	if err != nil {
		accounts = []SteamAccount{}
	}

	if err := a.restartSteamWithAccount(""); err != nil {
		return SteamAccountResult{Success: false, Message: "重启 Steam 失败: " + err.Error()}
	}

	return SteamAccountResult{Success: true, Message: "Steam 已重启", Accounts: accounts, Active: active}
}

// RestartSteamOptionally restarts Steam. If accountName is non-empty,
// it switches to that account before restarting. When unlockMode is false,
// the active unlocker directory is temporarily renamed so Steam starts
// without the unlocker, then restored after 3 seconds.
func (a *App) RestartSteamOptionally(accountName string, unlockMode bool) SteamAccountResult {
	accountName = strings.TrimSpace(accountName)

	accounts, active, err := a.accounts.parseLoginUsersVDF()
	if err != nil {
		accounts = []SteamAccount{}
	}

	if accountName != "" {
		var target SteamAccount
		found := false
		for _, acc := range accounts {
			if strings.EqualFold(acc.AccountName, accountName) {
				target = acc
				found = true
				break
			}
		}
		if !found {
			return SteamAccountResult{Success: false, Message: "未找到账号: " + accountName, Accounts: accounts, Active: active}
		}
		if err := a.updateLoginUsersForAccount(target); err != nil {
			return SteamAccountResult{Success: false, Message: "更新 loginusers.vdf 失败: " + err.Error(), Accounts: accounts, Active: active}
		}
		if err := a.setSteamAutoLoginUser(accountName, target.RememberPassword); err != nil {
			return SteamAccountResult{Success: false, Message: "写入注册表失败: " + err.Error(), Accounts: accounts, Active: active}
		}
	}

	var renamed *renamedUnlockerDir
	if !unlockMode {
		var err error
		renamed, err = a.temporarilyDisableUnlocker()
		if err != nil {
			return SteamAccountResult{Success: false, Message: "临时禁用解锁器失败: " + err.Error(), Accounts: accounts, Active: active}
		}
	}

	if err := a.restartSteamWithAccount(accountName); err != nil {
		if renamed != nil {
			renamed.restore()
		}
		return SteamAccountResult{Success: false, Message: "重启 Steam 失败: " + err.Error(), Accounts: accounts, Active: active}
	}

	if renamed != nil {
		go func() {
			time.Sleep(3 * time.Second)
			if err := renamed.restore(); err != nil {
				log.Printf("restore unlocker dir failed: %v", err)
			}
		}()
	}

	msg := "Steam 已重启"
	if accountName != "" {
		msg = "已切换到 " + accountName + " 并重启 Steam"
	}
	return SteamAccountResult{Success: true, Message: msg, Accounts: accounts, Active: active}
}

// renamedUnlockerDir tracks a directory that was temporarily renamed.
type renamedUnlockerDir struct {
	original string
	backup   string
}

// restore moves the backup directory back to its original name.
// If Steam recreated an empty original directory while the unlocker was
// disabled, the stale original is removed first so the real config is restored.
func (r *renamedUnlockerDir) restore() error {
	if r == nil || r.original == "" || r.backup == "" {
		return nil
	}
	if !fileExists(r.backup) {
		return nil
	}

	var lastErr error
	for i := 0; i < 5; i++ {
		if i > 0 {
			time.Sleep(time.Duration(i) * 500 * time.Millisecond)
		}

		if fileExists(r.original) {
			if err := os.RemoveAll(r.original); err != nil {
				lastErr = err
				continue
			}
		}

		if err := os.Rename(r.backup, r.original); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return fmt.Errorf("恢复解锁器目录失败: %w", lastErr)
}

// temporarilyDisableUnlocker renames the active unlocker configuration
// directory so Steam starts without loading the unlocker. Steam is terminated
// first to prevent it from recreating the directory while it is being renamed.
func (a *App) temporarilyDisableUnlocker() (*renamedUnlockerDir, error) {
	steamPath := a.accounts.getSteamPath()
	if steamPath == "" {
		return nil, nil
	}

	unlockerType := a.games.detectUnlockerType(steamPath)
	if strings.HasPrefix(unlockerType, "conflict:") {
		return nil, fmt.Errorf("检测到多个解锁工具冲突，请先强制指定内核")
	}

	var original string
	switch unlockerType {
	case "opensteamtools":
		original = stLuaDir(steamPath, "opensteamtools")
	case "steamtools":
		original = filepath.Join(steamPath, "config", "stplug-in")
	default:
		return nil, nil
	}

	if !isDir(original) {
		return nil, nil
	}

	backup := original + "-1"

	// If a previous operation left the backup behind, recover it first so the
	// real unlocker config is restored before we create a fresh backup.
	if fileExists(backup) {
		if fileExists(original) {
			if err := os.RemoveAll(original); err != nil {
				return nil, fmt.Errorf("清理已存在的原始目录失败: %w", err)
			}
		}
		if err := os.Rename(backup, original); err != nil {
			return nil, fmt.Errorf("恢复已有备份目录失败: %w", err)
		}
	}

	// Terminate Steam before renaming to avoid file locks and to prevent Steam
	// from recreating the directory while it is still running.
	a.killSteam()

	if !isDir(original) {
		return nil, nil
	}

	if err := os.Rename(original, backup); err != nil {
		return nil, err
	}

	return &renamedUnlockerDir{original: original, backup: backup}, nil
}

// restoreAnyLeftoverUnlockerBackups recovers unlocker directories that were
// left behind by a previous interrupted session.
func (a *App) restoreAnyLeftoverUnlockerBackups() {
	steamPath := a.accounts.getSteamPath()
	if steamPath == "" {
		return
	}
	ostDir := stLuaDir(steamPath, "opensteamtools")
	pairs := []struct{ original, backup string }{
		{ostDir, ostDir + "-1"},
		{filepath.Join(steamPath, "config", "lua"), filepath.Join(steamPath, "config", "lua-1")},
		{filepath.Join(steamPath, "config", "stplug-in"), filepath.Join(steamPath, "config", "stplug-in-1")},
	}
	for _, p := range pairs {
		if !fileExists(p.backup) {
			continue
		}
		r := &renamedUnlockerDir{original: p.original, backup: p.backup}
		if err := r.restore(); err != nil {
			log.Printf("restore leftover unlocker backup failed: %v", err)
		}
	}
}

// killSteam terminates Steam processes and waits until steam.exe is no longer
// running, up to a short timeout.
func (a *App) killSteam() {
	cmd := exec.Command("taskkill", "/F", "/IM", "steam.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
	cmd2 := exec.Command("taskkill", "/F", "/IM", "steamwebhelper.exe")
	cmd2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd2.Run()

	steamExe := a.accounts.getSteamExe()
	if steamExe == "" {
		time.Sleep(1500 * time.Millisecond)
		return
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(steamExe); err == nil {
			cmd3 := exec.Command("tasklist", "/FI", "IMAGENAME eq steam.exe", "/FO", "CSV", "/NH")
			cmd3.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			out, err := cmd3.Output()
			if err == nil && strings.Contains(strings.ToLower(string(out)), "steam.exe") {
				time.Sleep(300 * time.Millisecond)
				continue
			}
		}
		break
	}

	time.Sleep(500 * time.Millisecond)
}

// GetSteamAvatarBase64 returns the Steam avatar for the given steamid as a base64 data URL.
// 优先读取 Steam 本地头像缓存 config/avatarcache/{steamId}.png，
// 本地不存在时回退到远程获取。
func (a *App) GetSteamAvatarBase64(steamid string) string {
	steamid = strings.TrimSpace(steamid)
	if steamid == "" {
		return ""
	}

	// 1. 优先读取 Steam 本地头像缓存
	if cached := a.getAvatarFromLocalCache(steamid); cached != "" {
		return cached
	}

	// 2. 本地无缓存时从远程获取
	return a.getAvatarFromRemote(steamid)
}

// getAvatarFromLocalCache 从 Steam 本地缓存读取头像并返回 base64 data URL。
// 对应 Fluent-Steam-Lua-main 中的 GetAvatarPath / avatarcache 机制。
func (a *App) getAvatarFromLocalCache(steamid string) string {
	steamPath := a.getEffectiveSteamPath()
	if steamPath == "" {
		steamPath = getSteamInstallPath()
	}
	if steamPath == "" {
		return ""
	}

	cachePath := filepath.Join(steamPath, "config", "avatarcache", steamid+".png")
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return ""
	}
	if len(data) == 0 {
		return ""
	}

	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

// getAvatarFromRemote 从 Steam 社区远程获取头像。
func (a *App) getAvatarFromRemote(steamid string) string {
	client := &http.Client{Timeout: 10 * time.Second}
	profileURL := fmt.Sprintf("https://steamcommunity.com/profiles/%s?xml=1", steamid)
	req, err := http.NewRequest("GET", profileURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}

	avatarURL := extractAvatarFull(string(data))
	if avatarURL == "" {
		return ""
	}

	imgReq, err := http.NewRequest("GET", avatarURL, nil)
	if err != nil {
		return ""
	}
	imgReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	imgResp, err := client.Do(imgReq)
	if err != nil {
		return ""
	}
	defer imgResp.Body.Close()
	if imgResp.StatusCode != http.StatusOK {
		return ""
	}

	imgData, err := io.ReadAll(imgResp.Body)
	if err != nil {
		return ""
	}

	contentType := imgResp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/jpeg"
	}
	return fmt.Sprintf("data:%s;base64,%s", contentType, base64.StdEncoding.EncodeToString(imgData))
}

var avatarFullRegex = regexp.MustCompile(`<avatarFull>\s*<!\[CDATA\[(.*?)\]\]>\s*</avatarFull>`)

// extractAvatarFull extracts the avatarFull URL from Steam community XML.
func extractAvatarFull(xmlContent string) string {
	m := avatarFullRegex.FindStringSubmatch(xmlContent)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// RemoveSteamAccount removes an account from loginusers.vdf.
func (a *App) RemoveSteamAccount(accountName string) SteamAccountResult {
	accountName = strings.TrimSpace(accountName)
	if accountName == "" {
		return SteamAccountResult{Success: false, Message: "账号名不能为空"}
	}

	users, err := a.accounts.readLoginUsersRaw()
	if err != nil {
		return SteamAccountResult{Success: false, Message: err.Error()}
	}

	var targetID string
	for sid, info := range users {
		if strings.EqualFold(info["AccountName"], accountName) {
			targetID = sid
			break
		}
	}
	if targetID == "" {
		return SteamAccountResult{Success: false, Message: "未找到账号: " + accountName}
	}

	delete(users, targetID)
	if err := a.accounts.writeLoginUsersRaw(users); err != nil {
		return SteamAccountResult{Success: false, Message: "保存 loginusers.vdf 失败: " + err.Error()}
	}

	accounts, active, _ := a.accounts.parseLoginUsersVDF()
	return SteamAccountResult{Success: true, Message: "已删除账号: " + accountName, Accounts: accounts, Active: active}
}

// updateLoginUsersForAccount marks the target account as MostRecent in loginusers.vdf.
func (a *App) updateLoginUsersForAccount(target SteamAccount) error {
	users, err := a.accounts.readLoginUsersRaw()
	if err != nil {
		return err
	}

	for sid, info := range users {
		if strings.EqualFold(info["AccountName"], target.AccountName) {
			info["MostRecent"] = "1"
			info["AllowAutoLogin"] = "1"
			if target.RememberPassword {
				info["RememberPassword"] = "1"
			}
		} else {
			info["MostRecent"] = "0"
			info["AllowAutoLogin"] = "0"
		}
		users[sid] = info
	}

	return a.accounts.writeLoginUsersRaw(users)
}

// getSteamAutoLoginUser reads the AutoLoginUser value from registry.
func (a *App) getSteamAutoLoginUser() (string, error) {
	reg, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer reg.Close()
	val, _, err := reg.GetStringValue("AutoLoginUser")
	return val, err
}

// setSteamAutoLoginUser writes the AutoLoginUser and RememberPassword values.
func (a *App) setSteamAutoLoginUser(username string, rememberPassword bool) error {
	reg, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.WRITE)
	if err != nil {
		return err
	}
	defer reg.Close()

	if err := reg.SetStringValue("AutoLoginUser", username); err != nil {
		return err
	}
	var remember uint32 = 0
	if rememberPassword {
		remember = 1
	}
	if err := reg.SetDWordValue("RememberPassword", remember); err != nil {
		return err
	}
	return nil
}

// restartSteamWithAccount terminates Steam processes and relaunches Steam.
// If accountName is non-empty, Steam is started with -login <accountName>.
func (a *App) restartSteamWithAccount(accountName string) error {
	cmd := exec.Command("taskkill", "/F", "/IM", "steam.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
	cmd2 := exec.Command("taskkill", "/F", "/IM", "steamwebhelper.exe")
	cmd2.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd2.Run()

	time.Sleep(1500 * time.Millisecond)

	steamExe := a.accounts.getSteamExe()
	if steamExe == "" {
		return fmt.Errorf("未找到 Steam 路径")
	}
	if _, err := os.Stat(steamExe); err != nil {
		return fmt.Errorf("未找到 steam.exe")
	}

	args := []string{}
	if accountName != "" {
		args = append(args, "-login", accountName)
	}

	cmd3 := exec.Command(steamExe, args...)
	cmd3.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd3.Start()
}
