import { useState, useEffect, useCallback } from "react";
import { GetConfig, SetConfig, ApplyWindowEffect } from "../../bindings/FluentInstallWails/app";
import { Events } from "@wailsio/runtime";

export interface AppConfig {
  theme: "light" | "dark" | "auto";
  accent_color: "black" | "blue" | "purple" | "green" | "orange" | "red" | "pink";
  window_effect: "none" | "acrylic" | "custom";
  font_size: "small" | "medium" | "large";
  custom_bg_path: string;
  custom_bg_overlay_opacity: number;
  custom_bg_blur: number;
  force_unlocker_type: "auto" | "opensteamtools" | "steamtools" | "greenluma";
}

export const DEFAULT_CONFIG: AppConfig = {
  theme: "light",
  accent_color: "blue",
  window_effect: "acrylic",
  font_size: "medium",
  custom_bg_path: "",
  custom_bg_overlay_opacity: 0.4,
  custom_bg_blur: 0,
  force_unlocker_type: "auto",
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
  const [loaded, setLoaded] = useState(false);

  const load = useCallback(async () => {
    try {
      const cfg = await GetConfig();
      const merged: AppConfig = {
        theme: (cfg.theme as AppConfig["theme"]) || DEFAULT_CONFIG.theme,
        accent_color: (cfg.accent_color as AppConfig["accent_color"]) || DEFAULT_CONFIG.accent_color,
        window_effect: (cfg.window_effect as AppConfig["window_effect"]) || DEFAULT_CONFIG.window_effect,
        font_size: (cfg.font_size as AppConfig["font_size"]) || DEFAULT_CONFIG.font_size,
        custom_bg_path: cfg.custom_bg_path ?? DEFAULT_CONFIG.custom_bg_path,
        custom_bg_overlay_opacity: cfg.custom_bg_overlay_opacity ?? DEFAULT_CONFIG.custom_bg_overlay_opacity,
        custom_bg_blur: cfg.custom_bg_blur ?? DEFAULT_CONFIG.custom_bg_blur,
        force_unlocker_type: (cfg.force_unlocker_type as AppConfig["force_unlocker_type"]) || DEFAULT_CONFIG.force_unlocker_type,
      };
      setConfigState(merged);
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

  return { config, loaded, save, reload: load };
}

export function applyConfig(cfg: AppConfig) {
  applyTheme(cfg.theme);
  applyAccentColor(cfg.accent_color);
  applyFontSize(cfg.font_size);
}
