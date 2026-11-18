package app

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// AttachThreadInput 不在 w32 的导出里，这里单独取一次。
var procAttachThreadInput = windows.NewLazySystemDLL("user32.dll").NewProc("AttachThreadInput")

// SetMainWindow 记录主窗口，便于托盘、单实例唤醒等入口恢复正确的窗口。
func (a *App) SetMainWindow(window application.Window) {
	a.mainWindowMu.Lock()
	a.mainWindow = window
	a.mainWindowMu.Unlock()
}

// primaryWindow 返回记录下来的主窗口；若尚未注册则退回 Wails 的“当前窗口”。
func (a *App) primaryWindow() application.Window {
	a.mainWindowMu.RLock()
	window := a.mainWindow
	a.mainWindowMu.RUnlock()
	if window != nil {
		return window
	}
	if a.app != nil {
		return a.app.Window.Current()
	}
	return nil
}

// RestoreMainWindow 把主窗口从托盘/任务栏恢复出来并置顶。
// 单实例模式下再次启动程序时，由已运行的实例调用它来唤醒窗口。
func (a *App) RestoreMainWindow() {
	window := a.primaryWindow()
	if window == nil {
		return
	}

	// 先走 Wails 的窗口接口，保证内部可见性/最小化状态同步。
	window.Show()
	window.Restore()
	window.Focus()

	// Wails 的 Focus 只是普通的 SetForegroundWindow，当前台属于别的进程时
	// Windows 会拒绝；再用原生方式兜底，确保窗口真的到最前面。
	raiseWindow(uintptr(window.NativeWindow()))
}

// raiseWindow 用原生 API 强制把窗口显示并置顶。
func raiseWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	target := w32.HWND(hwnd)

	// 取消最小化，同时让“关闭到托盘”后隐藏的窗口重新可见。
	w32.ShowWindow(target, w32.SW_RESTORE)

	targetThread, _ := w32.GetWindowThreadProcessId(target)
	if foreground := w32.GetForegroundWindow(); foreground != 0 && foreground != target {
		foregroundThread, _ := w32.GetWindowThreadProcessId(foreground)
		if targetThread != 0 && foregroundThread != 0 && targetThread != foregroundThread {
			// Windows 只允许前台进程切换前台窗口；临时附加到前台线程的
			// 输入队列后再调用 SetForegroundWindow 即可绕过该限制。
			if ok, _, _ := procAttachThreadInput.Call(uintptr(targetThread), uintptr(foregroundThread), 1); ok != 0 {
				defer procAttachThreadInput.Call(uintptr(targetThread), uintptr(foregroundThread), 0)
			}
		}
	}

	w32.BringWindowToTop(target)
	w32.SetForegroundWindow(target)

	// 短暂的 TOPMOST 往返：即使激活被系统拒绝，也能把窗口顶到其它窗口之上，
	// 随后立刻恢复普通 Z 序，避免窗口一直悬浮。
	w32.SetWindowPos(target, w32.HWND_TOPMOST, 0, 0, 0, 0, w32.SWP_NOMOVE|w32.SWP_NOSIZE|w32.SWP_SHOWWINDOW)
	w32.SetWindowPos(target, w32.HWND_NOTOPMOST, 0, 0, 0, 0, w32.SWP_NOMOVE|w32.SWP_NOSIZE)
}
