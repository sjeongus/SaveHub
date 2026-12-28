import { useState } from "react";
import { Link } from "react-router";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowRight, CheckCircle2, GitBranch, Loader2, ShieldCheck, Undo2 } from "lucide-react";
import { api, type ConflictView, type Revision } from "@/lib/api";
import { fmtSize, fullTime, short, timeAgo, cn } from "@/lib/utils";
import { EmptyState, PageHeader } from "@/components/layout";
import { SystemTile, SystemIcon, systemColors } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Skeleton } from "@/components/ui/skeleton";

const reasons: Record<string, { label: string; help: string }> = {
  diverged_offline: { label: "Played on two devices", help: "This device continued from an older save while another device moved ahead." },
  syncthing_conflict_file: { label: "Syncthing conflict copy", help: "Syncthing kept both versions because they changed at the same time." },
  failed_validation: { label: "Looks damaged", help: "The incoming file failed a safety check and was not sent anywhere." },
};

function Side({ title, rev, game, tone }: { title: string; rev?: Revision; game: ConflictView["game"]; tone: string }) {
  const c = systemColors[game.system_id] || "#6366f1";
  return (
    <div className={cn("flex flex-col rounded-xl border bg-background/40 p-4", tone)}>
      <div className="mb-3 text-xs font-medium uppercase tracking-wide text-muted-foreground">{title}</div>
      <div className="mb-3 grid h-32 w-full place-items-center md:aspect-video md:h-auto overflow-hidden rounded-lg" style={{ background: `linear-gradient(135deg, ${c}33, ${c}0d)` }}>
        {rev?.thumb_url ? (
          <img src={rev.thumb_url} className="size-full object-contain [image-rendering:pixelated]" alt="" />
        ) : game.cover_url ? (
          <img src={game.cover_url} className="size-full object-cover" alt="" />
        ) : (
          <SystemIcon id={game.system_id} className="size-12 opacity-80" style={{ color: c }} />
        )}
      </div>
      {rev ? (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
          <dt className="text-muted-foreground">From</dt>
          <dd>{rev.source_device_id || "hub"}</dd>
          <dt className="text-muted-foreground">Played</dt>
          <dd title={fullTime(rev.source_mtime)}>{timeAgo(rev.source_mtime)}</dd>
          <dt className="text-muted-foreground">Received</dt>
          <dd title={fullTime(rev.ingested_at)}>{timeAgo(rev.ingested_at)}</dd>
          <dt className="text-muted-foreground">Size</dt>
          <dd>{fmtSize(rev.byte_size)}</dd>
          <dt className="text-muted-foreground">Fingerprint</dt>
          <dd className="font-mono">{short(rev.sha256)}</dd>
        </dl>
      ) : (
        <div className="text-xs text-muted-foreground">No current version yet.</div>
      )}
    </div>
  );
}

function ConflictCard({ c }: { c: ConflictView }) {
  const qc = useQueryClient();
  const [busy, setBusy] = useState<string | null>(null);
  const m = useMutation({
    mutationFn: (action: string) => {
      setBusy(action);
      return api.resolve(c.id, action);
    },
    onSuccess: (r) => {
      toast.success(r.branch_game_id ? `Kept both. The other copy is now “${r.branch_game_id}”.` : "Resolved. Devices are being updated.");
      qc.invalidateQueries();
    },
    onError: (e: Error) => toast.error(e.message),
    onSettled: () => setBusy(null),
  });
  const r = reasons[c.reason] || { label: c.reason, help: "" };
  const open = c.status === "open";
  return (
    <motion.div layout initial={{ opacity: 0, y: 12 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, scale: 0.97 }} className="rounded-2xl border bg-card/70 p-4 sm:p-5">
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <SystemTile id={c.game.system_id} size={40} />
        <div className="min-w-0 flex-1 basis-48">
          <Link to={`/games/${encodeURIComponent(c.game_id)}`} className="font-semibold hover:underline">
            {c.game.canonical_stem || c.game_id}
          </Link>
          <div className="text-xs text-muted-foreground">
            {c.save_type === "battery" ? "Save file" : `State slot ${c.slot}`} · from {c.device_name} · {timeAgo(c.created_at)}
          </div>
        </div>
        <Badge variant={open ? "warning" : "secondary"}>{open ? r.label : c.status.replace("resolved_", "").replace("_", " ")}</Badge>
      </div>
      {r.help && <p className="mb-4 text-sm text-muted-foreground">{r.help}</p>}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-[1fr_auto_1fr] md:items-stretch">
        <Side title="Current (in vault)" rev={c.active} game={c.game} tone="" />
        <div className="hidden items-center md:flex">
          <ArrowRight className="size-5 text-muted-foreground" />
        </div>
        <Side title={`Incoming from ${c.device_name}`} rev={c.incoming} game={c.game} tone="border-primary/40" />
      </div>
      {open && (
        <div className="mt-4 flex flex-wrap gap-2 max-sm:[&>button]:grow">
          <Button variant="outline" onClick={() => m.mutate("keep_active")} disabled={!!busy}>
            {busy === "keep_active" ? <Loader2 className="animate-spin" /> : <Undo2 />} Keep current
          </Button>
          <Button onClick={() => m.mutate("keep_incoming")} disabled={!!busy || c.reason === "failed_validation"}>
            {busy === "keep_incoming" ? <Loader2 className="animate-spin" /> : <CheckCircle2 />} Use incoming
          </Button>
          <Button variant="secondary" onClick={() => m.mutate("branch")} disabled={!!busy}>
            {busy === "branch" ? <Loader2 className="animate-spin" /> : <GitBranch />} Keep both
          </Button>
          <span className="w-full self-center text-xs sm:ml-auto sm:w-auto text-muted-foreground">Nothing is deleted: the other version stays in history.</span>
        </div>
      )}
    </motion.div>
  );
}

export function ConflictsPage() {
  const [status, setStatus] = useState("open");
  const { data, isLoading } = useQuery({ queryKey: ["conflicts", status], queryFn: () => api.conflicts(status), refetchInterval: 10000 });
  return (
    <>
      <PageHeader
        title="Conflicts"
        subtitle="When two devices disagree, SaveHub pauses that save and asks you. Pick the version to continue from."
        actions={
          <Tabs value={status} onValueChange={setStatus}>
            <TabsList>
              <TabsTrigger value="open">Open</TabsTrigger>
              <TabsTrigger value="all">History</TabsTrigger>
            </TabsList>
          </Tabs>
        }
      />
      {isLoading ? (
        <Skeleton className="h-72" />
      ) : data && data.length === 0 ? (
        <EmptyState icon={<ShieldCheck className="size-7" />} title={status === "open" ? "All clear" : "No conflicts yet"}>
          Every device agrees on every save.
        </EmptyState>
      ) : (
        <div className="space-y-4">
          <AnimatePresence mode="popLayout">
            {data?.map((c) => <ConflictCard key={c.id} c={c} />)}
          </AnimatePresence>
        </div>
      )}
    </>
  );
}
