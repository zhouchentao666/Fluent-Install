import { useEffect, useMemo, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { cn } from "@/lib/utils";
import { t, type Language } from "@/i18n";
import {
  SearchOnlineFix,
  GetOnlineFixDetail,
  StartOnlineFixDownload,
  CancelOnlineFixDownload,
  GetOnlineProxy,
  SetOnlineProxy,
  CopyTextToClipboard,
} from "../../../bindings/FluentInstallWails/internal/app/app";
import type {
  OnlineFixDetail,
  OnlineFixDownloadResult,
  OnlineFixSearchItem,
} from "../../../bindings/FluentInstallWails/internal/app/models";
import {
  Search20Regular,
  ArrowClockwise20Regular,
  ArrowDownload20Regular,
  ArrowLeft20Regular,
  Dismiss20Regular,
  Info20Regular,
} from "@fluentui/react-icons";

interface OnlineFixPanelProps {
  lang: Language;
  onDownloaded?: () => void;
}

interface LogLine {
  time: string;
  message: string;
  level?: string;
}

interface DownloadProgress {
  percent: number;
  fileName: string;
  fileIndex: number;
  fileCount: number;
}

export default function OnlineFixPanel({ lang, onDownloaded }: OnlineFixPanelProps) {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<OnlineFixSearchItem[]>([]);
  const [searching, setSearching] = useState(false);
  const [detail, setDetail] = useState<OnlineFixDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [progress, setProgress] = useState<DownloadProgress | null>(null);
  const [proxy, setProxy] = useState("");
  const [proxySaving, setProxySaving] = useState(false);
  const [logs, setLogs] = useState<LogLine[]>([]);
  const logRef = useRef<HTMLDivElement>(null);

  const addLog = (message: string, level = "info") => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev.slice(-199), { time, message, level }]);
  };

  useEffect(() => {
    GetOnlineProxy()
      .then((value) => setProxy(value || ""))
      .catch(() => undefined);
  }, []);

  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  useEffect(() => {
    const offLog = Events.On("onlinefix:log", (event) => {
      const data = event.data as { time?: string; message?: string; level?: string };
      if (data?.message) {
        addLog(data.message, data.level || "info");
      }
    });
    const offProgress = Events.On("onlinefix:download:progress", (event) => {
      const data = event.data as {
        percent?: number;
        file_name?: string;
        file_index?: number;
        file_count?: number;
      };
      const percent = Number(data?.percent);
      setProgress({
        percent: Number.isFinite(percent) ? Math.max(0, Math.min(100, percent)) : 0,
        fileName: data?.file_name || "",
        fileIndex: data?.file_index || 0,
        fileCount: data?.file_count || 0,
      });
    });
    const offDone = Events.On("onlinefix:download:done", (event) => {
      const result = event.data as OnlineFixDownloadResult;
      setDownloading(false);
      setProgress(null);
      if (result?.message) {
        addLog(result.message, result.success ? "success" : "error");
      }
      if (result?.dir && result.success) {
        addLog(result.dir, "info");
        onDownloaded?.();
      }
    });
    return () => {
      offLog();
      offProgress();
      offDone();
    };
  }, [onDownloaded]);

  const handleSearch = async () => {
    const q = query.trim();
    if (!q || searching) return;
    setSearching(true);
    setDetail(null);
    setResults([]);
    addLog(`${t("onlinefix_search", lang)}: ${q}`);
    try {
      const res = await SearchOnlineFix(q);
      if (res.items && res.items.length > 0) {
        setResults(res.items);
        addLog(t("onlinefix_found_count", lang).replace("{count}", String(res.items.length)));
      } else {
        addLog(res.message || t("onlinefix_no_results", lang), "warning");
      }
    } catch (err) {
      addLog(`${t("onlinefix_no_results", lang)}: ${String(err)}`, "error");
    } finally {
      setSearching(false);
    }
  };

  const handleOpenDetail = async (item: OnlineFixSearchItem) => {
    if (detailLoading) return;
    setDetailLoading(true);
    addLog(`${t("onlinefix_loading_detail", lang)} ${item.title}`);
    try {
      const res = await GetOnlineFixDetail(item.url);
      if (res.success && res.detail) {
        setDetail(res.detail);
      } else {
        addLog(res.message || t("onlinefix_no_results", lang), "warning");
      }
    } catch (err) {
      addLog(`${t("onlinefix_loading_detail", lang)}: ${String(err)}`, "error");
    } finally {
      setDetailLoading(false);
    }
  };

  const handleDownload = async () => {
    if (!detail || downloading) return;
    setDownloading(true);
    setProgress({ percent: 0, fileName: "", fileIndex: 0, fileCount: detail.files?.length || 0 });
    try {
      const res = await StartOnlineFixDownload({
        article_url: detail.article_url,
        game_dir_name: detail.game_dir_name,
        title: detail.title,
        version_text: detail.version_text,
        source: detail.source,
        instructions: detail.instructions,
        uploads_base_url: detail.uploads_base_url,
        files: detail.files || [],
      });
      if (!res.success) {
        setDownloading(false);
        setProgress(null);
        addLog(res.message, "error");
      }
    } catch (err) {
      setDownloading(false);
      setProgress(null);
      addLog(`${t("onlinefix_download_failed", lang)}: ${String(err)}`, "error");
    }
  };

  const handleCancel = async () => {
    try {
      await CancelOnlineFixDownload();
      addLog(t("onlinefix_cancel_download", lang), "warning");
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  const handleSaveProxy = async () => {
    setProxySaving(true);
    try {
      await SetOnlineProxy(proxy.trim());
      addLog(t("onlinefix_proxy_saved", lang), "success");
    } catch (err) {
      addLog(`${t("onlinefix_proxy", lang)}: ${String(err)}`, "error");
    } finally {
      setProxySaving(false);
    }
  };

  const handleCopyInstructions = async () => {
    if (!detail?.instructions) return;
    try {
      await CopyTextToClipboard(detail.instructions);
      addLog(t("onlinefix_instructions_copied", lang), "success");
    } catch (err) {
      addLog(String(err), "error");
    }
  };

  const downloadingLabel = useMemo(() => {
    if (!progress) return t("onlinefix_download", lang);
    if (progress.fileName) {
      return t("onlinefix_downloading", lang).replace("{file}", progress.fileName);
    }
    return `${t("onlinefix_download", lang)} ${Math.round(progress.percent)}%`;
  }, [progress, lang]);

  return (
    <div className="flex flex-col gap-5">
      {/* Search card */}
      <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
        <p className="text-xs text-muted-foreground mb-3 leading-relaxed">{t("onlinefix_desc", lang)}</p>
        <div className="flex items-center gap-2 mb-3">
          <div className="relative flex-1">
            <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && handleSearch()}
              placeholder={t("onlinefix_search_placeholder", lang)}
              disabled={searching || downloading}
              className="w-full h-9 pl-9 pr-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground disabled:opacity-50"
            />
          </div>
          <button
            type="button"
            onClick={handleSearch}
            disabled={searching || downloading || !query.trim()}
            className="flex items-center gap-1.5 h-9 px-4 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
          >
            {searching ? (
              <ArrowClockwise20Regular className="size-4 animate-spin" />
            ) : (
              <Search20Regular className="size-4" />
            )}
            {t("onlinefix_search", lang)}
          </button>
        </div>

        {/* Proxy */}
        <div className="flex items-center gap-2">
          <label className="text-xs text-muted-foreground whitespace-nowrap">{t("onlinefix_proxy", lang)}</label>
          <input
            type="text"
            value={proxy}
            onChange={(e) => setProxy(e.target.value)}
            placeholder={t("onlinefix_proxy_placeholder", lang)}
            className="flex-1 h-8 px-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-xs text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground"
          />
          <button
            type="button"
            onClick={handleSaveProxy}
            disabled={proxySaving}
            className="h-8 px-3 rounded-lg text-xs font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
          >
            {t("onlinefix_save_proxy", lang)}
          </button>
        </div>
        <p className="text-[11px] text-muted-foreground mt-2">{t("onlinefix_proxy_hint", lang)}</p>
      </div>

      {/* Search results */}
      {!detail && (
        <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
          <div className="flex items-center justify-between mb-3">
            <h2 className="text-sm font-medium text-foreground">{t("onlinefix_search", lang)}</h2>
            {searching && <span className="text-xs text-muted-foreground">{t("onlinefix_searching", lang)}</span>}
          </div>
          <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] min-h-[140px] max-h-[360px] overflow-y-auto custom-scrollbar p-1">
            {results.length === 0 ? (
              <div className="flex items-center justify-center h-[140px] text-sm text-muted-foreground">
                {searching ? (
                  <span className="flex items-center gap-2">
                    <ArrowClockwise20Regular className="size-4 animate-spin" />
                    {t("onlinefix_searching", lang)}
                  </span>
                ) : (
                  t("onlinefix_no_results", lang)
                )}
              </div>
            ) : (
              results.map((item, idx) => (
                <button
                  key={`${item.url}-${idx}`}
                  type="button"
                  onClick={() => handleOpenDetail(item)}
                  disabled={detailLoading}
                  className="w-full text-left px-3 py-2 rounded-md text-sm text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors disabled:opacity-60"
                >
                  <div className="font-medium truncate">{item.title}</div>
                  <div className="text-xs text-muted-foreground truncate">
                    {[item.version_text, item.source, item.updated_text].filter(Boolean).join(" · ")}
                  </div>
                </button>
              ))
            )}
          </div>
        </div>
      )}

      {/* Detail */}
      {detail && (
        <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col gap-4">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <h2 className="text-base font-semibold text-foreground break-words">{detail.title}</h2>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground mt-1">
                {detail.version_text && (
                  <span>
                    {t("onlinefix_version", lang)}: {detail.version_text}
                  </span>
                )}
                {detail.source && (
                  <span>
                    {t("onlinefix_source", lang)}: {detail.source}
                  </span>
                )}
                {detail.updated_text && (
                  <span>
                    {t("onlinefix_updated", lang)}: {detail.updated_text}
                  </span>
                )}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setDetail(null)}
              disabled={downloading}
              className="flex items-center gap-1.5 h-8 px-2.5 rounded-lg text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors disabled:opacity-50"
            >
              <ArrowLeft20Regular className="size-4" />
              {t("onlinefix_back", lang)}
            </button>
          </div>

          <div className="flex items-center gap-2 text-[11px] text-amber-600 dark:text-amber-400">
            <Info20Regular className="size-4 shrink-0" />
            <span>{t("onlinefix_password_note", lang)}</span>
          </div>

          {/* Files */}
          <div>
            <div className="flex items-center justify-between mb-2">
              <h3 className="text-sm font-medium text-foreground">{t("onlinefix_files", lang)}</h3>
              <span className="text-xs text-muted-foreground">
                {t("onlinefix_file_count", lang).replace("{count}", String(detail.files?.length || 0))}
              </span>
            </div>
            <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] max-h-[180px] overflow-y-auto custom-scrollbar p-1">
              {(detail.files?.length || 0) === 0 ? (
                <div className="flex items-center justify-center h-[64px] text-sm text-muted-foreground">
                  {t("onlinefix_no_files", lang)}
                </div>
              ) : (
                detail.files!.map((file, idx) => (
                  <div
                    key={`${file.url}-${idx}`}
                    className="flex items-center gap-3 px-3 py-1.5 rounded-md text-sm text-foreground"
                  >
                    <span className="truncate flex-1">{file.name}</span>
                    <span className="text-xs text-muted-foreground whitespace-nowrap">
                      {file.size_text || file.date_text}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>

          {/* Instructions */}
          <div>
            <div className="flex items-center justify-between mb-2">
              <h3 className="text-sm font-medium text-foreground">{t("onlinefix_instructions", lang)}</h3>
              <button
                type="button"
                onClick={handleCopyInstructions}
                disabled={!detail.instructions}
                className="text-xs font-medium text-primary hover:underline disabled:opacity-50"
              >
                {t("copy", lang)}
              </button>
            </div>
            <pre className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] p-3 max-h-[240px] overflow-y-auto custom-scrollbar text-xs text-foreground whitespace-pre-wrap break-words font-sans">
              {detail.instructions || t("onlinefix_no_files", lang)}
            </pre>
          </div>

          {/* Download actions */}
          <div className="flex flex-col gap-2">
            {downloading && (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between text-xs text-muted-foreground">
                  <span className="truncate">{downloadingLabel}</span>
                  <span className="whitespace-nowrap">
                    {progress ? `${Math.round(progress.percent)}%` : ""}
                    {progress && progress.fileCount > 0
                      ? ` (${progress.fileIndex}/${progress.fileCount})`
                      : ""}
                  </span>
                </div>
                <div className="h-1.5 rounded-full bg-black/10 dark:bg-white/10 overflow-hidden">
                  <div
                    className="h-full bg-primary transition-all duration-150"
                    style={{ width: `${progress?.percent ?? 0}%` }}
                  />
                </div>
              </div>
            )}
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={handleDownload}
                disabled={downloading || (detail.files?.length || 0) === 0}
                className="flex items-center justify-center gap-2 h-9 px-4 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
              >
                <ArrowDownload20Regular className={cn("size-4", downloading && "animate-pulse")} />
                {t("onlinefix_download", lang)}
              </button>
              {downloading && (
                <button
                  type="button"
                  onClick={handleCancel}
                  className="flex items-center gap-1.5 h-9 px-3 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
                >
                  <Dismiss20Regular className="size-4" />
                  {t("onlinefix_cancel_download", lang)}
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Log */}
      <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-medium text-foreground">{t("onlinefix_log", lang)}</h2>
          <button
            type="button"
            onClick={() => setLogs([])}
            className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
          >
            <Dismiss20Regular className="size-3.5" />
            {t("clear", lang)}
          </button>
        </div>
        <div
          ref={logRef}
          className="min-h-[120px] max-h-[220px] overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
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
    </div>
  );
}
