export function itemEnter(index = 0) {
  return {
    initial: { opacity: 0, y: 10 },
    animate: { opacity: 1, y: 0 },
    transition: { type: "spring" as const, stiffness: 380, damping: 30, delay: Math.min(index * 0.035, 0.25) },
  };
}
