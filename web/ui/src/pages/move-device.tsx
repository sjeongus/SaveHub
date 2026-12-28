import { useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { motion } from "motion/react";
import { ArrowRight, ArrowRightLeft, CheckCircle2, ExternalLink, FolderMinus, FolderPlus, FolderSync, Loader2, Network, PartyPopper, ShieldCheck, Smartphone, TriangleAlert, Users } from "lucide-react";
import { api, type ConnFolder, type OnboardMember } from "@/lib/api";
import { cn } from "@/lib/utils";
import { Crumbs, PageHeader } from "@/components/layout";
import { DeviceIcon } from "@/components/icons/devices";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { ChoiceCard, LiveStatus, NextButton, WizardStep, type StepState } from "@/components/wizard";
import { CompanionDialog } from "@/pages/device";

type StepId = "pick" | "plan" | "switch" | "done";
const order: StepId[] = ["pick", "plan", "switch", "done"];

/** Guided move of one member of a shared Syncthing folder group onto its own hub folders. */
export function MoveDevicePage() {
  const { id: group = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const ob = useQuery({ queryKey: ["onboarding"], queryFn: api.onboarding, refetchInterval: 3000 });
  const [open, setOpen] = useState<StepId | null>(null);
  const [confirmed, setConfirmed] = useState(false);

  if (!ob.data) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-16 w-80" />
        <Skeleton className="h-72" />
      </div>
    );
  }
  const g = ob.data.shared.find((x) => x.id === group);
  if (!g) {
    return (
      <>
        <Crumbs items={[{ label: "Devices", to: "/" }, { label: "Move a device" }]} />
        <PageHeader title="Move a device" subtitle="This isn't a shared folder group (any more)." />
        <Button asChild variant="outline">
          <Link to="/welcome">Back to the setup guide</Link>
        </Button>
      </>
    );
  }
  const memberId = params.get("member") || "";
  const m = g.members.find((x) => x.id === memberId);
  const moving = !!m?.move && m.move !== "done";
  const moved = m?.move === "done";
  const done: Record<StepId, boolean> = { pick: !!m, plan: !!m?.move, switch: moved, done: false };
  const first = order.find((s) => !done[s]) ?? null;
  const active = open ?? first;
  const st = (s: StepId): StepState => (s === active ? "active" : done[s] ? "done" : "todo");
  const pick = (id: string) => {
    setParams({ member: id }, { replace: true });
    setConfirmed(false);
    setOpen(null);
  };
  const others = g.members.filter((x) => x.id !== memberId && x.move !== "done");

  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: g.name, to: `/devices/${encodeURIComponent(g.id)}` }, { label: "Move a device" }]} />
      <PageHeader
        icon={
          <div className="grid size-16 place-items-center rounded-3xl bg-gradient-to-br from-primary/30 to-cyan-500/20 text-primary ring-1 ring-primary/25">
            <ArrowRightLeft className="size-8" />
          </div>
        }
        title={m ? `Move ${m.name} to its own folders` : "Move a device to its own folders"}
        subtitle={`Devices in ${g.name} share one folder, so they all get the same saves. A device with its own folders gets its own games and apps, and can still trade saves with the rest.`}
      />
      <div className="max-w-3xl">
        <div className="mb-8 flex gap-3 rounded-2xl border bg-card/50 p-4 text-sm">
          <ShieldCheck className="mt-0.5 size-5 shrink-0 text-success" />
          <div className="text-muted-foreground">
            <span className="font-medium text-foreground">Nothing is lost or interrupted.</span> Saves stay exactly where they are on the device, and it keeps syncing through the shared folder until the switch is complete. Every
            save is also kept in history.
          </div>
        </div>

        <WizardStep n={1} title="Which device is moving?" state={st("pick")} onOpen={() => setOpen("pick")} summary={m?.name}>
          {g.members.every((x) => x.move === "done" && x.id !== memberId) && <div className="text-sm text-muted-foreground">Every device in {g.name} already has its own folders.</div>}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            {g.members.filter((x) => x.move !== "done" || x.id === memberId).map((x) => (
              <ChoiceCard
                key={x.id}
                selected={x.id === memberId}
                onClick={() => pick(x.id)}
                icon={<DeviceIcon kind="handheld" className="size-5" />}
                title={x.name}
                hint={x.move === "done" ? "Already has its own folders" : x.move ? "Move in progress" : x.connected ? "Online" : "Offline right now"}
                badge={x.move === "done" ? <Badge variant="secondary">Moved</Badge> : x.move ? <Badge>In progress</Badge> : undefined}
              />
            ))}
          </div>
        </WizardStep>

        <WizardStep n={2} title="Create its folders on SaveHub" state={st("plan")} onOpen={() => setOpen("plan")} summary={m?.move ? "Folders created" : undefined}>
          {m && <PlanStep group={g.id} m={m} dryRun={ob.data.dry_run} confirmed={confirmed} setConfirmed={setConfirmed} onDone={() => setOpen(null)} />}
        </WizardStep>

        <WizardStep n={3} title={m ? `Switch ${m.name} over` : "Switch the device over"} state={st("switch")} onOpen={() => setOpen("switch")} summary={moved ? "Switched" : undefined}>
          {m && moving && <SwitchStep group={g.id} m={m} />}
        </WizardStep>

        <WizardStep n={4} title="Choose its games" last state={moved ? "active" : "todo"}>
          {m && moved && (
            <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} className="space-y-4">
              <div className="flex flex-wrap items-center gap-4 rounded-2xl border border-success/40 bg-success/10 p-5">
                <PartyPopper className="size-7 text-success" />
                <div className="min-w-0 flex-1 basis-48">
                  <div className="font-semibold">{m.name} has its own folders</div>
                  <div className="text-sm text-muted-foreground">It kept the same apps and games it had in {g.name}. Fine-tune them now, or later from its device page.</div>
                </div>
              </div>
              <div className="flex flex-wrap gap-2">
                {m.new_device && (
                  <Button asChild size="lg">
                    <Link to={`/devices/${encodeURIComponent(m.new_device)}/setup`}>
                      Set up {m.name} <ArrowRight />
                    </Link>
                  </Button>
                )}
                {others.length > 0 && (
                  <Button size="lg" variant="outline" onClick={() => pick(others[0].id)}>
                    <ArrowRightLeft /> Move {others[0].name} next
                  </Button>
                )}
                <Button size="lg" variant="ghost" asChild>
                  <Link to="/welcome">Back to the setup guide</Link>
                </Button>
              </div>
            </motion.div>
          )}
        </WizardStep>
      </div>
    </>
  );
}

function PlanStep({ group, m, dryRun, confirmed, setConfirmed, onDone }: { group: string; m: OnboardMember; dryRun: boolean; confirmed: boolean; setConfirmed: (v: boolean) => void; onDone: () => void }) {
  const qc = useQueryClient();
  const plan = useQuery({ queryKey: ["split-plan", group, m.id], queryFn: () => api.split(group, m.id, false), enabled: !m.move });
  const apply = useMutation({
    mutationFn: () => api.split(group, m.id, true),
    onSuccess: () => {
      qc.invalidateQueries();
      onDone();
    },
    onError: (e: Error) => toast.error(e.message),
  });
  if (m.move) return <LiveStatus done>{m.name}'s folders are ready on SaveHub.</LiveStatus>;
  if (plan.isLoading) return <LiveStatus waiting>Looking at what {m.name} syncs…</LiveStatus>;
  if (plan.error) return <div className="rounded-xl bg-destructive/10 p-3 text-sm text-destructive">{(plan.error as Error).message}</div>;
  const p = plan.data!.plan;
  return (
    <div className="space-y-4 text-sm">
      <div>
        SaveHub makes {p.folders.length === 1 ? "a new folder" : `${p.folders.length} new folders`} just for {m.name}, one for each shared folder it uses now:
      </div>
      <div className="space-y-2">
        {p.folders.map((f) => (
          <div key={f.new_folder_id} className="flex flex-wrap items-center gap-3 rounded-xl border bg-card/60 px-3 py-2.5">
            <div className="flex min-w-0 items-center gap-2 text-muted-foreground">
              <Users className="size-4 shrink-0" /> <span className="truncate">{f.old_label}</span>
            </div>
            <ArrowRight className="size-4 shrink-0 text-primary" />
            <div className="flex min-w-0 items-center gap-2 font-medium">
              <FolderPlus className="size-4 shrink-0 text-primary" /> <span className="truncate">{f.new_label}</span>
            </div>
          </div>
        ))}
      </div>
      <ul className="space-y-1.5 text-muted-foreground">
        <li className="flex gap-2">
          <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" /> {m.name} keeps the apps and games it has now. You can change them afterwards.
        </li>
        <li className="flex gap-2">
          <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" /> The other devices in the group aren't touched.
        </li>
        <li className="flex gap-2">
          <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-success" /> When {m.name} is in sync on its new folders, SaveHub stops sharing the old one with it, by itself.
        </li>
      </ul>
      {p.warnings.map((w, i) => (
        <div key={i} className="flex gap-2 rounded-xl bg-warning/10 p-3 text-xs text-warning">
          <TriangleAlert className="size-4 shrink-0" /> {w}
        </div>
      ))}
      {p.warnings.length > 0 && (
        <label className="flex items-center gap-2 text-xs">
          <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} /> I've read the notes above
        </label>
      )}
      {dryRun && <div className="text-xs text-muted-foreground">DRY_RUN is on, so SaveHub can only preview this.</div>}
      <NextButton disabled={apply.isPending || dryRun || (p.warnings.length > 0 && !confirmed)} onClick={() => apply.mutate()}>
        {apply.isPending ? <Loader2 className="animate-spin" /> : <FolderPlus />} Create {m.name}'s folders
      </NextButton>
    </div>
  );
}

function SwitchStep({ group, m }: { group: string; m: OnboardMember }) {
  const dev = m.new_device || "";
  const conn = useQuery({ queryKey: ["connection", dev], queryFn: () => api.connection(dev), enabled: !!dev, refetchInterval: 3000 });
  const plan = useQuery({ queryKey: ["split-plan", group, m.id, "moving"], queryFn: () => api.split(group, m.id, false), staleTime: Infinity, retry: false });
  const qc = useQueryClient();
  const apps = useQuery({ queryKey: ["apps", dev], queryFn: () => api.apps(dev), enabled: !!dev });
  const markAndroid = useMutation({
    mutationFn: () => api.saveApps(dev, { os: "android" }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["apps", dev] });
      setMethod("app");
    },
  });
  const [picked, setMethod] = useState<"syncthing" | "app" | null>(null);
  const [pairOpen, setPairOpen] = useState(false);
  const c = conn.data;
  if (!c || !apps.data) return <Skeleton className="h-40" />;
  // The SaveHub app is Android-only: offer it when the device is (or looks like) Android.
  const android = apps.data.os === "android" || c.companion.paired;
  const method = picked ?? (android ? "app" : "syncthing");
  const oldLabel = (f: ConnFolder) => plan.data?.plan.folders.find((p) => p.new_folder_id === f.id)?.old_label || f.sub_path || "the shared folder";
  const accepted = c.folders.filter((f) => f.state === "accepted").length;
  const allAccepted = c.folders.length > 0 && accepted === c.folders.length;

  return (
    <div className="space-y-5 text-sm">
      {android ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <ChoiceCard selected={method === "app"} onClick={() => setMethod("app")} icon={<Smartphone className="size-5" />} title="With the SaveHub app" hint="The app makes the switch for you, in one tap." badge={<Badge>Easiest</Badge>} />
          <ChoiceCard selected={method === "syncthing"} onClick={() => setMethod("syncthing")} icon={<Network className="size-5" />} title="In Syncthing" hint={`A few taps in Syncthing on ${m.name}.`} />
        </div>
      ) : (
        <button className="text-xs text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" disabled={markAndroid.isPending} onClick={() => markAndroid.mutate()}>
          {m.name} is an Android device? Use the SaveHub app instead
        </button>
      )}

      {method === "app" ? (
        <div className="space-y-3">
          {c.companion.paired ? (
            <LiveStatus done>Paired with the SaveHub app. Open it on {m.name} and tap the folder switch it offers.</LiveStatus>
          ) : (
            <>
              <ol className="list-decimal space-y-1.5 pl-5">
                <li>Install the SaveHub app on {m.name} and open it.</li>
                <li>Get a pairing code below and enter it in the app.</li>
                <li>The app shows the folder switch. Tap it, and it does the steps below for you.</li>
              </ol>
              <Button onClick={() => setPairOpen(true)}>
                <Smartphone /> Get a pairing code
              </Button>
            </>
          )}
          <CompanionDialog deviceId={dev} deviceName={m.name} open={pairOpen} onOpenChange={setPairOpen} />
        </div>
      ) : (
        <div className="space-y-4">
          <LiveStatus done={c.connected} waiting={!c.connected}>
            {c.connected ? `${m.name} is online.` : `Waiting for ${m.name} to come online. Turn it on and open Syncthing.`}
          </LiveStatus>
          <div>
            Syncthing on {m.name} shows {c.folders.length === 1 ? "a prompt" : `${c.folders.length} prompts`}: “<b>{c.hub_name || "SaveHub"}</b> wants to share folder…”. For each folder below:
          </div>
          <div className="space-y-2">
            {c.folders.map((f) => {
              const ok = f.state === "accepted";
              return (
                <div key={f.id} className={cn("rounded-xl border p-3", ok ? "border-success/40 bg-success/5" : "bg-card/60")}>
                  <div className="flex flex-wrap items-center gap-2">
                    <FolderSync className={cn("size-4", ok ? "text-success" : "text-primary")} />
                    <span className="font-medium">{f.label}</span>
                    <span className="ml-auto text-xs">
                      {ok ? (
                        <span className="text-success">Switched{f.completion < 100 ? ` · syncing ${Math.floor(f.completion)}%` : ""}</span>
                      ) : f.state === "offline" ? (
                        <span className="text-muted-foreground">Device offline</span>
                      ) : (
                        <span className="flex items-center gap-1 text-primary">
                          <Loader2 className="size-3 animate-spin" /> Waiting for {m.name}
                        </span>
                      )}
                    </span>
                  </div>
                  {!ok && (
                    <ol className="mt-2.5 space-y-2 pl-6 text-xs text-muted-foreground">
                      <li className="flex gap-2">
                        <FolderMinus className="size-3.5 shrink-0 text-foreground" />
                        <span>
                          Open the old folder <b className="text-foreground">{oldLabel(f)}</b>, note its folder path, then choose <b className="text-foreground">Remove</b>. Your files stay on the device.
                        </span>
                      </li>
                      <li className="flex gap-2">
                        <FolderPlus className="size-3.5 shrink-0 text-foreground" />
                        <span>
                          Accept <b className="text-foreground">{f.label}</b> and set its folder path to that <b className="text-foreground">same path</b>.
                        </span>
                      </li>
                    </ol>
                  )}
                </div>
              );
            })}
          </div>
          {c.gui_url && !allAccepted && (
            <Button variant="outline" asChild>
              <a href={c.gui_url} target="_blank" rel="noreferrer">
                <ExternalLink /> Open {m.name}'s Syncthing
              </a>
            </Button>
          )}
        </div>
      )}

      <LiveStatus waiting>
        {allAccepted
          ? `All folders switched. SaveHub is finishing up once ${m.name} is fully in sync…`
          : `${accepted} of ${c.folders.length} folder${c.folders.length === 1 ? "" : "s"} switched. This page moves on by itself.`}
      </LiveStatus>
    </div>
  );
}
