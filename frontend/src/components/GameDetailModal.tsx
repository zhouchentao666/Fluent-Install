import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import { Dismiss20Regular } from "@fluentui/react-icons";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { getKernelLabel, sourceLabel, modeLabel } from "@/pages/homeTypes";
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

export default function GameDetailModal({
  game,
  data,
  loading,
  unlockerType,
  coverMap,
  onClose,
}: GameDetailModalProps) {
  const { language: lang } = useConfig();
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
            <div className="text-sm text-muted-foreground">{t("loading_details", lang)}</div>
          )}

          {data?.short_description && (
            <p className="text-sm text-muted-foreground leading-relaxed">
              {data.short_description}
            </p>
          )}

          <div className="grid grid-cols-[80px_1fr] gap-y-2 text-sm">
            <span className="text-muted-foreground">{t("appid", lang)}</span>
            <span>{game.appid}</span>
            <span className="text-muted-foreground">{t("source", lang)}</span>
            <span>{sourceLabel(game.source_type, lang)}</span>
            {game.source_type !== "gl" && (
              <>
                <span className="text-muted-foreground">{t("mode", lang)}</span>
                <span className={MODE_COLOR[game.mode]}>{modeLabel(game.mode, lang)}</span>
              </>
            )}
            <span className="text-muted-foreground">{t("current_kernel", lang)}</span>
            <span>{getKernelLabel(unlockerType, lang)}</span>

            {data && (
              <>
                {data.release_date && (
                  <>
                    <span className="text-muted-foreground">{t("release_date", lang)}</span>
                    <span>{data.release_date}</span>
                  </>
                )}
                {data.developers?.length > 0 && (
                  <>
                    <span className="text-muted-foreground">{t("developer", lang)}</span>
                    <span>{data.developers!.join(", ")}</span>
                  </>
                )}
                {data.publishers?.length > 0 && (
                  <>
                    <span className="text-muted-foreground">{t("publisher", lang)}</span>
                    <span>{data.publishers!.join(", ")}</span>
                  </>
                )}
                {data.genres?.length > 0 && (
                  <>
                    <span className="text-muted-foreground">{t("genre", lang)}</span>
                    <span>{data.genres!.join(", ")}</span>
                  </>
                )}
                {data.categories?.length > 0 && (
                  <>
                    <span className="text-muted-foreground">{t("tags", lang)}</span>
                    <span>{data.categories!.slice(0, 6).map((c) => c.description).join(", ")}</span>
                  </>
                )}
                <>
                  <span className="text-muted-foreground">{t("price", lang)}</span>
                  <span>{data.is_free ? t("free", lang) : data.price_overview?.final_formatted || "-"}</span>
                </>
                {data.metacritic?.score > 0 && (
                  <>
                    <span className="text-muted-foreground">{t("metacritic", lang)}</span>
                    <span>{data.metacritic.score}</span>
                  </>
                )}
                <>
                  <span className="text-muted-foreground">{t("platform", lang)}</span>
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
