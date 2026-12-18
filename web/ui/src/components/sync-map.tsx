import { useQuery } from "@tanstack/react-query";
import { ArrowLeftRight, Ban, Save, Layers3, Info } from "lucide-react";
import { api, type CompatApp } from "@/lib/api";
import { SystemIcon, systemColors } from "@/components/icons/systems";
import { Skeleton } from "@/components/ui/skeleton";

function AppChip({ a, here }: { a: CompatApp; here?: boolean }) {
  return (
    <span className={"inline-flex items-center gap-1.5 rounded-lg border px-2 py-0.5 text-xs " + (here ? "border-primary/40 bg-primary/10" : "bg-muted/40")}>
      {a.device && <span className="text-muted-foreground">{a.device} ·</span>}
      <span className="font-medium">{a.app}</span>
      {a.ext && <span className="font-mono text-[11px] text-muted-foreground">{a.ext}</span>}
    </span>
  );
}

/** Explains, per system, what this device exchanges with the others. */
export function SyncMap({ device }: { device: string }) {
  const { data, isLoading } = useQuery({ queryKey: ["compat", device], queryFn: () => api.compat(device) });
  if (isLoading || !data) return <Skeleton className="h-40" />;
  if (data.systems.length === 0)
    return <div className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">No apps yet, so nothing syncs. Pick the apps this device uses first.</div>;
  return (
    <div className="space-y-3">
      <div className="flex gap-2 rounded-xl border bg-muted/20 p-3 text-xs text-muted-foreground">
        <Info className="mt-0.5 size-4 shrink-0 text-primary" />
        <span>
          <b className="text-foreground">Game saves</b> move between every app and device that plays the system. <b className="text-foreground">Save states</b> only move between copies of the same
          emulator, because other emulators can't load them. A state from a newer emulator version never goes to an older one.
        </span>
      </div>
      {data.systems.map((s) => (
        <div key={s.id} className="rounded-2xl border bg-card/50 p-4">
          <div className="mb-3 flex items-center gap-2.5">
            <span className="grid size-8 place-items-center rounded-lg text-white" style={{ background: systemColors[s.id] || "#6366f1" }}>
              <SystemIcon id={s.id} className="size-4.5" />
            </span>
            <div className="font-medium">{s.name || s.id.toUpperCase()}</div>
          </div>
          <div className="space-y-3 text-sm">
            <div className="flex gap-3">
              <Save className="mt-0.5 size-4 shrink-0 text-success" />
              <div className="min-w-0 flex-1 space-y-1.5">
                <div>
                  Game saves {s.saves_elsewhere.length > 0 ? "sync with" : "are backed up; no other device plays this system yet"}
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  {s.saves_here.map((a, i) => (
                    <AppChip key={i} a={a} here />
                  ))}
                  {s.saves_elsewhere.length > 0 && <ArrowLeftRight className="size-3.5 text-muted-foreground" />}
                  {s.saves_elsewhere.map((a, i) => (
                    <AppChip key={i} a={a} />
                  ))}
                </div>
                {s.notes.map((n, i) => (
                  <div key={i} className="text-xs text-muted-foreground">
                    {n}
                  </div>
                ))}
              </div>
            </div>
            {s.states.map((st) => (
              <div key={st.app} className="flex gap-3">
                <Layers3 className="mt-0.5 size-4 shrink-0 text-primary" />
                <div className="min-w-0 flex-1 space-y-1">
                  <div>
                    <b>{st.app}</b> states{" "}
                    {st.shared_with.length > 0 ? (
                      <>sync with {st.shared_with.join(", ")}</>
                    ) : (
                      <span className="text-muted-foreground">stay on this device (no other device uses {st.app})</span>
                    )}
                  </div>
                  {st.not_with.length > 0 && (
                    <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                      <Ban className="size-3.5" /> Not with:
                      {st.not_with.map((a, i) => (
                        <AppChip key={i} a={a} />
                      ))}
                      <span>(different emulator)</span>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
