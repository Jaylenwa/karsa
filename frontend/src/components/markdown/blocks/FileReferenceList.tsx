import type { ToolFileReference } from '@/services/types'
import { Tooltip } from '@/components/ui/tooltip'
import { cn } from '@/utils/cn'

interface FileReferenceListProps {
  files: ToolFileReference[]
  onOpenFile?: (path: string) => void
  className?: string
  variant?: 'list' | 'inline'
}

export function FileReferenceList({ files, onOpenFile, className, variant = 'list' }: FileReferenceListProps) {
  if (files.length === 0) return null

  if (variant === 'inline') {
    return (
      <div className={cn('mt-1.5 flex flex-wrap gap-x-4 gap-y-2', className)}>
        {files.map((file) => (
          <Tooltip key={`${file.action}:${file.path}`} content={file.path} position="bottom" containerClassName="min-w-0">
            <button
              type="button"
              onClick={(event) => {
                event.stopPropagation()
                onOpenFile?.(file.path)
              }}
              disabled={!onOpenFile}
              className={cn(
                'inline-flex min-w-0 items-center gap-1.5 text-[13px] font-medium transition-colors',
                onOpenFile
                  ? 'text-[rgb(51,156,255)] hover:underline hover:brightness-90 dark:hover:brightness-110'
                  : 'cursor-default text-muted-foreground'
              )}
            >
              <span className="truncate">{file.name}</span>
            </button>
          </Tooltip>
        ))}
      </div>
    )
  }

  return (
    <div className={cn('mt-1.5 space-y-1.5 pl-1', className)}>
      {files.map((file) => (
        <Tooltip key={`${file.action}:${file.path}`} content={file.path} position="bottom" containerClassName="block min-w-0 max-w-full">
          <button
            type="button"
            onClick={(event) => {
              event.stopPropagation()
              onOpenFile?.(file.path)
            }}
            disabled={!onOpenFile}
            className={cn(
              'flex h-7 min-w-0 max-w-full items-center gap-2 text-left leading-7 transition-colors',
              onOpenFile
                ? 'text-[rgb(51,156,255)] hover:underline hover:brightness-90 dark:hover:brightness-110'
                : 'cursor-default text-muted-foreground opacity-80'
            )}
          >
            <span className="truncate text-[14px] font-medium">{file.name}</span>
          </button>
        </Tooltip>
      ))}
    </div>
  )
}
