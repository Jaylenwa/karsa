export const smoothLayoutTransition = {
  type: 'spring' as const,
  stiffness: 420,
  damping: 38,
  mass: 0.8,
}

export const collapseTransition = {
  height: { duration: 0.2, ease: [0.4, 0, 0.2, 1] as const },
  opacity: { duration: 0.18, ease: [0.4, 0, 0.2, 1] as const },
}

export const collapseContentMotion = {
  initial: { height: 0, opacity: 0 },
  animate: { height: 'auto', opacity: 1 },
  exit: { height: 0, opacity: 0 },
}
