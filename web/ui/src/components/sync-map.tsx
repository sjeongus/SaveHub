import { Link } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { ArrowLeftRight, Ban, Info, Layers3, Save } from "lucide-react";
import { api, type CompatApp } from "@/lib/api";
import { SystemIcon, systemColors } from "@/components/icons/systems";
import { Skeleton } from "@/components/ui/skeleton";

function Ext({ ext }: { ext?: string }) {
  return ext ? <span className="font-mono text-[11px] text-muted-foreground">{ext}</span> : null;
}

/** This device's apps for a system. */
function HereChip({ a }: { a: CompatApp }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-lg border border-primary/40 bg-primary/10 px-2 py-0.5 text-xs">
      <span className="font-medium">{a.app}</span>
      <Ext ext={a.ext} />
    </span>
  );
}

/** One other device with all of its apps for a system. */
function DeviceChip({ device, apps }: { device: string; apps: CompatApp[] }) {
  return (
    <span className="inline-flex flex-wrap items-center gap-x-1.5 rounded-lg border bg-muted/40 px-2 py-0.5 text-xs">
      <span className="text-muted-foreground">{device}</span>
      {apps.map((a, i) => (
        <span key={i} className="inline-flex items-center gap-1">
          <span className="text-muted-foreground/60">·</span>
          <span className="font-medium">{a.app}</span>
          <Ext ext={a.ext} />
        </span>
      ))}
    </span>
  );
}

function byDevice(xs: CompatApp[]) {
  const m = new Map<string, CompatApp[]>();
  for (const a of xs) m.set(a.device || "", [...(m.get(a.device || "") ?? []), a]);
  return [...m.entries()];
}

/**
 * Explains, per system, what this device exchanges with the others.
 * onlySyncing hides systems the device doesn't sync (the device page);
 * setup shows everything because nothing is picked yet.
 */
export function SyncMap({ device, onlySyncing = false }: { device: string; onlySyncing?: boolean }) {
  const { data, isLoading } = useQuery({ queryKey: ["compat", device], queryFn: () => api.compat(device) });
  if (isLoading || !data) return <Skeleton className="h-40" />;
  if (data.systems.length === 0)
    return <div className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">No apps yet, so nothing syncs. Pick the apps this device uses first.</div>;
  const shown = onlySyncing ? data.systems.filter((s) => s.syncing) : data.systems;
  const hidden = data.systems.length - shown.length;
  return (
    <div className="@container space-y-3">
      <div className="flex gap-2 rounded-xl border bg-muted/20 p-3 text-xs text-muted-foreground">
        <Info className="mt-0.5 size-4 shrink-0 text-primary" />
        <span>
          <b className="text-foreground">Game saves</b> move between every app and device that plays the system. <b className="text-foreground">Save states</b> only move between copies of the same
          emulator, because other emulators can't load them. A state from a newer emulator version never goes to an older one.
        </span>
      </div>
      {shown.length === 0 && (
        <div className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">
          This device doesn't sync any systems yet.{" "}
          <Link to={`/devices/${encodeURIComponent(device)}`} className="text-primary hover:underline">
            Pick some under Systems &amp; games
          </Link>
          .
        </div>
      )}
      <div className="grid grid-cols-1 items-start gap-3 @3xl:grid-cols-2 @[110rem]:grid-cols-3">
        {shown.map((s) => {
          const elsewhere = byDevice(s.saves_elsewhere);
          return (
            <div key={s.id} className="rounded-2xl border bg-card/50 p-4">
              <div className="mb-3 flex items-center gap-2.5">
                <span className="grid size-7 place-items-center rounded-lg text-white" style={{ background: systemColors[s.id] || "#6366f1" }}>
                  <SystemIcon id={s.id} className="size-4" />
                </span>
                <div className="font-medium">{s.name || s.id.toUpperCase()}</div>
              </div>
              <div className="space-y-2.5 text-sm">
                <div className="flex gap-2.5">
                  <Save className="mt-1 size-4 shrink-0 text-success" />
                  <div className="min-w-0 flex-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {s.saves_here.map((a, i) => (
                        <HereChip key={i} a={a} />
                      ))}
                      {elsewhere.length > 0 ? (
                        <>
                          <ArrowLeftRight className="size-3.5 text-muted-foreground" />
                          {elsewhere.map(([dev, apps]) => (
                            <DeviceChip key={dev} device={dev} apps={apps} />
                          ))}
                        </>
                      ) : (
                        <span className="text-xs text-muted-foreground">Backed up; no other device syncs this system yet</span>
                      )}
                    </div>
                    {s.notes.map((n, i) => (
                      <div key={i} className="text-xs text-muted-foreground">
                        {n}
                      </div>
                    ))}
                  </div>
                </div>
                {s.states.map((st) => (
                  <div key={st.app} className="flex gap-2.5">
                    <Layers3 className="mt-0.5 size-4 shrink-0 text-primary" />
                    <div className="min-w-0 flex-1 text-xs leading-5">
                      <b className="text-sm">{st.app}</b> <span className="text-muted-foreground">states</span>{" "}
                      {st.shared_with.length > 0 ? <>↔ {st.shared_with.join(", ")}</> : <span className="text-muted-foreground">stay on this device</span>}
                      {st.not_with.length > 0 && (
                        <span className="ml-2 inline-flex items-center gap-1 text-muted-foreground">
                          <Ban className="size-3" /> not with {st.not_with.map((a) => `${a.device} (${a.app})`).join(", ")}
                        </span>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          );
        })}
      </div>
      {hidden > 0 && (
        <div className="text-xs text-muted-foreground">
          {hidden} system{hidden === 1 ? "" : "s"} this device could play {hidden === 1 ? "isn't" : "aren't"} synced, so {hidden === 1 ? "it's" : "they're"} not shown.
        </div>
      )}
    </div>
  );
}
