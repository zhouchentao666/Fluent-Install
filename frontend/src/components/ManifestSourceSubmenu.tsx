import { cn } from "@/lib/utils";
import { Database20Regular } from "@fluentui/react-icons";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { GetManifestAsync } from "../../bindings/FluentInstallWails/internal/app/app";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
}

interface ManifestSourceSubmenuProps {
  game: Game;
  position: { x: number; y: number };
  onClose: () => void;
  onMouseEnter: () => void;
  onMouseLeave: () => void;
}

const MANIFEST_SOURCES = [
  { value: "auto", labelKey: "manifest_source_auto" as const },
  { value: "gmrc", label: "GMRC" },
  { value: "cysaw", label: "Cysaw" },
  { value: "github", label: "GitHub" },
  { value: "20770407", label: "苏大妈" },
];

export default function ManifestSourceSubmenu({
  game,
  position,
  onClose,
  onMouseEnter,
  onMouseLeave,
}: ManifestSourceSubmenuProps) {
  const { language: lang } = useConfig();

  const startGetManifest = async (source: string) => {
    try {
      const appid = await GetManifestAsync(game.appid, source, game.game_name);
      if (!appid) {
        console.warn("获取清单请求未启动（未找到 Steam 路径或 AppID 无效）");
      }
    } catch (err) {
      console.error("获取清单失败:", err);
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
            {MANIFEST_SOURCES.map((src) => (
              <button
                key={src.value}
                type="button"
                onClick={() => startGetManifest(src.value)}
                className="winui-menu-flyout-item"
              >
                <span className="winui-menu-flyout-icon-slot"><Database20Regular className="size-4 opacity-80" /></span>
                <span className="winui-menu-flyout-label">{src.labelKey ? t(src.labelKey, lang) : src.label}</span>
              </button>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}