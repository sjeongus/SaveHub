import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ArrowUpCircle, CheckCircle2, Download, Loader2, RefreshCw, TriangleAlert, X } from "lucide-react";
import { api, type UpdateStatus } from "@/lib/api";
import { timeAgo } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Progress } from "@/components/ui/progress";

const KEY = ["update"];
const DISMISSED = "savehub-update-dismissed";
const busy = (s?: UpdateStatus) => s?.phase === "downloading" || s?.phase === "installing";
/** Closing Syncthing, installing and starting again takes well under this. */
const GIVE_UP_MS = 4 * 60_000;

const useUpdate = () => useQuery({ queryKey: KEY, queryFn: api.update, staleTime: 60_000, refetchInterval: (q) => (busy(q.state.data) ? 1000 : 30 * 60_000), retry: false });

function useInstall() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: api.installUpdate,
    onSuccess: (s) => qc.setQueryData(KEY, s),
    onError: (e: Error) => {
      toast.error(e.message);
      qc.invalidateQueries({ queryKey: KEY });
    },
  });
}

/** Banner for a new Windows version, and the progress of installing it.
 * Shown on every page; nothing on Docker, where SaveHub can't update itself. */
export function UpdateNotice() {
  const { data } = useUpdate();
  const install = useInstall();
  const [dismissed, setDismissed] = useState(() => localStorage.getItem(DISMISSED));
  if (!data?.supported) return null;
  return (
    <>
      <UpdateProgress status={data} onRetry={() => install.mutate()} />
      {data.available && !busy(data) && dismissed !== data.latest && (
        <div className="mb-6 flex flex-wrap items-center gap-3 rounded-2xl border border-primary/40 bg-primary/10 p-4 text-sm">
          <ArrowUpCircle className="size-5 shrink-0 text-primary" />
          <div className="min-w-0 flex-1 basis-48">
            <b>SaveHub {data.latest}</b> is available.{" "}
            <a href={data.notes_url} target="_blank" rel="noreferrer" className="text-primary underline-offset-4 hover:underline">
              What's new
            </a>
          </div>
          <div className="flex items-center gap-1">
            <Button size="sm" onClick={() => install.mutate()} disabled={install.isPending}>
              <Download /> Update now
            </Button>
            <Button
              size="sm"
              variant="ghost"
              title="Hide until the next version"
              onClick={() => {
                localStorage.setItem(DISMISSED, data.latest!);
                setDismissed(data.latest!);
              }}
            >
              <X />
            </Button>
          </div>
        </div>
      )}
    </>
  );
}

/** Follows an update to its end. SaveHub goes away while it installs, so this
 * waits for the new version to answer, then reloads the page to match it. */
function UpdateProgress({ status, onRetry }: { status: UpdateStatus; onRetry: () => void }) {
  const from = useRef<string | null>(null);
  const [open, setOpen] = useState(false);
  const [late, setLate] = useState(false);
  const running = busy(status);

  useEffect(() => {
    if (from.current && status.current !== from.current) window.location.reload();
  }, [status]);

  useEffect(() => {
    if (!running) return;
    from.current = status.current;
    setLate(false);
    setOpen(true);
    const t = setTimeout(() => setLate(true), GIVE_UP_MS);
    return () => clearTimeout(t);
    // the version only changes with a reload
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [running]);

  let problem = "";
  if (!running) problem = status.phase === "failed" ? status.error || "The update didn't work." : "The update didn't finish, so SaveHub started the version you had.";
  else if (late) problem = "SaveHub hasn't come back yet. Start it from the Start menu, then reload this page.";

  return (
    <Dialog open={open} onOpenChange={(v) => !v && problem && setOpen(false)}>
      <DialogContent className="max-w-md" hideClose={!problem}>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            {problem ? <TriangleAlert className="size-5 text-warning" /> : <Loader2 className="size-5 animate-spin text-primary" />}
            {problem ? "SaveHub wasn't updated" : `Updating to SaveHub ${status.latest}`}
          </DialogTitle>
          <DialogDescription className="break-words">
            {problem || (status.phase === "downloading" ? "Downloading from GitHub…" : "Installing. SaveHub closes for a moment, then this page reloads by itself. Your settings and saves stay as they are.")}
          </DialogDescription>
        </DialogHeader>
        {problem ? (
          <DialogFooter>
            <Button variant="ghost" onClick={() => setOpen(false)}>
              Close
            </Button>
            {!running && (
              <Button onClick={onRetry}>
                <RefreshCw /> Try again
              </Button>
            )}
          </DialogFooter>
        ) : (
          <Progress value={status.phase === "downloading" ? status.progress : undefined} />
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Version and update check for the Advanced setup page. */
export function UpdateCard() {
  const qc = useQueryClient();
  const { data } = useUpdate();
  const install = useInstall();
  const check = useMutation({
    mutationFn: api.checkUpdate,
    onSuccess: (s) => qc.setQueryData(KEY, s),
    onError: (e: Error) => toast.error(e.message),
  });
  if (!data) return null;
  return (
    <div className="space-y-3 text-sm">
      <div className="flex items-center gap-2">
        {data.available ? <ArrowUpCircle className="size-4 shrink-0 text-primary" /> : data.checked_at ? <CheckCircle2 className="size-4 shrink-0 text-success" /> : null}
        <span>
          SaveHub {data.current}
          {data.available ? ` is installed. ${data.latest} is available.` : data.checked_at ? " is up to date." : " is installed."}
        </span>
      </div>
      {data.check_error && <div className="break-words text-xs text-warning">{data.check_error}</div>}
      <div className="flex flex-wrap items-center gap-2">
        {data.available && (
          <Button onClick={() => install.mutate()} disabled={install.isPending || busy(data)}>
            <Download /> Update now
          </Button>
        )}
        <Button variant="outline" onClick={() => check.mutate()} disabled={check.isPending || busy(data)}>
          <RefreshCw className={check.isPending ? "animate-spin" : ""} /> Check for updates
        </Button>
        {!!data.checked_at && <span className="text-xs text-muted-foreground">Checked {timeAgo(data.checked_at)}</span>}
      </div>
    </div>
  );
}

export const useCanUpdate = () => useUpdate().data?.supported ?? false;
