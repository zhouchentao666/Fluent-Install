import { useEffect, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { EnsureGameCover } from "../../bindings/FluentInstallWails/internal/app/app";

interface CoverImageProps {
  appid: string;
  className?: string;
  /** Cover URL returned by the search source (Xiaoheihe etc.), tried first. */
  preferredSrc?: string;
}

function normalizeCoverUrl(url?: string) {
  const value = (url || "").trim();
  if (value.startsWith("//")) return `https:${value}`;
  if (value.startsWith("http://") || value.startsWith("https://")) return value;
  return "";
}

// Same node order as GameCover / the Go cover pipeline: Akamai first, then
// Steam / Cloudflare and the legacy CDN.
function getRemoteCoverUrls(appid: string, preferredSrc?: string) {
  const urls = [
    `https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.akamai.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://shared.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/${appid}/header.jpg`,
    `https://cdn.cloudflare.steamstatic.com/steam/apps/${appid}/header.jpg`,
    `https://steamcdn-a.akamaihd.net/steam/apps/${appid}/header.jpg`,
  ];
  const preferred = normalizeCoverUrl(preferredSrc);
  return preferred ? [preferred, ...urls.filter((u) => u !== preferred)] : urls;
}

export default function CoverImage({ appid, className, preferredSrc }: CoverImageProps) {
  const { language: lang } = useConfig();
  const urls = useMemo(() => getRemoteCoverUrls(appid, preferredSrc), [appid, preferredSrc]);
  const [index, setIndex] = useState(0);
  const [failed, setFailed] = useState(false);
  const [fallbackUrl, setFallbackUrl] = useState<string | null>(null);
  const requestedRef = useRef(false);

  useEffect(() => {
    setIndex(0);
    setFailed(false);
    setFallbackUrl(null);
    requestedRef.current = false;
  }, [appid, preferredSrc]);

  // When all CDN URLs fail, ask the backend to download the cover (via multiple
  // CDN nodes plus the Xiaoheihe domestic source) and return it as base64.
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
        // Keep the "no cover" placeholder.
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
      src={fallbackUrl || urls[index]}
      alt=""
      className={cn("object-cover rounded bg-black/5", className)}
      loading="lazy"
      onError={() => {
        if (fallbackUrl) {
          // Fallback also failed
          setFallbackUrl(null);
          setFailed(true);
          return;
        }

        const next = index + 1;
        if (next < urls.length) {
          setIndex(next);
        } else {
          // All CDN URLs failed, try the backend/local cache fallback
          setFailed(true);
        }
      }}
    />
  );
}
