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
  ShieldKeyhole20Regular,
  ShieldKeyhole20Filled,
  Trophy20Regular,
  Trophy20Filled,
  Games24Regular,
  Games24Filled,
  Settings20Regular,
  Settings20Filled,
  ArrowClockwise20Regular,
  ArrowClockwise20Filled,
  Heart20Regular,
  Heart20Filled,
  Cloud20Regular,
  Cloud20Filled,
  type FluentIcon,
} from "@fluentui/react-icons";
import { useState, useMemo } from "react";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import SponsorDialog from "@/components/SponsorDialog";
import AboutDialog from "@/components/AboutDialog";
import SteamAccountDialog from "@/components/SteamAccountDialog";

interface MenuItem {
  id: string;
  title: string;
  url: string;
  icon: FluentIcon;
  activeIcon: FluentIcon;
}

interface AppSidebarProps {
  useMainBackground?: boolean;
  useDynamicBg?: boolean;
}

export default function AppSidebar({ useMainBackground = false, useDynamicBg = false }: AppSidebarProps) {
  const { language: lang, config } = useConfig();
  const location = useLocation();
  const pathName = location.pathname;
  const [steamDialogOpen, setSteamDialogOpen] = useState(false);

  const mainItems: MenuItem[] = [
    { id: "home", title: t("home", lang), url: "/", icon: Home20Regular, activeIcon: Home20Filled },
    { id: "search", title: t("search", lang), url: "/search", icon: Search20Regular, activeIcon: Search20Filled },
  ];

  const allFeatureItems: MenuItem[] = [
    { id: "launcher", title: t("launcher", lang), url: "/launcher", icon: Games20Regular, activeIcon: Games20Filled },
    { id: "resources", title: t("resources", lang), url: "/resources", icon: Library20Regular, activeIcon: Library20Filled },
    { id: "accountbox", title: t("account_box", lang), url: "/accountbox", icon: Cloud20Regular, activeIcon: Cloud20Filled },
    { id: "cloudsave", title: t("cloud_save", lang), url: "/cloudsave", icon: Cloud20Regular, activeIcon: Cloud20Filled },
    { id: "drm", title: t("drm", lang), url: "/drm", icon: Certificate20Regular, activeIcon: Certificate20Filled },
    { id: "achievements", title: t("achievements", lang), url: "/achievements", icon: Trophy20Regular, activeIcon: Trophy20Filled },
    { id: "steamless", title: t("steamless", lang), url: "/steamless", icon: ShieldKeyhole20Regular, activeIcon: ShieldKeyhole20Filled },
    { id: "uplay", title: t("uplay", lang), url: "/uplay", icon: Games24Regular, activeIcon: Games24Filled },
    { id: "donate", title: t("donate", lang), url: "/donate", icon: Heart20Regular, activeIcon: Heart20Filled },
  ];

  const featureItems = useMemo(() => {
    const sidebarConfig = config.sidebar_items || [];
    const configMap = new Map(sidebarConfig.map((item) => [item.id, item]));

    return allFeatureItems
      .filter((item) => {
        const cfg = configMap.get(item.id);
        return cfg?.visible !== false;
      })
      .sort((a, b) => {
        const aOrder = configMap.get(a.id)?.order ?? 999;
        const bOrder = configMap.get(b.id)?.order ?? 999;
        return aOrder - bOrder;
      });
  }, [config.sidebar_items, lang]);

  const isItemActive = (item: MenuItem) => {
    if (item.url === "/") return pathName === "/";
    return pathName.startsWith(item.url);
  };

  return (
    <aside className={cn(
      "fixed left-0 top-12 h-[calc(100%-3rem)] w-20 flex flex-col z-40 select-none",
      useDynamicBg
        ? "backdrop-blur-[var(--dynamic-bg-blur)]"
        : "backdrop-blur",
      useMainBackground
        ? "bg-[var(--main-background)]"
        : useDynamicBg
          ? "bg-white/[var(--dynamic-bg-alpha)] dark:bg-black/[var(--dynamic-bg-alpha)]"
          : "bg-[var(--sidebar)]"
    )}>
      <div className="flex-1 overflow-y-auto py-2 px-1 custom-scrollbar">
        <nav className="flex flex-col gap-1">
          {mainItems.map((item) => (
            <SidebarMenuItem
              key={item.url}
              item={item}
              active={isItemActive(item)}
            />
          ))}

          <div className="h-px bg-black/5 dark:bg-white/10 mx-2 my-1 shrink-0" />

          {featureItems.map((item) => (
            <SidebarMenuItem
              key={item.url}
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
            label={t("restart_steam", lang)}
            active={false}
          />
        </button>
        <Link to="/settings" draggable={false}>
          <SidebarButton
            icon={<Settings20Regular className="size-5" />}
            activeIcon={<Settings20Filled className="size-5" />}
            label={t("settings", lang)}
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
          className="absolute left-0 bg-primary w-1 h-6 rounded-full z-10"
          style={{ top: "calc(50% - 12px)" }}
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