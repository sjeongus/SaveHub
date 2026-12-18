import { motion } from "motion/react";
import { useId } from "react";
import { cn } from "@/lib/utils";

/** Segmented control with an animated selection pill. */
export function Segmented<T extends string>({
  value,
  onChange,
  options,
  className,
  disabled,
}: {
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: React.ReactNode }[];
  className?: string;
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <div className={cn("inline-flex w-full rounded-xl bg-muted p-1", disabled && "pointer-events-none opacity-60", className)}>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            if (o.value !== value) onChange(o.value);
          }}
          className={cn(
            "relative flex-1 rounded-lg px-2.5 py-1.5 text-xs font-medium transition-colors",
            o.value === value ? "text-foreground" : "text-muted-foreground hover:text-foreground",
          )}
        >
          {o.value === value && (
            <motion.span layoutId={`seg-${id}`} className="absolute inset-0 rounded-lg bg-background shadow-sm" transition={{ type: "spring", stiffness: 500, damping: 36 }} />
          )}
          <span className="relative z-10 flex items-center justify-center gap-1.5">{o.label}</span>
        </button>
      ))}
    </div>
  );
}
