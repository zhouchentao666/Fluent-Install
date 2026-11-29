import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { useEffect } from "react";
import RootLayout from "./layouts/RootLayout";
import HomePage from "./pages/HomePage";
import SearchPage from "./pages/SearchPage";
import LauncherPage from "./pages/LauncherPage";
import DrmPage from "./pages/DrmPage";
import SteamlessPage from "./pages/SteamlessPage";
import UplayPage from "./pages/UplayPage";
import ResourcePage from "./pages/ResourcePage";
import SettingsPage from "./pages/SettingsPage";
import DonatePage from "./pages/DonatePage";
import AccountBoxPage from "./pages/AccountBoxPage";
import CloudSavePage from "./pages/CloudSavePage";
import AchievementPage from "./pages/AchievementPage";
import UnlockLogWindow from "./components/UnlockLogWindow";
import GetManifestLogWindow from "./components/GetManifestLogWindow";
import KernelSelectWindow from "./components/KernelSelectWindow";
import { GetConfig } from "../bindings/FluentInstallWails/internal/app/app";
import { applyConfig, DEFAULT_CONFIG, type AppConfig, type SidebarItemConfig } from "./hooks/useConfig";

const router = createMemoryRouter([
  {
    path: "/",
    element: <RootLayout />,
    children: [
      { index: true, element: <HomePage /> },
      { path: "search", element: <SearchPage /> },
      { path: "launcher", element: <LauncherPage /> },
      { path: "resources", element: <ResourcePage /> },
      { path: "drm", element: <DrmPage /> },
      { path: "steamless", element: <SteamlessPage /> },
      { path: "uplay", element: <UplayPage /> },
      { path: "donate", element: <DonatePage /> },
      { path: "accountbox", element: <AccountBoxPage /> },
      { path: "cloudsave", element: <CloudSavePage /> },
      { path: "achievements", element: <AchievementPage /> },
      { path: "settings", element: <SettingsPage /> },
    ],
  },
]);

export default function App() {
  // When launched as a dedicated log window (?view=unlocklog&appid=...), render
  // only the standalone log view instead of the full application shell.
  const view = new URLSearchParams(window.location.search).get("view");
  if (view === "unlocklog") {
    return <UnlockLogWindow />;
  }
  if (view === "manifestlog") {
    return <GetManifestLogWindow />;
  }
  if (view === "kernelselect") {
    return <KernelSelectWindow />;
  }

  useEffect(() => {
    GetConfig().then((cfg) => {
      const merged: AppConfig = {
        theme: (cfg.theme as AppConfig["theme"]) || DEFAULT_CONFIG.theme,
        accent_color: (cfg.accent_color as AppConfig["accent_color"]) || DEFAULT_CONFIG.accent_color,
        window_effect: (cfg.window_effect as AppConfig["window_effect"]) || DEFAULT_CONFIG.window_effect,
        font_size: (cfg.font_size as AppConfig["font_size"]) || DEFAULT_CONFIG.font_size,
        custom_bg_path: cfg.custom_bg_path ?? DEFAULT_CONFIG.custom_bg_path,
        custom_bg_overlay_opacity: cfg.custom_bg_overlay_opacity ?? DEFAULT_CONFIG.custom_bg_overlay_opacity,
        custom_bg_blur: cfg.custom_bg_blur ?? DEFAULT_CONFIG.custom_bg_blur,
        dynamic_bg_path: cfg.dynamic_bg_path ?? DEFAULT_CONFIG.dynamic_bg_path,
        dynamic_bg_overlay_opacity: cfg.dynamic_bg_overlay_opacity ?? DEFAULT_CONFIG.dynamic_bg_overlay_opacity,
        dynamic_bg_blur: cfg.dynamic_bg_blur ?? DEFAULT_CONFIG.dynamic_bg_blur,
        dynamic_bg_muted: cfg.dynamic_bg_muted ?? DEFAULT_CONFIG.dynamic_bg_muted,
        dynamic_bg_volume: cfg.dynamic_bg_volume ?? DEFAULT_CONFIG.dynamic_bg_volume,
        force_unlocker_type: (cfg.force_unlocker_type as AppConfig["force_unlocker_type"]) || DEFAULT_CONFIG.force_unlocker_type,
        language: (cfg.language as AppConfig["language"]) || DEFAULT_CONFIG.language,
        account_notes: (cfg.account_notes as Record<string, string>) || DEFAULT_CONFIG.account_notes,
        account_unlock_mode: (cfg.account_unlock_mode as Record<string, boolean>) || DEFAULT_CONFIG.account_unlock_mode,
        auto_start: cfg.auto_start ?? DEFAULT_CONFIG.auto_start,
        tray_enabled: cfg.tray_enabled ?? DEFAULT_CONFIG.tray_enabled,
        close_to_tray: cfg.close_to_tray ?? DEFAULT_CONFIG.close_to_tray,
        auto_check_update: cfg.auto_check_update ?? DEFAULT_CONFIG.auto_check_update,
        st_fixed: cfg.st_fixed ?? DEFAULT_CONFIG.st_fixed,
        st_fixed_manifest: cfg.st_fixed_manifest ?? DEFAULT_CONFIG.st_fixed_manifest,
        ost_installed_version: cfg.ost_installed_version ?? DEFAULT_CONFIG.ost_installed_version,
        manifest_source: cfg.manifest_source ?? DEFAULT_CONFIG.manifest_source,
        manifest_sources: (cfg.manifest_sources as string[]) ?? DEFAULT_CONFIG.manifest_sources,
        manifest_listener: cfg.manifest_listener ?? DEFAULT_CONFIG.manifest_listener,
        manifest_source_update_mode: (cfg.manifest_source_update_mode as AppConfig["manifest_source_update_mode"]) ?? DEFAULT_CONFIG.manifest_source_update_mode,
        sidebar_items: (cfg.sidebar_items as SidebarItemConfig[]) ?? DEFAULT_CONFIG.sidebar_items,
        startup_page: (cfg.startup_page as AppConfig["startup_page"]) ?? DEFAULT_CONFIG.startup_page,
        online_proxy: cfg.online_proxy ?? DEFAULT_CONFIG.online_proxy,
      };
      applyConfig(merged);
    });
  }, []);

  return <RouterProvider router={router} />;
}