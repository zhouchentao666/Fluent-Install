import { useState, useEffect, useCallback } from "react";
import { GetConfig, SetConfig, ApplyWindowEffect, GetLanguage } from "../../bindings/FluentInstallWails/internal/app/app";
import { Events } from "@wailsio/runtime";
import { type Language, DEFAULT_LANGUAGE } from "@/i18n";

export interface SidebarItemConfig {
  id: string;
  visible: boolean;
  order: number;
}

export interface AppConfig {
  theme: "light" | "dark" | "auto";
  accent_color: "black" | "blue" | "purple" | "green" | "orange" | "red" | "pink";
  window_effect: "none" | "acrylic" | "mica" | "custom" | "dynamic";
  font_size: "small" | "medium" | "large";
  custom_bg_path: string;
  custom_bg_overlay_opacity: number;
  custom_bg_blur: number;
  dynamic_bg_path: string;
  dynamic_bg_overlay_opacity: number;
  dynamic_bg_blur: number;
  dynamic_bg_muted: boolean;
  dynamic_bg_volume: number;
  force_unlocker_type: "auto" | "opensteamtools" | "steamtools" | "greenluma";
  language: "system" | Language;
  account_notes: Record<string, string>;
  account_unlock_mode: Record<string, boolean>;
  auto_start: boolean;
  tray_enabled: boolean;
  close_to_tray: boolean;
  auto_check_update: boolean;
  st_fixed: boolean;
  st_fixed_manifest: boolean;
  // 云端安装的 OST 内核版本（"" 表示从未云端安装）
  ost_installed_version: string;
  manifest_source: string;
  manifest_sources: string[];
  manifest_listener: boolean;
  manifest_source_update_mode: "auto" | "never";
  // 侧栏项目配置
  sidebar_items: SidebarItemConfig[];
  // 启动页面配置
  startup_page: "home" | "search";
  // OnlineFix 补丁站代理（"" = 跟随系统代理）
  online_proxy: string;
}

export const DEFAULT_CONFIG: AppConfig = {
  theme: "auto",
  accent_color: "blue",
  window_effect: "acrylic",
  font_size: "medium",
  custom_bg_path: "",
  custom_bg_overlay_opacity: 0.4,
  custom_bg_blur: 0,
  dynamic_bg_path: "",
  dynamic_bg_overlay_opacity: 0.4,
  dynamic_bg_blur: 0,
  dynamic_bg_muted: true,
  dynamic_bg_volume: 0.5,
  force_unlocker_type: "auto",
  language: "system",
  account_notes: {},
  account_unlock_mode: {},
  auto_start: false,
  tray_enabled: true,
  close_to_tray: false,
  auto_check_update: true,
  st_fixed: false,
  st_fixed_manifest: true,
  ost_installed_version: "",
  manifest_source: "",
  manifest_sources: [],
  manifest_listener: false,
  manifest_source_update_mode: "auto",
  // 侧栏项目默认配置
  sidebar_items: [
    { id: "launcher", visible: true, order: 0 },
    { id: "resources", visible: true, order: 1 },
    { id: "drm", visible: true, order: 2 },
    { id: "achievements", visible: true, order: 3 },
    { id: "steamless", visible: true, order: 4 },
    { id: "uplay", visible: true, order: 5 },
    { id: "donate", visible: true, order: 6 },
  ],
  // 启动页面默认配置
  startup_page: "home",
  online_proxy: "",
};

const ACCENT_COLORS: Record<string, string> = {
  black: "0 0% 10%",
  blue: "217 91% 60%",
  purple: "270 60% 55%",
  green: "145 70% 40%",
  orange: "25 95% 53%",
  red: "0 84% 60%",
  pink: "330 80% 60%",
};

const ACCENT_FOREGROUNDS: Record<string, string> = {
  black: "0 0% 100%",
  blue: "0 0% 100%",
  purple: "0 0% 100%",
  green: "0 0% 100%",
  orange: "0 0% 100%",
  red: "0 0% 100%",
  pink: "0 0% 100%",
};

function applyAccentColor(color: string) {
  const value = ACCENT_COLORS[color] || ACCENT_COLORS.blue;
  document.documentElement.style.setProperty("--primary", value);
}

function applyFontSize(size: string) {
  const root = document.documentElement;
  root.classList.remove("text-xs", "text-base", "text-lg");
  switch (size) {
    case "small":
      root.style.fontSize = "13px";
      break;
    case "large":
      root.style.fontSize = "17px";
      break;
    default:
      root.style.fontSize = "15px";
  }
}

function resolveTheme(theme: AppConfig["theme"]) {
  if (theme === "auto") {
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  return theme;
}

function applyTheme(theme: AppConfig["theme"]) {
  const resolved = resolveTheme(theme);
  const root = document.documentElement;
  if (resolved === "dark") {
    root.classList.add("dark");
  } else {
    root.classList.remove("dark");
  }
}

export function useConfig() {
  const [config, setConfigState] = useState<AppConfig>(DEFAULT_CONFIG);
  const [language, setLanguage] = useState<Language>(DEFAULT_LANGUAGE);
  const [loaded, setLoaded] = useState(false);

  const load = useCallback(async () => {
    try {
      const [cfg, resolvedLang] = await Promise.all([GetConfig(), GetLanguage()]);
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
      setConfigState(merged);
      setLanguage((resolvedLang as Language) || DEFAULT_LANGUAGE);
      applyConfig(merged);
    } catch (err) {
      console.error("Failed to load config:", err);
    } finally {
      setLoaded(true);
    }
  }, []);

  const save = useCallback(async (patch: Partial<AppConfig>) => {
    const next = { ...config, ...patch };
    try {
      await SetConfig(next);
      setConfigState(next);
      if (patch.language) {
        const resolved = await GetLanguage();
        setLanguage(resolved as Language);
      }
      applyConfig(next);
    } catch (err) {
      console.error("Failed to save config:", err);
    }
  }, [config]);

  useEffect(() => {
    load();
    const unsub = Events.On("config:changed", (event) => {
      const cfg = event.data as AppConfig;
      setConfigState({ ...DEFAULT_CONFIG, ...cfg });
      applyConfig({ ...DEFAULT_CONFIG, ...cfg });
    });

    const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)");
    const handleSystemThemeChange = () => {
      if (config.theme === "auto") {
        applyTheme("auto");
        ApplyWindowEffect();
      }
    };
    mediaQuery.addEventListener("change", handleSystemThemeChange);

    return () => {
      unsub();
      mediaQuery.removeEventListener("change", handleSystemThemeChange);
    };
  }, [load, config.theme]);

  return { config, loaded, save, reload: load, language };
}

export function applyConfig(cfg: AppConfig) {
  applyTheme(cfg.theme);
  applyAccentColor(cfg.accent_color);
  applyFontSize(cfg.font_size);
}