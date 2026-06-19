import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { motion, AnimatePresence } from "framer-motion";
import { cn } from "@/lib/utils";
import { Image, Braces, Type } from "lucide-react";
import {
  Info20Regular,
  Copy20Regular,
  Cart20Regular,
  Database20Regular,
  FolderOpen20Regular,
  Edit20Regular,
  ArrowSwap20Regular,
  Delete20Regular,
  ChevronRight20Regular,
} from "@fluentui/react-icons";
import {
  OpenGameFolder,
  OpenLuaFile,
  RemoveGame,
  GetGameCoverBase64,
} from "../../wailsjs/go/main/App";
import { BrowserOpenURL } from "../../wailsjs/runtime/runtime";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
}

interface GameContextMenuProps {
  game: Game;
  coverUrl: string;
  x: number;
  y: number;
  onClose: () => void;
  onViewDetails: () => void;
  onRemoved: () => void;
}

interface MenuItemDef {
  id: string;
  label: string;
  icon: React.ReactNode;
  disabled?: boolean;
  hasSubmenu?: boolean;
  onClick?: () => void | Promise<void>;
}

function dataURLToBlob(dataUrl: string): Blob {
  const arr = dataUrl.split(",");
  const mime = arr[0].match(/:(.*?);/)?.[1] || "image/png";
  const bstr = atob(arr[1]);
  let n = bstr.length;
  const u8arr = new Uint8Array(n);
  while (n--) {
    u8arr[n] = bstr.charCodeAt(n);
  }
  return new Blob([u8arr], { type: mime });
}

export default function GameContextMenu({
  game,
  coverUrl,
  x,
  y,
  onClose,
  onViewDetails,
  onRemoved,
}: GameContextMenuProps) {
  const menuRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState({ x, y });
  const [submenuOpen, setSubmenuOpen] = useState(false);
  const [submenuPos, setSubmenuPos] = useState({ x: 0, y: 0 });
  const [copyItemRef, setCopyItemRef] = useState<HTMLButtonElement | null>(null);

  useLayoutEffect(() => {
    if (!menuRef.current) return;
    const rect = menuRef.current.getBoundingClientRect();
    const padding = 8;
    let nextX = x;
    let nextY = y;
    if (nextX + rect.width > window.innerWidth - padding) {
      nextX = window.innerWidth - rect.width - padding;
    }
    if (nextY + rect.height > window.innerHeight - padding) {
      nextY = window.innerHeight - rect.height - padding;
    }
    if (nextX < padding) nextX = padding;
    if (nextY < padding) nextY = padding;
    setPosition({ x: nextX, y: nextY });
  }, [x, y]);

  useEffect(() => {
    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (!menuRef.current?.contains(target)) {
        onClose();
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("mousedown", handleMouseDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleMouseDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [onClose]);

  const copyToClipboard = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      // Fallback for older webviews.
      const ta = document.createElement("textarea");
      ta.value = text;
      document.body.appendChild(ta);
      ta.select();
      document.execCommand("copy");
      document.body.removeChild(ta);
    }
    onClose();
  };

  const copyCover = async () => {
    try {
      let blob: Blob | null = null;
      if (coverUrl.startsWith("data:")) {
        blob = dataURLToBlob(coverUrl);
      } else {
        const dataUrl = await GetGameCoverBase64(game.appid);
        if (dataUrl) {
          blob = dataURLToBlob(dataUrl);
        } else {
          const resp = await fetch(coverUrl);
          blob = await resp.blob();
        }
      }
      if (blob) {
        await navigator.clipboard.write([
          new ClipboardItem({ [blob.type]: blob }),
        ]);
      }
    } catch (err) {
      console.error("复制封面失败:", err);
    }
    onClose();
  };

  const openStorePage = () => {
    BrowserOpenURL(`https://store.steampowered.com/app/${game.appid}`);
    onClose();
  };

  const openSteamDB = () => {
    BrowserOpenURL(`https://steamdb.info/app/${game.appid}`);
    onClose();
  };

  const openFolder = async () => {
    try {
      await OpenGameFolder(game.appid, game.source_type);
    } catch (err) {
      console.error("打开文件夹失败:", err);
    }
    onClose();
  };

  const editLua = async () => {
    try {
      await OpenLuaFile(game.appid, game.source_type);
    } catch (err) {
      console.error("编辑 Lua 失败:", err);
    }
    onClose();
  };

  const removeGame = async () => {
    try {
      await RemoveGame(game.appid, game.source_type);
      onRemoved();
    } catch (err) {
      console.error("删除游戏失败:", err);
    }
    onClose();
  };

  const handleViewDetails = () => {
    onViewDetails();
    onClose();
  };

  const menuItems: MenuItemDef[] = [
    {
      id: "details",
      label: "查看详情",
      icon: <Info20Regular className="size-4" />,
      onClick: handleViewDetails,
    },
    {
      id: "copy",
      label: "复制",
      icon: <Copy20Regular className="size-4" />,
      hasSubmenu: true,
    },
    {
      id: "store",
      label: "查看商店页面",
      icon: <Cart20Regular className="size-4" />,
      onClick: openStorePage,
    },
    {
      id: "steamdb",
      label: "查看 SteamDB",
      icon: <Database20Regular className="size-4" />,
      onClick: openSteamDB,
    },
    {
      id: "folder",
      label: "打开所在文件夹",
      icon: <FolderOpen20Regular className="size-4" />,
      onClick: openFolder,
    },
    {
      id: "lua",
      label: "编辑 Lua",
      icon: <Edit20Regular className="size-4" />,
      disabled: game.source_type === "gl",
      onClick: editLua,
    },
    {
      id: "switch",
      label: "切换版本模式",
      icon: <ArrowSwap20Regular className="size-4" />,
      disabled: true,
    },
    {
      id: "delete",
      label: "删除",
      icon: <Delete20Regular className="size-4 text-red-500" />,
      onClick: removeGame,
    },
  ];

  const handleCopyEnter = () => {
    if (copyItemRef) {
      const rect = copyItemRef.getBoundingClientRect();
      setSubmenuPos({ x: rect.right + 4, y: rect.top });
    }
    setSubmenuOpen(true);
  };

  const handleCopyLeave = () => {
    setSubmenuOpen(false);
  };

  return createPortal(
    <AnimatePresence>
      <motion.div
        ref={menuRef}
        initial={{ opacity: 0, scale: 0.96, y: -4 }}
        animate={{ opacity: 1, scale: 1, y: 0 }}
        exit={{ opacity: 0, scale: 0.96, y: -4 }}
        transition={{ duration: 0.12, ease: "easeOut" }}
        style={{ left: position.x, top: position.y }}
        className={cn(
          "fixed z-[10000] min-w-[200px] rounded-lg overflow-hidden",
          "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
          "border border-white/30 dark:border-white/10 shadow-2xl"
        )}
      >
        <div className="flex flex-col py-1">
          {menuItems.map((item) => {
            const isCopy = item.id === "copy";
            return (
              <button
                key={item.id}
                ref={isCopy ? setCopyItemRef : undefined}
                type="button"
                disabled={item.disabled}
                onClick={() => {
                  if (!item.disabled && !isCopy) item.onClick?.();
                }}
                onMouseEnter={isCopy ? handleCopyEnter : undefined}
                onMouseLeave={isCopy ? handleCopyLeave : undefined}
                className={cn(
                  "flex items-center justify-between gap-3 px-3 py-2 text-sm text-left",
                  "hover:bg-black/5 dark:hover:bg-white/10 transition-colors",
                  item.disabled && "opacity-40 cursor-not-allowed hover:bg-transparent"
                )}
              >
                <div className="flex items-center gap-3">
                  <span className="opacity-80">{item.icon}</span>
                  <span>{item.label}</span>
                </div>
                {item.hasSubmenu && <ChevronRight20Regular className="size-4 opacity-60" />}
              </button>
            );
          })}
        </div>

        {submenuOpen && copyItemRef && (
          <motion.div
            initial={{ opacity: 0, scale: 0.96, x: -4 }}
            animate={{ opacity: 1, scale: 1, x: 0 }}
            exit={{ opacity: 0, scale: 0.96, x: -4 }}
            transition={{ duration: 0.1 }}
            style={{ left: submenuPos.x, top: submenuPos.y }}
            onMouseEnter={() => setSubmenuOpen(true)}
            onMouseLeave={() => setSubmenuOpen(false)}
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
                复制封面
              </button>
              <button
                type="button"
                onClick={() => copyToClipboard(game.appid)}
                className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Braces className="size-4 opacity-80" />
                复制 AppID
              </button>
              <button
                type="button"
                onClick={() => copyToClipboard(game.game_name)}
                className="flex items-center gap-3 px-3 py-2 text-sm text-left hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Type className="size-4 opacity-80" />
                复制游戏名称
              </button>
            </div>
          </motion.div>
        )}
      </motion.div>
    </AnimatePresence>,
    document.body
  );
}
