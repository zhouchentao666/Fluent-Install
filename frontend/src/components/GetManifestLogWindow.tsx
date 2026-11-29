import { useEffect, useRef, useState } from "react";
import { Window, Events } from "@wailsio/runtime";
import {
  GetManifestTask,
  CancelGetManifestTask,
  GetConfig,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { UnlockTask } from "../../bindings/FluentInstallWails/internal/app/models";
import { applyConfig, DEFAULT_CONFIG, type AppConfig, type SidebarItemConfig } from "@/hooks/useConfig";
import {
  Dismiss20Regular,
  ErrorCircle20Regular,
  CheckmarkCircle20Regular,
} from "@fluentui/react-icons";

const TASK_STATUS = {
  PENDING: "pending",
  RUNNING: "running",
  COMPLETED: "completed",
  FAILED: "failed",
  CANCELLED: "cancelled",
} as const;

function useTheme() {
  useEffect(() => {
    GetConfig()
      .then((cfg) => {
        const merged: AppConfig = {
          theme: (cfg.theme as AppConfig["theme"]) || DEFAULT_CONFIG.theme,
          accent_color:
            (cfg.accent_color as AppConfig["accent_color"]) ||
            DEFAULT_CONFIG.accent_color,
          window_effect:
            (cfg.window_effect as AppConfig["window_effect"]) ||
            DEFAULT_CONFIG.window_effect,
          font_size:
            (cfg.font_size as AppConfig["font_size"]) || DEFAULT_CONFIG.font_size,
          custom_bg_path: cfg.custom_bg_path ?? DEFAULT_CONFIG.custom_bg_path,
          custom_bg_overlay_opacity:
            cfg.custom_bg_overlay_opacity ??
            DEFAULT_CONFIG.custom_bg_overlay_opacity,
          custom_bg_blur: cfg.custom_bg_blur ?? DEFAULT_CONFIG.custom_bg_blur,
          dynamic_bg_path:
            cfg.dynamic_bg_path ?? DEFAULT_CONFIG.dynamic_bg_path,
          dynamic_bg_overlay_opacity:
            cfg.dynamic_bg_overlay_opacity ??
            DEFAULT_CONFIG.dynamic_bg_overlay_opacity,
          dynamic_bg_blur:
            cfg.dynamic_bg_blur ?? DEFAULT_CONFIG.dynamic_bg_blur,
          dynamic_bg_muted:
            cfg.dynamic_bg_muted ?? DEFAULT_CONFIG.dynamic_bg_muted,
          dynamic_bg_volume:
            cfg.dynamic_bg_volume ?? DEFAULT_CONFIG.dynamic_bg_volume,
          force_unlocker_type:
            (cfg.force_unlocker_type as AppConfig["force_unlocker_type"]) ||
            DEFAULT_CONFIG.force_unlocker_type,
          language: (cfg.language as AppConfig["language"]) || DEFAULT_CONFIG.language,
          account_notes:
            (cfg.account_notes as Record<string, string>) ||
            DEFAULT_CONFIG.account_notes,
          account_unlock_mode:
            (cfg.account_unlock_mode as Record<string, boolean>) ||
            DEFAULT_CONFIG.account_unlock_mode,
          auto_start: cfg.auto_start ?? DEFAULT_CONFIG.auto_start,
          tray_enabled: cfg.tray_enabled ?? DEFAULT_CONFIG.tray_enabled,
          close_to_tray: cfg.close_to_tray ?? DEFAULT_CONFIG.close_to_tray,
          auto_check_update: cfg.auto_check_update ?? DEFAULT_CONFIG.auto_check_update,
          st_fixed: cfg.st_fixed ?? DEFAULT_CONFIG.st_fixed,
          st_fixed_manifest: cfg.st_fixed_manifest ?? DEFAULT_CONFIG.st_fixed_manifest,
          ost_installed_version: cfg.ost_installed_version ?? DEFAULT_CONFIG.ost_installed_version,
          manifest_source: cfg.manifest_source ?? DEFAULT_CONFIG.manifest_source,
          manifest_sources: (cfg.manifest_sources as string[]) ?? DEFAULT_CONFIG.manifest_sources,
          manifest_listener: cfg.manifest_listener ?? DEFAULT_CONFIG.manifest_listener,
          manifest_source_update_mode: (cfg.manifest_source_update_mode as AppConfig["manifest_source_update_mode"]) ?? DEFAULT_CONFIG.manifest_source_update_mode,
          sidebar_items: (cfg.sidebar_items as SidebarItemConfig[]) ?? DEFAULT_CONFIG.sidebar_items,
          startup_page: (cfg.startup_page as AppConfig["startup_page"]) ?? DEFAULT_CONFIG.startup_page,
          online_proxy: cfg.online_proxy ?? DEFAULT_CONFIG.online_proxy,
        };
        applyConfig(merged);
      })
      .catch(() => {});
  }, []);
}

export default function GetManifestLogWindow() {
  useTheme();

  const appid = new URLSearchParams(window.location.search).get("appid") || "";
  const [logs, setLogs] = useState<string[]>([]);
  const [task, setTask] = useState<UnlockTask | null>(null);
  const [finished, setFinished] = useState(false);
  const logRef = useRef<HTMLPreElement>(null);
  const closeTimer = useRef<number | null>(null);

  const isTerminal = (status: string) =>
    status === TASK_STATUS.COMPLETED ||
    status === TASK_STATUS.FAILED ||
    status === TASK_STATUS.CANCELLED;

  // Load initial state and backfill any logs emitted before this window opened.
  useEffect(() => {
    if (!appid) return;
    GetManifestTask(appid)
      .then((t) => {
        if (!t) return;
        setTask(t);
        if (t.logs) setLogs(t.logs);
        if (isTerminal(t.status)) {
          setFinished(true);
          scheduleClose();
        }
      })
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [appid]);

  const scheduleClose = () => {
    if (closeTimer.current) return;
    // Auto-close shortly after a successful manifest download.
    closeTimer.current = window.setTimeout(() => {
      Window.Close().catch(() => {});
    }, 2000);
  };

  // Stream log lines and status updates for this task.
  useEffect(() => {
    if (!appid) return;

    const offLog = Events.On("manifest-log-" + appid, (event) => {
      setLogs((prev) => [...prev, event.data as string]);
    });

    const offUpdate = Events.On("manifest-update", (event) => {
      const t = event.data as UnlockTask;
      if (!t || t.appid !== appid) return;
      setTask(t);
      if (isTerminal(t.status)) {
        setFinished(true);
        scheduleClose();
      }
    });

    return () => {
      offLog();
      offUpdate();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [appid]);

  // Fallback: poll the backend in case the manifest-update event is missed, so
  // the window never stays stuck on "获取清单中…".
  useEffect(() => {
    if (!appid) return;
    const id = setInterval(() => {
      GetManifestTask(appid)
        .then((t) => {
          if (!t) return;
          setTask(t);
          if (t.logs) setLogs(t.logs);
          if (isTerminal(t.status) && !finished) {
            setFinished(true);
            scheduleClose();
          }
        })
        .catch(() => {});
    }, 1500);
    return () => clearInterval(id);
  }, [appid, finished]);

  // Auto-scroll to the latest log line.
  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  useEffect(() => {
    return () => {
      if (closeTimer.current) window.clearTimeout(closeTimer.current);
    };
  }, []);

  const handleCancel = () => {
    if (!finished) CancelGetManifestTask(appid).catch(() => {});
  };

  const statusLabel = (() => {
    if (!task) return "";
    switch (task.status) {
      case TASK_STATUS.COMPLETED:
        return "获取清单完成";
      case TASK_STATUS.FAILED:
        return "获取清单失败";
      case TASK_STATUS.CANCELLED:
        return "已取消";
      default:
        return "获取清单中…";
    }
  })();

  return (
    <div className="flex flex-col h-screen bg-white dark:bg-neutral-900 text-foreground">
      {/* Header */}
      <div className="flex items-center gap-3 px-4 h-12 border-b border-white/20 dark:border-white/10 select-none">
        <div className="flex-1 min-w-0">
          <div className="text-sm font-semibold truncate">
            {task?.game_name || "获取清单日志"}
          </div>
          <div className="text-[11px] text-muted-foreground">
            AppID {appid}
            {task && <span className="ml-2">· {statusLabel}</span>}
          </div>
        </div>
        <button
          onClick={() => Window.Close().catch(() => {})}
          className="flex items-center justify-center size-8 rounded-md hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
          title="关闭"
        >
          <Dismiss20Regular className="size-4" />
        </button>
      </div>

      {/* Result banner */}
      {finished && task && (
        <div
          className={
            "flex items-center gap-2 px-4 py-2 text-sm border-b " +
            (task.status === TASK_STATUS.COMPLETED
              ? "bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border-emerald-500/20"
              : task.status === TASK_STATUS.CANCELLED
              ? "bg-amber-500/10 text-amber-600 dark:text-amber-400 border-amber-500/20"
              : "bg-red-500/10 text-red-600 dark:text-red-400 border-red-500/20")
          }
        >
          {task.status === TASK_STATUS.COMPLETED ? (
            <CheckmarkCircle20Regular className="size-4" />
          ) : (
            <ErrorCircle20Regular className="size-4" />
          )}
          <span>{task.message || statusLabel}</span>
        </div>
      )}

      {/* Logs */}
      <div className="flex-1 min-h-0 overflow-y-auto custom-scrollbar bg-black/5 dark:bg-white/5">
        <pre
          ref={logRef}
          className="p-4 text-xs font-mono whitespace-pre-wrap break-words text-foreground/80"
        >
          {logs.join("\n")}
        </pre>
      </div>

      {/* Footer */}
      <div className="flex items-center justify-end gap-3 px-4 py-3 border-t border-white/20 dark:border-white/10">
        <button
          onClick={handleCancel}
          disabled={finished}
          className="flex items-center gap-1.5 px-4 h-8 rounded-md text-sm bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
        >
          <Dismiss20Regular className="size-4" />
          取消获取
        </button>
      </div>
    </div>
  );
}