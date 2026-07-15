import { motion } from "framer-motion";
import { cn } from "@/lib/utils";
import { Database20Regular } from "@fluentui/react-icons";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import { GetManifestAsync } from "../../bindings/FluentInstallWails/app";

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

// Manifest sources offered for "获取清单" (download manifest only). Sudama is a
// key-only source (it provides depot keys, not manifest files) and is therefore
// excluded, matching the reference behaviour of hiding key-only sources.
const MANIFEST_SOURCES = [
  { value: "auto", labelKey: "manifest_source_auto" as const },
  { value: "gmrc", label: "GMRC" },
  { value: "cysaw", label: "Cysaw" },
  { value: "github", label: "GitHub" },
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
        "fixed z-[10001] min-w-[180px] rounded-lg overflow-hidden",
        "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
        "border border-white/30 dark:border-white/10 shadow-2xl"
      )}
    >
      <div className="flex flex-col py-1">
        {MANIFEST_SOURCES.map((src) => (
          <button
            key={src.value}
            type="button"
            onClick={() => startGetManifest(src.value)}
            className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
          >
            <Database20Regular className="size-4 opacity-80" />
            <span>{src.labelKey ? t(src.labelKey, lang) : src.label}</span>
          </button>
        ))}
      </div>
    </motion.div>
  );
}
