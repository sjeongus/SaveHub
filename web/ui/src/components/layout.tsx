import { Component, type ReactNode } from "react";
import { NavLink, useLocation, useOutlet, Link } from "react-router";
import { motion } from "motion/react";
import { useQuery } from "@tanstack/react-query";
import { Activity, AlertTriangle, Cpu, Settings2, MonitorSmartphone, ChevronRight } from "lucide-react";
import { api } from "@/lib/api";
import { Logo } from "@/components/logo";
import { cn } from "@/lib/utils";
import { Tooltip } from "@/components/ui/tooltip";
import { ApplyBar } from "@/components/apply-bar";
import { UpdateNotice } from "@/components/update";

const nav = [
  { to: "/", label: "Devices", icon: MonitorSmartphone, end: true },
  { to: "/conflicts", label: "Conflicts", icon: AlertTriangle },
  { to: "/activity", label: "Activity", icon: Activity },
  { to: "/welcome", label: "Setup", icon: Settings2 },
];

function HealthDot({ ok, label, detail, compact }: { ok: boolean; label: string; detail: string; compact?: boolean }) {
  return (
    <Tooltip content={detail}>
      <span className="flex items-center gap-1.5 rounded-full border bg-card/60 px-2.5 py-1 text-xs text-muted-foreground">
        <span className="relative flex size-2">
          {ok && <span className="absolute inline-flex size-full animate-ping rounded-full bg-success opacity-60" />}
          <span className={cn("relative inline-flex size-2 rounded-full", ok ? "bg-success" : "bg-destructive")} />
        </span>
        <span className={cn(compact && "max-sm:sr-only")}>{label}</span>
      </span>
    </Tooltip>
  );
}

/** Catches render errors so a broken page shows a message instead of nothing. */
class PageBoundary extends Component<{ children: ReactNode; resetKey: string }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidUpdate(prev: { resetKey: string }) {
    if (prev.resetKey !== this.props.resetKey && this.state.error) this.setState({ error: null });
  }
  render() {
    if (this.state.error) {
      return (
        <div className="rounded-2xl border border-destructive/40 bg-destructive/10 p-6 text-sm">
          <div className="mb-1 font-semibold text-destructive">This page hit an error</div>
          <div className="mb-4 font-mono text-xs text-muted-foreground">{this.state.error.message}</div>
          <button className="rounded-lg bg-secondary px-3 py-1.5 text-xs" onClick={() => this.setState({ error: null })}>
            Try again
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}

export function Layout() {
  const location = useLocation();
  const outlet = useOutlet();
  const health = useQuery({ queryKey: ["health"], queryFn: api.health, refetchInterval: 15000 });
  const overview = useQuery({ queryKey: ["overview"], queryFn: api.overview, refetchInterval: 10000 });
  const conflicts = overview.data?.stats.open_conflicts ?? 0;

  return (
    <div className="app-backdrop min-h-dvh pb-[var(--bottom-nav)] pl-[env(safe-area-inset-left)] pr-[env(safe-area-inset-right)]">
      <header className="sticky top-0 z-40 border-b bg-background/70 backdrop-blur-xl">
        <div className="mx-auto flex h-14 max-w-7xl items-center gap-3 px-4 md:h-16 lg:gap-6 sm:px-6">
          <Link to="/" className="flex items-center gap-2.5">
            <Logo size={30} />
            <span className="text-[17px] font-semibold tracking-tight">SaveHub</span>
          </Link>
          <nav className="hidden items-center gap-1 md:flex">
            {nav.map((n) => (
              <NavLink key={n.to} to={n.to} end={n.end} className="relative">
                {({ isActive }) => (
                  <span className={cn("relative z-10 flex items-center gap-2 rounded-lg px-2.5 lg:px-3 py-1.5 text-sm transition-colors", isActive ? "text-foreground" : "text-muted-foreground hover:text-foreground")}>
                    {isActive && (
                      <motion.span layoutId="nav-pill" className="absolute inset-0 -z-10 rounded-lg bg-accent" transition={{ type: "spring", stiffness: 420, damping: 34 }} />
                    )}
                    <n.icon className="size-4" />
                    <span>{n.label}</span>
                    {n.to === "/conflicts" && conflicts > 0 && (
                      <span className="grid min-w-5 place-items-center rounded-full bg-destructive px-1.5 text-[10px] font-semibold text-white">{conflicts}</span>
                    )}
                  </span>
                )}
              </NavLink>
            ))}
          </nav>
          <div className="ml-auto flex items-center gap-2">
            {overview.data?.dry_run && <span className="rounded-full bg-warning/15 px-2.5 py-1 text-xs font-medium text-warning">Dry run</span>}
            <HealthDot ok={health.data?.sqlite === "ok"} compact={overview.data?.dry_run} label="Vault" detail={`SQLite: ${health.data?.sqlite ?? "…"}`} />
            <HealthDot ok={health.data?.syncthing === "ok"} compact={overview.data?.dry_run} label="Syncthing" detail={`Syncthing: ${health.data?.syncthing ?? "…"}`} />
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-7xl px-4 py-6 sm:px-6 sm:py-8">
        <UpdateNotice />
        <motion.div
          key={location.pathname}
          initial={{ opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.18, ease: "easeOut" }}
        >
          <PageBoundary resetKey={location.pathname}>{outlet}</PageBoundary>
        </motion.div>
      </main>
      <footer className="mx-auto flex max-w-7xl items-center gap-2 px-4 pb-8 text-xs sm:px-6 text-muted-foreground">
        <Cpu className="size-3.5 shrink-0" /> Every revision is kept in history. Nothing is ever overwritten without a snapshot.
      </footer>
      <ApplyBar />
      <nav className="fixed inset-x-0 bottom-0 z-40 grid grid-cols-4 border-t bg-background/90 pb-[env(safe-area-inset-bottom)] backdrop-blur-xl md:hidden">
        {nav.map((n) => (
          <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => cn("flex h-14 flex-col items-center justify-center gap-1 text-[11px] font-medium", isActive ? "text-primary" : "text-muted-foreground")}>
            <span className="relative">
              <n.icon className="size-5" />
              {n.to === "/conflicts" && conflicts > 0 && (
                <span className="absolute -right-3 -top-1.5 grid min-w-4 place-items-center rounded-full bg-destructive px-1 text-[10px] font-semibold leading-4 text-white">{conflicts}</span>
              )}
            </span>
            {n.label}
          </NavLink>
        ))}
      </nav>
    </div>
  );
}

export function Crumbs({ items }: { items: { label: string; to?: string }[] }) {
  return (
    <div className="mb-4 flex flex-wrap items-center gap-1 text-sm text-muted-foreground">
      {items.map((c, i) => (
        <span key={i} className="flex items-center gap-1">
          {i > 0 && <ChevronRight className="size-3.5 opacity-60" />}
          {c.to ? (
            <Link to={c.to} className="transition hover:text-foreground">
              {c.label}
            </Link>
          ) : (
            <span className="text-foreground">{c.label}</span>
          )}
        </span>
      ))}
    </div>
  );
}

export function PageHeader({ title, subtitle, icon, actions }: { title: React.ReactNode; subtitle?: React.ReactNode; icon?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-center gap-4 sm:mb-8 sm:gap-5">
      {icon}
      <div className="min-w-0 flex-1 sm:basis-72">
        <h1 className="break-words text-2xl font-semibold tracking-tight sm:truncate sm:text-3xl">{title}</h1>
        {subtitle && <div className="mt-1 text-sm text-muted-foreground">{subtitle}</div>}
      </div>
      {actions && <div className="flex w-full flex-wrap items-center gap-2 max-sm:[&>*]:grow sm:w-auto">{actions}</div>}
    </div>
  );
}

export function EmptyState({ icon, title, children }: { icon: React.ReactNode; title: string; children?: React.ReactNode }) {
  return (
    <motion.div initial={{ opacity: 0, scale: 0.98 }} animate={{ opacity: 1, scale: 1 }} className="flex flex-col items-center gap-3 rounded-2xl border border-dashed bg-card/40 px-6 py-16 text-center">
      <div className="grid size-14 place-items-center rounded-2xl bg-accent text-accent-foreground">{icon}</div>
      <div className="text-lg font-medium">{title}</div>
      <div className="max-w-md text-sm text-muted-foreground">{children}</div>
    </motion.div>
  );
}
