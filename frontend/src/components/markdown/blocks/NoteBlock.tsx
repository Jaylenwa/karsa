import { ReactNode } from 'react'
import { Info } from 'lucide-react'
import { cn } from '@/utils/cn'

interface NoteBlockProps {
  children: ReactNode
  className?: string
}

export function NoteBlock({ children, className }: NoteBlockProps) {
  return (
    <div className={cn(
      "my-3 p-3 rounded-lg border border-blue-500/30 bg-blue-500/5",
      className
    )}>
      <div className="flex items-start gap-2">
        <Info className="w-4 h-4 text-blue-500 mt-0.5 shrink-0" />
        <div className="text-sm text-blue-600 dark:text-blue-400 leading-relaxed">
          {children}
        </div>
      </div>
    </div>
  )
}
