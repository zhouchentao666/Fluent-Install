import { useState } from "react";
import { Window } from "@wailsio/runtime";
import {
  ChooseKernelForUnlock,
  CancelKernelSelect,
} from "../../bindings/FluentInstallWails/internal/app/app";
import {
  Dismiss20Regular,
  CheckmarkCircle20Regular,
} from "@fluentui/react-icons";
import { useConfig } from "@/hooks/useConfig";
import { getKernelLabel } from "@/pages/homeTypes";
import { t } from "@/i18n";

const KERNEL_ORDER = ["steamtools", "opensteamtools", "greenluma"] as const;

export default function KernelSelectWindow() {
  const { language: lang } = useConfig();
  const appid = new URLSearchParams(window.location.search).get("appid") || "";
  const kernelsParam =
    new URLSearchParams(window.location.search).get("kernels") || "";
  const [kernels, setKernels] = useState<string[]>(
    kernelsParam
      .split(",")
      .map((k) => k.trim())
      .filter((k) => (KERNEL_ORDER as readonly string[]).includes(k))
  );
  const [saving, setSaving] = useState(false);

  const handleChoose = (kernel: string) => {
    if (saving) return;
    setSaving(true);
    ChooseKernelForUnlock(appid, kernel)
      .then((ok) => {
        if (!ok) Window.Close().catch(() => {});
      })
      .catch(() => {
        setSaving(false);
        Window.Close().catch(() => {});
      });
  };

  const handleCancel = () => {
    CancelKernelSelect(appid).catch(() => {});
    Window.Close().catch(() => {});
  };

  return (
    <div className="flex flex-col h-screen bg-white dark:bg-neutral-900 text-foreground">
      {/* Header */}
      <div className="flex items-center gap-3 px-4 h-12 border-b border-white/20 dark:border-white/10 select-none">
        <div className="flex-1 min-w-0">
          <div className="text-sm font-semibold truncate">
            {t("select_kernel_title", lang)}
          </div>
          <div className="text-[11px] text-muted-foreground">AppID {appid}</div>
        </div>
        <button
          onClick={handleCancel}
          className="flex items-center justify-center size-8 rounded-md hover:bg-black/10 dark:hover:bg-white/10 transition-colors"
          title={t("cancel", lang)}
        >
          <Dismiss20Regular className="size-4" />
        </button>
      </div>

      {/* Body */}
      <div className="flex-1 min-h-0 overflow-y-auto p-4 flex flex-col gap-4">
        <p className="text-sm text-muted-foreground leading-relaxed">
          {t("select_kernel_desc", lang)}
        </p>
        <p className="text-[11px] text-muted-foreground/80">
          {t("select_kernel_save", lang)}
        </p>

        <div className="flex flex-col gap-2">
          {kernels.length === 0 && (
            <div className="text-sm text-muted-foreground">—</div>
          )}
          {kernels.map((kernel) => (
            <button
              key={kernel}
              onClick={() => handleChoose(kernel)}
              disabled={saving}
              className="flex items-center justify-between px-4 h-11 rounded-lg text-sm bg-white/60 dark:bg-white/5 border border-white/30 dark:border-white/10 hover:bg-primary/10 hover:border-primary/40 transition-colors disabled:opacity-60"
            >
              <span className="flex items-center gap-2">
                <CheckmarkCircle20Regular className="size-4 text-primary" />
                {getKernelLabel(kernel, lang)}
              </span>
              <span className="text-[11px] text-muted-foreground">{kernel}</span>
            </button>
          ))}
        </div>
      </div>

      {/* Footer */}
      <div className="flex items-center justify-end gap-3 px-4 py-3 border-t border-white/20 dark:border-white/10">
        <button
          onClick={handleCancel}
          disabled={saving}
          className="flex items-center gap-1.5 px-4 h-8 rounded-md text-sm bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors disabled:opacity-50"
        >
          <Dismiss20Regular className="size-4" />
          {t("cancel", lang)}
        </button>
      </div>
    </div>
  );
}
