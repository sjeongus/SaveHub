import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ChevronRight, ArrowRightLeft, FolderSync, Gamepad2, Loader2, RefreshCw, Save, Layers3, Users, ShieldAlert, Clock3, Smartphone, Copy, Check, KeyRound, ChevronDown, Unlink, Folder, Trash2, Wand2 } from "lucide-react";
import { api, type CleanupItem, type CompanionCode, type DeviceDetail, type SystemCard } from "@/lib/api";
import { itemEnter } from "@/lib/motion";
import { cn, timeAgo } from "@/lib/utils";
import { Crumbs, PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { SystemTile } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { Segmented } from "@/components/ui/segmented";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AppsEditor } from "@/pages/apps";
import { SyncMap } from "@/components/sync-map";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { Progress } from "@/components/ui/progress";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

function SystemCardView({ device, s, index }: { device: string; s: SystemCard; index: number }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const m = useMutation({
    mutationFn: (b: { battery: boolean; states: boolean; mode: string; clear?: boolean }) =>
      api.subscribe({
        device_id: device,
        system_id: s.id,
        sync_battery: b.battery,
        sync_states: b.states,
        mode: b.mode,
        prefer_core: s.policy.prefer_core,
        clear_games: b.clear,
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["device", device] });
      qc.invalidateQueries({ queryKey: ["system", device] });
      qc.invalidateQueries({ queryKey: ["pending"] });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const setMode = (mode: "all" | "pick" | "off") => {
    if (mode === "all") {
      m.mutate({ battery: true, states: s.policy.states || !s.rule_exists, mode: "include" });
      toast(`${s.display_name}: every game, staged`);
    } else if (mode === "pick") {
      m.mutate({ battery: false, states: false, mode: "" });
      navigate(`/devices/${encodeURIComponent(device)}/systems/${s.id}`);
      toast("Pick the games this device should sync, then apply");
    } else {
      m.mutate({ battery: false, states: false, mode: "", clear: true });
      toast(`${s.display_name}: off, staged`);
    }
  };
  const total = s.games;
  return (
    <motion.div {...itemEnter(index)} whileHover={s.supported ? { y: -3 } : undefined} className="h-full">
      <div className={cn("group relative flex h-full flex-col rounded-2xl border bg-card/70 p-4 transition", s.supported ? "hover:border-primary/40 hover:shadow-lg" : "opacity-55")}>
        <Link to={s.supported ? `/devices/${encodeURIComponent(device)}/systems/${s.id}` : "#"} className="flex items-center gap-3">
          <SystemTile id={s.id} size={46} />
          <div className="min-w-0 flex-1">
            <div className="truncate font-semibold">{s.display_name}</div>
            <div className="truncate text-xs text-muted-foreground">{s.supported ? (s.apps || []).join(" · ") : "No app for this system on this device"}</div>
          </div>
          {s.pending && <Badge variant="warning">Not applied</Badge>}
          {s.supported && <ChevronRight className="size-4 text-muted-foreground opacity-0 transition group-hover:opacity-100" />}
        </Link>
        <div className="mt-3 flex items-center gap-1.5 text-xs text-muted-foreground">
          <Gamepad2 className="size-3.5" />
          {s.games_on_device} of {total} game{total === 1 ? "" : "s"} on this device
        </div>
        {s.supported && (
          <div className="mt-3 space-y-3 border-t pt-3">
            <Segmented
              value={s.mode}
              onChange={setMode}
              disabled={m.isPending}
              options={[
                { value: "all", label: "All games" },
                { value: "pick", label: "Pick games" },
                { value: "off", label: "Off" },
              ]}
            />
            <AnimatePresence mode="wait" initial={false}>
              <motion.div key={s.mode} initial={{ opacity: 0, y: 4 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -4 }} transition={{ duration: 0.15 }}>
                {s.mode === "all" && (
                  <div className="space-y-2">
                    <div className="text-xs text-muted-foreground">
                      Every {s.display_name} game syncs{s.excluded > 0 ? `, except ${s.excluded} you turned off` : ""}.
                    </div>
                    <div className="grid grid-cols-2 gap-2">
                      <label className="flex items-center justify-between gap-2 rounded-lg bg-muted/50 px-2.5 py-1.5 text-xs">
                        <span className="flex items-center gap-1.5">
                          <Save className="size-3.5" /> Saves
                        </span>
                        <Switch checked={s.policy.battery} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: v, states: s.policy.states, mode: v || s.policy.states ? "include" : "" })} />
                      </label>
                      <Tooltip content="Save states only move between identical emulator cores">
                        <label className="flex items-center justify-between gap-2 rounded-lg bg-muted/50 px-2.5 py-1.5 text-xs">
                          <span className="flex items-center gap-1.5">
                            <Layers3 className="size-3.5" /> States
                          </span>
                          <Switch checked={s.policy.states} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: s.policy.battery, states: v, mode: v || s.policy.battery ? "include" : "" })} />
                        </label>
                      </Tooltip>
                    </div>
                  </div>
                )}
                {s.mode === "pick" && (
                  <Link to={`/devices/${encodeURIComponent(device)}/systems/${s.id}`} className="flex items-center justify-between rounded-lg bg-primary/10 px-3 py-2 text-xs text-primary transition hover:bg-primary/15">
                    <span>
                      <b>{s.picked}</b> of {total} game{total === 1 ? "" : "s"} picked
                    </span>
                    <span className="flex items-center gap-1">
                      Choose games <ChevronRight className="size-3.5" />
                    </span>
                  </Link>
                )}
                {s.mode === "off" && <div className="text-xs text-muted-foreground">Nothing from {s.display_name} syncs to this device.</div>}
              </motion.div>
            </AnimatePresence>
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
            <div className="flex gap-2 rounded-lg border border-primary/30 bg-primary/10 p-3 text-xs text-foreground">
              <Smartphone className="mt-0.5 size-4 shrink-0 text-primary" />
              <span>
                On an Android handheld, you can skip the manual Syncthing steps above: pair the <b>SaveHub Companion</b> app after creating hub folders and apply the folder switch in one tap.
              </span>
            </div>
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

function formatCountdown(expiresAt: number, nowSec: number): string {
  const left = Math.max(0, expiresAt - nowSec);
  const m = Math.floor(left / 60);
  const s = left % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

export function CompanionDialog({ deviceId, deviceName, open, onOpenChange }: { deviceId: string; deviceName: string; open: boolean; onOpenChange: (v: boolean) => void }) {
  const qc = useQueryClient();
  const [issued, setIssued] = useState<CompanionCode | null>(null);
  const [showRePairCode, setShowRePairCode] = useState(false);
  const [showLog, setShowLog] = useState(false);
  const [copiedField, setCopiedField] = useState<string | null>(null);
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));

  const statusQuery = useQuery({
    queryKey: ["companion", deviceId],
    queryFn: () => api.companionStatus(deviceId),
    enabled: open,
    refetchInterval: (q) => (!open ? false : q.state.data?.paired ? 15000 : 3000),
  });

  const genCode = useMutation({
    mutationFn: () => api.companionCode(deviceId),
    onSuccess: (res) => {
      setIssued(res);
      setNowSec(Math.floor(Date.now() / 1000));
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const unpair = useMutation({
    mutationFn: () => api.companionUnpair(deviceId),
    onSuccess: () => {
      setIssued(null);
      setShowRePairCode(false);
      qc.invalidateQueries({ queryKey: ["companion", deviceId] });
      qc.invalidateQueries({ queryKey: ["device", deviceId] });
      qc.invalidateQueries({ queryKey: ["apps", deviceId] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast.success("Companion unpaired");
    },
    onError: (e: Error) => toast.error(e.message),
  });

  const paired = statusQuery.data?.paired ?? false;
  const wasPaired = useRef<boolean | null>(null);

  useEffect(() => {
    if (!open) {
      wasPaired.current = null;
      setShowRePairCode(false);
      return;
    }
    if (statusQuery.data) {
      if (wasPaired.current === false && statusQuery.data.paired) {
        toast.success(`${deviceName} companion paired`);
        setShowRePairCode(false);
        setIssued(null);
        qc.invalidateQueries({ queryKey: ["device", deviceId] });
        qc.invalidateQueries({ queryKey: ["apps", deviceId] });
        qc.invalidateQueries({ queryKey: ["overview"] });
      }
      wasPaired.current = statusQuery.data.paired;
    }
  }, [open, statusQuery.data, deviceId, deviceName, qc]);

  useEffect(() => {
    if (open && statusQuery.data && !statusQuery.data.paired && !issued && !genCode.isPending && !genCode.isError) {
      genCode.mutate();
    }
  }, [open, statusQuery.data, issued, genCode]);

  useEffect(() => {
    if (!open || !issued) return;
    const t = setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(t);
  }, [open, issued]);

  const copyText = (key: string, value: string, label: string) => {
    navigator.clipboard?.writeText(value);
    setCopiedField(key);
    toast.success(`${label} copied`);
    setTimeout(() => setCopiedField((prev) => (prev === key ? null : prev)), 1500);
  };

  const hubUrl = typeof window !== "undefined" ? window.location.origin : "";
  const formattedCode = issued ? `${issued.code.slice(0, 3)} ${issued.code.slice(3)}` : "——— ———";
  const expired = !!issued && issued.expires_at <= nowSec;
  const st = statusQuery.data;
  const localFolders = st?.report?.local_folders || [];
  const logLines = st?.report?.log || [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Smartphone className="size-5 text-primary" />
            {paired ? `${deviceName} companion` : `Pair ${deviceName}`}
          </DialogTitle>
          <DialogDescription>
            {paired
              ? "Connected Android companion app details, detected emulators, and Syncthing folder status."
              : "Connect the SaveHub Companion Android app to configure this handheld's Syncthing folders in one tap."}
          </DialogDescription>
        </DialogHeader>

        {statusQuery.isLoading ? (
          <div className="space-y-3 py-4">
            <Skeleton className="h-24 w-full" />
            <Skeleton className="h-16 w-full" />
          </div>
        ) : (!paired || showRePairCode) ? (
          <div className="space-y-4">
            <div className="rounded-2xl border bg-muted/40 p-5 text-center">
              <div className="text-xs font-medium uppercase tracking-wider text-muted-foreground">6-digit pairing code</div>
              <button
                type="button"
                disabled={!issued}
                onClick={() => issued && copyText("code", issued.code, "Pairing code")}
                className="mt-2 inline-flex items-center gap-3 rounded-xl px-4 py-2 font-mono text-3xl font-bold tracking-[0.22em] transition hover:bg-accent"
                title="Click to copy code"
              >
                {genCode.isPending ? <Loader2 className="size-6 animate-spin text-primary" /> : formattedCode}
                {issued && (copiedField === "code" ? <Check className="size-5 text-success" /> : <Copy className="size-4 text-muted-foreground" />)}
              </button>
              <div className="mt-2 flex items-center justify-center gap-3 text-xs text-muted-foreground">
                {issued ? (
                  expired ? (
                    <span className="text-destructive">Code expired — generate a new one</span>
                  ) : (
                    <span>Expires in {formatCountdown(issued.expires_at, nowSec)}</span>
                  )
                ) : (
                  <span>Generating pairing code…</span>
                )}
                <Button variant="outline" size="sm" onClick={() => genCode.mutate()} disabled={genCode.isPending}>
                  <RefreshCw className={cn("size-3.5", genCode.isPending && "animate-spin")} /> New code
                </Button>
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 rounded-xl border bg-card/60 px-3.5 py-2.5 text-xs">
              <div className="min-w-0">
                <div className="text-muted-foreground">Hub URL</div>
                <div className="truncate font-mono font-medium text-foreground">{hubUrl}</div>
              </div>
              <Button variant="ghost" size="sm" onClick={() => copyText("url", hubUrl, "Hub URL")}>
                {copiedField === "url" ? <Check className="size-3.5 text-success" /> : <Copy className="size-3.5" />} Copy
              </Button>
            </div>

            <ol className="space-y-2 text-sm text-muted-foreground">
              <li className="flex gap-2.5">
                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-primary/15 text-xs font-semibold text-primary">1</span>
                <span>Open <b>SaveHub Companion</b> on your Android handheld and enter the Hub URL above.</span>
              </li>
              <li className="flex gap-2.5">
                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-primary/15 text-xs font-semibold text-primary">2</span>
                <span>Type the 6-digit code and tap <b>Pair this device</b>. This window updates automatically once paired.</span>
              </li>
              <li className="flex gap-2.5">
                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-primary/15 text-xs font-semibold text-primary">3</span>
                <span>Connect Syncthing-Fork&apos;s local API key in the app to review and apply your save folders in one tap.</span>
              </li>
            </ol>

            {paired && (
              <div className="flex justify-end">
                <Button variant="ghost" size="sm" onClick={() => setShowRePairCode(false)}>
                  Back to paired status
                </Button>
              </div>
            )}
          </div>
        ) : (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-3 rounded-2xl border bg-muted/30 p-4">
              <Badge variant="success">Paired</Badge>
              <Badge variant={st?.sync_mode === "direct" ? "default" : "secondary"}>
                {st?.sync_mode === "direct" ? "Direct sync" : "Syncthing-Fork"}
              </Badge>
              <div className="min-w-0 flex-1">
                <div className="font-medium">{st?.model || "Android handheld"}</div>
                <div className="text-xs text-muted-foreground">
                  {st?.os_version ? `Android ${st.os_version}` : "Android"}
                  {st?.syncthing_id ? ` · Syncthing ${st.syncthing_id.slice(0, 7)}` : ""}
                  {st?.last_seen ? ` · Last seen ${timeAgo(st.last_seen)}` : ""}
                </div>
              </div>
            </div>

            {st && st.installed_apps.length > 0 && (
              <div>
                <div className="mb-1.5 text-xs font-medium text-muted-foreground">Detected emulators on handheld</div>
                <div className="flex flex-wrap gap-1.5">
                  {st.installed_apps.map((app) => (
                    <Badge key={app} variant="secondary">
                      {app}
                    </Badge>
                  ))}
                </div>
              </div>
            )}

            {localFolders.length > 0 && (
              <div>
                <div className="mb-1.5 text-xs font-medium text-muted-foreground">Reported Syncthing folders ({localFolders.length})</div>
                <div className="max-h-40 space-y-1.5 overflow-y-auto rounded-xl border bg-card/50 p-2.5">
                  {localFolders.map((f, idx) => (
                    <div key={`${f.id}-${idx}`} className="flex items-start gap-2 rounded-lg bg-muted/40 px-2.5 py-1.5 text-xs">
                      <Folder className="mt-0.5 size-3.5 shrink-0 text-primary" />
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 font-medium">
                          <span className="truncate">{f.label || f.id}</span>
                          {f.state && <Badge variant="outline" className="text-[10px]">{f.state}</Badge>}
                        </div>
                        {f.path && <div className="truncate font-mono text-[11px] text-muted-foreground">{f.path}</div>}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {logLines.length > 0 && (
              <div className="rounded-xl border">
                <button
                  type="button"
                  onClick={() => setShowLog(!showLog)}
                  className="flex w-full items-center justify-between px-3.5 py-2.5 text-xs font-medium text-muted-foreground hover:text-foreground"
                >
                  <span>Recent companion log ({logLines.length})</span>
                  <ChevronDown className={cn("size-4 transition", showLog && "rotate-180")} />
                </button>
                {showLog && (
                  <div className="max-h-40 overflow-y-auto border-t bg-muted/20 p-3 font-mono text-[11px] text-muted-foreground">
                    {logLines.map((line, i) => (
                      <div key={i}>{line}</div>
                    ))}
                  </div>
                )}
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setShowRePairCode(true);
                  genCode.mutate();
                }}
              >
                <KeyRound className="size-3.5" /> Generate new pairing code
              </Button>
              <Button variant="destructive" size="sm" onClick={() => unpair.mutate()} disabled={unpair.isPending}>
                {unpair.isPending ? <Loader2 className="animate-spin" /> : <Unlink className="size-3.5" />} Unpair
              </Button>
            </div>
          </div>
        )}

        <DialogFooter>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function fmtSize(n: number) {
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MB`;
  if (n >= 1024) return `${Math.round(n / 1024)} KB`;
  return `${n} B`;
}

function CleanupDialog({ device, open, onOpenChange }: { device: string; open: boolean; onOpenChange: (v: boolean) => void }) {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery({ queryKey: ["cleanup", device], queryFn: () => api.cleanupPreview(device), enabled: open });
  const files = data?.files ?? [];
  const [skip, setSkip] = useState<Set<string>>(new Set());
  const chosen = files.filter((f) => !skip.has(f.path));
  const apply = useMutation({
    mutationFn: () => api.cleanupApply(device, chosen.map((f) => f.path)),
    onSuccess: (r) => {
      const kept = Object.keys(r.kept).length;
      toast.success(`Removed ${r.removed.length} file${r.removed.length === 1 ? "" : "s"}`, {
        description: kept ? `${kept} kept: ${Object.values(r.kept)[0]}` : "Every one is safe in history.",
      });
      qc.invalidateQueries();
      setSkip(new Set());
      onOpenChange(false);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const byGame = new Map<string, CleanupItem[]>();
  for (const f of files) byGame.set(f.game_title, [...(byGame.get(f.game_title) ?? []), f]);
  const toggle = (p: string) => setSkip((s) => {
    const n = new Set(s);
    if (n.has(p)) n.delete(p);
    else n.add(p);
    return n;
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Trash2 className="size-5 text-primary" /> Clean up unsynced files
          </DialogTitle>
          <DialogDescription>
            Saves on this device for games it no longer syncs. Each file is copied into history and checked there before it's deleted, so you can restore it any time from the game's page.
          </DialogDescription>
        </DialogHeader>
        {isLoading ? (
          <Progress />
        ) : files.length === 0 ? (
          <div className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">Nothing to clean up. Every save on this device belongs to a game it syncs.</div>
        ) : (
          <div className="space-y-3">
            {[...byGame.entries()].map(([title, fs]) => (
              <div key={title} className="rounded-xl border bg-muted/20 p-3">
                <div className="mb-2 text-sm font-medium">{title}</div>
                <div className="space-y-1.5">
                  {fs.map((f) => (
                    <label key={f.path} className="flex cursor-pointer items-center gap-3 text-xs">
                      <input type="checkbox" className="size-4 accent-[var(--color-primary)]" checked={!skip.has(f.path)} onChange={() => toggle(f.path)} />
                      <span className="min-w-0 flex-1 truncate font-mono text-muted-foreground" title={f.path}>{f.path}</span>
                      <Badge variant="outline">{f.save_type === "state" ? "State" : "Save"}</Badge>
                      <span className="w-14 text-right tabular-nums text-muted-foreground">{fmtSize(f.size)}</span>
                      <Tooltip content={f.in_history ? "This exact copy is already in history" : "Will be copied into history first"}>
                        <span className={cn("size-2 rounded-full", f.in_history ? "bg-success" : "bg-warning")} />
                      </Tooltip>
                    </label>
                  ))}
                </div>
              </div>
            ))}
            <div className="text-xs text-muted-foreground">Unmatched files and Syncthing conflict copies are never touched. The deletion reaches the device through Syncthing.</div>
          </div>
        )}
        <DialogFooter>
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button variant="destructive" disabled={chosen.length === 0 || apply.isPending || data?.dry_run} onClick={() => apply.mutate()}>
            {apply.isPending ? <Loader2 className="animate-spin" /> : <Trash2 />} Delete {chosen.length || ""} file{chosen.length === 1 ? "" : "s"}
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
  const [companionOpen, setCompanionOpen] = useState(false);
  const [cleanupOpen, setCleanupOpen] = useState(false);
  const navigate = useNavigate();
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
            {data.apps.map((a) => (
              <Badge key={a} variant="outline" className="text-foreground">
                {a}
              </Badge>
            ))}
            {d.kind === "shared" ? (
              <Badge variant="secondary">
                <Users /> Shared folder · {(data.member_names || []).join(", ")}
              </Badge>
            ) : data.companion?.paired && data.companion.sync_mode === "direct" ? (
              <Badge variant="secondary">
                <Smartphone /> Direct sync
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
            {d.kind !== "shared" && (data.companion?.paired || data.os === "android") && (
              <Button variant={data.companion?.paired ? "outline" : "default"} onClick={() => setCompanionOpen(true)}>
                {data.companion?.paired && <span className="size-2 rounded-full bg-success" />}
                <Smartphone className="size-4" />
                {data.companion?.paired ? `Companion · ${data.companion.model || "Android"}` : "Pair Android app"}
              </Button>
            )}
            {d.kind === "shared" && (
              <Button variant="outline" onClick={() => setSplitOpen(true)}>
                <ArrowRightLeft /> Move a device out
              </Button>
            )}
            <Button variant="outline" onClick={() => navigate(`/devices/${encodeURIComponent(d.id)}/setup`)}>
              <Wand2 /> Setup guide
            </Button>
            <Tooltip content="Remove saves of games this device no longer syncs (kept in history)">
              <Button variant="outline" onClick={() => setCleanupOpen(true)}>
                <Trash2 /> Clean up
              </Button>
            </Tooltip>
            <Button variant="secondary" onClick={() => rescan.mutate()} disabled={rescan.isPending}>
              <RefreshCw className={cn(rescan.isPending && "animate-spin")} /> Rescan
            </Button>
          </>
        }
      />
      <CleanupDialog device={d.id} open={cleanupOpen} onOpenChange={setCleanupOpen} />
      {d.kind === "shared" && (
        <div className="mb-6 rounded-xl border bg-accent/40 p-4 text-sm text-accent-foreground">
          These devices still share one folder, so they all receive the same saves. SaveHub keeps a history of every change and catches conflicts. Move a device out to choose its systems on its own.
        </div>
      )}
      <Tabs defaultValue="systems">
        <TabsList className="mb-6">
          <TabsTrigger value="systems">
            <Gamepad2 /> Systems & games
          </TabsTrigger>
          <TabsTrigger value="apps">
            <FolderSync /> Apps & folders
          </TabsTrigger>
          <TabsTrigger value="syncs">
            <ArrowRightLeft /> What syncs
          </TabsTrigger>
        </TabsList>
        <TabsContent value="systems">
          {supported.length === 0 ? (
            <div className="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">
              No apps configured for this device yet. Open <b>Apps & folders</b> to choose what it runs.
            </div>
          ) : (
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              {data.systems.map((s, i) => (
                <SystemCardView key={s.id} device={d.id} s={s} index={i} />
              ))}
            </div>
          )}
        </TabsContent>
        <TabsContent value="apps">
          <AppsEditor device={d.id} />
        </TabsContent>
        <TabsContent value="syncs">
          <div className="max-w-3xl">
            <SyncMap device={d.id} />
          </div>
        </TabsContent>
      </Tabs>
      <SplitDialog d={data} open={splitOpen} onOpenChange={setSplitOpen} />
      <CompanionDialog deviceId={d.id} deviceName={d.display_name} open={companionOpen} onOpenChange={setCompanionOpen} />
    </>
  );
}
