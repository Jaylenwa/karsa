import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface HeadingProps {
  children: ReactNode
  level: 1 | 2 | 3 | 4 | 5 | 6
  className?: string
}

const headingStyles = {
  1: "text-xl font-semibold mt-6 mb-3",
  2: "text-lg font-semibold mt-5 mb-2",
  3: "text-base font-semibold mt-4 mb-2",
  4: "text-sm font-semibold mt-3 mb-1",
  5: "text-xs font-semibold mt-2 mb-1",
  6: "text-xs font-semibold mt-2 mb-0",
}

export function Heading({ children, level, className }: HeadingProps) {
  const style = headingStyles[level]
  if (level === 1) return <h1 className={cn(style, className)}>{children}</h1>
  if (level === 2) return <h2 className={cn(style, className)}>{children}</h2>
  if (level === 3) return <h3 className={cn(style, className)}>{children}</h3>
  if (level === 4) return <h4 className={cn(style, className)}>{children}</h4>
  if (level === 5) return <h5 className={cn(style, className)}>{children}</h5>
  return <h6 className={cn(style, className)}>{children}</h6>
}
