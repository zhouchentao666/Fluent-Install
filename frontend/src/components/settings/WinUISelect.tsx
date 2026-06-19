import { cn } from "@/lib/utils";
import { ChevronDown, Check } from "lucide-react";
import { AnimatePresence, motion } from "framer-motion";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";

export interface WinUISelectOption<T extends string> {
  value: T;
  label: string;
}

interface WinUISelectProps<T extends string> {
  value: T;
  options: WinUISelectOption<T>[];
  onChange: (value: T) => void;
  placeholder?: string;
  className?: string;
}

export default function WinUISelect<T extends string>({
  value,
  options,
  onChange,
  placeholder = "请选择",
  className,
}: WinUISelectProps<T>) {
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const [menuStyle, setMenuStyle] = useState<React.CSSProperties>({});
  const selectedLabel = options.find((o) => o.value === value)?.label || placeholder;

  useLayoutEffect(() => {
    if (!open || !triggerRef.current) return;
    const rect = triggerRef.current.getBoundingClientRect();
    setMenuStyle({
      position: "fixed",
      top: rect.bottom + 4,
      right: window.innerWidth - rect.right,
      minWidth: rect.width,
      zIndex: 9999,
    });
  }, [open]);

  useEffect(() => {
    if (!open) return;

    const handleClickOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      const insideTrigger = triggerRef.current?.contains(target) ?? false;
      const insideMenu = menuRef.current?.contains(target) ?? false;
      if (!insideTrigger && !insideMenu) {
        setOpen(false);
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
      }
    };

    const handleResize = () => setOpen(false);

    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    window.addEventListener("resize", handleResize);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("resize", handleResize);
    };
  }, [open]);

  const handleSelect = (next: T) => {
    if (next !== value) {
      onChange(next);
    }
    setOpen(false);
  };

  return (
    <div className={cn("relative inline-block", className)}>
      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((s) => !s)}
        className={cn(
          "flex items-center justify-between gap-2 min-w-[120px] h-8 px-3 rounded-md",
          "bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10",
          "text-sm text-foreground outline-none",
          "hover:bg-white/50 dark:hover:bg-black/50 hover:border-white/40 dark:hover:border-white/20",
          "focus-visible:ring-2 focus-visible:ring-primary/50",
          open && "bg-white/50 dark:bg-black/50 border-white/40 dark:border-white/20"
        )}
      >
        <span className="truncate">{selectedLabel}</span>
        <motion.span
          animate={{ rotate: open ? 180 : 0 }}
          transition={{ duration: 0.2, ease: "easeInOut" }}
          className="flex-shrink-0"
        >
          <ChevronDown className="w-4 h-4 text-foreground/60" />
        </motion.span>
      </button>

      {open &&
        createPortal(
          <AnimatePresence>
            <motion.div
              ref={menuRef}
              initial={{ opacity: 0, y: -4, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: -4, scale: 0.98 }}
              transition={{ duration: 0.15, ease: "easeOut" }}
              style={menuStyle}
              className={cn(
                "rounded-lg overflow-hidden",
                "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
                "border border-white/30 dark:border-white/10 shadow-lg"
              )}
            >
              <div className="flex flex-col py-1">
                {options.map((option) => {
                  const active = option.value === value;
                  return (
                    <button
                      key={option.value}
                      type="button"
                      onClick={() => handleSelect(option.value)}
                      className={cn(
                        "flex items-center justify-between gap-3 px-3 py-2 text-sm text-left",
                        "hover:bg-black/5 dark:hover:bg-white/10 transition-colors",
                        active && "text-primary font-medium"
                      )}
                    >
                      <span className="truncate">{option.label}</span>
                      {active && <Check className="w-4 h-4 flex-shrink-0" />}
                    </button>
                  );
                })}
              </div>
            </motion.div>
          </AnimatePresence>,
          document.body
        )}
    </div>
  );
}
