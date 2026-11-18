package app

// D加密明文授权（tickets.txt → Steam 凭据注册表）
//
// 参考 Fluent-Steam-Lua-main 的 AuthorizationService / SteamCredentialStore /
// SteamTicketExtractor，以及原项目 backend/denuvo_auth.py，提供：
//
//   - 子进程通过 steamclient64.dll 原生 vtable 提取 AppTicket / ETicket，
//     并落盘到 config/cache/denuvo/{appid}/tickets.txt
//   - 严格解析并校验 tickets.txt（appid / appticket / eticket）
//   - 检测 / 清理 Lua 清单中的旧 setAppTicket / setETicket 语句
//   - 将 AppTicket / ETicket 写入 HKCU\Software\Valve\Steam\Apps\{appid}
//     （REG_BINARY，含回读校验与失败回滚）
//
// 票据属于敏感数据：日志只记录长度，绝不输出完整 hex。

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ── 常量 ───────────────────────────────────────────────────────────────────

const (
	denuvoTicketWorkerFlag = "--denuvo-ticket-worker"

	denuvoMaxTicketsFileSize = 2 * 1024 * 1024 // 2 MB 安全上限
	denuvoSteamAppsKey       = `Software\Valve\Steam\Apps`

	steamClientInterfaceVersion    = "SteamClient023"
	steamUserInterfaceVersion      = "SteamUser023"
	steamUtilsInterfaceVersion     = "SteamUtils010"
	steamAppTicketInterfaceVersion = "STEAMAPPTICKET_INTERFACE_VERSION001"

	encryptedAppTicketResponseCallback = 154 // k_iSteamUserCallbacks + 54

	denuvoWorkerStepMs    = 50
	denuvoWorkerMaxWaitMs = 15000
	denuvoExtractTimeout  = 45 * time.Second

	loadWithAlteredSearchPath = 0x00000008
	createNoWindowFlag        = 0x08000000
)

// ── 数据结构 ───────────────────────────────────────────────────────────────

// DenuvoLuaManifest 描述目标 AppID 的 Lua 清单状态。
// Status: not_configured / not_found / disabled_only / no_addappid / ready / read_failed
type DenuvoLuaManifest struct {
	Status    string `json:"status"`
	Path      string `json:"path"`
	HasLegacy bool   `json:"has_legacy"`
	Message   string `json:"message"`
}

// DenuvoExtractResult 是提取授权的返回结果。
type DenuvoExtractResult struct {
	Success      bool   `json:"success"`
	Message      string `json:"message"`
	Cancelled    bool   `json:"cancelled"`
	AppID        int64  `json:"appid"`
	SteamID      int64  `json:"steam_id"`
	AppTicketLen int    `json:"app_ticket_len"`
	ETicketLen   int    `json:"eticket_len"`
	Path         string `json:"path"`
	GameName     string `json:"game_name"`
}

// DenuvoImportResult 是导入授权的返回结果。
type DenuvoImportResult struct {
	Success           bool   `json:"success"`
	Message           string `json:"message"`
	Code              string `json:"code"`
	AppID             int64  `json:"appid"`
	SteamID           int64  `json:"steam_id"`
	AppTicketLen      int    `json:"app_ticket_len"`
	ETicketLen        int    `json:"eticket_len"`
	RegistryPath      string `json:"registry_path"`
	Warning           string `json:"warning"`
	NeedConfirmLegacy bool   `json:"need_confirm_legacy"`
	LuaPath           string `json:"lua_path"`
}

// denuvoTickets 是解析后的 tickets.txt 内容。
type denuvoTickets struct {
	AppID     int64
	SteamID   uint64
	AppTicket []byte
	ETicket   []byte
}

// denuvoParseError 带有稳定 code，便于前端判断。
type denuvoParseError struct {
	Code    string
	Message string
}

func (e *denuvoParseError) Error() string { return e.Message }

func denuvoFail(code, format string, args ...interface{}) *denuvoParseError {
	return &denuvoParseError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// denuvoWorkerPayload 是 worker 子进程写出的 JSON（经文件通信，避免 stdout 泄露票据）。
type denuvoWorkerPayload struct {
	Ok                    bool   `json:"Ok"`
	AppID                 uint32 `json:"AppId"`
	ErrorMessage          string `json:"ErrorMessage,omitempty"`
	AppTicketBase64       string `json:"AppTicketBase64,omitempty"`
	ETicketBase64         string `json:"ETicketBase64,omitempty"`
	CurrentAccountSteamID uint64 `json:"CurrentAccountSteamId"`
}

// ── 提取并发保护 ───────────────────────────────────────────────────────────

var denuvoExtractState struct {
	mu     sync.Mutex
	busy   bool
	cancel context.CancelFunc
}

// denuvoIsBusy 报告是否有提取任务正在进行。
func denuvoIsBusy() bool {
	denuvoExtractState.mu.Lock()
	defer denuvoExtractState.mu.Unlock()
	return denuvoExtractState.busy
}

// ── 正则 ───────────────────────────────────────────────────────────────────

var (
	denuvoAppIDLineRe  = regexp.MustCompile(`(?i)^\s*appid\s*:\s*(\d+)\s*$`)
	denuvoTicketLineRe = regexp.MustCompile(`(?i)^\s*(appticket|eticket)\s*\(\s*(\d+)\s*bytes\s*\)\s*:\s*([0-9a-fA-F]+)\s*$`)
	denuvoTicketNullRe = regexp.MustCompile(`(?i)^\s*(appticket|eticket)\s*:\s*null\s*$`)
)

// ── tickets.txt 解析 ───────────────────────────────────────────────────────

// decodeUTF16Text 把 UTF-16 原始字节解码为字符串。
func decodeUTF16Text(raw []byte, order binary.ByteOrder) string {
	if len(raw) < 2 {
		return ""
	}
	units := make([]uint16, 0, len(raw)/2)
	for i := 0; i+1 < len(raw); i += 2 {
		units = append(units, order.Uint16(raw[i:]))
	}
	return string(utf16.Decode(units))
}

// readTicketsText 按 BOM 识别编码读取 tickets.txt（第三方工具可能写成 UTF-16）。
func readTicketsText(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		return decodeUTF16Text(raw[2:], binary.LittleEndian)
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		return decodeUTF16Text(raw[2:], binary.BigEndian)
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return string(raw[3:])
	default:
		return string(raw)
	}
}

// locateEmbeddedAppID 在票据内定位声明 appid：常规偏移 16 优先，其余 4 字节对齐扫描。
func locateEmbeddedAppID(appTicket []byte, appid uint32) int {
	if len(appTicket) >= 20 && binary.LittleEndian.Uint32(appTicket[16:]) == appid {
		return 16
	}
	for off := 0; off+4 <= len(appTicket); off += 4 {
		if off == 16 {
			continue
		}
		if binary.LittleEndian.Uint32(appTicket[off:]) == appid {
			return off
		}
	}
	return -1
}

// parseDenuvoTicketsFile 解析并严格校验一份 tickets.txt，不接触注册表与 Lua。
func parseDenuvoTicketsFile(path string) (*denuvoTickets, error) {
	if strings.TrimSpace(path) == "" {
		return nil, denuvoFail("no_path", "未提供 tickets.txt 文件路径")
	}
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, denuvoFail("not_found", "文件不存在：%s", path)
		}
		return nil, denuvoFail("read_failed", "读取文件信息失败：%v", err)
	}
	if fi.IsDir() {
		return nil, denuvoFail("not_found", "选择的路径是文件夹：%s", path)
	}
	if fi.Size() == 0 {
		return nil, denuvoFail("empty", "文件为空：%s", path)
	}
	if fi.Size() > denuvoMaxTicketsFileSize {
		return nil, denuvoFail("too_big", "文件超过 2 MB 上限，请确认为有效的 tickets.txt")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, denuvoFail("read_failed", "读取文件失败：%v", err)
	}
	text := readTicketsText(raw)

	var (
		appid      int64
		appidSeen  bool
		appTicket  []byte
		eticket    []byte
		hasAppTick bool
		hasETick   bool
	)

	for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if m := denuvoAppIDLineRe.FindStringSubmatch(line); m != nil {
			if appidSeen {
				return nil, denuvoFail("dup_appid", "tickets.txt 中 appid 字段只能出现一次")
			}
			appidSeen = true
			v, convErr := strconv.ParseInt(m[1], 10, 64)
			if convErr != nil || v <= 0 || v > 0xFFFFFFFF {
				return nil, denuvoFail("bad_appid", "appid 无效：%s", m[1])
			}
			appid = v
			continue
		}

		if m := denuvoTicketLineRe.FindStringSubmatch(line); m != nil {
			name := strings.ToLower(m[1])
			declared, convErr := strconv.Atoi(m[2])
			if convErr != nil || declared < 0 {
				return nil, denuvoFail("bad_bytes", "%s 声明字节数无效：%s", name, m[2])
			}
			hexText := m[3]
			if len(hexText)%2 != 0 {
				return nil, denuvoFail("bad_hex", "%s 十六进制长度必须为偶数", name)
			}
			data, decErr := hex.DecodeString(hexText)
			if decErr != nil {
				return nil, denuvoFail("bad_hex", "%s 十六进制数据无效", name)
			}
			if len(data) != declared {
				return nil, denuvoFail("len_mismatch",
					"%s 声明 %d 字节，实际解码 %d 字节，长度不一致", name, declared, len(data))
			}
			if name == "appticket" {
				if hasAppTick {
					return nil, denuvoFail("dup_appticket", "tickets.txt 中 appticket 字段只能出现一次")
				}
				hasAppTick = true
				appTicket = data
			} else {
				if hasETick {
					return nil, denuvoFail("dup_eticket", "tickets.txt 中 eticket 字段只能出现一次")
				}
				hasETick = true
				eticket = data
			}
			continue
		}

		if m := denuvoTicketNullRe.FindStringSubmatch(line); m != nil {
			name := strings.ToLower(m[1])
			return nil, denuvoFail("null_ticket",
				"tickets.txt 中 %s 数据为 null（该授权不完整，无法导入）", name)
		}

		// 无法识别的行：畸形票据行可能含大段 hex，只报行特征不贴原文
		squashed := make([]byte, 0, len(line))
		for i := 0; i < len(line); i++ {
			if isHexDigit(line[i]) {
				squashed = append(squashed, line[i])
			}
		}
		if len(squashed) >= 64 {
			return nil, denuvoFail("unknown_line",
				"无法识别的行（含疑似票据数据，已隐去）：请检查 tickets.txt 格式")
		}
		return nil, denuvoFail("unknown_line", "无法识别的行：%s", truncateText(line, 48))
	}

	if !appidSeen {
		return nil, denuvoFail("missing_appid", "tickets.txt 缺少 appid 字段")
	}
	if !hasAppTick {
		return nil, denuvoFail("missing_appticket", "tickets.txt 缺少 appticket 字段")
	}
	if !hasETick {
		return nil, denuvoFail("missing_eticket", "tickets.txt 缺少 eticket 字段")
	}
	if len(appTicket) < 20 {
		return nil, denuvoFail("appticket_too_short",
			"appticket 过短（少于 20 字节），不是有效的所有权票据")
	}

	appid32 := uint32(appid)
	if offset := locateEmbeddedAppID(appTicket, appid32); offset < 0 {
		return nil, denuvoFail("appid_not_embedded",
			"appticket 内未找到声明 AppID %d，该票据与当前游戏不对应，已停止导入。"+
				"请用内置提取重新提取该游戏的票据；第三方加壳工具的票据布局不同，不支持导入。", appid)
	} else if offset != 16 {
		// 非常规偏移命中，仍按参考实现接受导入
		_ = offset
	}

	steamID := binary.LittleEndian.Uint64(appTicket[8:])
	if steamID == 0 {
		return nil, denuvoFail("no_steamid", "无法从 appticket 中读取有效的 SteamID")
	}

	return &denuvoTickets{
		AppID:     appid,
		SteamID:   steamID,
		AppTicket: appTicket,
		ETicket:   eticket,
	}, nil
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func truncateText(v string, max int) string {
	if len(v) <= max {
		return v
	}
	return v[:max] + "..."
}

// ── Lua 清单检测 / 旧语句清理 ───────────────────────────────────────────────

func denuvoAddAppIDRe(appid int64) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`(?i)\baddappid\s*\(\s*%d\s*(?:,|\))`, appid))
}

func denuvoLegacyLineRe(appid int64) *regexp.Regexp {
	// 注：RE2 不支持 (?!--\s*) 负向断言；`^\s*(?:setappticket|seteticket)` 本身
	// 已排除注释行（注释行在 -- 处中断，不可能是 setappticket）。
	return regexp.MustCompile(fmt.Sprintf(
		`(?i)^\s*(?:setappticket|seteticket)\s*\(\s*%d\b`, appid))
}

// denuvoLuaCandidates 返回可能需要检查的 Lua 目录（去重）。
func denuvoLuaCandidates(steamPath string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range ostLuaDirs(steamPath) {
		add(p)
	}
	add(filepath.Join(steamPath, "config", "lua"))
	add(filepath.Join(steamPath, "config", "stplug-in"))
	add(filepath.Join(steamPath, "config", "stplug"))
	return out
}

// checkDenuvoLuaManifest 检测目标 AppID 是否已通过生效 Lua 清单入库。
func checkDenuvoLuaManifest(steamPath string, appid int64) DenuvoLuaManifest {
	var existing []string
	for _, dir := range denuvoLuaCandidates(steamPath) {
		if dirExists(dir) {
			existing = append(existing, dir)
		}
	}
	if len(existing) == 0 {
		return DenuvoLuaManifest{
			Status:  "not_configured",
			Message: "未检测到当前生效的 Lua 清单目录，请先安装并配置 OpenSteamTool。",
		}
	}

	name := fmt.Sprintf("%d.lua", appid)
	active := ""
	for _, dir := range existing {
		p := filepath.Join(dir, name)
		if fileExists(p) {
			active = p
			break
		}
	}
	if active == "" {
		for _, dir := range existing {
			p := filepath.Join(dir, "Disable", name)
			if fileExists(p) {
				return DenuvoLuaManifest{
					Status: "disabled_only",
					Path:   p,
					Message: fmt.Sprintf("AppID %d 的清单存在但已被禁用（位于 Disable 目录），"+
						"请先启用该游戏后再使用授权。", appid),
				}
			}
		}
		return DenuvoLuaManifest{
			Status: "not_found",
			Message: fmt.Sprintf("当前未检测到 AppID %d 的生效游戏清单。该授权只适用于通过 "+
				"Lua 清单入库的游戏，请先入库并启用游戏后，再使用授权信息。", appid),
		}
	}

	content, err := os.ReadFile(active)
	if err != nil {
		return DenuvoLuaManifest{
			Status:  "read_failed",
			Path:    active,
			Message: fmt.Sprintf("读取 %s 失败：%v，已停止写入授权。", active, err),
		}
	}
	text := string(content)
	if !denuvoAddAppIDRe(appid).MatchString(text) {
		return DenuvoLuaManifest{
			Status: "no_addappid",
			Path:   active,
			Message: fmt.Sprintf("找到了同名 Lua 文件，但其中未检测到 AppID %d 的 addappid "+
				"入库配置，已停止写入授权。", appid),
		}
	}

	hasLegacy := denuvoLegacyLineRe(appid).MatchString(text)
	msg := "已检测到生效 Lua 清单与 addappid 入库配置。"
	if hasLegacy {
		msg = "已检测到生效 Lua 清单，但其中仍包含旧授权语句" +
			"（setAppTicket/sETicket），需移除后继续。"
	}
	return DenuvoLuaManifest{
		Status:    "ready",
		Path:      active,
		HasLegacy: hasLegacy,
		Message:   msg,
	}
}

// removeDenuvoLegacyTicketLines 移除与 AppID 匹配的旧 setAppTicket / setETicket 行。
func removeDenuvoLegacyTicketLines(luaPath string, appid int64) error {
	if !fileExists(luaPath) {
		return fmt.Errorf("Lua 文件不存在：%s", luaPath)
	}
	raw, err := os.ReadFile(luaPath)
	if err != nil {
		return fmt.Errorf("读取 Lua 文件失败：%v", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	re := denuvoLegacyLineRe(appid)
	kept := make([]string, 0, len(lines))
	removed := 0
	for _, line := range lines {
		if re.MatchString(line) {
			removed++
			continue
		}
		kept = append(kept, line)
	}
	if removed == 0 {
		return nil
	}
	return writeTextAtomic(luaPath, strings.Join(kept, "\r\n"))
}

// writeTextAtomic 原子写入文本文件（临时文件 + rename）。
func writeTextAtomic(path, content string) error {
	dir := filepath.Dir(path)
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d.tmp", filepath.Base(path), time.Now().UnixNano()))
	if err := os.WriteFile(tmp, []byte(content), 0644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ── Steam 凭据注册表 ───────────────────────────────────────────────────────

const regWOW64Key64 = 0x00000100 // KEY_WOW64_64KEY

// denuvoRegValue 是注册表值快照。
type denuvoRegValue struct {
	Exists bool
	Kind   uint32
	Data   []byte
}

func openSteamAppsKey(appid int64, writable bool) (registry.Key, error) {
	path := fmt.Sprintf(`%s\%d`, denuvoSteamAppsKey, appid)
	if writable {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path,
			registry.QUERY_VALUE|registry.SET_VALUE|registry.WRITE|regWOW64Key64)
		return k, err
	}
	return registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|regWOW64Key64)
}

func readRegValue(key registry.Key, name string) denuvoRegValue {
	var valtype uint32
	n, valtype, err := key.GetValue(name, nil)
	if err != nil || n <= 0 {
		return denuvoRegValue{}
	}
	buf := make([]byte, n)
	n, valtype, err = key.GetValue(name, buf)
	if err != nil {
		return denuvoRegValue{}
	}
	return denuvoRegValue{Exists: true, Kind: valtype, Data: buf[:n]}
}

func snapshotSteamApps(appid int64) (appTicket, eticket denuvoRegValue) {
	key, err := openSteamAppsKey(appid, false)
	if err != nil {
		return denuvoRegValue{}, denuvoRegValue{}
	}
	defer key.Close()
	return readRegValue(key, "AppTicket"), readRegValue(key, "ETicket")
}

func restoreSteamApps(appid int64, appTicket, eticket denuvoRegValue) error {
	key, err := openSteamAppsKey(appid, true)
	if err != nil {
		return err
	}
	defer key.Close()
	restore := func(name string, snap denuvoRegValue) error {
		if snap.Exists {
			return key.SetBinaryValue(name, snap.Data)
		}
		if err := key.DeleteValue(name); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	if err := restore("AppTicket", appTicket); err != nil {
		return err
	}
	return restore("ETicket", eticket)
}

// storedSteamID 读取注册表中已保存的 SteamID（REG_SZ）。
func storedSteamID(appid int64) (uint64, bool) {
	key, err := openSteamAppsKey(appid, false)
	if err != nil {
		return 0, false
	}
	defer key.Close()
	raw, valtype, err := key.GetStringValue("SteamID")
	if err != nil || valtype != registry.SZ {
		return 0, false
	}
	v, convErr := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if convErr != nil || v == 0 {
		return 0, false
	}
	return v, true
}

// writeSteamTicketsRegistry 将 AppTicket / ETicket 写入注册表，新值覆盖旧值，
// 含回读校验与失败回滚。
func writeSteamTicketsRegistry(appid int64, appTicket, eticket []byte, ticketSteamID uint64) (bool, string, string) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return false, "当前进程不是 64 位，无法写入 Steam 凭据注册表", ""
	}

	warning := ""
	if ticketSteamID != 0 {
		if stored, ok := storedSteamID(appid); ok && stored != ticketSteamID {
			warning = "注册表中已有 SteamID 与本次 AppTicket 内嵌 SteamID 不一致。" +
				"OpenSteamTool 会优先使用注册表 SteamID，授权可能失败。" +
				"当前仅覆盖 AppTicket/ETicket，未修改注册表 SteamID。"
		}
	}

	snapApp, snapE := snapshotSteamApps(appid)
	key, err := openSteamAppsKey(appid, true)
	if err != nil {
		return false, "无法打开注册表键 Software\\Valve\\Steam\\Apps（请确认权限）", warning
	}
	defer key.Close()

	if err := key.SetBinaryValue("AppTicket", appTicket); err != nil {
		restoreSteamApps(appid, snapApp, snapE)
		return false, fmt.Sprintf("写入 AppTicket 失败：%v（原值已恢复）", err), warning
	}
	if err := key.SetBinaryValue("ETicket", eticket); err != nil {
		restoreSteamApps(appid, snapApp, snapE)
		return false, fmt.Sprintf("写入 ETicket 失败：%v（原值已恢复）", err), warning
	}

	verifyErr := ""
	if read := readRegValue(key, "AppTicket"); !read.Exists || read.Kind != registry.BINARY ||
		!bytes.Equal(read.Data, appTicket) {
		verifyErr = "回读 AppTicket 与写入内容不一致"
	} else if read := readRegValue(key, "ETicket"); !read.Exists || read.Kind != registry.BINARY ||
		!bytes.Equal(read.Data, eticket) {
		verifyErr = "回读 ETicket 与写入内容不一致"
	}

	if verifyErr == "" {
		return true, "", warning
	}
	if rbErr := restoreSteamApps(appid, snapApp, snapE); rbErr != nil {
		return false, fmt.Sprintf("写入校验失败：%s；且原值恢复失败（%v），注册表可能处于部分更新状态，请手动检查",
			verifyErr, rbErr), warning
	}
	return false, fmt.Sprintf("写入校验失败：%s（原值已恢复）", verifyErr), warning
}

// ── App 服务方法 ───────────────────────────────────────────────────────────

// denuvoCacheDir 返回提取结果目录 config/cache/denuvo。
func (a *App) denuvoCacheDir() string {
	return filepath.Join(a.resources.configDir(), "cache", "denuvo")
}

// PickDenuvoTicketsFile 打开文件对话框选择 tickets.txt，返回路径。
func (a *App) PickDenuvoTicketsFile() string {
	if a.app == nil {
		return ""
	}
	selection, err := a.app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:          "选择 tickets.txt",
		CanChooseFiles: true,
		Filters: []application.FileFilter{
			{DisplayName: "票据文件 (tickets.txt *.txt)", Pattern: "*.txt"},
			{DisplayName: "所有文件", Pattern: "*.*"},
		},
	}).PromptForSingleSelection()
	if err != nil {
		return ""
	}
	return selection
}

// ExtractDenuvoTicket 提取当前 Steam 账号的 AppTicket / ETicket 并保存为 tickets.txt。
func (a *App) ExtractDenuvoTicket(appid int64) DenuvoExtractResult {
	if appid <= 0 || appid > 0xFFFFFFFF {
		return DenuvoExtractResult{Message: "请输入有效的 AppID"}
	}
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return DenuvoExtractResult{Message: "提取授权需要 64 位进程"}
	}

	denuvoExtractState.mu.Lock()
	if denuvoExtractState.busy {
		denuvoExtractState.mu.Unlock()
		return DenuvoExtractResult{AppID: appid, Message: "存在进行中的操作，请稍候再试"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	denuvoExtractState.busy = true
	denuvoExtractState.cancel = cancel
	denuvoExtractState.mu.Unlock()
	defer func() {
		cancel()
		denuvoExtractState.mu.Lock()
		denuvoExtractState.busy = false
		denuvoExtractState.cancel = nil
		denuvoExtractState.mu.Unlock()
	}()

	if !processesRunning("steam") {
		return DenuvoExtractResult{AppID: appid, Message: "请先启动 Steam 并登录拥有该游戏的账号"}
	}

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DenuvoExtractResult{AppID: appid, Message: "未能在注册表找到 Steam 安装路径"}
	}
	if !fileExists(filepath.Join(steamPath, "steamclient64.dll")) {
		return DenuvoExtractResult{AppID: appid, Message: fmt.Sprintf(
			"在 Steam 目录中未找到 steamclient64.dll：%s", steamPath)}
	}

	a.drmLog("denuvo", fmt.Sprintf("启动授权提取子进程（AppID %d）", appid))
	payload, err := runDenuvoTicketWorker(ctx, appid, steamPath)
	if err != nil {
		if ctx.Err() != nil {
			return DenuvoExtractResult{AppID: appid, Cancelled: true, Message: "提取已取消"}
		}
		return DenuvoExtractResult{AppID: appid, Message: err.Error()}
	}

	appTicket, err := base64.StdEncoding.DecodeString(payload.AppTicketBase64)
	if err != nil || len(appTicket) == 0 {
		return DenuvoExtractResult{AppID: appid, Message: "提取结果缺少所有权票据"}
	}
	eticket, err := base64.StdEncoding.DecodeString(payload.ETicketBase64)
	if err != nil || len(eticket) == 0 {
		return DenuvoExtractResult{AppID: appid, Message: "提取结果缺少加密票据"}
	}
	if len(appTicket) < 20 {
		return DenuvoExtractResult{AppID: appid, Message: "提取的所有权票据无效（过短）"}
	}

	steamID := int64(binary.LittleEndian.Uint64(appTicket[8:]))
	gameName := localDenuvoGameName(steamPath, appid)
	outPath, err := a.writeDenuvoTicketsFile(appid, gameName, appTicket, eticket)
	if err != nil {
		return DenuvoExtractResult{AppID: appid, Message: fmt.Sprintf("保存 tickets.txt 失败：%v", err)}
	}

	msg := fmt.Sprintf("授权已保存（AppTicket %d字节 / ETicket %d字节）", len(appTicket), len(eticket))
	a.drmLog("denuvo", fmt.Sprintf("授权已保存到 %s（AppTicket %dB / ETicket %dB）",
		outPath, len(appTicket), len(eticket)))

	result := DenuvoExtractResult{
		Success:      true,
		Message:      msg,
		AppID:        appid,
		SteamID:      steamID,
		AppTicketLen: len(appTicket),
		ETicketLen:   len(eticket),
		Path:         outPath,
		GameName:     gameName,
	}
	// 清除内存中的敏感数据
	for i := range appTicket {
		appTicket[i] = 0
	}
	for i := range eticket {
		eticket[i] = 0
	}
	return result
}

// CancelDenuvoExtract 取消正在进行的提取任务。
func (a *App) CancelDenuvoExtract() {
	denuvoExtractState.mu.Lock()
	cancel := denuvoExtractState.cancel
	denuvoExtractState.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// GetDenuvoLuaStatus 返回目标 AppID 的 Lua 清单状态。
func (a *App) GetDenuvoLuaStatus(appid int64) DenuvoLuaManifest {
	if appid <= 0 {
		return DenuvoLuaManifest{Status: "not_found", Message: "请输入有效的 AppID"}
	}
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DenuvoLuaManifest{Status: "not_configured", Message: "未能在注册表找到 Steam 安装路径"}
	}
	return checkDenuvoLuaManifest(steamPath, appid)
}

// ImportDenuvoTicket 解析 tickets.txt 并写入 Steam 凭据注册表。
//
// removeLegacy=false 时若检测到旧 Lua 授权语句，会返回 NeedConfirmLegacy=true
// 供前端确认；确认后以 true 再次调用。
func (a *App) ImportDenuvoTicket(path string, removeLegacy bool) DenuvoImportResult {
	path = strings.TrimSpace(path)
	if path == "" {
		return DenuvoImportResult{Code: "no_file", Message: "未选择 tickets.txt 文件"}
	}

	parsed, err := parseDenuvoTicketsFile(path)
	if err != nil {
		code := "parse_failed"
		if pe, ok := err.(*denuvoParseError); ok {
			code = pe.Code
		}
		a.drmLog("denuvo", "tickets.txt 校验失败："+err.Error())
		return DenuvoImportResult{Code: code, Message: err.Error()}
	}

	a.drmLog("denuvo", fmt.Sprintf("tickets.txt 解析成功：AppID %d，AppTicket %dB，ETicket %dB",
		parsed.AppID, len(parsed.AppTicket), len(parsed.ETicket)))

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return DenuvoImportResult{
			Code:    "not_configured",
			Message: "未能在注册表找到 Steam 安装路径",
			AppID:   parsed.AppID,
		}
	}
	manifest := checkDenuvoLuaManifest(steamPath, parsed.AppID)
	if manifest.Status != "ready" {
		return DenuvoImportResult{
			Code:    manifest.Status,
			Message: manifest.Message,
			AppID:   parsed.AppID,
			LuaPath: manifest.Path,
		}
	}
	if manifest.HasLegacy {
		if !removeLegacy {
			return DenuvoImportResult{
				Code:              "legacy_ticket_lines",
				Message:           manifest.Message,
				AppID:             parsed.AppID,
				LuaPath:           manifest.Path,
				NeedConfirmLegacy: true,
			}
		}
		if err := removeDenuvoLegacyTicketLines(manifest.Path, parsed.AppID); err != nil {
			return DenuvoImportResult{
				Code:    "remove_legacy_failed",
				Message: err.Error(),
				AppID:   parsed.AppID,
				LuaPath: manifest.Path,
			}
		}
		a.drmLog("denuvo", fmt.Sprintf("已从 %s 移除旧授权语句（AppID %d）", manifest.Path, parsed.AppID))
	}

	ok, errMsg, warning := writeSteamTicketsRegistry(
		parsed.AppID, parsed.AppTicket, parsed.ETicket, parsed.SteamID)
	if !ok {
		return DenuvoImportResult{
			Code:    "registry_failed",
			Message: errMsg,
			AppID:   parsed.AppID,
			Warning: warning,
			LuaPath: manifest.Path,
		}
	}

	a.drmLog("denuvo", fmt.Sprintf("AppID %d 票据已写入注册表并回读一致（AppTicket %dB / ETicket %dB）",
		parsed.AppID, len(parsed.AppTicket), len(parsed.ETicket)))

	result := DenuvoImportResult{
		Success:      true,
		Message:      warning,
		Code:         "ok",
		AppID:        parsed.AppID,
		SteamID:      int64(parsed.SteamID),
		AppTicketLen: len(parsed.AppTicket),
		ETicketLen:   len(parsed.ETicket),
		RegistryPath: fmt.Sprintf(`%s\%d`, denuvoSteamAppsKey, parsed.AppID),
		Warning:      warning,
		LuaPath:      manifest.Path,
	}
	return result
}

// OpenDenuvoPath 打开 tickets.txt 所在文件夹。
func (a *App) OpenDenuvoPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	folder := path
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		folder = filepath.Dir(path)
	}
	if !dirExists(folder) {
		return fmt.Errorf("目录不存在：%s", folder)
	}
	cmd := exec.Command("explorer", folder)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// ── tickets.txt 落盘 ───────────────────────────────────────────────────────

func (a *App) writeDenuvoTicketsFile(appid int64, gameName string, appTicket, eticket []byte) (string, error) {
	outDir := filepath.Join(a.denuvoCacheDir(), strconv.FormatInt(appid, 10))
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(outDir, "tickets.txt")

	now := time.Now()
	expire := now.Add(30 * time.Minute)
	lines := []string{
		fmt.Sprintf("appid:%d", appid),
		fmt.Sprintf("appticket(%dbytes):%s", len(appTicket), hex.EncodeToString(appTicket)),
		fmt.Sprintf("eticket(%dbytes):%s", len(eticket), hex.EncodeToString(eticket)),
		"",
	}
	if gameName != "" {
		lines = append(lines, "# 游戏名称："+gameName)
	}
	lines = append(lines,
		"# 提取时间："+now.Format("2006-01-02 15:04:05"),
		"# 失效时间："+expire.Format("2006-01-02 15:04:05")+"（授权有效期 30 分钟，过期后需重新提取）",
	)

	tmp := filepath.Join(outDir, fmt.Sprintf(".tickets.%d.tmp", now.UnixNano()))
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// ── 本地游戏名（appmanifest） ───────────────────────────────────────────────

var denuvoAcfNameRe = regexp.MustCompile(`(?i)^\s*"name"\s+"((?:[^"\\]|\\.)*)"`)

func denuvoLibraryRoots(steamPath string) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}
	add(steamPath)

	vdf := filepath.Join(steamPath, "steamapps", "libraryfolders.vdf")
	raw, err := os.ReadFile(vdf)
	if err != nil {
		return roots
	}
	re := regexp.MustCompile(`(?i)"path"\s*"((?:[^"\\]|\\.)*)"`)
	for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
		p := strings.ReplaceAll(m[1], `\\`, `\`)
		add(p)
	}
	return roots
}

func localDenuvoGameName(steamPath string, appid int64) string {
	for _, root := range denuvoLibraryRoots(steamPath) {
		acf := filepath.Join(root, "steamapps", fmt.Sprintf("appmanifest_%d.acf", appid))
		raw, err := os.ReadFile(acf)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if m := denuvoAcfNameRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				name := strings.ReplaceAll(m[1], `\"`, `"`)
				return strings.ReplaceAll(name, `\\`, `\`)
			}
		}
	}
	return ""
}

// ── 提取 worker 调度（主进程侧） ───────────────────────────────────────────

func runDenuvoTicketWorker(ctx context.Context, appid int64, steamPath string) (*denuvoWorkerPayload, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("无法定位程序路径: %v", err)
	}
	resultFile := filepath.Join(os.TempDir(),
		fmt.Sprintf("fluent_install_ticket_%d_%d.json", appid, time.Now().UnixNano()))
	defer os.Remove(resultFile)

	cmd := exec.Command(exe, denuvoTicketWorkerFlag,
		strconv.FormatInt(appid, 10), resultFile, steamPath)
	cmd.Env = append(os.Environ(),
		"SteamAppId="+strconv.FormatInt(appid, 10),
		"SteamGameId="+strconv.FormatInt(appid, 10),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindowFlag}
	stderr := &tailBuffer{limit: 8192}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动提取子进程失败: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	deadline := time.Now().Add(denuvoExtractTimeout)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			<-done
			return nil, fmt.Errorf("提取已取消")
		case waitErr := <-done:
			if _, statErr := os.Stat(resultFile); statErr != nil {
				tail := strings.TrimSpace(stderr.String())
				if tail == "" {
					tail = "子进程退出码非零"
				}
				if waitErr != nil && tail == "" {
					tail = waitErr.Error()
				}
				return nil, fmt.Errorf("提取子进程异常退出，未生成结果文件：%s", tail)
			}
			raw, readErr := os.ReadFile(resultFile)
			if readErr != nil {
				return nil, fmt.Errorf("读取提取结果失败：%v", readErr)
			}
			var payload denuvoWorkerPayload
			if jsonErr := json.Unmarshal(raw, &payload); jsonErr != nil {
				return nil, fmt.Errorf("提取子进程返回的结果损坏：%v", jsonErr)
			}
			if !payload.Ok {
				if payload.ErrorMessage == "" {
					return nil, fmt.Errorf("提取授权失败")
				}
				return nil, fmt.Errorf("%s", payload.ErrorMessage)
			}
			return &payload, nil
		case <-ticker.C:
			if time.Now().After(deadline) {
				_ = cmd.Process.Kill()
				<-done
				return nil, fmt.Errorf("提取授权超时（%d 秒），请确认 Steam 在线后重试",
					int(denuvoExtractTimeout.Seconds()))
			}
		}
	}
}

// ── 提取 worker 入口（子进程） ─────────────────────────────────────────────

// IsDenuvoTicketWorkerRequest 判断当前进程是否以票据提取 worker 模式启动。
func IsDenuvoTicketWorkerRequest(args []string) bool {
	return len(args) > 0 && args[0] == denuvoTicketWorkerFlag
}

// RunDenuvoTicketWorker 执行提取并写出结果文件，返回进程退出码。
// 由 main() 在任何 UI 初始化之前调用。
func RunDenuvoTicketWorker(args []string) int {
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "denuvo ticket worker: missing arguments")
		return 2
	}
	appid, err := strconv.ParseUint(strings.TrimSpace(args[1]), 10, 32)
	if err != nil || appid == 0 {
		fmt.Fprintln(os.Stderr, "denuvo ticket worker: invalid appid")
		return 2
	}
	resultPath := args[2]
	steamPath := ""
	if len(args) > 3 {
		steamPath = strings.TrimSpace(args[3])
	}

	payload := extractSteamTicketsNative(uint32(appid), steamPath)
	if raw, err := json.Marshal(payload); err == nil {
		_ = os.WriteFile(resultPath, raw, 0644)
	}
	if payload.Ok {
		return 0
	}
	return 1
}

// ── steamclient64.dll 原生提取 ─────────────────────────────────────────────

// steamInstallPathFromRegistry 读取注册表中的 Steam 安装路径。
func steamInstallPathFromRegistry() string {
	if key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		path, _, getErr := key.GetStringValue("SteamPath")
		key.Close()
		if getErr == nil && fileExists(filepath.Join(path, "steam.exe")) {
			return path
		}
	}
	if key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		path, _, getErr := key.GetStringValue("InstallPath")
		key.Close()
		if getErr == nil && fileExists(filepath.Join(path, "steam.exe")) {
			return path
		}
	}
	return ""
}

// vtableCall 调用 COM 风格对象虚表槽位（x64 下 thiscall 与 fastcall 参数布局一致）。
func vtableCall(obj uintptr, slot int, args ...uintptr) (uintptr, uintptr, error) {
	if obj == 0 {
		return 0, 0, fmt.Errorf("对象指针为空")
	}
	vtable := *(*uintptr)(unsafe.Pointer(obj))
	if vtable == 0 {
		return 0, 0, fmt.Errorf("虚表指针为空")
	}
	fn := *(*uintptr)(unsafe.Pointer(vtable + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	if fn == 0 {
		return 0, 0, fmt.Errorf("虚表槽位 %d 为空", slot)
	}
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, obj)
	callArgs = append(callArgs, args...)
	r1, r2, errno := syscall.SyscallN(fn, callArgs...)
	if errno != 0 {
		return r1, r2, errno
	}
	return r1, r2, nil
}

func boolResult(r uintptr) bool { return r&0xFF != 0 }

// extractSteamTicketsNative 在 worker 进程中通过 steamclient64.dll 提取票据。
// 原生 vtable 布局与 RikkoPoto/OpenSteamTool tools/extract_tickets 保持一致。
func extractSteamTicketsNative(appid uint32, steamPath string) denuvoWorkerPayload {
	fail := func(format string, args ...interface{}) denuvoWorkerPayload {
		return denuvoWorkerPayload{
			Ok:           false,
			AppID:        appid,
			ErrorMessage: fmt.Sprintf(format, args...),
		}
	}

	// SteamAppId / SteamGameId 必须在 steamclient64.dll 首次加载前设置
	_ = os.Setenv("SteamAppId", strconv.FormatUint(uint64(appid), 10))
	_ = os.Setenv("SteamGameId", strconv.FormatUint(uint64(appid), 10))

	// Steam 的接口与回调是线程相关的，整个提取固定在一个 OS 线程上
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if steamPath == "" {
		steamPath = steamInstallPathFromRegistry()
	}
	if steamPath == "" {
		return fail("未找到 Steam 安装路径")
	}
	dllPath := filepath.Join(steamPath, "steamclient64.dll")
	if !fileExists(dllPath) {
		return fail("未找到 steamclient64.dll：%s", dllPath)
	}

	_ = windows.SetDllDirectory(steamPath)
	handle, err := windows.LoadLibraryEx(dllPath, 0, loadWithAlteredSearchPath)
	if err != nil || handle == 0 {
		return fail("加载 steamclient64.dll 失败：%v", err)
	}
	dll := &windows.DLL{Name: dllPath, Handle: handle}
	defer func() {
		if dll.Handle != 0 {
			_ = dll.Release()
		}
	}()

	createInterface, err := dll.FindProc("CreateInterface")
	if err != nil {
		return fail("steamclient64.dll 缺少 CreateInterface")
	}
	clientVer, _ := windows.BytePtrFromString(steamClientInterfaceVersion)
	clientPtr, _, _ := createInterface.Call(uintptr(unsafe.Pointer(clientVer)), 0)
	runtime.KeepAlive(clientVer)
	if clientPtr == 0 {
		return fail("CreateInterface(%s) 返回空指针", steamClientInterfaceVersion)
	}

	// ISteamClient::CreateSteamPipe / BReleaseSteamPipe / ConnectToGlobalUser
	pipe, _, err := vtableCall(clientPtr, 0)
	if err != nil || pipe == 0 {
		return fail("创建 Steam 管道失败")
	}
	defer func() {
		if _, _, relErr := vtableCall(clientPtr, 1, pipe); relErr != nil {
			_ = relErr
		}
	}()

	user, _, err := vtableCall(clientPtr, 2, pipe)
	if err != nil || user == 0 {
		return fail("连接 Steam 全局用户失败，请确认 Steam 已登录")
	}

	// ISteamClient::GetISteamGenericInterface → ISteamAppTicket
	appTicketVer, _ := windows.BytePtrFromString(steamAppTicketInterfaceVersion)
	ticketIface, _, err := vtableCall(clientPtr, 12, user, pipe, uintptr(unsafe.Pointer(appTicketVer)))
	runtime.KeepAlive(appTicketVer)
	if err != nil || ticketIface == 0 {
		return fail("获取 %s 接口失败", steamAppTicketInterfaceVersion)
	}

	// ISteamAppTicket::GetAppOwnershipTicketData
	buffer := make([]byte, 2048)
	var appIDOffset, steamIDOffset, sigOffset, sigSize uint32
	written, _, err := vtableCall(ticketIface, 0,
		uintptr(appid),
		uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)),
		uintptr(unsafe.Pointer(&appIDOffset)),
		uintptr(unsafe.Pointer(&steamIDOffset)),
		uintptr(unsafe.Pointer(&sigOffset)),
		uintptr(unsafe.Pointer(&sigSize)),
	)
	if err != nil {
		return fail("读取所有权票据失败：%v", err)
	}
	written32 := uint32(written & 0xFFFFFFFF)
	if written32 == 0 || written32 > uint32(len(buffer)) {
		return fail("当前账号未拥有 AppID %d 的所有权票据", appid)
	}
	appTicket := append([]byte(nil), buffer[:written32]...)

	accountSteamID := uint64(0)
	if steamIDOffset > 0 && int(steamIDOffset)+8 <= len(appTicket) {
		accountSteamID = binary.LittleEndian.Uint64(appTicket[steamIDOffset:])
	}

	// ISteamUtils010（管道级）+ ISteamUser023（用户级）
	utilsVer, _ := windows.BytePtrFromString(steamUtilsInterfaceVersion)
	utils, _, err := vtableCall(clientPtr, 9, pipe, uintptr(unsafe.Pointer(utilsVer)))
	runtime.KeepAlive(utilsVer)
	if err != nil || utils == 0 {
		return fail("获取 %s 接口失败", steamUtilsInterfaceVersion)
	}

	userVer, _ := windows.BytePtrFromString(steamUserInterfaceVersion)
	steamUser, _, err := vtableCall(clientPtr, 5, user, pipe, uintptr(unsafe.Pointer(userVer)))
	runtime.KeepAlive(userVer)
	if err != nil || steamUser == 0 {
		return fail("获取 %s 接口失败", steamUserInterfaceVersion)
	}

	// ISteamUser::RequestEncryptedAppTicket → SteamAPICall_t
	hCall, _, err := vtableCall(steamUser, 21, 0, 0)
	if err != nil || hCall == 0 {
		return fail("请求加密票据失败（AppID %d）", appid)
	}

	// ISteamUtils::IsAPICallCompleted 轮询
	waited := 0
	for {
		var failed uint32
		completed, _, callErr := vtableCall(utils, 11, hCall, uintptr(unsafe.Pointer(&failed)))
		if callErr != nil {
			return fail("查询加密票据状态失败：%v", callErr)
		}
		if boolResult(completed) {
			break
		}
		if waited >= denuvoWorkerMaxWaitMs {
			return fail("等待加密票据响应超时")
		}
		time.Sleep(denuvoWorkerStepMs * time.Millisecond)
		waited += denuvoWorkerStepMs
	}

	// ISteamUtils::GetAPICallResult（EncryptedAppTicketResponse_t, callback 154）
	response := make([]byte, 4)
	var apiFailed uint32
	got, _, err := vtableCall(utils, 13,
		hCall,
		uintptr(unsafe.Pointer(&response[0])),
		uintptr(len(response)),
		uintptr(encryptedAppTicketResponseCallback),
		uintptr(unsafe.Pointer(&apiFailed)),
	)
	if err != nil || !boolResult(got) || apiFailed != 0 {
		return fail("读取加密票据响应失败")
	}
	if result := int32(binary.LittleEndian.Uint32(response)); result != 1 {
		return fail("加密票据响应异常（EResult %d）", result)
	}

	// ISteamUser::GetEncryptedAppTicket
	var eticketLen uint32
	_, _, err = vtableCall(steamUser, 22, 0, 0, uintptr(unsafe.Pointer(&eticketLen)))
	if err != nil || eticketLen == 0 || eticketLen > 4096 {
		return fail("加密票据为空")
	}
	eticket := make([]byte, eticketLen)
	ok, _, err := vtableCall(steamUser, 22,
		uintptr(unsafe.Pointer(&eticket[0])),
		uintptr(eticketLen),
		uintptr(unsafe.Pointer(&eticketLen)),
	)
	if err != nil || !boolResult(ok) {
		return fail("读取加密票据失败")
	}
	eticket = eticket[:eticketLen]

	return denuvoWorkerPayload{
		Ok:                    true,
		AppID:                 appid,
		AppTicketBase64:       base64.StdEncoding.EncodeToString(appTicket),
		ETicketBase64:         base64.StdEncoding.EncodeToString(eticket),
		CurrentAccountSteamID: accountSteamID,
	}
}
