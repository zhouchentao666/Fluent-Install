import { createPortal } from "react-dom";
import { motion, AnimatePresence } from "framer-motion";
import { ArrowCircleUp20Regular } from "@fluentui/react-icons";
import { Browser } from "@wailsio/runtime";
import { cn } from "@/lib/utils";
import { useConfig } from "@/hooks/useConfig";
import { t } from "@/i18n";
import type { UpdateCheckResult } from "../../bindings/FluentInstallWails/internal/app/models";

// Fixed download destinations requested for the "获取更新" prompt.
const GITHUB_RELEASES_URL = "https://github.com/zhouchentao666/Fluent-Install/releases";
const LANZOU_URL = "https://wwazq.lanzoub.com/b00odsy2kd";

interface UpdateDialogProps {
  result: UpdateCheckResult;
  onClose: () => void;
}

export default function UpdateDialog({ result, onClose }: UpdateDialogProps) {
  const { language: lang } = useConfig();

  const openGithub = () => {
    Browser.OpenURL(GITHUB_RELEASES_URL);
    onClose();
  };

  const openLanzou = () => {
    Browser.OpenURL(LANZOU_URL);
    onClose();
  };

  return createPortal(
    <AnimatePresence>
      <motion.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={{ duration: 0.15 }}
        className="fixed inset-0 z-[10050] flex items-center justify-center bg-black/40 backdrop-blur-sm"
        onMouseDown={onClose}
      >
        <motion.div
          initial={{ opacity: 0, scale: 0.94, y: 8 }}
          animate={{ opacity: 1, scale: 1, y: 0 }}
          exit={{ opacity: 0, scale: 0.94, y: 8 }}
          transition={{ duration: 0.18, ease: "easeOut" }}
          onMouseDown={(e) => e.stopPropagation()}
          className={cn(
            "w-[380px] max-w-[90vw] rounded-xl overflow-hidden shadow-2xl",
            "bg-white/90 dark:bg-neutral-900/90 backdrop-blur-2xl",
            "border border-white/40 dark:border-white/10"
          )}
        >
          <div className="flex flex-col items-center gap-3 px-6 pt-6 pb-4 text-center">
            <div className="flex items-center justify-center size-12 rounded-full bg-primary/15 text-primary">
              <ArrowCircleUp20Regular className="size-7" />
            </div>
            <h2 className="text-base font-semibold">{t("update_available", lang)}</h2>
            <p className="text-sm text-muted-foreground">{t("update_available_desc", lang)}</p>
            <div className="w-full mt-1 flex flex-col gap-1 text-sm">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">{t("current_version_label", lang)}</span>
                <span className="font-medium">{result.current_version}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">{t("latest_version_label", lang)}</span>
                <span className="font-medium text-primary">{result.latest_version}</span>
              </div>
            </div>
            <div className="w-full text-left">
              <div className="text-sm font-medium mb-1">{t("update_notes", lang)}</div>
              <div className="w-full max-h-40 overflow-y-auto rounded-lg bg-black/5 dark:bg-white/10 p-2 text-left text-xs text-muted-foreground whitespace-pre-wrap break-words">
                {result.release_body || t("no_release_notes", lang)}
              </div>
            </div>
          </div>

          <div className="flex flex-col gap-2 px-6 pb-6">
            <button
              type="button"
              onClick={openGithub}
              className="w-full h-10 rounded-lg bg-primary text-primary-foreground text-sm font-medium hover:opacity-90 transition-opacity"
            >
              {t("download_github", lang)}
            </button>
            <button
              type="button"
              onClick={openLanzou}
              className="w-full h-10 rounded-lg bg-black/5 dark:bg-white/10 text-sm font-medium hover:bg-black/10 dark:hover:bg-white/20 transition-colors"
            >
              {t("download_lanzou", lang)}
            </button>
            <button
              type="button"
              onClick={onClose}
              className="w-full h-10 rounded-lg text-sm text-muted-foreground hover:bg-black/5 dark:hover:bg-white/10 transition-colors"
            >
              {t("cancel", lang)}
            </button>
          </div>
        </motion.div>
      </motion.div>
    </AnimatePresence>,
    document.body
  );
}