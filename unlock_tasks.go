package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Unlock task status constants, matching the frontend UnlockTaskStatus enum.
const (
	TaskStatusPending   = "pending"
	TaskStatusRunning   = "running"
	TaskStatusCompleted = "completed"
	TaskStatusFailed    = "failed"
	TaskStatusCancelled = "cancelled"
)

// UnlockTask is the serialisable representation of an unlock operation. It
// mirrors the generated frontend model so the two stay compatible.
type UnlockTask struct {
	ID        string    `json:"id"`
	AppID     string    `json:"appid"`
	GameName  string    `json:"game_name"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	Logs      []string  `json:"logs"`
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time,omitempty"`
}

type unlockTask struct {
	id        string
	appid     string
	name      string
	cancel    context.CancelFunc
	mu        sync.Mutex
	status    string
	message   string
	logs      []string
	startTime time.Time
	endTime   time.Time
	finished  bool
}

type unlockTaskManager struct {
	mu         sync.Mutex
	tasks      map[string]*unlockTask
	logWindows map[string]application.Window
}

var unlockTasks = &unlockTaskManager{
	tasks:      make(map[string]*unlockTask),
	logWindows: make(map[string]application.Window),
}

func (m *unlockTaskManager) add(appid, name string, cancel context.CancelFunc) *unlockTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &unlockTask{
		id:        appid,
		appid:     appid,
		name:      name,
		cancel:    cancel,
		status:    TaskStatusRunning,
		startTime: time.Now(),
	}
	m.tasks[appid] = t
	return t
}

func (m *unlockTaskManager) get(appid string) *unlockTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tasks[appid]
}

func (m *unlockTaskManager) remove(appid string) {
	m.mu.Lock()
	delete(m.tasks, appid)
	m.mu.Unlock()
}

func (m *unlockTaskManager) list() []*unlockTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*unlockTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t)
	}
	return out
}

func (m *unlockTaskManager) running() []*unlockTask {
	out := make([]*unlockTask, 0)
	for _, t := range m.list() {
		t.mu.Lock()
		finished := t.finished
		t.mu.Unlock()
		if !finished {
			out = append(out, t)
		}
	}
	return out
}

func (t *unlockTask) appendLog(line string) {
	t.mu.Lock()
	t.logs = append(t.logs, line)
	t.mu.Unlock()
}

func (t *unlockTask) getLogs() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.logs))
	copy(out, t.logs)
	return out
}

func (t *unlockTask) setStatus(status, message string) {
	t.mu.Lock()
	t.status = status
	t.message = message
	if status == TaskStatusCompleted || status == TaskStatusFailed || status == TaskStatusCancelled {
		t.finished = true
		if t.endTime.IsZero() {
			t.endTime = time.Now()
		}
	}
	t.mu.Unlock()
}

func (t *unlockTask) snapshot() UnlockTask {
	t.mu.Lock()
	defer t.mu.Unlock()
	logs := make([]string, len(t.logs))
	copy(logs, t.logs)
	return UnlockTask{
		ID:        t.id,
		AppID:     t.appid,
		GameName:  t.name,
		Status:    t.status,
		Message:   t.message,
		Logs:      logs,
		StartTime: t.startTime,
		EndTime:   t.endTime,
	}
}

func (m *unlockTaskManager) cancelTask(appid string) {
	t := m.get(appid)
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.finished {
		t.mu.Unlock()
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	t.mu.Unlock()
}

// emitUnlockUpdate broadcasts a task snapshot to all windows.
func (a *App) emitUnlockUpdate(task *unlockTask) {
	if a.app == nil {
		return
	}
	a.app.Event.Emit("unlock-update", task.snapshot())
}

// emitUnlockLog appends a log line to the task buffer and broadcasts it to the
// task's dedicated log window.
func (a *App) emitUnlockLog(appid, format string, v ...interface{}) {
	msg := fmt.Sprintf(format, v...)
	if t := unlockTasks.get(appid); t != nil {
		t.appendLog(msg)
	}
	if a.app != nil {
		a.app.Event.Emit("unlock-log-"+appid, msg)
	}
}

// UnlockGameAsync starts an unlock task in the background and opens a dedicated
// OS log window for it. It returns the AppID, which doubles as the task ID.
func (a *App) UnlockGameAsync(req UnlockRequest) string {
	if req.AppID == "" || !isDigits(req.AppID) {
		return ""
	}
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return ""
	}
	unlockerType := a.games.detectUnlockerType(steamPath)
	if unlockerType == "none" {
		return ""
	}
	if strings.HasPrefix(unlockerType, "conflict:") {
		return ""
	}

	// Replace any existing task for the same AppID.
	if existing := unlockTasks.get(req.AppID); existing != nil {
		unlockTasks.cancelTask(req.AppID)
		unlockTasks.remove(req.AppID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	// Bound the whole operation so it can never hang "forever" if every source
	// stalls on its network timeout. The per-request 180s client timeout already
	// caps individual calls; this caps the aggregate (e.g. "auto" retries).
	ctx, cancel = context.WithTimeout(ctx, 20*time.Minute)
	task := unlockTasks.add(req.AppID, req.Name, cancel)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				// Never leave a task stuck in "running" because of a panic.
				task.setStatus(TaskStatusFailed, "入库过程发生异常，已终止")
				a.emitUnlockUpdate(task)
			}
		}()
		res := a.unlockBySource(ctx, req, steamPath, unlockerType)
		if ctx.Err() != nil {
			task.setStatus(TaskStatusCancelled, "已取消")
		} else if res.Success {
			task.setStatus(TaskStatusCompleted, res.Message)
		} else {
			task.setStatus(TaskStatusFailed, res.Message)
		}
		a.emitUnlockUpdate(task)
	}()

	a.emitUnlockUpdate(task)
	a.OpenUnlockLogWindow(req.AppID)
	return req.AppID
}

// OpenUnlockLogWindow opens (or focuses) a dedicated OS window that streams the
// unlock logs for the given AppID. Closing that window cancels the import.
func (a *App) OpenUnlockLogWindow(appid string) {
	if a.app == nil || appid == "" {
		return
	}

	unlockTasks.mu.Lock()
	if w, ok := unlockTasks.logWindows[appid]; ok {
		unlockTasks.mu.Unlock()
		w.Show()
		w.Focus()
		return
	}
	unlockTasks.mu.Unlock()

	win := a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "入库日志 · " + appid,
		Width:            680,
		Height:           560,
		MinWidth:         480,
		MinHeight:        360,
		Frameless:        false,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGBA(243, 243, 243, 255),
		URL:              "/?view=unlocklog&appid=" + appid,
	})

	unlockTasks.mu.Lock()
	unlockTasks.logWindows[appid] = win
	unlockTasks.mu.Unlock()

	win.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		// Closing the log window cancels the import.
		unlockTasks.cancelTask(appid)
		unlockTasks.mu.Lock()
		delete(unlockTasks.logWindows, appid)
		unlockTasks.mu.Unlock()
	})

	win.Show()
}

// GetUnlockTasks returns every known unlock task.
func (a *App) GetUnlockTasks() []*UnlockTask {
	out := make([]*UnlockTask, 0)
	for _, t := range unlockTasks.list() {
		s := t.snapshot()
		out = append(out, &s)
	}
	return out
}

// GetUnlockTask returns a specific unlock task by ID (which equals the AppID).
func (a *App) GetUnlockTask(taskID string) *UnlockTask {
	t := unlockTasks.get(taskID)
	if t == nil {
		return nil
	}
	s := t.snapshot()
	return &s
}

// GetUnlockTaskByAppID returns the running task for a specific AppID.
func (a *App) GetUnlockTaskByAppID(appid string) *UnlockTask {
	return a.GetUnlockTask(appid)
}

// GetUnlockTaskLogs returns logs for a specific unlock task.
func (a *App) GetUnlockTaskLogs(taskID string) []string {
	t := unlockTasks.get(taskID)
	if t == nil {
		return nil
	}
	return t.getLogs()
}

// GetRunningUnlockTasks returns all currently running unlock tasks.
func (a *App) GetRunningUnlockTasks() []*UnlockTask {
	out := make([]*UnlockTask, 0)
	for _, t := range unlockTasks.running() {
		s := t.snapshot()
		out = append(out, &s)
	}
	return out
}

// CancelUnlockTask cancels a running unlock task by ID (which equals the AppID).
func (a *App) CancelUnlockTask(taskID string) bool {
	if unlockTasks.get(taskID) == nil {
		return false
	}
	unlockTasks.cancelTask(taskID)
	return true
}
