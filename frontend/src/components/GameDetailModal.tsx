import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import { Dismiss20Regular } from "@fluentui/react-icons";
import GameCover from "./GameCover";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
}

interface GameDetailsData {
  appid: string;
  name: string;
  description: string;
  header_image: string;
  developers: string[];
  publishers: string[];
  genres: string[];
  release_date: string;
  short_description: string;
  is_free: boolean;
  platforms: { windows: boolean; mac: boolean; linux: boolean };
  price_overview: { final_formatted: string };
  metacritic: { score: number };
  categories: { description: string }[];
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

interface GameDetailModalProps {
  game: Game | null;
  data: GameDetailsData | null;
  loading: boolean;
  unlockerType: string;
  coverMap: Record<string, string>;
  onClose: () => void;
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

export default function GameDetailModal({
  game,
  data,
  loading,
  unlockerType,
  coverMap,
  onClose,
}: GameDetailModalProps) {
  if (!game) return null;

  return createPortal(
    <div
      className="fixed inset-0 z-[9999] flex items-center justify-center bg-black/30 backdrop-blur-sm p-6"
      onClick={onClose}
    >
      <div
        className={cn(
          "relative max-w-lg w-full max-h-[85vh] rounded-2xl overflow-hidden flex flex-col",
          "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
          "border border-white/30 dark:border-white/10 shadow-2xl"
        )}
        onClick={(e) => e.stopPropagation()}
      >
        <button
          type="button"
          onClick={onClose}
          className="absolute top-3 right-3 p-1.5 rounded-full hover:bg-black/5 dark:hover:bg-white/10 z-10"
        >
          <Dismiss20Regular className="size-5" />
        </button>

        <GameCover
          appid={game.appid}
          coverMap={coverMap}
          className="w-full aspect-[460/215] rounded-none shrink-0"
        />

        <div className="p-6 flex flex-col gap-4 overflow-y-auto no-scrollbar">
          <h2 className="text-lg font-semibold">
            {data?.name || game.game_name}
          </h2>

          {loading && (
            <div className="text-sm text-muted-foreground">加载详情中...</div>
          )}

          {data?.short_description && (
            <p className="text-sm text-muted-foreground leading-relaxed">
              {data.short_description}
            </p>
          )}

          <div className="grid grid-cols-[80px_1fr] gap-y-2 text-sm">
            <span className="text-muted-foreground">AppID</span>
            <span>{game.appid}</span>
            <span className="text-muted-foreground">来源</span>
            <span>{SOURCE_LABEL[game.source_type]}</span>
            {game.source_type !== "gl" && (
              <>
                <span className="text-muted-foreground">模式</span>
                <span className={MODE_COLOR[game.mode]}>{MODE_LABEL[game.mode]}</span>
              </>
            )}
            <span className="text-muted-foreground">当前内核</span>
            <span>{getKernelLabel(unlockerType)}</span>

            {data && (
              <>
                {data.release_date && (
                  <>
                    <span className="text-muted-foreground">发售日期</span>
                    <span>{data.release_date}</span>
                  </>
                )}
                {data.developers.length > 0 && (
                  <>
                    <span className="text-muted-foreground">开发商</span>
                    <span>{data.developers.join(", ")}</span>
                  </>
                )}
                {data.publishers.length > 0 && (
                  <>
                    <span className="text-muted-foreground">发行商</span>
                    <span>{data.publishers.join(", ")}</span>
                  </>
                )}
                {data.genres.length > 0 && (
                  <>
                    <span className="text-muted-foreground">类型</span>
                    <span>{data.genres.join(", ")}</span>
                  </>
                )}
                {data.categories.length > 0 && (
                  <>
                    <span className="text-muted-foreground">标签</span>
                    <span>{data.categories.slice(0, 6).map((c) => c.description).join(", ")}</span>
                  </>
                )}
                <>
                  <span className="text-muted-foreground">价格</span>
                  <span>{data.is_free ? "免费" : data.price_overview?.final_formatted || "-"}</span>
                </>
                {data.metacritic?.score > 0 && (
                  <>
                    <span className="text-muted-foreground">Metacritic</span>
                    <span>{data.metacritic.score}</span>
                  </>
                )}
                <>
                  <span className="text-muted-foreground">平台</span>
                  <span className="flex gap-2">
                    {data.platforms.windows && <span>Windows</span>}
                    {data.platforms.mac && <span>Mac</span>}
                    {data.platforms.linux && <span>Linux</span>}
                  </span>
                </>
              </>
            )}
          </div>
        </div>
      </div>
    </div>,
    document.body
  );
}