import { useState, useEffect } from "react";
import { motion, AnimatePresence } from "framer-motion";
import { cn } from "@/lib/utils";
import { Dismiss20Regular } from "@fluentui/react-icons";
import { GetAppVersion, GetBuildInfo } from "../../bindings/FluentInstallWails/internal/app/app";

interface AboutDialogProps {
  isOpen: boolean;
  onClose: () => void;
}

export default function AboutDialog({ isOpen, onClose }: AboutDialogProps) {
  const [version, setVersion] = useState("2.9.9");
  const [buildInfo, setBuildInfo] = useState<{ [key: string]: string | undefined } | null>(null);

  useEffect(() => {
    if (isOpen) {
      GetAppVersion().then(setVersion).catch(() => setVersion("2.9.9"));
      GetBuildInfo().then(setBuildInfo).catch(() => setBuildInfo({}));
    }
  }, [isOpen]);

  return (
    <AnimatePresence>
      {isOpen && (
        <>
          {/* Backdrop */}
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            className="fixed inset-0 bg-black/40 backdrop-blur-sm z-[10001]"
            onClick={onClose}
          />

          {/* Dialog */}
          <motion.div
            initial={{ opacity: 0, scale: 0.95, y: 20 }}
            animate={{ opacity: 1, scale: 1, y: 0 }}
            exit={{ opacity: 0, scale: 0.95, y: 20 }}
            transition={{ duration: 0.2, ease: "easeOut" }}
            className={cn(
              "fixed left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2",
              "w-[420px] rounded-xl overflow-hidden",
              "bg-white dark:bg-[#1e1e1e]",
              "border border-black/10 dark:border-white/10",
              "shadow-2xl z-[10002]"
            )}
          >
            {/* Header */}
            <div className="flex items-center justify-between px-5 py-4 border-b border-black/5 dark:border-white/5">
              <h2 className="text-base font-semibold text-foreground">关于 FluentInstall</h2>
              <button
                onClick={onClose}
                className="p-1.5 rounded-md hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
              >
                <Dismiss20Regular className="w-4 h-4 text-foreground/70" />
              </button>
            </div>

            {/* Content */}
            <div className="px-5 py-6 space-y-5">
              {/* App Icon & Name */}
              <div className="flex items-center gap-4">
                <div className="w-16 h-16 rounded-xl bg-gradient-to-br from-blue-500 to-purple-600 flex items-center justify-center shadow-lg">
                  <span className="text-white text-2xl font-bold">F</span>
                </div>
                <div>
                  <h3 className="text-lg font-bold text-foreground">FluentInstall</h3>
                  <p className="text-sm text-muted-foreground">版本 {version}</p>
                </div>
              </div>

              {/* Build Info */}
              <div className="space-y-2 text-sm">
                <div className="flex justify-between py-1.5 border-b border-black/5 dark:border-white/5">
                  <span className="text-muted-foreground">构建日期</span>
                  <span className="text-foreground">{buildInfo?.["buildDate"] || "2025-06-19"}</span>
                </div>
                <div className="flex justify-between py-1.5 border-b border-black/5 dark:border-white/5">
                  <span className="text-muted-foreground">Go 版本</span>
                  <span className="text-foreground">{buildInfo?.["goVersion"] || "1.21+"}</span>
                </div>
              </div>

              {/* Description */}
              <p className="text-sm text-muted-foreground leading-relaxed">
                FluentInstall 是一款现代化的 Steam 游戏管理工具，支持 SteamTools、OpenSteamTools 和 GreenLuma 等多种解锁工具。采用 Fluent Design 设计语言，提供流畅的用户体验。
              </p>
            </div>

            {/* Footer */}
            <div className="flex items-center justify-between px-5 py-4 bg-black/[0.02] dark:bg-white/[0.02] border-t border-black/5 dark:border-white/5">
              <span className="text-xs text-muted-foreground">© 2025 FluentInstall</span>
              <a
                href="https://github.com/zhouchentao666/Fluent-Install"
                target="_blank"
                rel="noopener noreferrer"
                className="text-xs text-primary hover:underline"
              >
                GitHub
              </a>
            </div>
          </motion.div>
        </>
      )}
    </AnimatePresence>
  );
}