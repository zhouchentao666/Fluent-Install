import { Checkmark20Filled } from "@fluentui/react-icons";
import { cn } from "@/lib/utils";

interface FluentCheckboxProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  label: string;
  className?: string;
}

export default function FluentCheckbox({
  checked,
  onChange,
  label,
  className,
}: FluentCheckboxProps) {
  return (
    <label
      className={cn(
        "inline-flex items-center gap-2 text-sm cursor-pointer select-none",
        className
      )}
    >
      <button
        type="button"
        onClick={() => onChange(!checked)}
        className={cn(
          "relative flex items-center justify-center w-5 h-5 rounded border transition-colors",
          checked
            ? "bg-primary border-primary text-primary-foreground"
            : "bg-white/40 dark:bg-black/40 border-white/30 dark:border-white/10 hover:bg-white/60 dark:hover:bg-black/60"
        )}
      >
        {checked && <Checkmark20Filled className="w-3.5 h-3.5" />}
      </button>
      <span>{label}</span>
    </label>
  );
}
