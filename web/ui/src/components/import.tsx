import { useState } from "react";
import { Link } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { FileQuestion, FolderSearch, Inbox, Loader2 } from "lucide-react";
import { api, type ImportAsk } from "@/lib/api";
import { SystemTile } from "@/components/icons/systems";
import { LiveStatus } from "@/components/wizard";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";

const useImport = (device: string) => useQuery({ queryKey: ["import", device], queryFn: () => api.deviceImport(device), refetchInterval: 4000 });
const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

/** Shows the first Direct Sync arriving, so setup doesn't end before any save has moved. */
export function FirstSync({ device, slot }: { device: string; slot: boolean }) {
  const { data } = useImport(device);
  if (!data) return null;
  if (data.received > 0) return <LiveStatus done>{plural(data.received, "save file")} received.</LiveStatus>;
  return (
    <div className="space-y-2">
      <LiveStatus waiting>Waiting for the first saves…</LiveStatus>
      <div className="text-sm text-muted-foreground">
        {slot ? (
          "slot sends its saves by itself while SaveHub is turned on."
        ) : (
          <>
            In the app, open <b>Folders</b>, grant access to your save folder, then tap <b>Sync now</b>. If your app keeps saves and save states in different places, choose <b>Use separate folders for saves and states</b> there.
          </>
        )}{" "}
        No saves on this device yet? Just continue.
      </div>
    </div>
  );
}

/** What SaveHub needs to know about the saves a device sent. */
export function ImportQuestions({ device }: { device: string }) {
  const { data } = useImport(device);
  if (data?.choosing && data.received > 0)
    return (
      <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-primary/40 bg-primary/10 p-4 text-sm">
        <Inbox className="size-5 shrink-0 text-primary" />
        <div className="min-w-0 flex-1 basis-48">
          <div className="font-medium">{plural(data.received, "save file")} waiting</div>
          <div className="text-xs text-muted-foreground">Choose which systems to sync, and SaveHub adds their games to your library.</div>
        </div>
        <Button size="sm" asChild>
          <Link to={`/devices/${encodeURIComponent(device)}/setup`}>Choose what to sync</Link>
        </Button>
      </div>
    );
  if (!data || (data.asks.length === 0 && data.unknown_folders.length === 0)) return null;
  return (
    <div className="space-y-3">
      {data.asks.map((a) => (
        <Ask key={a.folder + a.systems.join()} device={device} ask={a} />
      ))}
      {data.unknown_folders.length > 0 && (
        <div className="flex flex-wrap items-start gap-3 rounded-2xl border border-warning/40 bg-warning/10 p-4 text-sm">
          <FolderSearch className="mt-0.5 size-4 shrink-0 text-warning" />
          <div className="min-w-0 flex-1 basis-48">
            <div className="font-medium">Saves in folders SaveHub doesn't recognise</div>
            <div className="break-words text-xs text-muted-foreground">{data.unknown_folders.map((f) => `${f.folder} (${plural(f.files, "file")})`).join(", ")}. They don't sync until you say what the folder is for.</div>
          </div>
          <Button size="sm" variant="outline" asChild>
            <Link to={`/devices/${encodeURIComponent(device)}?tab=apps`}>Apps &amp; folders</Link>
          </Button>
        </div>
      )}
    </div>
  );
}

function Ask({ device, ask }: { device: string; ask: ImportAsk }) {
  const qc = useQueryClient();
  const names = useQuery({ queryKey: ["device", device], queryFn: () => api.device(device) }).data?.systems;
  const [pick, setPick] = useState<Record<string, string>>({});
  const save = useMutation({
    mutationFn: () => api.createGames(ask.stems.filter((s) => pick[s]).map((s) => ({ stem: s, system_id: pick[s] }))),
    onSuccess: (r) => {
      toast.success(`${plural(r.added, "game")} added. Syncing starts in a moment.`);
      setTimeout(() => qc.invalidateQueries({ queryKey: ["import", device] }), 1000);
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const chosen = ask.stems.filter((s) => pick[s]).length;
  const options = ask.systems.map((s) => ({ value: s, label: names?.find((x) => x.id === s)?.display_name || s.toUpperCase() }));
  const setAll = (sys: string) => setPick(Object.fromEntries(ask.stems.map((s) => [s, sys])));
  return (
    <div className="space-y-3 rounded-2xl border border-warning/40 bg-card/70 p-4 text-sm">
      <div className="flex items-start gap-3">
        <FileQuestion className="mt-0.5 size-4 shrink-0 text-warning" />
        <div className="min-w-0 flex-1">
          <div className="font-medium">Which system {ask.stems.length === 1 ? "is this game" : "are these games"} for?</div>
          <div className="text-xs text-muted-foreground">
            The folder “{ask.folder}” holds saves of several systems, and the file names don't say which. {ask.stems.length === 1 ? "It starts" : "They start"} syncing once you choose.
          </div>
        </div>
      </div>
      {ask.stems.length > 1 && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted-foreground">Set all to</span>
          {options.length <= 4 ? (
            options.map((o) => (
              <Button key={o.value} size="sm" variant="outline" onClick={() => setAll(o.value)}>
                <SystemTile id={o.value} size={18} className="rounded" /> {o.label}
              </Button>
            ))
          ) : (
            <Select placeholder="Choose…" options={options} onValueChange={setAll} />
          )}
        </div>
      )}
      <div className="max-h-96 divide-y overflow-y-auto rounded-xl border">
        {ask.stems.map((s) => (
          <div key={s} className="flex flex-wrap items-center gap-2 px-3 py-2">
            <div className="min-w-0 flex-1 basis-48 break-words">{s}</div>
            <Select placeholder="Choose…" value={pick[s] ?? ""} options={options} onValueChange={(v) => setPick({ ...pick, [s]: v })} />
          </div>
        ))}
      </div>
      <Button size="sm" disabled={chosen === 0 || save.isPending} onClick={() => save.mutate()}>
        {save.isPending && <Loader2 className="animate-spin" />} Add {plural(chosen, "game")}
      </Button>
    </div>
  );
}
