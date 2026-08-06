package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// manifestTask is the in-memory representation of a "获取清单" (download manifest
// only) operation. It reuses the serialisable UnlockTask shape so the frontend
// can render it with the same component logic.
type manifestTask struct {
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

type manifestTaskManager struct {
	mu         sync.Mutex
	tasks      map[string]*manifestTask
	logWindows map[string]application.Window
}

var manifestTasks = &manifestTaskManager{
	tasks:      make(map[string]*manifestTask),
	logWindows: make(map[string]application.Window),
}

func (m *manifestTaskManager) add(appid, name string, cancel context.CancelFunc) *manifestTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &manifestTask{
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

func (m *manifestTaskManager) get(appid string) *manifestTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tasks[appid]
}

func (m *manifestTaskManager) remove(appid string) {
	m.mu.Lock()
	delete(m.tasks, appid)
	m.mu.Unlock()
}

func (m *manifestTaskManager) list() []*manifestTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*manifestTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t)
	}
	return out
}

func (m *manifestTaskManager) running() []*manifestTask {
	out := make([]*manifestTask, 0)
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

func (t *manifestTask) appendLog(line string) {
	t.mu.Lock()
	t.logs = append(t.logs, line)
	t.mu.Unlock()
}

func (t *manifestTask) getLogs() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.logs))
	copy(out, t.logs)
	return out
}

func (t *manifestTask) setStatus(status, message string) {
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

// setCancel replaces the cancellation function. It is safe to call concurrently
// with cancelTask because both take the task mutex.
func (t *manifestTask) setCancel(c context.CancelFunc) {
	t.mu.Lock()
	t.cancel = c
	t.mu.Unlock()
}

func (t *manifestTask) snapshot() UnlockTask {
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

func (m *manifestTaskManager) cancelTask(appid string) {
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

// emitManifestUpdate broadcasts a task snapshot to all windows.
func (a *App) emitManifestUpdate(task *manifestTask) {
	if a.app == nil {
		return
	}
	a.app.Event.Emit("manifest-update", task.snapshot())
}

// emitManifestLog appends a log line to the task buffer and broadcasts it to the
// task's dedicated log window.
func (a *App) emitManifestLog(appid, format string, v ...interface{}) {
	msg := fmt.Sprintf(format, v...)
	if t := manifestTasks.get(appid); t != nil {
		t.appendLog(msg)
	}
	if a.app != nil {
		a.app.Event.Emit("manifest-log-"+appid, msg)
	}
}

// GetManifestAsync starts a "获取清单" task that downloads the game's manifest
// files from the chosen source (without generating the lua/txt unlock config)
// and opens a dedicated log window. It returns the AppID, which doubles as the
// task ID. An empty return means the request could not be started.
func (a *App) GetManifestAsync(appid, source, name string) string {
	if appid == "" || !isDigits(appid) {
		return ""
	}
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return ""
	}

	// Replace any existing task for the same AppID.
	if existing := manifestTasks.get(appid); existing != nil {
		manifestTasks.cancelTask(appid)
		manifestTasks.remove(appid)
	}

	task := manifestTasks.add(appid, name, func() {})
	a.executeGetManifest(appid, source, steamPath, task)
	return appid
}

// executeGetManifest runs the manifest download in a background goroutine bound
// to the given task, then opens the dedicated log window.
func (a *App) executeGetManifest(appid, source, steamPath string, task *manifestTask) {
	ctx := context.Background()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	task.setCancel(cancel)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				// Never leave a task stuck in "running" because of a panic.
				task.setStatus(TaskStatusFailed, "获取清单过程发生异常，已终止")
				a.emitManifestUpdate(task)
			}
		}()
		res := a.getManifestBySource(ctx, appid, source, steamPath, task)
		if ctx.Err() != nil {
			task.setStatus(TaskStatusCancelled, "已取消")
		} else if res.Success {
			task.setStatus(TaskStatusCompleted, res.Message)
		} else {
			task.setStatus(TaskStatusFailed, res.Message)
		}
		a.emitManifestUpdate(task)
	}()

	a.emitManifestUpdate(task)
	a.OpenGetManifestLogWindow(appid)
}

// OpenGetManifestLogWindow opens (or focuses) a dedicated OS window that streams
// the "获取清单" logs for the given AppID. Closing that window cancels the task.
func (a *App) OpenGetManifestLogWindow(appid string) {
	if a.app == nil || appid == "" {
		return
	}

	manifestTasks.mu.Lock()
	if w, ok := manifestTasks.logWindows[appid]; ok {
		manifestTasks.mu.Unlock()
		w.Show()
		w.Focus()
		return
	}
	manifestTasks.mu.Unlock()

	win := a.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "获取清单日志 · " + appid,
		Width:            680,
		Height:           560,
		MinWidth:         480,
		MinHeight:        360,
		Frameless:        false,
		BackgroundType:   application.BackgroundTypeSolid,
		BackgroundColour: application.NewRGBA(243, 243, 243, 255),
		URL:              "/?view=manifestlog&appid=" + appid,
	})

	manifestTasks.mu.Lock()
	manifestTasks.logWindows[appid] = win
	manifestTasks.mu.Unlock()

	win.OnWindowEvent(events.Common.WindowClosing, func(event *application.WindowEvent) {
		// Closing the log window cancels the manifest download.
		manifestTasks.cancelTask(appid)
		manifestTasks.mu.Lock()
		delete(manifestTasks.logWindows, appid)
		manifestTasks.mu.Unlock()
	})

	win.Show()
}

// GetManifestTask returns a specific manifest task by ID (which equals the AppID).
func (a *App) GetManifestTask(taskID string) *UnlockTask {
	t := manifestTasks.get(taskID)
	if t == nil {
		return nil
	}
	s := t.snapshot()
	return &s
}

// GetManifestTaskLogs returns logs for a specific manifest task.
func (a *App) GetManifestTaskLogs(taskID string) []string {
	t := manifestTasks.get(taskID)
	if t == nil {
		return nil
	}
	return t.getLogs()
}

// GetRunningManifestTasks returns all currently running manifest tasks.
func (a *App) GetRunningManifestTasks() []*UnlockTask {
	out := make([]*UnlockTask, 0)
	for _, t := range manifestTasks.running() {
		s := t.snapshot()
		out = append(out, &s)
	}
	return out
}

// CancelGetManifestTask cancels a running manifest task by ID (which equals the AppID).
func (a *App) CancelGetManifestTask(taskID string) bool {
	if manifestTasks.get(taskID) == nil {
		return false
	}
	manifestTasks.cancelTask(taskID)
	return true
}
