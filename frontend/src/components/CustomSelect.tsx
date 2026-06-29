import { useState, useEffect, useRef } from "react";
import { cn } from "@/lib/utils";
import { ChevronDown20Regular } from "@fluentui/react-icons";

interface CustomSelectProps<T extends string> {
  value: T;
  onChange: (value: T) => void;
  options: { value: T; label: string }[];
  icon?: React.ReactNode;
}

export function CustomSelect<T extends string>({
  value,
  onChange,
  options,
  icon,
}: CustomSelectProps<T>) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const selected = options.find((o) => o.value === value);

  useEffect(() => {
    const handle = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", handle);
    return () => document.removeEventListener("mousedown", handle);
  }, []);

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className={cn(
          "flex items-center gap-2 h-9 px-3 rounded-md",
          "bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10",
          "text-sm hover:bg-white/50 dark:hover:bg-black/50 transition-colors"
        )}
      >
        {icon}
        <span>{selected?.label}</span>
        <ChevronDown20Regular
          className={cn("size-4 text-muted-foreground transition-transform", open && "rotate-180")}
        />
      </button>
      {open && (
        <div
          className={cn(
            "absolute right-0 top-full mt-1 min-w-[140px] z-50 rounded-lg overflow-hidden",
            "bg-white/80 dark:bg-black/80 backdrop-blur-xl",
            "border border-white/30 dark:border-white/10 shadow-2xl"
          )}
        >
          {options.map((opt) => (
            <button
              key={opt.value}
              type="button"
              onClick={() => {
                onChange(opt.value);
                setOpen(false);
              }}
              className={cn(
                "w-full px-3 py-2 text-sm text-left transition-colors",
                opt.value === value
                  ? "bg-black/5 dark:bg-white/10"
                  : "hover:bg-black/5 dark:hover:bg-white/10"
              )}
            >
              {opt.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}