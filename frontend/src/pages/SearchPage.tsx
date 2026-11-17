import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import {
  SearchGames,
  UnlockGameAsync,
  GetUnlockerStatus,
  CancelUnlockTask,
  OpenUnlockLogWindow,
  GetRunningUnlockTasks,
  GetUnlockTask,
  GetFeaturedGames,
  CopyTextToClipboard,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { UnlockTask } from "../../bindings/FluentInstallWails/internal/app/models";
import { Browser, Events } from "@wailsio/runtime";
import {
  Search20Regular,
  ArrowClockwise20Regular,
  CloudArrowDown20Filled,
  Globe20Regular,
  Dismiss20Regular,
} from "@fluentui/react-icons";
import WinUISelect from "@/components/settings/WinUISelect";
import CoverImage from "@/components/CoverImage";
import FluentCheckbox from "@/components/FluentCheckbox";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { useLocation, useSearchParams } from "react-router-dom";

const SEARCH_ADD_DLC_KEY = "search_add_dlc";
const SEARCH_PATCH_KEY_KEY = "search_patch_key";

interface SearchResult {
  appid: string;
  name: string;
  header_image: string;
}

const TASK_STATUS = {
  PENDING: "pending",
  RUNNING: "running",
  COMPLETED: "completed",
  FAILED: "failed",
  CANCELLED: "cancelled",
} as const;

const isTerminal = (status: string) =>
  status === TASK_STATUS.COMPLETED ||
  status === TASK_STATUS.FAILED ||
  status === TASK_STATUS.CANCELLED;

export default function SearchPage() {
  const { language: lang } = useConfig();
  const location = useLocation();
  const SOURCE_OPTIONS = [
    { value: "auto", label: t("auto_detect", lang) },
    { value: "sudama", label: "Sudama" },
    { value: "cysaw", label: "Cysaw" },
    { value: "gmrc", label: "GMRC" },
    { value: "github:Auiowu/ManifestAutoUpdate", label: "GitHub: Auiowu/ManifestAutoUpdate" },
    { value: "github:zhouchentao666/ManifestHubFork", label: "GitHub: zhouchentao666/ManifestHubFork" },
    { value: "github:satisl/MAU", label: "GitHub: satisl/MAU" },
    { value: "github:SteamAutoCracks/ManifestHub", label: "GitHub: SteamAutoCracks/ManifestHub" },
  ];
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<SearchResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [source, setSource] = useState("auto");
  const [addDLC, setAddDLC] = useState(() => {
    const saved = localStorage.getItem(SEARCH_ADD_DLC_KEY);
    return saved === "true";
  });
  const [patchKey, setPatchKey] = useState(() => {
    const saved = localStorage.getItem(SEARCH_PATCH_KEY_KEY);
    return saved === "true";
  });
  const [tasks, setTasks] = useState<Record<string, UnlockTask>>({});
  const [toast, setToast] = useState<{ message: string; type: "success" | "error" | "info" } | null>(null);
  const [status, setStatus] = useState<{ steam_path: string; unlocker_type: string; force_unlocker: string } | null>(null);
  
  // Featured games recommendations
  const [featuredGames, setFeaturedGames] = useState<SearchResult[]>([]);
  const [featuredLoading, setFeaturedLoading] = useState(false);
  const [featuredFailed, setFeaturedFailed] = useState(false);
  const featuredRequestedRef = useRef(false);
  const featuredSeqRef = useRef(0);

  useEffect(() => {
    GetUnlockerStatus().then(setStatus).catch(() => setStatus(null));
  }, []);

  // Load the recommendation list once. A backend/network hiccup must never leave
  // the page spinning forever, so the request is also capped by a client timeout.
  const loadFeaturedGames = async () => {
    const seq = ++featuredSeqRef.current;
    setFeaturedLoading(true);
    setFeaturedFailed(false);
    try {
      const games = await Promise.race([
        GetFeaturedGames(),
        new Promise<null>((resolve) => setTimeout(() => resolve(null), 20000)),
      ]);
      if (seq !== featuredSeqRef.current) return;
      setFeaturedGames(games || []);
      setFeaturedFailed(!games || games.length === 0);
    } catch (err) {
      if (seq !== featuredSeqRef.current) return;
      console.error("Failed to load featured games:", err);
      setFeaturedGames([]);
      setFeaturedFailed(true);
    } finally {
      if (seq === featuredSeqRef.current) {
        setFeaturedLoading(false);
      }
    }
  };

  useEffect(() => {
    if (featuredRequestedRef.current) return;
    featuredRequestedRef.current = true;
    loadFeaturedGames();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Restore any in-progress imports and keep the task map in sync.
  useEffect(() => {
    GetRunningUnlockTasks()
      .then((list) => {
        const items = (list || []).filter((x): x is UnlockTask => x != null);
        const map: Record<string, UnlockTask> = {};
        items.forEach((tk) => (map[tk.appid] = tk));
        setTasks(map);
      })
      .catch(() => {});

    const off = Events.On("unlock-update", (event) => {
      const tk = event.data as UnlockTask;
      if (!tk) return;
      if (isTerminal(tk.status)) {
        setTasks((prev) => {
          const next = { ...prev };
          delete next[tk.appid];
          return next;
        });
        if (tk.status === TASK_STATUS.COMPLETED) {
          setToast({ message: `${tk.game_name || tk.appid} ${t("import_completed", lang)}`, type: "success" });
        } else if (tk.status === TASK_STATUS.CANCELLED) {
          setToast({ message: `${tk.game_name || tk.appid} ${t("cancelled", lang)}`, type: "info" });
        } else {
          setToast({ message: `${tk.game_name || tk.appid} ${t("unlock_failed", lang)}: ${tk.message}`, type: "error" });
        }
      } else {
        setTasks((prev) => ({ ...prev, [tk.appid]: tk }));
      }
    });
    return () => off();
  }, [lang]);

  // Fallback reconciliation: poll the Go backend so a game card can never stay
  // stuck on "入库中" if an unlock-update event is ever missed.
  const tasksRef = useRef(tasks);
  useEffect(() => {
    tasksRef.current = tasks;
  }, [tasks]);

  const toastedRef = useRef<Record<string, boolean>>({});
  useEffect(() => {
    const id = setInterval(async () => {
      const current = tasksRef.current;
      const appids = Object.keys(current);
      if (appids.length === 0) return;
      for (const appid of appids) {
        try {
          const tk = await GetUnlockTask(appid);
          if (tk == null || isTerminal(tk.status)) {
            setTasks((prev) => {
              if (!prev[appid]) return prev;
              const next = { ...prev };
              delete next[appid];
              return next;
            });
            if (tk && isTerminal(tk.status) && !toastedRef.current[appid]) {
              toastedRef.current[appid] = true;
              if (tk.status === TASK_STATUS.COMPLETED) {
                setToast({ message: `${tk.game_name || appid} ${t("import_completed", lang)}`, type: "success" });
              } else if (tk.status === TASK_STATUS.CANCELLED) {
                setToast({ message: `${tk.game_name || appid} ${t("cancelled", lang)}`, type: "info" });
              } else {
                setToast({ message: `${tk.game_name || appid} ${t("unlock_failed", lang)}: ${tk.message}`, type: "error" });
              }
            }
          }
        } catch {
          // transient error; the next tick will retry
        }
      }
    }, 2000);
    return () => clearInterval(id);
  }, [lang]);

  useEffect(() => {
    if (!toast) return;
    const id = setTimeout(() => setToast(null), 3500);
    return () => clearTimeout(id);
  }, [toast]);

  const doSearch = async (override?: string) => {
    const q = (override ?? query).trim();
    if (!q) {
      // Clear search results to show featured games
      setResults([]);
      return;
    }
    setLoading(true);
    setResults([]);
    try {
      const data = await SearchGames(q);
      setResults(data || []);
    } catch (err) {
      console.error("搜索失败:", err);
    } finally {
      setLoading(false);
    }
  };

  // When an AppID / Steam link is dropped onto the app, the query is passed via
  // the "q" search param (e.g. /search?q=480). Search it immediately.
  const [searchParams] = useSearchParams();
  const dropQuery = searchParams.get("q");
  useEffect(() => {
    if (dropQuery) {
      setQuery(dropQuery);
      doSearch(dropQuery);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dropQuery, location.key]);

  useEffect(() => {
    localStorage.setItem(SEARCH_ADD_DLC_KEY, String(addDLC));
  }, [addDLC]);

  useEffect(() => {
    localStorage.setItem(SEARCH_PATCH_KEY_KEY, String(patchKey));
  }, [patchKey]);

  const startUnlock = async (result: SearchResult) => {
    try {
      const appid = await UnlockGameAsync({
        appid: result.appid,
        name: result.name,
        source,
        add_all_dlc: addDLC,
        patch_depot_key: patchKey,
      });
      if (!appid) {
        setToast({ message: t("unlock_request_failed", lang), type: "error" });
        return;
      }
      // The backend opens a dedicated OS log window for this import.
      setTasks((prev) => ({
        ...prev,
        [appid]: {
          id: appid,
          appid,
          game_name: result.name,
          status: TASK_STATUS.RUNNING,
          message: "",
          logs: [],
          start_time: new Date().toISOString(),
          end_time: "",
        },
      }));
      setToast({ message: `${result.name} ${t("import_started", lang)}`, type: "info" });
    } catch (err) {
      setToast({ message: t("unlock_request_failed", lang), type: "error" });
    }
  };

  const cancelTask = (appid: string) => {
    CancelUnlockTask(appid).catch(() => {});
  };

  const viewLog = (appid: string) => {
    OpenUnlockLogWindow(appid).catch(() => {});
  };

  const copyAppId = async (appid: string) => {
    try {
      const ok = await CopyTextToClipboard(appid);
      if (!ok) {
        await navigator.clipboard.writeText(appid);
      }
      setToast({ message: `${t("appid", lang)} ${appid} ${t("copied", lang)}`, type: "success" });
    } catch {
      setToast({ message: t("copy_failed", lang), type: "error" });
    }
  };

  const copyGameName = async (name: string) => {
    try {
      const ok = await CopyTextToClipboard(name);
      if (!ok) {
        await navigator.clipboard.writeText(name);
      }
      setToast({ message: t("name_copied", lang), type: "success" });
    } catch {
      setToast({ message: t("copy_failed", lang), type: "error" });
    }
  };

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">{t("search_title", lang)}</h1>
        {status && (
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            <span>Steam: {status.steam_path || t("steam_path_not_found", lang)}</span>
            <span>
              {t("unlocker", lang)}: {status.force_unlocker || status.unlocker_type || t("none_detected", lang)}
              {status.force_unlocker && <span className="ml-1 opacity-70">({t("forced", lang)})</span>}
            </span>
          </div>
        )}
      </div>

      {/* Search bar */}
      <div className="flex items-center gap-3">
        <div className="relative flex-1 max-w-md">
          <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
          <input
            type="text"
            placeholder={t("search_game_or_appid", lang)}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && doSearch()}
            className="w-full h-10 pl-9 pr-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none placeholder:text-muted-foreground"
          />
        </div>
        <button
          onClick={() => doSearch()}
          disabled={loading}
          className="flex items-center gap-1.5 px-4 h-10 rounded-md bg-primary text-primary-foreground text-sm hover:bg-primary/90 transition-colors disabled:opacity-50"
        >
          {loading ? (
            <ArrowClockwise20Regular className="size-4 animate-spin" />
          ) : (
            <Search20Regular className="size-4" />
          )}
          {t("trainer_search_button", lang)}
        </button>
      </div>

      {/* Options */}
      <div className="flex flex-wrap items-center gap-4">
        <div className="flex items-center gap-2">
          <span className="text-sm text-muted-foreground">{t("manifest_source", lang)}</span>
          <WinUISelect
            value={source}
            options={SOURCE_OPTIONS}
            onChange={(v) => setSource(v)}
            className="min-w-[140px]"
          />
        </div>

        <FluentCheckbox
          checked={addDLC}
          onChange={setAddDLC}
          label={t("add_all_dlc", lang)}
        />

        <FluentCheckbox
          checked={patchKey}
          onChange={setPatchKey}
          label={t("patch_depot_key", lang)}
        />
      </div>

      {/* Results */}
      {loading ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          <ArrowClockwise20Regular className="size-5 animate-spin mr-2" />
          {t("resource_searching", lang)}
        </div>
      ) : results.length === 0 && query.trim() === "" ? (
        // Show featured games when no search query
        <div className="flex-1 flex flex-col gap-4 overflow-hidden">
          <div className="flex items-center justify-between">
            <h2 className="text-lg font-semibold">{t("recommended_games", lang)}</h2>
            {featuredLoading && (
              <div className="flex items-center gap-2 text-sm text-muted-foreground">
                <ArrowClockwise20Regular className="size-4 animate-spin" />
                {t("loading_recommendations", lang)}
              </div>
            )}
          </div>
          {featuredGames.length > 0 ? (
            <div className="flex-1 overflow-y-auto custom-scrollbar">
              <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4">
                {featuredGames.map((game) => {
                  const task = tasks[game.appid];
                  return (
                    <div
                      key={game.appid}
                      className="flex flex-col p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                    >
                      <CoverImage
                        appid={game.appid}
                        preferredSrc={game.header_image}
                        className="w-full aspect-[460/215]"
                      />
                      <div className="mt-3 flex flex-col gap-1 flex-1">
                        <p
                          className="text-sm font-medium line-clamp-2 min-h-[2.5rem] cursor-pointer hover:text-primary transition-colors select-none"
                          title={t("click_to_copy_name", lang)}
                          onClick={() => copyGameName(game.name)}
                        >
                          {game.name}
                        </p>
                        <p
                          className="text-[11px] text-muted-foreground cursor-pointer hover:text-primary transition-colors select-none"
                          title={t("click_to_copy_appid", lang)}
                          onClick={() => copyAppId(game.appid)}
                        >
                          {t("appid", lang)}: {game.appid}
                        </p>
                      </div>
                      <div className="mt-3 flex items-center gap-2">
                        {task ? (
                          <>
                            <button
                              onClick={() => viewLog(game.appid)}
                              className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors"
                            >
                              {t("view_log", lang)}
                            </button>
                            <button
                              onClick={() => cancelTask(game.appid)}
                              className="flex items-center justify-center h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors text-xs"
                            >
                              {t("import_cancel", lang)}
                            </button>
                          </>
                        ) : (
                          <button
                            onClick={() => startUnlock(game)}
                            className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors"
                          >
                            <CloudArrowDown20Filled className="size-4" />
                            {t("add_to_library", lang)}
                          </button>
                        )}
                        <button
                          onClick={() => Browser.OpenURL(`https://store.steampowered.com/app/${game.appid}`)}
                          className="flex items-center justify-center h-8 w-8 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                          title={t("view_store_page", lang)}
                        >
                          <Globe20Regular className="size-4" />
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          ) : featuredLoading ? null : featuredFailed ? (
            <div className="flex-1 flex flex-col items-center justify-center gap-3 text-muted-foreground">
              <span>{t("recommendations_failed", lang)}</span>
              <button
                onClick={loadFeaturedGames}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
              >
                <ArrowClockwise20Regular className="size-4" />
                {t("refresh", lang)}
              </button>
            </div>
          ) : null}
        </div>
      ) : results.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          {t("start_search", lang)}
        </div>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4 overflow-y-auto custom-scrollbar">
          {results.map((game) => {
            const task = tasks[game.appid];
            return (
              <div
                key={game.appid}
                className="flex flex-col p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
              >
                <CoverImage
                  appid={game.appid}
                  preferredSrc={game.header_image}
                  className="w-full aspect-[460/215]"
                />
                <div className="mt-3 flex flex-col gap-1 flex-1">
                  <p
                    className="text-sm font-medium line-clamp-2 min-h-[2.5rem] cursor-pointer hover:text-primary transition-colors select-none"
                    title={t("click_to_copy_name", lang)}
                    onClick={() => copyGameName(game.name)}
                  >
                    {game.name}
                  </p>
                  <p
                    className="text-[11px] text-muted-foreground cursor-pointer hover:text-primary transition-colors select-none"
                    title={t("click_to_copy_appid", lang)}
                    onClick={() => copyAppId(game.appid)}
                  >
                    {t("appid", lang)}: {game.appid}
                  </p>
                </div>
                <div className="mt-3 flex items-center gap-2">
                  {task ? (
                    <>
                      <button
                        onClick={() => viewLog(game.appid)}
                        className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors"
                      >
                        {t("view_log", lang)}
                      </button>
                      <button
                        onClick={() => cancelTask(game.appid)}
                        className="flex items-center justify-center h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors text-xs"
                      >
                        {t("import_cancel", lang)}
                      </button>
                    </>
                  ) : (
                    <button
                      onClick={() => startUnlock(game)}
                      className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors"
                    >
                      <CloudArrowDown20Filled className="size-4" />
                      {t("add_to_library", lang)}
                    </button>
                  )}
                  <button
                    onClick={() => Browser.OpenURL(`https://store.steampowered.com/app/${game.appid}`)}
                    className="flex items-center justify-center h-8 w-8 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                    title={t("view_store_page", lang)}
                  >
                    <Globe20Regular className="size-4" />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* Toast */}
      {toast &&
        createPortal(
          <div className="fixed top-4 left-1/2 -translate-x-1/2 z-[10000]">
            <div
              className={cn(
                "flex items-center gap-3 px-4 py-3 rounded-lg shadow-xl backdrop-blur-xl border",
                toast.type === "success"
                  ? "bg-emerald-500/90 border-emerald-400/30 text-white"
                  : toast.type === "info"
                  ? "bg-neutral-700/90 border-white/20 text-white"
                  : "bg-red-500/90 border-red-400/30 text-white"
              )}
            >
              <span className="text-sm">{toast.message}</span>
              <button onClick={() => setToast(null)}>
                <Dismiss20Regular className="size-4" />
              </button>
            </div>
          </div>,
          document.body
        )}
    </div>
  );
}