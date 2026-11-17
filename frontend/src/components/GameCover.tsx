import { useState, useEffect, useMemo, useRef } from "react";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { EnsureGameCover } from "../../bindings/FluentInstallWails/internal/app/app";

interface GameCoverProps {
  appid: string;
  className?: string;
  coverMap: Record<string, string>;
}

// CDN order mirrors Fluent-Steam-Lua's CdnEndpoint list: Akamai nodes first
// (reachable in mainland China), followed by Steam / Cloudflare and the old CDN.
function getRemoteCoverUrls(appid: string) {
  return [
    `https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.akamai.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://shared.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.cloudflare.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://steamcdn-a.akamaihd.net/steam/apps/${appid}/header.jpg`,
  ];
}

export default function GameCover({ appid, className, coverMap }: GameCoverProps) {
  const { language: lang } = useConfig();
  const remoteUrls = useMemo(() => getRemoteCoverUrls(appid), [appid]);
  const getCoverUrl = (id: string) => coverMap[id] || remoteUrls[0];
  const [src, setSrc] = useState(() => getCoverUrl(appid));
  const [urlIndex, setUrlIndex] = useState(0);
  const [failed, setFailed] = useState(false);
  const [fallbackUrl, setFallbackUrl] = useState<string | null>(null);
  const requestedRef = useRef(false);

  useEffect(() => {
    setSrc(getCoverUrl(appid));
    setUrlIndex(0);
    setFailed(false);
    setFallbackUrl(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [appid, coverMap]);

  // Allow one backend fallback attempt per AppID, even if coverMap changes later.
  useEffect(() => {
    requestedRef.current = false;
  }, [appid]);

  // Every CDN failed: ask the backend to resolve the cover through the Xiaoheihe
  // domestic source / appdetails / store page and cache it locally. Without this
  // a game added to the library after startup had no cached cover and its card
  // stayed blank until the next restart.
  useEffect(() => {
    if (!failed || fallbackUrl || requestedRef.current) return;
    requestedRef.current = true;
    EnsureGameCover(appid)
      .then((dataUrl) => {
        if (dataUrl) {
          setFallbackUrl(dataUrl);
          setFailed(false);
        }
      })
      .catch(() => {
        // Keep the placeholder; a future remount can retry.
      });
  }, [appid, failed, fallbackUrl]);

  if (failed && !fallbackUrl) {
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
      src={fallbackUrl || src}
      alt=""
      className={cn("object-cover rounded bg-black/5", className)}
      loading="lazy"
      onError={() => {
        if (fallbackUrl) {
          setFallbackUrl(null);
          setFailed(true);
          return;
        }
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
