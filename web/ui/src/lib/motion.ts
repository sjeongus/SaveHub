export const stagger = {
  container: { hidden: {}, show: { transition: { staggerChildren: 0.045 } } },
  item: { hidden: { opacity: 0, y: 12 }, show: { opacity: 1, y: 0, transition: { type: "spring" as const, stiffness: 380, damping: 30 } } },
};
