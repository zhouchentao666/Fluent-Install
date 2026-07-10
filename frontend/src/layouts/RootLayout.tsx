import { Outlet, useLocation } from "react-router-dom";
import AppSidebar from "@/components/AppSidebar";
import TitleBar from "@/components/TitleBar";
import { useConfig } from "@/hooks/useConfig";
import { GetCustomBackgroundBase64 } from "../../bindings/FluentInstallWails/app";
import { useEffect, useState } from "react";
import { cn } from "@/lib/utils";

export default function RootLayout() {
  const { config, loaded } = useConfig();
  const location = useLocation();
  const [customBg, setCustomBg] = useState<string>("");

  const showCustomBg = loaded && config.window_effect === "custom";
  const isNone = loaded && config.window_effect === "none";

  useEffect(() => {
    if (!showCustomBg) {
      setCustomBg("");
      return;
    }
    let cancelled = false;
    GetCustomBackgroundBase64().then((url) => {
      if (!cancelled) setCustomBg(url);
    });
    return () => {
      cancelled = true;
    };
  }, [showCustomBg, config.custom_bg_path]);

  return (
    <div className="h-screen flex flex-col overflow-hidden select-none bg-transparent">
      {showCustomBg && (
        <>
          {customBg && (
            <img
              src={customBg}
              alt=""
              className="fixed inset-0 -z-30 w-full h-full object-cover pointer-events-none"
              style={{
                filter: `blur(${config.custom_bg_blur}px)`,
                // 放大以遮盖模糊后透明边缘，避免露出窗口透明背景
                transform: "scale(1.1)",
                transformOrigin: "center",
              }}
            />
          )}
          <div
            className="fixed inset-0 -z-10 bg-black pointer-events-none"
            style={{ opacity: config.custom_bg_overlay_opacity }}
          />
        </>
      )}

      <TitleBar />
      <div className="flex-1 flex overflow-hidden relative">
        <AppSidebar />
        <div
          className={cn(
            "relative flex flex-col flex-1 overflow-hidden border border-white/30 dark:border-white/10 rounded-tl-lg border-b-0 ml-20 h-full",
            isNone
              ? "bg-[var(--main-background)]"
              : "bg-white/50 dark:bg-black/50 backdrop-blur-xl"
          )}
        >
          <main className="flex-1 w-full h-full overflow-y-auto custom-scrollbar">
            <div
              key={location.pathname}
              className="page-enter w-full min-h-full flex flex-col"
            >
              <Outlet />
            </div>
          </main>
        </div>
      </div>
    </div>
  );
}
