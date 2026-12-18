import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowRight, ArrowRightLeft, CheckCircle2, ExternalLink, EyeOff, Loader2, Plus, PartyPopper, ShieldCheck, TriangleAlert, Users } from "lucide-react";
import { api, type OnboardMember } from "@/lib/api";
import { cn } from "@/lib/utils";
import { PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { CopyText, LiveStatus, NextButton, WizardStep, type StepState } from "@/components/wizard";
import { AdoptPreview } from "@/pages/setup";

type StepId = "connect" | "import" | "split" | "devices";

export function WelcomePage() {
  const qc = useQueryClient();
  const ob = useQuery({ queryKey: ["onboarding"], queryFn: api.onboarding, refetchInterval: 4000 });
  const [open, setOpen] = useState<StepId | null>(null);
  const [imported, setImported] = useState(false);
  const [splitSkipped, setSplitSkipped] = useState(false);
  const preview = useQuery({ queryKey: ["adopt-preview"], queryFn: () => api.adopt(false), enabled: !!ob.data?.syncthing.ok, staleTime: 60000 });
  const adopt = useMutation({
    mutationFn: () => api.adopt(true),
    onSuccess: () => {
      qc.invalidateQueries();
      setImported(true);
      toast.success("Brought in. Your devices keep syncing exactly as before.");
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (!ob.data) return <Skeleton className="h-96" />;
  const o = ob.data;
  const adoptable = preview.data?.folders.filter((f) => f.status === "adopt").length ?? 0;
  const pendingMoves = o.shared.flatMap((g) => g.members.filter((m) => m.move !== "done"));
  const done: Record<StepId, boolean> = {
    connect: o.syncthing.ok && !!o.hub_path?.found,
    import: imported || (!!preview.data && adoptable === 0),
    split: o.shared.length === 0 || pendingMoves.length === 0 || splitSkipped,
    devices: o.devices.length > 0 && o.devices.every((d) => d.kind === "shared" || d.apps > 0),
  };
  const ids: StepId[] = ["connect", "import", ...(o.shared.length ? (["split"] as StepId[]) : []), "devices"];
  const first = ids.find((s) => !done[s]) ?? null;
  const active = open ?? first;
  const st = (s: StepId): StepState => (s === active ? "active" : done[s] ? "done" : "todo");
  const next = (s: StepId) => setOpen(ids[ids.indexOf(s) + 1] ?? null);
  let n = 0;
  return (
    <>
      <PageHeader title="Set up SaveHub" subtitle="SaveHub walks you through everything. Each step checks itself, so you always know what's left." />
      <div className="max-w-3xl">
        <WizardStep
          n={++n}
          title="Connect to Syncthing"
          state={st("connect")}
          onOpen={() => setOpen("connect")}
          summary={o.syncthing.ok ? `Connected to ${o.syncthing.hub_name || "Syncthing"}` : undefined}
        >
          {!o.syncthing.ok ? (
            <div className="space-y-3 text-sm">
              <div className="flex gap-2 rounded-xl border border-destructive/40 bg-destructive/10 p-3">
                <TriangleAlert className="mt-0.5 size-4 shrink-0 text-destructive" /> {o.syncthing.error}
              </div>
              <div className="text-muted-foreground">
                SaveHub needs Syncthing's address and API key. Find the key in Syncthing under Actions → Settings → General, put it in your <code>.env</code> as <code>SYNCTHING_API_KEY</code>, and restart SaveHub. This page updates on its own.
              </div>
            </div>
          ) : !o.hub_path?.found ? (
            <div className="space-y-3 text-sm">
              <LiveStatus done>Connected to {o.syncthing.hub_name || "Syncthing"}.</LiveStatus>
              <div className="flex gap-2 rounded-xl border border-warning/40 bg-warning/10 p-3 text-warning">
                <TriangleAlert className="mt-0.5 size-4 shrink-0" />
                <span>
                  SaveHub can't tell where Syncthing sees SaveHub's device folder. Set <code>SYNCTHING_DEVICES_PATH</code> to the path of that folder inside Syncthing (for example <code>/devices</code> or <code>/config</code>) and restart SaveHub.
                </span>
              </div>
            </div>
          ) : (
            <div className="space-y-3">
              <LiveStatus done>
                Connected to <b>{o.syncthing.hub_name || "Syncthing"}</b>. New device folders go to <code className="text-xs">{o.hub_path.prefix}</code>.
              </LiveStatus>
              <NextButton onClick={() => next("connect")}>
                Continue <ArrowRight />
              </NextButton>
            </div>
          )}
        </WizardStep>

        <WizardStep
          n={++n}
          title="Bring in your existing saves"
          state={st("import")}
          onOpen={() => setOpen("import")}
          summary={done.import ? (imported ? "Brought in" : "Nothing new to bring in") : undefined}
        >
          {preview.isLoading ? (
            <LiveStatus waiting>Looking through Syncthing for save folders…</LiveStatus>
          ) : adoptable === 0 ? (
            <div className="space-y-3">
              <LiveStatus done>{o.devices.length ? "Every save folder in Syncthing is already managed by SaveHub." : "No save folders in Syncthing yet. You're starting fresh, which is fine."}</LiveStatus>
              <NextButton onClick={() => next("import")}>
                Continue <ArrowRight />
              </NextButton>
            </div>
          ) : (
            <div className="space-y-4">
              <div className="text-sm">
                SaveHub found <b>{adoptable}</b> save folder{adoptable === 1 ? "" : "s"} you already sync. It starts managing them where they are: <b>nothing changes on your devices or in Syncthing</b>, and every save gets a history from now on.
              </div>
              {preview.data && <AdoptPreview r={preview.data} />}
              <NextButton disabled={adopt.isPending || o.dry_run} onClick={() => adopt.mutate()}>
                {adopt.isPending ? <Loader2 className="animate-spin" /> : <ShieldCheck />} Bring them in
              </NextButton>
            </div>
          )}
        </WizardStep>

        {o.shared.length > 0 && (
          <WizardStep
            n={++n}
            title="Give each device its own folders"
            state={st("split")}
            onOpen={() => setOpen("split")}
            summary={done.split ? (pendingMoves.length ? "Kept shared for now" : "Every device has its own folders") : undefined}
          >
            <div className="space-y-4">
              <div className="text-sm text-muted-foreground">
                These devices share one Syncthing folder, so they all get the same saves and SaveHub can't tell them apart. Move each one to its own folders to choose its games separately and to sync between different apps. Their saves stay exactly where they are.
              </div>
              {o.shared.map((g) => (
                <div key={g.id} className="rounded-2xl border bg-card/50 p-4">
                  <div className="mb-3 flex items-center gap-2 font-medium">
                    <Users className="size-4 text-primary" /> {g.name}
                  </div>
                  <div className="space-y-2">
                    {g.members.map((m) => (
                      <MemberRow key={m.id} group={g.id} m={m} dryRun={o.dry_run} />
                    ))}
                  </div>
                </div>
              ))}
              <div className="flex flex-wrap gap-2">
                {pendingMoves.length === 0 ? (
                  <NextButton onClick={() => next("split")}>
                    Continue <ArrowRight />
                  </NextButton>
                ) : (
                  <Button
                    variant="ghost"
                    className="mt-4"
                    onClick={() => {
                      setSplitSkipped(true);
                      next("split");
                    }}
                  >
                    Keep the rest shared for now
                  </Button>
                )}
              </div>
            </div>
          </WizardStep>
        )}

        <WizardStep n={++n} title="Set up your devices" last state={st("devices")} onOpen={() => setOpen("devices")} summary={done.devices ? `${o.devices.length} device${o.devices.length === 1 ? "" : "s"} ready` : undefined}>
          <DevicesStep />
        </WizardStep>

        {first === null && active === null && (
          <div className="mt-6 flex flex-wrap items-center gap-4 rounded-2xl border border-success/40 bg-success/10 p-5">
            <PartyPopper className="size-7 text-success" />
            <div className="min-w-0 flex-1">
              <div className="font-semibold">You're all set</div>
              <div className="text-sm text-muted-foreground">SaveHub keeps every device in sync and every save in history. Come back here any time to add a device.</div>
            </div>
            <Button asChild>
              <Link to="/">Go to devices</Link>
            </Button>
          </div>
        )}
      </div>
    </>
  );
}

function MemberRow({ group, m, dryRun }: { group: string; m: OnboardMember; dryRun: boolean }) {
  const qc = useQueryClient();
  const [show, setShow] = useState(false);
  const plan = useQuery({ queryKey: ["split-plan", group, m.id], queryFn: () => api.split(group, m.id, false), enabled: show && !m.move });
  const conn = useQuery({ queryKey: ["connection", m.new_device], queryFn: () => api.connection(m.new_device!), enabled: !!m.new_device && m.move !== "done", refetchInterval: 3000 });
  const apply = useMutation({
    mutationFn: () => api.split(group, m.id, true),
    onSuccess: () => {
      qc.invalidateQueries();
      setShow(true);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const moving = m.move && m.move !== "done";
  return (
    <div className={cn("rounded-xl border p-3", m.move === "done" && "border-success/40 bg-success/5")}>
      <div className="flex flex-wrap items-center gap-3">
        <DeviceIcon kind="handheld" className="size-5 text-muted-foreground" />
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium">{m.name}</div>
          <div className="text-xs text-muted-foreground">
            {m.move === "done" ? "Has its own folders" : moving ? "Moving: finish the steps on the device" : "Still on the shared folder"} · {m.connected ? "online" : "offline"}
          </div>
        </div>
        {m.move === "done" ? (
          <CheckCircle2 className="size-5 text-success" />
        ) : moving ? (
          <Button size="sm" variant="outline" onClick={() => setShow(!show)}>
            {show ? "Hide steps" : "Show steps"}
          </Button>
        ) : (
          <Button size="sm" onClick={() => setShow(!show)}>
            <ArrowRightLeft /> Move to its own folders
          </Button>
        )}
      </div>
      {show && !m.move && (
        <div className="mt-3 space-y-3 border-t pt-3 text-sm">
          {plan.isLoading && <LiveStatus waiting>Planning…</LiveStatus>}
          {plan.error && <div className="text-destructive">{(plan.error as Error).message}</div>}
          {plan.data && (
            <>
              <div>
                SaveHub creates {plan.data.plan.folders.length} new folder{plan.data.plan.folders.length === 1 ? "" : "s"} just for {m.name}. Until {m.name} switches over, it keeps syncing through the shared folder, so nothing is interrupted.
              </div>
              {plan.data.plan.warnings.map((w, i) => (
                <div key={i} className="flex gap-2 rounded-lg bg-warning/10 p-2.5 text-xs text-warning">
                  <TriangleAlert className="size-4 shrink-0" /> {w}
                </div>
              ))}
              <Button disabled={apply.isPending || dryRun} onClick={() => apply.mutate()}>
                {apply.isPending ? <Loader2 className="animate-spin" /> : <ArrowRightLeft />} Create {m.name}'s folders
              </Button>
            </>
          )}
        </div>
      )}
      {show && moving && (
        <div className="mt-3 space-y-3 border-t pt-3 text-sm">
          <div className="font-medium">On {m.name}, in Syncthing:</div>
          <ol className="list-decimal space-y-2 pl-5">
            {(conn.data?.folders ?? []).map((f) => (
              <li key={f.id} className="space-y-1">
                <div>
                  Accept <b>{f.label}</b> and point it at the <b>same folder</b> the shared “{f.sub_path || "saves"}” folder uses on {m.name}.
                </div>
                <div className={cn("text-xs", f.state === "accepted" ? "text-success" : "text-muted-foreground")}>
                  {f.state === "accepted" ? "✓ Accepted and syncing" : f.state === "offline" ? `${m.name} is offline` : "Waiting…"}
                </div>
              </li>
            ))}
            <li>Then remove the old shared folder from {m.name} (choose Remove; your files stay). SaveHub finishes the rest by itself.</li>
          </ol>
          {conn.data?.gui_url && (
            <Button variant="outline" size="sm" asChild>
              <a href={conn.data.gui_url} target="_blank" rel="noreferrer">
                <ExternalLink /> Open {m.name}'s Syncthing
              </a>
            </Button>
          )}
          <div className="text-xs text-muted-foreground">
            On Android you can also pair the SaveHub app with {m.name}: it does these steps for you.
          </div>
        </div>
      )}
    </div>
  );
}

function DevicesStep() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const { data: o } = useQuery({ queryKey: ["onboarding"], queryFn: api.onboarding, refetchInterval: 4000 });
  const ignore = useMutation({
    mutationFn: (p: { id: string; name: string }) => api.setPeerIgnored(p.id, true, p.name),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["onboarding"] }),
  });
  if (!o) return null;
  const own = o.devices.filter((d) => d.kind !== "shared");
  return (
    <div className="space-y-4">
      {own.length > 0 && (
        <div className="space-y-2">
          {own.map((d) => {
            const ready = d.apps > 0 && (d.companion || d.folders > 0);
            return (
              <div key={d.id} className="flex flex-wrap items-center gap-3 rounded-xl border bg-card/60 p-3">
                <DeviceIcon kind={d.icon} className="size-6 text-muted-foreground" />
                <div className="min-w-0 flex-1">
                  <div className="text-sm font-medium">{d.name}</div>
                  <div className="text-xs text-muted-foreground">
                    {ready ? "Set up" : d.apps === 0 ? "Needs its apps" : "Needs connecting"} · {d.connected || d.companion ? "online" : "offline"}
                  </div>
                </div>
                {ready && <Badge variant="success">Ready</Badge>}
                <Button size="sm" variant={ready ? "outline" : "default"} onClick={() => nav(`/devices/${encodeURIComponent(d.id)}/setup`)}>
                  {ready ? "Review" : "Set up"}
                </Button>
              </div>
            );
          })}
        </div>
      )}
      {o.peers.length > 0 && (
        <div className="space-y-2">
          <div className="text-sm font-medium">Devices Syncthing knows about</div>
          {o.peers.map((p) => (
            <div key={p.id} className="flex flex-wrap items-center gap-3 rounded-xl border border-dashed bg-card/30 p-3">
              <span className={cn("size-2 rounded-full", p.pending || p.connected ? "bg-success" : "bg-muted-foreground/40")} />
              <div className="min-w-0 flex-1">
                <div className="text-sm font-medium">{p.name || p.id.slice(0, 7)}</div>
                <div className="text-xs text-muted-foreground">{p.pending ? "Asked to connect" : p.connected ? "Online" : "Known to Syncthing"}</div>
              </div>
              <Button size="sm" onClick={() => nav(`/devices/new?peer=${encodeURIComponent(p.id)}&name=${encodeURIComponent(p.name || "")}`)}>
                <Plus /> Add
              </Button>
              <Button size="sm" variant="ghost" aria-label="Ignore" title="Never sync this device" onClick={() => ignore.mutate({ id: p.id, name: p.name })}>
                <EyeOff />
              </Button>
            </div>
          ))}
        </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        <Button onClick={() => nav("/devices/new")}>
          <Plus /> Add a device
        </Button>
        {o.syncthing.hub_id && (
          <span className="flex items-center gap-2 text-xs text-muted-foreground">
            SaveHub's Syncthing ID <CopyText text={o.syncthing.hub_id} label={o.syncthing.hub_id.slice(0, 7) + "…"} />
          </span>
        )}
      </div>
    </div>
  );
}
