import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface BlockquoteProps {
  children: ReactNode
  className?: string
}

export function Blockquote({ children, className }: BlockquoteProps) {
  return (
    <blockquote className={cn(
      "border-l-4 border-primary/50 pl-4 my-3 italic text-muted-foreground",
      className
    )}>
      {children}
    </blockquote>
  )
}
