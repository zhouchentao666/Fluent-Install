package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// 清单监听（对齐 Fluent-Steam-Lua 的 ManifestMonitorService）：
// 实时 tail Steam 的 logs\content_log.txt，当内核（OpenSteamTool 等）请求
// 缺失的 manifest 时会打出 BYldRequestDepotManifest(App, Depot, Manifest) 日志，
// 监听器捕获后自动从清单源下载 manifest 并写入 depotcache，
// Steam 随即恢复正常下载，修复「下载/更新卡住无网络」的问题。

// manifestRequestRegex matches Steam's manifest request log lines.
var manifestRequestRegex = regexp.MustCompile(
	`BYldRequestDepotManifest\(App:\s*(\d+),\s*Depot:\s*(\d+),\s*Manifest:\s*(\d+)`)

// 监听参数（对齐参考实现）：
const (
	manifestPollInterval   = 500 * time.Millisecond // tail 轮询间隔
	manifestMaxConcurrency = 3                      // 同时下载上限
	manifestRequestPacing  = 800 * time.Millisecond // 请求错峰，避免上游 429
	manifestMaxSeen        = 10000                  // 去重缓存上限
	manifestLogCapacity    = 500                    // 日志环形缓冲条数
)

// ManifestMonitorStatus is the serialisable monitor state.
type ManifestMonitorStatus struct {
	Running   bool   `json:"running"`
	SteamPath string `json:"steam_path"`
	LogPath   string `json:"log_path"`
	LogExists bool   `json:"log_exists"`
	Found     int    `json:"found"`
	OK        int    `json:"ok"`
	Failed    int    `json:"failed"`
}

type manifestMonitor struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	seen    map[string]bool
	found   int
	ok      int
	failed  int
	logs    []string
}

var manifestMon = &manifestMonitor{seen: make(map[string]bool)}

func (m *manifestMonitor) snapshot() ManifestMonitorStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ManifestMonitorStatus{
		Running:   m.running,
		Found:     m.found,
		OK:        m.ok,
		Failed:    m.failed,
	}
}

func (m *manifestMonitor) addLog(format string, v ...interface{}) {
	msg := time.Now().Format("15:04:05 ") + fmt.Sprintf(format, v...)
	m.mu.Lock()
	m.logs = append(m.logs, msg)
	if len(m.logs) > manifestLogCapacity {
		m.logs = m.logs[len(m.logs)-manifestLogCapacity:]
	}
	m.mu.Unlock()
	if appInstance != nil && appInstance.app != nil {
		appInstance.app.Event.Emit("manifestmon:log", msg)
	}
}

func (m *manifestMonitor) emitStatus() {
	if appInstance != nil && appInstance.app != nil {
		appInstance.app.Event.Emit("manifestmon:status", m.statusWithPaths())
	}
}

// statusWithPaths 补充路径信息（snapshot 不查磁盘，避免锁内 IO）。
func (m *manifestMonitor) statusWithPaths() ManifestMonitorStatus {
	s := m.snapshot()
	if appInstance != nil {
		s.SteamPath = appInstance.games.getSteamPath()
	}
	if s.SteamPath != "" {
		s.LogPath = manifestLogPath(s.SteamPath)
		s.LogExists = fileExists(s.LogPath)
	}
	return s
}

func manifestLogPath(steamPath string) string {
	return filepath.Join(steamPath, "logs", "content_log.txt")
}

// StartManifestMonitor starts tailing Steam's content log. It is idempotent.
func (a *App) StartManifestMonitor() ManifestMonitorStatus {
	manifestMon.mu.Lock()
	if manifestMon.running {
		manifestMon.mu.Unlock()
		return manifestMon.statusWithPaths()
	}
	steamPath := a.games.getSteamPath()
	logPath := ""
	if steamPath != "" {
		logPath = manifestLogPath(steamPath)
	}
	if steamPath == "" || !fileExists(logPath) {
		manifestMon.mu.Unlock()
		manifestMon.addLog("未找到 Steam 日志文件，无法启动监听")
		manifestMon.emitStatus()
		return manifestMon.statusWithPaths()
	}

	ctx, cancel := context.WithCancel(context.Background())
	manifestMon.running = true
	manifestMon.cancel = cancel
	manifestMon.mu.Unlock()

	manifestMon.addLog("清单监听已启动：%s", logPath)
	go manifestWatchLoop(a, logPath, ctx)

	// 持久化开关，下次启动自动恢复
	cfg := a.config.Get()
	if !cfg.ManifestMonitor {
		cfg.ManifestMonitor = true
		_ = a.config.Set(cfg)
	}
	return manifestMon.statusWithPaths()
}

// StopManifestMonitor stops the watcher and persists the preference.
func (a *App) StopManifestMonitor() ManifestMonitorStatus {
	manifestMon.mu.Lock()
	wasRunning := manifestMon.running
	if manifestMon.cancel != nil {
		manifestMon.cancel()
		manifestMon.cancel = nil
	}
	manifestMon.running = false
	manifestMon.mu.Unlock()

	if wasRunning {
		manifestMon.addLog("清单监听已停止")
	}
	cfg := a.config.Get()
	if cfg.ManifestMonitor {
		cfg.ManifestMonitor = false
		_ = a.config.Set(cfg)
	}
	return manifestMon.statusWithPaths()
}

// GetManifestMonitorStatus returns the current monitor state.
func (a *App) GetManifestMonitorStatus() ManifestMonitorStatus {
	return manifestMon.statusWithPaths()
}

// GetManifestMonitorLogs returns the buffered monitor log lines.
func (a *App) GetManifestMonitorLogs() []string {
	manifestMon.mu.Lock()
	defer manifestMon.mu.Unlock()
	out := make([]string, len(manifestMon.logs))
	copy(out, manifestMon.logs)
	return out
}

// ensureManifestMonitor restores the monitor on startup when enabled.
func (a *App) ensureManifestMonitor() {
	if a.config.Get().ManifestMonitor {
		a.StartManifestMonitor()
	}
}

// manifestWatchLoop tails the content log and dispatches downloads.
func manifestWatchLoop(a *App, logPath string, ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			manifestMon.addLog("监听异常退出: %v", r)
		}
		manifestMon.mu.Lock()
		manifestMon.running = false
		manifestMon.mu.Unlock()
		manifestMon.emitStatus()
	}()

	var reader *bufio.Reader
	var file *os.File
	// pos = 当前文件已读取的字节位置，用于检测日志轮转（文件被截断重写）
	pos := int64(0)

	reopen := func(fromStart bool) error {
		if file != nil {
			_ = file.Close()
		}
		f, err := os.Open(logPath)
		if err != nil {
			return err
		}
		file = f
		pos = 0
		if !fromStart {
			if st, statErr := f.Stat(); statErr == nil {
				pos = st.Size()
			}
			if _, err := f.Seek(pos, io.SeekStart); err != nil {
				return err
			}
		}
		reader = bufio.NewReader(f)
		return nil
	}

	// 首次打开：从文件末尾开始，只处理启动之后的新请求
	if err := reopen(false); err != nil {
		manifestMon.addLog("打开日志失败: %v", err)
		return
	}

	sem := make(chan struct{}, manifestMaxConcurrency)
	var paceMu sync.Mutex
	var lastStart time.Time

	fetch := func(appid, depot, gid string) {
		defer func() { <-sem }()
		// 错峰：相邻请求至少间隔 manifestRequestPacing
		paceMu.Lock()
		wait := time.Duration(0)
		now := time.Now()
		if elapsed := now.Sub(lastStart); elapsed < manifestRequestPacing {
			wait = manifestRequestPacing - elapsed
		}
		lastStart = now.Add(wait)
		paceMu.Unlock()
		if wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}

		ok := a.fetchMonitorManifest(ctx, depot, gid)
		manifestMon.mu.Lock()
		if ok {
			manifestMon.ok++
		} else {
			manifestMon.failed++
		}
		manifestMon.mu.Unlock()
		manifestMon.emitStatus()
	}

	for {
		select {
		case <-ctx.Done():
			_ = file.Close()
			return
		default:
		}

		line, err := reader.ReadString('\n')
		if line != "" {
			pos += int64(len(line))
			if m := manifestRequestRegex.FindStringSubmatch(line); m != nil {
				appid, depot, gid := m[1], m[2], m[3]
				key := depot + "_" + gid
				manifestMon.mu.Lock()
				if len(manifestMon.seen) >= manifestMaxSeen {
					manifestMon.seen = make(map[string]bool)
				}
				isNew := !manifestMon.seen[key]
				if isNew {
					manifestMon.seen[key] = true
					manifestMon.found++
				}
				manifestMon.mu.Unlock()
				if isNew {
					manifestMon.addLog("捕获清单请求 App %s Depot %s Manifest %s", appid, depot, gid)
					manifestMon.emitStatus()
					select {
					case sem <- struct{}{}:
						go fetch(appid, depot, gid)
					case <-ctx.Done():
						_ = file.Close()
						return
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				// 到末尾：等待一轮，处理日志轮转（文件变小则重开）
				select {
				case <-ctx.Done():
					_ = file.Close()
					return
				case <-time.After(manifestPollInterval):
				}
				if st, statErr := os.Stat(logPath); statErr == nil && st.Size() < pos {
					manifestMon.addLog("日志已轮转，重新读取")
					_ = reopen(true)
				}
				continue
			}
			manifestMon.addLog("读取日志出错: %v", err)
			select {
			case <-ctx.Done():
				_ = file.Close()
				return
			case <-time.After(manifestPollInterval):
			}
			_ = reopen(true)
		}
	}
}

// fetchMonitorManifest downloads one manifest (请求码 + 官方 CDN 直下，
// 与提取页共用同一引擎) into every depotcache dir. 返回是否成功写入。
func (a *App) fetchMonitorManifest(ctx context.Context, depot, gid string) bool {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		manifestMon.addLog("未找到 Steam 路径，跳过 Depot %s", depot)
		return false
	}
	if fileExists(filepath.Join(steamPath, "depotcache", depot+"_"+gid+".manifest")) ||
		fileExists(filepath.Join(steamPath, "config", "depotcache", depot+"_"+gid+".manifest")) {
		manifestMon.addLog("Depot %s Manifest %s 已存在，跳过", depot, gid)
		return true
	}

	depotID, _ := strconv.ParseUint(depot, 10, 32)
	data, source, err := a.fetchManifestPayload(ctx, uint32(depotID), gid, func(format string, v ...interface{}) {
		manifestMon.addLog(format, v...)
	})
	if err != nil {
		manifestMon.addLog("Depot %s Manifest %s 下载失败: %v", depot, gid, err)
		return false
	}

	filename := depot + "_" + gid + ".manifest"
	depotcacheDirs := []string{
		filepath.Join(steamPath, "config", "depotcache"),
		filepath.Join(steamPath, "depotcache"),
	}
	written := 0
	for _, dir := range depotcacheDirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			continue
		}
		dest := filepath.Join(dir, filename)
		tmp := dest + ".tmp"
		if err := os.WriteFile(tmp, data, 0644); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		if err := os.Rename(tmp, dest); err != nil {
			_ = os.Remove(tmp)
			continue
		}
		written++
	}
	if written == 0 {
		manifestMon.addLog("Depot %s 写入 depotcache 失败", depot)
		return false
	}
	manifestMon.addLog("已补全 manifest: %s（%s，%s）", filename, source, formatBytes(int64(len(data))))
	return true
}
