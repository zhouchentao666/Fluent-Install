import { useEffect, useState } from "react";
import {
  Subtract24Regular,
  Dismiss24Regular,
  Maximize24Regular,
  SquareMultiple24Regular,
} from "@fluentui/react-icons";
import { cn } from "@/lib/utils";
import { GetAppIconBase64, GetAppVersion, HideToTray } from "../../bindings/FluentInstallWails/internal/app/app";
import { Window, Application } from "@wailsio/runtime";
import { useConfig } from "@/hooks/useConfig";

interface TitleBarProps {
  useMainBackground?: boolean;
  useDynamicBg?: boolean;
}

export default function TitleBar({ useMainBackground = false, useDynamicBg = false }: TitleBarProps) {
  const [isMaximized, setIsMaximized] = useState(false);
  const [iconUrl, setIconUrl] = useState("");
  const [version, setVersion] = useState("");
  const { config } = useConfig();

  useEffect(() => {
    GetAppIconBase64().then(setIconUrl);
    GetAppVersion().then(setVersion);
  }, []);

  const MaximizeIcon = isMaximized ? SquareMultiple24Regular : Maximize24Regular;

  const toggleMaximize = async () => {
    await Window.ToggleMaximise();
    setIsMaximized((v) => !v);
  };

  const minimise = () => Window.Minimise();
  const quit = async () => {
    if (config?.tray_enabled && config?.close_to_tray) {
      await HideToTray();
    } else {
      Application.Quit();
    }
  };

  return (
    <div
      className={cn(
        "w-full h-12 flex items-center justify-between select-none z-50",
        useMainBackground
          ? "bg-[var(--main-background)]"
          : useDynamicBg
            ? "bg-white/[var(--dynamic-bg-alpha)] dark:bg-black/[var(--dynamic-bg-alpha)]"
            : "bg-[var(--sidebar)]"
      )}
      data-wails-drag
      onDoubleClick={toggleMaximize}
    >
      <div className="flex items-center gap-2 pl-3 flex-1 min-w-0 h-full">
        <div className="flex aspect-square size-8 items-center justify-center rounded-lg overflow-hidden">
          {iconUrl ? (
            <img src={iconUrl} alt="" className="w-5 h-5 object-contain" />
          ) : (
            <div className="w-5 h-5 rounded bg-primary/90 flex items-center justify-center">
              <span className="text-primary-foreground text-xs font-bold">F</span>
            </div>
          )}
        </div>
        <span className="truncate font-normal text-[13px] text-foreground">
          FluentInstall{version ? ` v${version}` : ""}
        </span>
      </div>

      <div className="flex items-center justify-end flex-1 min-w-0 h-full">
        <button
          data-wails-no-drag
          className="cursor-pointer size-12 flex items-center justify-center text-foreground/70 hover:bg-black/5 transition-colors"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={minimise}
        >
          <Subtract24Regular className="size-4" />
        </button>
        <button
          data-wails-no-drag
          className="cursor-pointer size-12 flex items-center justify-center text-foreground/70 hover:bg-black/5 transition-colors"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={toggleMaximize}
        >
          <MaximizeIcon className="size-4" />
        </button>
        <button
          data-wails-no-drag
          className={cn(
            "cursor-pointer size-12 flex items-center justify-center text-foreground/70 hover:bg-red-500 hover:text-white transition-colors",
            "rounded-tr-lg rounded-none"
          )}
          onMouseDown={(e) => e.stopPropagation()}
          onClick={quit}
        >
          <Dismiss24Regular className="size-4" />
        </button>
      </div>
    </div>
  );
}