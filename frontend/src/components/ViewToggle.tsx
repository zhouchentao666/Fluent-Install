import { cn } from "@/lib/utils";

interface ViewToggleProps {
  active: boolean;
  onClick: () => void;
  icon: React.ReactNode;
  activeIcon: React.ReactNode;
}

export function ViewToggle({ active, onClick, icon, activeIcon }: ViewToggleProps) {
  return (
    <button
      onClick={onClick}
      className={cn(
        "p-1.5 rounded transition-colors",
        active ? "bg-white/60 text-foreground" : "text-foreground/50 hover:text-foreground/80"
      )}
    >
      {active ? activeIcon : icon}
    </button>
  );
}