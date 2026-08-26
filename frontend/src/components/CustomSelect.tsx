import { useState, useEffect, useLayoutEffect, useRef, useCallback } from "react";
import { cn } from "@/lib/utils";
import { createPortal } from "react-dom";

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
  const [closing, setClosing] = useState(false);
  const [chevronState, setChevronState] = useState<"idle" | "pressing" | "releasing">("idle");
  const triggerRef = useRef<HTMLButtonElement>(null);
  const flyoutRef = useRef<HTMLDivElement>(null);
  const [menuStyle, setMenuStyle] = useState<React.CSSProperties>({});
  const [opensUp, setOpensUp] = useState(false);
  const [flyoutReady, setFlyoutReady] = useState(false);
  const chevronTimerRef = useRef<number | null>(null);
  const selected = options.find((o) => o.value === value);

  const close = useCallback(() => {
    setClosing(true);
    setFlyoutReady(false);
    setTimeout(() => {
      setOpen(false);
      setClosing(false);
    }, 83);
  }, []);

  useLayoutEffect(() => {
    if (!open || !triggerRef.current) return;
    const rect = triggerRef.current.getBoundingClientRect();
    const viewHeight = window.innerHeight;
    const gap = 4;
    const margin = 8;
    const spaceBelow = viewHeight - rect.bottom - gap - margin;
    const spaceAbove = rect.top - gap - margin;
    const up = spaceBelow < 200 && spaceAbove > spaceBelow;
    setOpensUp(up);

    const estimatedHeight = Math.min(options.length * 36 + 8, 504);
    const maxH = up
      ? Math.min(estimatedHeight, spaceAbove)
      : Math.min(estimatedHeight, spaceBelow);

    setMenuStyle({
      position: "fixed",
      left: rect.left,
      minWidth: rect.width,
      zIndex: 9999,
      ...(up
        ? { bottom: viewHeight - rect.top + gap }
        : { top: rect.bottom + gap }),
      maxHeight: maxH,
    });
    setFlyoutReady(false);
    requestAnimationFrame(() => setFlyoutReady(true));
  }, [open, options.length]);

  useEffect(() => {
    if (!open) return;

    const handleClickOutside = (e: MouseEvent) => {
      const target = e.target as Node;
      const insideTrigger = triggerRef.current?.contains(target) ?? false;
      const insideMenu = flyoutRef.current?.contains(target) ?? false;
      if (!insideTrigger && !insideMenu) {
        close();
      }
    };

    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };

    const handleResize = () => close();

    document.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("keydown", handleKeyDown);
    window.addEventListener("resize", handleResize);
    return () => {
      document.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("resize", handleResize);
    };
  }, [open, close]);

  const onChevronDown = () => {
    if (chevronTimerRef.current !== null) clearTimeout(chevronTimerRef.current);
    setChevronState("pressing");
  };

  const onChevronUp = () => {
    if (chevronState === "pressing") {
      setChevronState("releasing");
      chevronTimerRef.current = window.setTimeout(() => {
        setChevronState("idle");
        chevronTimerRef.current = null;
      }, 300);
    }
  };

  const toggle = () => {
    if (open) {
      close();
    } else {
      setOpen(true);
      setClosing(false);
    }
  };

  return (
    <div className={cn("winui-combo-box", open && "is-drop-down-open")}>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-expanded={open}
        onClick={toggle}
        onPointerDown={onChevronDown}
        onPointerUp={onChevronUp}
        onPointerLeave={onChevronUp}
        className="winui-combo-btn"
      >
        <span className="winui-combo-content">
          {icon}
          {selected?.label}
        </span>
        <span className={cn("winui-combo-chevron", chevronState !== "idle" && chevronState)}>
          <svg width="8.1" height="4.6" viewBox="0 0 8.098 4.598" fill="currentColor">
            <path d="M.195.195C.39 0 .708 0 .903.195L4.049 3.342 7.195.195C7.39 0 7.708 0 7.903.195C8.098.39 8.098.708 7.903.903L4.403 4.403C4.208 4.598 3.89 4.598 3.695 4.403L.195.903C0 .708 0 .39 .195.195Z" />
          </svg>
        </span>
      </button>

      {open &&
        createPortal(
          <>
            <div className="winui-combo-overlay" onPointerDown={close} onContextMenu={(e) => e.preventDefault()} />
            <div
              ref={flyoutRef}
              style={menuStyle}
              className={cn(
                "winui-combo-flyout",
                flyoutReady && "is-positioned",
                opensUp && "opens-up",
                closing && "is-closing"
              )}
              role="listbox"
            >
              <div className="winui-combo-shadow" />
              <div className="winui-combo-flyout-inner">
                {options.map((opt) => {
                  const active = opt.value === value;
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      role="option"
                      aria-selected={active}
                      onClick={() => {
                        onChange(opt.value);
                        close();
                      }}
                      className={cn("winui-combo-item", active && "selected")}
                    >
                      <span className="winui-combo-item-layout">
                        {active && <span className="winui-combo-item-pill" />}
                        <span className="winui-combo-item-content">{opt.label}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
            </div>
          </>,
          document.body
        )}
    </div>
  );
}