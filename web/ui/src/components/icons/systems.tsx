// Original line icons for emulated systems: simplified hardware silhouettes
// drawn for SaveHub (no trademarks or official logos). 24x24, currentColor.
import type { SVGProps } from "react";

type P = SVGProps<SVGSVGElement>;
const base = (p: P) => ({
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.6,
  strokeLinecap: "round" as const,
  strokeLinejoin: "round" as const,
  ...p,
});

const Dpad = ({ x, y }: { x: number; y: number }) => <path d={`M${x - 1.6} ${y}h3.2M${x} ${y - 1.6}v3.2`} />;

const icons: Record<string, (p: P) => React.ReactElement> = {
  // portrait handheld
  gb: (p) => (
    <svg {...base(p)}>
      <rect x="6" y="2.5" width="12" height="19" rx="2" />
      <rect x="8" y="5" width="8" height="6.5" rx="1" />
      <Dpad x={9.5} y={15.5} />
      <circle cx="15.5" cy="14.8" r=".9" fill="currentColor" />
      <circle cx="13.8" cy="16.4" r=".9" fill="currentColor" />
    </svg>
  ),
  gbc: (p) => (
    <svg {...base(p)}>
      <path d="M8 2.5h8a2 2 0 0 1 2 2v13a4 4 0 0 1-4 4h-6a2 2 0 0 1-2-2v-15a2 2 0 0 1 2-2z" />
      <rect x="8" y="5" width="8" height="6.5" rx="1.5" />
      <Dpad x={9.5} y={15.5} />
      <circle cx="15.3" cy="14.6" r=".9" fill="currentColor" />
      <circle cx="13.6" cy="16.2" r=".9" fill="currentColor" />
    </svg>
  ),
  // landscape handheld
  gba: (p) => (
    <svg {...base(p)}>
      <path d="M5 7h14a3 3 0 0 1 3 3v4a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3v-4a3 3 0 0 1 3-3z" />
      <rect x="8" y="8.8" width="8" height="6.4" rx="1" />
      <Dpad x={4.7} y={12} />
      <circle cx="19" cy="11.2" r=".85" fill="currentColor" />
      <circle cx="18" cy="13" r=".85" fill="currentColor" />
    </svg>
  ),
  // clamshell, two screens
  nds: (p) => (
    <svg {...base(p)}>
      <rect x="5" y="2" width="14" height="9" rx="1.5" />
      <rect x="8" y="3.8" width="8" height="5.4" rx=".6" />
      <rect x="4" y="12.5" width="16" height="9.5" rx="1.5" />
      <rect x="8" y="14.2" width="8" height="5.4" rx=".6" />
      <Dpad x={5.9} y={17} />
      <circle cx="18.2" cy="17" r=".7" fill="currentColor" />
    </svg>
  ),
  // flat rectangular pad
  nes: (p) => (
    <svg {...base(p)}>
      <rect x="2" y="7" width="20" height="10" rx="1.2" />
      <Dpad x={6} y={12} />
      <rect x="10" y="11.3" width="1.8" height="1.4" rx=".5" />
      <rect x="12.6" y="11.3" width="1.8" height="1.4" rx=".5" />
      <circle cx="17" cy="12.8" r="1" />
      <circle cx="19.4" cy="12.8" r="1" />
    </svg>
  ),
  fds: (p) => (
    <svg {...base(p)}>
      <rect x="4" y="3" width="16" height="18" rx="1.5" />
      <rect x="8" y="3" width="8" height="5.5" rx=".6" />
      <circle cx="12" cy="14.5" r="3.2" />
      <circle cx="12" cy="14.5" r=".8" fill="currentColor" />
    </svg>
  ),
  // rounded pad with diamond of buttons
  snes: (p) => (
    <svg {...base(p)}>
      <path d="M7 7h10a5 5 0 0 1 0 10H7A5 5 0 0 1 7 7z" />
      <Dpad x={7} y={12} />
      <circle cx="17" cy="10" r=".95" fill="currentColor" />
      <circle cx="19" cy="12" r=".95" fill="currentColor" />
      <circle cx="17" cy="14" r=".95" fill="currentColor" />
      <circle cx="15" cy="12" r=".95" fill="currentColor" />
    </svg>
  ),
  // three-prong controller
  n64: (p) => (
    <svg {...base(p)}>
      <path d="M4 8.5c0-1.4 1.2-2.5 2.7-2.5h10.6c1.5 0 2.7 1.1 2.7 2.5v2l-2 7.5a1.5 1.5 0 0 1-2.9 0L13.8 13h-3.6l-1.3 5a1.5 1.5 0 0 1-2.9 0L4 10.5z" />
      <Dpad x={7} y={9.5} />
      <circle cx="12" cy="10.5" r="1.2" />
      <circle cx="16.5" cy="9" r=".8" fill="currentColor" />
      <circle cx="17.5" cy="10.8" r=".8" fill="currentColor" />
    </svg>
  ),
  gc: (p) => (
    <svg {...base(p)}>
      <path d="M6 7h12a4 4 0 0 1 3.5 6l-1.5 3a2.5 2.5 0 0 1-4.2.2L14 14h-4l-1.8 2.2A2.5 2.5 0 0 1 4 16l-1.5-3A4 4 0 0 1 6 7z" />
      <circle cx="7.5" cy="11" r="1.5" />
      <circle cx="16.5" cy="10.5" r="1.3" fill="currentColor" />
      <circle cx="13.6" cy="12.3" r=".9" />
    </svg>
  ),
  // disc + pad grips
  ps1: (p) => (
    <svg {...base(p)}>
      <path d="M6.5 8h11a3.5 3.5 0 0 1 3.4 4.3l-1 4.2a2 2 0 0 1-3.6.7L15 15H9l-1.3 2.2a2 2 0 0 1-3.6-.7l-1-4.2A3.5 3.5 0 0 1 6.5 8z" />
      <Dpad x={7.5} y={11.5} />
      <circle cx="16.5" cy="10.3" r=".75" fill="currentColor" />
      <circle cx="18" cy="11.6" r=".75" fill="currentColor" />
      <circle cx="16.5" cy="12.9" r=".75" fill="currentColor" />
      <circle cx="15" cy="11.6" r=".75" fill="currentColor" />
    </svg>
  ),
  ps2: (p) => (
    <svg {...base(p)}>
      <path d="M6.5 8h11a3.5 3.5 0 0 1 3.4 4.3l-1 4.2a2 2 0 0 1-3.6.7L15 15H9l-1.3 2.2a2 2 0 0 1-3.6-.7l-1-4.2A3.5 3.5 0 0 1 6.5 8z" />
      <circle cx="9.6" cy="13.3" r="1.2" />
      <circle cx="14.4" cy="13.3" r="1.2" />
      <Dpad x={7} y={10.7} />
      <circle cx="17" cy="10.7" r=".8" fill="currentColor" />
    </svg>
  ),
  // wide handheld
  psp: (p) => (
    <svg {...base(p)}>
      <path d="M6 7.5h12a4.5 4.5 0 0 1 0 9H6a4.5 4.5 0 0 1 0-9z" />
      <rect x="7.5" y="9" width="9" height="6" rx=".8" />
      <Dpad x={4.4} y={11.2} />
      <circle cx="19.6" cy="11.2" r=".75" fill="currentColor" />
      <circle cx="4.4" cy="14.6" r=".6" fill="currentColor" />
    </svg>
  ),
  // three-button pad
  genesis: (p) => (
    <svg {...base(p)}>
      <path d="M6 8.5h12c2.2 0 4 1.6 4 3.5s-1.8 3.5-4 3.5c-1 0-1.7-.4-2.3-1h-7.4c-.6.6-1.3 1-2.3 1-2.2 0-4-1.6-4-3.5S3.8 8.5 6 8.5z" />
      <Dpad x={6} y={12} />
      <circle cx="14.6" cy="12.8" r=".9" fill="currentColor" />
      <circle cx="16.7" cy="12" r=".9" fill="currentColor" />
      <circle cx="18.8" cy="11.2" r=".9" fill="currentColor" />
    </svg>
  ),
  segacd: (p) => (
    <svg {...base(p)}>
      <circle cx="12" cy="12" r="8.5" />
      <circle cx="12" cy="12" r="2.4" />
      <path d="M12 3.5a8.5 8.5 0 0 1 6 2.5" />
    </svg>
  ),
  "32x": (p) => (
    <svg {...base(p)}>
      <path d="M7 4h10l3 5v8a3 3 0 0 1-3 3H7a3 3 0 0 1-3-3V9z" />
      <path d="M8.5 13l2-3 1.5 3 1.5-3 2 3" />
    </svg>
  ),
  sms: (p) => (
    <svg {...base(p)}>
      <rect x="3" y="8" width="18" height="8" rx="1" />
      <Dpad x={6.5} y={12} />
      <circle cx="16" cy="12" r="1.1" fill="currentColor" />
      <circle cx="18.8" cy="12" r="1.1" fill="currentColor" />
    </svg>
  ),
  gg: (p) => (
    <svg {...base(p)}>
      <path d="M2.5 9.5a3 3 0 0 1 3-3h13a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3h-13a3 3 0 0 1-3-3z" />
      <rect x="8" y="8.3" width="8" height="7.4" rx="1.2" />
      <Dpad x={5} y={12} />
      <circle cx="18.6" cy="11.3" r=".85" fill="currentColor" />
      <circle cx="19.4" cy="13.2" r=".85" fill="currentColor" />
    </svg>
  ),
  saturn: (p) => (
    <svg {...base(p)}>
      <path d="M7 8h10a4.5 4.5 0 0 1 0 9h-1.5l-1.5-1.5h-4L8.5 17H7a4.5 4.5 0 0 1 0-9z" />
      <Dpad x={7} y={12.5} />
      <circle cx="15.5" cy="13.4" r=".8" fill="currentColor" />
      <circle cx="17.4" cy="12.6" r=".8" fill="currentColor" />
      <circle cx="16.7" cy="10.9" r=".8" fill="currentColor" />
    </svg>
  ),
  dc: (p) => (
    <svg {...base(p)}>
      <path d="M7 5h10a3 3 0 0 1 3 3v5a7 7 0 0 1-3.5 6l-1.2-3h-6.6l-1.2 3A7 7 0 0 1 4 13V8a3 3 0 0 1 3-3z" />
      <rect x="9.3" y="6.8" width="5.4" height="5" rx=".8" />
      <Dpad x={6.6} y={14} />
      <circle cx="17.2" cy="13.6" r=".85" fill="currentColor" />
    </svg>
  ),
  pce: (p) => (
    <svg {...base(p)}>
      <rect x="3" y="8" width="18" height="9" rx="2" />
      <Dpad x={7} y={12.5} />
      <circle cx="15.5" cy="13.5" r="1.2" />
      <circle cx="18.6" cy="12" r="1.2" />
      <path d="M10.5 11h3" />
    </svg>
  ),
  pcecd: (p) => (
    <svg {...base(p)}>
      <rect x="3" y="11" width="18" height="8" rx="1.5" />
      <circle cx="12" cy="7" r="4" />
      <circle cx="12" cy="7" r="1" fill="currentColor" />
    </svg>
  ),
  ngp: (p) => (
    <svg {...base(p)}>
      <path d="M4 8.5A2.5 2.5 0 0 1 6.5 6h11A2.5 2.5 0 0 1 20 8.5V14a6 6 0 0 1-6 6h-4a6 6 0 0 1-6-6z" />
      <rect x="8" y="8" width="8" height="6" rx="1" />
      <circle cx="7" cy="16.5" r="1.2" />
      <circle cx="17" cy="16" r=".85" fill="currentColor" />
    </svg>
  ),
  ws: (p) => (
    <svg {...base(p)}>
      <rect x="2.5" y="7" width="19" height="10" rx="2" />
      <rect x="7.5" y="8.6" width="9" height="6.8" rx="1" />
      <circle cx="4.8" cy="10" r=".7" fill="currentColor" />
      <circle cx="4.8" cy="12.6" r=".7" fill="currentColor" />
      <circle cx="19.2" cy="11" r=".8" fill="currentColor" />
      <circle cx="19.2" cy="13.4" r=".8" fill="currentColor" />
    </svg>
  ),
  lynx: (p) => (
    <svg {...base(p)}>
      <path d="M2.5 10a3 3 0 0 1 3-3h13a3 3 0 0 1 3 3v4a3 3 0 0 1-3 3h-13a3 3 0 0 1-3-3z" />
      <rect x="8.2" y="8.6" width="7.6" height="6.8" rx=".8" />
      <Dpad x={5} y={12} />
      <circle cx="19" cy="11" r=".8" fill="currentColor" />
      <circle cx="19" cy="13.4" r=".8" fill="currentColor" />
    </svg>
  ),
  vb: (p) => (
    <svg {...base(p)}>
      <path d="M3 8.5h18v4a3 3 0 0 1-3 3h-3.5L12 13l-2.5 2.5H6a3 3 0 0 1-3-3z" />
      <path d="M10 15.5V20M14 15.5V20M8 20h8" />
    </svg>
  ),
  arcade: (p) => (
    <svg {...base(p)}>
      <path d="M7 2.5h10l1 4v15H6v-15z" />
      <rect x="8.5" y="6" width="7" height="5" rx=".6" />
      <path d="M10 15v-2" />
      <circle cx="10" cy="12.6" r=".9" fill="currentColor" />
      <circle cx="13.5" cy="14.5" r=".8" fill="currentColor" />
      <circle cx="15.3" cy="14.5" r=".8" fill="currentColor" />
    </svg>
  ),
  generic: (p) => (
    <svg {...base(p)}>
      <path d="M6 8h12a4 4 0 0 1 4 4v1a4 4 0 0 1-7 2.6H9A4 4 0 0 1 2 13v-1a4 4 0 0 1 4-4z" />
      <Dpad x={7} y={12} />
      <circle cx="16.5" cy="11.2" r=".9" fill="currentColor" />
      <circle cx="18.2" cy="13" r=".9" fill="currentColor" />
    </svg>
  ),
};

/** Accent color per system (used for icon tiles and highlights). */
export const systemColors: Record<string, string> = {
  gb: "#8aa62e", gbc: "#9d4edd", gba: "#5b5fef", nds: "#94a3b8", nes: "#d14b4b", fds: "#e0a03a",
  snes: "#7c6cf0", n64: "#22a06b", gc: "#6d5bd0", ps1: "#7d8aa3", ps2: "#3b5bdb", psp: "#4b5563",
  genesis: "#1f2937", segacd: "#0ea5e9", "32x": "#f59e0b", sms: "#ef4444", gg: "#0f766e",
  saturn: "#475569", dc: "#f97316", pce: "#ea580c", pcecd: "#c2410c", ngp: "#0284c7", ngpc: "#0369a1",
  ws: "#64748b", wsc: "#2563eb", lynx: "#ca8a04", vb: "#dc2626", arcade: "#db2777",
};

const alias: Record<string, string> = { ngpc: "ngp", wsc: "ws" };

export function SystemIcon({ id, className, ...p }: { id: string } & P) {
  const Icon = icons[id] || icons[alias[id]] || icons.generic;
  return <Icon className={className} {...p} />;
}

/** Rounded gradient tile with the system icon. */
export function SystemTile({ id, size = 48, className }: { id: string; size?: number; className?: string }) {
  const c = systemColors[id] || "#6366f1";
  return (
    <div
      className={"grid shrink-0 place-items-center rounded-2xl text-white shadow-lg ring-1 ring-white/10 " + (className || "")}
      style={{
        width: size,
        height: size,
        background: `linear-gradient(135deg, ${c}, color-mix(in oklch, ${c} 55%, #0b0d14))`,
        boxShadow: `0 10px 24px -12px ${c}`,
      }}
    >
      <SystemIcon id={id} style={{ width: size * 0.58, height: size * 0.58 }} />
    </div>
  );
}
