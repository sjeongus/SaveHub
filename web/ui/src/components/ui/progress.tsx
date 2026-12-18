import * as React from "react";
import * as P from "@radix-ui/react-progress";
import { cn } from "@/lib/utils";

/** Progress bar; omit value for an indeterminate animated bar. */
export function Progress({ value, className }: { value?: number; className?: string }) {
  return (
    <P.Root className={cn("relative h-1.5 w-full overflow-hidden rounded-full bg-muted", className)} value={value}>
      {value == null ? (
        <div className="indeterminate absolute inset-y-0 left-0 w-2/5 rounded-full bg-gradient-to-r from-primary to-cyan-400" />
      ) : (
        <P.Indicator
          className="h-full rounded-full bg-gradient-to-r from-primary to-cyan-400 transition-transform duration-500"
          style={{ transform: `translateX(-${100 - Math.min(100, Math.max(0, value))}%)` }}
        />
      )}
    </P.Root>
  );
}
