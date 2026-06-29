import { useEffect, useMemo, useState } from "react";
import { cn } from "@/lib/utils";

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