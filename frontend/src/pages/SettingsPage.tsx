import SettingsExpandar, {
  SettingsExpandarDetail,
} from "@/components/settings/SettingsExpandar";
import WinUISelect from "@/components/settings/WinUISelect";
import { Palette, Type, Info, RefreshCw, Image, Cpu } from "lucide-react";
import { useConfig, type AppConfig } from "@/hooks/useConfig";
import { SelectCustomBackground, GetAppVersion } from "../../bindings/FluentInstallWails/app";
import { useEffect, useState } from "react";

const THEME_OPTIONS: { value: AppConfig["theme"]; label: string }[] = [
  { value: "light", label: "浅色" },
  { value: "dark", label: "深色" },
  { value: "auto", label: "跟随系统" },
];

const ACCENT_OPTIONS: { value: AppConfig["accent_color"]; label: string }[] = [
  { value: "black", label: "黑色" },
  { value: "blue", label: "蓝色" },
  { value: "purple", label: "紫色" },
  { value: "green", label: "绿色" },
  { value: "orange", label: "橙色" },
  { value: "red", label: "红色" },
  { value: "pink", label: "粉色" },
];

const WINDOW_EFFECT_OPTIONS: { value: AppConfig["window_effect"]; label: string }[] = [
  { value: "none", label: "无" },
  { value: "acrylic", label: "亚克力" },
  { value: "custom", label: "自定义背景" },
];

const FONT_SIZE_OPTIONS: { value: AppConfig["font_size"]; label: string }[] = [
  { value: "small", label: "小" },
  { value: "medium", label: "中" },
  { value: "large", label: "大" },
];

const UNLOCKER_OPTIONS: { value: AppConfig["force_unlocker_type"]; label: string }[] = [
  { value: "auto", label: "自动检测" },
  { value: "opensteamtools", label: "OpenSteamTools" },
  { value: "steamtools", label: "SteamTools" },
  { value: "greenluma", label: "GreenLuma" },
];

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(max, value));
}

export default function SettingsPage() {
  const { config, loaded, save } = useConfig();
  const [previewUrl, setPreviewUrl] = useState<string>("");
  const [version, setVersion] = useState<string>("");

  useEffect(() => {
    GetAppVersion().then(setVersion);
  }, []);

  if (!loaded) {
    return (
      <div className="w-full h-full flex items-center justify-center text-muted-foreground">
        加载中...
      </div>
    );
  }

  const handleSelectBackground = async () => {
    const url = await SelectCustomBackground();
    if (url) {
      setPreviewUrl(url);
    }
  };

  const showCustomBgSettings = config.window_effect === "custom";

  return (
    <div className="w-full h-full px-8 py-6 flex flex-col gap-6 overflow-y-auto custom-scrollbar">
      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">个性化</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title="外观"
            subtitle="主题、强调色和窗口特效"
            icon={<Palette className="w-5 h-5 text-foreground/70" />}
          >
            <SettingsExpandarDetail
              desc="主题模式"
              trailing={
                <WinUISelect
                  value={config.theme}
                  options={THEME_OPTIONS}
                  onChange={(value) => save({ theme: value })}
                />
              }
            />
            <SettingsExpandarDetail
              desc="强调色"
              trailing={
                <WinUISelect
                  value={config.accent_color}
                  options={ACCENT_OPTIONS}
                  onChange={(value) => save({ accent_color: value })}
                />
              }
            />
            <SettingsExpandarDetail
              desc="窗口特效"
              trailing={
                <WinUISelect
                  value={config.window_effect}
                  options={WINDOW_EFFECT_OPTIONS}
                  onChange={(value) => save({ window_effect: value })}
                />
              }
            />

            {showCustomBgSettings && (
              <>
                <div className="w-full h-px bg-black/5 dark:bg-white/10 my-1" />
                <SettingsExpandarDetail
                  desc="背景图片"
                  trailing={
                    <button
                      type="button"
                      onClick={handleSelectBackground}
                      className="flex items-center gap-1.5 h-8 px-3 rounded-md bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
                    >
                      <Image className="w-4 h-4" />
                      {config.custom_bg_path ? "更换图片" : "选择图片"}
                    </button>
                  }
                />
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
                  desc={`遮罩透明度 ${Math.round(config.custom_bg_overlay_opacity * 100)}%`}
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
                  desc={`模糊遮罩 ${config.custom_bg_blur}px`}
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
              </>
            )}
          </SettingsExpandar>

          <SettingsExpandar
            title="字体"
            subtitle="界面字体大小"
            icon={<Type className="w-5 h-5 text-foreground/70" />}
          >
            <SettingsExpandarDetail
              desc="字体大小"
              trailing={
                <WinUISelect
                  value={config.font_size}
                  options={FONT_SIZE_OPTIONS}
                  onChange={(value) => save({ font_size: value })}
                />
              }
            />
          </SettingsExpandar>
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">内核设置</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title="指定解锁内核"
            subtitle="强制使用指定的解锁工具"
            icon={<Cpu className="w-5 h-5 text-foreground/70" />}
          >
            <SettingsExpandarDetail
              desc="解锁工具"
              trailing={
                <WinUISelect
                  value={config.force_unlocker_type}
                  options={UNLOCKER_OPTIONS}
                  onChange={(value) => save({ force_unlocker_type: value })}
                />
              }
            />
          </SettingsExpandar>
        </div>
      </div>

      <div className="flex flex-col gap-4">
        <h2 className="text-sm font-bold">关于</h2>
        <div className="flex flex-col gap-2">
          <SettingsExpandar
            title="关于 FluentInstall"
            subtitle="版本和开发者信息"
            icon={<Info className="w-5 h-5 text-foreground/70" />}
          >
            <SettingsExpandarDetail
              desc="版本号"
              trailing={
                <span className="text-sm text-muted-foreground">{version || "..."}</span>
              }
            />
          </SettingsExpandar>

          <SettingsExpandar
            title="检查更新"
            subtitle="获取最新版本"
            icon={<RefreshCw className="w-5 h-5 text-foreground/70" />}
          >
            <SettingsExpandarDetail
              desc="当前已是最新版本"
              trailing={
                <button className="bg-primary text-primary-foreground text-sm px-3 py-1.5 rounded-md hover:opacity-90 transition-opacity">
                  检查更新
                </button>
              }
            />
          </SettingsExpandar>
        </div>
      </div>
    </div>
  );
}
