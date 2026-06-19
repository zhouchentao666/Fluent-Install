import { useState, useMemo, useEffect } from "react";
import { cn } from "@/lib/utils";
import {
  GetInstalledGames,
  RefreshInstalledGames,
  FetchGameName,
  GetGameCoverBase64,
} from "../../wailsjs/go/main/App";
import { EventsOn } from "../../wailsjs/runtime/runtime";
import {
  Search20Regular,
  ArrowSync20Regular,
  Grid20Filled,
  Grid20Regular,
  TextBulletList20Filled,
  TextBulletList20Regular,
  Table20Filled,
  Table20Regular,
  ArrowSort20Regular,
  MoreHorizontal20Regular,
  ArrowClockwise20Regular,
  Globe20Regular,
  Dismiss20Regular,
} from "@fluentui/react-icons";
import GameContextMenu from "@/components/GameContextMenu";

type ViewMode = "grid" | "list" | "table";
type SortMode = "default" | "az" | "za";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
}

const SOURCE_LABEL: Record<string, string> = {
  st: "SteamTools",
  ost: "OpenSteamTools",
  gl: "GreenLuma",
};

const MODE_LABEL: Record<string, string> = {
  auto: "自动更新",
  fixed: "固定版本",
};

const MODE_COLOR: Record<string, string> = {
  auto: "text-emerald-600",
  fixed: "text-amber-600",
};

function getRemoteCoverUrl(appid: string) {
  return `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`;
}

function getKernelLabel(unlockerType: string) {
  const map: Record<string, string> = {
    steamtools: "SteamTools",
    opensteamtools: "OpenSteamTools",
    greenluma: "GreenLuma",
    none: "未检测到",
  };
  if (unlockerType.startsWith("conflict:")) {
    const parts = unlockerType.split(":");
    const conflicts = parts[1]?.split("+").map((c) => {
      const conflictMap: Record<string, string> = {
        st: "SteamTools",
        ost: "OpenSteamTools",
        gl: "GreenLuma",
      };
      return conflictMap[c] || c;
    }) || [];
    return `冲突 (${conflicts.join(" + ")})`;
  }
  return map[unlockerType] || "未检测到";
}

export default function HomePage() {
  const [games, setGames] = useState<Game[]>([]);
  const [loading, setLoading] = useState(true);
  const [unlockerType, setUnlockerType] = useState("steamtools");
  const [query, setQuery] = useState("");
  const [viewMode, setViewMode] = useState<ViewMode>("grid");
  const [sortMode, setSortMode] = useState<SortMode>("default");
  const [coverMap, setCoverMap] = useState<Record<string, string>>({});
  const [contextMenu, setContextMenu] = useState<{
    visible: boolean;
    x: number;
    y: number;
    game: Game | null;
  }>({ visible: false, x: 0, y: 0, game: null });
  const [detailGame, setDetailGame] = useState<Game | null>(null);

  const loadGames = async (currentSort: SortMode = sortMode) => {
    setLoading(true);
    try {
      const result = await GetInstalledGames(currentSort);
      setGames(result.games);
      setUnlockerType(result.unlocker_type);
      updateCoverMap(result.games);
    } catch (err) {
      console.error("Failed to load games:", err);
    } finally {
      setLoading(false);
    }
  };

  const refreshGames = async () => {
    setLoading(true);
    try {
      const result = await RefreshInstalledGames(sortMode);
      setGames(result.games);
      setUnlockerType(result.unlocker_type);
      updateCoverMap(result.games);
    } catch (err) {
      console.error("Failed to refresh games:", err);
    } finally {
      setLoading(false);
    }
  };

  const updateCoverMap = async (gameList: Game[]) => {
    const next: Record<string, string> = {};
    await Promise.all(
      gameList.map(async (g) => {
        const dataUrl = await GetGameCoverBase64(g.appid);
        if (dataUrl) {
          next[g.appid] = dataUrl;
        }
      })
    );
    setCoverMap((prev) => ({ ...prev, ...next }));
  };

  const fetchMissingNames = async () => {
    const missing = games.filter((g) => g.game_name.startsWith("AppID "));
    if (missing.length === 0) return;

    setLoading(true);
    try {
      const updated = [...games];
      for (const game of missing) {
        const name = await FetchGameName(game.appid, "schinese");
        if (name && !name.startsWith("AppID ")) {
          const idx = updated.findIndex((g) => g.appid === game.appid);
          if (idx !== -1) {
            updated[idx] = { ...updated[idx], game_name: name };
          }
        }
      }
      setGames(updated);
    } catch (err) {
      console.error("Failed to fetch game names:", err);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadGames();

    const unsubName = EventsOn("game:name:updated", (data: { appid: string; name: string }) => {
      setGames((prev) =>
        prev.map((g) => (g.appid === data.appid ? { ...g, game_name: data.name } : g))
      );
    });

    const unsubCover = EventsOn("game:cover:updated", async (data: { appid: string; coverPath: string }) => {
      const dataUrl = await GetGameCoverBase64(data.appid);
      if (dataUrl) {
        setCoverMap((prev) => ({
          ...prev,
          [data.appid]: dataUrl,
        }));
      }
    });

    return () => {
      unsubName();
      unsubCover();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    loadGames(sortMode);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sortMode]);

  const filteredGames = useMemo(() => {
    if (!query.trim()) return games;
    const q = query.toLowerCase();
    return games.filter(
      (g) =>
        g.game_name.toLowerCase().includes(q) || g.appid.includes(q)
    );
  }, [games, query]);

  const stats = useMemo(() => {
    const st = games.filter((g) => g.source_type === "st").length;
    const ost = games.filter((g) => g.source_type === "ost").length;
    const gl = games.filter((g) => g.source_type === "gl").length;
    return { total: games.length, st, ost, gl };
  }, [games]);

  const getCoverUrl = (appid: string) => coverMap[appid] || getRemoteCoverUrl(appid);

  const handleGameContextMenu = (e: React.MouseEvent, game: Game) => {
    e.preventDefault();
    setContextMenu({ visible: true, x: e.clientX, y: e.clientY, game });
  };

  const closeContextMenu = () => {
    setContextMenu((prev) => ({ ...prev, visible: false }));
  };

  useEffect(() => {
    if (!detailGame) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setDetailGame(null);
    };
    document.addEventListener("keydown", handleKey);
    return () => document.removeEventListener("keydown", handleKey);
  }, [detailGame]);

  const GameCover = ({
    appid,
    className,
  }: {
    appid: string;
    className?: string;
  }) => {
    const remoteUrls = useMemo(
      () => [
        `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
        `https://cdn.cloudflare.steamstatic.com/steam/apps/${appid}/header.jpg`,
        `https://steamcdn-a.akamaihd.net/steam/apps/${appid}/header.jpg`,
      ],
      [appid]
    );
    const [src, setSrc] = useState(getCoverUrl(appid));
    const [urlIndex, setUrlIndex] = useState(0);
    const [failed, setFailed] = useState(false);

    useEffect(() => {
      setSrc(getCoverUrl(appid));
      setUrlIndex(0);
      setFailed(false);
    }, [appid, coverMap]);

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
        src={src}
        alt=""
        className={cn("object-cover rounded bg-black/5", className)}
        loading="lazy"
        onError={() => {
          const next = urlIndex + 1;
          if (next < remoteUrls.length) {
            setUrlIndex(next);
            setSrc(remoteUrls[next]);
          } else {
            setFailed(true);
          }
        }}
      />
    );
  };

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          <h1 className="text-xl font-semibold">已入库的游戏</h1>
          <span className="text-xs text-muted-foreground">
            当前内核: {getKernelLabel(unlockerType)}
          </span>
          <span className="text-xs text-muted-foreground">
            共 {stats.total} 个游戏 | SteamTools: {stats.st} | OpenSteamTools: {stats.ost} | GreenLuma: {stats.gl}
          </span>
        </div>
        <button
          onClick={refreshGames}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={cn("size-4", loading && "animate-spin")} />
          刷新
        </button>
      </div>

      {/* Toolbar */}
      <div className="flex items-center gap-3">
        <div className="relative flex-1 max-w-md">
          <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
          <input
            type="text"
            placeholder="搜索游戏名称或 AppID"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="w-full h-9 pl-9 pr-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none placeholder:text-muted-foreground"
          />
        </div>

        <div className="flex items-center gap-1.5 ml-auto">
          <span className="text-xs text-muted-foreground">视图</span>
          <div className="flex items-center bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 rounded-md p-0.5">
            <ViewToggle
              active={viewMode === "list"}
              onClick={() => setViewMode("list")}
              icon={<TextBulletList20Regular className="size-4" />}
              activeIcon={<TextBulletList20Filled className="size-4" />}
            />
            <ViewToggle
              active={viewMode === "grid"}
              onClick={() => setViewMode("grid")}
              icon={<Grid20Regular className="size-4" />}
              activeIcon={<Grid20Filled className="size-4" />}
            />
            <ViewToggle
              active={viewMode === "table"}
              onClick={() => setViewMode("table")}
              icon={<Table20Regular className="size-4" />}
              activeIcon={<Table20Filled className="size-4" />}
            />
          </div>
        </div>

        <div className="flex items-center gap-1.5">
          <ArrowSort20Regular className="size-4 text-muted-foreground" />
          <select
            value={sortMode}
            onChange={(e) => setSortMode(e.target.value as SortMode)}
            className="h-9 px-2 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none"
          >
            <option value="default">默认</option>
            <option value="az">A-Z</option>
            <option value="za">Z-A</option>
          </select>
        </div>

        <button
          onClick={fetchMissingNames}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <Globe20Regular className="size-4" />
          获取名称
        </button>
      </div>

      {/* Game list */}
      {loading ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          <ArrowClockwise20Regular className="size-5 animate-spin mr-2" />
          加载中...
        </div>
      ) : filteredGames.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          暂无游戏
        </div>
      ) : viewMode === "table" ? (
        <div className="bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 rounded-lg overflow-hidden backdrop-blur-md">
          <table className="w-full text-sm">
            <thead className="bg-black/5 dark:bg-white/5 text-left">
              <tr>
                <th className="px-4 py-2 font-medium">游戏名称</th>
                <th className="px-4 py-2 font-medium">AppID</th>
                <th className="px-4 py-2 font-medium">来源</th>
                <th className="px-4 py-2 font-medium">模式</th>
              </tr>
            </thead>
            <tbody>
              {filteredGames.map((game) => (
                <tr
                  key={game.appid}
                  className="border-t border-black/5 hover:bg-black/5 cursor-context-menu"
                  onContextMenu={(e) => handleGameContextMenu(e, game)}
                >
                  <td className="px-4 py-2.5 flex items-center gap-3">
                    <GameCover appid={game.appid} className="w-16 h-8" />
                    <span className="font-medium truncate">{game.game_name}</span>
                  </td>
                  <td className="px-4 py-2.5 text-muted-foreground">{game.appid}</td>
                  <td className="px-4 py-2.5 text-muted-foreground">{SOURCE_LABEL[game.source_type]}</td>
                  <td className="px-4 py-2.5">
                    <span className={cn("text-xs", MODE_COLOR[game.mode])}>{MODE_LABEL[game.mode]}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : viewMode === "list" ? (
        <div className="flex flex-col gap-2">
          {filteredGames.map((game) => (
            <div
              key={game.appid}
              className="flex items-center gap-4 p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors cursor-context-menu"
              onContextMenu={(e) => handleGameContextMenu(e, game)}
            >
              <GameCover appid={game.appid} className="w-[120px] h-[56px]" />
              <div className="flex flex-col gap-0.5 min-w-0 flex-1">
                <span className="font-medium truncate">{game.game_name}</span>
                <span className="text-xs text-muted-foreground">
                  AppID: {game.appid} | {SOURCE_LABEL[game.source_type]}
                </span>
                {game.source_type !== "gl" && (
                  <span className={cn("text-xs", MODE_COLOR[game.mode])}>{MODE_LABEL[game.mode]}</span>
                )}
              </div>
              <button className="p-1.5 rounded hover:bg-black/5 text-foreground/60">
                <MoreHorizontal20Regular className="size-5" />
              </button>
            </div>
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4">
          {filteredGames.map((game) => (
            <div
              key={game.appid}
              className="flex flex-col items-center p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors cursor-context-menu"
              onContextMenu={(e) => handleGameContextMenu(e, game)}
            >
              <GameCover appid={game.appid} className="w-full aspect-[460/215]" />
              <div className="mt-3 text-center w-full">
                <p className="text-sm font-medium line-clamp-2 min-h-[2.5rem]">{game.game_name}</p>
                <p className="text-[11px] text-muted-foreground mt-1">
                  AppID: {game.appid} | {SOURCE_LABEL[game.source_type]}
                </p>
                {game.source_type !== "gl" && (
                  <p className={cn("text-[11px] mt-0.5", MODE_COLOR[game.mode])}>{MODE_LABEL[game.mode]}</p>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      {contextMenu.visible && contextMenu.game && (
        <GameContextMenu
          game={contextMenu.game}
          coverUrl={getCoverUrl(contextMenu.game.appid)}
          x={contextMenu.x}
          y={contextMenu.y}
          onClose={closeContextMenu}
          onViewDetails={() => setDetailGame(contextMenu.game)}
          onRemoved={refreshGames}
        />
      )}

      {detailGame && (
        <div
          className="fixed inset-0 z-[9999] flex items-center justify-center bg-black/30 backdrop-blur-sm p-6"
          onClick={() => setDetailGame(null)}
        >
          <div
            className={cn(
              "relative max-w-md w-full rounded-2xl overflow-hidden",
              "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
              "border border-white/30 dark:border-white/10 shadow-2xl"
            )}
            onClick={(e) => e.stopPropagation()}
          >
            <button
              type="button"
              onClick={() => setDetailGame(null)}
              className="absolute top-3 right-3 p-1.5 rounded-full hover:bg-black/5 dark:hover:bg-white/10 z-10"
            >
              <Dismiss20Regular className="size-5" />
            </button>

            <GameCover
              appid={detailGame.appid}
              className="w-full aspect-[460/215] rounded-none"
            />

            <div className="p-6 flex flex-col gap-4">
              <h2 className="text-lg font-semibold">{detailGame.game_name}</h2>
              <div className="grid grid-cols-[80px_1fr] gap-y-2 text-sm">
                <span className="text-muted-foreground">AppID</span>
                <span>{detailGame.appid}</span>
                <span className="text-muted-foreground">来源</span>
                <span>{SOURCE_LABEL[detailGame.source_type]}</span>
                {detailGame.source_type !== "gl" && (
                  <>
                    <span className="text-muted-foreground">模式</span>
                    <span className={MODE_COLOR[detailGame.mode]}>{MODE_LABEL[detailGame.mode]}</span>
                  </>
                )}
                <span className="text-muted-foreground">当前内核</span>
                <span>{getKernelLabel(unlockerType)}</span>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

function ViewToggle({
  active,
  onClick,
  icon,
  activeIcon,
}: {
  active: boolean;
  onClick: () => void;
  icon: React.ReactNode;
  activeIcon: React.ReactNode;
}) {
  return (
    <button
      onClick={onClick}
      className={cn(
        "p-1.5 rounded transition-colors",
        active ? "bg-white/60 text-foreground" : "text-foreground/50 hover:text-foreground/80"
      )}
    >
      {active ? activeIcon : icon}
    </button>
  );
}
