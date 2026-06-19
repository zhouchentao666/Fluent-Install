import { cn } from "@/lib/utils";
import { ChevronDown } from "lucide-react";
import { AnimatePresence, motion } from "framer-motion";
import { useState } from "react";

interface SettingsExpandarProps {
  title: string;
  subtitle?: string;
  children?: React.ReactNode;
  className?: string;
  icon?: React.ReactNode;
  trailing?: React.ReactNode;
}

export default function SettingsExpandar({
  title,
  subtitle,
  children,
  className,
  icon,
  trailing,
}: SettingsExpandarProps) {
  const [showDetail, setShowDetail] = useState(false);
  const hasDetail = !!children;

  return (
    <div className="flex flex-col w-full gap-0">
      <div
        className={cn(
          "flex flex-col gap-2 w-full bg-white/40 dark:bg-black/40 border border-white/30 dark:border-white/10 rounded-lg p-4 backdrop-blur-md",
          showDetail && "rounded-b-none",
          hasDetail && "hover:bg-white/50 dark:hover:bg-black/50 cursor-pointer",
          className
        )}
        onClick={() => hasDetail && setShowDetail((s) => !s)}
      >
        <div className="flex justify-between items-center">
          <div className="flex gap-4 items-center">
            <div className="w-8 h-8 flex items-center justify-center">
              {icon}
            </div>
            <div className="flex flex-col">
              <h2 className="text-base font-semibold">{title}</h2>
              {subtitle && (
                <p className="text-sm text-muted-foreground">{subtitle}</p>
              )}
            </div>
          </div>

          <div className="flex gap-2 items-center">
            {trailing}
            {hasDetail && (
              <motion.div
                animate={{ rotate: showDetail ? 180 : 0 }}
                transition={{ duration: 0.2, ease: "easeInOut" }}
                className="flex items-center justify-center"
              >
                <ChevronDown className="w-4 h-4 text-foreground/60" />
              </motion.div>
            )}
          </div>
        </div>
      </div>

      <AnimatePresence initial={false}>
        {showDetail && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: "auto", opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: "easeInOut" }}
            className="overflow-hidden"
          >
            <div className="w-full bg-white/30 dark:bg-black/30 border border-t-0 border-white/20 dark:border-white/10 p-4 flex flex-col gap-4 last:rounded-b-lg backdrop-blur-md">
              {children}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

interface SettingsExpandarDetailProps {
  desc?: string;
  trailing?: React.ReactNode;
  children?: React.ReactNode;
}

export function SettingsExpandarDetail({
  desc,
  trailing,
  children,
}: SettingsExpandarDetailProps) {
  return (
    <div className="w-full flex items-center justify-between gap-4">
      <p className="text-sm text-foreground/80">{desc}</p>
      {trailing}
      {children}
    </div>
  );
}
