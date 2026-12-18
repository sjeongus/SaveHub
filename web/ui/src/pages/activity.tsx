import { Link } from "react-router";
import { motion } from "motion/react";
import { useQuery } from "@tanstack/react-query";
import { Inbox } from "lucide-react";
import { api } from "@/lib/api";
import { stagger } from "@/lib/motion";
import { fmtSize, timeAgo, fullTime } from "@/lib/utils";
import { EmptyState, PageHeader } from "@/components/layout";
import { SystemTile } from "@/components/icons/systems";
import { Skeleton } from "@/components/ui/skeleton";

export function ActivityPage() {
  const { data, isLoading } = useQuery({ queryKey: ["activity"], queryFn: api.activity, refetchInterval: 10000 });
  return (
    <>
      <PageHeader title="Activity" subtitle="The newest saves SaveHub has received and kept." />
      {isLoading ? (
        <Skeleton className="h-96" />
      ) : !data || data.length === 0 ? (
        <EmptyState icon={<Inbox className="size-7" />} title="Nothing yet">
          Saves show up here as devices sync them.
        </EmptyState>
      ) : (
        <motion.ul variants={stagger.container} initial="hidden" animate="show" className="space-y-2">
          {data.map((a) => (
            <motion.li key={a.revision.sha256 + a.revision.game_id + a.revision.core_name + a.revision.slot} variants={stagger.item}>
              <Link to={`/games/${encodeURIComponent(a.revision.game_id)}`} className="flex items-center gap-4 rounded-xl border bg-card/60 p-3 transition hover:border-primary/40">
                <SystemTile id={a.system_id} size={40} />
                {a.revision.thumb_url && <img src={a.revision.thumb_url} className="h-10 rounded-md [image-rendering:pixelated]" alt="" />}
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium">{a.game}</div>
                  <div className="truncate text-xs text-muted-foreground">
                    {a.label} · from {a.device || "hub"} · {fmtSize(a.revision.byte_size)}
                  </div>
                </div>
                <div className="text-right text-xs text-muted-foreground" title={fullTime(a.revision.ingested_at)}>
                  {timeAgo(a.revision.ingested_at)}
                </div>
              </Link>
            </motion.li>
          ))}
        </motion.ul>
      )}
    </>
  );
}
