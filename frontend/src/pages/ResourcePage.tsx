import { useEffect, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import { Events } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t, type Language } from "@/i18n";
import {
  SearchTrainers,
  DownloadTrainer,
  ListInstalledTrainers,
  LaunchTrainer,
  DeleteTrainer,
  OpenTrainerFolder,
  LoadResourceJSON,
  DownloadResource,
} from "../../bindings/FluentInstallWails/internal/app/app";
import type { Trainer, InstalledTrainer, ResourceItem, ResourceData } from "../../bindings/FluentInstallWails/internal/app/models";
import {
  Search20Regular,
  ArrowSync20Regular,
  Folder20Regular,
  Delete20Regular,
  Play20Regular,
  ArrowDownload20Regular,
  ArrowClockwise20Regular,
} from "@fluentui/react-icons";

type CategoryKey = "trainer" | "all" | "crack" | "tools" | "other";

interface LogLine {
  time: string;
  message: string;
}

const CATEGORY_KEYS: CategoryKey[] = ["trainer", "all", "crack", "tools", "other"];

const CATEGORY_MAP: Record<Exclude<CategoryKey, "all" | "trainer">, keyof ResourceData["resources"]> = {
  crack: "crack_patches",
  tools: "tools",
  other: "other_resources",
};

function categoryLabel(key: CategoryKey, lang: Language) {
  switch (key) {
    case "trainer":
      return t("category_trainer", lang);
    case "all":
      return t("category_all", lang);
    case "crack":
      return t("category_crack", lang);
    case "tools":
      return t("category_tools", lang);
    case "other":
      return t("category_other", lang);
  }
}

function sourceLabel(source: string, lang: Language) {
  if (source === "main") return t("source_main", lang);
  if (source === "archive") return t("source_archive", lang);
  return source;
}

export default function ResourcePage() {
  const { language: lang } = useConfig();
  const [category, setCategory] = useState<CategoryKey>("trainer");
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResults, setSearchResults] = useState<Trainer[]>([]);
  const [searchLoading, setSearchLoading] = useState(false);
  const [selectedTrainer, setSelectedTrainer] = useState<Trainer | null>(null);
  const [installed, setInstalled] = useState<InstalledTrainer[]>([]);
  const [selectedInstalled, setSelectedInstalled] = useState<InstalledTrainer | null>(null);

  const [resourceData, setResourceData] = useState<ResourceData | null>(null);
  const [resourceLoading, setResourceLoading] = useState(false);
  const [resourceQuery, setResourceQuery] = useState("");

  const [logs, setLogs] = useState<LogLine[]>([]);
  const [progress, setProgress] = useState<{ downloaded: number; total: number } | null>(null);
  const logRef = useRef<HTMLDivElement>(null);

  const addLog = (message: string) => {
    const now = new Date();
    const time = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}:${String(now.getSeconds()).padStart(2, "0")}`;
    setLogs((prev) => [...prev, { time, message }]);
  };

  const clearLogs = () => setLogs([]);

  const loadInstalled = async () => {
    try {
      const list = (await ListInstalledTrainers()) as InstalledTrainer[];
      setInstalled(list || []);
    } catch (err) {
      addLog(`${t("trainer_installed", lang)} ${t("load_failed", lang)}: ${String(err)}`);
    }
  };

  useEffect(() => {
    loadInstalled();
  }, []);

  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  useEffect(() => {
    const offTrainerLog = Events.On("trainer:download:log", (event) => {
      addLog(String(event.data));
    });
    const offTrainerProgress = Events.On("trainer:download:progress", (event) => {
      const data = event.data as { downloaded: number; total: number };
      setProgress(data);
    });
    const offResourceLog = Events.On("resource:download:log", (event) => {
      addLog(String(event.data));
    });
    const offResourceProgress = Events.On("resource:download:progress", (event) => {
      const data = event.data as { downloaded: number; total: number };
      setProgress(data);
    });
    return () => {
      offTrainerLog();
      offTrainerProgress();
      offResourceLog();
      offResourceProgress();
    };
  }, []);

  useEffect(() => {
    if (category === "trainer") return;
    if (!resourceData) {
      refreshResourceData(false);
    }
  }, [category]);

  const refreshResourceData = async (force: boolean) => {
    setResourceLoading(true);
    addLog(force ? t("resource_refresh", lang) : t("resource_loading", lang));
    try {
      const data = (await LoadResourceJSON(force)) as ResourceData;
      setResourceData(data);
      addLog(t("resource_loaded", lang));
    } catch (err) {
      addLog(`${t("resource_load_failed", lang)}: ${String(err)}`);
    } finally {
      setResourceLoading(false);
    }
  };

  const handleSearch = async () => {
    const q = searchQuery.trim();
    if (!q) {
      setSearchResults([]);
      setSelectedTrainer(null);
      return;
    }
    setSearchLoading(true);
    setSearchResults([]);
    setSelectedTrainer(null);
    try {
      const results = (await SearchTrainers(q)) as Trainer[];
      setSearchResults(results || []);
      if (!results || results.length === 0) {
        addLog(t("resource_no_results", lang));
      }
    } catch (err) {
      addLog(`${t("search_failed", lang)}: ${String(err)}`);
    } finally {
      setSearchLoading(false);
    }
  };

  const handleDownloadTrainer = async () => {
    if (!selectedTrainer) return;
    setProgress({ downloaded: 0, total: 0 });
    addLog(`${t("download", lang)}: ${selectedTrainer.trainer_name || selectedTrainer.game_name}`);
    try {
      const res = (await DownloadTrainer(selectedTrainer)) as { success: boolean; message: string };
      addLog(res.message);
      if (res.success) {
        await loadInstalled();
      }
    } catch (err) {
      addLog(`${t("download_failed", lang)}: ${String(err)}`);
    } finally {
      setProgress(null);
    }
  };

  const handleLaunch = async () => {
    if (!selectedInstalled || !selectedInstalled.exe) return;
    try {
      const ok = await LaunchTrainer(selectedInstalled.exe);
      addLog(ok ? `${t("launch", lang)}: ${selectedInstalled.name}` : t("launch_failed", lang));
    } catch (err) {
      addLog(`${t("launch_failed", lang)}: ${String(err)}`);
    }
  };

  const handleDelete = async () => {
    if (!selectedInstalled) return;
    try {
      const ok = await DeleteTrainer(selectedInstalled.path);
      addLog(ok ? `${t("delete", lang)}: ${selectedInstalled.name}` : t("delete_failed", lang));
      if (ok) {
        setSelectedInstalled(null);
        await loadInstalled();
      }
    } catch (err) {
      addLog(`${t("delete_failed", lang)}: ${String(err)}`);
    }
  };

  const handleDownloadResource = async (item: ResourceItem) => {
    setProgress({ downloaded: 0, total: 0 });
    try {
      const res = (await DownloadResource(item)) as { success: boolean; message: string; path: string };
      addLog(res.message);
      if (res.path) {
        addLog(`${t("resource_path", lang)}: ${res.path}`);
      }
    } catch (err) {
      addLog(`${t("download_failed", lang)}: ${String(err)}`);
    } finally {
      setProgress(null);
    }
  };

  const filteredResources = useMemo(() => {
    if (!resourceData) return [];
    let list: ResourceItem[] = [];
    if (category === "all") {
      list = [
        ...(resourceData.resources.trainers || []),
        ...(resourceData.resources.crack_patches || []),
        ...(resourceData.resources.tools || []),
        ...(resourceData.resources.other_resources || []),
      ];
    } else {
      const key = CATEGORY_MAP[category as Exclude<CategoryKey, "all" | "trainer">];
      list = resourceData.resources[key] || [];
    }
    const q = resourceQuery.trim().toLowerCase();
    if (!q) return list;
    return list.filter((item) => {
      const text = `${item.name} ${item.version} ${item.tags?.join(" ")}`.toLowerCase();
      return text.includes(q);
    });
  }, [resourceData, category, resourceQuery]);

  const progressPct = useMemo(() => {
    if (!progress || progress.total <= 0) return 0;
    return Math.min(100, Math.round((progress.downloaded / progress.total) * 100));
  }, [progress]);

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-5 overflow-y-auto custom-scrollbar">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold text-foreground">{t("resource_title", lang)}</h1>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => refreshResourceData(true)}
            disabled={resourceLoading}
            className="flex items-center justify-center w-8 h-8 rounded-lg text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors disabled:opacity-50"
            title={t("resource_refresh", lang)}
          >
            <ArrowSync20Regular className={cn("size-5", resourceLoading && "animate-spin")} />
          </button>
          <button
            type="button"
            onClick={() => OpenTrainerFolder()}
            className="flex items-center justify-center w-8 h-8 rounded-lg text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
            title={t("resource_open_folder", lang)}
          >
            <Folder20Regular className="size-5" />
          </button>
        </div>
      </div>

      {/* Segmented tabs */}
      <div className="flex items-center gap-1 p-1 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 w-fit">
        {CATEGORY_KEYS.map((key) => (
          <button
            key={key}
            type="button"
            onClick={() => setCategory(key)}
            className={cn(
              "px-4 h-8 rounded-md text-sm font-medium transition-all",
              category === key
                ? "bg-white dark:bg-white/10 text-foreground shadow-sm border border-white/30 dark:border-white/10"
                : "text-muted-foreground hover:text-foreground hover:bg-black/[0.03] dark:hover:bg-white/[0.03]"
            )}
          >
            {categoryLabel(key, lang)}
          </button>
        ))}
      </div>

      {/* Trainer page */}
      {category === "trainer" && (
        <div className="flex flex-col gap-5">
          {/* Search card */}
          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-3">{t("trainer_search", lang)}</h2>
            <div className="flex items-center gap-2 mb-3">
              <div className="relative flex-1">
                <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
                <input
                  type="text"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  onKeyDown={(e) => e.key === "Enter" && handleSearch()}
                  placeholder={t("trainer_search_placeholder", lang)}
                  className="w-full h-9 pl-9 pr-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground"
                />
              </div>
              <button
                type="button"
                onClick={handleSearch}
                disabled={searchLoading}
                className="flex items-center gap-1.5 h-9 px-4 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
              >
                {searchLoading ? (
                  <ArrowClockwise20Regular className="size-4 animate-spin" />
                ) : (
                  <Search20Regular className="size-4" />
                )}
                {t("trainer_search_button", lang)}
              </button>
            </div>

            <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] h-36 overflow-hidden flex flex-col">
              {searchResults.length === 0 ? (
                <div className="flex-1 flex items-center justify-center text-sm text-muted-foreground">
                  {searchLoading ? t("resource_searching", lang) : t("resource_no_results", lang)}
                </div>
              ) : (
                <div className="flex-1 overflow-y-auto custom-scrollbar p-1">
                  {searchResults.map((tItem, idx) => (
                    <button
                      key={idx}
                      type="button"
                      onClick={() => setSelectedTrainer(tItem)}
                      className={cn(
                        "w-full text-left px-3 py-2 rounded-md text-sm transition-colors",
                        selectedTrainer === tItem
                          ? "bg-primary/10 text-primary"
                          : "text-foreground hover:bg-black/5 dark:hover:bg-white/5"
                      )}
                    >
                      <div className="font-medium truncate">{tItem.trainer_name || tItem.game_name}</div>
                      <div className="text-xs text-muted-foreground truncate">
                        {tItem.game_name} · {tItem.author} · {sourceLabel(tItem.source, lang)}
                      </div>
                    </button>
                  ))}
                </div>
              )}
            </div>

            <div className="flex items-center justify-end mt-3">
              <button
                type="button"
                onClick={handleDownloadTrainer}
                disabled={!selectedTrainer}
                className="flex items-center gap-1.5 h-9 px-4 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
              >
                <ArrowDownload20Regular className="size-4" />
                {t("trainer_download_selected", lang)}
              </button>
            </div>
          </div>

          {/* Installed card */}
          <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm">
            <h2 className="text-sm font-medium text-foreground mb-3">{t("trainer_installed", lang)}</h2>
            <div className="rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.03] h-36 overflow-hidden flex flex-col">
              {installed.length === 0 ? (
                <div className="flex-1 flex items-center justify-center text-sm text-muted-foreground">
                  {t("trainer_installed", lang)} {t("empty", lang)}
                </div>
              ) : (
                <div className="flex-1 overflow-y-auto custom-scrollbar p-1">
                  {installed.map((item, idx) => (
                    <button
                      key={idx}
                      type="button"
                      onClick={() => setSelectedInstalled(item)}
                      className={cn(
                        "w-full text-left px-3 py-2 rounded-md text-sm transition-colors",
                        selectedInstalled === item
                          ? "bg-primary/10 text-primary"
                          : "text-foreground hover:bg-black/5 dark:hover:bg-white/5"
                      )}
                    >
                      <div className="font-medium truncate">{item.name}</div>
                      <div className="text-xs text-muted-foreground truncate">
                        {item.version || t("resource_unknown_version", lang)} ·{" "}
                        {item.exe ? t("resource_executable", lang) : t("resource_no_executable", lang)}
                      </div>
                    </button>
                  ))}
                </div>
              )}
            </div>
            <div className="flex items-center justify-end mt-3 gap-2">
              <button
                type="button"
                onClick={handleDelete}
                disabled={!selectedInstalled}
                className="flex items-center gap-1.5 h-9 px-4 rounded-lg text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
              >
                <Delete20Regular className="size-4" />
                {t("trainer_delete", lang)}
              </button>
              <button
                type="button"
                onClick={handleLaunch}
                disabled={!selectedInstalled || !selectedInstalled.exe}
                className="flex items-center gap-1.5 h-9 px-4 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
              >
                <Play20Regular className="size-4" />
                {t("trainer_launch", lang)}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Resource pages */}
      {category !== "trainer" && (
        <div className="flex-1 min-h-0 rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
          <div className="relative mb-4">
            <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
            <input
              type="text"
              value={resourceQuery}
              onChange={(e) => setResourceQuery(e.target.value)}
              placeholder={`${t("search_placeholder", lang)}${categoryLabel(category, lang)}...`}
              className="w-full max-w-md h-9 pl-9 pr-3 rounded-lg bg-black/[0.02] dark:bg-white/[0.02] border border-white/30 dark:border-white/10 text-sm text-foreground outline-none focus:border-primary/40 transition-colors placeholder:text-muted-foreground"
            />
          </div>

          {resourceLoading ? (
            <div className="flex-1 flex items-center justify-center text-muted-foreground">
              <ArrowClockwise20Regular className="size-5 animate-spin mr-2" />
              {t("resource_loading", lang)}
            </div>
          ) : filteredResources.length === 0 ? (
            <div className="flex-1 flex items-center justify-center text-muted-foreground">
              {t("resource_empty", lang)}
            </div>
          ) : (
            <div className="flex-1 overflow-y-auto custom-scrollbar -mx-2 px-2">
              <div className="grid grid-cols-1 xl:grid-cols-2 gap-3">
                {filteredResources.map((item, idx) => (
                  <div
                    key={idx}
                    className="flex items-center justify-between gap-4 p-3 rounded-lg border border-white/30 dark:border-white/10 bg-black/[0.02] dark:bg-white/[0.02] hover:bg-black/[0.03] dark:hover:bg-white/[0.03] transition-colors"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="text-sm font-medium text-foreground truncate">
                        {item.name}
                        {item.version && (
                          <span className="ml-2 text-xs text-muted-foreground">[{item.version}]</span>
                        )}
                      </div>
                      <div className="flex items-center gap-2 mt-1">
                        {item.size && (
                          <span className="text-xs text-muted-foreground">{item.size}</span>
                        )}
                        {item.tags?.map((tag, tidx) => (
                          <span
                            key={tidx}
                            className="text-[10px] px-1.5 py-0.5 rounded bg-primary/10 text-primary"
                          >
                            {tag}
                          </span>
                        ))}
                      </div>
                    </div>
                    <button
                      type="button"
                      onClick={() => handleDownloadResource(item)}
                      disabled={!!progress}
                      className="flex items-center gap-1.5 h-8 px-3 rounded-lg text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50 shrink-0"
                    >
                      <ArrowDownload20Regular className="size-4" />
                      {t("download", lang)}
                    </button>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      {/* Progress bar */}
      {progress !== null && (
        <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-4 shadow-sm">
          <div className="flex items-center justify-between text-xs mb-2">
            <span className="text-muted-foreground">
              {progress.total > 0
                ? `${(progress.downloaded / 1024 / 1024).toFixed(1)} MB / ${(progress.total / 1024 / 1024).toFixed(1)} MB`
                : t("resource_downloading", lang)}
            </span>
            <span className="text-foreground font-medium">{progressPct}%</span>
          </div>
          <div className="h-2 w-full rounded-full bg-black/5 dark:bg-white/10 overflow-hidden">
            <div
              className="h-full rounded-full bg-primary transition-all duration-200"
              style={{ width: `${progressPct}%` }}
            />
          </div>
        </div>
      )}

      {/* Log card */}
      <div className="rounded-xl border border-white/30 dark:border-white/10 bg-white/40 dark:bg-black/40 p-5 shadow-sm flex flex-col">
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-sm font-medium text-foreground">{t("resource_download_log", lang)}</h2>
          <button
            type="button"
            onClick={clearLogs}
            className="flex items-center gap-1.5 h-7 px-2 rounded-md text-xs font-medium text-muted-foreground hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5 transition-colors"
          >
            <Delete20Regular className="size-3.5" />
            {t("clear", lang)}
          </button>
        </div>
        <div
          ref={logRef}
          className="h-36 overflow-y-auto rounded-lg bg-black/[0.03] dark:bg-white/[0.03] p-3 font-mono text-xs leading-relaxed custom-scrollbar"
        >
          {logs.length === 0 ? (
            <span className="text-muted-foreground">{t("resource_waiting", lang)}</span>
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