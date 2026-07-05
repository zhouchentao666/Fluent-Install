import { motion } from "framer-motion";
import { cn } from "@/lib/utils";
import { Image, Braces, Type, Link2 } from "lucide-react";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  GetGameCoverBase64,
  CopyTextToClipboard,
  CopyImageToClipboard,
} from "../../bindings/FluentInstallWails/app";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
}

interface CopySubmenuProps {
  game: Game;
  coverUrl: string;
  position: { x: number; y: number };
  onClose: () => void;
  onMouseEnter: () => void;
  onMouseLeave: () => void;
}

export default function CopySubmenu({
  game,
  coverUrl,
  position,
  onClose,
  onMouseEnter,
  onMouseLeave,
}: CopySubmenuProps) {
  const { language: lang } = useConfig();
  const copyToClipboard = async (text: string) => {
    try {
      const ok = await CopyTextToClipboard(text);
      if (!ok) {
        await navigator.clipboard.writeText(text);
      }
    } catch (err) {
      console.error("复制文本失败:", err);
      try {
        const ta = document.createElement("textarea");
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand("copy");
        document.body.removeChild(ta);
      } catch {}
    }
    onClose();
  };

  const dataURLToBlob = (dataUrl: string): Blob => {
    const arr = dataUrl.split(",");
    const mime = arr[0].match(/:(.*?);/)?.[1] || "image/png";
    const bstr = atob(arr[1]);
    let n = bstr.length;
    const u8arr = new Uint8Array(n);
    while (n--) {
      u8arr[n] = bstr.charCodeAt(n);
    }
    return new Blob([u8arr], { type: mime });
  };

  const copyCover = async () => {
    try {
      const ok = await CopyImageToClipboard(game.appid);
      if (!ok) {
        // Fallback: try writing the image via the web Clipboard API.
        const dataUrl = await GetGameCoverBase64(game.appid);
        if (dataUrl) {
          const blob = dataURLToBlob(dataUrl);
          await navigator.clipboard.write([new ClipboardItem({ [blob.type]: blob })]);
        }
      }
    } catch (err) {
      console.error("复制封面失败:", err);
    }
    onClose();
  };

  return (
    <motion.div
      initial={{ opacity: 0, scale: 0.96, x: -4 }}
      animate={{ opacity: 1, scale: 1, x: 0 }}
      exit={{ opacity: 0, scale: 0.96, x: -4 }}
      transition={{ duration: 0.1 }}
      style={{ left: position.x, top: position.y }}
      onMouseEnter={onMouseEnter}
      onMouseLeave={onMouseLeave}
      onMouseDown={(e) => e.stopPropagation()}
      className={cn(
        "fixed z-[10001] min-w-[160px] rounded-lg overflow-hidden",
        "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
        "border border-white/30 dark:border-white/10 shadow-2xl"
      )}
    >
      <div className="flex flex-col py-1">
        <button
          type="button"
          onClick={copyCover}
          className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
        >
          <Image className="size-4 opacity-80" />
          {t("copy_cover", lang)}
        </button>
        <button
          type="button"
          onClick={() => copyToClipboard(coverUrl)}
          className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
        >
          <Link2 className="size-4 opacity-80" />
          {t("copy_cover_url", lang)}
        </button>
        <button
          type="button"
          onClick={() => copyToClipboard(game.appid)}
          className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
        >
          <Braces className="size-4 opacity-80" />
          {t("copy_appid", lang)}
        </button>
        <button
          type="button"
          onClick={() => copyToClipboard(game.game_name)}
          className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
        >
          <Type className="size-4 opacity-80" />
          {t("copy_game_name", lang)}
        </button>
      </div>
    </motion.div>
  );
}