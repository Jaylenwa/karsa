import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface ParagraphProps {
  children: ReactNode
  className?: string
}

export function Paragraph({ children, className }: ParagraphProps) {
  return (
    <p className={cn("mb-2 max-w-full break-words leading-[24px] text-foreground [overflow-wrap:anywhere]", className)}>
      {children}
    </p>
  )
}
