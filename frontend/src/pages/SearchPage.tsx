import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import {
  SearchGames,
  UnlockGame,
  GetUnlockerStatus,
  CancelUnlock,
} from "../../bindings/FluentInstallWails/app";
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
import UnlockProgressDialog from "@/components/UnlockProgressDialog";
import FluentCheckbox from "@/components/FluentCheckbox";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";

interface SearchResult {
  appid: string;
  name: string;
  header_image: string;
}

export default function SearchPage() {
  const { language: lang } = useConfig();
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
  const [addDLC, setAddDLC] = useState(false);
  const [patchKey, setPatchKey] = useState(false);
  const [progress, setProgress] = useState<{ show: boolean; text: string }>({
    show: false,
    text: "",
  });
  const [logs, setLogs] = useState<string[]>([]);
  const [toast, setToast] = useState<{ message: string; type: "success" | "error" } | null>(null);
  const [status, setStatus] = useState<{ steam_path: string; unlocker_type: string; force_unlocker: string } | null>(null);
  const logRef = useRef<HTMLPreElement>(null);
  const cancelledRef = useRef(false);

  useEffect(() => {
    GetUnlockerStatus().then(setStatus).catch(() => setStatus(null));
  }, []);

  // 只在入库弹窗打开时监听实时日志
  useEffect(() => {
    if (!progress.show) {
      setLogs([]);
      return;
    }
    const off = Events.On("unlock-log", (event) => {
      setLogs((prev) => [...prev, event.data as string]);
    });
    return () => off();
  }, [progress.show]);

  // 日志自动滚到最底部
  useEffect(() => {
    if (logRef.current) {
      logRef.current.scrollTop = logRef.current.scrollHeight;
    }
  }, [logs]);

  // 弹窗打开时禁止底层页面滚动
  useEffect(() => {
    if (!progress.show) return;
    const main = document.querySelector("main");
    const original = main ? main.style.overflow : "";
    if (main) {
      main.style.overflow = "hidden";
    }
    return () => {
      if (main) {
        main.style.overflow = original;
      }
    };
  }, [progress.show]);

  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(null), 3000);
    return () => clearTimeout(t);
  }, [toast]);

  const doSearch = async () => {
    const q = query.trim();
    if (!q) return;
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

  const unlock = async (result: SearchResult) => {
    cancelledRef.current = false;
    setLogs([]);
    setProgress({ show: true, text: t("unlocking", lang).replace("{name}", result.name) });
    try {
      const res = await UnlockGame({
        appid: result.appid,
        name: result.name,
        source,
        add_all_dlc: addDLC,
        patch_depot_key: patchKey,
      });
      if (cancelledRef.current) {
        setProgress({ show: false, text: "" });
        return;
      }
      setProgress({ show: false, text: "" });
      setToast({
        message: res.success ? res.message : `${t("unlock_failed", lang)}: ${res.message}`,
        type: res.success ? "success" : "error",
      });
    } catch (err) {
      if (cancelledRef.current) {
        setProgress({ show: false, text: "" });
        return;
      }
      setProgress({ show: false, text: "" });
      setToast({ message: t("unlock_request_failed", lang), type: "error" });
    }
  };

  const cancelUnlock = () => {
    cancelledRef.current = true;
    CancelUnlock();
    setProgress({ show: false, text: "" });
    setToast({ message: t("cancelled", lang), type: "error" });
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
          onClick={doSearch}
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
      ) : results.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          {t("start_search", lang)}
        </div>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4 overflow-y-auto custom-scrollbar">
          {results.map((game) => (
            <div
              key={game.appid}
              className="flex flex-col p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
            >
              <CoverImage appid={game.appid} className="w-full aspect-[460/215]" />
              <div className="mt-3 flex flex-col gap-1 flex-1">
                <p className="text-sm font-medium line-clamp-2 min-h-[2.5rem]">{game.name}</p>
                <p className="text-[11px] text-muted-foreground">{t("appid", lang)}: {game.appid}</p>
              </div>
              <div className="mt-3 flex items-center gap-2">
                <button
                  onClick={() => unlock(game)}
                  disabled={progress.show}
                  className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors disabled:opacity-50"
                >
                  <CloudArrowDown20Filled className="size-4" />
                  {t("add_to_library", lang)}
                </button>
                <button
                  onClick={() => Browser.OpenURL(`https://store.steampowered.com/app/${game.appid}`)}
                  className="flex items-center justify-center h-8 w-8 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                  title={t("view_store_page", lang)}
                >
                  <Globe20Regular className="size-4" />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Progress overlay */}
      <UnlockProgressDialog
        visible={progress.show}
        text={progress.text}
        logs={logs}
        logRef={logRef}
        onCancel={cancelUnlock}
      />

      {/* Toast */}
      {toast &&
        createPortal(
          <div className="fixed top-4 left-1/2 -translate-x-1/2 z-[10000]">
            <div
              className={cn(
                "flex items-center gap-3 px-4 py-3 rounded-lg shadow-xl backdrop-blur-xl border",
                toast.type === "success"
                  ? "bg-emerald-500/90 border-emerald-400/30 text-white"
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
