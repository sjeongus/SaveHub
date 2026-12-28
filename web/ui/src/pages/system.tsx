import { Link, useParams } from "react-router";
import { motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { AlertTriangle, Clock, History, Layers3, RotateCcw, Save, Smartphone } from "lucide-react";
import { api, type GameRow } from "@/lib/api";
import { itemEnter } from "@/lib/motion";
import { cn, timeAgo } from "@/lib/utils";
import { Crumbs, EmptyState, PageHeader } from "@/components/layout";
import { SystemTile, SystemIcon, systemColors } from "@/components/icons/systems";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/segmented";

function Cover({ g }: { g: GameRow }) {
  if (g.cover_url) return <img src={g.cover_url} alt="" className="size-14 shrink-0 rounded-xl object-cover shadow" />;
  const c = systemColors[g.system_id] || "#6366f1";
  return (
    <div className="grid size-14 shrink-0 place-items-center rounded-xl text-white/90" style={{ background: `linear-gradient(135deg, ${c}55, ${c}22)` }}>
      <SystemIcon id={g.system_id} className="size-7" style={{ color: c }} />
    </div>
  );
}

function GameCard({ device, g, apps, mode, systemApp, index }: { device: string; g: GameRow; apps: { id: string; name: string; default: boolean }[]; mode: string; systemApp: string; index: number }) {
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: (b: { battery: boolean; states: boolean; prefer?: string; reset?: boolean }) =>
      api.subscribe({
        device_id: device,
        game_id: g.id,
        sync_battery: b.battery,
        sync_states: b.states,
        mode: b.reset ? "" : b.battery || b.states ? "include" : "exclude",
        prefer_core: b.prefer ?? g.policy.prefer_core,
      }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["system", device] });
      qc.invalidateQueries({ queryKey: ["device", device] });
      qc.invalidateQueries({ queryKey: ["pending"] });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  return (
    <motion.div {...itemEnter(index)} layout className="group relative rounded-2xl border bg-card/70 p-4 transition hover:border-primary/40 hover:shadow-lg">
      {g.override && (
        <Tooltip content="Follow the system setting again">
          <button
            className="absolute right-3 top-3 z-10 grid size-7 place-items-center rounded-lg text-muted-foreground transition hover:bg-accent hover:text-foreground"
            onClick={() => m.mutate({ battery: false, states: false, reset: true })}
          >
            <RotateCcw className="size-3.5" />
          </button>
        </Tooltip>
      )}
      <Link to={`/games/${encodeURIComponent(g.id)}`} className="flex items-center gap-3">
        <Cover g={g} />
        <div className="min-w-0 flex-1">
          <div className="truncate font-semibold">{g.canonical_stem}</div>
          <div className="mt-1 flex flex-wrap items-center gap-1.5">
            {g.on_device ? (
              <Badge variant="success">
                <Smartphone /> On device
              </Badge>
            ) : (
              <Badge variant="outline">Not on device</Badge>
            )}
            {g.override ? (
              g.policy.battery || g.policy.states ? (
                <Badge variant="default">Picked</Badge>
              ) : (
                <Badge variant="warning">Turned off here</Badge>
              )
            ) : g.policy.battery || g.policy.states ? (
              <Badge variant="secondary">Via whole system</Badge>
            ) : null}
            {g.pending && <Badge variant="warning">Not applied</Badge>}
            {g.has_conflict && (
              <Badge variant="destructive">
                <AlertTriangle /> Conflict
              </Badge>
            )}
            {g.states > 0 && (
              <Badge variant="secondary">
                <Layers3 /> {g.states}
              </Badge>
            )}
          </div>
        </div>
      </Link>
      <div className="mt-3 flex items-center gap-3 text-xs text-muted-foreground">
        <span className="flex items-center gap-1">
          <Clock className="size-3.5" /> {timeAgo(g.last_saved)}
        </span>
        <span className="flex items-center gap-1">
          <History className="size-3.5" /> {g.revisions} revision{g.revisions === 1 ? "" : "s"}
        </span>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2 border-t pt-3">
        <Tooltip content={mode === "all" ? "Turn off to leave this game out of the whole-system sync" : "Turn on to sync this game's saves to this device"}>
          <label className="flex items-center gap-2 text-xs">
            <Save className="size-3.5 text-muted-foreground" /> Saves
            <Switch checked={g.policy.battery} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: v, states: v ? g.policy.states : false })} />
          </label>
        </Tooltip>
        <label className="flex items-center gap-2 text-xs">
          <Layers3 className="size-3.5 text-muted-foreground" /> States
          <Switch checked={g.policy.states} disabled={m.isPending} onCheckedChange={(v) => m.mutate({ battery: g.policy.battery || v, states: v })} />
        </label>
        {apps.length > 1 && g.policy.battery && (
          <Select
            className="ml-auto max-w-[11rem]"
            value={g.policy.prefer_core || "auto"}
            onValueChange={(v) => m.mutate({ battery: g.policy.battery, states: g.policy.states, prefer: v === "auto" ? "" : v })}
            options={[{ value: "auto", label: `As system (${systemApp})` }, ...apps.map((a) => ({ value: a.id, label: `Play in ${a.name}` }))]}
          />
        )}
      </div>
    </motion.div>
  );
}

export function SystemPage() {
  const { id = "", sys = "" } = useParams();
  const qc = useQueryClient();
  const { data, isLoading } = useQuery({ queryKey: ["system", id, sys], queryFn: () => api.systemGames(id, sys) });
  const dev = useQuery({ queryKey: ["device", id], queryFn: () => api.device(id) });
  const card = dev.data?.systems.find((s) => s.id === sys);
  const apps = data?.apps || [];
  const sysMut = useMutation({
    mutationFn: (b: { battery: boolean; states: boolean; prefer?: string; clear?: boolean }) =>
      api.subscribe({ device_id: id, system_id: sys, sync_battery: b.battery, sync_states: b.states, mode: b.battery || b.states ? "include" : "", prefer_core: b.prefer ?? card?.policy.prefer_core, clear_games: b.clear }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["device", id] });
      qc.invalidateQueries({ queryKey: ["system", id] });
      qc.invalidateQueries({ queryKey: ["pending"] });
    },
  });
  return (
    <>
      <Crumbs items={[{ label: "Devices", to: "/" }, { label: dev.data?.device.display_name || id, to: `/devices/${encodeURIComponent(id)}` }, { label: data?.system.display_name || sys }]} />
      <PageHeader
        icon={<SystemTile id={sys} size={72} />}
        title={data?.system.display_name || sys}
        subtitle={`${data?.games.filter((g) => g.on_device).length ?? 0} of ${data?.games.length ?? 0} games on ${dev.data?.device.display_name || "this device"} · via ${apps.map((a) => a.name).join(", ") || "—"}`}
        actions={
          card && (
            <div className="flex w-full flex-wrap items-center gap-3 rounded-xl border bg-card/60 px-3 py-2 sm:w-auto">
              <Segmented
                className="w-full sm:w-72"
                value={card.mode}
                onChange={(m) =>
                  m === "all"
                    ? sysMut.mutate({ battery: true, states: card.policy.states || !card.rule_exists })
                    : m === "pick"
                      ? sysMut.mutate({ battery: false, states: false })
                      : sysMut.mutate({ battery: false, states: false, clear: true })
                }
                options={[
                  { value: "all", label: "All games" },
                  { value: "pick", label: "Pick games" },
                  { value: "off", label: "Off" },
                ]}
              />
              {card.mode === "all" && (
                <>
                  <label className="flex items-center gap-2 text-sm">
                    <Save className="size-4 text-muted-foreground" /> Saves
                    <Switch checked={card.policy.battery} onCheckedChange={(v) => sysMut.mutate({ battery: v, states: card.policy.states })} />
                  </label>
                  <label className="flex items-center gap-2 text-sm">
                    <Layers3 className="size-4 text-muted-foreground" /> States
                    <Switch checked={card.policy.states} onCheckedChange={(v) => sysMut.mutate({ battery: card.policy.battery, states: v })} />
                  </label>
                </>
              )}
              {apps.length > 1 && (
                <Select
                  className="w-full sm:w-auto"
                  value={card.policy.prefer_core || "auto"}
                  onValueChange={(v) => sysMut.mutate({ battery: card.policy.battery, states: card.policy.states, prefer: v === "auto" ? "" : v })}
                  options={[
                    { value: "auto", label: `New games → ${card.default_app} (default)` },
                    ...apps.filter((a) => a.name !== card.default_app).map((a) => ({ value: a.id, label: `New games → ${a.name}` })),
                  ]}
                />
              )}
            </div>
          )
        }
      />
      {card && (
        <div className="mb-5 rounded-xl border bg-accent/30 px-4 py-3 text-sm text-accent-foreground">
          {card.mode === "all" && `Every ${data?.system.display_name || sys} game syncs to this device. Turn a game off below to leave it out.`}
          {card.mode === "pick" && `Only the games you turn on below sync to this device (${card.picked} so far).`}
          {card.mode === "off" && `Nothing syncs. Choose “All games”, or “Pick games” and turn on the ones you want.`}
        </div>
      )}
      {isLoading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {[0, 1, 2, 3, 4, 5].map((i) => (
            <Skeleton key={i} className="h-40" />
          ))}
        </div>
      ) : data && data.games.length === 0 ? (
        <EmptyState icon={<SystemIcon id={sys} className="size-7" />} title="No games yet">
          Games appear here as soon as a device saves one, or after <Link to="/setup" className="text-primary">detecting layouts</Link>.
        </EmptyState>
      ) : (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {data?.games.map((g, i) => (
            <GameCard
              key={g.id}
              device={id}
              g={g}
              apps={apps}
              mode={card?.mode || "off"}
              systemApp={apps.find((a) => a.id === card?.policy.prefer_core)?.name || card?.default_app || "default"}
              index={i}
            />
          ))}
        </div>
      )}
      <div className="hidden">
        <Button />
      </div>
    </>
  );
}
