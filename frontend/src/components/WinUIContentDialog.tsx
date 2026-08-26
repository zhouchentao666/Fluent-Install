import { useState, useCallback, useEffect } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";

interface WinUIContentDialogProps {
  open: boolean;
  onClose: (result: "primary" | "secondary" | "close") => void;
  title?: string;
  content: React.ReactNode;
  primaryText?: string;
  secondaryText?: string;
  closeText?: string;
  defaultButton?: "primary" | "secondary" | "close";
}

export default function WinUIContentDialog({
  open,
  onClose,
  title,
  content,
  primaryText,
  secondaryText,
  closeText,
  defaultButton,
}: WinUIContentDialogProps) {
  const [visible, setVisible] = useState(false);
  const [closing, setClosing] = useState(false);
  const [entering, setEntering] = useState(false);

  useEffect(() => {
    if (open) {
      setVisible(true);
      setClosing(false);
      setEntering(true);
      requestAnimationFrame(() => {
        requestAnimationFrame(() => setEntering(false));
      });
    } else {
      if (visible && !closing) {
        setClosing(true);
        setTimeout(() => {
          setVisible(false);
          setClosing(false);
        }, 167);
      }
    }
  }, [open]);

  const closeWithResult = useCallback(
    (result: "primary" | "secondary" | "close") => {
      if (closing) return;
      setClosing(true);
      setTimeout(() => {
        setVisible(false);
        setClosing(false);
        onClose(result);
      }, 167);
    },
    [closing, onClose]
  );

  useEffect(() => {
    if (!visible) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        closeWithResult("close");
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [visible, closeWithResult]);

  if (!visible) return null;

  const hasPrimary = !!primaryText;
  const hasSecondary = !!secondaryText;
  const hasClose = !!closeText;
  const buttonCount = [hasPrimary, hasSecondary, hasClose].filter(Boolean).length;

  return createPortal(
    <div
      className={cn(
        "winui-content-dialog-overlay",
        closing && "is-closing",
        entering && "is-entering"
      )}
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) closeWithResult("close");
      }}
    >
      <section className="winui-content-dialog" role="dialog" aria-modal="true">
        <div className="winui-content-dialog-content">
          {title && <h2 className="winui-content-dialog-title">{title}</h2>}
          <div className="winui-content-dialog-body">{content}</div>
        </div>
        <div
          className={cn(
            "winui-content-dialog-command-space",
            buttonCount === 3 && "three-buttons",
            buttonCount === 2 && "two-buttons",
            buttonCount === 1 && "one-button"
          )}
        >
          {hasPrimary && (
            <button
              type="button"
              className={cn(
                "winui-content-dialog-btn winui-content-dialog-primary",
                defaultButton === "primary" && "is-accent"
              )}
              onClick={() => closeWithResult("primary")}
            >
              {primaryText}
            </button>
          )}
          {hasSecondary && (
            <button
              type="button"
              className={cn(
                "winui-content-dialog-btn winui-content-dialog-secondary",
                defaultButton === "secondary" && "is-accent"
              )}
              onClick={() => closeWithResult("secondary")}
            >
              {secondaryText}
            </button>
          )}
          {hasClose && (
            <button
              type="button"
              className={cn(
                "winui-content-dialog-btn winui-content-dialog-close-btn",
                defaultButton === "close" && "is-accent"
              )}
              onClick={() => closeWithResult("close")}
            >
              {closeText}
            </button>
          )}
        </div>
      </section>
    </div>,
    document.body
  );
}

interface DialogRequest {
  id: number;
  title?: string;
  content: React.ReactNode;
  primaryText?: string;
  secondaryText?: string;
  closeText?: string;
  defaultButton?: "primary" | "secondary" | "close";
  resolve: (result: "primary" | "secondary" | "close") => void;
}

let dialogId = 0;
const listeners = new Set<(req: DialogRequest | null) => void>();

function emitDialog(req: DialogRequest | null) {
  listeners.forEach((fn) => fn(req));
}

export function winuiConfirm(
  message: string,
  title?: string
): Promise<boolean> {
  return new Promise((resolve) => {
    const id = ++dialogId;
    const req: DialogRequest = {
      id,
      title: title || "",
      content: message,
      primaryText: "确定",
      closeText: "取消",
      defaultButton: "primary",
      resolve: (result) => {
        emitDialog(null);
        resolve(result === "primary");
      },
    };
    emitDialog(req);
  });
}

export function useWinUIDialog() {
  const [current, setCurrent] = useState<DialogRequest | null>(null);

  useEffect(() => {
    listeners.add(setCurrent);
    return () => {
      listeners.delete(setCurrent);
    };
  }, []);

  const handleClose = useCallback(
    (result: "primary" | "secondary" | "close") => {
      current?.resolve(result);
    },
    [current]
  );

  return { dialog: current, handleClose };
}