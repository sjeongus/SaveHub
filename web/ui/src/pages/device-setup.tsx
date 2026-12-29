import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { AppWindow, ArrowRight, Cpu, ExternalLink, FolderSync, Loader2, Network, PartyPopper, Smartphone, TriangleAlert, Users } from "lucide-react";
import { api, type ConnFolder, type Profile } from "@/lib/api";
import { appDir, appDirTip, addHubSteps, installSyncthing, isSlot, osChoices, osName } from "@/lib/guides";
import { cn } from "@/lib/utils";
import { Crumbs, PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { SystemIcon, systemColors } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ChoiceCard, CopyText, HubIdCard, LiveStatus, NextButton, WizardStep, type StepState } from "@/components/wizard";
import { FirstSync, ImportQuestions } from "@/components/import";
import { SyncMap } from "@/components/sync-map";
import { CompanionDialog } from "@/pages/device";

type StepId = "apps" | "connect" | "review" | "games";
const order: StepId[] = ["apps", "connect", "review", "games"];

export function DeviceSetupPage() {
  const { id = "" } = useParams();
  const qc = useQueryClient();
  const nav = useNavigate();
  const dev = useQuery({ queryKey: ["device", id], queryFn: () => api.device(id), refetchInterval: 5000 });
  const apps = useQuery({ queryKey: ["apps", id], queryFn: () => api.apps(id) });
  const conn = useQuery({ queryKey: ["connection", id], queryFn: () => api.connection(id), refetchInterval: 3000 });
  const [open, setOpen] = useState<StepId | null>(null);
  const [reviewed, setReviewed] = useState(false);

  if (!dev.data || !apps.data || !conn.data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-16 w-80" />
        <Skeleton className="h-72" />
      </div>
    );
  }
  const d = dev.data.device;
  const shared = d.kind === "shared";
  const c = conn.data;
  const profiles = apps.data.profiles;
  const appsDone = profiles.length > 0 || (dev.data.adapters?.length ?? 0) > 0;
  const connectDone = shared || c.companion.paired || (c.folders.length > 0 && c.folders.every((f) => f.state === "accepted"));
  const gamesDone = dev.data.systems.some((s) => s.mode !== "off");
  const done: Record<StepId, boolean> = { apps: appsDone, connect: connectDone, review: reviewed || gamesDone, games: gamesDone };
  const firstOpen = order.find((s) => !done[s]) ?? null;
  const active = open ?? firstOpen;
  const state = (s: StepId): StepState => (s === active ? "active" : done[s] ? "done" : "todo");
  const go = (s: StepId | null) => setOpen(s);
  const after = (s: StepId) => setOpen(order[order.indexOf(s) + 1] ?? null);

  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: d.display_name, to: `/devices/${encodeURIComponent(d.id)}` }, { label: "Set up" }]} />
      <PageHeader
        icon={
          <div className="grid size-16 place-items-center rounded-3xl bg-gradient-to-br from-primary/30 to-cyan-500/20 text-primary ring-1 ring-primary/25">
            <DeviceIcon kind={dev.data.icon} className="size-9" />
          </div>
        }
        title={`Set up ${d.display_name}`}
        subtitle="Four short steps. SaveHub tells you exactly what to do on the device, and checks each step for you."
      />
      <div className="max-w-3xl">
        <WizardStep
          n={1}
          title="Choose the apps you play with"
          state={state("apps")}
          onOpen={() => go("apps")}
          summary={appsDone ? profiles.map((p) => apps.data!.layouts.find((l) => l.id === p.layout)?.name || p.layout).join(", ") || dev.data.apps.join(", ") : undefined}
        >
          <AppsStep id={id} onDone={() => after("apps")} />
        </WizardStep>
        <WizardStep
          n={2}
          title={shared ? "Connection" : `Connect ${d.display_name}`}
          state={state("connect")}
          onOpen={() => go("connect")}
          summary={shared ? "Connected through the shared folder you brought in." : c.companion.paired ? "Connected with the SaveHub app." : connectDone ? `${c.folders.length} folder${c.folders.length === 1 ? "" : "s"} syncing` : undefined}
        >
          {shared ? (
            <div className="space-y-3 text-sm">
              <div className="flex gap-2 rounded-xl border bg-accent/40 p-3">
                <Users className="mt-0.5 size-4 shrink-0" /> This is a group of devices sharing one folder. It's already connected. To manage each device separately, move them to their own folders from the setup guide.
              </div>
              <NextButton onClick={() => after("connect")}>
                Continue <ArrowRight />
              </NextButton>
            </div>
          ) : (
            <ConnectStep id={id} name={d.display_name} os={dev.data.os} onDone={() => after("connect")} />
          )}
        </WizardStep>
        <WizardStep n={3} title="Check what will sync" state={state("review")} onOpen={() => go("review")} summary={done.review ? "Reviewed" : undefined}>
          <SyncMap device={id} />
          <NextButton
            onClick={() => {
              setReviewed(true);
              after("review");
            }}
          >
            Looks good <ArrowRight />
          </NextButton>
        </WizardStep>
        <WizardStep
          n={4}
          title="Pick what to sync"
          last
          state={state("games")}
          onOpen={() => go("games")}
          summary={gamesDone ? `${dev.data.systems.filter((s) => s.mode !== "off").length} systems syncing` : undefined}
        >
          <GamesStep
            id={id}
            onDone={() => {
              qc.invalidateQueries();
              setOpen(null);
            }}
          />
        </WizardStep>
        {gamesDone && active === null && (
          <div className="mt-6">
            <ImportQuestions device={id} />
          </div>
        )}
        {appsDone && connectDone && gamesDone && active === null && (
          <div className="mt-6 flex flex-wrap items-center gap-4 rounded-2xl border border-success/40 bg-success/10 p-5">
            <PartyPopper className="size-7 text-success" />
            <div className="min-w-0 flex-1 basis-48">
              <div className="font-semibold">{d.display_name} is set up</div>
              <div className="text-sm text-muted-foreground">Saves now sync automatically. Every version is kept in history, so nothing is ever lost.</div>
            </div>
            <Button onClick={() => nav(`/devices/${encodeURIComponent(d.id)}`)}>Open device</Button>
            <Button variant="outline" asChild>
              <Link to="/welcome">Back to setup guide</Link>
            </Button>
          </div>
        )}
      </div>
    </>
  );
}

// ---------- step 1: apps ----------

function AppsStep({ id, onDone }: { id: string; onDone: () => void }) {
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["apps", id], queryFn: () => api.apps(id) });
  const initial = useMemo(() => {
    if (!data) return [];
    if (data.profiles.length) return data.profiles.map((p) => p.layout);
    if (data.suggestion.length) return data.suggestion.map((p) => p.layout);
    if (data.companion?.installed_apps?.length) return data.companion.installed_apps.filter((a) => data.layouts.some((l) => l.id === a));
    return [];
  }, [data]);
  const [picked, setPicked] = useState<string[] | null>(null);
  const [params] = useSearchParams();
  const nav = useNavigate();
  const family = params.get("type") || "";
  const [changingOS, setChangingOS] = useState(false);
  const sel = picked ?? initial;
  const setOS = useMutation({
    mutationFn: (os: string) => api.saveApps(id, { os }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["apps", id] });
      qc.invalidateQueries({ queryKey: ["device", id] });
    },
  });
  const save = useMutation({
    mutationFn: async () => {
      const keep = data!.profiles.filter((p) => sel.includes(p.layout));
      const add = sel.filter((l) => !keep.some((p) => p.layout === l));
      let next: Profile[] = keep;
      if (add.length) {
        const rec = await api.recommendApps(id, [...keep.map((p) => p.layout), ...add]);
        next = [...keep, ...rec.profiles.filter((p) => add.includes(p.layout))];
      }
      await api.saveApps(id, { profiles: next });
      return next;
    },
    onSuccess: () => {
      qc.invalidateQueries();
      toast.success("Apps saved");
      onDone();
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (!data) return <Skeleton className="h-40" />;
  const choices = osChoices[family] ?? osChoices.all;
  // Ask which OS it runs until it's been confirmed (a name-based guess only preselects).
  if (!data.os || data.os_guessed || changingOS) {
    return (
      <div className="space-y-4">
        <div className="text-sm">What does it run? This decides which apps SaveHub offers and where it looks for saves.</div>
        <div className={cn("grid grid-cols-1 gap-3", choices.length > 3 ? "sm:grid-cols-2" : "sm:grid-cols-3")}>
          {choices.map((o) => (
            <ChoiceCard
              key={o.os}
              selected={data.os === o.os}
              onClick={() => setOS.mutate(o.os, { onSuccess: () => setChangingOS(false) })}
              icon={<Cpu className="size-5" />}
              title={o.label}
              hint={o.hint || undefined}
              badge={data.os_guessed && data.os === o.os ? <Badge variant="secondary">Likely</Badge> : undefined}
            />
          ))}
        </div>
        {family && (
          <button className="text-xs text-muted-foreground underline-offset-2 hover:underline" onClick={() => nav({ search: "" })}>
            Show every system
          </button>
        )}
      </div>
    );
  }
  const avail = data.layouts.filter((l) => l.available);
  const same = JSON.stringify([...sel].sort()) === JSON.stringify(data.profiles.map((p) => p.layout).sort()) && data.profiles.length > 0;
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
        Runs {osName(data.os)}
        <button className="text-xs underline-offset-2 hover:text-foreground hover:underline" onClick={() => setChangingOS(true)}>
          Change
        </button>
      </div>
      {data.suggestion.length > 0 && data.profiles.length === 0 && (
        <div className="rounded-xl border border-primary/40 bg-primary/10 p-3 text-sm">SaveHub already found saves from {data.suggestion.map((p) => data.layouts.find((l) => l.id === p.layout)?.name).join(" and ")} on this device and picked them for you.</div>
      )}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {avail.map((l) => (
          <ChoiceCard
            key={l.id}
            selected={sel.includes(l.id)}
            onClick={() => setPicked(sel.includes(l.id) ? sel.filter((x) => x !== l.id) : [...sel, l.id])}
            icon={<AppWindow className="size-5" />}
            title={l.name}
            hint={l.description}
            badge={data.companion?.installed_apps?.includes(l.id) ? <Badge variant="secondary">Installed</Badge> : undefined}
          />
        ))}
      </div>
      <div className="text-xs text-muted-foreground">
        SaveHub sets up the emulator cores your other devices use, so save states can move between them. You can fine-tune cores later under Apps &amp; folders.
      </div>
      <NextButton disabled={sel.length === 0 || save.isPending} onClick={() => (same ? onDone() : save.mutate())}>
        {save.isPending ? <Loader2 className="animate-spin" /> : null} {same ? "Continue" : "Save apps"} <ArrowRight />
      </NextButton>
    </div>
  );
}

// ---------- step 2: connect ----------

function folderTitle(f: ConnFolder) {
  if (f.app) return `${f.app} ${f.kind === "states" ? "save states" : f.kind === "saves" ? "saves" : "folder"}`;
  return f.label || f.sub_path || f.id;
}

function ConnectStep({ id, name, os, onDone }: { id: string; name: string; os: string; onDone: () => void }) {
  const qc = useQueryClient();
  const { data: c } = useQuery({ queryKey: ["connection", id], queryFn: () => api.connection(id), refetchInterval: 3000 });
  const { data: apps } = useQuery({ queryKey: ["apps", id], queryFn: () => api.apps(id) });
  const ob = useQuery({ queryKey: ["onboarding"], queryFn: api.onboarding, refetchInterval: 3000, enabled: !!c && !c.peer_id && !c.companion.paired });
  const [method, setMethod] = useState<"syncthing" | "app" | null>(null);
  const [pairOpen, setPairOpen] = useState(false);
  const [manualID, setManualID] = useState("");
  const link = useMutation({
    mutationFn: (sid: string) => api.linkPeer(id, sid),
    onSuccess: () => {
      toast.success(`${name} is connected to SaveHub`);
      qc.invalidateQueries();
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const accept = useMutation({
    mutationFn: (o: { id: string; label: string }) => api.acceptFolder(id, { folder_id: o.id, label: o.label }),
    onSuccess: () => qc.invalidateQueries(),
    onError: (e: Error) => toast.error(e.message),
  });
  useEffect(() => {
    if (c && !c.peer_id && !c.companion.paired && method === null) setMethod(os === "android" || isSlot(os) ? "app" : "syncthing");
  }, [c, os, method]);
  if (!c || !apps) return <Skeleton className="h-40" />;
  const allAccepted = c.folders.length > 0 && c.folders.every((f) => f.state === "accepted");

  // Paired with the companion app.
  if (c.companion.paired) {
    return (
      <div className="space-y-3">
        <LiveStatus done>
          Connected with the SaveHub app{c.companion.model ? ` on ${c.companion.model}` : ""}.
          {c.companion.sync_mode === "direct" ? " It syncs directly, no Syncthing needed." : " It uses Syncthing on the device."}
        </LiveStatus>
        {c.companion.sync_mode === "direct" && <FirstSync device={id} slot={isSlot(os)} />}
        <NextButton onClick={onDone}>
          Continue <ArrowRight />
        </NextButton>
      </div>
    );
  }

  // Not linked to any Syncthing device yet: pick how it connects.
  if (!c.peer_id) {
    const peers = ob.data?.peers ?? [];
    return (
      <div className="space-y-5">
        {os === "android" && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <ChoiceCard selected={method === "app"} onClick={() => setMethod("app")} icon={<Smartphone className="size-5" />} title="SaveHub app" hint="Simplest: install the app, enter a code, done. No Syncthing needed." badge={<Badge>Easiest</Badge>} />
            <ChoiceCard selected={method === "syncthing"} onClick={() => setMethod("syncthing")} icon={<Network className="size-5" />} title="Syncthing" hint="Use Syncthing on the device. Best if you already run it." />
          </div>
        )}
        {isSlot(os) && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <ChoiceCard selected={method === "app"} onClick={() => setMethod("app")} icon={<Smartphone className="size-5" />} title="Pair slot" hint="SaveHub is built in. Just enter a code." badge={<Badge>Easiest</Badge>} />
            <ChoiceCard selected={method === "syncthing"} onClick={() => setMethod("syncthing")} icon={<Network className="size-5" />} title="Syncthing" hint="Set up Syncthing on the device yourself." />
          </div>
        )}
        {method === "app" && isSlot(os) && (
          <div className="space-y-3">
            <Button onClick={() => setPairOpen(true)}>
              <Smartphone /> Get a pairing code
            </Button>
            <LiveStatus waiting>Waiting for {name} to pair…</LiveStatus>
            <CompanionDialog deviceId={id} deviceName={name} slot open={pairOpen} onOpenChange={setPairOpen} />
          </div>
        )}
        {method === "app" && !isSlot(os) && (
          <div className="space-y-3">
            <ol className="list-decimal space-y-1.5 pl-5 text-sm">
              <li>Install the SaveHub app on {name} and open it.</li>
              <li>Press the button below to get a pairing code, and enter it in the app.</li>
              <li>
                Choose <b>Direct sync</b> (no Syncthing needed), or <b>Syncthing</b> if you already run it. In Syncthing mode the app sets up the folders for you.
              </li>
            </ol>
            <Button onClick={() => setPairOpen(true)}>
              <Smartphone /> Get a pairing code
            </Button>
            <LiveStatus waiting>Waiting for the app to pair…</LiveStatus>
            <CompanionDialog deviceId={id} deviceName={name} open={pairOpen} onOpenChange={setPairOpen} />
          </div>
        )}
        {method === "syncthing" && c.hub_id && (
          <div className="space-y-4">
            <StepLine n={1}>{installSyncthing[os] || installSyncthing.linux}</StepLine>
            <StepLine n={2}>
              Add SaveHub on {name}:
              <ol className="mt-1 list-disc space-y-0.5 pl-5 text-muted-foreground">
                {(addHubSteps[os] || addHubSteps.default).map((s, i) => (
                  <li key={i}>{s}</li>
                ))}
              </ol>
            </StepLine>
            <HubIdCard id={c.hub_id} name={c.hub_name} />
            <StepLine n={3}>Pick {name} below once it shows up. It appears a few seconds after you save.</StepLine>
            {peers.length === 0 ? (
              <LiveStatus waiting>Waiting for {name} to contact SaveHub…</LiveStatus>
            ) : (
              <div className="space-y-2">
                {peers.map((p) => (
                  <div key={p.id} className="flex flex-wrap items-center gap-3 rounded-xl border bg-card/60 px-3 py-2.5">
                    <span className={cn("size-2 rounded-full", p.pending || p.connected ? "bg-success" : "bg-muted-foreground/40")} />
                    <div className="min-w-0 flex-1 basis-48">
                      <div className="text-sm font-medium">{p.name || p.id.slice(0, 7)}</div>
                      <div className="text-xs text-muted-foreground">
                        {p.pending ? "Just asked to connect" : p.connected ? "Online" : "Known to Syncthing"}
                        {p.address ? ` · ${p.address}` : ""} · {p.id.slice(0, 7)}
                      </div>
                    </div>
                    <Button size="sm" disabled={link.isPending} onClick={() => link.mutate(p.id)}>
                      This is {name}
                    </Button>
                  </div>
                ))}
              </div>
            )}
            <details className="text-sm">
              <summary className="cursor-pointer text-muted-foreground">Or enter {name}'s Syncthing ID</summary>
              <div className="mt-2 flex gap-2">
                <input
                  value={manualID}
                  onChange={(e) => setManualID(e.target.value)}
                  placeholder="XXXXXXX-XXXXXXX-…"
                  className="h-9 min-w-0 flex-1 rounded-lg border bg-background/60 px-3 font-mono text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
                />
                <Button variant="outline" disabled={manualID.trim().length < 50 || link.isPending} onClick={() => link.mutate(manualID.trim())}>
                  Connect
                </Button>
              </div>
            </details>
          </div>
        )}
      </div>
    );
  }

  // Linked over Syncthing: walk through accepting each folder.
  return (
    <div className="space-y-4">
      <LiveStatus done={c.connected} waiting={!c.connected}>
        {c.connected ? `${name} is online${c.address ? ` (${c.address})` : ""}.` : `Waiting for ${name} to come online. Open Syncthing on it.`}
      </LiveStatus>
      {c.folders.length === 0 ? (
        <div className="flex gap-2 rounded-xl border border-warning/40 bg-warning/10 p-3 text-sm text-warning">
          <TriangleAlert className="mt-0.5 size-4 shrink-0" />
          <span>SaveHub hasn't created folders for this device yet. Pick its apps in step 1; if this stays, SaveHub couldn't find where Syncthing keeps its folders (set SYNCTHING_DEVICES_PATH).</span>
        </div>
      ) : (
        <>
          {!allAccepted && (
            <div className="text-sm">
              SaveHub has offered {name} {c.folders.length === 1 ? "one folder" : `${c.folders.length} folders`}. Syncthing on {name} shows a prompt for each, “<b>{c.hub_name || "SaveHub"}</b> wants to share folder…”.
              For each one, tap <b>Add</b>, set the folder path shown here, and save.
            </div>
          )}
          <div className="space-y-2">
            {c.folders.map((f) => {
              const layout =
                [...apps.profiles].sort((x, y) => y.base.length - x.base.length).find((p) => p.base === "" || f.sub_path === p.base || f.sub_path.startsWith(p.base + "/"))?.layout || "";
              const where = appDir(layout, os, f.kind || "saves");
              return (
                <div key={f.id} className={cn("rounded-xl border p-3", f.state === "accepted" ? "border-success/40 bg-success/5" : "bg-card/60")}>
                  <div className="flex flex-wrap items-center gap-2">
                    <FolderSync className={cn("size-4", f.state === "accepted" ? "text-success" : "text-primary")} />
                    <span className="font-medium">{folderTitle(f)}</span>
                    <span className="ml-auto text-xs">
                      {f.state === "accepted" ? (
                        <span className="text-success">Syncing{f.completion < 100 ? ` · ${Math.floor(f.completion)}%` : ""}</span>
                      ) : f.state === "offline" ? (
                        <span className="text-muted-foreground">Device offline</span>
                      ) : (
                        <span className="flex items-center gap-1 text-primary">
                          <Loader2 className="size-3 animate-spin" /> Waiting for {name}
                        </span>
                      )}
                    </span>
                  </div>
                  {f.state !== "accepted" && (
                    <div className="mt-2 space-y-1.5 pl-6 text-xs text-muted-foreground">
                      <div>
                        Folder offered as: <b className="text-foreground">{f.label}</b>
                      </div>
                      {where ? (
                        <div className="flex flex-wrap items-center gap-2">
                          Set its path to <CopyText text={where} />
                        </div>
                      ) : (
                        <div>Set its path to the folder where {f.app || "the app"} keeps its {f.kind === "states" ? "save states" : "saves"}.</div>
                      )}
                      {appDirTip[layout] && <div>{appDirTip[layout]}</div>}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </>
      )}
      {c.offers.length > 0 && (
        <div className="space-y-2 rounded-xl border border-primary/40 bg-primary/10 p-3 text-sm">
          <div>{name} is offering folders to SaveHub:</div>
          {c.offers.map((o) => (
            <div key={o.id} className="flex items-center gap-2">
              <span className="min-w-0 flex-1 font-medium">{o.label || o.id}</span>
              <Button size="sm" variant="secondary" disabled={accept.isPending} onClick={() => accept.mutate(o)}>
                Add to SaveHub
              </Button>
            </div>
          ))}
          <div className="text-xs text-muted-foreground">SaveHub recognises the app inside a folder by its contents.</div>
        </div>
      )}
      {c.gui_url && !allAccepted && (
        <Button variant="outline" asChild>
          <a href={c.gui_url} target="_blank" rel="noreferrer">
            <ExternalLink /> Open {name}'s Syncthing
          </a>
        </Button>
      )}
      {(os === "android" || isSlot(os)) && !allAccepted && c.folders.length > 0 && (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-primary/40 bg-primary/10 p-3 text-sm">
          <Smartphone className="size-5 shrink-0 text-primary" />
          <div className="min-w-0 flex-1 basis-48">
            <div className="font-medium">Skip the manual steps</div>
            <div className="text-xs text-muted-foreground">{isSlot(os) ? "Pair slot with a code" : `Pair the SaveHub app on ${name}`}: it accepts these folders and sets their paths for you.</div>
          </div>
          <Button size="sm" onClick={() => setPairOpen(true)}>
            {isSlot(os) ? "Pair slot" : "Pair the app"}
          </Button>
          <CompanionDialog deviceId={id} deviceName={name} slot={isSlot(os)} open={pairOpen} onOpenChange={setPairOpen} />
        </div>
      )}
      {allAccepted && (
        <NextButton onClick={onDone}>
          Continue <ArrowRight />
        </NextButton>
      )}
    </div>
  );
}

function StepLine({ n, children }: { n: number; children: React.ReactNode }) {
  return (
    <div className="flex gap-3 text-sm">
      <span className="grid size-6 shrink-0 place-items-center rounded-full bg-accent text-xs font-semibold text-accent-foreground">{n}</span>
      <div className="min-w-0 flex-1 pt-0.5">{children}</div>
    </div>
  );
}

// ---------- step 4: systems ----------

function GamesStep({ id, onDone }: { id: string; onDone: () => void }) {
  const { data } = useQuery({ queryKey: ["device", id], queryFn: () => api.device(id) });
  const supported = data?.systems.filter((s) => s.supported) ?? [];
  const [off, setOff] = useState<Set<string>>(new Set());
  const [states, setStates] = useState(true);
  const start = useMutation({
    mutationFn: async () => {
      for (const s of supported) {
        if (off.has(s.id) || s.mode !== "off") continue;
        await api.subscribeNow({ device_id: id, system_id: s.id, sync_battery: true, sync_states: states, mode: "include" });
      }
    },
    onSuccess: () => {
      toast.success("Syncing started");
      onDone();
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (!data) return <Skeleton className="h-32" />;
  if (supported.length === 0) return <div className="text-sm text-muted-foreground">Choose the device's apps first; then its systems show up here.</div>;
  const chosen = supported.filter((s) => !off.has(s.id));
  return (
    <div className="space-y-4">
      <div className="text-sm text-muted-foreground">Every game of the systems you keep on syncs. You can switch single games on or off later on the device page.</div>
      <div className="flex flex-wrap gap-2">
        {supported.map((s) => {
          const on = !off.has(s.id);
          return (
            <button
              key={s.id}
              type="button"
              onClick={() => {
                const n = new Set(off);
                if (on) n.add(s.id);
                else n.delete(s.id);
                setOff(n);
              }}
              className={cn("flex items-center gap-2 rounded-xl border py-1.5 pl-1.5 pr-3 text-sm transition", on ? "border-primary/50 bg-primary/10" : "opacity-50 hover:opacity-80")}
            >
              <span className="grid size-7 place-items-center rounded-lg text-white" style={{ background: systemColors[s.id] || "#6366f1" }}>
                <SystemIcon id={s.id} className="size-4" />
              </span>
              {s.display_name}
              {s.mode !== "off" && <Badge variant="secondary">on</Badge>}
            </button>
          );
        })}
      </div>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" className="size-4" checked={states} onChange={(e) => setStates(e.target.checked)} /> Also sync save states (where the emulators match)
      </label>
      <NextButton disabled={chosen.length === 0 || start.isPending} onClick={() => start.mutate()}>
        {start.isPending ? <Loader2 className="animate-spin" /> : null} Start syncing {chosen.length} system{chosen.length === 1 ? "" : "s"}
      </NextButton>
      <div className="text-xs text-muted-foreground">
        Already have saves on {data.device.display_name}? SaveHub never overwrites them blindly: if a save differs from the newest copy, you'll be asked which to keep.
      </div>
    </div>
  );
}
