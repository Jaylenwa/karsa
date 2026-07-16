import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface InlineCodeProps {
  children: ReactNode
  className?: string
}

export function InlineCode({ children, className }: InlineCodeProps) {
  return (
    <code
      dir="ltr"
      className={cn(
        "rounded-md bg-muted/80 px-1.5 py-0.5 font-mono text-sm break-words [overflow-wrap:anywhere]",
        className
      )}
    >
      {children}
    </code>
  )
}
