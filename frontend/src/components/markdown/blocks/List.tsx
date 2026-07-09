import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface UnorderedListProps {
  children: ReactNode
  className?: string
}

export function UnorderedList({ children, className }: UnorderedListProps) {
  return (
    <ul className={cn("list-disc pl-6 my-3 space-y-1", className)}>
      {children}
    </ul>
  )
}

interface OrderedListProps {
  children: ReactNode
  className?: string
}

export function OrderedList({ children, className }: OrderedListProps) {
  return (
    <ol className={cn("list-decimal pl-6 my-3 space-y-1", className)}>
      {children}
    </ol>
  )
}

interface ListItemProps {
  children: ReactNode
  className?: string
}

export function ListItem({ children, className }: ListItemProps) {
  return (
    <li className={cn("my-0.5", className)}>
      {children}
    </li>
  )
}
