import { useState, useEffect, useMemo } from "react";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";

interface GameCoverProps {
  appid: string;
  className?: string;
  coverMap: Record<string, string>;
}

function getRemoteCoverUrl(appid: string) {
  return `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`;
}

export default function GameCover({ appid, className, coverMap }: GameCoverProps) {
  const { language: lang } = useConfig();
  const remoteUrls = useMemo(
    () => [
      `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
      `https://shared.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
      `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
      `https://cdn.cloudflare.steamstatic.com/steam/apps/${appid}/header.jpg`,
      `https://steamcdn-a.akamaihd.net/steam/apps/${appid}/header.jpg`,
    ],
    [appid]
  );
  const getCoverUrl = (appid: string) => coverMap[appid] || getRemoteCoverUrl(appid);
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
        {t("no_cover", lang)}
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
}