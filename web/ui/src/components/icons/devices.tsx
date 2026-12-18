// Form-factor icons for devices (original drawings), 24x24, currentColor.
import type { SVGProps } from "react";

type P = SVGProps<SVGSVGElement>;
const base = (p: P) => ({ viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeLinecap: "round" as const, strokeLinejoin: "round" as const, ...p });

const shapes: Record<string, (p: P) => React.ReactElement> = {
  handheld: (p) => (
    <svg {...base(p)}>
      <path d="M6 6h12a4 4 0 0 1 4 4v4a4 4 0 0 1-4 4H6a4 4 0 0 1-4-4v-4a4 4 0 0 1 4-4z" />
      <rect x="7.5" y="8" width="9" height="8" rx="1" />
      <path d="M3.6 12h2.4M4.8 10.8v2.4" />
      <circle cx="19.2" cy="11" r=".8" fill="currentColor" />
      <circle cx="18.2" cy="13" r=".8" fill="currentColor" />
    </svg>
  ),
  dualscreen: (p) => (
    <svg {...base(p)}>
      <rect x="4" y="2" width="16" height="9" rx="1.6" />
      <rect x="6.5" y="3.8" width="11" height="5.4" rx=".6" />
      <rect x="3" y="12.5" width="18" height="9.5" rx="1.6" />
      <rect x="7" y="14.2" width="10" height="6" rx=".6" />
      <path d="M4.2 17.2h1.8M5.1 16.3v1.8" />
      <circle cx="19" cy="17.2" r=".7" fill="currentColor" />
    </svg>
  ),
  pc: (p) => (
    <svg {...base(p)}>
      <rect x="2.5" y="3.5" width="19" height="12.5" rx="1.6" />
      <path d="M8.5 20.5h7M12 16v4.5" />
    </svg>
  ),
  console: (p) => (
    <svg {...base(p)}>
      <rect x="3" y="7" width="18" height="10" rx="2" />
      <path d="M7 17v1.5M17 17v1.5M6.5 12h4" />
      <circle cx="16" cy="12" r="1.4" />
    </svg>
  ),
  phone: (p) => (
    <svg {...base(p)}>
      <rect x="6.5" y="2" width="11" height="20" rx="2.4" />
      <path d="M10.5 4.6h3M11 19.2h2" />
    </svg>
  ),
  group: (p) => (
    <svg {...base(p)}>
      <rect x="2.5" y="9" width="9" height="11" rx="1.6" />
      <rect x="12.5" y="4" width="9" height="11" rx="1.6" />
      <path d="M11.5 14.5h1M8 6.5a5 5 0 0 1 3-2" />
    </svg>
  ),
};

export const deviceIcons = ["handheld", "dualscreen", "pc", "console", "phone", "group"] as const;
export const deviceIconLabels: Record<string, string> = {
  handheld: "Handheld", dualscreen: "Dual screen", pc: "PC", console: "Console", phone: "Phone", group: "Shared group",
};

export function DeviceIcon({ kind, ...p }: { kind: string } & P) {
  const S = shapes[kind] || shapes.handheld;
  return <S {...p} />;
}
