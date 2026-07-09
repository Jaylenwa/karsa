import { getFileIconMeta } from '@/utils/fileIcons'
import { cn } from '@/utils/cn'

interface FileTypeBadgeProps {
  name: string
  className?: string
}

function getBadgeText(name: string) {
  const extension = getFileIconMeta(name).extension
  if (!extension || extension === 'FILE') return 'F'
  if (extension === 'MARKDOWN') return 'MD'
  if (extension.length <= 4) return extension
  return extension.slice(0, 3)
}

export function FileTypeBadge({ name, className }: FileTypeBadgeProps) {
  return (
    <span
      className={cn(
        'inline-flex h-[18px] min-w-[18px] shrink-0 items-center justify-center rounded-[4px] bg-[#2f7dd3] px-1 font-mono text-[8px] font-bold leading-none text-white shadow-[inset_0_-1px_0_rgba(0,0,0,0.12)]',
        className
      )}
    >
      {getBadgeText(name)}
    </span>
  )
}
