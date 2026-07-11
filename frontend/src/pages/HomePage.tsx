import { useMemo, useState } from "react";
import { cn } from "@/lib/utils";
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
  ArrowClockwise20Regular,
  Globe20Regular,
} from "@fluentui/react-icons";
import GameContextMenu from "@/components/GameContextMenu";
import GameDetailModal from "@/components/GameDetailModal";
import { ViewToggle } from "@/components/ViewToggle";
import { CustomSelect } from "@/components/CustomSelect";
import { GameListView } from "@/components/GameListView";
import { useGames } from "@/hooks/useGames";
import { useGameDetail } from "@/hooks/useGameDetail";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { Game, getKernelLabel } from "./homeTypes";

export default function HomePage() {
  const { language: lang } = useConfig();
  const {
    games,
    loading,
    unlockerType,
    coverMap,
    query,
    setQuery,
    sortMode,
    setSortMode,
    viewMode,
    setViewMode,
    refreshGames,
    fetchMissingNames,
  } = useGames();

  const { detailGame, setDetailGame, detailData, detailLoading } = useGameDetail();

  const [contextMenu, setContextMenu] = useState<{
    visible: boolean;
    x: number;
    y: number;
    game: Game | null;
  }>({ visible: false, x: 0, y: 0, game: null });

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

  const getCoverUrl = (appid: string) =>
    coverMap[appid] ||
    `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`;

  const handleGameContextMenu = (e: React.MouseEvent, game: Game) => {
    e.preventDefault();
    setContextMenu({ visible: true, x: e.clientX, y: e.clientY, game });
  };

  const closeContextMenu = () => {
    setContextMenu((prev) => ({ ...prev, visible: false }));
  };

  return (
    <div className="p-8 flex flex-col gap-6 h-full">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          <h1 className="text-xl font-semibold">{t("installed_games_title", lang)}</h1>
          <span className="text-xs text-muted-foreground">
            {t("current_kernel", lang)}: {getKernelLabel(unlockerType, lang)}
          </span>
          <span className="text-xs text-muted-foreground">
            {t("games_total", lang).replace("{total}", String(stats.total))} | {t("steamtools_count", lang).replace("{count}", String(stats.st))} | {t("opensteamtools_count", lang).replace("{count}", String(stats.ost))} | {t("greenluma_count", lang).replace("{count}", String(stats.gl))}
          </span>
        </div>
        <button
          onClick={refreshGames}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <ArrowSync20Regular className={cn("size-4", loading && "animate-spin")} />
          {t("refresh", lang)}
        </button>
      </div>

      {/* Toolbar */}
      <div className="flex items-center gap-3">
        <div className="relative flex-1 max-w-md">
          <Search20Regular className="absolute left-3 top-1/2 -translate-y-1/2 size-4 text-muted-foreground" />
          <input
            type="text"
            placeholder={t("search_game_or_appid", lang)}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            className="w-full h-9 pl-9 pr-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none placeholder:text-muted-foreground"
          />
        </div>

        <div className="flex items-center gap-1.5 ml-auto">
          <span className="text-xs text-muted-foreground">{t("view", lang)}</span>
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

        <CustomSelect
          value={sortMode}
          onChange={setSortMode}
          options={[
            { value: "default", label: t("default_sort", lang) },
            { value: "az", label: t("az_sort", lang) },
            { value: "za", label: t("za_sort", lang) },
          ]}
          icon={<ArrowSort20Regular className="size-4 text-muted-foreground" />}
        />

        <button
          onClick={fetchMissingNames}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors disabled:opacity-50"
        >
          <Globe20Regular className="size-4" />
          {t("get_names", lang)}
        </button>
      </div>

      {/* Game list */}
      {loading ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          <ArrowClockwise20Regular className="size-5 animate-spin mr-2" />
          {t("loading", lang)}
        </div>
      ) : filteredGames.length === 0 ? (
        <div className="flex-1 flex items-center justify-center text-muted-foreground">
          {t("no_games", lang)}
        </div>
      ) : (
        <GameListView
          games={filteredGames}
          viewMode={viewMode}
          coverMap={coverMap}
          onContextMenu={handleGameContextMenu}
        />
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
          onToggled={refreshGames}
        />
      )}

      <GameDetailModal
        game={detailGame}
        data={detailData}
        loading={detailLoading}
        unlockerType={unlockerType}
        coverMap={coverMap}
        onClose={() => setDetailGame(null)}
      />
    </div>
  );
}