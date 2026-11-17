import { cn } from "@/lib/utils";
import { Image, Braces, Type, Link2 } from "lucide-react";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import {
  GetGameCoverBase64,
  CopyTextToClipboard,
  CopyImageToClipboard,
} from "../../bindings/FluentInstallWails/internal/app/app";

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
    <div
      style={{ left: position.x, top: position.y }}
      onMouseEnter={onMouseEnter}
      onMouseLeave={onMouseLeave}
      onMouseDown={(e) => e.stopPropagation()}
      className={cn(
        "winui-menu-flyout-wrap winui-submenu-flyout"
      )}
    >
      <div className="winui-menu-flyout-motion">
        <div className="winui-menu-flyout-shadow" />
        <div className="winui-menu-flyout">
          <div className="winui-menu-flyout-items">
            <button
              type="button"
              onClick={copyCover}
              className="winui-menu-flyout-item"
            >
              <span className="winui-menu-flyout-icon-slot"><Image className="size-4 opacity-80" /></span>
              <span className="winui-menu-flyout-label">{t("copy_cover", lang)}</span>
            </button>
            <button
              type="button"
              onClick={() => copyToClipboard(coverUrl)}
              className="winui-menu-flyout-item"
            >
              <span className="winui-menu-flyout-icon-slot"><Link2 className="size-4 opacity-80" /></span>
              <span className="winui-menu-flyout-label">{t("copy_cover_url", lang)}</span>
            </button>
            <button
              type="button"
              onClick={() => copyToClipboard(game.appid)}
              className="winui-menu-flyout-item"
            >
              <span className="winui-menu-flyout-icon-slot"><Braces className="size-4 opacity-80" /></span>
              <span className="winui-menu-flyout-label">{t("copy_appid", lang)}</span>
            </button>
            <button
              type="button"
              onClick={() => copyToClipboard(game.game_name)}
              className="winui-menu-flyout-item"
            >
              <span className="winui-menu-flyout-icon-slot"><Type className="size-4 opacity-80" /></span>
              <span className="winui-menu-flyout-label">{t("copy_game_name", lang)}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}