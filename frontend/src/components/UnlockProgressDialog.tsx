import { createPortal } from "react-dom";
import { ArrowClockwise20Regular } from "@fluentui/react-icons";

interface UnlockProgressDialogProps {
  visible: boolean;
  text: string;
  logs: string[];
  logRef: React.RefObject<HTMLPreElement>;
  onCancel: () => void;
}

export default function UnlockProgressDialog({
  visible,
  text,
  logs,
  logRef,
  onCancel,
}: UnlockProgressDialogProps) {
  if (!visible) return null;

  return createPortal(
    <div className="fixed inset-0 z-[9999] flex items-center justify-center bg-black/20 backdrop-blur-sm p-6">
      <div className="flex flex-col w-full max-w-lg max-h-[70vh] rounded-xl bg-white/80 dark:bg-black/80 backdrop-blur-xl border border-white/30 dark:border-white/10 shadow-xl overflow-hidden">
        <div className="flex items-center gap-3 px-5 py-4 border-b border-white/20 dark:border-white/10">
          <ArrowClockwise20Regular className="size-5 animate-spin text-primary" />
          <span className="text-sm font-medium">{text}</span>
        </div>
        <div className="flex-1 min-h-0 p-4 overflow-y-auto no-scrollbar bg-black/5 dark:bg-white/5">
          <pre
            ref={logRef}
            className="text-xs font-mono whitespace-pre-wrap break-words text-foreground/80"
          >
            {logs.join("\n")}
          </pre>
        </div>
        <div className="flex items-center justify-end gap-3 px-5 py-3 border-t border-white/20 dark:border-white/10">
          <button
            onClick={onCancel}
            className="px-4 h-8 rounded-md text-sm bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60 transition-colors"
          >
            取消
          </button>
        </div>
      </div>
    </div>,
    document.body
  );
}