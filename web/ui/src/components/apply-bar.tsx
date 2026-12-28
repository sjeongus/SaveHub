import { useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ChevronUp, Loader2, Send, Trash2, X } from "lucide-react";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";

/** Floating bar for staged configuration changes: nothing reaches devices
 * until "Apply changes" is pressed. */
export function ApplyBar() {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const { data } = useQuery({ queryKey: ["pending"], queryFn: api.pending, refetchInterval: 8000 });
  const refresh = () => qc.invalidateQueries();
  const apply = useMutation({
    mutationFn: api.applyPending,
    onSuccess: (r) => {
      toast.success(`Applied ${r.applied} change${r.applied === 1 ? "" : "s"}. Devices are being updated.`);
      setOpen(false);
      refresh();
    },
    onError: (e: Error) => toast.error(e.message),
  });
  const discard = useMutation({
    mutationFn: (id?: number) => api.discardPending(id),
    onSuccess: () => refresh(),
  });
  const n = data?.length ?? 0;
  return (
    <>
      {/* keeps the end of the page reachable behind the floating bar */}
      {n > 0 && <div className="h-28 md:h-16" />}
      <AnimatePresence>
        {n > 0 && (
          <motion.div
            initial={{ y: 90, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            exit={{ y: 90, opacity: 0 }}
            transition={{ type: "spring", stiffness: 360, damping: 30 }}
            className="fixed inset-x-0 bottom-[calc(var(--bottom-nav)+0.75rem)] z-50 md:bottom-5 mx-auto w-[min(720px,calc(100%-2rem))] overflow-hidden rounded-2xl border border-primary/40 bg-popover/95 shadow-2xl shadow-primary/10 backdrop-blur"
          >
            <AnimatePresence initial={false}>
              {open && (
                <motion.ul initial={{ height: 0 }} animate={{ height: "auto" }} exit={{ height: 0 }} className="max-h-72 overflow-y-auto border-b">
                  {data!.map((p) => (
                    <li key={p.id} className="flex items-center gap-3 px-5 py-2 text-sm">
                      <span className="size-1.5 shrink-0 rounded-full bg-warning" />
                      <span className="min-w-0 flex-1 truncate">
                        <span className="text-muted-foreground">{p.device_name || p.device_id} · </span>
                        {p.description}
                      </span>
                      <button className="rounded-md p-1 text-muted-foreground transition hover:bg-accent hover:text-foreground" title="Undo this change" onClick={() => discard.mutate(p.id)}>
                        <X className="size-3.5" />
                      </button>
                    </li>
                  ))}
                </motion.ul>
              )}
            </AnimatePresence>
            {apply.isPending && <Progress className="rounded-none" />}
            <div className="flex flex-wrap items-center gap-2 p-3 sm:pl-5">
              <button className="flex w-full items-center gap-2 text-sm sm:w-auto" onClick={() => setOpen(!open)}>
                <span className="grid min-w-6 place-items-center rounded-full bg-warning px-1.5 text-xs font-semibold text-black/80">{n}</span>
                change{n === 1 ? "" : "s"} waiting to be applied
                <ChevronUp className={cn("size-4 text-muted-foreground transition max-sm:ml-auto", open && "rotate-180")} />
              </button>
              <Button variant="ghost" size="sm" className="grow sm:ml-auto sm:grow-0" onClick={() => discard.mutate(undefined)} disabled={apply.isPending}>
                <Trash2 /> Discard all
              </Button>
              <Button size="sm" className="grow sm:grow-0" onClick={() => apply.mutate()} disabled={apply.isPending}>
                {apply.isPending ? <Loader2 className="animate-spin" /> : <Send />} Apply changes
              </Button>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </>
  );
}
