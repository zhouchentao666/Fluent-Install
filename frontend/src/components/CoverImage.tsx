import { useEffect, useMemo, useState } from "react";
import { cn } from "@/lib/utils";
import { GetGameCoverBase64 } from "../../bindings/FluentInstallWails/app";

interface CoverImageProps {
  appid: string;
  className?: string;
}

export default function CoverImage({ appid, className }: CoverImageProps) {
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
  const [fallbackUrl, setFallbackUrl] = useState<string | null>(null);

  // Try to get cover from local cache as fallback
  useEffect(() => {
    if (failed && !fallbackUrl) {
      GetGameCoverBase64(appid)
        .then((dataUrl) => {
          if (dataUrl) {
            setFallbackUrl(dataUrl);
            setFailed(false);
          }
        })
        .catch(() => {
          // Ignore errors
        });
    }
  }, [appid, failed, fallbackUrl]);

  if (failed && !fallbackUrl) {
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
          // All CDN URLs failed, try local cache fallback
          setFailed(true);
        }
      }}
    />
  );
}