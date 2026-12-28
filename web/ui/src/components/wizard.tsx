import { useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { QRCodeSVG } from "qrcode.react";
import { Check, CheckCircle2, Copy, Loader2 } from "lucide-react";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";

export type StepState = "done" | "active" | "todo";

/** One step of a vertical wizard. Only the active step shows its body. */
export function WizardStep({
  n,
  title,
  summary,
  state,
  onOpen,
  last,
  children,
}: {
  n: number;
  title: string;
  summary?: React.ReactNode;
  state: StepState;
  onOpen?: () => void;
  last?: boolean;
  children?: React.ReactNode;
}) {
  return (
    <div className="relative flex gap-4">
      <div className="flex flex-col items-center">
        <button
          type="button"
          disabled={!onOpen || state === "todo"}
          onClick={onOpen}
          className={cn(
            "grid size-9 shrink-0 place-items-center rounded-full border text-sm font-semibold transition",
            state === "done" && "border-success bg-success text-black/80 hover:brightness-110",
            state === "active" && "border-primary bg-primary text-primary-foreground shadow-[0_0_0_6px] shadow-primary/15",
            state === "todo" && "bg-muted text-muted-foreground",
          )}
        >
          {state === "done" ? <Check className="size-4" /> : n}
        </button>
        {!last && <div className={cn("mt-1 w-px flex-1", state === "done" ? "bg-success/50" : "bg-border")} />}
      </div>
      <div className={cn("min-w-0 flex-1", last ? "pb-2" : "pb-8")}>
        <button type="button" disabled={!onOpen || state === "todo"} onClick={onOpen} className="mb-1 flex min-h-9 items-center text-left">
          <span className={cn("text-base font-semibold", state === "todo" && "text-muted-foreground")}>{title}</span>
        </button>
        {state !== "active" && summary && <div className="text-sm text-muted-foreground">{summary}</div>}
        <AnimatePresence initial={false}>
          {state === "active" && (
            <motion.div initial={{ opacity: 0, height: 0 }} animate={{ opacity: 1, height: "auto" }} exit={{ opacity: 0, height: 0 }} transition={{ duration: 0.22 }} className="overflow-hidden">
              <div className="pt-2">{children}</div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
    </div>
  );
}

export function CopyText({ text, label, className, mono = true }: { text: string; label?: string; className?: string; mono?: boolean }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      onClick={() => {
        navigator.clipboard?.writeText(text);
        setCopied(true);
        setTimeout(() => setCopied(false), 1500);
      }}
      className={cn("group inline-flex max-w-full items-center gap-2 rounded-lg border bg-background/60 px-2.5 py-1.5 text-left text-xs transition hover:border-primary/50", mono && "font-mono", className)}
      title="Copy"
    >
      <span className="min-w-0 break-all">{label ?? text}</span>
      {copied ? <Check className="size-3.5 shrink-0 text-success" /> : <Copy className="size-3.5 shrink-0 text-muted-foreground group-hover:text-foreground" />}
    </button>
  );
}

/** The hub's Syncthing ID as a QR code plus copyable text. */
export function HubIdCard({ id, name }: { id: string; name?: string }) {
  return (
    <div className="flex flex-wrap items-center gap-5 rounded-2xl border bg-card/60 p-4">
      <div className="rounded-xl bg-white p-2.5">
        <QRCodeSVG value={id} size={132} level="M" />
      </div>
      <div className="min-w-0 flex-1 basis-48 space-y-2">
        <div className="text-xs uppercase tracking-wide text-muted-foreground">SaveHub's Syncthing ID{name ? ` · ${name}` : ""}</div>
        <CopyText text={id} />
        <div className="text-xs text-muted-foreground">Name it “SaveHub” on the device so it's easy to recognise.</div>
      </div>
    </div>
  );
}

/** A live "waiting / done" status line. */
export function LiveStatus({ done, waiting, children }: { done?: boolean; waiting?: boolean; children: React.ReactNode }) {
  return (
    <div className={cn("flex items-center gap-2 rounded-xl border px-3 py-2.5 text-sm", done ? "border-success/40 bg-success/10" : "bg-muted/30")}>
      {done ? <CheckCircle2 className="size-4 shrink-0 text-success" /> : waiting ? <Loader2 className="size-4 shrink-0 animate-spin text-primary" /> : <span className="size-4 shrink-0" />}
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}

export function ChoiceCard({ selected, onClick, icon, title, hint, badge }: { selected?: boolean; onClick: () => void; icon: React.ReactNode; title: string; hint?: string; badge?: React.ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className={cn(
        "flex w-full items-start gap-3 rounded-2xl border bg-card/50 p-4 text-left transition hover:border-primary/50 hover:bg-card",
        selected && "border-primary bg-primary/10 ring-2 ring-primary/30",
      )}
    >
      <div className={cn("grid size-10 shrink-0 place-items-center rounded-xl bg-muted text-muted-foreground", selected && "bg-primary/20 text-primary")}>{icon}</div>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2 font-medium">
          {title} {badge}
        </div>
        {hint && <div className="mt-0.5 text-xs text-muted-foreground">{hint}</div>}
      </div>
      {selected && <CheckCircle2 className="size-5 shrink-0 text-primary" />}
    </button>
  );
}

export function NextButton({ children, ...p }: React.ComponentProps<typeof Button>) {
  return (
    <Button size="lg" className="mt-4" {...p}>
      {children}
    </Button>
  );
}
