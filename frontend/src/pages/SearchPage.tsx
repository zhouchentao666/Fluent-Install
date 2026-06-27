import { useEffect, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import {
  SearchGames,
  UnlockGame,
  GetUnlockerStatus,
  CancelUnlock,
} from "../../wailsjs/go/main/App";
import { BrowserOpenURL, EventsOn } from "../../wailsjs/runtime/runtime";
import {
  Search20Regular,
  ArrowClockwise20Regular,
  CloudArrowDown20Filled,
  Globe20Regular,
  Dismiss20Regular,
} from "@fluentui/react-icons";
import WinUISelect from "@/components/settings/WinUISelect";

interface SearchResult {
  appid: string;
  name: string;
  header_image: string;
}

const SOURCE_OPTIONS = [
  { value: "auto", label: "自动选择" },
  { value: "sudama", label: "Sudama" },
  { value: "cysaw", label: "Cysaw" },
  { value: "gmrc", label: "GMRC" },
  { value: "github:Auiowu/ManifestAutoUpdate", label: "GitHub: Auiowu/ManifestAutoUpdate" },
  { value: "github:zhouchentao666/ManifestHubFork", label: "GitHub: zhouchentao666/ManifestHubFork" },
  { value: "github:satisl/MAU", label: "GitHub: satisl/MAU" },
  { value: "github:SteamAutoCracks/ManifestHub", label: "GitHub: SteamAutoCracks/ManifestHub" },
];

function CoverImage({
  appid,
  className,
}: {
  appid: string;
  className?: string;
}) {
  const urls = useMemo(
    () => [
      `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
      `https://cdn.cloudflare.steamstatic.com/steam/apps/${appid}/header.jpg`,
      `https://steamcdn-a.akamaihd.net/steam/apps/${appid}/header.jpg`,
    ],
    [appid]
  );
  const [index, setIndex] = useState(0);
  const [failed, setFailed] = useState(false);

  if (failed) {
    return (
      <div
        className={cn(
          "flex items-center justify-center rounded bg-black/5 dark:bg-white/5 text-xs text-muted-foreground",
          className
        )}
      >
        暂无封面
      </div>
    );
  }

  return (
    <img
      src={urls[index]}
      alt=""
      className={cn("object-cover rounded bg-black/5", className)}
      loading="lazy"
      onError={() => {
        const next = index + 1;
        if (next < urls.length) {
          setIndex(next);
        } else {
          setFailed(true);
        }
      }}
    />
  );
}

export default function SearchPage() {
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<SearchResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [source, setSource] = useState("auto");
  const [autoUpdate, setAutoUpdate] = useState(true);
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
    const off = EventsOn("unlock-log", (msg: string) => {
      setLogs((prev) => [...prev, msg]);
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
    if (progress.show) {
      const original = document.body.style.overflow;
      document.body.style.overflow = "hidden";
      return () => {
        document.body.style.overflow = original;
      };
    }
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
    setProgress({ show: true, text: `正在入库 ${result.name}...` });
    try {
      const res = await UnlockGame({
        appid: result.appid,
        name: result.name,
        source,
        use_auto_update: autoUpdate,
        add_all_dlc: addDLC,
        patch_depot_key: patchKey,
      });
      if (cancelledRef.current) {
        setProgress({ show: false, text: "" });
        return;
      }
      setProgress({ show: false, text: "" });
      setToast({
        message: res.success ? res.message : `入库失败: ${res.message}`,
        type: res.success ? "success" : "error",
      });
    } catch (err) {
      if (cancelledRef.current) {
        setProgress({ show: false, text: "" });
        return;
      }
      setProgress({ show: false, text: "" });
      setToast({ message: "入库请求异常", type: "error" });
    }
  };

  const cancelUnlock = () => {
    cancelledRef.current = true;
    CancelUnlock();
    setProgress({ show: false, text: "" });
    setToast({ message: "已取消入库", type: "error" });
  };

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      {/* Header */}
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">搜索入库</h1>
        {status && (
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            <span>Steam: {status.steam_path || "未找到"}</span>
            <span>
              内核: {status.force_unlocker || status.unlocker_type || "未检测"}
              {status.force_unlocker && <span className="ml-1 opacity-70">(强制)</span>}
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
            placeholder="输入游戏名称或 AppID"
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
          搜索
        </button>
      </div>

      {/* Options */}
      <div className="flex flex-wrap items-center gap-4">
        <div className="flex items-center gap-2">
          <span className="text-sm text-muted-foreground">清单源</span>
          <WinUISelect
            value={source}
            options={SOURCE_OPTIONS}
            onChange={(v) => setSource(v)}
            className="min-w-[140px]"
          />
        </div>

        <label className="flex items-center gap-2 text-sm cursor-pointer">
          <input
            type="checkbox"
            checked={autoUpdate}
            onChange={(e) => setAutoUpdate(e.target.checked)}
            className="rounded border-white/30 bg-white/40 dark:bg-black/40"
          />
          自动更新模式
        </label>

        <label className="flex items-center gap-2 text-sm cursor-pointer">
          <input
            type="checkbox"
            checked={addDLC}
            onChange={(e) => setAddDLC(e.target.checked)}
            className="rounded border-white/30 bg-white/40 dark:bg-black/40"
          />
          添加免费 DLC
        </label>

        <label className="flex items-center gap-2 text-sm cursor-pointer">
          <input
            type="checkbox"
            checked={patchKey}
            onChange={(e) => setPatchKey(e.target.checked)}
            className="rounded border-white/30 bg-white/40 dark:bg-black/40"
          />
          修补 DepotKey
        </label>
      </div>

      {/* Results */}
      {loading ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          <ArrowClockwise20Regular className="size-5 animate-spin mr-2" />
          搜索中...
        </div>
      ) : results.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          输入关键词开始搜索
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
                <p className="text-[11px] text-muted-foreground">AppID: {game.appid}</p>
              </div>
              <div className="mt-3 flex items-center gap-2">
                <button
                  onClick={() => unlock(game)}
                  disabled={progress.show}
                  className="flex-1 flex items-center justify-center gap-1.5 h-8 rounded-md bg-primary text-primary-foreground text-xs hover:bg-primary/90 transition-colors disabled:opacity-50"
                >
                  <CloudArrowDown20Filled className="size-4" />
                  入库
                </button>
                <button
                  onClick={() => BrowserOpenURL(`https://store.steampowered.com/app/${game.appid}`)}
                  className="flex items-center justify-center h-8 w-8 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                  title="查看商店页面"
                >
                  <Globe20Regular className="size-4" />
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {/* Progress overlay */}
      {progress.show && (
        <div className="fixed inset-0 z-[9999] flex items-center justify-center bg-black/20 backdrop-blur-sm p-6">
          <div className="flex flex-col w-full max-w-lg max-h-[70vh] rounded-xl bg-white/80 dark:bg-black/80 backdrop-blur-xl border border-white/30 dark:border-white/10 shadow-xl overflow-hidden">
            <div className="flex items-center gap-3 px-5 py-4 border-b border-white/20 dark:border-white/10">
              <ArrowClockwise20Regular className="size-5 animate-spin text-primary" />
              <span className="text-sm font-medium">{progress.text}</span>
            </div>
            <div className="flex-1 min-h-0 p-4 overflow-y-auto custom-scrollbar bg-black/5 dark:bg-white/5">
              <pre
                ref={logRef}
                className="text-xs font-mono whitespace-pre-wrap break-words text-foreground/80"
              >
                {logs.join("\n")}
              </pre>
            </div>
            <div className="flex items-center justify-end gap-3 px-5 py-3 border-t border-white/20 dark:border-white/10">
              <button
                onClick={cancelUnlock}
                className="px-4 h-8 rounded-md text-sm bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors"
              >
                取消
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Toast */}
      {toast && (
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
        </div>
      )}
    </div>
  );
}
