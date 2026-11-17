import { cn } from "@/lib/utils";
import { MoreHorizontal20Regular, Rss20Regular } from "@fluentui/react-icons";
import GameCover from "@/components/GameCover";
import { useConfig } from "@/hooks/useConfig";
import { Game, ViewMode, sourceLabel, modeLabel, MODE_COLOR } from "@/pages/homeTypes";
import { t } from "@/i18n";
import { CopyTextToClipboard } from "../../bindings/FluentInstallWails/internal/app/app";
import { useState } from "react";

interface GameListViewProps {
  games: Game[];
  viewMode: ViewMode;
  coverMap: Record<string, string>;
  onContextMenu: (e: React.MouseEvent, game: Game) => void;
}

export function GameListView({ games, viewMode, coverMap, onContextMenu }: GameListViewProps) {
  const { language: lang } = useConfig();
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const copyToClipboard = async (text: string, id: string) => {
    try {
      const ok = await CopyTextToClipboard(text);
      if (!ok) {
        await navigator.clipboard.writeText(text);
      }
      setCopiedId(id);
      setTimeout(() => setCopiedId(null), 1500);
    } catch {
      // ignore
    }
  };

  const handleCopyAppId = (appid: string) => {
    copyToClipboard(appid, `appid-${appid}`);
  };

  const handleCopyName = (name: string, appid: string) => {
    copyToClipboard(name, `name-${appid}`);
  };

  if (viewMode === "table") {
    return (
      <div className="bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 rounded-lg overflow-hidden backdrop-blur-md">
        <table className="w-full text-sm">
          <thead className="bg-black/5 dark:bg-white/5 text-left">
            <tr>
              <th className="px-4 py-2 font-medium">{t("game_name", lang)}</th>
              <th className="px-4 py-2 font-medium">{t("appid", lang)}</th>
              <th className="px-4 py-2 font-medium">{t("mode", lang)}</th>
            </tr>
          </thead>
          <tbody>
            {games.map((game) => (
              <tr
                key={game.appid}
                className="border-t border-black/5 hover:bg-black/5 cursor-context-menu"
                onContextMenu={(e) => onContextMenu(e, game)}
              >
                <td className="px-4 py-2.5 flex items-center gap-3">
                  {game.is_listener ? (
                    <span className="w-16 h-8 flex items-center justify-center rounded bg-primary/10 text-primary">
                      <Rss20Regular className="size-4" />
                    </span>
                  ) : (
                    <GameCover appid={game.appid} className="w-16 h-8" coverMap={coverMap} />
                  )}
                  <span
                    className={cn(
                      "font-medium truncate cursor-pointer hover:text-primary transition-colors select-none",
                      copiedId === `name-${game.appid}` && "text-primary"
                    )}
                    title={t("click_to_copy_name", lang)}
                    onClick={() => handleCopyName(game.game_name, game.appid)}
                  >
                    {copiedId === `name-${game.appid}` ? t("copied", lang) : game.game_name}
                  </span>
                </td>
                <td
                  className={cn(
                    "px-4 py-2.5 cursor-pointer hover:text-primary transition-colors select-none",
                    copiedId === `appid-${game.appid}` && "text-primary"
                  )}
                  title={t("click_to_copy_appid", lang)}
                  onClick={() => handleCopyAppId(game.appid)}
                >
                  {copiedId === `appid-${game.appid}` ? t("copied", lang) : game.appid}
                </td>
                <td className="px-4 py-2.5">
                  {game.is_listener ? (
                    <span className="text-xs text-primary">{t("manifest_listener", lang)}</span>
                  ) : (
                    <span className={cn("text-xs", MODE_COLOR[game.mode])}>{modeLabel(game.mode, lang)}</span>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }

  if (viewMode === "list") {
    return (
      <div className="flex flex-col gap-2">
        {games.map((game) => (
          <div
            key={game.appid}
            className="flex items-center gap-4 p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors cursor-context-menu"
            onContextMenu={(e) => onContextMenu(e, game)}
          >
            {game.is_listener ? (
              <span className="w-[120px] h-[56px] flex items-center justify-center rounded bg-primary/10 text-primary">
                <Rss20Regular className="size-7" />
              </span>
            ) : (
              <GameCover appid={game.appid} className="w-[120px] h-[56px]" coverMap={coverMap} />
            )}
            <div className="flex flex-col gap-0.5 min-w-0 flex-1">
              <span
                className={cn(
                  "font-medium truncate cursor-pointer hover:text-primary transition-colors select-none",
                  copiedId === `name-${game.appid}` && "text-primary"
                )}
                title={t("click_to_copy_name", lang)}
                onClick={() => handleCopyName(game.game_name, game.appid)}
              >
                {copiedId === `name-${game.appid}` ? t("copied", lang) : game.game_name}
              </span>
              <span
                className={cn(
                  "text-xs text-muted-foreground cursor-pointer hover:text-primary transition-colors select-none w-fit",
                  copiedId === `appid-${game.appid}` && "text-primary"
                )}
                title={t("click_to_copy_appid", lang)}
                onClick={() => handleCopyAppId(game.appid)}
              >
                {t("appid", lang)}: {copiedId === `appid-${game.appid}` ? t("copied", lang) : game.appid}
              </span>
              {!game.is_listener && game.source_type !== "gl" && (
                <span className={cn("text-xs", MODE_COLOR[game.mode])}>{modeLabel(game.mode, lang)}</span>
              )}
            </div>
            <button className="p-1.5 rounded hover:bg-black/5 text-foreground/60">
              <MoreHorizontal20Regular className="size-5" />
            </button>
          </div>
        ))}
      </div>
    );
  }

  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(180px,1fr))] gap-4">
      {games.map((game) => (
        <div
          key={game.appid}
          className="flex flex-col items-center p-3 rounded-lg bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 backdrop-blur-md hover:bg-white/50 dark:hover:bg-black/50 transition-colors cursor-context-menu"
          onContextMenu={(e) => onContextMenu(e, game)}
        >
          {game.is_listener ? (
            <span className="w-full aspect-[460/215] flex items-center justify-center rounded bg-primary/10 text-primary">
              <Rss20Regular className="size-10" />
            </span>
          ) : (
            <GameCover appid={game.appid} className="w-full aspect-[460/215]" coverMap={coverMap} />
          )}
          <div className="mt-3 text-center w-full">
            <p
              className={cn(
                "text-sm font-medium line-clamp-2 min-h-[2.5rem] cursor-pointer hover:text-primary transition-colors select-none",
                copiedId === `name-${game.appid}` && "text-primary"
              )}
              title={t("click_to_copy_name", lang)}
              onClick={() => handleCopyName(game.game_name, game.appid)}
            >
              {copiedId === `name-${game.appid}` ? t("copied", lang) : game.game_name}
            </p>
            <p
              className={cn(
                "text-[11px] text-muted-foreground mt-1 cursor-pointer hover:text-primary transition-colors select-none",
                copiedId === `appid-${game.appid}` && "text-primary"
              )}
              title={t("click_to_copy_appid", lang)}
              onClick={() => handleCopyAppId(game.appid)}
            >
              {t("appid", lang)}: {copiedId === `appid-${game.appid}` ? t("copied", lang) : game.appid}
            </p>
            {!game.is_listener && game.source_type !== "gl" && (
              <p className={cn("text-[11px] mt-0.5", MODE_COLOR[game.mode])}>{modeLabel(game.mode, lang)}</p>
            )}
          </div>
        </div>
      ))}
    </div>
  );
}