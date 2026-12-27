package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// 提取 Lua（完整对齐 Fluent-Steam-Lua 的 ExtractionViewModel）：
// 输入游戏 AppID → 查询仓库信息（api.steamcmd.net，含全部 DLC 的仓库）→
// 获取仓库密钥（本机 config.vdf + 公共密钥库）→ 拼装 Lua 入库清单 →
// 保存到 Cache\dump\{appid}\，可选提取 Manifest 清单文件与成就 .bin 文件。

// SteamAccountInfo 提取页状态行的本机账号信息。
type SteamAccountInfo struct {
	SteamRunning    bool   `json:"steam_running"`
	AccountName     string `json:"account_name"`
	PersonaName     string `json:"persona_name"`
	DepotKeyCount   int    `json:"depot_key_count"`
	PublicKeysReady bool   `json:"public_keys_ready"`
}

// GetSteamAccountInfo returns the local Steam account + key source status.
func (a *App) GetSteamAccountInfo() SteamAccountInfo {
	info := SteamAccountInfo{}
	if accounts, _, err := a.accounts.parseLoginUsersVDF(); err == nil {
		for _, acc := range accounts {
			if acc.MostRecent {
				info.AccountName = acc.AccountName
				info.PersonaName = acc.PersonaName
				break
			}
		}
	}
	info.SteamRunning = isSteamRunning()
	if steamPath := a.games.getSteamPath(); steamPath != "" {
		info.DepotKeyCount = len(loadConfigVDFDepotKeys(steamPath))
	}
	cwd, err := os.Getwd()
	if err == nil {
		info.PublicKeysReady = fileExists(filepath.Join(cwd, "config", "sudama_cache.json"))
	}
	return info
}

// ── 仓库查询（api.steamcmd.net，解析逻辑对齐参考实现 QueryAppAsync）──

// depotKeyInfo 单个仓库：ID + public 分支的清单 GID。
type depotKeyInfo struct {
	DepotID    uint32 `json:"depot_id"`
	ManifestID string `json:"manifest_id"`
}

// depotQueryResult 一次仓库查询结果。
type depotQueryResult struct {
	AppID      int
	AppName    string
	GameDepots []depotKeyInfo
	DlcAppIds  []int
}

// loadConfigVDFDepotKeys 读取本机 config.vdf 中当前账号已缓存的
// depot 解密密钥（"depots"→"<id>"→"DecryptionKey"）。
var depotKeyVDFRegex = regexp.MustCompile(`"(\d{1,12})"\s*\{[^{}]*?"DecryptionKey"\s*"([0-9a-fA-F]{64})"`)

func loadConfigVDFDepotKeys(steamPath string) map[string]string {
	keys := make(map[string]string)
	if steamPath == "" {
		return keys
	}
	data, err := os.ReadFile(filepath.Join(steamPath, "config", "config.vdf"))
	if err != nil {
		return keys
	}
	for _, m := range depotKeyVDFRegex.FindAllSubmatch(data, -1) {
		id := string(m[1])
		if _, exists := keys[id]; !exists {
			keys[id] = strings.ToLower(string(m[2]))
		}
	}
	return keys
}

// loadSudamaKeys 读取（必要时下载）公共密钥库。
func loadSudamaKeys(a *App, appid string, ctx context.Context) (map[string]string, error) {
	baseClient := a.games.newHTTPClient()
	baseClient.Timeout = 180 * time.Second
	uc := &unlockContext{
		a:      a,
		appid:  appid,
		client: &contextClient{ctx: ctx, Client: baseClient},
		ctx:    ctx,
	}
	return uc.getCachedSudamaKeys()
}

// queryDepotStructure 查询单个 AppID 的仓库结构（3 次重试）。
// 解析规则与参考实现一致：跳过 depotfromapp 共享仓库、收集 dlcappid、
// 取 manifests.public.gid，extended.listofdlc 兼容数组与逗号串两种写法。
func (a *App) queryDepotStructure(ctx context.Context, appid string, log func(string, ...interface{})) *depotQueryResult {
	client := a.games.newHTTPClient()
	client.Timeout = 30 * time.Second
	url := "https://api.steamcmd.net/v1/info/" + appid

	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil
		}
		req.Header.Set("User-Agent", browserUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if result := parseDepotQuery(appid, body); result != nil {
			return result
		}
		return nil
	}
	if log != nil {
		log("仓库查询失败：%v", lastErr)
	}
	return nil
}

// parseDepotQuery 解析 api.steamcmd.net 响应。
func parseDepotQuery(appid string, body []byte) *depotQueryResult {
	var data struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil
	}
	raw, ok := data.Data[appid]
	if !ok {
		return nil
	}
	var app struct {
		Common struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"common"`
		Depots   json.RawMessage `json:"depots"`
		Extended struct {
			ListOfDLC json.RawMessage `json:"listofdlc"`
		} `json:"extended"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		return nil
	}

	result := &depotQueryResult{AppID: atoi(appid), AppName: app.Common.Name}
	if result.AppName == "" {
		result.AppName = "App " + appid
	}

	// depots：按文档顺序解析（保持与参考实现一致的展示顺序）
	var dlcFromDepots []int
	if len(app.Depots) > 0 {
		result.GameDepots, dlcFromDepots = parseDepotsOrdered(app.Depots)
	}

	// extended.listofdlc：数组（数字/字符串元素）或逗号分隔串
	appendDLC := func(text string) {
		if id := atoi(strings.TrimSpace(text)); id > 0 {
			for _, existing := range result.DlcAppIds {
				if existing == id {
					return
				}
			}
			result.DlcAppIds = append(result.DlcAppIds, id)
		}
	}
	if len(app.Extended.ListOfDLC) > 0 {
		var dlcList []interface{}
		if err := json.Unmarshal(app.Extended.ListOfDLC, &dlcList); err == nil {
			for _, item := range dlcList {
				appendDLC(fmt.Sprintf("%v", item))
			}
		} else {
			var dlcStr string
			if err := json.Unmarshal(app.Extended.ListOfDLC, &dlcStr); err == nil {
				for _, part := range strings.Split(dlcStr, ",") {
					appendDLC(part)
				}
			}
		}
	}
	// depot.dlcappid 补齐被截断的 listofdlc（保持首次出现顺序）
	dlcSeen := map[int]bool{}
	for _, id := range result.DlcAppIds {
		dlcSeen[id] = true
	}
	for _, id := range dlcFromDepots {
		if !dlcSeen[id] {
			dlcSeen[id] = true
			result.DlcAppIds = append(result.DlcAppIds, id)
		}
	}
	return result
}

// parseDepotsOrdered 按文档顺序解析 depots 对象：
// 跳过 depotfromapp 共享仓库，收集 dlcappid 与 public 清单 GID。
func parseDepotsOrdered(raw json.RawMessage) ([]depotKeyInfo, []int) {
	var depots []depotKeyInfo
	var dlcIDs []int
	seenDLC := map[int]bool{}

	dec := json.NewDecoder(bytes.NewReader(raw))
	// 进入 '{'
	if _, err := dec.Token(); err != nil {
		return nil, nil
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			break
		}
		key, _ := keyTok.(string)
		var depotRaw json.RawMessage
		if err := dec.Decode(&depotRaw); err != nil {
			break
		}
		if !isDigits(key) {
			continue
		}
		var depot struct {
			DepotFromApp *json.RawMessage       `json:"depotfromapp"`
			DLCAppID     json.RawMessage        `json:"dlcappid"`
			Manifests    map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(depotRaw, &depot); err != nil {
			continue
		}
		// 共享仓库（属于别的 App）：排除
		if depot.DepotFromApp != nil {
			continue
		}
		// dlcappid：数字或字符串
		if len(depot.DLCAppID) > 0 {
			var dlcNum int
			if err := json.Unmarshal(depot.DLCAppID, &dlcNum); err == nil && dlcNum > 0 && !seenDLC[dlcNum] {
				seenDLC[dlcNum] = true
				dlcIDs = append(dlcIDs, dlcNum)
			} else {
				var dlcStr string
				if err := json.Unmarshal(depot.DLCAppID, &dlcStr); err == nil {
					if dlcNum = atoi(strings.TrimSpace(dlcStr)); dlcNum > 0 && !seenDLC[dlcNum] {
						seenDLC[dlcNum] = true
						dlcIDs = append(dlcIDs, dlcNum)
					}
				}
			}
		}
		info := depotKeyInfo{}
		fmt.Sscanf(key, "%d", &info.DepotID)
		if pub, ok := depot.Manifests["public"]; ok {
			info.ManifestID = pub.Gid
		}
		depots = append(depots, info)
	}
	return depots, dlcIDs
}

// ── 提取任务（单任务模型，与参考一致：运行中点击按钮 = 取消）──

// LuaExtractOptions 提取选项。
type LuaExtractOptions struct {
	AppID               string `json:"appid"`
	PinManifest         bool   `json:"pin_manifest"`         // 固定游戏版本（写入 setManifestid）
	ExtractAchievements bool   `json:"extract_achievements"` // 提取成就 .bin 文件
	DownloadManifests   bool   `json:"download_manifests"`   // 提取 Manifest 清单文件
}

// LuaExtractStatus 提取任务状态（含日志，供页面恢复）。
type LuaExtractStatus struct {
	Running bool     `json:"running"`
	AppID   string   `json:"appid"`
	Status  string   `json:"status"`
	Matched int      `json:"matched"`
	DoneDir string   `json:"done_dir"`
	Logs    []string `json:"logs"`
}

type luaExtractTask struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	appid   string
	status  string
	matched int
	doneDir string
	logs    []string
}

var luaExtract = &luaExtractTask{}

func (t *luaExtractTask) logf(format string, v ...interface{}) {
	msg := fmt.Sprintf(format, v...)
	t.mu.Lock()
	t.logs = append(t.logs, msg)
	if len(t.logs) > 1000 {
		t.logs = t.logs[len(t.logs)-1000:]
	}
	t.mu.Unlock()
	if appInstance != nil && appInstance.app != nil {
		appInstance.app.Event.Emit("extract:log", msg)
	}
}

func (t *luaExtractTask) setStatus(status string) {
	t.mu.Lock()
	t.status = status
	t.mu.Unlock()
	if appInstance != nil && appInstance.app != nil {
		appInstance.app.Event.Emit("extract:status", t.snapshot())
	}
}

func (t *luaExtractTask) snapshot() LuaExtractStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	logs := make([]string, len(t.logs))
	copy(logs, t.logs)
	return LuaExtractStatus{
		Running: t.running,
		AppID:   t.appid,
		Status:  t.status,
		Matched: t.matched,
		DoneDir: t.doneDir,
		Logs:    logs,
	}
}

// StartLuaExtract starts an extraction task. Returns the AppID (task id),
// or "" when the request is invalid or a task is already running.
func (a *App) StartLuaExtract(opts LuaExtractOptions) string {
	appid := strings.TrimSpace(opts.AppID)
	if appid == "" || !isDigits(appid) {
		return ""
	}
	luaExtract.mu.Lock()
	if luaExtract.running {
		luaExtract.mu.Unlock()
		return ""
	}
	ctx, cancel := context.WithCancel(context.Background())
	luaExtract.running = true
	luaExtract.cancel = cancel
	luaExtract.appid = appid
	luaExtract.status = "正在查询游戏仓库信息..."
	luaExtract.matched = 0
	luaExtract.doneDir = ""
	luaExtract.logs = nil
	luaExtract.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				luaExtract.logf("异常: %v", r)
				luaExtract.setStatus(fmt.Sprintf("异常: %v", r))
			}
			luaExtract.mu.Lock()
			luaExtract.running = false
			luaExtract.mu.Unlock()
			if appInstance != nil && appInstance.app != nil {
				appInstance.app.Event.Emit("extract:status", luaExtract.snapshot())
			}
		}()
		a.runLuaExtract(ctx, appid, opts)
	}()
	return appid
}

// CancelLuaExtract cancels the running extraction task.
func (a *App) CancelLuaExtract() bool {
	luaExtract.mu.Lock()
	running := luaExtract.running
	cancel := luaExtract.cancel
	luaExtract.mu.Unlock()
	if !running {
		return false
	}
	if cancel != nil {
		cancel()
	}
	return true
}

// GetLuaExtractStatus returns the current extraction task state.
func (a *App) GetLuaExtractStatus() LuaExtractStatus {
	return luaExtract.snapshot()
}

// OpenExtractFolder opens the dump directory in Windows Explorer.
func (a *App) OpenExtractFolder(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" || !isDir(dir) {
		return fmt.Errorf("目录不存在: %s", dir)
	}
	cmd := exec.Command("explorer", dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

// pendingDepot 待决议仓库行（对齐参考实现的拼装规则）。
type pendingDepot struct {
	id       uint32
	parent   uint32
	manifest string
	scope    string // "主仓库" / "仓库" / "DLC {id}"
	dlcAppID int
	isSub    bool
	isDlc    bool
	hasDepots bool
}

// runLuaExtract 执行完整提取流程。
func (a *App) runLuaExtract(ctx context.Context, appid string, opts LuaExtractOptions) {
	appidUint := uint32(atoi(appid))
	luaExtract.setStatus("正在查询游戏仓库信息...")
	luaExtract.logf("开始查询 AppID:%s", appid)

	// 1. 主游戏仓库查询
	main := a.queryDepotStructure(ctx, appid, luaExtract.logf)
	if ctx.Err() != nil {
		luaExtract.setStatus("已取消")
		luaExtract.logf("操作已取消")
		return
	}
	if main == nil || len(main.GameDepots) == 0 {
		msg := "查询失败，未找到该游戏的仓库信息"
		luaExtract.logf("%s", msg)
		luaExtract.setStatus(msg)
		return
	}
	luaExtract.logf("已获取仓库信息，游戏名称：%s", main.AppName)
	luaExtract.logf("找到 %d 个仓库（已排除共享仓库），%d 个 DLC", len(main.GameDepots), len(main.DlcAppIds))
	luaExtract.setStatus("正在整理仓库信息...")

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		luaExtract.logf("未检测到 Steam 安装路径，成就提取将不可用")
	}

	// 2. 待决议行：主 App 行 + 主仓库
	dlcIDSet := map[int]bool{}
	for _, id := range main.DlcAppIds {
		dlcIDSet[id] = true
	}
	lines := []pendingDepot{{id: appidUint, parent: appidUint, scope: "主仓库"}}
	for _, d := range main.GameDepots {
		lines = append(lines, pendingDepot{
			id: d.DepotID, parent: appidUint, manifest: d.ManifestID,
			scope: "仓库", isDlc: dlcIDSet[int(d.DepotID)], hasDepots: true,
		})
	}
	mainDepotIDs := map[uint32]bool{}
	for _, d := range main.GameDepots {
		mainDepotIDs[d.DepotID] = true
	}

	// 3. 各 DLC 仓库信息并发查询（限流 6，对齐参考实现）
	dlcIDs := main.DlcAppIds
	dlcResults := make([]*depotQueryResult, len(dlcIDs))
	{
		sem := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for i, dlcID := range dlcIDs {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, dlcID string) {
				defer wg.Done()
				defer func() { <-sem }()
				dlcResults[i] = a.queryDepotStructure(ctx, dlcID, nil)
			}(i, fmt.Sprintf("%d", dlcID))
		}
		wg.Wait()
	}
	if ctx.Err() != nil {
		luaExtract.setStatus("已取消")
		luaExtract.logf("操作已取消")
		return
	}
	for i, dlcID := range dlcIDs {
		res := dlcResults[i]
		if !mainDepotIDs[uint32(dlcID)] {
			lines = append(lines, pendingDepot{
				id: uint32(dlcID), parent: uint32(dlcID),
				scope: fmt.Sprintf("DLC %d", dlcID), dlcAppID: dlcID,
				isDlc: true, hasDepots: res != nil && len(res.GameDepots) > 0,
			})
		}
		if res != nil {
			for _, d := range res.GameDepots {
				lines = append(lines, pendingDepot{
					id: d.DepotID, parent: uint32(dlcID), manifest: d.ManifestID,
					scope: fmt.Sprintf("DLC %d", dlcID), dlcAppID: dlcID, isSub: true,
				})
			}
		}
	}

	// 4. 获取密钥：本机 config.vdf 优先，公共密钥库兜底
	luaExtract.setStatus("正在获取仓库密钥...")
	localKeys := loadConfigVDFDepotKeys(steamPath)
	luaExtract.logf("本机密钥（config.vdf）：%d 个", len(localKeys))
	sudamaKeys, err := loadSudamaKeys(a, appid, ctx)
	if err != nil {
		select {
		case <-ctx.Done():
			luaExtract.setStatus("已取消")
			luaExtract.logf("操作已取消")
			return
		default:
		}
		luaExtract.logf("公共密钥库不可用：%v", err)
	}
	merged := make(map[string]string, len(localKeys)+len(sudamaKeys))
	for id, key := range sudamaKeys {
		merged[id] = key
	}
	for id, key := range localKeys { // 本机密钥优先
		merged[id] = key
	}
	keyOf := func(id uint32) (string, bool) {
		key, ok := merged[fmt.Sprintf("%d", id)]
		return key, ok && strings.TrimSpace(key) != ""
	}

	// 5. 单遍拼装 Lua（规则与参考实现一致）
	luaExtract.setStatus("正在拼装 Lua 清单...")
	var sb strings.Builder
	sb.WriteString("-- lua by FluentInstall (extract)\n\n")
	matched := 0
	dlcSubMatched := map[int]int{}
	for _, line := range lines {
		if ctx.Err() != nil {
			luaExtract.setStatus("已取消")
			luaExtract.logf("操作已取消")
			return
		}
		if key, ok := keyOf(line.id); ok {
			fmt.Fprintf(&sb, "addappid(%d, 1, \"%s\")\n", line.id, key)
			if opts.PinManifest && line.manifest != "" {
				fmt.Fprintf(&sb, "setManifestid(%d,\"%s\",0)\n", line.id, line.manifest)
			}
			matched++
			if line.isSub && line.dlcAppID > 0 {
				dlcSubMatched[line.dlcAppID]++
			}
			luaExtract.logf("%s %d 密钥匹配成功", line.scope, line.id)
		} else if line.scope == "主仓库" {
			fmt.Fprintf(&sb, "addappid(%d)\n", line.id)
			luaExtract.logf("主仓库 %d 未找到密钥，跳过加密", line.id)
		} else if line.isSub {
			// 子仓库无密钥不写行
		} else if line.isDlc && line.hasDepots {
			luaExtract.logf("DLC %d 无密钥（无权限），跳过", line.id)
		} else if line.isDlc {
			fmt.Fprintf(&sb, "addappid(%d)\n", line.id)
			luaExtract.logf("DLC %d 无独立仓库，写入解锁行", line.id)
		} else {
			fmt.Fprintf(&sb, "addappid(%d)\n", line.id)
			luaExtract.logf("仓库 %d 未找到密钥，跳过", line.id)
		}
	}
	luaExtract.logf("密钥获取 %d/%d 个", matched, len(lines))

	// DLC 子仓库小结
	for _, dlcAppID := range main.DlcAppIds {
		isMainDepot := mainDepotIDs[uint32(dlcAppID)]
		res := dlcResults[indexOfInt(dlcIDs, dlcAppID)]
		subMatched := dlcSubMatched[dlcAppID]
		switch {
		case res != nil && len(res.GameDepots) > 0 && isMainDepot:
			luaExtract.logf("DLC %d（跳过，已是主仓库）%d/%d 子仓库匹配密钥", dlcAppID, subMatched, len(res.GameDepots))
		case res != nil && len(res.GameDepots) > 0:
			luaExtract.logf("DLC %d %d/%d 子仓库匹配密钥", dlcAppID, subMatched, len(res.GameDepots))
		case res != nil && isMainDepot:
			luaExtract.logf("DLC %d（跳过，已是主仓库），无额外子仓库", dlcAppID)
		case res != nil:
			luaExtract.logf("DLC %d 无子仓库", dlcAppID)
		case isMainDepot:
			luaExtract.logf("DLC %d（跳过，已是主仓库），无额外子仓库信息", dlcAppID)
		default:
			luaExtract.logf("DLC %d 无子仓库信息", dlcAppID)
		}
	}

	// 6. 无密钥：提前结束
	if matched == 0 {
		luaExtract.setStatus("未找到任何可用密钥")
		luaExtract.logf("未找到任何可用密钥")
		luaExtract.logf("本机与公共密钥库中未找到该游戏及其仓库的任何可用密钥")
		luaExtract.logf("提示：请确认本机 Steam 账号拥有该游戏（并有下载记录），或等待公共密钥库收录")
		return
	}

	// 7. 保存 Lua 到 Cache\dump\{appid}\
	luaExtract.setStatus("正在保存 Lua 清单...")
	cwd, err := os.Getwd()
	if err != nil {
		msg := fmt.Sprintf("保存失败: %v", err)
		luaExtract.logf("%s", msg)
		luaExtract.setStatus(msg)
		return
	}
	dumpDir := filepath.Join(cwd, "Cache", "dump", appid)
	if err := os.MkdirAll(dumpDir, 0755); err != nil {
		msg := fmt.Sprintf("创建提取目录失败: %v", err)
		luaExtract.logf("%s", msg)
		luaExtract.setStatus(msg)
		return
	}
	luaPath := filepath.Join(dumpDir, appid+".lua")
	if err := os.WriteFile(luaPath, []byte(sb.String()), 0644); err != nil {
		msg := fmt.Sprintf("保存 Lua 失败: %v", err)
		luaExtract.logf("%s", msg)
		luaExtract.setStatus(msg)
		return
	}

	// 8. 提取 Manifest 清单文件（并发 3，结果按原顺序打日志）
	if opts.DownloadManifests {
		luaExtract.setStatus("正在提取 Manifest 清单文件...")
		seen := map[string]bool{}
		type manifestTarget struct {
			parent uint32
			depot  uint32
			gid    string
		}
		var targets []manifestTarget
		for _, line := range lines {
			if line.manifest == "" {
				continue
			}
			gid := strings.TrimSpace(line.manifest)
			key := fmt.Sprintf("%d_%s", line.id, gid)
			if seen[key] || gid == "0" {
				continue
			}
			seen[key] = true
			targets = append(targets, manifestTarget{parent: line.parent, depot: line.id, gid: gid})
		}

		results := make([]error, len(targets))
		sem := make(chan struct{}, 3)
		var wg sync.WaitGroup
		for i, tgt := range targets {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, tgt manifestTarget) {
				defer wg.Done()
				defer func() { <-sem }()
				data, _, err := a.fetchManifestPayload(ctx, tgt.depot, tgt.gid, nil)
				if err != nil {
					results[i] = err
					return
				}
				dest := filepath.Join(dumpDir, fmt.Sprintf("%d_%s.manifest", tgt.depot, tgt.gid))
				tmp := dest + ".tmp"
				if err := os.WriteFile(tmp, data, 0644); err != nil {
					_ = os.Remove(tmp)
					results[i] = err
					return
				}
				if err := os.Rename(tmp, dest); err != nil {
					_ = os.Remove(tmp)
					results[i] = err
				}
			}(i, tgt)
		}
		wg.Wait()

		okCount := 0
		for i, r := range results {
			if r == nil {
				okCount++
				luaExtract.logf("已提取 Manifest：%d_%s.manifest", targets[i].depot, targets[i].gid)
			} else {
				luaExtract.logf("Manifest 跳过 (%d)：%v", targets[i].depot, r)
			}
		}
		if len(targets) > 0 && okCount == 0 {
			luaExtract.logf("Manifest 全部下载失败：密钥文件已生成可用，清单文件请稍后手动重试")
		} else if okCount < len(targets) {
			luaExtract.logf("Manifest 部分下载失败（%d/%d），失败项可稍后手动重试", okCount, len(targets))
		}
	}

	// 9. 提取成就 .bin 文件
	if opts.ExtractAchievements {
		luaExtract.logf("提示：请确认本机 Steam 账号拥有该游戏并用 Steam 客户端启动过，否则无成就缓存")
		if steamPath == "" {
			luaExtract.logf("未检测到 Steam 安装路径，跳过成就提取")
		} else {
			statsDir := filepath.Join(steamPath, "appcache", "stats")
			if !isDir(statsDir) {
				luaExtract.logf("成就缓存目录不存在：%s", statsDir)
			} else if bin := largestAchBin(statsDir, appid); bin != "" {
				dest := filepath.Join(dumpDir, filepath.Base(bin))
				if err := copyFile(bin, dest); err != nil {
					luaExtract.logf("成就文件复制失败: %v", err)
				} else {
					luaExtract.logf("已提取成就文件：%s", filepath.Base(bin))
				}
			} else {
				luaExtract.logf("未找到该游戏的成就缓存文件")
			}
		}
	}

	// 10. 完成
	luaExtract.mu.Lock()
	luaExtract.matched = matched
	luaExtract.doneDir = dumpDir
	luaExtract.mu.Unlock()
	luaExtract.setStatus(fmt.Sprintf("提取完成，匹配到 %d 个密钥", matched))
	luaExtract.logf("提取成功！文件已保存到：%s", luaPath)
}

// largestAchBin 返回 stats 目录中文件名含 appid 且最大的成就缓存文件。
func largestAchBin(statsDir, appid string) string {
	entries, err := os.ReadDir(statsDir)
	if err != nil {
		return ""
	}
	var best string
	var bestSize int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".bin") || !strings.Contains(name, appid) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Size() > bestSize {
			bestSize = info.Size()
			best = filepath.Join(statsDir, name)
		}
	}
	return best
}

func indexOfInt(list []int, v int) int {
	for i, item := range list {
		if item == v {
			return i
		}
	}
	return -1
}
