import { ReactNode } from 'react'
import { cn } from '@/utils/cn'

interface TableProps {
  children: ReactNode
  className?: string
}

export function Table({ children, className }: TableProps) {
  return (
    <div className={cn("not-prose my-3 max-w-full min-w-0 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18] text-card-foreground", className)}>
      <div className="max-w-full overflow-x-auto">
        <table className="min-w-full border-separate border-spacing-0">
          {children}
        </table>
      </div>
    </div>
  )
}

interface TableSectionProps {
  children: ReactNode
  className?: string
}

export function TableHead({ children, className }: TableSectionProps) {
  return (
    <thead className={cn(className)}>
      {children}
    </thead>
  )
}

interface TableRowProps {
  children: ReactNode
  className?: string
}

export function TableRow({ children, className }: TableRowProps) {
  return (
    <tr className={cn("[&:last-child>td]:border-b-0", className)}>
      {children}
    </tr>
  )
}

interface TableHeaderProps {
  children: ReactNode
  className?: string
}

export function TableHeader({ children, className }: TableHeaderProps) {
  return (
    <th className={cn("bg-muted/35 px-4 py-2 text-left text-sm font-semibold not-last:border-r not-last:border-border/30", className)}>
      {children}
    </th>
  )
}

interface TableCellProps {
  children: ReactNode
  className?: string
}

export function TableCell({ children, className }: TableCellProps) {
  return (
    <td className={cn("border-b border-border/30 px-4 py-2 text-sm not-last:border-r not-last:border-border/30", className)}>
      {children}
    </td>
  )
}

export function TableBody({ children, className }: TableSectionProps) {
  return (
    <tbody className={cn(className)}>
      {children}
    </tbody>
  )
}
