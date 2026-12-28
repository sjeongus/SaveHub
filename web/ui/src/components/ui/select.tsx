import * as React from "react";
import * as S from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "@/lib/utils";

export function Select({
  value,
  onValueChange,
  options,
  placeholder,
  className,
}: {
  value?: string;
  onValueChange: (v: string) => void;
  options: { value: string; label: string }[];
  placeholder?: string;
  className?: string;
}) {
  return (
    <S.Root value={value} onValueChange={onValueChange}>
      <S.Trigger
        className={cn(
          "inline-flex h-8 min-w-0 items-center justify-between gap-2 rounded-lg border bg-background/60 px-2.5 text-xs outline-none transition hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 [&>span:first-child]:truncate",
          className,
        )}
      >
        <S.Value placeholder={placeholder} />
        <S.Icon className="shrink-0">
          <ChevronDown className="size-3.5 opacity-60" />
        </S.Icon>
      </S.Trigger>
      <S.Portal>
        <S.Content position="popper" sideOffset={4} className="z-50 max-h-[var(--radix-select-content-available-height)] min-w-40 max-w-[calc(100vw-1rem)] overflow-hidden rounded-xl border bg-popover p-1 shadow-xl data-[state=open]:animate-in data-[state=open]:fade-in-0">
          <S.Viewport>
            {options.map((o) => (
              <S.Item
                key={o.value}
                value={o.value}
                className="relative flex cursor-pointer select-none items-center rounded-lg py-1.5 pl-7 pr-2 text-xs outline-none data-[highlighted]:bg-accent"
              >
                <S.ItemIndicator className="absolute left-2">
                  <Check className="size-3.5" />
                </S.ItemIndicator>
                <S.ItemText>{o.label}</S.ItemText>
              </S.Item>
            ))}
          </S.Viewport>
        </S.Content>
      </S.Portal>
    </S.Root>
  );
}
