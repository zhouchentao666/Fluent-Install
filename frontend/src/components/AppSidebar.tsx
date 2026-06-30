import { Link, useLocation } from "react-router-dom";
import { cn } from "@/lib/utils";
import { AnimatePresence, motion } from "framer-motion";
import {
  Home20Regular,
  Home20Filled,
  Search20Regular,
  Search20Filled,
  Games20Regular,
  Games20Filled,
  Library20Regular,
  Library20Filled,
  Certificate20Regular,
  Certificate20Filled,
  Settings20Regular,
  Settings20Filled,
  Heart20Regular,
  Heart20Filled,
  Info20Regular,
  Info20Filled,
  ArrowClockwise20Regular,
  ArrowClockwise20Filled,
  type FluentIcon,
} from "@fluentui/react-icons";
import { useState } from "react";
import SponsorDialog from "@/components/SponsorDialog";
import AboutDialog from "@/components/AboutDialog";
import SteamAccountDialog from "@/components/SteamAccountDialog";

interface MenuItem {
  title: string;
  url: string;
  icon: FluentIcon;
  activeIcon: FluentIcon;
}

const mainItems: MenuItem[] = [
  { title: "主页", url: "/", icon: Home20Regular, activeIcon: Home20Filled },
  { title: "搜索入库", url: "/search", icon: Search20Regular, activeIcon: Search20Filled },
];

const featureItems: MenuItem[] = [
  { title: "联机游戏", url: "/launcher", icon: Games20Regular, activeIcon: Games20Filled },
  { title: "资源", url: "/resources", icon: Library20Regular, activeIcon: Library20Filled },
  { title: "D加密", url: "/drm", icon: Certificate20Regular, activeIcon: Certificate20Filled },
];

export default function AppSidebar() {
  const location = useLocation();
  const pathName = location.pathname;
  const [steamDialogOpen, setSteamDialogOpen] = useState(false);

  const isItemActive = (item: MenuItem) => {
    if (item.url === "/") return pathName === "/";
    return pathName.startsWith(item.url);
  };

  return (
    <aside className="fixed left-0 top-12 h-[calc(100%-3rem)] w-20 flex flex-col bg-transparent backdrop-blur z-40 select-none">
      <div className="flex-1 overflow-y-auto py-2 px-1 custom-scrollbar">
        <nav className="flex flex-col gap-1">
          {mainItems.map((item) => (
            <SidebarMenuItem
              key={item.title}
              item={item}
              active={isItemActive(item)}
            />
          ))}

          <div className="h-px bg-black/5 dark:bg-white/10 mx-2 my-1 shrink-0" />

          {featureItems.map((item) => (
            <SidebarMenuItem
              key={item.title}
              item={item}
              active={isItemActive(item)}
            />
          ))}
        </nav>
      </div>

      <div className="p-1 flex flex-col gap-1">
        <button
          type="button"
          onClick={() => setSteamDialogOpen(true)}
          className="w-full"
        >
          <SidebarButton
            icon={<ArrowClockwise20Regular className="size-5" />}
            activeIcon={<ArrowClockwise20Filled className="size-5 text-primary" />}
            label="重启 Steam"
            active={false}
          />
        </button>
        <Link to="/settings" draggable={false}>
          <SidebarButton
            icon={<Settings20Regular className="size-5" />}
            activeIcon={<Settings20Filled className="size-5" />}
            label="设置"
            active={pathName === "/settings"}
          />
        </Link>
      </div>

      <SteamAccountDialog isOpen={steamDialogOpen} onClose={() => setSteamDialogOpen(false)} />
    </aside>
  );
}

function SidebarMenuItem({ item, active }: { item: MenuItem; active: boolean }) {
  return (
    <Link to={item.url} draggable={false}>
      <SidebarButton
        icon={<item.icon className="size-5" />}
        activeIcon={<item.activeIcon className="size-5 text-primary" />}
        label={item.title}
        active={active}
      />
    </Link>
  );
}

function SidebarButton({
  icon,
  activeIcon,
  label,
  active,
}: {
  icon: React.ReactNode;
  activeIcon: React.ReactNode;
  label: string;
  active: boolean;
}) {
  return (
    <div
      className={cn(
        "relative flex flex-col items-center justify-center gap-1 rounded-sm h-14 w-full cursor-pointer transition-colors",
        active
          ? "bg-[var(--sidebar-accent)] text-[var(--sidebar-accent-foreground)]"
          : "text-[var(--sidebar-foreground)]/70 hover:bg-[var(--sidebar-accent)] hover:text-[var(--sidebar-accent-foreground)]"
      )}
    >
      {active && (
        <motion.div
          layoutId="sidebar-active-indicator"
          className="absolute left-0 top-1/2 -translate-y-1/2 bg-primary w-1 h-6 rounded-full z-10"
          transition={{ type: "spring", stiffness: 350, damping: 30 }}
        />
      )}

      <div className="flex items-center justify-center">
        {active ? activeIcon : icon}
      </div>

      <AnimatePresence mode="popLayout">
        {!active && (
          <motion.span
            initial={{ opacity: 0, scale: 0.8 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={{ opacity: 0, scale: 0.8 }}
            transition={{ duration: 0.15 }}
            className="text-[10px] text-[var(--sidebar-foreground)]/60 leading-tight whitespace-nowrap"
          >
            {label}
          </motion.span>
        )}
      </AnimatePresence>
    </div>
  );
}
