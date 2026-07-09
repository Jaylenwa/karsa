import { forwardRef, type CSSProperties, type ReactNode } from 'react'
import { motion } from 'motion/react'

interface AnimatedFloatingMenuProps {
  children: ReactNode
  className?: string
  style?: CSSProperties
  onMouseEnter?: () => void
  onMouseLeave?: () => void
}

const enterTransition = {
  type: 'spring',
  stiffness: 520,
  damping: 38,
  mass: 0.7,
} as const

const exitTransition = {
  duration: 0.12,
  ease: [0.4, 0, 1, 1],
} as const

export const AnimatedFloatingMenu = forwardRef<HTMLDivElement, AnimatedFloatingMenuProps>(
  function AnimatedFloatingMenu({ children, className, style, onMouseEnter, onMouseLeave }, ref) {
    const opensUp = Boolean(style && 'bottom' in style)
    const alignsRight = Boolean(style && 'right' in style)
    const yOffset = opensUp ? 6 : -6

    return (
      <motion.div
        ref={ref}
        initial={{ opacity: 0, scale: 0.985, y: yOffset }}
        animate={{ opacity: 1, scale: 1, y: 0 }}
        exit={{ opacity: 0, scale: 0.985, y: yOffset * 0.6, transition: exitTransition }}
        transition={enterTransition}
        className={className}
        onMouseEnter={onMouseEnter}
        onMouseLeave={onMouseLeave}
        style={{
          ...style,
          transformOrigin: `${opensUp ? 'bottom' : 'top'} ${alignsRight ? 'right' : 'left'}`,
          willChange: 'opacity, transform',
        }}
      >
        {children}
      </motion.div>
    )
  },
)
