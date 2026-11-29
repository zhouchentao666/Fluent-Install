import { Outlet, useLocation, useNavigate } from "react-router-dom";
import AppSidebar from "@/components/AppSidebar";
import TitleBar from "@/components/TitleBar";
import UpdateDialog from "@/components/UpdateDialog";
import WinUIContentDialog, { useWinUIDialog } from "@/components/WinUIContentDialog";
import { useConfig } from "@/hooks/useConfig";
import { GetCustomBackgroundBase64, GetDynamicBackgroundURL, CheckForUpdate } from "../../bindings/FluentInstallWails/internal/app/app";
import type { UpdateCheckResult } from "../../bindings/FluentInstallWails/internal/app/models";
import { Events } from "@wailsio/runtime";
import { useEffect, useRef, useState, type CSSProperties, type DragEvent } from "react";
import { motion } from "framer-motion";
import { cn } from "@/lib/utils";
import { createPortal } from "react-dom";
import { t } from "@/i18n";

// extractAppID pulls an AppID out of a Steam link or a bare numeric id.
function extractAppID(text: string): string {
  const m = text.match(
    /(?:store\.steampowered\.com\/app\/|steamcommunity\.com\/app\/|steam:\/\/(?:run|app|store)\/)(\d+)/
  );
  if (m) return m[1];
  const s = text.trim();
  if (/^\d{4,}$/.test(s)) return s;
  return "";
}

export default function RootLayout() {
  const { config, loaded, language: lang } = useConfig();
  const location = useLocation();
  const navigate = useNavigate();
  const { dialog: globalDialog, handleClose: handleDialogClose } = useWinUIDialog();
  const [customBg, setCustomBg] = useState<string>("");
  const [dynamicBgUrl, setDynamicBgUrl] = useState<string>("");
  const dynamicVideoRef = useRef<HTMLVideoElement | null>(null);
  const [dragging, setDragging] = useState(false);
  const [dropToast, setDropToast] = useState<{ type: "success" | "error" | "info"; message: string } | null>(null);
  const [updateResult, setUpdateResult] = useState<UpdateCheckResult | null>(null);
  const autoCheckedRef = useRef(false);
  const startupRedirectedRef = useRef(false);

  const showCustomBg = loaded && config.window_effect === "custom";
  const showDynamicBg = loaded && config.window_effect === "dynamic";
  const isNone = loaded && config.window_effect === "none";
  const isAcrylic = loaded && config.window_effect === "acrylic";
  const isMica = loaded && config.window_effect === "mica";

  useEffect(() => {
    if (loaded && !startupRedirectedRef.current && location.pathname === "/") {
      startupRedirectedRef.current = true;
      if (config.startup_page === "search") {
        navigate("/search", { replace: true });
      }
    }
  }, [loaded, config.startup_page, location.pathname, navigate]);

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

  // Resolve the dynamic wallpaper stream URL when the effect is active.
  useEffect(() => {
    if (!showDynamicBg) {
      setDynamicBgUrl("");
      return;
    }
    let cancelled = false;
    GetDynamicBackgroundURL().then((url) => {
      if (!cancelled) setDynamicBgUrl(url);
    });
    return () => {
      cancelled = true;
    };
  }, [showDynamicBg, config.dynamic_bg_path]);

  // Keep the video element in sync with the saved audio settings.
  useEffect(() => {
    const video = dynamicVideoRef.current;
    if (!video) return;
    video.volume = Math.max(0, Math.min(1, config.dynamic_bg_volume));
    video.muted = config.dynamic_bg_muted;
    video.play().catch(() => {
      /* autoplay may be blocked until the user interacts */
    });
  }, [dynamicBgUrl, config.dynamic_bg_muted, config.dynamic_bg_volume]);

  // Pause the wallpaper while the window is hidden to save resources.
  useEffect(() => {
    if (!showDynamicBg) return;
    const handleVisibility = () => {
      const video = dynamicVideoRef.current;
      if (!video) return;
      if (document.hidden) {
        video.pause();
      } else {
        video.play().catch(() => {
          /* ignore */
        });
      }
    };
    document.addEventListener("visibilitychange", handleVisibility);
    return () => document.removeEventListener("visibilitychange", handleVisibility);
  }, [showDynamicBg, dynamicBgUrl]);

  // Listen for backend drag-drop results and link drops.
  useEffect(() => {
    const offToast = Events.On("drop-toast", (event: any) => {
      const data = event.data as { type: string; message: string } | undefined;
      if (!data) return;
      setDropToast({
        type: data.type === "error" ? "error" : data.type === "success" ? "success" : "info",
        message: data.message,
      });
    });
    const offSearch = Events.On("open-search-appid", (event: any) => {
      const appid = event.data as string | undefined;
      if (appid) navigate("/search?q=" + encodeURIComponent(appid));
    });
    return () => {
      offToast();
      offSearch();
    };
  }, [navigate]);

  useEffect(() => {
    if (!dropToast) return;
    const id = setTimeout(() => setDropToast(null), 3500);
    return () => clearTimeout(id);
  }, [dropToast]);

  // Auto-check for updates on startup (once) when enabled in settings.
  useEffect(() => {
    if (!loaded || autoCheckedRef.current) return;
    autoCheckedRef.current = true;
    if (!config.auto_check_update) return;
    const id = setTimeout(() => {
      CheckForUpdate()
        .then((res) => {
          if (res && res.has_update) setUpdateResult(res);
        })
        .catch(() => {
          /* silent on startup */
        });
    }, 3000);
    return () => clearTimeout(id);
  }, [loaded, config.auto_check_update]);

  // Manual check triggered from the settings page via a window event.
  useEffect(() => {
    const handler = () => {
      setDropToast({ type: "info", message: t("checking_update", lang) });
      CheckForUpdate()
        .then((res) => {
          if (res && res.has_update) {
            setDropToast(null);
            setUpdateResult(res);
          } else if (res && res.error) {
            setDropToast({ type: "error", message: t("check_update_failed", lang) });
          } else {
            setDropToast({ type: "success", message: t("already_latest", lang) });
          }
        })
        .catch(() => {
          setDropToast({ type: "error", message: t("check_update_failed", lang) });
        });
    };
    window.addEventListener("fi:check-update", handler);
    return () => window.removeEventListener("fi:check-update", handler);
  }, [lang]);

  const onDragOver = (e: DragEvent<HTMLDivElement>) => {
    const types = Array.from(e.dataTransfer.types);
    // 'Files' => OS file drop (handled by Go backend via Wails).
    // 'text/uri-list' => a link/URL dragged from a browser.
    if (types.includes("Files") || types.includes("text/uri-list")) {
      e.preventDefault();
      setDragging(true);
    }
  };

  const onDragLeave = (e: DragEvent<HTMLDivElement>) => {
    if (e.relatedTarget === null) setDragging(false);
  };

  const onDrop = (e: DragEvent<HTMLDivElement>) => {
    setDragging(false);
    // OS file drops are delivered to the Go backend; nothing to do here.
    if (e.dataTransfer.files && e.dataTransfer.files.length > 0) {
      e.preventDefault();
      return;
    }
    const uri =
      e.dataTransfer.getData("text/uri-list") || e.dataTransfer.getData("text/plain");
    const appid = extractAppID(uri);
    if (appid) {
      e.preventDefault();
      navigate("/search?q=" + encodeURIComponent(appid));
    }
  };

  return (
    <div
      className="h-screen flex flex-col overflow-hidden select-none bg-transparent"
      style={
        showDynamicBg
          ? ({
              "--dynamic-bg-alpha": config.dynamic_bg_overlay_opacity,
              "--dynamic-bg-blur": `${config.dynamic_bg_blur}px`,
            } as CSSProperties)
          : undefined
      }
      data-file-drop-target
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      {showCustomBg && (
        <>
          {customBg && (
            <img
              src={customBg}
              alt=""
              className="fixed inset-0 -z-30 w-full h-full object-cover pointer-events-none"
              style={{
                filter: `blur(${config.custom_bg_blur}px)`,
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

      {showDynamicBg && (
        <>
          {dynamicBgUrl && (
            <video
              ref={dynamicVideoRef}
              src={dynamicBgUrl}
              autoPlay
              loop
              playsInline
              muted={config.dynamic_bg_muted}
              className="fixed inset-0 -z-30 w-full h-full object-cover pointer-events-none"
              style={{
                filter: `blur(${config.dynamic_bg_blur}px)`,
                transform: "scale(1.1)",
                transformOrigin: "center",
              }}
            />
          )}
          <div
            className="fixed inset-0 -z-10 bg-black pointer-events-none"
            style={{ opacity: config.dynamic_bg_overlay_opacity }}
          />
        </>
      )}

      <TitleBar useMainBackground={isNone} useDynamicBg={showDynamicBg} />
      <div className="flex-1 flex overflow-hidden relative">
        <AppSidebar useMainBackground={isNone} useDynamicBg={showDynamicBg} />
        <div
          className={cn(
            "relative flex flex-col flex-1 overflow-hidden border border-white/30 dark:border-white/10 border-b-0 border-l-0 border-t-0 ml-20 h-full",
            isNone
              ? "bg-[var(--main-background)]"
              : showDynamicBg
                ? "bg-white/[var(--dynamic-bg-alpha)] dark:bg-black/[var(--dynamic-bg-alpha)] backdrop-blur-[var(--dynamic-bg-blur)]"
                : "bg-white/50 dark:bg-black/50 backdrop-blur-xl"
          )}
        >
          <main className="flex-1 w-full h-full overflow-y-auto custom-scrollbar">
            <motion.div
              key={location.pathname}
              className="w-full min-h-full flex flex-col"
              initial={{ opacity: 0, y: 140 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{
                duration: 0.3,
                ease: [0.1, 0.9, 0.2, 1],
              }}
              style={{ opacity: 0, transform: "translateY(140px)" }}
            >
              <Outlet />
            </motion.div>
          </main>
        </div>
      </div>

      {dragging && (
        <div className="fixed inset-0 z-[9000] pointer-events-none flex items-center justify-center bg-primary/10 backdrop-blur-sm">
          <div className="px-6 py-4 rounded-xl bg-white/85 dark:bg-black/85 border border-primary/40 text-sm shadow-xl">
            {t("drop_hint", lang)}
          </div>
        </div>
      )}

      {dropToast &&
        createPortal(
          <div className="fixed top-4 left-1/2 -translate-x-1/2 z-[10000]">
            <div
              className={cn(
                "flex items-center gap-3 px-4 py-3 rounded-lg shadow-xl backdrop-blur-xl border",
                dropToast.type === "success"
                  ? "bg-emerald-500/90 border-emerald-400/30 text-white"
                  : dropToast.type === "info"
                  ? "bg-neutral-700/90 border-white/20 text-white"
                  : "bg-red-500/90 border-red-400/30 text-white"
              )}
            >
              <span className="text-sm">{dropToast.message}</span>
              <button onClick={() => setDropToast(null)}>
                <svg className="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2">
                  <path d="M6 6l12 12M18 6L6 18" strokeLinecap="round" />
                </svg>
              </button>
            </div>
          </div>,
          document.body
        )}

      {updateResult && (
        <UpdateDialog result={updateResult} onClose={() => setUpdateResult(null)} />
      )}

      {globalDialog && (
        <WinUIContentDialog
          open={true}
          onClose={handleDialogClose}
          title={globalDialog.title}
          content={globalDialog.content}
          primaryText={globalDialog.primaryText}
          secondaryText={globalDialog.secondaryText}
          closeText={globalDialog.closeText}
          defaultButton={globalDialog.defaultButton}
        />
      )}
    </div>
  );
}