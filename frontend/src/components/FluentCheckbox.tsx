import { cn } from "@/lib/utils";

interface FluentCheckboxProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  className?: string;
  disabled?: boolean;
}

export default function FluentCheckbox({
  checked,
  onChange,
  label,
  className,
  disabled,
}: FluentCheckboxProps) {
  return (
    <label
      className={cn(
        "winui-checkbox",
        checked ? "is-checked" : "is-unchecked",
        disabled && "is-disabled",
        className
      )}
    >
      <button
        type="button"
        role="checkbox"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => !disabled && onChange(!checked)}
        className="winui-checkbox-inner"
      >
        <span className="winui-checkbox-box">
          <span
            className={cn(
              "winui-checkbox-glyph winui-check-glyph",
              checked && "checked"
            )}
          >
            &#xE73E;
          </span>
        </span>
        <span className="winui-checkbox-content">{label}</span>
      </button>
    </label>
  );
}