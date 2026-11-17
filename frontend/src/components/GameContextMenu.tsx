import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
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
  ToggleSTVersion,
} from "../../bindings/FluentInstallWails/internal/app/app";
import { Browser } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import CopySubmenu from "./CopySubmenu";
import ManifestSourceSubmenu from "./ManifestSourceSubmenu";

interface Game {
  appid: string;
  game_name: string;
  source_type: string;
  mode: string;
  is_listener?: boolean;
}

interface GameContextMenuProps {
  game: Game;
  coverUrl: string;
  x: number;
  y: number;
  onClose: () => void;
  onViewDetails: () => void;
  onRemoved: () => void;
  onToggled?: () => void;
}

interface MenuItemDef {
  id: string;
  label: string;
  icon: React.ReactNode;
  disabled?: boolean;
  hasSubmenu?: boolean;
  onClick?: () => void | Promise<void>;
}

export default function GameContextMenu({
  game,
  coverUrl,
  x,
  y,
  onClose,
  onViewDetails,
  onRemoved,
  onToggled,
}: GameContextMenuProps) {
  const { language: lang } = useConfig();
  const menuRef = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState({ x, y });
  const [opensUp, setOpensUp] = useState(false);
  const [visible, setVisible] = useState(true);
  const [closing, setClosing] = useState(false);

  const [submenuOpen, setSubmenuOpen] = useState(false);
  const [submenuPos, setSubmenuPos] = useState({ x: 0, y: 0 });
  const [copyItemRef, setCopyItemRef] = useState<HTMLButtonElement | null>(null);
  const copyCloseTimer = useRef<number | null>(null);

  const [manifestSubmenuOpen, setManifestSubmenuOpen] = useState(false);
  const [manifestSubmenuPos, setManifestSubmenuPos] = useState({ x: 0, y: 0 });
  const [manifestItemRef, setManifestItemRef] = useState<HTMLButtonElement | null>(null);
  const manifestCloseTimer = useRef<number | null>(null);

  const closeWithAnimation = () => {
    if (closing) return;
    setClosing(true);
    setTimeout(() => {
      setVisible(false);
      setClosing(false);
      onClose();
    }, 83);
  };

  useLayoutEffect(() => {
    if (!menuRef.current) return;
    const rect = menuRef.current.getBoundingClientRect();
    const padding = 8;
    const estimatedHeight = rect.height;
    const spaceBelow = window.innerHeight - y - padding;
    const spaceAbove = y - padding;
    const up = spaceBelow < estimatedHeight && spaceAbove > spaceBelow;

    let nextX = x;
    let nextY = y;
    if (nextX + rect.width > window.innerWidth - padding) {
      nextX = window.innerWidth - rect.width - padding;
    }
    if (up) {
      nextY = y - estimatedHeight;
      if (nextY < padding) nextY = padding;
    } else {
      if (nextY + rect.height > window.innerHeight - padding) {
        nextY = window.innerHeight - rect.height - padding;
      }
    }
    if (nextX < padding) nextX = padding;
    setPosition({ x: nextX, y: nextY });
    setOpensUp(up);
  }, [x, y]);

  useEffect(() => {
    const handleMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      const insideMenu = menuRef.current?.contains(target);
      const isSubmenu = (target as HTMLElement)?.closest?.(".winui-menu-flyout-wrap");
      if (!insideMenu && !isSubmenu) {
        closeWithAnimation();
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeWithAnimation();
    };
    document.addEventListener("mousedown", handleMouseDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleMouseDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [onClose]);

  useEffect(() => {
    return () => {
      if (copyCloseTimer.current !== null) clearTimeout(copyCloseTimer.current);
      if (manifestCloseTimer.current !== null) clearTimeout(manifestCloseTimer.current);
    };
  }, []);

  const openStorePage = () => {
    Browser.OpenURL(`https://store.steampowered.com/app/${game.appid}`);
    closeWithAnimation();
  };

  const openSteamDB = () => {
    Browser.OpenURL(`https://steamdb.info/app/${game.appid}`);
    closeWithAnimation();
  };

  const openFolder = async () => {
    try {
      await OpenGameFolder(game.appid, game.source_type);
    } catch (err) {
      console.error("打开文件夹失败:", err);
    }
    closeWithAnimation();
  };

  const editLua = async () => {
    try {
      await OpenLuaFile(game.appid, game.source_type);
    } catch (err) {
      console.error("编辑 Lua 失败:", err);
    }
    closeWithAnimation();
  };

  const removeGame = async () => {
    try {
      await RemoveGame(game.appid, game.source_type);
      onRemoved();
    } catch (err) {
      console.error("删除游戏失败:", err);
    }
    closeWithAnimation();
  };

  const toggleVersion = async () => {
    try {
      const res = await ToggleSTVersion(game.appid, game.source_type);
      if (res && res.success) {
        onToggled?.();
      } else if (res) {
        console.error("切换版本失败:", res.message);
      }
    } catch (err) {
      console.error("切换版本失败:", err);
    }
    closeWithAnimation();
  };

  const handleViewDetails = () => {
    onViewDetails();
    closeWithAnimation();
  };

  const menuItems: MenuItemDef[] = game.is_listener
    ? [
        {
          id: "folder",
          label: t("open_location", lang),
          icon: <FolderOpen20Regular className="size-4" />,
          onClick: openFolder,
        },
        {
          id: "lua",
          label: t("edit_lua", lang),
          icon: <Edit20Regular className="size-4" />,
          onClick: editLua,
        },
        {
          id: "delete",
          label: t("delete", lang),
          icon: <Delete20Regular className="size-4 text-red-500" />,
          onClick: removeGame,
        },
      ]
    : [
        {
          id: "details",
          label: t("view_details", lang),
          icon: <Info20Regular className="size-4" />,
          onClick: handleViewDetails,
        },
        {
          id: "copy",
          label: t("copy", lang),
          icon: <Copy20Regular className="size-4" />,
          hasSubmenu: true,
        },
        {
          id: "getmanifest",
          label: t("get_manifest", lang),
          icon: <Database20Regular className="size-4" />,
          hasSubmenu: true,
        },
        {
          id: "store",
          label: t("view_store_page", lang),
          icon: <Cart20Regular className="size-4" />,
          onClick: openStorePage,
        },
        {
          id: "steamdb",
          label: t("view_steamdb", lang),
          icon: <Database20Regular className="size-4" />,
          onClick: openSteamDB,
        },
        {
          id: "folder",
          label: t("open_location", lang),
          icon: <FolderOpen20Regular className="size-4" />,
          onClick: openFolder,
        },
        {
          id: "lua",
          label: t("edit_lua", lang),
          icon: <Edit20Regular className="size-4" />,
          disabled: game.source_type === "gl",
          onClick: editLua,
        },
        {
          id: "switch",
          label: t("switch_version_mode", lang),
          icon: <ArrowSwap20Regular className="size-4" />,
          disabled: game.source_type === "gl",
          onClick: toggleVersion,
        },
        {
          id: "delete",
          label: t("delete", lang),
          icon: <Delete20Regular className="size-4 text-red-500" />,
          onClick: removeGame,
        },
      ];

  const clearCopyTimer = () => {
    if (copyCloseTimer.current !== null) {
      clearTimeout(copyCloseTimer.current);
      copyCloseTimer.current = null;
    }
  };

  const clearManifestTimer = () => {
    if (manifestCloseTimer.current !== null) {
      clearTimeout(manifestCloseTimer.current);
      manifestCloseTimer.current = null;
    }
  };

  const openSubmenu = () => {
    clearCopyTimer();
    clearManifestTimer();
    setManifestSubmenuOpen(false);
    if (copyItemRef) {
      const rect = copyItemRef.getBoundingClientRect();
      setSubmenuPos({ x: rect.right, y: rect.top });
    }
    setSubmenuOpen(true);
  };

  const scheduleCloseSubmenu = () => {
    clearCopyTimer();
    copyCloseTimer.current = window.setTimeout(() => {
      setSubmenuOpen(false);
      copyCloseTimer.current = null;
    }, 400);
  };

  const openManifestSubmenu = () => {
    clearCopyTimer();
    clearManifestTimer();
    setSubmenuOpen(false);
    if (manifestItemRef) {
      const rect = manifestItemRef.getBoundingClientRect();
      setManifestSubmenuPos({ x: rect.right, y: rect.top });
    }
    setManifestSubmenuOpen(true);
  };

  const scheduleCloseManifestSubmenu = () => {
    clearManifestTimer();
    manifestCloseTimer.current = window.setTimeout(() => {
      setManifestSubmenuOpen(false);
      manifestCloseTimer.current = null;
    }, 400);
  };

  if (!visible) return null;

  return createPortal(
    <>
      <div className="winui-menu-flyout-overlay" onPointerDown={closeWithAnimation} />
      <div
        ref={menuRef}
        style={{ left: position.x, top: position.y }}
        className={cn(
          "winui-menu-flyout-wrap",
          opensUp && "from-bottom",
          closing && "is-closing"
        )}
      >
        <div className="winui-menu-flyout-motion">
          <div className="winui-menu-flyout-shadow" />
          <div className="winui-menu-flyout">
            <div className="winui-menu-flyout-items">
              {menuItems.map((item) => {
                const isCopy = item.id === "copy";
                const isManifest = item.id === "getmanifest";
                return (
                  <button
                    key={item.id}
                    ref={isCopy ? setCopyItemRef : isManifest ? setManifestItemRef : undefined}
                    type="button"
                    disabled={item.disabled}
                    onClick={() => {
                      if (!item.disabled && !isCopy && !isManifest) item.onClick?.();
                    }}
                    onMouseEnter={isCopy ? openSubmenu : isManifest ? openManifestSubmenu : undefined}
                    onMouseLeave={isCopy ? scheduleCloseSubmenu : isManifest ? scheduleCloseManifestSubmenu : undefined}
                    className={cn(
                      "winui-menu-flyout-item",
                      item.disabled && "is-disabled"
                    )}
                  >
                    <span className="winui-menu-flyout-icon-slot">{item.icon}</span>
                    <span className="winui-menu-flyout-label">{item.label}</span>
                    {item.hasSubmenu && (
                      <span className="winui-menu-flyout-chevron-icon">
                        <ChevronRight20Regular className="size-3" />
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      </div>

      {submenuOpen && copyItemRef && (
        <CopySubmenu
          game={game}
          coverUrl={coverUrl}
          position={submenuPos}
          onClose={closeWithAnimation}
          onMouseEnter={openSubmenu}
          onMouseLeave={scheduleCloseSubmenu}
        />
      )}

      {manifestSubmenuOpen && manifestItemRef && (
        <ManifestSourceSubmenu
          game={game}
          position={manifestSubmenuPos}
          onClose={closeWithAnimation}
          onMouseEnter={openManifestSubmenu}
          onMouseLeave={scheduleCloseManifestSubmenu}
        />
      )}
    </>,
    document.body
  );
}