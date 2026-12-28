import { useEffect, useMemo, useRef, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { AppWindow, FolderOpen, Loader2, Plus, Smartphone, Sparkles, Trash2, Undo2, Save, Info, Wand2, X } from "lucide-react";
import { api, type DeviceApps, type LayoutDef, type Profile, type ProfileCore } from "@/lib/api";
import { companionOS } from "@/lib/guides";
import { cn } from "@/lib/utils";
import { SystemIcon, systemColors } from "@/components/icons/systems";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Select } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip } from "@/components/ui/tooltip";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";

const clone = <T,>(v: T): T => JSON.parse(JSON.stringify(v));
const normalizeProfiles = (ps: Profile[]) =>
  ps.map((p) => {
    const copy = { ...p };
    delete copy.id;
    return copy;
  });
const join = (...p: string[]) => p.filter(Boolean).join("/");

function previewPaths(l: LayoutDef | undefined, p: Profile, c: ProfileCore) {
  if (!l) return { save: "", state: "" };
  const saveDir = join(p.base, l.saves, c.dir);
  const stateDir = c.states_with_saves ? saveDir : join(p.base, l.states, c.dir);
  const ext = c.ext || ".srm";
  return {
    save: `${saveDir}/<game>${ext}`,
    state: p.layout === "pokedaisy" ? `${join(p.base, l.states)}/<ROM CRC32>/ss<N>` : `${stateDir}/<game>.state<N>`,
  };
}

function Input({ className, ...p }: React.ComponentProps<"input">) {
  return <input {...p} className={cn("h-8 rounded-lg border bg-background/60 px-2.5 text-xs outline-none transition focus-visible:ring-2 focus-visible:ring-ring/50", className)} />;
}

function SystemChips({ value, onChange, systems }: { value: string[]; onChange: (v: string[]) => void; systems: DeviceApps["systems"] }) {
  const others = systems.filter((s) => !value.includes(s.id));
  return (
    <div className="order-last flex w-full flex-wrap items-center gap-1.5 sm:order-none sm:w-auto">
      {value.map((id) => (
        <span key={id} className="group flex items-center gap-0.5 rounded-lg py-0.5 pl-0.5 pr-0.5 text-[11px] font-medium text-white" style={{ background: systemColors[id] || "#6366f1" }}>
          <span className="grid size-5 place-items-center">
            <SystemIcon id={id} className="size-3.5" />
          </span>
          {id.toUpperCase()}
          <button className="p-1 opacity-60 transition hover:opacity-100" onClick={() => onChange(value.filter((x) => x !== id))} title="Remove">
            <X className="size-3" />
          </button>
        </span>
      ))}
      <Select
        className="h-6 rounded-md px-2 text-[11px]"
        placeholder="+ system"
        value=""
        onValueChange={(v) => v && onChange([...value, v])}
        options={others.map((s) => ({ value: s.id, label: `${s.id.toUpperCase()} · ${s.display_name}` }))}
      />
    </div>
  );
}

function CoreRow({
  p,
  c,
  layout,
  data,
  onChange,
  onRemove,
}: {
  p: Profile;
  c: ProfileCore;
  layout?: LayoutDef;
  data: DeviceApps;
  onChange: (c: ProfileCore) => void;
  onRemove?: () => void;
}) {
  const [adv, setAdv] = useState(!!c.companions);
  const paths = previewPaths(layout, p, c);
  const listId = `cores-${p.layout}`;
  return (
    <motion.div layout initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, height: 0 }} className="rounded-xl border bg-background/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        {!layout?.flat && (
          <>
            <FolderOpen className="size-4 shrink-0 text-muted-foreground" />
            <Input
              list={listId}
              value={c.dir}
              placeholder="Core folder, e.g. Gambatte"
              className="min-w-0 flex-1 sm:w-44 sm:flex-none"
              onChange={(e) => {
                const dir = e.target.value;
                const known = data.catalog.find((k) => k.dir.toLowerCase() === dir.toLowerCase());
                onChange(known ? { ...c, dir: known.dir, core: known.core, systems: known.systems, companions: known.companions || "" } : { ...c, dir });
              }}
            />
            <datalist id={listId}>
              {data.catalog.map((k) => (
                <option key={k.dir} value={k.dir}>
                  {k.systems.join(", ")}
                </option>
              ))}
            </datalist>
          </>
        )}
        <SystemChips value={c.systems} systems={data.systems} onChange={(systems) => onChange({ ...c, systems })} />
        <div className="ml-auto flex items-center gap-2">
          <Select
            className="w-20"
            value={c.ext || ".srm"}
            onValueChange={(ext) => onChange({ ...c, ext })}
            options={[".srm", ".sav", ".mcr", ".dsv", ".eep", ".fla", ".sra"].map((e) => ({ value: e, label: e }))}
          />
          {onRemove && (
            <Button variant="ghost" size="icon" onClick={onRemove} title="Remove folder">
              <Trash2 />
            </Button>
          )}
        </div>
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 break-all font-mono text-[11px] text-muted-foreground">
        <span>saves → {paths.save}</span>
        <span>states → {paths.state}</span>
      </div>
      <div className="mt-2 flex flex-wrap items-center gap-4 text-xs">
        {p.layout !== "pokedaisy" && (
          <label className="flex items-center gap-2">
            <Switch checked={c.states_with_saves} onCheckedChange={(v) => onChange({ ...c, states_with_saves: v })} />
            States are kept next to saves
          </label>
        )}
        <button className="text-muted-foreground underline-offset-4 hover:text-foreground hover:underline" onClick={() => setAdv(!adv)}>
          {adv ? "Hide" : "Show"} advanced
        </button>
      </div>
      <AnimatePresence>
        {adv && (
          <motion.div initial={{ height: 0, opacity: 0 }} animate={{ height: "auto", opacity: 1 }} exit={{ height: 0, opacity: 0 }} className="overflow-hidden">
            <div className="mt-3 grid gap-2 sm:grid-cols-[auto_1fr] sm:items-center">
              <span className="text-xs text-muted-foreground">Core id</span>
              <Input value={c.core} onChange={(e) => onChange({ ...c, core: e.target.value })} />
              <Tooltip content="Extra files that belong to the save, e.g. rtc={stem}.rtc for Game Boy clocks or mcr1={stem}.1.mcr for extra PS1 memory cards">
                <span className="flex items-center gap-1 text-xs text-muted-foreground">
                  Companion files <Info className="size-3" />
                </span>
              </Tooltip>
              <Input value={c.companions} placeholder="rtc={stem}.rtc; mcr1={stem}.1.mcr" onChange={(e) => onChange({ ...c, companions: e.target.value })} />
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </motion.div>
  );
}

function ProfileCard({
  p,
  data,
  onChange,
  onRemove,
}: {
  p: Profile;
  data: DeviceApps;
  onChange: (p: Profile) => void;
  onRemove: () => void;
}) {
  const layout = data.layouts.find((l) => l.id === p.layout);
  const baseOptions = useMemo(() => {
    const s = new Set<string>([""]);
    for (const f of data.folders || []) {
      const parts = f.sub_path.split("/");
      for (let i = 1; i < parts.length; i++) s.add(parts.slice(0, i).join("/"));
    }
    return [...s];
  }, [data.folders]);
  const usedDirs = new Set(p.cores.map((c) => c.dir.toLowerCase()));
  const addable = data.catalog.filter((k) => !usedDirs.has(k.dir.toLowerCase()));
  // Same rule as the server: an app is covered when its saves and states
  // folders lie inside the device's registered Syncthing folders.
  const coveredAt = (base: string) => {
    const dirs = layout
      ? [join(base, layout.saves), join(base, layout.states)].filter(Boolean)
      : [base];
    const folders = data.folders || [];
    return (
      folders.length > 0 &&
      dirs.every((dir) => folders.some((f) => f.sub_path === "" || dir === f.sub_path || dir.startsWith(f.sub_path + "/")))
    );
  };
  const needsFolder = !!p.base && !coveredAt(p.base);
  const rootWouldWork = needsFolder && coveredAt("");
  return (
    <motion.div layout initial={{ opacity: 0, y: 10 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, scale: 0.97 }} className="rounded-2xl border bg-card/70 p-4 sm:p-5">
      <div className="flex flex-wrap items-center gap-3">
        <div className="grid size-10 shrink-0 place-items-center rounded-xl bg-gradient-to-br from-primary/30 to-cyan-500/20 text-primary">
          <AppWindow className="size-5" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2 font-semibold">
            {layout?.name || p.layout}
            {layout && !layout.available && <Badge variant="warning">Not usually on this OS</Badge>}
          </div>
          <div className="text-xs text-muted-foreground">{layout?.description}</div>
        </div>
        <label className="order-last flex w-full items-center gap-2 text-xs text-muted-foreground sm:order-none sm:w-auto">
          Subfolder
          <Input list={`bases-${p.layout}`} value={p.base} placeholder="(device root)" className="min-w-0 flex-1 sm:w-48 sm:flex-none" onChange={(e) => onChange({ ...p, base: e.target.value.replace(/^\/+|\/+$/g, "") })} />
          <datalist id={`bases-${p.layout}`}>
            {baseOptions.map((b) => (
              <option key={b} value={b} />
            ))}
          </datalist>
        </label>
        <Button variant="ghost" size="icon" onClick={onRemove} title="Remove app">
          <Trash2 />
        </Button>
      </div>
      {rootWouldWork && (
        <div className="mt-3 flex flex-wrap items-center gap-2 rounded-lg border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          <Info className="size-3.5" />
          This device's {layout?.saves}/ and {layout?.states}/ folders are already at the device root, so “{p.base}” would create a second,
          empty Syncthing folder.
          <Button size="sm" variant="outline" className="ml-auto h-7" onClick={() => onChange({ ...p, base: "" })}>
            Use device root
          </Button>
        </div>
      )}
      {needsFolder && !rootWouldWork && (
        <div className="mt-3 inline-flex items-center gap-1.5 rounded-lg bg-primary/10 px-2.5 py-1 text-[11px] text-primary">
          <FolderOpen className="size-3.5" /> New folder &ldquo;{p.base}/&rdquo; — SaveHub will create its Syncthing folder on Apply (accept in the companion app)
        </div>
      )}
      <div className="mt-4 space-y-2">
        <AnimatePresence initial={false}>
          {p.cores.map((c, i) => (
            <CoreRow
              key={i}
              p={p}
              c={c}
              layout={layout}
              data={data}
              onChange={(nc) => onChange({ ...p, cores: p.cores.map((x, j) => (j === i ? nc : x)) })}
              onRemove={layout?.flat ? undefined : () => onChange({ ...p, cores: p.cores.filter((_, j) => j !== i) })}
            />
          ))}
        </AnimatePresence>
      </div>
      {!layout?.flat && (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" className="mt-3">
              <Plus /> Add core folder
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent className="max-h-80 overflow-y-auto">
            <DropdownMenuItem onSelect={() => onChange({ ...p, cores: [...p.cores, { dir: "", core: "", systems: [], ext: ".srm", companions: "", states_with_saves: false }] })}>
              <FolderOpen /> Custom folder…
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            {addable.map((k) => (
              <DropdownMenuItem
                key={k.dir}
                onSelect={() => onChange({ ...p, cores: [...p.cores, { dir: k.dir, core: k.core, systems: k.systems, ext: ".srm", companions: k.companions || "", states_with_saves: false }] })}
              >
                <span className="flex-1">{k.dir}</span>
                <span className="text-[11px] text-muted-foreground">{k.systems.join(", ")}</span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </motion.div>
  );
}

function newProfile(l: LayoutDef, existing: Profile[]): Profile {
  // One app may use the device root; every other app gets its own folder so their saves never mix.
  const base = existing.some((p) => p.base === "") ? l.id : "";
  if (l.id === "pokedaisy") return { layout: l.id, base, cores: [{ dir: "", core: "pokedaisy", systems: ["gba", "gb", "gbc"], ext: ".sav", companions: "", states_with_saves: false }] };
  if (l.flat) return { layout: l.id, base: "", cores: [{ dir: "", core: "retroarch", systems: ["gba"], ext: ".srm", companions: "", states_with_saves: false }] };
  return { layout: l.id, base: "", cores: [] };
}

export function AppsEditor({ device }: { device: string }) {
  const qc = useQueryClient();
  const { data, isLoading } = useQuery({ queryKey: ["apps", device], queryFn: () => api.apps(device) });
  const [draft, setDraft] = useState<Profile[] | null>(null);
  const syncedBaselineRef = useRef<string | null>(null);
  const baseline = data ? (data.staged_profiles ?? data.profiles) : null;
  const baselineNorm = baseline ? JSON.stringify(normalizeProfiles(baseline)) : null;

  useEffect(() => {
    setDraft(null);
    syncedBaselineRef.current = null;
  }, [device]);

  useEffect(() => {
    if (!baseline || baselineNorm === null) return;
    const wasClean = draft === null || JSON.stringify(normalizeProfiles(draft)) === syncedBaselineRef.current;
    if (wasClean && syncedBaselineRef.current !== baselineNorm) {
      setDraft(clone(baseline));
      syncedBaselineRef.current = baselineNorm;
    }
  }, [baseline, baselineNorm, draft]);

  const dirty = !!baselineNorm && !!draft && JSON.stringify(normalizeProfiles(draft)) !== baselineNorm;
  const save = useMutation({
    mutationFn: () => api.saveApps(device, { profiles: draft!, stage: true }),
    onSuccess: async () => {
      toast("Apps staged. Press Apply changes to use them.");
      syncedBaselineRef.current = null;
      setDraft(null);
      await qc.invalidateQueries({ queryKey: ["apps", device] });
      qc.invalidateQueries({ queryKey: ["device", device] });
      qc.invalidateQueries({ queryKey: ["system", device] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      qc.invalidateQueries({ queryKey: ["pending"] });
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const setOS = useMutation({
    mutationFn: (os: string) => api.saveApps(device, { os }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["apps", device] });
      qc.invalidateQueries({ queryKey: ["device", device] });
      toast.success("Operating system saved");
    },
  });
  if (isLoading || !data || !draft) return <Skeleton className="h-72" />;
  const available = data.layouts.filter((l) => l.available);
  const unavailable = data.layouts.filter((l) => !l.available);
  const osName = data.oses.find((o) => o.id === data.os)?.name || "Unknown";
  const companionLayouts = (data.companion?.installed_apps || [])
    .filter((id) => !draft.some((p) => p.layout === id))
    .map((id) => data.layouts.find((l) => l.id === id))
    .filter((l): l is LayoutDef => !!l);
  return (
    <div className="space-y-5 pb-24">
      <div className="flex flex-wrap items-center gap-3 rounded-2xl border bg-card/60 p-4">
        <div className="min-w-0 flex-1 basis-48">
          <div className="flex flex-wrap items-center gap-2 text-sm font-medium">
            Operating system
            {data.companion?.paired && (
              <Badge variant="secondary" className="gap-1 font-normal">
                <Smartphone className="size-3 text-primary" />
                Reported by companion · {[data.companion.model, companionOS(data.companion.os_version)].filter(Boolean).join(" (") + (data.companion.model && data.companion.os_version ? ")" : "")}
              </Badge>
            )}
          </div>
          <div className="text-xs text-muted-foreground">
            Decides which apps SaveHub offers. {data.os_guessed && data.os && "Guessed from the device name."} Syncthing doesn't report it, so set it if it's wrong.
          </div>
        </div>
        <Select
          className="w-full sm:w-44"
          value={data.os || "unknown"}
          onValueChange={(v) => setOS.mutate(v === "unknown" ? "" : v)}
          options={[{ value: "unknown", label: "Unknown (show all)" }, ...data.oses.map((o) => ({ value: o.id, label: o.name }))]}
        />
      </div>

      {companionLayouts.length > 0 && (
        <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} className="flex flex-wrap items-center gap-3 rounded-2xl border border-primary/40 bg-primary/10 p-4 text-sm">
          <Smartphone className="size-5 shrink-0 text-primary" />
          <div className="min-w-0 flex-1 basis-48">
            Detected on this handheld: <b>{companionLayouts.map((l) => l.name).join(", ")}</b>. Add it to configure where its saves live.
          </div>
          <div className="flex flex-wrap gap-2">
            {companionLayouts.map((l) => (
              <Button key={l.id} size="sm" variant="secondary" onClick={() => setDraft([...draft, newProfile(l, draft)])}>
                <Plus /> Add {l.name}
              </Button>
            ))}
          </div>
        </motion.div>
      )}

      {(data.folders || []).length > 0 && (
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>Synced folders:</span>
          {(data.folders || []).map((f) => (
            <span key={f.syncthing_folder_id} className="rounded-md border bg-muted/50 px-2 py-0.5 font-mono text-[11px] text-foreground">
              {f.sub_path || "(root)"}
            </span>
          ))}
        </div>
      )}

      {data.staged_profiles && (
        <div className="flex items-center gap-2 rounded-xl border border-warning/40 bg-warning/10 px-4 py-2.5 text-sm text-warning">
          <Info className="size-4 shrink-0" />
          <span>
            These app settings are staged. They take effect when you press <b>Apply changes</b>.
          </span>
        </div>
      )}
      {data.suggestion.length > 0 && JSON.stringify(data.suggestion.map((p) => p.layout + p.base)) !== JSON.stringify(draft.map((p) => p.layout + p.base)) && (
        <motion.div initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} className="flex flex-wrap items-center gap-3 rounded-2xl border border-primary/40 bg-primary/10 p-4 text-sm">
          <Sparkles className="size-5 text-primary" />
          <div className="min-w-0 flex-1 basis-48">
            SaveHub found {data.suggestion.map((p) => data.layouts.find((l) => l.id === p.layout)?.name || p.layout).join(" + ")} in this device's folders.
            <span className="text-muted-foreground"> Review before saving; nothing changes until you do.</span>
          </div>
          <Button size="sm" onClick={() => setDraft(clone(data.suggestion))}>
            <Wand2 /> Use suggestion
          </Button>
        </motion.div>
      )}

      {draft.length === 0 && (
        <div className="rounded-2xl border border-dashed p-8 text-center text-sm text-muted-foreground">
          No apps yet. Add the apps this device uses to play: SaveHub reads and writes saves only where you say.
        </div>
      )}

      <AnimatePresence initial={false}>
        {draft.map((p, i) => (
          <ProfileCard key={i} p={p} data={data} onChange={(np) => setDraft(draft.map((x, j) => (j === i ? np : x)))} onRemove={() => setDraft(draft.filter((_, j) => j !== i))} />
        ))}
      </AnimatePresence>

      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline">
            <Plus /> Add app
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuLabel>Available on {osName}</DropdownMenuLabel>
          {available.map((l) => (
            <DropdownMenuItem key={l.id} onSelect={() => setDraft([...draft, newProfile(l, draft)])}>
              <AppWindow /> {l.name}
            </DropdownMenuItem>
          ))}
          {unavailable.length > 0 && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>Not available on {osName}</DropdownMenuLabel>
              {unavailable.map((l) => (
                <DropdownMenuItem key={l.id} disabled className="opacity-50">
                  <AppWindow /> {l.name}
                </DropdownMenuItem>
              ))}
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      {data.manual_adapters.length > 0 && (
        <div className="rounded-xl border bg-muted/30 p-3 text-xs text-muted-foreground">
          {data.manual_adapters.length} folder mapping(s) were added from the command line and are kept as they are.
        </div>
      )}

      <AnimatePresence>
        {dirty && (
          <motion.div
            initial={{ y: 80, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            exit={{ y: 80, opacity: 0 }}
            transition={{ type: "spring", stiffness: 380, damping: 32 }}
            className="fixed inset-x-0 bottom-[calc(var(--bottom-nav)+8rem)] z-40 mx-auto md:bottom-24 flex w-[min(640px,calc(100%-2rem))] items-center gap-3 rounded-2xl border bg-popover/95 p-3 pl-5 shadow-2xl backdrop-blur"
          >
            <span className="text-sm">Edited this device's apps</span>
            <Button
              variant="ghost"
              size="sm"
              className="ml-auto"
              onClick={() => {
                setDraft(clone(baseline!));
                syncedBaselineRef.current = baselineNorm;
              }}
            >
              <Undo2 /> Discard
            </Button>
            <Button size="sm" onClick={() => save.mutate()} disabled={save.isPending}>
              {save.isPending ? <Loader2 className="animate-spin" /> : <Save />} Stage
            </Button>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
