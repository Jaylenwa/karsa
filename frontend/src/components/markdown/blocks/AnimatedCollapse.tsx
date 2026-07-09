import type { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface AnimatedCollapseProps {
  open: boolean
  children: ReactNode
  className?: string
  innerClassName?: string
}

export function AnimatedCollapse({ open, children, className, innerClassName }: AnimatedCollapseProps) {
  return (
    <div
      aria-hidden={!open}
      className={cn(
        'grid overflow-hidden transition-[grid-template-rows,opacity] duration-200 ease-out',
        open ? 'grid-rows-[1fr] opacity-100' : 'pointer-events-none grid-rows-[0fr] opacity-0',
        className
      )}
    >
      <div className="min-h-0 overflow-hidden">
        <div className={innerClassName}>
          {children}
        </div>
      </div>
    </div>
  )
}
