type FloatingMenuAlign = 'left' | 'right'

interface FloatingMenuPositionOptions {
  estimatedHeight: number
  estimatedWidth?: number
  gap?: number
  margin?: number
  align?: FloatingMenuAlign
}

export function getFloatingMenuPosition(anchor: HTMLElement | null, options: FloatingMenuPositionOptions) {
  if (!anchor || typeof window === 'undefined') return {}

  const rect = anchor.getBoundingClientRect()
  const gap = options.gap ?? 4
  const margin = options.margin ?? 12
  const align = options.align ?? 'left'
  const availableBelow = window.innerHeight - rect.bottom - gap - margin
  const availableAbove = rect.top - gap - margin
  const placeBelow = availableBelow >= options.estimatedHeight || availableBelow >= availableAbove
  const vertical = placeBelow
    ? { top: rect.bottom + gap }
    : { bottom: window.innerHeight - rect.top + gap }

  if (align === 'right') {
    return {
      ...vertical,
      right: Math.max(margin, window.innerWidth - rect.right),
    }
  }

  const estimatedWidth = options.estimatedWidth ?? rect.width
  const left = Math.min(
    Math.max(rect.left, margin),
    Math.max(margin, window.innerWidth - estimatedWidth - margin),
  )

  return {
    ...vertical,
    left,
  }
}
