import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { useEffect } from "react";
import RootLayout from "./layouts/RootLayout";
import HomePage from "./pages/HomePage";
import SearchPage from "./pages/SearchPage";
import SettingsPage from "./pages/SettingsPage";
import { GetConfig } from "../bindings/FluentInstallWails/app";
import { applyConfig, DEFAULT_CONFIG, type AppConfig } from "./hooks/useConfig";

const router = createMemoryRouter([
  {
    path: "/",
    element: <RootLayout />,
    children: [
      { index: true, element: <HomePage /> },
      { path: "search", element: <SearchPage /> },
      { path: "launcher", element: <HomePage /> },
      { path: "resources", element: <HomePage /> },
      { path: "drm", element: <HomePage /> },
      { path: "settings", element: <SettingsPage /> },
    ],
  },
]);

export default function App() {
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
      };
      applyConfig(merged);
    });
  }, []);

  return <RouterProvider router={router} />;
}
