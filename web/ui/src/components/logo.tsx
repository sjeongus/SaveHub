export function Logo({ size = 32, className }: { size?: number; className?: string }) {
  return <img src="/logo.svg" width={size} height={size} alt="SaveHub" className={className} draggable={false} />;
}
