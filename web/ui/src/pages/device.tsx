import { useState } from "react";
import { Link, useParams } from "react-router";
import { motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowRightLeft, FolderSync, Gamepad2, Loader2, RefreshCw, Save, Layers3, Users, ShieldAlert, Clock3 } from "lucide-react";
import { api, type DeviceDetail, type SystemCard } from "@/lib/api";
import { stagger } from "@/lib/motion";
import { cn } from "@/lib/utils";
import { Crumbs, PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { SystemTile } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { Progress } from "@/components/ui/progress";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

function SystemCardView({ device, s }: { device: string; s: SystemCard }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: (next: { battery: boolean; states: boolean }) =>
      api.subscribe({
        device_id: device,
        system_id: s.id,
        sync_battery: next.battery,
        sync_states: next.states,
        mode: next.battery || next.states ? "include" : "",
        prefer_core: s.policy.prefer_core,
      }),
    onSuccess: (_, next) => {
      qc.invalidateQueries({ queryKey: ["device", device] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast.success(`${s.display_name}: ${next.battery || next.states ? "syncing" : "not syncing"}`);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const on = s.policy.battery || s.policy.states;
  return (
    <motion.div variants={stagger.item} whileHover={s.supported ? { y: -3 } : undefined} className="h-full">
      <div className={cn("group relative flex h-full flex-col rounded-2xl border bg-card/70 p-4 transition", s.supported ? "hover:border-primary/40 hover:shadow-lg" : "opacity-55")}>
        <Link to={s.supported ? `/devices/${encodeURIComponent(device)}/systems/${s.id}` : "#"} className="flex items-center gap-3">
          <SystemTile id={s.id} size={46} />
          <div className="min-w-0 flex-1">
            <div className="truncate font-semibold">{s.display_name}</div>
            <div className="truncate text-xs text-muted-foreground">{s.supported ? (s.apps || []).join(" · ") : "No app for this system on this device"}</div>
          </div>
        </Link>
        <div className="mt-4 flex items-center gap-3 text-xs text-muted-foreground">
          <span className="flex items-center gap-1">
            <Gamepad2 className="size-3.5" />
            {s.games_on_device}/{s.games} on device
          </span>
          {on && <Badge variant="success" className="ml-auto">Syncing</Badge>}
        </div>
        {s.supported && (
          <div className="mt-3 grid grid-cols-2 gap-2 border-t pt-3">
            <label className="flex items-center justify-between gap-2 rounded-lg bg-muted/50 px-2.5 py-1.5 text-xs">
              <span className="flex items-center gap-1.5">
                <Save className="size-3.5" /> Saves
              </span>
              <Switch checked={s.policy.battery} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: v, states: s.policy.states })} />
            </label>
            <Tooltip content="Save states only move between identical emulator cores">
              <label className="flex items-center justify-between gap-2 rounded-lg bg-muted/50 px-2.5 py-1.5 text-xs">
                <span className="flex items-center gap-1.5">
                  <Layers3 className="size-3.5" /> States
                </span>
                <Switch checked={s.policy.states} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: s.policy.battery, states: v })} />
              </label>
            </Tooltip>
          </div>
        )}
      </div>
    </motion.div>
  );
}

function SplitDialog({ d, open, onOpenChange }: { d: DeviceDetail; open: boolean; onOpenChange: (v: boolean) => void }) {
  const [member, setMember] = useState<string>("");
  const qc = useQueryClient();
  const plan = useQuery({ queryKey: ["split-plan", d.device.id, member], queryFn: () => api.split(d.device.id, member, false), enabled: open && !!member });
  const apply = useMutation({
    mutationFn: () => api.split(d.device.id, member, true),
    onSuccess: () => {
      toast.success("Hub folders created. Accept them on the device to finish.");
      qc.invalidateQueries();
      onOpenChange(false);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <ArrowRightLeft className="size-5 text-primary" /> Move a device to its own folders
          </DialogTitle>
          <DialogDescription>
            The device keeps syncing through the shared folder until it has moved. After that, you choose its systems and games independently.
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap gap-2">
          {(d.member_names || []).map((m) => (
            <Button key={m} variant={member === m ? "default" : "outline"} size="sm" onClick={() => setMember(m)}>
              <DeviceIcon kind="handheld" /> {m}
            </Button>
          ))}
        </div>
        {plan.isFetching && <Progress />}
        {plan.error && <div className="text-sm text-destructive">{(plan.error as Error).message}</div>}
        {plan.data && (
          <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} className="space-y-4 text-sm">
            <div>
              <div className="mb-2 font-medium">SaveHub does this on the hub</div>
              <ul className="space-y-1.5">
                {plan.data.plan.hub_changes.map((c, i) => (
                  <li key={i} className="flex gap-2 text-muted-foreground">
                    <FolderSync className="mt-0.5 size-4 shrink-0 text-primary" /> {c}
                  </li>
                ))}
              </ul>
            </div>
            <div>
              <div className="mb-2 font-medium">You do this once on {plan.data.plan.member_name}</div>
              <ol className="space-y-1.5">
                {plan.data.plan.device_steps.map((c, i) => (
                  <li key={i} className="flex gap-2 text-muted-foreground">
                    <span className="grid size-5 shrink-0 place-items-center rounded-full bg-accent text-[11px] font-semibold text-accent-foreground">{i + 1}</span> {c}
                  </li>
                ))}
              </ol>
            </div>
            {plan.data.plan.warnings.map((w, i) => (
              <div key={i} className="flex gap-2 rounded-lg bg-warning/10 p-3 text-warning">
                <ShieldAlert className="size-4 shrink-0" /> {w}
              </div>
            ))}
          </motion.div>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={!plan.data || apply.isPending} onClick={() => apply.mutate()}>
            {apply.isPending ? <Loader2 className="animate-spin" /> : <ArrowRightLeft />} Create hub folders
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DevicePage() {
  const { id = "" } = useParams();
  const qc = useQueryClient();
  const [splitOpen, setSplitOpen] = useState(false);
  const { data, isLoading } = useQuery({ queryKey: ["device", id], queryFn: () => api.device(id), refetchInterval: 15000 });
  const rescan = useMutation({
    mutationFn: () => api.rescan(id),
    onSuccess: (r) => toast.success(`Rescanning: ${r.queued} file(s) queued`),
  });
  const detect = useMutation({
    mutationFn: () => api.discover(true),
    onSuccess: () => {
      qc.invalidateQueries();
      toast.success("Layout detected and registered");
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (isLoading || !data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-20 w-96" />
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-44" />
          ))}
        </div>
      </div>
    );
  }
  const d = data.device;
  const supported = data.systems.filter((s) => s.supported);
  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: d.display_name }]} />
      <PageHeader
        icon={
          <div className="grid size-20 place-items-center rounded-3xl bg-gradient-to-br from-primary/30 to-cyan-500/20 text-primary ring-1 ring-primary/25">
            <DeviceIcon kind={data.icon} className="size-11" />
          </div>
        }
        title={d.display_name}
        subtitle={
          <span className="flex flex-wrap items-center gap-2">
            {d.kind === "shared" ? (
              <Badge variant="secondary">
                <Users /> Shared folder · {(data.member_names || []).join(", ")}
              </Badge>
            ) : (
              <Badge variant="secondary">{(d.folders || []).length} Syncthing folder{(d.folders || []).length === 1 ? "" : "s"}</Badge>
            )}
            {data.deferred && (
              <Tooltip content={data.deferred}>
                <Badge variant="warning">
                  <Clock3 /> Pushes waiting for Syncthing
                </Badge>
              </Tooltip>
            )}
            {data.disabled && <Badge variant="destructive">{data.disabled}</Badge>}
            <span>{supported.length} systems available</span>
          </span>
        }
        actions={
          <>
            {d.kind === "shared" && (
              <Button variant="outline" onClick={() => setSplitOpen(true)}>
                <ArrowRightLeft /> Move a device out
              </Button>
            )}
            <Button variant="outline" onClick={() => detect.mutate()} disabled={detect.isPending}>
              {detect.isPending ? <Loader2 className="animate-spin" /> : <FolderSync />} Detect layout
            </Button>
            <Button variant="secondary" onClick={() => rescan.mutate()} disabled={rescan.isPending}>
              <RefreshCw className={cn(rescan.isPending && "animate-spin")} /> Rescan
            </Button>
          </>
        }
      />
      {d.kind === "shared" && (
        <div className="mb-6 rounded-xl border bg-accent/40 p-4 text-sm text-accent-foreground">
          These devices still share one folder, so they all receive the same saves. SaveHub keeps a history of every change and catches conflicts. Move a device out to choose its systems on its own.
        </div>
      )}
      <motion.div variants={stagger.container} initial="hidden" animate="show" className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
        {data.systems.map((s) => (
          <SystemCardView key={s.id} device={d.id} s={s} />
        ))}
      </motion.div>
      <SplitDialog d={data} open={splitOpen} onOpenChange={setSplitOpen} />
    </>
  );
}
