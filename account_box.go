package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

const (
	defaultManifestURL = "https://api.gitcode.com/api/v5/repos/zhouchentao666/FluentInstallAccountBox/raw/Account/manifest.json?ref=main"
	defaultVersionURL  = "https://api.gitcode.com/api/v5/repos/zhouchentao666/FluentInstallAccountBox/raw/Account/version.json?ref=main"
	defaultVerifyURL   = "https://api.gitcode.com/api/v5/repos/zhouchentao666/FluentInstallAccountBox/raw/Account/verify.json?ref=main"
)

// embeddedPrivateKeyPEM is the same key used in FluentInstallAccountBox.
const embeddedPrivateKeyPEM = `-----BEGIN PRIVATE KEY-----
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
57RjyRNhZGjd79bf0zBZ6lov
-----END PRIVATE KEY-----`

// AccountBoxEntry represents a single shared account entry (from the cloud).
type AccountBoxEntry struct {
	ID           string            `json:"id"`
	Title        string            `json:"title"`
	Game         string            `json:"game"`
	Note         string            `json:"note"`
	Tags         []string          `json:"tags"`
	UpdatedAt    string            `json:"updated_at"`
	AppID        string            `json:"app_id"`
	CoverURL     string            `json:"cover_url"`
	UsernameHint string            `json:"username_hint"`
	UsernameEnc  map[string]string `json:"username_enc"`
	PasswordEnc  map[string]string `json:"password_enc"`
}

// AccountBoxAccount is the decrypted view exposed to the frontend.
type AccountBoxAccount struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Game         string   `json:"game"`
	Note         string   `json:"note"`
	Tags         []string `json:"tags"`
	AppID        string   `json:"app_id"`
	CoverURL     string   `json:"cover_url"`
	UsernameHint string   `json:"username_hint"`
	DisplayTitle string   `json:"display_title"`
	Label        string   `json:"label"`
}

// AccountBoxResult is returned by account box API methods.
type AccountBoxResult struct {
	Success   bool                `json:"success"`
	Message   string              `json:"message"`
	Accounts  []AccountBoxAccount `json:"accounts"`
	Version   int                 `json:"version"`
	UpdatedAt string              `json:"updated_at"`
}

// AccountBoxVerifyResult is returned by the cloud-drive daily verification flow.
type AccountBoxVerifyResult struct {
	Success  bool   `json:"success"`
	Message  string `json:"message"`
	Verified bool   `json:"verified"`  // 今日已通过验证
	NeedCode bool   `json:"need_code"` // 需要弹出二维码+输入框
	URL      string `json:"url"`       // 解密后的网盘链接（用于显示二维码）
	Date     string `json:"date"`      // 今日日期 YYYY-MM-DD
}

// verifyDayEntry is a single day's verification entry inside the encrypted verify container.
type verifyDayEntry struct {
	Date     string `json:"date"`      // YYYY-MM-DD
	CodeHash string `json:"code_hash"` // sha256 of the 6-digit code (hex)
	URL      string `json:"url"`       // decrypted cloud-drive link for that day
}

type accountBoxManager struct {
	mu          sync.RWMutex
	privateKey  *rsa.PrivateKey
	deviceID    string
	session     []AccountBoxEntry
	version     int
	updatedAt   string
	wrappedKey  string
	dataKey     []byte
	initialized bool

	verifyDays   []verifyDayEntry
	verifyLoaded bool
}

func newAccountBoxManager() *accountBoxManager {
	m := &accountBoxManager{}
	m.loadPrivateKey()
	return m
}

func (m *accountBoxManager) loadPrivateKey() {
	block, _ := pem.Decode([]byte(embeddedPrivateKeyPEM))
	if block == nil {
		fmt.Println("[accountBox] 私钥 PEM 解析失败")
		return
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		fmt.Println("[accountBox] 私钥解析失败:", err)
		return
	}
	rsaKey, ok := key.(*rsa.PrivateKey)
	if !ok {
		fmt.Println("[accountBox] 私钥类型不是 RSA")
		return
	}
	m.privateKey = rsaKey

	pubDER, err := x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	if err != nil {
		fmt.Println("[accountBox] 公钥序列化失败:", err)
		return
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})
	// Match Python's device_id_of which does .strip() before hashing
	hash := sha256.Sum256(bytes.TrimSpace(pubPEM))
	m.deviceID = hex.EncodeToString(hash[:16])
	fmt.Println("[accountBox] 设备 ID:", m.deviceID)
}

func fetchJSON(url string, timeout time.Duration) (map[string]interface{}, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	return result, nil
}

// Sync fetches and decrypts the shared account library from the cloud.
func (m *accountBoxManager) Sync(silent bool) *AccountBoxResult {
	if m.privateKey == nil {
		return &AccountBoxResult{Success: false, Message: "设备密钥未初始化"}
	}

	manifest, err := fetchJSON(defaultManifestURL, 15*time.Second)
	if err != nil {
		return &AccountBoxResult{Success: false, Message: "获取清单失败: " + err.Error()}
	}

	encURL, _ := manifest["url"].(string)
	if encURL == "" {
		encURL, _ = manifest["enc"].(string)
	}
	if encURL == "" {
		return &AccountBoxResult{Success: false, Message: "云端 manifest 缺少 url 字段"}
	}

	container, err := fetchJSON(encURL, 30*time.Second)
	if err != nil {
		return &AccountBoxResult{Success: false, Message: "获取加密账号库失败: " + err.Error()}
	}

	accounts, version, updatedAt, wrappedKey, dataKey, err := m.decryptContainer(container)
	if err != nil {
		return &AccountBoxResult{Success: false, Message: "解密失败: " + err.Error()}
	}

	m.mu.Lock()
	m.session = accounts
	m.version = version
	m.updatedAt = updatedAt
	m.wrappedKey = wrappedKey
	m.dataKey = dataKey
	m.initialized = true
	m.mu.Unlock()

	exposed := m.buildExposedAccounts(accounts)

	return &AccountBoxResult{
		Success:   true,
		Message:   fmt.Sprintf("已同步 %d 个账号 (v%d)", len(accounts), version),
		Accounts:  exposed,
		Version:   version,
		UpdatedAt: updatedAt,
	}
}

// canonicalAAD produces the exact same bytes as Python's _canonical_aad:
//
//	json.dumps(header, sort_keys=True, ensure_ascii=False).encode("utf-8")
//
// The Python json.dumps default separators are (", ", ": ") which add spaces.
func canonicalAAD(header map[string]interface{}) []byte {
	keys := make([]string, 0, len(header))
	for k := range header {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteString(", ")
		}
		keyBytes, _ := json.Marshal(k)
		buf.Write(keyBytes)
		buf.WriteString(": ")
		valBytes, _ := json.Marshal(header[k])
		buf.Write(valBytes)
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

func (m *accountBoxManager) decryptContainer(container map[string]interface{}) ([]AccountBoxEntry, int, string, string, []byte, error) {
	plaintext, wrappedKeyB64, dataKey, err := m.decryptContainerBytes(container)
	if err != nil {
		return nil, 0, "", "", nil, err
	}

	var payload struct {
		Accounts []AccountBoxEntry `json:"accounts"`
	}
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return nil, 0, "", "", nil, fmt.Errorf("解析明文 JSON 失败: %w", err)
	}

	ver, _ := container["version"].(float64)
	updatedAt, _ := container["updated_at"].(string)

	return payload.Accounts, int(ver), updatedAt, wrappedKeyB64, dataKey, nil
}

// decryptContainerBytes decrypts an AES-GCM container (same format as the account
// library) and returns the raw plaintext plus the wrapped key / data key. It is
// shared by the account-library sync and the cloud-drive verification flow.
func (m *accountBoxManager) decryptContainerBytes(container map[string]interface{}) ([]byte, string, []byte, error) {
	containerVer, _ := container["v"].(float64)
	if containerVer < 2 {
		return nil, "", nil, fmt.Errorf("不支持的容器版本 v%.0f", containerVer)
	}

	// Build the canonical AAD header matching Python's _canonical_aad
	header := map[string]interface{}{
		"v":          int(containerVer),
		"alg":        container["alg"],
		"version":    container["version"],
		"updated_at": container["updated_at"],
	}
	aadJSON := canonicalAAD(header)

	recipients, ok := container["recipients"].(map[string]interface{})
	if !ok {
		return nil, "", nil, fmt.Errorf("容器缺少 recipients 字段")
	}

	// Match Python's approach: iterate all recipients and try each one with the private key
	var dataKey []byte
	var wrappedKeyB64 string
	for _, wrappedRaw := range recipients {
		wrappedStr, ok := wrappedRaw.(string)
		if !ok {
			continue
		}
		wrapped, err := base64.StdEncoding.DecodeString(wrappedStr)
		if err != nil {
			continue
		}
		dk, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, m.privateKey, wrapped, nil)
		if err != nil {
			continue
		}
		if len(dk) != 32 {
			continue
		}
		dataKey = dk
		wrappedKeyB64 = wrappedStr
		break
	}

	if dataKey == nil {
		return nil, "", nil, fmt.Errorf("云端账号库未授权本机设备")
	}

	nonceB64, _ := container["nonce"].(string)
	ciphertextB64, _ := container["ciphertext"].(string)
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil {
		return nil, "", nil, fmt.Errorf("nonce base64 解码失败: %w", err)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, "", nil, fmt.Errorf("密文 base64 解码失败: %w", err)
	}

	block, err := aes.NewCipher(dataKey)
	if err != nil {
		return nil, "", nil, fmt.Errorf("创建 AES cipher 失败: %w", err)
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, "", nil, fmt.Errorf("创建 AES-GCM 失败: %w", err)
	}

	// Use canonical AAD matching Python's _canonical_aad (not nil!)
	plaintext, err := aesGCM.Open(nil, nonce, ciphertext, aadJSON)
	if err != nil {
		return nil, "", nil, fmt.Errorf("AES-GCM 解密失败: %w", err)
	}

	return plaintext, wrappedKeyB64, dataKey, nil
}

func (m *accountBoxManager) decryptField(nonceB64 string, ciphertextB64 string) (string, error) {
	if m.dataKey == nil {
		return "", fmt.Errorf("数据密钥未就绪，请先同步")
	}
	nonce, err := base64.StdEncoding.DecodeString(nonceB64)
	if err != nil {
		return "", err
	}
	ciphertext, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(m.dataKey)
	if err != nil {
		return "", err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	plaintext, err := aesGCM.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func (m *accountBoxManager) buildExposedAccounts(entries []AccountBoxEntry) []AccountBoxAccount {
	nameCount := make(map[string]int)
	for _, e := range entries {
		base := e.Game
		if base == "" {
			base = e.Title
		}
		if base == "" {
			base = "未命名账号"
		}
		nameCount[base]++
	}

	seen := make(map[string]int)
	result := make([]AccountBoxAccount, 0, len(entries))

	for _, e := range entries {
		base := e.Game
		if base == "" {
			base = e.Title
		}
		if base == "" {
			base = "未命名账号"
		}

		label := base
		if nameCount[base] > 1 {
			seen[base]++
			label = fmt.Sprintf("%s%d", base, seen[base])
		}

		result = append(result, AccountBoxAccount{
			ID:           e.ID,
			Title:        e.Title,
			Game:         e.Game,
			Note:         e.Note,
			Tags:         e.Tags,
			AppID:        e.AppID,
			CoverURL:     e.CoverURL,
			UsernameHint: e.UsernameHint,
			DisplayTitle: base,
			Label:        label,
		})
	}
	return result
}

// GetAccounts returns the currently loaded account list.
func (m *accountBoxManager) GetAccounts() *AccountBoxResult {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.initialized {
		return &AccountBoxResult{Success: false, Message: "尚未同步，请先点击刷新"}
	}
	exposed := m.buildExposedAccounts(m.session)
	return &AccountBoxResult{
		Success:   true,
		Accounts:  exposed,
		Version:   m.version,
		UpdatedAt: m.updatedAt,
	}
}

// DecryptCredential returns decrypted username and password for a given account ID.
func (m *accountBoxManager) DecryptCredential(accountID string) (string, string, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.initialized {
		return "", "", "", fmt.Errorf("尚未同步，请先点击刷新")
	}
	if m.dataKey == nil {
		return "", "", "", fmt.Errorf("数据密钥未就绪")
	}

	var entry *AccountBoxEntry
	for i := range m.session {
		if m.session[i].ID == accountID {
			entry = &m.session[i]
			break
		}
	}
	if entry == nil {
		return "", "", "", fmt.Errorf("未找到该账号")
	}
	if len(entry.UsernameEnc) == 0 || len(entry.PasswordEnc) == 0 {
		return "", "", "", fmt.Errorf("该账号凭据不完整")
	}

	username, err := m.decryptField(entry.UsernameEnc["n"], entry.UsernameEnc["c"])
	if err != nil {
		return "", "", "", fmt.Errorf("解密账号失败")
	}
	password, err := m.decryptField(entry.PasswordEnc["n"], entry.PasswordEnc["c"])
	if err != nil {
		return "", "", "", fmt.Errorf("解密密码失败")
	}

	label := entry.Game
	if label == "" {
		label = entry.Title
	}
	return username, password, label, nil
}

// ClearSession clears the in-memory session.
func (m *accountBoxManager) ClearSession() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.session = nil
	m.version = 0
	m.updatedAt = ""
	m.wrappedKey = ""
	m.dataKey = nil
	m.initialized = false
}

// ---------------------------------------------------------------------------
// Cloud-drive daily verification (网盘验证)
// ---------------------------------------------------------------------------

// verifyCachePath returns the path of the "verified today" cache file.
func (m *accountBoxManager) verifyCachePath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "account_verify_cache.json")
}

// loadVerifiedDate reads the last successfully-verified date (YYYY-MM-DD).
func (m *accountBoxManager) loadVerifiedDate() string {
	data, err := os.ReadFile(m.verifyCachePath())
	if err != nil {
		return ""
	}
	var obj struct {
		Date string `json:"date"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return ""
	}
	return obj.Date
}

// saveVerifiedDate persists the successfully-verified date.
func (m *accountBoxManager) saveVerifiedDate(date string) {
	p := m.verifyCachePath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	_ = os.WriteFile(p, []byte(fmt.Sprintf(`{"date":%q}`, date)), 0644)
}

// isVerifiedToday reports whether the user already passed verification today.
func (m *accountBoxManager) isVerifiedToday() bool {
	return m.loadVerifiedDate() == time.Now().Format("2006-01-02")
}

// loadVerifyDays fetches + decrypts the gitcode verify container and caches the
// per-day entries. It is a no-op (cached) once loaded successfully.
func (m *accountBoxManager) loadVerifyDays() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verifyLoaded {
		return nil
	}
	if m.privateKey == nil {
		return fmt.Errorf("设备密钥未初始化")
	}
	container, err := fetchJSON(defaultVerifyURL, 20*time.Second)
	if err != nil {
		return fmt.Errorf("获取验证文件失败: %w", err)
	}
	plaintext, _, _, err := m.decryptContainerBytes(container)
	if err != nil {
		return fmt.Errorf("验证文件解密失败: %w", err)
	}
	var payload struct {
		Days []verifyDayEntry `json:"days"`
	}
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return fmt.Errorf("解析验证文件失败: %w", err)
	}
	if len(payload.Days) == 0 {
		return fmt.Errorf("验证文件不包含任何日期")
	}
	m.verifyDays = payload.Days
	m.verifyLoaded = true
	return nil
}

// findTodayDay finds today's verification entry from the cached days.
func (m *accountBoxManager) findTodayDay() (*verifyDayEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	today := time.Now().Format("2006-01-02")
	for i := range m.verifyDays {
		if m.verifyDays[i].Date == today {
			return &m.verifyDays[i], nil
		}
	}
	return nil, fmt.Errorf("今日(%s)未找到对应的验证条目", today)
}

// ---------------------------------------------------------------------------
// App binding methods for the account box
// ---------------------------------------------------------------------------

// SyncAccountBox fetches the latest shared accounts from the cloud.
func (a *App) SyncAccountBox(silent bool) *AccountBoxResult {
	return a.accountBox.Sync(silent)
}

// GetAccountBoxAccounts returns the currently loaded account box accounts.
func (a *App) GetAccountBoxAccounts() *AccountBoxResult {
	return a.accountBox.GetAccounts()
}

// LoginAccountBox decrypts a single account's credentials and logs into Steam.
func (a *App) LoginAccountBox(accountID string) *AccountBoxResult {
	username, password, label, err := a.accountBox.DecryptCredential(accountID)
	if err != nil {
		return &AccountBoxResult{Success: false, Message: err.Error()}
	}

	steamExe := a.accounts.getSteamExe()
	if steamExe == "" {
		return &AccountBoxResult{Success: false, Message: "未找到 Steam.exe"}
	}

	a.killSteam()

	if err := a.setSteamAutoLoginUser(username, true); err != nil {
		return &AccountBoxResult{Success: false, Message: "写入注册表失败: " + err.Error()}
	}

	time.Sleep(500 * time.Millisecond)

	cmd := exec.Command(steamExe, "-login", username, password)
	cmd.Dir = filepath.Dir(steamExe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return &AccountBoxResult{Success: false, Message: "启动 Steam 失败: " + err.Error()}
	}

	return &AccountBoxResult{Success: true, Message: fmt.Sprintf("正在上号: %s", label)}
}

// BeginAccountBoxVerify is called when the user clicks 上号. If already verified
// today it returns Verified=true so the caller can proceed. Otherwise it fetches
// the gitcode verify container, finds today's entry, and returns the decrypted
// cloud-drive URL (for the QR code) so the frontend can show the verify dialog.
func (a *App) BeginAccountBoxVerify() *AccountBoxVerifyResult {
	m := a.accountBox
	if m.isVerifiedToday() {
		return &AccountBoxVerifyResult{Success: true, Verified: true, Message: "今日已验证"}
	}
	if err := m.loadVerifyDays(); err != nil {
		return &AccountBoxVerifyResult{Success: false, Message: err.Error()}
	}
	day, err := m.findTodayDay()
	if err != nil {
		return &AccountBoxVerifyResult{Success: false, Message: err.Error()}
	}
	if day.URL == "" {
		return &AccountBoxVerifyResult{Success: false, Message: "今日验证条目缺少网盘链接"}
	}
	return &AccountBoxVerifyResult{
		Success:  true,
		NeedCode: true,
		URL:      day.URL,
		Date:     day.Date,
		Message:  "请输入今日验证码",
	}
}

// SubmitAccountBoxVerify validates the 6-digit code the user typed against the
// sha256 hash stored in gitcode. On success it records today's date so the
// verification is only required once per day.
func (a *App) SubmitAccountBoxVerify(code string) *AccountBoxVerifyResult {
	m := a.accountBox
	if m.isVerifiedToday() {
		return &AccountBoxVerifyResult{Success: true, Verified: true, Message: "今日已验证"}
	}
	code = strings.TrimSpace(code)
	if len(code) != 6 || !isAllDigits(code) {
		return &AccountBoxVerifyResult{Success: false, Message: "验证码必须为 6 位数字"}
	}
	if err := m.loadVerifyDays(); err != nil {
		return &AccountBoxVerifyResult{Success: false, Message: err.Error()}
	}
	day, err := m.findTodayDay()
	if err != nil {
		return &AccountBoxVerifyResult{Success: false, Message: err.Error()}
	}
	sum := sha256.Sum256([]byte(code))
	got := hex.EncodeToString(sum[:])
	if !strings.EqualFold(got, day.CodeHash) {
		return &AccountBoxVerifyResult{Success: false, Message: "验证码错误"}
	}
	m.saveVerifiedDate(day.Date)
	return &AccountBoxVerifyResult{Success: true, Verified: true, Message: "验证成功"}
}

// GetAccountBoxVersion returns version info for the account box.
func (a *App) GetAccountBoxVersion() map[string]interface{} {
	mgr := a.accountBox
	mgr.mu.RLock()
	defer mgr.mu.RUnlock()
	return map[string]interface{}{
		"version":     mgr.version,
		"updated_at":  mgr.updatedAt,
		"initialized": mgr.initialized,
	}
}

// CheckAccountBoxUpdate checks if there's a newer version available.
func (a *App) CheckAccountBoxUpdate() map[string]interface{} {
	data, err := fetchJSON(defaultVersionURL, 15*time.Second)
	if err != nil {
		return map[string]interface{}{
			"success": false,
			"message": err.Error(),
		}
	}
	return map[string]interface{}{
		"success":         true,
		"account_version": data["account_version"],
		"app_version":     data["app_version"],
		"download_url":    data["download_url"],
		"updated_at":      data["updated_at"],
		"notes":           data["notes"],
	}
}

// ResolveAppIDByName searches Steam store by game name and returns the first appid.
func (a *App) ResolveAppIDByName(name string) string {
	if name == "" {
		return ""
	}
	url := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&cc=cn&l=schinese&ndl=1", strings.ReplaceAll(name, " ", "+"))
	client := &http.Client{Timeout: 15 * time.Second}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Cookie", "birthtime=568022401; mature_content=1; lastagecheckage=1-January-2001; wants_mature_content=1")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	text := string(body)

	if idx := strings.Index(text, `data-ds-appid="`); idx >= 0 {
		rest := text[idx+len(`data-ds-appid="`):]
		if end := strings.Index(rest, `"`); end > 0 {
			return rest[:end]
		}
	}
	if idx := strings.Index(text, `/app/`); idx >= 0 {
		rest := text[idx+5:]
		end := strings.IndexAny(rest, "/?\"'&<> ")
		if end > 0 {
			candidate := rest[:end]
			isNumeric := true
			for _, c := range candidate {
				if c < '0' || c > '9' {
					isNumeric = false
					break
				}
			}
			if isNumeric && len(candidate) >= 3 {
				return candidate
			}
		}
	}
	return ""
}

// findSteamExe locates steam.exe from the registry or common paths.
func findSteamExe() (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE)
	if err == nil {
		defer key.Close()
		for _, name := range []string{"SteamExe", "SteamPath"} {
			val, _, err := key.GetStringValue(name)
			if err != nil || val == "" {
				continue
			}
			candidate := val
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				candidate = filepath.Join(candidate, "steam.exe")
			}
			if _, err := os.Stat(candidate); err == nil {
				return candidate, nil
			}
		}
	}

	commonPaths := []string{
		`C:\Program Files (x86)\Steam\Steam.exe`,
		`C:\Program Files\Steam\Steam.exe`,
	}
	for _, p := range commonPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到 Steam.exe")
}
