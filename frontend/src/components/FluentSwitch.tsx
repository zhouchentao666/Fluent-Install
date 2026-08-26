import { useRef, useState, useCallback } from "react";
import { cn } from "@/lib/utils";

interface FluentSwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  className?: string;
}

export default function FluentSwitch({
  checked,
  onChange,
  disabled,
  className,
}: FluentSwitchProps) {
  const [isPressed, setIsPressed] = useState(false);
  const [isDragging, setIsDragging] = useState(false);
  const [currentTx, setCurrentTx] = useState(checked ? 20 : 0);
  const dragState = useRef({
    startX: 0,
    initialChecked: false,
    moved: false,
    didToggle: false,
  });

  const onDown = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (disabled) return;
      e.currentTarget.setPointerCapture(e.pointerId);
      const initial = checked;
      dragState.current = { startX: e.clientX, initialChecked: initial, moved: false, didToggle: false };
      setIsPressed(true);
      setIsDragging(true);
      setCurrentTx(initial ? 20 : 0);
    },
    [checked, disabled]
  );

  const onMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!isDragging) return;
      const delta = e.clientX - dragState.current.startX;
      if (Math.abs(delta) > 3) dragState.current.moved = true;
      const initial = dragState.current.initialChecked;
      const next = initial ? 20 + delta : delta;
      setCurrentTx(Math.max(0, Math.min(20, next)));
    },
    [isDragging]
  );

  const onUp = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!isDragging) return;
      if (e.currentTarget.hasPointerCapture(e.pointerId)) {
        e.currentTarget.releasePointerCapture(e.pointerId);
      }
      setIsDragging(false);
      setIsPressed(false);
      dragState.current.didToggle = true;
      if (dragState.current.moved) {
        const shouldToggle = dragState.current.initialChecked
          ? currentTx <= 10
          : currentTx >= 10;
        onChange(shouldToggle ? !dragState.current.initialChecked : dragState.current.initialChecked);
      } else {
        onChange(!dragState.current.initialChecked);
      }
    },
    [isDragging, currentTx, onChange]
  );

  const knobTranslate = isDragging || isPressed ? currentTx : checked ? 20 : 0;

  return (
    <div className={cn("winui-switch-wrap", disabled && "is-disabled", className)}>
      <div
        className={cn(
          "winui-switch",
          checked && "is-on",
          isPressed && "is-pressed",
          isDragging && "dragging"
        )}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
      >
        <div className="winui-switch-track" />
        <div
          className="winui-switch-knob"
          style={{
            transform: `translateX(${knobTranslate}px)`,
            transition: isDragging || isPressed ? "none" : `transform var(--winui-fast-duration) var(--winui-fast-out-slow-in)`,
          }}
        >
          <div className="winui-switch-thumb" />
        </div>
      </div>
    </div>
  );
}