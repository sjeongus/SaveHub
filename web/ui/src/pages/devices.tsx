import { useEffect } from "react";
import { Link, useNavigate } from "react-router";
import { motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Check, Clock, EyeOff, Gamepad2, Pencil, Plus, Radio, Smartphone, Users, AlertTriangle, Layers } from "lucide-react";
import { api, type DeviceCard, type Peer } from "@/lib/api";
import { itemEnter } from "@/lib/motion";
import { timeAgo, cn } from "@/lib/utils";
import { PageHeader, EmptyState } from "@/components/layout";
import { DeviceIcon, deviceIcons, deviceIconLabels } from "@/components/icons/devices";
import { SystemIcon, systemColors } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";

function Stat({ icon, label, value, tone }: { icon: React.ReactNode; label: string; value: number | string; tone?: string }) {
  return (
    <div className="flex items-center gap-3 rounded-xl border bg-card/60 px-4 py-3">
      <div className={cn("grid size-9 place-items-center rounded-lg bg-accent text-accent-foreground", tone)}>{icon}</div>
      <div>
        <div className="text-xl font-semibold leading-none">{value}</div>
        <div className="mt-1 text-xs text-muted-foreground">{label}</div>
      </div>
    </div>
  );
}

function IconPicker({ device }: { device: DeviceCard }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: (icon: string) => api.patchDevice(device.id, { icon }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast.success("Icon updated");
    },
  });
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          onClick={(e) => e.preventDefault()}
          className="absolute right-3 top-3 grid size-7 place-items-center rounded-lg text-muted-foreground opacity-0 transition pointer-coarse:opacity-70 hover:bg-accent hover:text-foreground group-hover:opacity-100"
        >
          <Pencil className="size-3.5" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()}>
        <DropdownMenuLabel>Device type</DropdownMenuLabel>
        {deviceIcons.map((k) => (
          <DropdownMenuItem key={k} onSelect={() => m.mutate(k)}>
            <DeviceIcon kind={k} />
            {deviceIconLabels[k]}
            {device.icon === k && <Check className="ml-auto" />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function DeviceTile({ d, index }: { d: DeviceCard; index: number }) {
  const status = d.disabled ? "disabled" : d.deferred ? "waiting" : d.connected === false ? "offline" : "ok";
  const statusLabel = { disabled: "Folder overlaps another device", waiting: "Waiting for Syncthing", offline: "Offline", ok: d.kind === "shared" ? "Shared folder" : "In sync" }[status];
  return (
    <motion.div {...itemEnter(index)} whileHover={{ y: -4, transition: { type: "spring", stiffness: 400, damping: 28 } }}>
      <Link to={`/devices/${encodeURIComponent(d.id)}`} className="group relative block h-full rounded-2xl border bg-card/70 p-5 shadow-sm backdrop-blur transition hover:border-primary/40 hover:shadow-xl hover:shadow-primary/5">
        <IconPicker device={d} />
        <div className="flex items-start gap-4">
          <div className="relative grid size-16 shrink-0 place-items-center rounded-2xl bg-gradient-to-br from-primary/25 to-cyan-500/15 text-primary ring-1 ring-primary/20">
            <DeviceIcon kind={d.icon} className="size-9" />
            <span
              className={cn(
                "absolute -bottom-1 -right-1 size-3.5 rounded-full border-2 border-card",
                status === "ok" ? "bg-success" : status === "offline" ? "bg-muted-foreground" : status === "waiting" ? "bg-warning" : "bg-destructive",
              )}
            />
          </div>
          <div className="min-w-0 flex-1">
            <div className="truncate text-base font-semibold pointer-coarse:pr-6">{d.display_name}</div>
            <div className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
              {d.kind === "shared" ? <Users className="size-3.5" /> : <Radio className="size-3.5" />}
              <span>{statusLabel}</span>
              {d.companion_paired && (
                <Tooltip content="Companion paired">
                  <span className="inline-flex items-center gap-1 rounded-md bg-primary/15 px-1.5 py-0.5 text-[10px] font-medium text-primary">
                    <Smartphone className="size-3" /> App
                  </span>
                </Tooltip>
              )}
            </div>
            {d.apps.length > 0 && (
              <div className="mt-2 flex flex-wrap gap-1">
                {d.apps.map((a) => (
                  <span key={a} className="rounded-md border bg-muted/50 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                    {a}
                  </span>
                ))}
              </div>
            )}
            {d.kind === "shared" && d.member_names && d.member_names.length > 0 && (
              <div className="mt-2 truncate text-xs text-muted-foreground">{d.member_names.join(" · ")}</div>
            )}
          </div>
        </div>
        <div className="mt-5 flex flex-wrap gap-1.5">
          {d.systems.slice(0, 9).map((s) => (
            <Tooltip key={s} content={s.toUpperCase()}>
              <span className="grid size-7 place-items-center rounded-lg text-white" style={{ background: systemColors[s] || "#6366f1" }}>
                <SystemIcon id={s} className="size-4" />
              </span>
            </Tooltip>
          ))}
          {d.systems.length > 9 && <span className="grid h-7 place-items-center rounded-lg bg-muted px-2 text-xs text-muted-foreground">+{d.systems.length - 9}</span>}
          {d.systems.length === 0 && <span className="text-xs text-muted-foreground">No systems detected yet</span>}
        </div>
        <div className="mt-4 flex items-center justify-between border-t pt-3 text-xs text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <Gamepad2 className="size-3.5" /> {d.games} game{d.games === 1 ? "" : "s"}
          </span>
          <span className="flex items-center gap-1.5">
            <Clock className="size-3.5" /> {timeAgo(d.last_sync)}
          </span>
        </div>
      </Link>
    </motion.div>
  );
}

function PeerTile({ p, index }: { p: Peer; index: number }) {
  const qc = useQueryClient();
  const ignore = useMutation({
    mutationFn: () => api.setPeerIgnored(p.id, true, p.name),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast.success(`${p.name || "Device"} ignored`, { description: "Bring it back any time from Setup → Ignored devices." });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  return (
    <motion.div {...itemEnter(index)}>
      <div className="flex h-full flex-col justify-between rounded-2xl border border-dashed bg-card/30 p-5">
        <div className="flex items-center gap-3">
          <div className="grid size-12 place-items-center rounded-xl bg-muted text-muted-foreground">
            <DeviceIcon kind="handheld" className="size-7" />
          </div>
          <div className="min-w-0">
            <div className="truncate font-medium">{p.name || p.id.slice(0, 7)}</div>
            <div className="text-xs text-muted-foreground">{p.connected ? "Online in Syncthing" : "Known to Syncthing"}</div>
          </div>
        </div>
        <div className="mt-4 flex gap-2">
          <Button asChild variant="outline" size="sm" className="flex-1">
            <Link to={`/devices/new?peer=${encodeURIComponent(p.id)}&name=${encodeURIComponent(p.name || "")}`}>
              <Plus /> Bring under SaveHub
            </Link>
          </Button>
          <Tooltip content="Never sync this device (undo in Setup)">
            <Button variant="ghost" size="sm" aria-label="Ignore device" disabled={ignore.isPending} onClick={() => ignore.mutate()}>
              <EyeOff />
            </Button>
          </Tooltip>
        </div>
      </div>
    </motion.div>
  );
}

export function DevicesPage() {
  const { data, isLoading } = useQuery({ queryKey: ["overview"], queryFn: api.overview, refetchInterval: 10000 });
  const nav = useNavigate();
  useEffect(() => {
    if (data && data.devices.length === 0) nav("/welcome", { replace: true });
  }, [data, nav]);
  const loose = data?.peers.filter((p) => !p.adopted && !p.ignored) ?? [];
  return (
    <>
      <PageHeader
        title="Devices"
        subtitle="Every device syncing saves through this hub. Pick one to choose which systems and games it keeps."
        actions={
          <Button asChild>
            <Link to="/devices/new">
              <Plus /> Add a device
            </Link>
          </Button>
        }
      />
      <div className="mb-8 grid grid-cols-2 gap-3 md:grid-cols-4">
        <Stat icon={<MonitorIcon />} label="Devices" value={data?.devices.length ?? "–"} />
        <Stat icon={<Gamepad2 className="size-4" />} label="Games tracked" value={data?.stats.games ?? "–"} />
        <Stat icon={<AlertTriangle className="size-4" />} label="Open conflicts" value={data?.stats.open_conflicts ?? "–"} tone={data?.stats.open_conflicts ? "bg-destructive/15 text-destructive" : undefined} />
        <Stat icon={<Layers className="size-4" />} label="Files to classify" value={data?.stats.unmatched ?? "–"} />
      </div>
      {isLoading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="h-52" />
          ))}
        </div>
      ) : data && data.devices.length === 0 ? (
        <EmptyState icon={<DeviceIcon kind="handheld" className="size-7" />} title="No devices yet">
          Go to <Link to="/setup" className="text-primary underline-offset-4 hover:underline">Setup</Link> and adopt the save folders you already sync with Syncthing. Nothing on your devices changes.
        </EmptyState>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {data?.devices.map((d, i) => <DeviceTile key={d.id} d={d} index={i} />)}
        </div>
      )}
      {loose.length > 0 && (
        <>
          <h2 className="mb-3 mt-10 text-sm font-medium text-muted-foreground">Also in Syncthing, not managed yet</h2>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            {loose.map((p, i) => <PeerTile key={p.id} p={p} index={i} />)}
          </div>
        </>
      )}
      <div className="mt-2 hidden">{<Badge />}</div>
    </>
  );
}

function MonitorIcon() {
  return <DeviceIcon kind="handheld" className="size-4" />;
}
