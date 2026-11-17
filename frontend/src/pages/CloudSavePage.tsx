import { useCallback, useEffect, useMemo, useState } from "react";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  GetCloudSaveStatus,
  EnableCloudSave,
  DisableCloudSave,
  SetCloudSyncPath,
  ResetCloudSyncPath,
  GetRedirectedApps,
  OpenCloudSaveFolder,
  PreviewDeleteAppSaves,
  DeleteAppSaves,
} from "@/api/cloudSave";
import type {
  CloudSaveStatus,
  CloudSaveResult,
  RedirectedApp,
  DeletePreview,
} from "@/api/cloudSave";
import { SelectFolder, FetchGameNameAuto } from "../../bindings/FluentInstallWails/internal/app/app";
import {
  ArrowSync20Regular,
  Folder20Regular,
  Delete20Regular,
  Cloud20Regular,
  CloudOff20Regular,
} from "@fluentui/react-icons";

interface GameWithSave extends RedirectedApp {
  game_name?: string;
}

export default function CloudSavePage() {
  const { language: lang } = useConfig();
  const [status, setStatus] = useState<CloudSaveStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [redirectedApps, setRedirectedApps] = useState<GameWithSave[]>([]);

  const refreshStatus = useCallback(async () => {
    try {
      const s = await GetCloudSaveStatus();
      setStatus(s);
    } catch (err) {
      setMessage(t("load_failed", lang) + ": " + String(err));
    }
  }, [lang]);

  const refreshApps = useCallback(async () => {
    try {
      const apps = (await GetRedirectedApps()) as RedirectedApp[] | null;
      const list: GameWithSave[] = (apps || []).map((a) => ({ ...a }));
      setRedirectedApps(list);

      for (const app of list) {
        try {
          const name = await FetchGameNameAuto(String(app.app_id));
          if (name) {
            app.game_name = name;
          }
        } catch {
          // ignore
        }
      }
      setRedirectedApps([...list]);
    } catch (err) {
      console.error("Refresh redirected apps failed:", err);
    }
  }, []);

  const refreshAll = useCallback(async () => {
    setLoading(true);
    setMessage("");
    try {
      await Promise.all([refreshStatus(), refreshApps()]);
    } finally {
      setLoading(false);
    }
  }, [refreshStatus, refreshApps]);

  useEffect(() => {
    refreshAll();
  }, [refreshAll]);

  const handleToggle = useCallback(async () => {
    if (busy || !status) return;
    setBusy(true);
    setMessage("");
    try {
      let res: CloudSaveResult;
      if (status.enabled) {
        res = await DisableCloudSave();
      } else {
        res = await EnableCloudSave("");
      }
      if (res.success) {
        setMessage(res.message);
        await refreshAll();
      } else {
        setMessage(res.message);
      }
    } catch (err) {
      setMessage(String(err));
    } finally {
      setBusy(false);
    }
  }, [busy, status, refreshAll]);

  const handleBrowseSyncPath = useCallback(async () => {
    if (busy) return;
    setBusy(true);
    setMessage("");
    try {
      const selected = await SelectFolder();
      if (selected) {
        const res = await SetCloudSyncPath(selected);
        if (res.success) {
          setMessage(res.message);
          await refreshAll();
        } else {
          setMessage(res.message);
        }
      }
    } catch (err) {
      setMessage(String(err));
    } finally {
      setBusy(false);
    }
  }, [busy, refreshAll]);

  const handleResetSyncPath = useCallback(async () => {
    if (busy) return;
    setBusy(true);
    setMessage("");
    try {
      const res = await ResetCloudSyncPath();
      if (res.success) {
        setMessage(res.message);
        await refreshAll();
      } else {
        setMessage(res.message);
      }
    } catch (err) {
      setMessage(String(err));
    } finally {
      setBusy(false);
    }
  }, [busy, refreshAll]);

  const handleOpenFolder = useCallback(async (appID: number) => {
    try {
      const res = await OpenCloudSaveFolder(appID);
      if (!res.success) {
        setMessage(res.message);
      }
    } catch (err) {
      setMessage(String(err));
    }
  }, []);

  const handleDeleteSaves = useCallback(
    async (app: GameWithSave) => {
      if (busy) return;
      const displayName = app.game_name || `AppID ${app.app_id}`;
      const confirmed = window.confirm(
        `确定要删除《${displayName}》的全部存档吗？\n\n删除前会自动备份，可在备份目录中恢复。`
      );
      if (!confirmed) return;

      setBusy(true);
      setMessage("");
      try {
        const preview = (await PreviewDeleteAppSaves(app.app_id)) as DeletePreview | null;
        if (!preview || !preview.targets || preview.targets.length === 0) {
          setMessage("没有可删除的存档");
          return;
        }
        const res = await DeleteAppSaves(app.app_id);
        setMessage(res.message);
        await refreshAll();
      } catch (err) {
        setMessage(String(err));
      } finally {
        setBusy(false);
      }
    },
    [busy, refreshAll]
  );

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold">{t("cloud_save", lang)}</h1>
          <p className="text-xs text-muted-foreground mt-1">
            将 Lua 游戏的 Steam 云存档重定向到本地目录，以修复云存档报错问题
          </p>
        </div>
        <button
          onClick={refreshAll}
          disabled={loading || busy}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={cn("size-4", loading && "animate-spin")} />
          {t("refresh", lang)}
        </button>
      </div>

      <div className="flex flex-col gap-4">
        <div className="flex items-center justify-between p-4 rounded-lg bg-white/40 dark:bg-black/40 border border-black/5 dark:border-white/5">
          <div className="flex items-center gap-3">
            {status?.enabled ? (
              <Cloud20Regular className="size-6 text-green-500" />
            ) : (
              <CloudOff20Regular className="size-6 text-muted-foreground" />
            )}
            <div>
              <div className="text-sm font-medium">{t("cloud_save", lang)}</div>
              <div className="text-xs text-muted-foreground">
                {status?.enabled
                  ? "已开启 · Lua 游戏存档将重定向到本地目录"
                  : "关闭 · 开启后 Lua 游戏存档将重定向到本地目录"}
              </div>
            </div>
          </div>
          <button
            onClick={handleToggle}
            disabled={busy}
            className={cn(
              "relative inline-flex h-6 w-11 items-center rounded-full transition-colors",
              status?.enabled ? "bg-primary" : "bg-black/20 dark:bg-white/20",
              busy && "opacity-50 cursor-not-allowed"
            )}
          >
            <span
              className={cn(
                "inline-block h-4 w-4 rounded-full bg-white transition-transform",
                status?.enabled ? "translate-x-6" : "translate-x-1"
              )}
            />
          </button>
        </div>

        <div className="flex items-center gap-3 p-4 rounded-lg bg-white/40 dark:bg-black/40 border border-black/5 dark:border-white/5">
          <div className="flex-1 min-w-0">
            <div className="text-sm font-medium">本地重定向目录</div>
            <div className="text-xs text-muted-foreground mt-0.5 truncate" title={status?.sync_path || ""}>
              {status?.sync_path || "未配置"}
            </div>
          </div>
          <button
            onClick={handleBrowseSyncPath}
            disabled={busy}
            className="px-3 py-1.5 text-xs rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
          >
            自定义
          </button>
          <button
            onClick={handleResetSyncPath}
            disabled={busy}
            className="px-3 py-1.5 text-xs rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
          >
            重置
          </button>
        </div>

        {message && (
          <div
            className={cn(
              "px-4 py-2 rounded-lg text-sm",
              message.includes("失败") || message.includes("错误")
                ? "bg-red-500/10 border border-red-500/30 text-red-600 dark:text-red-400"
                : "bg-green-500/10 border border-green-500/30 text-green-600 dark:text-green-400"
            )}
          >
            {message}
          </div>
        )}

        <div className="rounded-lg bg-white/40 dark:bg-black/40 border border-black/5 dark:border-white/5 p-4">
          <div className="flex items-center justify-between mb-3">
            <div className="text-sm font-medium">
              已重定向游戏（共 {redirectedApps.length} 个）
            </div>
          </div>

          {redirectedApps.length === 0 ? (
            <div className="text-xs text-muted-foreground text-center py-8">
              {status?.enabled
                ? "暂无已重定向游戏：启用后进游戏存一次档即会出现在列表"
                : "请先开启云存档功能"}
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {redirectedApps.map((app) => (
                <div
                  key={app.app_id}
                  className="flex items-center gap-3 p-3 rounded-lg bg-white/30 dark:bg-black/30 border border-black/5 dark:border-white/5"
                >
                  <div className="flex-1 min-w-0">
                    <div className="text-sm font-medium truncate">
                      {app.game_name || `AppID ${app.app_id}`}
                    </div>
                    {app.last_save_time && (
                      <div className="text-[11px] text-muted-foreground mt-0.5">
                        上次存档: {app.last_save_time}
                      </div>
                    )}
                  </div>
                  <button
                    onClick={() => handleOpenFolder(app.app_id)}
                    className="flex items-center gap-1 px-3 py-1.5 text-xs rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                  >
                    <Folder20Regular className="size-3.5" />
                    打开路径
                  </button>
                  <button
                    onClick={() => handleDeleteSaves(app)}
                    disabled={busy}
                    className="flex items-center gap-1 px-3 py-1.5 text-xs rounded-md bg-red-500/10 text-red-600 dark:text-red-400 border border-red-500/20 hover:bg-red-500/20 transition-colors disabled:opacity-50"
                  >
                    <Delete20Regular className="size-3.5" />
                    删除存档
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}