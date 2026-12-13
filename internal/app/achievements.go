package app

// Steam 成就管理（移植自 Fluent-Steam-Lua 的 SAM worker 架构）。
//
// 单个进程内 SteamAppId 上下文是固定的，无法在管理多个游戏的成就时切换，
// 因此每个游戏由一个常驻 worker 子进程负责：父进程通过 stdin/stdout 的
// JSON 行协议发送 load/save/exit 命令，子进程内固定 SteamAppId 后初始化
// 官方 steam_api64.dll 并调用 UserStats 接口。

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// achievementWorkerFlag is the command-line flag that switches the executable
// into worker mode (see main.go).
const achievementWorkerFlag = "--achievement-worker"

// Achievement requirement timeouts. Loading a game may wait for Steam's
// UserStatsReceived callback, so allow generous headroom; saving is usually
// quick but StoreStats can block on Steam.
const (
	achievementLoadTimeout = 45 * time.Second
	achievementSaveTimeout = 25 * time.Second
)

// AchievementGame describes a game whose achievements can be managed.
type AchievementGame struct {
	AppID       string `json:"appid"`
	Name        string `json:"name"`
	HasSchema   bool   `json:"has_schema"`   // 本地存在成就 schema（achievements 可立即读取）
	IsInstalled bool   `json:"is_installed"` // 来自本地游戏库
}

// Achievement is a single achievement with its current unlock state.
type Achievement struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Hidden      bool   `json:"hidden"`
	Achieved    bool   `json:"achieved"`
	UnlockTime  int64  `json:"unlock_time"` // Unix 秒，未解锁时为 0
	Icon        string `json:"icon"`        // 图标 URL（本地 schema 为 CDN 地址；API 回退时为 PNG data URL）
}

// AchievementListResult is returned by LoadGameAchievements.
type AchievementListResult struct {
	AppID        string        `json:"appid"`
	Achievements []Achievement `json:"achievements"`
	Message      string        `json:"message"`
	Error        string        `json:"error"`
}

// AchievementChange requests one achievement state change.
type AchievementChange struct {
	ID       string `json:"id"`
	Achieved bool   `json:"achieved"`
}

// AchievementSaveRequest is the payload of SaveGameAchievements.
type AchievementSaveRequest struct {
	AppID        string              `json:"appid"`
	Achievements []AchievementChange `json:"achievements"`
}

// AchievementSaveResult is returned by SaveGameAchievements.
type AchievementSaveResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ── worker 行协议 ───────────────────────────────────────────────────────────

// workerRequest is one command sent to the worker process over stdin.
type workerRequest struct {
	Cmd     string              `json:"cmd"` // load, save, exit
	Lang    string              `json:"lang,omitempty"`
	Changes []AchievementChange `json:"changes,omitempty"`
}

// workerAchievement is the wire representation of an achievement.
type workerAchievement struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Hidden      bool   `json:"hidden"`
	Achieved    bool   `json:"achieved"`
	UnlockTime  int64  `json:"unlock_time"`
	Icon        string `json:"icon"`
}

// workerResponse is one reply from the worker process over stdout.
type workerResponse struct {
	OK           bool                `json:"ok"`
	Message      string              `json:"message,omitempty"`
	Achievements []workerAchievement `json:"achievements,omitempty"`
}

// ── 会话管理 ────────────────────────────────────────────────────────────────

// achievementSession is one persistent worker subprocess for a single AppID.
type achievementSession struct {
	appid  string
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	stderr *tailBuffer

	mu        sync.Mutex
	closeOnce sync.Once
}

// achievementManager caches worker sessions by AppID.
type achievementManager struct {
	mu       sync.Mutex
	sessions map[string]*achievementSession
}

func newAchievementManager() *achievementManager {
	return &achievementManager{sessions: make(map[string]*achievementSession)}
}

// get returns a cached session or starts a new worker process.
func (m *achievementManager) get(appid string, steamPath string) (*achievementSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s, ok := m.sessions[appid]; ok {
		return s, nil
	}
	s, err := startAchievementSession(appid, steamPath)
	if err != nil {
		return nil, err
	}
	m.sessions[appid] = s
	return s, nil
}

// drop closes and forgets a session; the next request spawns a fresh worker.
func (m *achievementManager) drop(appid string) {
	m.mu.Lock()
	s, ok := m.sessions[appid]
	delete(m.sessions, appid)
	m.mu.Unlock()
	if ok {
		s.close()
	}
}

// closeAll terminates every worker process (called on application shutdown).
func (m *achievementManager) closeAll() {
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = make(map[string]*achievementSession)
	m.mu.Unlock()

	for _, s := range sessions {
		s.close()
	}
}

// startAchievementSession spawns the current executable in worker mode.
func startAchievementSession(appid string, steamPath string) (*achievementSession, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("无法定位程序路径: %v", err)
	}

	cmd := exec.Command(exe, achievementWorkerFlag, appid)
	cmd.Env = append(os.Environ(),
		"SteamAppId="+appid,
		"SteamGameId="+appid,
	)
	// The worker reads achievement names/descriptions/icons from Steam's local
	// UserGameStatsSchema_*.bin instead of querying the API for every entry.
	if strings.TrimSpace(steamPath) != "" {
		cmd.Env = append(cmd.Env, "FI_STEAM_PATH="+steamPath)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("创建 worker 输入管道失败: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("创建 worker 输出管道失败: %v", err)
	}
	stderr := &tailBuffer{limit: 8192}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动成就 worker 失败: %v", err)
	}

	return &achievementSession{
		appid:  appid,
		cmd:    cmd,
		stdin:  stdin,
		stdout: bufio.NewReader(stdout),
		stderr: stderr,
	}, nil
}

// call sends one request and waits for the matching single-line response.
func (s *achievementSession) call(req workerRequest, timeout time.Duration) (workerResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var resp workerResponse

	data, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	if _, err := s.stdin.Write(append(data, '\n')); err != nil {
		return resp, fmt.Errorf("worker 通信失败: %v%s", err, s.stderrSuffix())
	}

	type readResult struct {
		line []byte
		err  error
	}
	done := make(chan readResult, 1)
	go func() {
		line, err := s.stdout.ReadBytes('\n')
		done <- readResult{line: line, err: err}
	}()

	select {
	case r := <-done:
		if r.err != nil {
			return resp, fmt.Errorf("worker 已退出: %v%s", r.err, s.stderrSuffix())
		}
		if err := json.Unmarshal(bytes.TrimSpace(r.line), &resp); err != nil {
			return resp, fmt.Errorf("worker 返回数据无效: %v", err)
		}
		return resp, nil
	case <-time.After(timeout):
		return resp, fmt.Errorf("等待 Steam 响应超时")
	}
}

// close terminates the worker gracefully, then forcefully if needed.
func (s *achievementSession) close() {
	s.closeOnce.Do(func() {
		// 尽力发送退出命令；进程可能已经崩溃，忽略错误。
		if s.stdin != nil {
			if data, err := json.Marshal(workerRequest{Cmd: "exit"}); err == nil {
				s.mu.Lock()
				_, _ = s.stdin.Write(append(data, '\n'))
				_ = s.stdin.Close()
				s.mu.Unlock()
			}
		}

		done := make(chan struct{})
		go func() {
			_ = s.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			if s.cmd.Process != nil {
				_ = s.cmd.Process.Kill()
			}
			<-done
		}
	})
}

func (s *achievementSession) stderrSuffix() string {
	text := strings.TrimSpace(s.stderr.String())
	if text == "" {
		return ""
	}
	return "\n" + text
}

// tailBuffer keeps the last N bytes written to it, used for worker stderr.
type tailBuffer struct {
	mu    sync.Mutex
	limit int
	buf   []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.limit {
		b.buf = b.buf[len(b.buf)-b.limit:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// ── 导出的 App 方法 ─────────────────────────────────────────────────────────

// ListAchievementGames returns games whose achievements can be managed:
// every game already known to the library plus every AppID that has a local
// Steam stats schema (appcache/stats/UserGameStatsSchema_<appid>.bin).
func (a *App) ListAchievementGames() []AchievementGame {
	steamPath := a.games.getSteamPath()
	seen := make(map[string]bool)
	games := make([]AchievementGame, 0, 32)

	installed := a.games.getInstalledGames("default")
	for _, g := range installed.Games {
		if g.AppID == "" || g.IsListener || seen[g.AppID] {
			continue
		}
		seen[g.AppID] = true
		games = append(games, AchievementGame{
			AppID:       g.AppID,
			Name:        g.GameName,
			IsInstalled: true,
			HasSchema:   hasAchievementSchema(steamPath, g.AppID),
		})
	}

	if steamPath != "" {
		pattern := filepath.Join(steamPath, "appcache", "stats", "UserGameStatsSchema_*.bin")
		files, _ := filepath.Glob(pattern)
		for _, f := range files {
			base := filepath.Base(f)
			appid := strings.TrimSuffix(strings.TrimPrefix(base, "UserGameStatsSchema_"), ".bin")
			if !validAppID(appid) || seen[appid] {
				continue
			}
			seen[appid] = true
			games = append(games, AchievementGame{
				AppID:     appid,
				Name:      a.games.getGameName(appid),
				HasSchema: true,
			})
		}
	}

	sort.SliceStable(games, func(i, j int) bool {
		if games[i].IsInstalled != games[j].IsInstalled {
			return games[i].IsInstalled
		}
		return strings.ToLower(games[i].Name) < strings.ToLower(games[j].Name)
	})
	return games
}

// LoadGameAchievements starts (or reuses) the worker for the given AppID and
// returns the current achievement list.
func (a *App) LoadGameAchievements(appid string) AchievementListResult {
	appid = strings.TrimSpace(appid)
	result := AchievementListResult{AppID: appid, Achievements: []Achievement{}}
	if !validAppID(appid) {
		result.Error = "无效的 AppID"
		return result
	}

	session, err := a.achievements.get(appid, a.games.getSteamPath())
	if err != nil {
		result.Error = err.Error()
		return result
	}
	lang := getSteamLanguage(resolveLanguage(a.config.Get().Language))
	resp, err := session.call(workerRequest{Cmd: "load", Lang: lang}, achievementLoadTimeout)
	if err != nil {
		a.achievements.drop(appid)
		result.Error = err.Error()
		return result
	}
	if !resp.OK {
		result.Error = resp.Message
		return result
	}

	result.Message = resp.Message
	result.Achievements = make([]Achievement, 0, len(resp.Achievements))
	for _, item := range resp.Achievements {
		result.Achievements = append(result.Achievements, Achievement{
			ID:          item.ID,
			Name:        item.Name,
			Description: item.Description,
			Hidden:      item.Hidden,
			Achieved:    item.Achieved,
			UnlockTime:  item.UnlockTime,
			Icon:        item.Icon,
		})
	}
	return result
}

// SaveGameAchievements writes the requested achievement states back to Steam.
func (a *App) SaveGameAchievements(req AchievementSaveRequest) AchievementSaveResult {
	appid := strings.TrimSpace(req.AppID)
	if !validAppID(appid) {
		return AchievementSaveResult{Success: false, Message: "无效的 AppID"}
	}
	if len(req.Achievements) == 0 {
		return AchievementSaveResult{Success: true, Message: ""}
	}

	session, err := a.achievements.get(appid, a.games.getSteamPath())
	if err != nil {
		return AchievementSaveResult{Success: false, Message: err.Error()}
	}
	resp, err := session.call(workerRequest{Cmd: "save", Changes: req.Achievements}, achievementSaveTimeout)
	if err != nil {
		a.achievements.drop(appid)
		return AchievementSaveResult{Success: false, Message: err.Error()}
	}
	return AchievementSaveResult{Success: resp.OK, Message: resp.Message}
}

// CloseAchievementSession stops the worker for the given AppID.
func (a *App) CloseAchievementSession(appid string) {
	a.achievements.drop(strings.TrimSpace(appid))
}

// ServiceShutdown stops all worker processes when the application exits.
func (a *App) ServiceShutdown() error {
	a.achievements.closeAll()
	a.stopWallpaperServer()
	return nil
}

// ── 工具函数 ────────────────────────────────────────────────────────────────

// validAppID reports whether s looks like a numeric Steam AppID.
func validAppID(s string) bool {
	if s == "" {
		return false
	}
	id, err := strconv.ParseUint(s, 10, 32)
	return err == nil && id > 0
}

// hasAchievementSchema reports whether Steam cached an achievement schema for
// the given AppID.
func hasAchievementSchema(steamPath, appid string) bool {
	if steamPath == "" {
		return false
	}
	return fileExists(filepath.Join(steamPath, "appcache", "stats", "UserGameStatsSchema_"+appid+".bin"))
}
