import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  SelectGameExecutable,
  LaunchOnlineGameDLL,
  LaunchOnlineGameBAT,
  LaunchOnlineGameChanger,
  LaunchOnlineGameGoldberg,
  LaunchOnlineGameArgs,
  StopOnlineGame,
  GetOnlineGameStatus,
  GetOnlineLauncherLogs,
  DetectGameAppID,
  RestoreGoldbergOnline,
  GoldbergAvailable,
  CopyTextToClipboard,
} from "../../bindings/FluentInstallWails/internal/app/app";
import type { LauncherResult } from "../../bindings/FluentInstallWails/internal/app/models";
import OnlineFixPanel from "@/components/online/OnlineFixPanel";
import DownloadsPanel from "@/components/online/DownloadsPanel";
import FluentCheckbox from "@/components/FluentCheckbox";
import {
  Play,
  Square,
  FolderOpen,
  Trash2,
  Cpu,
  FileText,
  RefreshCw,
  Users,
  Terminal,
  Info,
} from "lucide-react";

type Tab = "launch" | "guide480" | "onlinefix" | "downloads";
type LauncherMode = "dll" | "bat" | "changer" | "goldberg" | "args";

interface LogLine {
  time: string;
  message: string;
  level?: string;
}

const TABS: { value: Tab; labelKey: Parameters<typeof t>[0] }[] = [
  { value: "launch", labelKey: "launcher_tab_launch" },
  { value: "guide480", labelKey: "launcher_tab_guide480" },
  { value: "onlinefix", labelKey: "launcher_tab_onlinefix" },
  { value: "downloads", labelKey: "launcher_tab_downloads" },
];

const MODES: {
  value: LauncherMode;
  labelKey: Parameters<typeof t>[0];
  descKey: Parameters<typeof t>[0];
  icon: React.ReactNode;
}[] = [
  {
    value: "dll",
    labelKey: "dll_injection",
    descKey: "dll_injection_desc",
    icon: <Cpu className="w-4 h-4" />,
  },
  {
    value: "bat",
    labelKey: "bat_script",
    descKey: "bat_script_desc",
    icon: <FileText className="w-4 h-4" />,
  },
  {
    value: "changer",
    labelKey: "appid_changer",
    descKey: "appid_changer_desc",
    icon: <RefreshCw className="w-4 h-4" />,
  },
  {
    value: "goldberg",
    labelKey: "goldberg_mode",
    descKey: "goldberg_mode_desc",
    icon: <Users className="w-4 h-4" />,
  },
  {
    value: "args",
    labelKey: "args_mode",
    descKey: "args_mode_desc",
    icon: <Terminal className="w-4 h-4" />,
  },
];

const GUIDE480_PARAM = "-onlinefix";

export default function LauncherPage() {
  const { language: lang } = useConfig();
  const [tab, setTab] = useState<Tab>("launch");
  const [mode, setMode] = useState<LauncherMode>("dll");
  const [exePath, setExePath] = useState("");
  const [appID, setAppID] = useState("480");
  const [customArgs, setCustomArgs] = useState("-onlinefix");
  const [experimental, setExperimental] = useState(false);
  const [goldbergReady, setGoldbergReady] = useState(true);
  const [running, setRunning] = useState(false);
  const [activeMode, setActiveMode] = useState("");
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [downloadRefresh, setDownloadRefresh] = useState(0);
  const logRef = useRef<HTMLDivElement>(null);

  const addLog = (message: string, level = "info") => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev.slice(-499), { time, message, level }]);
  };

  const clearLog = () => setLogs([]);

  const handleDownloaded = useCallback(() => setDownloadRefresh((v) => v + 1), []);

  useEffect(() => {
    GetOnlineGameStatus()
      .then((res) => {
        setRunning(res.running);
        setActiveMode(res.mode || "");
      })
      .catch(() => undefined);
    GoldbergAvailable()
      .then((ok) => setGoldbergReady(!!ok))
      .catch(() => undefined);
    GetOnlineLauncherLogs()
      .then((list) => {
        if (!list) return;
        setLogs(
          list.map((entry) => ({
            time: entry.time,
            message: entry.message,
            level: entry.level,
          }))
        );
      })
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    const offLog = Events.On("online:launcher:log", (event) => {
      const entry = event.data as { time?: string; message?: string; level?: string };
      const message = entry?.message;
      if (!message) return;
      setLogs((prev) => [
        ...prev.slice(-499),
        {
          time: entry.time || "",
          message,
          level: entry.level,
        },
      ]);
    });
    const offState = Events.On("online:launcher:state", (event) => {
      const state = event.data as LauncherResult;
      setRunning(!!state?.running);
      setActiveMode(state?.mode || "");
    });
    return () => {
      offLog();
      offState();
    };
  }, []);

  // Fallback poll: events are the primary source, but a slow or missed event
  // must not leave the page stuck in "running".
  useEffect(() => {
    const interval = setInterval(() => {
      GetOnlineGameStatus()
        .then((res) => {
          setRunning(res.running);
          setActiveMode(res.mode || "");
        })
        .catch(() => undefined);
    }, 5000);
    return () => clearInterval(interval);
  }, []);

  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  const activeModeLabel = useMemo(() => {
    const found = MODES.find((m) => m.value === activeMode);
    return found ? t(found.labelKey, lang) : activeMode;
  }, [activeMode, lang]);

  const handleBrowse = async () => {
    try {
      const path = await SelectGameExecutable();
      if (path) {
        setExePath(path);
        addLog(`${t("selected", lang)}: ${path}`);
      }
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  const handleDetectAppID = async () => {
    if (!exePath) return;
    try {
      const id = await DetectGameAppID(exePath);
      if (id) {
        setAppID(id);
        addLog(t("appid_detected", lang).replace("{appid}", id), "success");
      } else {
        addLog(t("appid_not_detected", lang), "warning");
      }
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  const handleStart = async () => {
    if (running) {
      try {
        const res = await StopOnlineGame();
        setRunning(res.running);
        setActiveMode(res.mode || "");
        addLog(res.message);
      } catch (err) {
        addLog(String(err), "error");
      }
      return;
    }

    if (!exePath) {
      addLog(t("select_game_exe", lang), "warning");
      return;
    }

    const targetID = appID.trim() || "480";
    addLog(
      t("start_mode_log", lang)
        .replace("{mode}", t(MODES.find((m) => m.value === mode)!.labelKey, lang))
        .replace("{appid}", targetID)
    );

    try {
      let res: LauncherResult;
      switch (mode) {
        case "dll":
          res = await LaunchOnlineGameDLL(exePath, targetID);
          break;
        case "bat":
          res = await LaunchOnlineGameBAT(exePath, targetID);
          break;
        case "changer":
          res = await LaunchOnlineGameChanger(exePath, targetID);
          break;
        case "goldberg":
          res = await LaunchOnlineGameGoldberg(exePath, targetID, experimental);
          break;
        case "args":
          res = await LaunchOnlineGameArgs(exePath, targetID, customArgs);
          break;
      }
      if (res) {
        setRunning(res.running);
        setActiveMode(res.mode || "");
        addLog(res.message, res.success ? "success" : "error");
      }
    } catch (err) {
      addLog(`${t("call_failed", lang)}: ${String(err)}`, "error");
    }
  };

  const handleRestoreGoldberg = async () => {
    if (!exePath) {
      addLog(t("select_game_exe", lang), "warning");
      return;
    }
    try {
      const res = await RestoreGoldbergOnline(exePath);
      addLog(res.message, res.success ? "success" : "error");
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  const handleCopy480Param = async () => {
    try {
      const ok = await CopyTextToClipboard(GUIDE480_PARAM);
      addLog(ok ? t("guide480_copied", lang) : t("copy_failed", lang), ok ? "success" : "error");
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold text-foreground">{t("launcher_title", lang)}</h1>
        <div className="flex items-center gap-2 text-sm">
          <span className="text-muted-foreground">{t("status", lang)}</span>
          <span className={cn("font-medium", running ? "text-amber-500" : "text-emerald-500")}>
            {running ? t("running", lang) : t("ready", lang)}
          </span>
          {running && activeModeLabel && (
            <span className="text-xs text-muted-foreground">({activeModeLabel})</span>
          )}
        </div>
      </div>

      {/* Tabs */}
      <div className="flex items-center gap-1 p-1 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 w-fit">
        {TABS.map((item) => (
          <button
            key={item.value}
            type="button"
            onClick={() => setTab(item.value)}
            className={cn(
              "px-4 h-8 rounded-md text-sm font-medium transition-all",
              tab === item.value
                ? "bg-white dark:bg-white/10 text-foreground shadow-sm border border-white/30 dark:border-white/10"
                : "text-muted-foreground hover:text-foreground hover:bg-black/[0.03] dark:hover:bg-white/[0.03]"
            )}
          >
            {t(item.labelKey, lang)}
          </button>
        ))}
      </div>

      {/* ── 480 guide ─────────────────────────────────────── */}
      {tab === "guide480" && (
        <div className="flex flex-col gap-5">
          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-2">{t("guide480_title", lang)}</h2>
            <p className="text-sm text-muted-foreground leading-relaxed">{t("guide480_body", lang)}</p>
          </div>

          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-3">{t("guide480_steps", lang)}</h2>
            <ol className="flex flex-col gap-2 text-sm text-muted-foreground leading-relaxed">
              <li>{t("guide480_step1", lang)}</li>
              <li>{t("guide480_step2", lang)}</li>
              <li>{t("guide480_step3", lang)}</li>
            </ol>

            <div className="mt-4">
              <div className="text-xs text-muted-foreground mb-1.5">{t("guide480_param", lang)}</div>
              <button
                type="button"
                onClick={handleCopy480Param}
                title={t("guide480_copy_tip", lang)}
                className="w-full h-10 rounded-lg border border-primary/30 bg-primary/5 text-primary font-mono text-sm hover:bg-primary/10 transition-colors"
              >
                {GUIDE480_PARAM}
              </button>
              <div className="text-[11px] text-muted-foreground mt-1.5">{t("guide480_copy_tip", lang)}</div>
            </div>
          </div>

          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <div className="flex items-start gap-2 text-xs text-muted-foreground leading-relaxed">
              <Info className="w-4 h-4 shrink-0 mt-0.5 text-amber-500" />
              <div className="flex flex-col gap-2">
                <span>{t("guide480_limit", lang)}</span>
                <span>{t("guide480_patch_hint", lang)}</span>
              </div>
            </div>
          </div>
        </div>
      )}

      {/* ── OnlineFix ─────────────────────────────────────── */}
      {tab === "onlinefix" && (
        <OnlineFixPanel lang={lang} onDownloaded={handleDownloaded} />
      )}

      {/* ── Downloads ─────────────────────────────────────── */}
      {tab === "downloads" && <DownloadsPanel lang={lang} refreshKey={downloadRefresh} />}

      {/* ── Launch ────────────────────────────────────────── */}
      {tab === "launch" && (
        <>
          {/* Mode card */}
          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-3">{t("launch_mode", lang)}</h2>
            <div className="flex flex-wrap gap-2 mb-3">
              {MODES.map((m) => {
                const unavailable = m.value === "goldberg" && !goldbergReady;
                return (
                  <button
                    key={m.value}
                    type="button"
                    onClick={() => setMode(m.value)}
                    disabled={running || unavailable}
                    title={unavailable ? t("goldberg_unavailable", lang) : undefined}
                    className={cn(
                      "flex items-center gap-2 px-4 h-9 rounded-lg text-sm font-medium transition-all border",
                      mode === m.value
                        ? "bg-primary text-primary-foreground border-primary"
                        : "bg-black/[0.02] dark:bg-white/[0.02] border-white/30 dark:border-white/10 text-foreground hover:bg-black/[0.04] dark:hover:bg-white/[0.04]",
                      (running || unavailable) && "opacity-50 cursor-not-allowed"
                    )}
                  >
                    {m.icon}
                    {t(m.labelKey, lang)}
                  </button>
                );
              })}
            </div>
            <p className="text-xs text-muted-foreground">{t(MODES.find((m) => m.value === mode)!.descKey, lang)}</p>
          </div>

          {/* Path card */}
          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-3">{t("game_path", lang)}</h2>
            <div className="flex items-center gap-2 mb-4">
              <input
                type="text"
                value={exePath}
                onChange={(e) => setExePath(e.target.value)}
                placeholder={t("select_game_exe", lang)}
                disabled={running}
                className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground disabled:opacity-50"
              />
              <button
                type="button"
                onClick={handleBrowse}
                disabled={running}
                className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
              >
                <FolderOpen className="w-4 h-4" />
                {t("browse", lang)}
              </button>
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <label className="text-sm text-muted-foreground whitespace-nowrap">{t("appid", lang)}:</label>
              <input
                type="text"
                value={appID}
                onChange={(e) => setAppID(e.target.value)}
                disabled={running}
                className="w-28 h-8 px-2 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors disabled:opacity-50"
              />
              <button
                type="button"
                onClick={handleDetectAppID}
                disabled={running || !exePath}
                className="h-8 px-2.5 rounded-lg text-xs font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
              >
                {t("detect_appid", lang)}
              </button>
              <span className="text-xs text-muted-foreground">{t("appid_default_hint", lang)}</span>
            </div>

            {mode === "args" && (
              <div className="mt-4">
                <label className="text-xs text-muted-foreground">{t("custom_args", lang)}</label>
                <input
                  type="text"
                  value={customArgs}
                  onChange={(e) => setCustomArgs(e.target.value)}
                  disabled={running}
                  placeholder={t("custom_args_placeholder", lang)}
                  className="w-full h-9 mt-1.5 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground disabled:opacity-50"
                />
              </div>
            )}

            {mode === "goldberg" && (
              <div className="mt-4 flex flex-wrap items-center gap-4">
                <FluentCheckbox
                  checked={experimental}
                  onChange={setExperimental}
                  disabled={running}
                  label={t("goldberg_experimental", lang)}
                />
                <button
                  type="button"
                  onClick={handleRestoreGoldberg}
                  disabled={running}
                  className="h-8 px-2.5 rounded-lg text-xs font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
                >
                  {t("goldberg_restore", lang)}
                </button>
              </div>
            )}
          </div>

          {/* Action button */}
          <button
            type="button"
            onClick={handleStart}
            disabled={!running && !exePath}
            className={cn(
              "flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium transition-all shadow-sm",
              running
                ? "bg-red-500 hover:bg-red-600 text-white"
                : "bg-primary hover:bg-primary/90 text-primary-foreground",
              !running && !exePath && "opacity-50 cursor-not-allowed"
            )}
          >
            {running ? <Square className="w-5 h-5" /> : <Play className="w-5 h-5" />}
            {running ? t("stop_service", lang) : t("start_online", lang)}
          </button>

          {/* Log card */}
          <div className="flex-1 min-h-0 rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
            <div className="flex items-center justify-between mb-3">
              <h2 className="text-sm font-medium text-foreground">{t("operation_log", lang)}</h2>
              <button
                type="button"
                onClick={clearLog}
                className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
              >
                <Trash2 className="w-3.5 h-3.5" />
                {t("clear", lang)}
              </button>
            </div>
            <div
              ref={logRef}
              className="flex-1 min-h-[180px] max-h-[360px] overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
            >
              {logs.length === 0 ? (
                <span className="text-muted-foreground">{t("system_initialized", lang)}</span>
              ) : (
                logs.map((line, idx) => (
                  <div key={idx} className="break-words">
                    <span className="text-muted-foreground">[{line.time}]</span>{" "}
                    <span
                      className={cn(
                        line.level === "error"
                          ? "text-red-500"
                          : line.level === "success"
                            ? "text-emerald-500"
                            : line.level === "warning"
                              ? "text-amber-500"
                              : "text-foreground"
                      )}
                    >
                      {line.message}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>
        </>
      )}
    </div>
  );
}
