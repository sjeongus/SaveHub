import { useState } from "react";
import { Link, useParams } from "react-router";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { AlertTriangle, CheckCircle2, ChevronDown, Download, Hash, History, Image as ImageIcon, Layers3, Loader2, Paperclip, RotateCcw, Save, Tag } from "lucide-react";
import { api, type Revision, type Slot } from "@/lib/api";
import { itemEnter } from "@/lib/motion";
import { cn, fmtSize, fullTime, short, timeAgo } from "@/lib/utils";
import { Crumbs, PageHeader } from "@/components/layout";
import { SystemTile } from "@/components/icons/systems";
import { DeviceIcon } from "@/components/icons/devices";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

function slotIcon(s: Slot) {
  if (s.key.save_type === "state") return <Layers3 className="size-4" />;
  if (s.key.core_name.startsWith("part:")) return <Paperclip className="size-4" />;
  return <Save className="size-4" />;
}

function RevisionRow({ r, active, names, onRollback }: { r: Revision; active: boolean; names: Record<string, string>; onRollback: () => void }) {
  const [open, setOpen] = useState(false);
  const invalid = !!r.metadata?.["validation_error"];
  return (
    <motion.li layout initial={{ opacity: 0, x: -6 }} animate={{ opacity: 1, x: 0 }} className="relative pl-7">
      <span className={cn("absolute left-1.5 top-2 size-3 rounded-full border-2", active ? "border-success bg-success" : invalid ? "border-destructive bg-card" : "border-primary/60 bg-card")} />
      <div className={cn("rounded-xl border bg-background/40 p-3 transition", active && "border-success/50 bg-success/5")}>
        <div className="flex flex-wrap items-center gap-2">
          {r.thumb_url && <img src={r.thumb_url} alt="" className="h-12 w-16 rounded-md object-cover [image-rendering:pixelated]" />}
          <div className="min-w-0 flex-1 basis-36">
            <div className="flex flex-wrap items-center gap-1.5 text-sm">
              {active && (
                <Badge variant="success">
                  <CheckCircle2 /> Current
                </Badge>
              )}
              {invalid && <Badge variant="destructive">Failed validation</Badge>}
              <Badge variant="secondary">
                <DeviceIcon kind="handheld" /> {names[r.source_device_id || ""] || r.source_device_id || "hub"}
              </Badge>
              <span className="font-mono text-xs text-muted-foreground">{short(r.sha256)}</span>
            </div>
            <div className="mt-1 text-xs text-muted-foreground">
              <Tooltip content={`Saved on device ${fullTime(r.source_mtime)} · received ${fullTime(r.ingested_at)}`}>
                <span>
                  saved {timeAgo(r.source_mtime)} · {fmtSize(r.byte_size)}
                </span>
              </Tooltip>
            </div>
          </div>
          <div className="flex items-center gap-1">
            <Button asChild variant="ghost" size="icon">
              <a href={r.file_url} title="Download">
                <Download />
              </a>
            </Button>
            {!active && !invalid && (
              <Button variant="outline" size="sm" onClick={onRollback}>
                <RotateCcw /> Restore
              </Button>
            )}
            {r.metadata && (
              <Button variant="ghost" size="icon" onClick={() => setOpen(!open)} title="Details">
                <ChevronDown className={cn("transition", open && "rotate-180")} />
              </Button>
            )}
          </div>
        </div>
        <AnimatePresence>
          {open && r.metadata && (
            <motion.pre initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} exit={{ height: 0, opacity: 0 }} className="mt-2 overflow-hidden rounded-lg bg-muted/60 p-2 text-[11px] leading-relaxed text-muted-foreground">
              {JSON.stringify(r.metadata, null, 2)}
            </motion.pre>
          )}
        </AnimatePresence>
      </div>
    </motion.li>
  );
}

function SlotCard({ s, names, index, onRollback }: { s: Slot; names: Record<string, string>; index: number; onRollback: (r: Revision) => void }) {
  const [expanded, setExpanded] = useState(false);
  const activeRev = s.revisions.find((r) => r.sha256 === s.active_sha256);
  const shown = expanded ? s.revisions : s.revisions.slice(0, 3);
  return (
    <motion.div {...itemEnter(index)} className="rounded-2xl border bg-card/70 p-4 sm:p-5">
      <div className="flex flex-wrap items-center gap-3">
        <div className="grid size-9 place-items-center rounded-lg bg-accent text-accent-foreground">{slotIcon(s)}</div>
        <div className="min-w-0 flex-1 basis-48">
          <div className="font-semibold">{s.label}</div>
          <div className="text-xs text-muted-foreground">
            {s.revisions.length} revision{s.revisions.length === 1 ? "" : "s"} · current {activeRev ? `from ${names[activeRev.source_device_id || ""] || "hub"}, ${timeAgo(activeRev.source_mtime)}` : "not set"}
          </div>
        </div>
        {activeRev?.thumb_url && <img src={activeRev.thumb_url} className="h-16 rounded-lg shadow [image-rendering:pixelated]" alt="" />}
      </div>
      {s.holders && s.holders.length > 0 && (
        <div className="mt-4 flex flex-wrap gap-2">
          {s.holders.map((h) => (
            <Tooltip key={h.device_id} content={h.current ? "Has the current version" : `Has ${short(h.sha256)} (older)`}>
              <span className={cn("flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs", h.current ? "border-success/40 bg-success/10 text-success" : "border-warning/40 bg-warning/10 text-warning")}>
                <DeviceIcon kind={h.icon} className="size-3.5" /> {h.name}
              </span>
            </Tooltip>
          ))}
        </div>
      )}
      <ul className="relative mt-4 space-y-2 before:absolute before:bottom-2 before:left-[11px] before:top-2 before:w-px before:bg-border">
        {shown.map((r) => (
          <RevisionRow key={r.sha256} r={r} active={r.sha256 === s.active_sha256} names={names} onRollback={() => onRollback(r)} />
        ))}
      </ul>
      {s.revisions.length > 3 && (
        <Button variant="ghost" size="sm" className="mt-2" onClick={() => setExpanded(!expanded)}>
          <History /> {expanded ? "Show less" : `Show all ${s.revisions.length}`}
        </Button>
      )}
    </motion.div>
  );
}

export function GamePage() {
  const { gid = "" } = useParams();
  const id = decodeURIComponent(gid);
  const qc = useQueryClient();
  const { data, isLoading } = useQuery({ queryKey: ["game", id], queryFn: () => api.game(id), refetchInterval: 15000 });
  const [pending, setPending] = useState<{ slot: Slot; rev: Revision } | null>(null);
  const rollback = useMutation({
    mutationFn: () => api.rollback(pending!.slot.key, pending!.rev.sha256),
    onSuccess: () => {
      toast.success("Restored. Sending it to every device that syncs this game.");
      setPending(null);
      qc.invalidateQueries({ queryKey: ["game", id] });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (isLoading || !data) return <Skeleton className="h-64" />;
  const g = data.game;
  const open = (data.conflicts || []).filter((c) => c.status === "open");
  const battery = data.slots.filter((s) => s.key.save_type === "battery");
  const states = data.slots.filter((s) => s.key.save_type === "state");
  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: g.system_id.toUpperCase() }, { label: g.canonical_stem }]} />
      <PageHeader
        icon={g.cover_url ? <img src={g.cover_url} className="size-20 rounded-2xl object-cover shadow-lg" alt="" /> : <SystemTile id={g.system_id} size={80} />}
        title={g.canonical_stem}
        subtitle={
          <span className="flex flex-wrap items-center gap-2">
            {(g.aliases || []).map((a) => (
              <Badge key={a} variant="outline">
                <Tag /> {a}
              </Badge>
            ))}
            {g.rom_crc32 && (
              <Badge variant="outline">
                <Hash /> CRC {g.rom_crc32}
              </Badge>
            )}
          </span>
        }
      />
      {open.length > 0 && (
        <Link to="/conflicts" className="mb-6 flex items-center gap-3 rounded-xl border border-destructive/40 bg-destructive/10 p-4 text-sm text-destructive transition hover:bg-destructive/15">
          <AlertTriangle className="size-5 shrink-0" />
          <span>
            {open.length} open conflict{open.length === 1 ? "" : "s"}: SaveHub has stopped sending this save until you decide. Review it →
          </span>
        </Link>
      )}
      <h2 className="mb-3 flex items-center gap-2 text-sm font-medium text-muted-foreground">
        <Save className="size-4" /> Saves
      </h2>
      <div className="mb-10 grid gap-4 lg:grid-cols-2">
        {battery.length === 0 && <div className="text-sm text-muted-foreground">No battery saves yet.</div>}
        {battery.map((s, i) => (
          <SlotCard key={s.key.core_name + s.key.slot} s={s} names={data.device_names} index={i} onRollback={(rev) => setPending({ slot: s, rev })} />
        ))}
      </div>
      <h2 className="mb-3 flex items-center gap-2 text-sm font-medium text-muted-foreground">
        <ImageIcon className="size-4 shrink-0" />
        <span>
          Save states <span className="font-normal">(only shared between identical emulator cores)</span>
        </span>
      </h2>
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {states.length === 0 && <div className="text-sm text-muted-foreground">No save states yet.</div>}
        {states.map((s, i) => (
          <SlotCard key={s.key.core_name + s.key.slot} s={s} names={data.device_names} index={i} onRollback={(rev) => setPending({ slot: s, rev })} />
        ))}
      </div>
      <Dialog open={!!pending} onOpenChange={(v) => !v && setPending(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Restore this version?</DialogTitle>
            <DialogDescription>
              It becomes the current {pending?.slot.label.toLowerCase()} and goes to every device that syncs this game. The version it replaces stays in history.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="ghost" onClick={() => setPending(null)}>
              Cancel
            </Button>
            <Button onClick={() => rollback.mutate()} disabled={rollback.isPending}>
              {rollback.isPending ? <Loader2 className="animate-spin" /> : <RotateCcw />} Restore and send
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
