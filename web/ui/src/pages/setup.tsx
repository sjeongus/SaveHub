import { useState } from "react";
import { Link } from "react-router";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowRightLeft, ArrowUpCircle, CheckCircle2, Globe, Circle, EyeOff, FolderSearch, Loader2, ScanSearch, Sparkles, Wand2, FileQuestion, Users } from "lucide-react";
import { api, type AdoptReport, type DiscoverReport } from "@/lib/api";
import { useHubAddress } from "@/lib/address";
import { CopyText } from "@/components/wizard";
import { UpdateCard, useCanUpdate } from "@/components/update";
import { cn, timeAgo } from "@/lib/utils";
import { PageHeader } from "@/components/layout";
import { SystemTile } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { Select } from "@/components/ui/select";

function Step({ n, title, done, active, children }: { n: number; title: string; done?: boolean; active?: boolean; children: React.ReactNode }) {
  return (
    <div className="relative flex gap-4">
      <div className="flex flex-col items-center">
        <div className={cn("grid size-8 place-items-center rounded-full border text-sm font-semibold transition", done ? "border-success bg-success text-black/80" : active ? "border-primary bg-primary text-primary-foreground" : "bg-muted text-muted-foreground")}>
          {done ? <CheckCircle2 className="size-4" /> : n}
        </div>
        <div className="mt-1 w-px flex-1 bg-border" />
      </div>
      <div className="min-w-0 flex-1 pb-8">
        <div className="mb-2 font-semibold">{title}</div>
        {children}
      </div>
    </div>
  );
}

export function AdoptPreview({ r }: { r: AdoptReport }) {
  return (
    <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} className="space-y-3">
      <div className="overflow-hidden rounded-xl border">
        <table className="w-full text-sm">
          <thead className="bg-muted/50 text-xs text-muted-foreground">
            <tr>
              <th className="px-3 py-2 text-left font-medium">Syncthing folder</th>
              <th className="px-3 py-2 text-left font-medium">Shared with</th>
              <th className="px-3 py-2 text-right font-medium">Saves</th>
              <th className="px-3 py-2 text-right font-medium">States</th>
              <th className="px-3 py-2 text-right font-medium" />
            </tr>
          </thead>
          <tbody>
            {r.folders.map((f) => (
              <tr key={f.id} className="border-t">
                <td className="px-3 py-2">
                  <div className="font-medium">{f.label || f.id}</div>
                  <div className="font-mono text-[11px] text-muted-foreground">{f.syncthing_path}</div>
                </td>
                <td className="px-3 py-2 text-xs text-muted-foreground">{f.members.join(", ") || "—"}</td>
                <td className="px-3 py-2 text-right">{f.save_files}</td>
                <td className="px-3 py-2 text-right">{f.state_files}</td>
                <td className="px-3 py-2 text-right">
                  <Badge variant={f.status === "adopt" ? "success" : f.status === "already_registered" ? "secondary" : "outline"}>
                    {{ adopt: "Will adopt", already_registered: "Managed", not_visible: "Not mounted", no_saves: "No saves" }[f.status] || f.status}
                  </Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {r.groups.map((g) => (
        <div key={g.device_id} className="flex items-center gap-3 rounded-xl border bg-accent/30 p-3 text-sm">
          <Users className="size-4 text-primary" />
          <span className="font-medium">{g.display_name}</span>
          <span className="text-muted-foreground">{g.folders.map((f) => f.sub_path || "root").join(" + ")}</span>
        </div>
      ))}
      {r.notes.map((n, i) => (
        <div key={i} className="text-xs text-muted-foreground">
          {n}
        </div>
      ))}
    </motion.div>
  );
}

function DiscoveryResult({ r }: { r: DiscoverReport }) {
  return (
    <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="space-y-3">
      {r.devices.map((d) => (
        <div key={d.device} className="rounded-xl border p-3">
          <div className="mb-2 flex items-center gap-2 text-sm">
            <span className="font-medium">{d.device}</span>
            <Badge variant="secondary">{d.layout}</Badge>
          </div>
          <div className="flex flex-wrap gap-2">
            {d.systems.map((s) => (
              <span key={s} className="flex items-center gap-1.5 rounded-lg bg-muted/60 py-1 pl-1 pr-2 text-xs">
                <SystemTile id={s} size={22} className="rounded-md" />
                {s.toUpperCase()}
              </span>
            ))}
          </div>
        </div>
      ))}
      <div className="text-sm text-muted-foreground">
        {r.games.length} game{r.games.length === 1 ? "" : "s"} found{r.needs_system.length > 0 && `, ${r.needs_system.length} need a system (classify them below)`}.
      </div>
    </motion.div>
  );
}

function Unmatched() {
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["unmatched"], queryFn: api.unmatched, refetchInterval: 15000 });
  const games = useQuery({ queryKey: ["games"], queryFn: api.games });
  const create = useMutation({
    mutationFn: (v: { sys: string; stem: string }) => api.createGame(v.sys, v.stem),
    onSuccess: () => {
      toast.success("Game registered; rescanning");
      setTimeout(() => qc.invalidateQueries(), 800);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const link = useMutation({
    mutationFn: (v: { stem: string; game: string }) => (v.stem.startsWith("crc:") ? api.setCRC(v.game, v.stem) : api.alias(v.stem, v.game)),
    onSuccess: () => {
      toast.success("Linked; rescanning");
      setTimeout(() => qc.invalidateQueries(), 800);
    },
  });
  const rows = (data || []).filter((u) => u.reason === "unknown_game" || u.reason === "ambiguous_system");
  const seen = new Set<string>();
  const unique = rows.filter((u) => {
    const k = (u.system_id || "") + "|" + u.stem;
    if (seen.has(k)) return false;
    seen.add(k);
    return true;
  });
  if (unique.length === 0) return <div className="text-sm text-muted-foreground">Every save maps to a known game.</div>;
  return (
    <div className="space-y-2">
      <AnimatePresence>
        {unique.map((u) => {
          const cands = (u.system_id || "").split(",").filter(Boolean);
          return (
            <motion.div key={u.device_id + u.rel_path} layout initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0, height: 0 }} className="flex flex-wrap items-center gap-3 rounded-xl border p-3">
              <FileQuestion className="size-4 text-warning" />
              <div className="min-w-0 flex-1 basis-48">
                <div className="truncate font-medium">{u.stem}</div>
                <div className="truncate font-mono text-[11px] text-muted-foreground">
                  {u.device_id}: {u.rel_path}
                </div>
              </div>
              {cands.map((s) => (
                <Button key={s} size="sm" variant="outline" onClick={() => create.mutate({ sys: s, stem: u.stem || "" })}>
                  <SystemTile id={s} size={18} className="rounded" /> It's {s.toUpperCase()}
                </Button>
              ))}
              <Select
                placeholder="Same game as…"
                onValueChange={(g) => link.mutate({ stem: u.stem || "", game: g })}
                options={(games.data || []).filter((g) => cands.length === 0 || cands.includes(g.system_id)).map((g) => ({ value: g.id, label: g.canonical_stem }))}
              />
            </motion.div>
          );
        })}
      </AnimatePresence>
    </div>
  );
}

function HubAddressCard() {
  const { url, local, others, info } = useHubAddress();
  const [port, setPort] = useState<string>("");
  const change = useMutation({
    mutationFn: (p: number) => api.setPort(p),
    onSuccess: (r) => {
      toast.success(`SaveHub is restarting on port ${r.port}…`);
      const next = `${window.location.protocol}//${window.location.hostname}:${r.port}${window.location.pathname}`;
      setTimeout(() => (window.location.href = next), 4000);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const p = Number(port);
  return (
    <div className="space-y-3 text-sm">
      <div className="text-muted-foreground">Other devices, like the SaveHub app on a handheld, reach SaveHub at:</div>
      <CopyText text={url} />
      {others.length > 0 && <div className="text-xs text-muted-foreground">Also: {others.join(", ")}</div>}
      {local && !info?.urls.length && <div className="text-xs text-warning">This PC doesn't seem to be on a local network.</div>}
      {info?.desktop ? (
        <div className="space-y-1.5 pt-2">
          <div className="text-xs text-muted-foreground">Port. Change it if another program already uses {info.port}; SaveHub restarts on the new one.</div>
          <div className="flex gap-2">
            <input
              value={port}
              onChange={(e) => setPort(e.target.value.replace(/[^0-9]/g, ""))}
              placeholder={String(info.port)}
              className="h-9 w-28 rounded-lg border bg-background/60 px-3 font-mono text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
            />
            <Button variant="outline" size="sm" className="h-9" disabled={!p || p === info.port || change.isPending} onClick={() => change.mutate(p)}>
              {change.isPending ? <Loader2 className="animate-spin" /> : null} Change port
            </Button>
          </div>
        </div>
      ) : (
        info && <div className="text-xs text-muted-foreground">To use a different port, change the ports mapping in docker-compose.yml.</div>
      )}
    </div>
  );
}

function IgnoredDevices() {
  const qc = useQueryClient();
  const { data } = useQuery({ queryKey: ["overview"], queryFn: api.overview });
  const restore = useMutation({
    mutationFn: (id: string) => api.setPeerIgnored(id, false),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["overview"] });
      toast.success("Device restored", { description: "It shows up under Devices again." });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const list = data?.ignored_peers ?? [];
  if (list.length === 0) return <div className="text-sm text-muted-foreground">No ignored devices. Use the hide button on a Syncthing device you never want synced.</div>;
  return (
    <div className="space-y-2">
      {list.map((p) => (
        <div key={p.id} className="flex items-center justify-between gap-3 rounded-lg border bg-muted/30 px-3 py-2">
          <div className="min-w-0">
            <div className="truncate text-sm font-medium">{p.name || p.id.slice(0, 7)}</div>
            <div className="text-xs text-muted-foreground">Ignored {timeAgo(p.ignored_at)}</div>
          </div>
          <Button variant="outline" size="sm" disabled={restore.isPending} onClick={() => restore.mutate(p.id)}>
            Stop ignoring
          </Button>
        </div>
      ))}
    </div>
  );
}

function Moves() {
  const { data } = useQuery({ queryKey: ["splits"], queryFn: api.splits, refetchInterval: 5000 });
  if (!data || data.length === 0) return <div className="text-sm text-muted-foreground">No devices are being moved. Open a shared group and use “Move a device out”.</div>;
  return (
    <div className="space-y-2">
      {data.map((j) => (
        <div key={j.id} className="rounded-xl border p-3">
          <div className="flex items-center gap-2 text-sm">
            <ArrowRightLeft className="size-4 text-primary" />
            <span className="font-medium">{j.new_device_id}</span>
            <span className="text-muted-foreground">from {j.group_device_id}</span>
            <Badge className="ml-auto" variant={j.status === "done" ? "success" : "warning"}>
              {j.status === "done" ? "Done" : "Waiting for the device"}
            </Badge>
          </div>
          {j.status !== "done" && <Progress className="mt-3" />}
          <div className="mt-2 text-xs text-muted-foreground">
            {j.message} · {timeAgo(j.updated_at)}
          </div>
        </div>
      ))}
    </div>
  );
}

export function SetupPage() {
  const qc = useQueryClient();
  const [adoptPreview, setAdoptPreview] = useState<AdoptReport | null>(null);
  const [disc, setDisc] = useState<DiscoverReport | null>(null);
  const preview = useMutation({ mutationFn: () => api.adopt(false), onSuccess: setAdoptPreview, onError: (e: Error) => toast.error(e.message) });
  const adopt = useMutation({
    mutationFn: () => api.adopt(true),
    onSuccess: (r) => {
      setAdoptPreview(r);
      qc.invalidateQueries();
      toast.success("Adopted. Your devices keep syncing exactly as before.");
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const discover = useMutation({
    mutationFn: (apply: boolean) => api.discover(apply),
    onSuccess: (r) => {
      setDisc(r);
      if (r.applied) {
        qc.invalidateQueries();
        toast.success("Layouts registered");
      }
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const canUpdate = useCanUpdate();
  const adoptable = adoptPreview?.folders.filter((f) => f.status === "adopt").length ?? 0;
  return (
    <>
      <PageHeader title="Advanced setup" subtitle="Manual tools. For a guided setup, use the setup guide." actions={<Button asChild variant="outline"><Link to="/welcome">Open setup guide</Link></Button>} />
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1.4fr_1fr]">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Sparkles className="size-5 text-primary" /> Adopt your existing setup
            </CardTitle>
            <CardDescription>Read-only: nothing changes in Syncthing or on any device.</CardDescription>
          </CardHeader>
          <CardContent>
            <Step n={1} title="Look at Syncthing" done={!!adoptPreview} active={!adoptPreview}>
              <Button onClick={() => preview.mutate()} disabled={preview.isPending}>
                {preview.isPending ? <Loader2 className="animate-spin" /> : <FolderSearch />} Find save folders
              </Button>
              {preview.isPending && <Progress className="mt-3" />}
            </Step>
            <Step n={2} title="Review" done={adoptPreview?.applied} active={!!adoptPreview && !adoptPreview.applied}>
              {adoptPreview ? <AdoptPreview r={adoptPreview} /> : <div className="text-sm text-muted-foreground">Folders and the devices sharing them appear here.</div>}
            </Step>
            <Step n={3} title="Adopt" done={adoptPreview?.applied}>
              <Button disabled={!adoptPreview || adoptable === 0 || adopt.isPending || adoptPreview.applied} onClick={() => adopt.mutate()}>
                {adopt.isPending ? <Loader2 className="animate-spin" /> : <Wand2 />} Adopt {adoptable || ""} folder{adoptable === 1 ? "" : "s"}
              </Button>
              {adopt.isPending && <Progress className="mt-3" />}
              {adoptPreview?.discovery && (
                <div className="mt-4">
                  <DiscoveryResult r={adoptPreview.discovery} />
                </div>
              )}
            </Step>
          </CardContent>
        </Card>
        <div className="space-y-6">
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <ScanSearch className="size-5 text-primary" /> Detect layouts
              </CardTitle>
              <CardDescription>Recognises RetroArch, OnionOS, muOS and Pokedaisy folders on every device and maps them to systems.</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="flex gap-2">
                <Button variant="outline" onClick={() => discover.mutate(false)} disabled={discover.isPending}>
                  Preview
                </Button>
                <Button onClick={() => discover.mutate(true)} disabled={discover.isPending}>
                  {discover.isPending ? <Loader2 className="animate-spin" /> : <Circle />} Apply
                </Button>
              </div>
              {discover.isPending && <Progress />}
              {disc && <DiscoveryResult r={disc} />}
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <ArrowRightLeft className="size-5 text-primary" /> Device moves
              </CardTitle>
              <CardDescription>Devices leaving a shared folder for their own.</CardDescription>
            </CardHeader>
            <CardContent>
              <Moves />
            </CardContent>
          </Card>
          {canUpdate && (
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <ArrowUpCircle className="size-5 text-primary" /> Updates
                </CardTitle>
                <CardDescription>Updates come from SaveHub's releases on GitHub. Your settings and saves stay as they are.</CardDescription>
              </CardHeader>
              <CardContent>
                <UpdateCard />
              </CardContent>
            </Card>
          )}
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Globe className="size-5 text-primary" /> SaveHub's address
              </CardTitle>
              <CardDescription>What to enter in the SaveHub app when pairing a device.</CardDescription>
            </CardHeader>
            <CardContent>
              <HubAddressCard />
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <EyeOff className="size-5 text-primary" /> Ignored devices
              </CardTitle>
              <CardDescription>Syncthing devices you chose never to sync. They stay hidden from Devices until you restore them.</CardDescription>
            </CardHeader>
            <CardContent>
              <IgnoredDevices />
            </CardContent>
          </Card>
        </div>
      </div>
      <Card className="mt-6">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <FileQuestion className="size-5 text-warning" /> Saves that need a game
          </CardTitle>
          <CardDescription>Tell SaveHub which system a save belongs to, or that it's the same game under another name.</CardDescription>
        </CardHeader>
        <CardContent>
          <Unmatched />
        </CardContent>
      </Card>
    </>
  );
}
