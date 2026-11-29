import SettingsExpandar, {
  SettingsExpandarDetail,
} from "@/components/settings/SettingsExpandar";
import WinUISelect from "@/components/settings/WinUISelect";
import { Palette, Type, Info, RefreshCw, Image, Cpu, Sun, Moon, Monitor, Aperture, Globe, Power, Rss, ListPlus, Trash2, Plus, FolderOpen, GripVertical, Clock, Sparkles, Video } from "lucide-react";
import { useConfig, type AppConfig, type SidebarItemConfig } from "@/hooks/useConfig";
import FluentSwitch from "@/components/FluentSwitch";
import { winuiConfirm } from "@/components/WinUIContentDialog";
import {
  SelectCustomBackground,
  SelectDynamicBackground,
  RemoveDynamicBackground,
  GetDynamicBackgroundURL,
  GetAppVersion,
  GetOSTKernelStatus,
  InstallOSTKernel,
  UninstallOSTKernel,
  RestartSteam,
  SetAutoStart,
  SetTrayEnabled,
  SetCloseToTray,
  GetAutoStartStatus,
  SetManifestListener,
  GetSteamPathInfo,
  SetCustomSteamPath,
  SetOstLuaPath,
  SelectFolder,
  PurgeSteam,
  GetSteamPurgePreview,
  CheckOSTUpdate,
  UpdateOSTKernel,
  SwitchOSTInjectionMode,
  GetOSTInjectionMode,
  ScanForeignKernels,
  PurifyForeignKernels,
} from "../../bindings/FluentInstallWails/internal/app/app";
import type { OSTKernelStatus, OSTKernelResult, OSTRemoteInfo, ForeignKernelResult } from "../../bindings/FluentInstallWails/internal/app/models";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import { t, LANGUAGE_LABELS } from "@/i18n";
import {
  Games20Regular,
  Library20Regular,
  Certificate20Regular,
  ShieldKeyhole20Regular,
  Trophy20Regular,
  Games24Regular,
  Heart20Regular,
  Home20Regular,
  Search20Regular,
} from "@fluentui/react-icons";
import * as $models from "../../bindings/FluentInstallWails/internal/app/models";
import { Reorder } from "framer-motion";

const THEME_OPTIONS: { value: AppConfig["theme"]; labelKey: Parameters<typeof t>[0]; icon: React.ReactNode }[] = [
  { value: "light", labelKey: "theme_light", icon: <Sun className="w-3.5 h-3.5" /> },
  { value: "dark", labelKey: "theme_dark", icon: <Moon className="w-3.5 h-3.5" /> },
  { value: "auto", labelKey: "theme_auto", icon: <Monitor className="w-3.5 h-3.5" /> },
];

const ACCENT_OPTIONS: { value: AppConfig["accent_color"]; labelKey: Parameters<typeof t>[0]; color: string }[] = [
  { value: "black", labelKey: "accent_black", color: "hsl(0 0% 10%)" },
  { value: "blue", labelKey: "accent_blue", color: "hsl(217 91% 60%)" },
  { value: "purple", labelKey: "accent_purple", color: "hsl(270 60% 55%)" },
  { value: "green", labelKey: "accent_green", color: "hsl(145 70% 40%)" },
  { value: "orange", labelKey: "accent_orange", color: "hsl(25 95% 53%)" },
  { value: "red", labelKey: "accent_red", color: "hsl(0 84% 60%)" },
  { value: "pink", labelKey: "accent_pink", color: "hsl(330 80% 60%)" },
];

const WINDOW_EFFECT_OPTIONS: { value: AppConfig["window_effect"]; labelKey: Parameters<typeof t>[0] }[] = [
  { value: "none", labelKey: "effect_none" },
  { value: "acrylic", labelKey: "effect_acrylic" },
  { value: "mica", labelKey: "effect_mica" },
  { value: "custom", labelKey: "effect_custom_bg" },
  { value: "dynamic", labelKey: "effect_dynamic_bg" },
];

const FONT_SIZE_OPTIONS: { value: AppConfig["font_size"]; labelKey: Parameters<typeof t>[0] }[] = [
  { value: "small", labelKey: "font_small" },
  { value: "medium", labelKey: "font_medium" },
  { value: "large", labelKey: "font_large" },
];

const UNLOCKER_OPTIONS: { value: AppConfig["force_unlocker_type"]; labelKey: Parameters<typeof t>[0] }[] = [
  { value: "auto", labelKey: "auto_detect" },
  { value: "opensteamtools", labelKey: "force_opensteamtools" },
  { value: "steamtools", labelKey: "force_steamtools" },
  { value: "greenluma", labelKey: "force_greenluma" },
];

const LANGUAGE_OPTIONS: { value: AppConfig["language"]; label: string }[] = [
  { value: "system", label: LANGUAGE_LABELS.system },
  { value: "zh_CN", label: LANGUAGE_LABELS.zh_CN },
  { value: "en_US", label: LANGUAGE_LABELS.en_US },
  { value: "zh_TW", label: LANGUAGE_LABELS.zh_TW },
];

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(max, value));
}

interface SegmentedControlProps<T extends string> {
  value: T;
  options: { value: T; label: string; icon?: React.ReactNode }[];
  onChange: (value: T) => void;
}

function SegmentedControl<T extends string>({ value, options, onChange }: SegmentedControlProps<T>) {
  return (
    <div className="flex items-center gap-1 p-1 rounded-lg bg-black/5 dark:bg-white/5 border border-black/5 dark:border-white/10">
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          onClick={() => onChange(option.value)}
          className={cn(
            "flex items-center gap-1.5 px-2.5 h-7 rounded-md text-xs font-medium transition-all",
            value === option.value
              ? "bg-white dark:bg-white/15 text-primary shadow-sm"
              : "text-foreground/70 hover:text-foreground hover:bg-black/5 dark:hover:bg-white/5"
          )}
        >
          {option.icon}
          <span>{option.label}</span>
        </button>
      ))}
    </div>
  );
}

const SIDEBAR_ITEM_CONFIG: Record<string, { icon: React.ReactNode; labelKey: Parameters<typeof t>[0] }> = {
  launcher: { icon: <Games20Regular className="w-4 h-4" />, labelKey: "launcher" },
  resources: { icon: <Library20Regular className="w-4 h-4" />, labelKey: "resources" },
  drm: { icon: <Certificate20Regular className="w-4 h-4" />, labelKey: "drm" },
  achievements: { icon: <Trophy20Regular className="w-4 h-4" />, labelKey: "achievements" },
  steamless: { icon: <ShieldKeyhole20Regular className="w-4 h-4" />, labelKey: "steamless" },
  uplay: { icon: <Games24Regular className="w-4 h-4" />, labelKey: "uplay" },
  donate: { icon: <Heart20Regular className="w-4 h-4" />, labelKey: "donate" },
};

function SidebarSettings() {
  const { config, save, language: lang } = useConfig();
  const [items, setItems] = useState<SidebarItemConfig[]>([]);

  useEffect(() => {
    const sorted = [...config.sidebar_items].sort((a, b) => a.order - b.order);
    setItems(sorted);
  }, [config.sidebar_items]);

  const handleReorder = (newItems: SidebarItemConfig[]) => {
    const reordered = newItems.map((item, index) => ({
      ...item,
      order: index,
    }));
    setItems(reordered);
    save({ sidebar_items: reordered });
  };

  const handleToggle = (id: string, visible: boolean) => {
    const updated = items.map((item) =>
      item.id === id ? { ...item, visible } : item
    );
    setItems(updated);
    save({ sidebar_items: updated });
  };

  return (
    <Reorder.Group
      axis="y"
      values={items}
      onReorder={handleReorder}
      className="space-y-2"
    >
      {items.map((item) => {
        const config_item = SIDEBAR_ITEM_CONFIG[item.id];
        if (!config_item) return null;

        return (
          <Reorder.Item
            key={item.id}
            value={item}
            className="flex items-center justify-between py-2 px-3 bg-white/30 dark:bg-black/30 rounded-lg border border-black/5 dark:border-white/5 cursor-move"
          >
            <div className="flex items-center gap-3">
              <GripVertical className="w-4 h-4 text-muted-foreground" />
              <div className="flex items-center gap-2">
                {config_item.icon}
                <span className="text-sm">{t(config_item.labelKey, lang)}</span>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <FluentSwitch
                checked={item.visible}
                onChange={(checked) => handleToggle(item.id, checked)}
              />
              <span className="text-xs text-muted-foreground w-8">
                {item.visible ? t("sidebar_show", lang) : t("sidebar_hide", lang)}
              </span>
            </div>
          </Reorder.Item>
        );
      })}
    </Reorder.Group>
  );
}

export default function SettingsPage() {
  const { config, loaded, save, language: lang } = useConfig();
  const [previewUrl, setPreviewUrl] = useState<string>("");
  const [dynamicPreviewUrl, setDynamicPreviewUrl] = useState<string>("");
  const [version, setVersion] = useState<string>("");
  const [ostStatus, setOstStatus] = useState<OSTKernelStatus | null>(null);
  const [ostLoading, setOstLoading] = useState(false);
  const [ostMessage, setOstMessage] = useState<string>("");
  const [ostRemote, setOstRemote] = useState<OSTRemoteInfo | null>(null);
  const [ostUpdateLoading, setOstUpdateLoading] = useState(false);
  const [ostMode, setOstMode] = useState<string>("dwmapi");
  const [foreignRes, setForeignRes] = useState<ForeignKernelResult | null>(null);
  const [foreignLoading, setForeignLoading] = useState(false);
  const [autoStart, setAutoStart] = useState(config.auto_start);
  const [systemTrayLoading, setSystemTrayLoading] = useState(false);
  const [newSource, setNewSource] = useState("");
  const [listenerMessage, setListenerMessage] = useState("");
  const [purgeDialogOpen, setPurgeDialogOpen] = useState(false);
  const [purgePreview, setPurgePreview] = useState<{ will_keep: string[]; will_remove: string[]; steam_path: string } | null>(null);
  const [purgeLoading, setPurgeLoading] = useState(false);
  const [purgeMessage, setPurgeMessage] = useState("");

  // Built-in manifest sources offered for the manifest source manager.
  const BUILTIN_SOURCES = [
    { value: "github:Auiowu/ManifestAutoUpdate", label: "GitHub: Auiowu/ManifestAutoUpdate" },
    { value: "github:zhouchentao666/ManifestHubFork", label: "GitHub: zhouchentao666/ManifestHubFork" },
    { value: "github:satisl/MAU", label: "GitHub: satisl/MAU" },
    { value: "github:SteamAutoCracks/ManifestHub", label: "GitHub: SteamAutoCracks/ManifestHub" },
  ];

  // Whether the active kernel is SteamTools / OpenSteamTools (not GreenLuma).
  const kernelSupportsVersion = config.force_unlocker_type !== "greenluma";

  useEffect(() => {
    GetAppVersion().then(setVersion);
  }, []);

  useEffect(() => {
    GetAutoStartStatus().then((enabled) => setAutoStart(Boolean(enabled)));
  }, []);

  useEffect(() => {
    refreshOstStatus();
  }, []);

  // Load the current dynamic wallpaper preview when that effect is selected.
  useEffect(() => {
    if (config.window_effect !== "dynamic") {
      setDynamicPreviewUrl("");
      return;
    }
    let cancelled = false;
    GetDynamicBackgroundURL().then((url) => {
      if (!cancelled) setDynamicPreviewUrl(url);
    });
    return () => {
      cancelled = true;
    };
  }, [config.window_effect, config.dynamic_bg_path]);

  const refreshOstStatus = async () => {
    try {
      const status = (await GetOSTKernelStatus()) as OSTKernelStatus;
      setOstStatus(status);
      if (status.injection_mode) setOstMode(status.injection_mode);
    } catch {
      setOstStatus(null);
    }
  };

  const handleOstInstall = async () => {
    setOstLoading(true);
    setOstMessage("");
    try {
      let res = (await InstallOSTKernel(false)) as OSTKernelResult;
      if (!res.success && ostStatus?.steam_running) {
        const ok = await winuiConfirm(t("ost_kernel_close_steam_confirm", lang));
        if (ok) {
          res = (await InstallOSTKernel(true)) as OSTKernelResult;
        }
      }
      setOstMessage(res.message);
      await refreshOstStatus();
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setOstLoading(false);
    }
  };

  const handleOstUninstall = async () => {
    setOstLoading(true);
    setOstMessage("");
    try {
      let res = (await UninstallOSTKernel(false)) as OSTKernelResult;
      if (!res.success && ostStatus?.steam_running) {
        const ok = await winuiConfirm(t("ost_kernel_close_steam_confirm", lang));
        if (ok) {
          res = (await UninstallOSTKernel(true)) as OSTKernelResult;
        }
      }
      setOstMessage(res.message);
      await refreshOstStatus();
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setOstLoading(false);
    }
  };

  const handleOstCheckUpdate = async () => {
    setOstUpdateLoading(true);
    setOstMessage("");
    try {
      const info = (await CheckOSTUpdate()) as OSTRemoteInfo;
      setOstRemote(info);
      if (info.error) {
        setOstMessage(info.error);
      }
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setOstUpdateLoading(false);
    }
  };

  const handleOstUpdate = async () => {
    setOstUpdateLoading(true);
    setOstMessage("");
    try {
      let res = (await UpdateOSTKernel(false)) as OSTKernelResult;
      if (!res.success && ostStatus?.steam_running) {
        const ok = await winuiConfirm(t("ost_kernel_close_steam_confirm", lang));
        if (ok) {
          res = (await UpdateOSTKernel(true)) as OSTKernelResult;
        }
      }
      setOstMessage(res.message);
      setOstRemote((prev) => (prev ? { ...prev, has_update: false, local_version: res.success ? (ostRemote?.remote_version || prev.local_version) : prev.local_version } : prev));
      await refreshOstStatus();
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setOstUpdateLoading(false);
    }
  };

  const handleOstSwitchMode = async (mode: string) => {
    setOstLoading(true);
    setOstMessage("");
    try {
      const res = (await SwitchOSTInjectionMode(mode)) as OSTKernelResult;
      setOstMessage(res.message);
      if (res.success) setOstMode(mode);
      await refreshOstStatus();
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setOstLoading(false);
    }
  };

  const handleScanForeign = async () => {
    setForeignLoading(true);
    setOstMessage("");
    try {
      const res = (await ScanForeignKernels()) as ForeignKernelResult;
      setForeignRes(res);
    } catch (err) {
      setForeignRes({ found: [], removed: 0, failed: [String(err)] });
    } finally {
      setForeignLoading(false);
    }
  };

  const handlePurifyForeign = async () => {
    if (!foreignRes?.found?.length) return;
    const names = foreignRes.found.map((f) => f.relative_path).join("\n");
    const ok = await winuiConfirm(t("ost_kernel_purify_confirm", lang).replace("{0}", names));
    if (!ok) return;
    setForeignLoading(true);
    setOstMessage("");
    try {
      const res = (await PurifyForeignKernels(foreignRes.found.map((f) => f.relative_path))) as ForeignKernelResult;
      setForeignRes(res);
      const failed = res.failed ?? [];
      setOstMessage(
        failed.length
          ? t("ost_kernel_purify_partial", lang)
              .replace("{0}", String(res.removed))
              .replace("{1}", String(failed.length))
              .replace("{2}", failed.join("\n"))
          : t("ost_kernel_purify_done", lang).replace("{0}", String(res.removed))
      );
      await refreshOstStatus();
    } catch (err) {
      setOstMessage(String(err));
    } finally {
      setForeignLoading(false);
    }
  };

  const handleRestartSteam = async () => {
    try {
      await RestartSteam();
      setOstMessage("Steam 已重启");
    } catch (err) {
      setOstMessage("重启 Steam 失败: " + String(err));
    }
  };

  const openPurgeDialog = async () => {
    setPurgeDialogOpen(true);
    setPurgePreview(null);
    setPurgeMessage("");
    try {
      const preview = (await GetSteamPurgePreview()) as any;
      if (preview.success) {
        setPurgePreview({
          will_keep: preview.will_keep || [],
          will_remove: preview.will_remove || [],
          steam_path: preview.steam_path || "",
        });
      } else {
        setPurgeMessage(preview.message || t("steam_purge_preview_failed", lang));
      }
    } catch (err) {
      setPurgeMessage(String(err));
    }
  };

  const handlePurgeSteam = async () => {
    setPurgeLoading(true);
    setPurgeMessage("");
    try {
      const res = (await PurgeSteam()) as any;
      setPurgeMessage(res.message || "");
      if (res.success) {
        setTimeout(() => setPurgeDialogOpen(false), 2000);
      }
    } catch (err) {
      setPurgeMessage(String(err));
    } finally {
      setPurgeLoading(false);
    }
  };

  const handleAutoStartChange = async (enabled: boolean) => {
    setSystemTrayLoading(true);
    try {
      await SetAutoStart(enabled);
      setAutoStart(enabled);
      await save({ auto_start: enabled });
    } catch (err) {
      console.error("Failed to set auto start:", err);
    } finally {
      setSystemTrayLoading(false);
    }
  };

  const handleTrayEnabledChange = async (enabled: boolean) => {
    setSystemTrayLoading(true);
    try {
      await SetTrayEnabled(enabled);
      if (!enabled) {
        await SetCloseToTray(false);
      }
    } catch (err) {
      console.error("Failed to set tray enabled:", err);
    } finally {
      setSystemTrayLoading(false);
    }
  };

  const handleCloseToTrayChange = async (enabled: boolean) => {
    setSystemTrayLoading(true);
    try {
      await SetCloseToTray(enabled);
    } catch (err) {
      console.error("Failed to set close to tray:", err);
    } finally {
      setSystemTrayLoading(false);
    }
  };

  const handleAutoCheckUpdateChange = async (enabled: boolean) => {
    await save({ auto_check_update: enabled });
  };

  const handleCheckUpdate = () => {
    // Delegated to RootLayout which owns the update dialog / toast.
    window.dispatchEvent(new CustomEvent("fi:check-update"));
  };

  if (!loaded) {
    return (
      <div className="w-full h-full flex items-center justify-center text-muted-foreground">
        {t("loading", lang)}
      </div>
    );
  }

  const addCustomSource = async () => {
    const v = newSource.trim();
    if (!v) return;
    const existing = config.manifest_sources || [];
    if (existing.includes(v)) {
      setNewSource("");
      return;
    }
    await save({ manifest_sources: [...existing, v] });
    setNewSource("");
  };

  const removeCustomSource = async (src: string) => {
    const next = (config.manifest_sources || []).filter((s) => s !== src);
    const patch: Partial<AppConfig> = { manifest_sources: next };
    if (config.manifest_source === src) {
      patch.manifest_source = "";
    }
    await save(patch);
  };

  const selectManifestSource = async (src: string) => {
    await save({ manifest_source: src });
  };

  const handleManifestListenerChange = async (enabled: boolean) => {
    setListenerMessage("");
    try {
      await SetManifestListener(enabled);
    } catch (err) {
      setListenerMessage(String(err));
    }
  };

  const handleManifestSourceUpdateModeChange = async (mode: "auto" | "never") => {
    await save({ manifest_source_update_mode: mode });
  };

  const handleSelectBackground = async () => {
    const url = await SelectCustomBackground();
    if (url) {
      setPreviewUrl(url);
    }
  };

  const handleSelectDynamicBackground = async (e?: React.MouseEvent) => {
    e?.stopPropagation();
    const url = await SelectDynamicBackground();
    if (url) {
      setDynamicPreviewUrl(url);
    }
  };

  const handleRemoveDynamicBackground = async (e?: React.MouseEvent) => {
    e?.stopPropagation();
    await RemoveDynamicBackground();
    setDynamicPreviewUrl("");
  };

  const showCustomBgSettings = config.window_effect === "custom";
  const showDynamicBgSettings = config.window_effect === "dynamic";

  const themeOptions = THEME_OPTIONS.map((o) => ({ ...o, label: t(o.labelKey, lang) }));
  const windowEffectOptions = WINDOW_EFFECT_OPTIONS.map((o) => ({ ...o, label: t(o.labelKey, lang) }));
  const fontSizeOptions = FONT_SIZE_OPTIONS.map((o) => ({ ...o, label: t(o.labelKey, lang) }));
  const unlockerOptions = UNLOCKER_OPTIONS.map((o) => ({ ...o, label: t(o.labelKey, lang) }));
  const accentOptions = ACCENT_OPTIONS.map((o) => ({ ...o, label: t(o.labelKey, lang) }));

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-6 overflow-y-auto custom-scrollbar">
      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">{t("settings_general", lang)}</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title={t("language", lang)}
            subtitle={t("language_hint", lang)}
            icon={<Globe className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.language}
                options={LANGUAGE_OPTIONS}
                onChange={(value) => save({ language: value })}
              />
            }
          />

          <SettingsExpandar
            title={t("startup_page", lang)}
            subtitle={t("startup_page_hint", lang)}
            icon={<Home20Regular className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.startup_page}
                options={[
                  { value: "home", label: t("home", lang), icon: <Home20Regular className="w-3.5 h-3.5" /> },
                  { value: "search", label: t("search", lang), icon: <Search20Regular className="w-3.5 h-3.5" /> },
                ]}
                onChange={(value) => save({ startup_page: value })}
              />
            }
          />
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">{t("settings_system", lang)}</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title={t("auto_start", lang)}
            subtitle={t("auto_start_hint", lang)}
            icon={<Power className="w-5 h-5 text-foreground/70" />}
            trailing={
              <FluentSwitch
                checked={autoStart}
                onChange={handleAutoStartChange}
              />
            }
          />

          <SettingsExpandar
            title={t("tray_enabled", lang)}
            subtitle={t("tray_enabled_hint", lang)}
            icon={<Monitor className="w-5 h-5 text-foreground/70" />}
            trailing={
              <FluentSwitch
                checked={config.tray_enabled}
                onChange={handleTrayEnabledChange}
              />
            }
          />

          <SettingsExpandar
            title={t("close_to_tray", lang)}
            subtitle={t("close_to_tray_hint", lang)}
            icon={<Monitor className="w-5 h-5 text-foreground/70" />}
            trailing={
              <FluentSwitch
                checked={config.close_to_tray}
                onChange={handleCloseToTrayChange}
                disabled={!config.tray_enabled}
              />
            }
          />

          <SettingsExpandar
            title={t("steam_path_settings", lang)}
            subtitle={t("steam_path_settings_hint", lang)}
            icon={<FolderOpen className="w-5 h-5 text-foreground/70" />}
          >
            <SteamPathSettings />
          </SettingsExpandar>

          <SettingsExpandar
            title={t("steam_purge", lang)}
            subtitle={t("steam_purge_hint", lang)}
            icon={<Sparkles className="w-5 h-5 text-foreground/70" />}
            trailing={
              <button
                type="button"
                onClick={openPurgeDialog}
                className="flex items-center gap-1.5 h-8 px-3 rounded-md text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Sparkles className="w-4 h-4" />
                {t("steam_purge_btn", lang)}
              </button>
            }
          />
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">{t("settings_personalization", lang)}</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title={t("theme_mode", lang)}
            subtitle={t("theme_mode_hint", lang)}
            icon={<Palette className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.theme}
                options={themeOptions}
                onChange={(value) => save({ theme: value })}
              />
            }
          />

          <SettingsExpandar
            title={t("theme_color", lang)}
            subtitle={t("theme_color_hint", lang)}
            icon={<Aperture className="w-5 h-5 text-foreground/70" />}
            trailing={
              <div className="flex items-center gap-1.5">
                {accentOptions.map((option) => (
                  <button
                    key={option.value}
                    type="button"
                    title={option.label}
                    onClick={() => save({ accent_color: option.value })}
                    className={cn(
                      "w-6 h-6 rounded-full border-2 transition-all",
                      config.accent_color === option.value
                        ? "border-primary scale-110"
                        : "border-transparent hover:scale-105"
                    )}
                    style={{ backgroundColor: option.color }}
                  />
                ))}
              </div>
            }
          />

          <SettingsExpandar
            title={t("window_effect", lang)}
            subtitle={t("window_effect_hint", lang)}
            icon={<Palette className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.window_effect}
                options={windowEffectOptions}
                onChange={(value) => save({ window_effect: value })}
              />
            }
          />

          {showCustomBgSettings && (
            <SettingsExpandar
              title={t("custom_bg_settings", lang)}
              subtitle={t("custom_bg_settings", lang)}
              icon={<Image className="w-5 h-5 text-foreground/70" />}
              trailing={
                <button
                  type="button"
                  onClick={handleSelectBackground}
                  className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                >
                  <Image className="w-4 h-4" />
                  {config.custom_bg_path ? t("change_image", lang) : t("choose_image", lang)}
                </button>
              }
            >
              {(previewUrl || config.custom_bg_path) && (
                <div className="w-full h-24 rounded-lg overflow-hidden border border-white/30 dark:border-white/10 bg-black/5 dark:bg-white/5">
                  <img
                    src={previewUrl || undefined}
                    alt=""
                    className="w-full h-full object-cover"
                  />
                </div>
              )}
              <SettingsExpandarDetail
                desc={`${t("custom_bg_opacity", lang)} ${Math.round(config.custom_bg_overlay_opacity * 100)}%`}
                trailing={
                  <input
                    type="range"
                    min={0}
                    max={1}
                    step={0.05}
                    value={config.custom_bg_overlay_opacity}
                    onChange={(e) =>
                      save({
                        custom_bg_overlay_opacity: clamp(parseFloat(e.target.value), 0, 1),
                      })
                    }
                    className="w-32 accent-primary"
                  />
                }
              />
              <SettingsExpandarDetail
                desc={`${t("custom_bg_blur", lang)} ${config.custom_bg_blur}px`}
                trailing={
                  <input
                    type="range"
                    min={0}
                    max={20}
                    step={1}
                    value={config.custom_bg_blur}
                    onChange={(e) =>
                      save({
                        custom_bg_blur: clamp(parseInt(e.target.value, 10), 0, 20),
                      })
                    }
                    className="w-32 accent-primary"
                  />
                }
              />
            </SettingsExpandar>
          )}

          {showDynamicBgSettings && (
            <SettingsExpandar
              title={t("dynamic_bg_settings", lang)}
              subtitle={t("dynamic_bg_settings_hint", lang)}
              icon={<Video className="w-5 h-5 text-foreground/70" />}
              trailing={
                <div className="flex items-center gap-2">
                  {config.dynamic_bg_path && (
                    <button
                      type="button"
                      onClick={handleRemoveDynamicBackground}
                      className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-red-500/20 dark:hover:bg-red-500/20 transition-colors"
                    >
                      <Trash2 className="w-4 h-4" />
                      {t("remove_video", lang)}
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={handleSelectDynamicBackground}
                    className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                  >
                    <Video className="w-4 h-4" />
                    {config.dynamic_bg_path ? t("change_video", lang) : t("choose_video", lang)}
                  </button>
                </div>
              }
            >
              {dynamicPreviewUrl && (
                <div className="w-full h-32 rounded-lg overflow-hidden border border-white/30 dark:border-white/10 bg-black/5 dark:bg-white/5">
                  <video
                    src={dynamicPreviewUrl}
                    className="w-full h-full object-cover"
                    autoPlay
                    loop
                    muted
                    playsInline
                  />
                </div>
              )}
              <SettingsExpandarDetail
                desc={`${t("dynamic_bg_opacity", lang)} ${Math.round(config.dynamic_bg_overlay_opacity * 100)}%`}
                trailing={
                  <input
                    type="range"
                    min={0}
                    max={1}
                    step={0.05}
                    value={config.dynamic_bg_overlay_opacity}
                    onChange={(e) =>
                      save({
                        dynamic_bg_overlay_opacity: clamp(parseFloat(e.target.value), 0, 1),
                      })
                    }
                    className="w-32 accent-primary"
                  />
                }
              />
              <SettingsExpandarDetail
                desc={`${t("dynamic_bg_blur", lang)} ${config.dynamic_bg_blur}px`}
                trailing={
                  <input
                    type="range"
                    min={0}
                    max={20}
                    step={1}
                    value={config.dynamic_bg_blur}
                    onChange={(e) =>
                      save({
                        dynamic_bg_blur: clamp(parseInt(e.target.value, 10), 0, 20),
                      })
                    }
                    className="w-32 accent-primary"
                  />
                }
              />
              <SettingsExpandarDetail
                desc={t("dynamic_bg_mute", lang)}
                trailing={
                  <FluentSwitch
                    checked={config.dynamic_bg_muted}
                    onChange={(value) => save({ dynamic_bg_muted: value })}
                  />
                }
              />
              <SettingsExpandarDetail
                desc={`${t("dynamic_bg_volume", lang)} ${Math.round(config.dynamic_bg_volume * 100)}%`}
                trailing={
                  <input
                    type="range"
                    min={0}
                    max={1}
                    step={0.05}
                    value={config.dynamic_bg_volume}
                    disabled={config.dynamic_bg_muted}
                    onChange={(e) =>
                      save({
                        dynamic_bg_volume: clamp(parseFloat(e.target.value), 0, 1),
                      })
                    }
                    className="w-32 accent-primary disabled:opacity-40"
                  />
                }
              />
            </SettingsExpandar>
          )}

          <SettingsExpandar
            title={t("font_size", lang)}
            subtitle={t("font_size_hint", lang)}
            icon={<Type className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.font_size}
                options={fontSizeOptions}
                onChange={(value) => save({ font_size: value })}
              />
            }
          />

          <SettingsExpandar
            title={t("sidebar_settings", lang)}
            subtitle={t("sidebar_settings_hint", lang)}
            icon={<ListPlus className="w-5 h-5 text-foreground/70" />}
          >
            <SidebarSettings />
          </SettingsExpandar>
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">{t("settings_kernel", lang)}</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title={t("unlocker_mode", lang)}
            subtitle={t("force_unlocker_hint", lang)}
            icon={<Cpu className="w-5 h-5 text-foreground/70" />}
            trailing={
              <SegmentedControl
                value={config.force_unlocker_type}
                options={unlockerOptions}
                onChange={(value) => save({ force_unlocker_type: value })}
              />
            }
          />

          <SettingsExpandar
            title={t("ost_kernel_title", lang)}
            subtitle={t("ost_kernel_subtitle", lang)}
            icon={<Cpu className="w-5 h-5 text-foreground/70" />}
            trailing={
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleOstInstall}
                  disabled={ostLoading || !ostStatus?.steam_path}
                  className="flex items-center gap-1.5 h-8 px-3 rounded-md text-sm font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
                >
                  {ostLoading ? (
                    <RefreshCw className="w-4 h-4 animate-spin" />
                  ) : null}
                  {t("ost_kernel_install", lang)}
                </button>
                <button
                  type="button"
                  onClick={handleOstUninstall}
                  disabled={ostLoading || !ostStatus?.steam_path}
                  className="flex items-center gap-1.5 h-8 px-3 rounded-md text-sm font-medium bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
                >
                  {t("ost_kernel_uninstall", lang)}
                </button>
              </div>
            }
          >
            <div className="space-y-2 text-sm">
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <span className="text-muted-foreground">{t("ost_kernel_steam_path", lang)}</span>
                <span className="text-foreground truncate max-w-[280px]" title={ostStatus?.steam_path || ""}>
                  {ostStatus?.steam_path || "-"}
                </span>
              </div>
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <span className="text-muted-foreground">{t("ost_kernel_status", lang)}</span>
                <span className="text-foreground">
                  {ostStatus?.installed ? t("ost_kernel_installed", lang) : t("ost_kernel_not_installed", lang)}
                </span>
              </div>
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <span className="text-muted-foreground">{t("ost_kernel_version", lang)}</span>
                <span className="text-foreground">
                  {ostStatus?.version || "-"}
                  {ostRemote?.remote_version && ostRemote.remote_version !== ostStatus?.version && (
                    <span className="ml-1 text-xs text-primary">({t("ost_kernel_remote_version", lang)} {ostRemote.remote_version})</span>
                  )}
                </span>
              </div>
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <span className="text-muted-foreground">{t("ost_kernel_mode", lang)}</span>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => handleOstSwitchMode("dwmapi")}
                    disabled={ostLoading || !ostStatus?.installed || ostMode === "dwmapi"}
                    className={cn(
                      "h-7 px-2.5 rounded-md text-xs font-medium transition-colors disabled:opacity-40",
                      ostMode === "dwmapi"
                        ? "bg-primary text-primary-foreground"
                        : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                    )}
                  >
                    dwmapi.dll
                  </button>
                  <button
                    type="button"
                    onClick={() => handleOstSwitchMode("version")}
                    disabled={ostLoading || !ostStatus?.installed || ostMode === "version"}
                    className={cn(
                      "h-7 px-2.5 rounded-md text-xs font-medium transition-colors disabled:opacity-40",
                      ostMode === "version"
                        ? "bg-primary text-primary-foreground"
                        : "bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 text-foreground hover:bg-black/5 dark:hover:bg-white/10"
                    )}
                  >
                    version.dll
                  </button>
                </div>
              </div>
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <div className="flex flex-col">
                  <span className="text-muted-foreground">{t("ost_kernel_update", lang)}</span>
                  <span className="text-xs text-muted-foreground">
                    {ostRemote?.has_update
                      ? t("ost_kernel_update_available", lang)
                      : ostRemote
                        ? t("ost_kernel_up_to_date", lang)
                        : t("ost_kernel_update_none", lang)}
                  </span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={handleOstCheckUpdate}
                    disabled={ostUpdateLoading || !ostStatus?.steam_path}
                    className="h-7 px-2.5 rounded-md text-xs font-medium text-foreground bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
                  >
                    {ostUpdateLoading ? <RefreshCw className="w-3.5 h-3.5 animate-spin inline-block" /> : null}
                    {t("ost_kernel_check_update", lang)}
                  </button>
                  <button
                    type="button"
                    onClick={handleOstUpdate}
                    disabled={ostUpdateLoading || !ostStatus?.steam_path || !ostRemote?.download_url}
                    className="h-7 px-2.5 rounded-md text-xs font-medium bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-40"
                  >
                    {t("ost_kernel_update_btn", lang)}
                  </button>
                </div>
              </div>
              <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                <div className="flex flex-col">
                  <span className="text-muted-foreground">{t("ost_kernel_purify", lang)}</span>
                  <span className="text-xs text-muted-foreground">{t("ost_kernel_purify_hint", lang)}</span>
                </div>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={handleScanForeign}
                    disabled={foreignLoading || !ostStatus?.steam_path}
                    className="h-7 px-2.5 rounded-md text-xs font-medium text-foreground bg-white dark:bg-white/5 border border-black/10 dark:border-white/10 hover:bg-black/5 dark:hover:bg-white/10 transition-colors disabled:opacity-40"
                  >
                    {foreignLoading ? <RefreshCw className="w-3.5 h-3.5 animate-spin inline-block" /> : null}
                    {t("ost_kernel_scan", lang)}
                  </button>
                  <button
                    type="button"
                    onClick={handlePurifyForeign}
                    disabled={foreignLoading || !foreignRes?.found?.length}
                    className="h-7 px-2.5 rounded-md text-xs font-medium bg-white dark:bg-white/5 border border-red-500/50 text-red-500 hover:bg-red-500/10 transition-colors disabled:opacity-40"
                  >
                    {t("ost_kernel_purify_btn", lang)}
                  </button>
                </div>
              </div>
              {foreignRes?.found && foreignRes.found.length > 0 && (
                <div className="py-1">
                  <div className="text-xs text-red-500">{t("ost_kernel_purify_found", lang).replace("{0}", String(foreignRes.found.length))}</div>
                  <div className="mt-1 flex flex-wrap gap-1">
                    {foreignRes.found.map((f) => (
                      <span key={f.relative_path} className="px-1.5 py-0.5 rounded bg-red-500/10 text-xs text-red-500" title={f.owner}>
                        {f.relative_path}
                      </span>
                    ))}
                  </div>
                </div>
              )}
              {ostStatus?.steam_running && (
                <div className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                  <span className="text-muted-foreground">{t("ost_kernel_steam_running", lang)}</span>
                  <span className="text-orange-500">{t("ost_kernel_steam_running", lang)}</span>
                </div>
              )}
              {ostMessage && (
                <div className="text-xs text-primary pt-1">{ostMessage}</div>
              )}
              <div className="pt-1">
                <button
                  type="button"
                  onClick={handleRestartSteam}
                  disabled={!ostStatus?.steam_path}
                  className="text-xs text-primary hover:underline disabled:opacity-50"
                >
                  {t("restart_steam", lang)}
                </button>
              </div>
            </div>
          </SettingsExpandar>

          {kernelSupportsVersion && (
            <SettingsExpandar
              title={t("st_fixed", lang)}
              subtitle={t("st_fixed_hint", lang)}
              icon={<RefreshCw className="w-5 h-5 text-foreground/70" />}
              trailing={
                <FluentSwitch checked={config.st_fixed} onChange={(v) => save({ st_fixed: v })} />
              }
            />
          )}

          <SettingsExpandar
            title={t("manifest_source_mgmt", lang)}
            subtitle={t("manifest_source_mgmt_hint", lang)}
            icon={<ListPlus className="w-5 h-5 text-foreground/70" />}
          >
            <div className="space-y-2 text-sm">
              {BUILTIN_SOURCES.map((s) => (
                <div key={s.value} className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                  <button
                    type="button"
                    onClick={() => selectManifestSource(s.value)}
                    className={cn(
                      "text-left truncate pr-2",
                      config.manifest_source === s.value ? "text-primary font-medium" : "text-foreground"
                    )}
                    title={s.value}
                  >
                    {s.label}
                  </button>
                  {config.manifest_source === s.value && (
                    <span className="text-xs text-primary shrink-0">{t("selected", lang)}</span>
                  )}
                </div>
              ))}
              {(config.manifest_sources || []).map((s) => (
                <div key={s} className="flex items-center justify-between py-1 border-b border-black/5 dark:border-white/5">
                  <button
                    type="button"
                    onClick={() => selectManifestSource(s)}
                    className={cn(
                      "text-left truncate flex-1 pr-2",
                      config.manifest_source === s ? "text-primary font-medium" : "text-foreground"
                    )}
                    title={s}
                  >
                    {s}
                  </button>
                  <button type="button" onClick={() => removeCustomSource(s)} className="text-red-500 hover:opacity-80 shrink-0">
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              ))}
              <div className="flex items-center gap-2 pt-1">
                <input
                  type="text"
                  value={newSource}
                  onChange={(e) => setNewSource(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") addCustomSource();
                  }}
                  placeholder={t("custom_manifest_source", lang)}
                  className="flex-1 h-8 px-2 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm outline-none placeholder:text-muted-foreground"
                />
                <button
                  type="button"
                  onClick={addCustomSource}
                  className="flex items-center gap-1 h-8 px-3 rounded-md bg-primary text-primary-foreground text-sm hover:opacity-90 transition-opacity shrink-0"
                >
                  <Plus className="w-4 h-4" />
                  {t("add", lang)}
                </button>
              </div>
            </div>
          </SettingsExpandar>

          <SettingsExpandar
            title={t("manifest_listener", lang)}
            subtitle={t("manifest_listener_hint", lang)}
            icon={<Rss className="w-5 h-5 text-foreground/70" />}
            trailing={
              <FluentSwitch
                checked={config.manifest_listener}
                onChange={handleManifestListenerChange}
                disabled={!kernelSupportsVersion}
              />
            }
          >
            {listenerMessage && <div className="text-xs text-red-500 pt-1">{listenerMessage}</div>}
          </SettingsExpandar>

          <SettingsExpandar
            title={t("manifest_source_update_mode", lang)}
            subtitle={t("manifest_source_update_mode_hint", lang)}
            icon={<Clock className="w-5 h-5 text-foreground/70" />}
            trailing={
              <WinUISelect
                value={config.manifest_source_update_mode}
                onChange={handleManifestSourceUpdateModeChange}
                options={[
                  { value: "auto", label: t("manifest_source_update_auto", lang) },
                  { value: "never", label: t("manifest_source_update_never", lang) },
                ]}
                className="w-40"
              />
            }
          />
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">{t("about", lang)}</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title={t("about_title", lang)}
            subtitle={t("about_subtitle", lang)}
            icon={<Info className="w-5 h-5 text-foreground/70" />}
            trailing={
              <span className="text-sm text-muted-foreground">{version || "..."}</span>
            }
          />

          <SettingsExpandar
            title={t("check_update", lang)}
            subtitle={t("check_update_subtitle", lang)}
            icon={<RefreshCw className="w-5 h-5 text-foreground/70" />}
            trailing={
              <button
                onClick={handleCheckUpdate}
                className="bg-primary text-primary-foreground text-sm px-3 py-1.5 rounded-md hover:opacity-90 transition-opacity"
              >
                {t("check_update", lang)}
              </button>
            }
          />

          <SettingsExpandar
            title={t("auto_check_update", lang)}
            subtitle={t("auto_check_update_hint", lang)}
            icon={<RefreshCw className="w-5 h-5 text-foreground/70" />}
            trailing={
              <FluentSwitch
                checked={config.auto_check_update}
                onChange={handleAutoCheckUpdateChange}
              />
            }
          />

          <SettingsExpandar
            title={t("quick_links", lang)}
            subtitle={t("quick_links_hint", lang)}
            icon={<Rss className="w-5 h-5 text-foreground/70" />}
          >
            <div className="flex flex-wrap gap-2 pt-1">
              <a
                href="https://space.bilibili.com/3537117584034752"
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-[#FB7299] text-white text-sm hover:opacity-90 transition-opacity"
              >
                <svg className="w-4 h-4" viewBox="0 0 24 24" fill="currentColor">
                  <path d="M17.813 4.653h.85c.362 0 .654.292.654.654v9.58c0 .362-.292.654-.654.654h-.85c-.362 0-.654-.292-.654-.654v-9.58c0-.362.292-.654.654-.654zm-12.476 0h.85c.362 0 .654.292.654.654v9.58c0 .362-.292.654-.654.654h-.85c-.362 0-.654-.292-.654-.654v-9.58c0-.362.292-.654.654-.654zM6.4 7.266v6.727h2.09v-3.91c0-.362.292-.654.654-.654h5.712c.362 0 .654.292.654.654v3.91h2.09V7.266H6.4zm3.394 4.163v2.564h2.412v-2.564H9.794zm-5.37 5.627h14.152c.362 0 .654.292.654.654v.85c0 .362-.292.654-.654.654H4.424c-.362 0-.654-.292-.654-.654v-.85c0-.362.292-.654.654-.654z"/>
                </svg>
                {t("bilibili", lang)}
              </a>
              <a
                href="https://github.com/zhouchentao666/Fluent-Install"
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-[#24292e] text-white text-sm hover:opacity-90 transition-opacity"
              >
                <svg className="w-4 h-4" viewBox="0 0 24 24" fill="currentColor">
                  <path d="M12 0C5.37 0 0 5.37 0 12c0 5.31 3.435 9.795 8.205 11.385.6.105.825-.255.825-.57 0-.285-.015-1.23-.015-2.235-3.015.555-3.795-.735-4.035-1.41-.135-.345-.72-1.41-1.245-1.695-.425-.225-1.05-.78-.015-.795.975-.015 1.68.9 1.905 1.275.78 1.305 2.025.945 2.52.72.075-.57.3-.945.54-1.17-1.935-.21-3.975-.975-3.975-4.32 0-.975.345-1.77.915-2.385-.09-.225-.405-1.14.09-2.37 0 0 .765-.24 2.505.915A8.747 8.747 0 0112 6.12c.78 0 1.56.105 2.28.3 1.74-1.155 2.505-.915 2.505-.915.495 1.23.18 2.145.09 2.37.57.615.915 1.41.915 2.385 0 3.36-2.04 4.095-3.975 4.32.315.27.585.78.585 1.575 0 1.14-.015 2.04-.015 2.34 0 .315.225.69.84.57A12.02 12.02 0 0024 12c0-6.63-5.37-12-12-12z"/>
                </svg>
                GitHub
              </a>
              <a
                href="https://t.me/+vTrqXKpRJE9kNmVl"
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-[#0088cc] text-white text-sm hover:opacity-90 transition-opacity"
              >
                <svg className="w-4 h-4" viewBox="0 0 24 24" fill="currentColor">
                  <path d="M12 0C5.373 0 0 5.373 0 12s5.373 12 12 12 12-5.373 12-12S18.627 0 12 0zm5.562 8.161c-.18 1.897-.962 6.502-1.359 8.627-.168.9-.5 1.201-.82 1.23-.697.064-1.226-.461-1.901-.903-1.053-.69-1.653-1.124-2.676-1.799-1.185-.78-.417-1.21.258-1.911.177-.184 3.247-2.977 3.316-3.23.007-.032.014-.15-.056-.212s-.174-.041-.249-.024c-.106.024-1.793 1.139-5.062 3.345-.479.328-.913.488-1.302.481-.428-.009-1.252-.242-1.865-.442-.752-.244-1.349-.374-1.297-.789.027-.216.325-.437.893-.663 3.498-1.524 5.831-2.529 6.998-3.015 3.332-1.386 4.025-1.627 4.477-1.635.099-.002.321.023.465.141.121.1.155.232.17.329.016.094.036.31.021.476z"/>
                </svg>
                {t("telegram", lang)}
              </a>
              <a
                href="https://pd.qq.com/s/fg1vd0v17"
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-[#12B7F5] text-white text-sm hover:opacity-90 transition-opacity"
              >
                <svg className="w-4 h-4" viewBox="0 0 24 24" fill="currentColor">
                  <path d="M12.003 2c-5.522 0-10 4.478-10 10s4.478 10 10 10 10-4.478 10-10-4.478-10-10-10zm4.615 5.615c.425.425.425 1.11 0 1.535l-6.462 6.462c-.213.213-.49.32-.768.32s-.555-.107-.768-.32l-2.769-2.769c-.425-.425-.425-1.11 0-1.535s1.11-.425 1.535 0l2.002 2.002 5.697-5.695c.425-.425 1.11-.425 1.535 0z"/>
                </svg>
                {t("qq_channel", lang)}
              </a>
              <a
                href="https://zhouchentao666.github.io/Fluent-Install/"
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-primary text-primary-foreground text-sm hover:opacity-90 transition-opacity"
              >
                <svg className="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M4 19.5A2.5 2.5 0 016.5 17H20"/>
                  <path d="M6.5 2H20v20H6.5A2.5 2.5 0 014 19.5v-15A2.5 2.5 0 016.5 2z"/>
                </svg>
                {t("docs", lang)}
              </a>
            </div>
          </SettingsExpandar>
        </div>
      </div>

      {/* Steam Purge Dialog - 使用 Portal 渲染到 body 避免滚动问题 */}
      {purgeDialogOpen && createPortal(
        <>
          <div className="fixed inset-0 bg-black/40 backdrop-blur-sm z-[10000]" onClick={() => !purgeLoading && setPurgeDialogOpen(false)} />
          <div className="fixed left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 z-[10001] w-[480px] max-w-[calc(100vw-2rem)] max-h-[80vh] overflow-hidden rounded-xl bg-white dark:bg-[#1e1e1e] border border-black/10 dark:border-white/10 shadow-2xl">
            <div className="flex items-center justify-between p-4 border-b border-black/5 dark:border-white/5">
              <h3 className="text-base font-semibold">{t("steam_purge_dialog_title", lang)}</h3>
              <button
                type="button"
                onClick={() => !purgeLoading && setPurgeDialogOpen(false)}
                disabled={purgeLoading}
                className="p-1 rounded-md hover:bg-black/5 dark:hover:bg-white/5 transition-colors disabled:opacity-50"
              >
                <svg className="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M18 6L6 18M6 6l12 12" />
                </svg>
              </button>
            </div>

            <div className="p-4 space-y-4 overflow-y-auto max-h-[calc(80vh-80px)] custom-scrollbar">
              {/* Warning message */}
              <div className="flex items-start gap-3 p-3 rounded-lg bg-orange-500/10 border border-orange-500/20">
                <svg className="w-5 h-5 text-orange-500 shrink-0 mt-0.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
                </svg>
                <div className="text-sm">
                  <p className="font-medium text-orange-600 dark:text-orange-400">{t("steam_purge_warning", lang)}</p>
                  <p className="text-orange-600/80 dark:text-orange-400/80 mt-1">{t("steam_purge_accelerator_hint", lang)}</p>
                </div>
              </div>

              {!purgePreview && !purgeMessage && (
                <div className="flex items-center justify-center py-8">
                  <RefreshCw className="w-6 h-6 animate-spin text-muted-foreground" />
                </div>
              )}

              {purgePreview && (
                <>
                  <div className="text-xs text-muted-foreground">
                    {t("steam_purge_path", lang)}: <span className="text-foreground font-mono">{purgePreview.steam_path}</span>
                  </div>

                  {/* Keep list */}
                  <div>
                    <h4 className="text-sm font-medium mb-2 flex items-center gap-2">
                      <span className="w-2 h-2 rounded-full bg-green-500" />
                      {t("steam_purge_keep", lang)} ({purgePreview.will_keep.length})
                    </h4>
                    <div className="flex flex-wrap gap-1.5">
                      {purgePreview.will_keep.map((item) => (
                        <span key={item} className="px-2 py-0.5 rounded-md bg-green-500/10 text-green-600 dark:text-green-400 text-xs border border-green-500/20">
                          {item}
                        </span>
                      ))}
                    </div>
                  </div>

                  {/* Remove list */}
                  {purgePreview.will_remove.length > 0 && (
                    <div>
                      <h4 className="text-sm font-medium mb-2 flex items-center gap-2">
                        <span className="w-2 h-2 rounded-full bg-red-500" />
                        {t("steam_purge_remove", lang)} ({purgePreview.will_remove.length})
                      </h4>
                      <div className="flex flex-wrap gap-1.5 max-h-32 overflow-y-auto custom-scrollbar">
                        {purgePreview.will_remove.map((item) => (
                          <span key={item} className="px-2 py-0.5 rounded-md bg-red-500/10 text-red-600 dark:text-red-400 text-xs border border-red-500/20">
                            {item}
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  {purgePreview.will_remove.length === 0 && (
                    <div className="text-sm text-green-600 dark:text-green-400 text-center py-4">
                      {t("steam_purge_already_clean", lang)}
                    </div>
                  )}
                </>
              )}

              {purgeMessage && (
                <div className={cn("text-sm text-center py-2", purgeMessage.includes("失败") || purgeMessage.includes("错误") ? "text-red-500" : "text-green-600 dark:text-green-400")}>
                  {purgeMessage}
                </div>
              )}
            </div>

            <div className="flex items-center justify-end gap-2 p-4 border-t border-black/5 dark:border-white/5">
              <button
                type="button"
                onClick={() => setPurgeDialogOpen(false)}
                disabled={purgeLoading}
                className="h-9 px-4 rounded-md text-sm font-medium bg-black/5 dark:bg-white/5 hover:bg-black/10 dark:hover:bg-white/10 transition-colors disabled:opacity-50"
              >
                {t("cancel", lang)}
              </button>
              <button
                type="button"
                onClick={handlePurgeSteam}
                disabled={purgeLoading || !purgePreview || purgePreview.will_remove.length === 0}
                className="flex items-center gap-1.5 h-9 px-4 rounded-md text-sm font-medium bg-red-500 text-white hover:bg-red-600 transition-colors disabled:opacity-50"
              >
                {purgeLoading ? (
                  <RefreshCw className="w-4 h-4 animate-spin" />
                ) : (
                  <Sparkles className="w-4 h-4" />
                )}
                {purgeLoading ? t("processing", lang) : t("steam_purge_confirm", lang)}
              </button>
            </div>
          </div>
        </>,
        document.body
      )}
    </div>
  );
}

function SteamPathSettings() {
  const { language: lang } = useConfig();
  const [pathInfo, setPathInfo] = useState<$models.SteamPathInfo | null>(null);
  const [customPath, setCustomPath] = useState("");
  const [ostLuaPath, setOstLuaPath] = useState("");
  const [loading, setLoading] = useState(false);
  const [message, setMessage] = useState("");

  useEffect(() => {
    GetSteamPathInfo().then((info) => {
      setPathInfo(info);
      setCustomPath(info.custom_path || "");
      setOstLuaPath(info.ost_lua_path || "");
    });
  }, []);

  const handleSelectSteamFolder = async () => {
    const folder = await SelectFolder();
    if (folder) {
      setCustomPath(folder);
    }
  };

  const handleResetSteamPath = async () => {
    setCustomPath("");
    await SetCustomSteamPath("");
    const info = await GetSteamPathInfo();
    setPathInfo(info);
  };

  const handleApplySteamPath = async () => {
    setLoading(true);
    setMessage("");
    try {
      await SetCustomSteamPath(customPath);
      const info = await GetSteamPathInfo();
      setPathInfo(info);
      setMessage(t("apply_success", lang));
    } catch (e: any) {
      setMessage(e.message || t("apply_failed", lang));
    } finally {
      setLoading(false);
    }
  };

  const handleSelectOstLuaFolder = async () => {
    const folder = await SelectFolder();
    if (folder) {
      setOstLuaPath(folder);
    }
  };

  const handleApplyOstLuaPath = async () => {
    if (!pathInfo?.has_ost_kernel) {
      setMessage(t("ost_kernel_not_installed_hint", lang));
      return;
    }
    setLoading(true);
    setMessage("");
    try {
      await SetOstLuaPath(ostLuaPath);
      const info = await GetSteamPathInfo();
      setPathInfo(info);
      setMessage(t("apply_success", lang));
    } catch (e: any) {
      setMessage(e.message || t("apply_failed", lang));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="space-y-3 text-sm">
      <div className="space-y-2">
        <div className="flex items-center justify-between py-1">
          <span className="text-muted-foreground">{t("steam_path", lang)}</span>
        </div>
        <div className="flex items-center gap-2">
          <input
            type="text"
            value={customPath || pathInfo?.steam_path || ""}
            onChange={(e) => setCustomPath(e.target.value)}
            placeholder={t("steam_path_default", lang)}
            className="flex-1 h-8 px-2 rounded-md border border-black/10 dark:border-white/10 bg-transparent text-sm"
          />
          <button
            type="button"
            onClick={handleSelectSteamFolder}
            className="h-8 px-3 rounded-md text-xs bg-black/5 dark:bg-white/5 hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
          >
            {t("steam_path_select", lang)}
          </button>
          {customPath && (
            <button
              type="button"
              onClick={handleResetSteamPath}
              className="h-8 px-3 rounded-md text-xs bg-black/5 dark:bg-white/5 hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
            >
              {t("steam_path_reset", lang)}
            </button>
          )}
        </div>
      </div>

      {pathInfo?.has_ost_kernel && (
        <div className="space-y-2 pt-2 border-t border-black/5 dark:border-white/5">
          <div className="flex items-center justify-between py-1">
            <span className="text-muted-foreground">{t("ost_lua_path", lang)}</span>
            {!pathInfo.ost_toml_exists && (
              <span className="text-xs text-orange-500">{t("ost_toml_not_found", lang)}</span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <input
              type="text"
              value={ostLuaPath}
              onChange={(e) => setOstLuaPath(e.target.value)}
              placeholder={t("ost_lua_path_default", lang)}
              className="flex-1 h-8 px-2 rounded-md border border-black/10 dark:border-white/10 bg-transparent text-sm"
            />
            <button
              type="button"
              onClick={handleSelectOstLuaFolder}
              className="h-8 px-3 rounded-md text-xs bg-black/5 dark:bg-white/5 hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
            >
              {t("steam_path_select", lang)}
            </button>
            <button
              type="button"
              onClick={handleApplyOstLuaPath}
              disabled={loading}
              className="h-8 px-3 rounded-md text-xs bg-primary text-primary-foreground hover:bg-primary/90 transition-colors disabled:opacity-50"
            >
              {loading ? "..." : t("apply_changes", lang)}
            </button>
          </div>
        </div>
      )}

      {message && (
        <div className="text-xs text-primary pt-1">{message}</div>
      )}
    </div>
  );
}