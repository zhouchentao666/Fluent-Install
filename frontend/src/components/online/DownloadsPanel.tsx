import { useCallback, useEffect, useState } from "react";
import { t, type Language } from "@/i18n";
import {
  GetOnlineFixDownloads,
  OpenOnlineFixFolder,
  DeleteOnlineFixDownload,
} from "../../../bindings/FluentInstallWails/internal/app/app";
import type { OnlineFixDownloadEntry } from "../../../bindings/FluentInstallWails/internal/app/models";
import {
  Folder20Regular,
  Delete20Regular,
  ArrowSync20Regular,
} from "@fluentui/react-icons";

interface DownloadsPanelProps {
  lang: Language;
  refreshKey?: number;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${value.toFixed(unit === 0 ? 0 : 1)} ${units[unit]}`;
}

export default function DownloadsPanel({ lang, refreshKey = 0 }: DownloadsPanelProps) {
  const [entries, setEntries] = useState<OnlineFixDownloadEntry[]>([]);
  const [loading, setLoading] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await GetOnlineFixDownloads();
      setEntries((list || []) as OnlineFixDownloadEntry[]);
    } catch {
      setEntries([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
  }, [load, refreshKey]);

  const handleOpen = async (name: string) => {
    try {
      await OpenOnlineFixFolder(name);
    } catch {
      // Opening Explorer is best-effort.
    }
  };

  const handleDelete = async (entry: OnlineFixDownloadEntry) => {
    const message = t("onlinefix_delete_confirm", lang).replace("{name}", entry.name);
    if (!window.confirm(message)) return;
    const ok = await DeleteOnlineFixDownload(entry.name);
    if (ok) {
      setEntries((prev) => prev.filter((item) => item.name !== entry.name));
    }
  };

  return (
    <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
      <div className="flex items-center justify-between mb-3">
        <div>
          <h2 className="text-sm font-medium text-foreground">{t("launcher_tab_downloads", lang)}</h2>
          <p className="text-xs text-muted-foreground mt-1">{t("onlinefix_password_note", lang)}</p>
        </div>
        <button
          type="button"
          onClick={load}
          disabled={loading}
          title={t("onlinefix_refresh", lang)}
          className="flex items-center justify-center w-8 h-8 rounded-lg text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={loading ? "size-5 animate-spin" : "size-5"} />
        </button>
      </div>

      {entries.length === 0 ? (
        <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] min-h-[140px] flex items-center justify-center text-sm text-muted-foreground">
          {t("onlinefix_empty_downloads", lang)}
        </div>
      ) : (
        <div className="flex flex-col gap-2">
          {entries.map((entry) => (
            <div
              key={entry.name}
              className="flex items-center gap-3 rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] px-3 py-2.5"
            >
              <div className="min-w-0 flex-1">
                <div className="text-sm font-medium text-foreground truncate">{entry.name}</div>
                <div className="text-xs text-muted-foreground truncate">
                  {t("onlinefix_file_count", lang).replace("{count}", String(entry.file_count))} ·{" "}
                  {formatBytes(entry.size_bytes)}
                  {entry.modified_at ? ` · ${entry.modified_at}` : ""}
                </div>
              </div>
              <button
                type="button"
                onClick={() => handleOpen(entry.name)}
                title={t("onlinefix_open_folder", lang)}
                className="flex items-center justify-center w-8 h-8 rounded-lg text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Folder20Regular className="size-5" />
              </button>
              <button
                type="button"
                onClick={() => handleDelete(entry)}
                title={t("onlinefix_delete", lang)}
                className="flex items-center justify-center w-8 h-8 rounded-lg text-red-500 hover:bg-red-500/10 transition-colors"
              >
                <Delete20Regular className="size-5" />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
