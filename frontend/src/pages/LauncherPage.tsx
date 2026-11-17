import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import {
  SelectGameExecutable,
  LaunchOnlineGameDLL,
  LaunchOnlineGameBAT,
  LaunchOnlineGameChanger,
  StopOnlineGame,
  GetOnlineGameStatus,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { LauncherResult } from "../../bindings/FluentInstallWails/internal/app/models";
import { Play, Square, FolderOpen, Trash2, Cpu, FileText, RefreshCw } from "lucide-react";

type LauncherMode = "dll" | "bat" | "changer";

interface LogLine {
  time: string;
  message: string;
}

const MODES: { value: LauncherMode; label: string; desc: string; icon: React.ReactNode }[] = [
  {
    value: "dll",
    label: "DLL 注入",
    desc: "扫描并注入 Steam API DLL，实现 Spacewar 协议联机",
    icon: <Cpu className="w-4 h-4" />,
  },
  {
    value: "bat",
    label: "BAT 脚本",
    desc: "生成环境变量启动脚本，以目标 AppID 运行游戏",
    icon: <FileText className="w-4 h-4" />,
  },
  {
    value: "changer",
    label: "AppID Changer",
    desc: "临时修改游戏目录下的 steam_appid.txt，启动后自动恢复",
    icon: <RefreshCw className="w-4 h-4" />,
  },
];

export default function LauncherPage() {
  const [mode, setMode] = useState<LauncherMode>("dll");
  const [exePath, setExePath] = useState("");
  const [appID, setAppID] = useState("480");
  const [running, setRunning] = useState(false);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const logRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    GetOnlineGameStatus().then((res) => {
      const result = res as LauncherResult;
      setRunning(result.running);
    });

    const interval = setInterval(() => {
      GetOnlineGameStatus().then((res) => {
        const result = res as LauncherResult;
        setRunning(result.running);
      });
    }, 2000);

    return () => clearInterval(interval);
  }, []);

  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  const log = (message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev, { time, message }]);
  };

  const clearLog = () => setLogs([]);

  const handleBrowse = async () => {
    const path = await SelectGameExecutable();
    if (path) {
      setExePath(path);
      log(`已选择: ${path}`);
    }
  };

  const handleStart = async () => {
    if (running) {
      const res = (await StopOnlineGame()) as LauncherResult;
      setRunning(res.running);
      log(res.message);
      return;
    }

    log(`-> 启动 ${MODES.find((m) => m.value === mode)?.label} | AppID: ${appID}`);

    let res: LauncherResult;
    try {
      switch (mode) {
        case "dll":
          res = (await LaunchOnlineGameDLL(exePath, appID)) as LauncherResult;
          break;
        case "bat":
          res = (await LaunchOnlineGameBAT(exePath, appID)) as LauncherResult;
          break;
        case "changer":
          res = (await LaunchOnlineGameChanger(exePath, appID)) as LauncherResult;
          break;
      }
      setRunning(res!.running);
      log(res!.message);
    } catch (err) {
      log(`❌ 调用失败: ${String(err)}`);
    }
  };

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold text-foreground">联机游戏</h1>
        <div className="flex items-center gap-2 text-sm">
          <span className="text-muted-foreground">状态</span>
          <span
            className={cn(
              "font-medium",
              running ? "text-amber-500" : "text-emerald-500"
            )}
          >
            {running ? "运行中" : "就绪"}
          </span>
        </div>
      </div>

      {/* Mode card */}
      <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
        <h2 className="text-sm font-medium text-foreground mb-3">启动模式</h2>
        <div className="flex flex-wrap gap-2 mb-3">
          {MODES.map((m) => (
            <button
              key={m.value}
              type="button"
              onClick={() => setMode(m.value)}
              disabled={running}
              className={cn(
                "flex items-center gap-2 px-4 h-9 rounded-lg text-sm font-medium transition-all border",
                mode === m.value
                  ? "bg-primary text-primary-foreground border-primary"
                  : "bg-black/[0.02] dark:bg-white/[0.02] border-white/30 dark:border-white/10 text-foreground hover:bg-black/[0.04] dark:hover:bg-white/[0.04]"
              )}
            >
              {m.icon}
              {m.label}
            </button>
          ))}
        </div>
        <p className="text-xs text-muted-foreground">
          {MODES.find((m) => m.value === mode)?.desc}
        </p>
      </div>

      {/* Path card */}
      <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
        <h2 className="text-sm font-medium text-foreground mb-3">游戏路径</h2>
        <div className="flex items-center gap-2 mb-4">
          <input
            type="text"
            readOnly
            value={exePath}
            placeholder="请选择游戏 .exe 文件..."
            className="flex-1 h-9 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors"
          />
          <button
            type="button"
            onClick={handleBrowse}
            disabled={running}
            className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
          >
            <FolderOpen className="w-4 h-4" />
            浏览
          </button>
        </div>

        <div className="flex items-center gap-3">
          <label className="text-sm text-muted-foreground whitespace-nowrap">AppID:</label>
          <input
            type="text"
            value={appID}
            onChange={(e) => setAppID(e.target.value)}
            disabled={running}
            className="w-28 h-8 px-2 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors disabled:opacity-50"
          />
          <span className="text-xs text-muted-foreground">默认 480（Spacewar），部分游戏需填入实际 AppID</span>
        </div>
      </div>

      {/* Action button */}
      <button
        type="button"
        onClick={handleStart}
        disabled={mode !== "dll" && !exePath}
        className={cn(
          "flex items-center justify-center gap-2 h-11 rounded-xl text-base font-medium transition-all shadow-sm",
          running
            ? "bg-red-500 hover:bg-red-600 text-white"
            : "bg-primary hover:bg-primary/90 text-primary-foreground"
        )}
      >
        {running ? <Square className="w-5 h-5" /> : <Play className="w-5 h-5" />}
        {running ? "停止服务" : "启动联机"}
      </button>

      {/* Log card */}
      <div className="flex-1 min-h-0 rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-medium text-foreground">运行日志</h2>
          <button
            type="button"
            onClick={clearLog}
            className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
          >
            <Trash2 className="w-3.5 h-3.5" />
            清空
          </button>
        </div>
        <div
          ref={logRef}
          className="flex-1 min-h-[180px] max-h-[360px] overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
        >
          {logs.length === 0 ? (
            <span className="text-muted-foreground">系统初始化完成，等待操作...</span>
          ) : (
            logs.map((line, idx) => (
              <div key={idx} className="break-words">
                <span className="text-muted-foreground">[{line.time}]</span>{" "}
                <span className="text-foreground">{line.message}</span>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}