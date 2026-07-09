import {
  Braces,
  Code2,
  Database,
  File,
  FileArchive,
  FileAudio,
  FileCode,
  FileDigit,
  FileImage,
  FileJson,
  FileSpreadsheet,
  FileText,
  FileType,
  FileVideo,
  Presentation,
  Table,
  X,
  type LucideIcon,
} from 'lucide-react'
import { cn } from '@/utils/cn'

interface FileAttachmentCardProps {
  name: string
  mimeType?: string
  sizeBytes?: number
  onRemove?: () => void
  className?: string
  compact?: boolean
  variant?: 'default' | 'input'
}

interface FileKind {
  label: string
  extension: string
  icon: LucideIcon
  color: string
}

const codeExtensions = new Set([
  'c', 'cc', 'cpp', 'cs', 'css', 'dart', 'go', 'h', 'hpp', 'java', 'js', 'jsx',
  'kt', 'lua', 'm', 'mm', 'php', 'py', 'r', 'rb', 'rs', 'scala', 'sh', 'swift',
  'ts', 'tsx', 'vue',
])

const dataExtensions = new Set(['csv', 'tsv', 'xls', 'xlsx', 'ods'])
const archiveExtensions = new Set(['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'xz'])
const docExtensions = new Set(['doc', 'docx', 'odt', 'rtf'])
const slideExtensions = new Set(['ppt', 'pptx', 'odp', 'key'])
const imageExtensions = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'bmp', 'tiff', 'ico'])
const audioExtensions = new Set(['mp3', 'wav', 'aac', 'flac', 'm4a', 'ogg'])
const videoExtensions = new Set(['mp4', 'mov', 'avi', 'mkv', 'webm', 'm4v'])

function getExtension(name: string, mimeType?: string) {
  const ext = name.split('.').pop()?.toLowerCase()
  if (ext && ext !== name.toLowerCase()) return ext
  if (mimeType?.includes('/')) return mimeType.split('/').pop()?.replace(/^x-/, '').toUpperCase() || 'FILE'
  return 'FILE'
}

function getFileKind(name: string, mimeType = ''): FileKind {
  const ext = getExtension(name, mimeType).toLowerCase()
  const upper = ext.toUpperCase()
  const mime = mimeType.toLowerCase()

  if (ext === 'pdf' || mime === 'application/pdf') return { label: 'PDF', extension: 'PDF', icon: FileText, color: 'border border-[#e4e4e4] bg-[#f6f6f6] text-[#6f6464]' }
  if (docExtensions.has(ext) || mime.includes('word')) return { label: 'Word document', extension: upper, icon: FileType, color: 'border border-[#e2e6eb] bg-[#f5f7f9] text-[#5f6975]' }
  if (slideExtensions.has(ext) || mime.includes('presentation')) return { label: 'Presentation', extension: upper, icon: Presentation, color: 'border border-[#e5e2dc] bg-[#f8f6f2] text-[#746b5d]' }
  if (dataExtensions.has(ext) || mime.includes('spreadsheet')) return { label: 'Spreadsheet', extension: upper, icon: FileSpreadsheet, color: 'border border-[#dde6e1] bg-[#f4f8f6] text-[#5d7066]' }
  if (ext === 'html' || ext === 'htm' || mime === 'text/html') return { label: 'HTML', extension: 'HTML', icon: Code2, color: 'border border-[#e3e4e6] bg-[#f6f7f8] text-[#626a72]' }
  if (ext === 'json' || mime.includes('json')) return { label: 'JSON', extension: 'JSON', icon: FileJson, color: 'border border-[#e4e2dc] bg-[#f8f7f4] text-[#6f695d]' }
  if (['xml', 'yaml', 'yml', 'toml', 'ini', 'cfg'].includes(ext)) return { label: 'Config file', extension: upper, icon: Braces, color: 'border border-[#e2e3e7] bg-[#f6f7f9] text-[#626875]' }
  if (['sql', 'db', 'sqlite'].includes(ext) || mime.includes('sql')) return { label: 'Database file', extension: upper, icon: Database, color: 'border border-[#dfe6e7] bg-[#f4f8f8] text-[#5f7072]' }
  if (codeExtensions.has(ext)) return { label: `${upper} source`, extension: upper, icon: FileCode, color: 'border border-[#dedede] bg-[#f3f3f3] text-[#5c5c5c]' }
  if (['md', 'markdown'].includes(ext)) return { label: 'Markdown', extension: 'MD', icon: FileText, color: 'border border-[#e0e0e0] bg-[#f5f5f5] text-[#626262]' }
  if (['txt', 'log'].includes(ext) || mime.startsWith('text/')) return { label: 'Text file', extension: upper, icon: FileText, color: 'border border-[#e0e3e6] bg-[#f5f7f8] text-[#636b72]' }
  if (archiveExtensions.has(ext)) return { label: 'Archive', extension: upper, icon: FileArchive, color: 'border border-[#e5e2dc] bg-[#f8f6f2] text-[#6f685f]' }
  if (imageExtensions.has(ext) || mime.startsWith('image/')) return { label: 'Image', extension: upper, icon: FileImage, color: 'border border-[#e4e1e3] bg-[#f8f6f7] text-[#70676d]' }
  if (audioExtensions.has(ext) || mime.startsWith('audio/')) return { label: 'Audio', extension: upper, icon: FileAudio, color: 'border border-[#e1e3e8] bg-[#f5f7fa] text-[#616a78]' }
  if (videoExtensions.has(ext) || mime.startsWith('video/')) return { label: 'Video', extension: upper, icon: FileVideo, color: 'border border-[#e1e3e8] bg-[#f5f7fa] text-[#616a78]' }
  if (['csv', 'tsv'].includes(ext)) return { label: 'Table', extension: upper, icon: Table, color: 'border border-[#dde6e1] bg-[#f4f8f6] text-[#5d7066]' }
  if (['bin', 'exe', 'dmg'].includes(ext)) return { label: 'Binary file', extension: upper, icon: FileDigit, color: 'border border-[#dfdfdf] bg-[#f4f4f4] text-[#626262]' }
  return { label: 'File', extension: upper.slice(0, 5), icon: File, color: 'border border-[#dfdfdf] bg-[#f5f5f5] text-[#666666]' }
}

function formatBytes(bytes?: number) {
  if (!bytes || bytes <= 0) return ''
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value >= 10 || unit === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[unit]}`
}

export function FileAttachmentCard({ name, mimeType, sizeBytes, onRemove, className, compact = false, variant = 'default' }: FileAttachmentCardProps) {
  const kind = getFileKind(name, mimeType)
  const Icon = kind.icon
  const size = formatBytes(sizeBytes)

  if (variant === 'input') {
    return (
      <div
        className={cn(
          'group relative flex h-[58px] min-w-[210px] max-w-[280px] items-center gap-2.5 rounded-xl border border-[#e8e8e8] bg-[#fbfbfb] px-2.5 shadow-none transition-colors hover:border-[#dddddd] hover:bg-white',
          className
        )}
      >
        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-[#f2f3f4] text-[#767676]">
          <Icon className="h-[18px] w-[18px]" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold leading-[18px] text-[#202020]">{name}</div>
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11.5px] leading-4 text-[#777777]">
            <span className="truncate">{kind.label}</span>
            {size && (
              <>
                <span className="h-0.5 w-0.5 shrink-0 rounded-full bg-[#a8a8a8]" />
                <span className="shrink-0">{size}</span>
              </>
            )}
          </div>
        </div>
        {onRemove && (
          <button
            type="button"
            aria-label={`Remove ${name}`}
            onClick={onRemove}
            className="absolute -right-1.5 -top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-[#202020] text-white opacity-0 shadow-sm transition-opacity group-hover:opacity-100"
          >
            <X className="h-3 w-3" />
          </button>
        )}
      </div>
    )
  }

  return (
    <div
      className={cn(
        'group relative flex min-w-0 items-center gap-3 rounded-2xl border border-border/70 bg-background/95 shadow-sm transition-colors hover:border-border',
        compact ? 'max-w-[260px] px-3 py-2' : 'max-w-[320px] px-3.5 py-3',
        className
      )}
    >
      <div className={cn('flex shrink-0 items-center justify-center rounded-xl shadow-[inset_0_-1px_0_rgba(0,0,0,0.025)]', compact ? 'h-12 w-12' : 'h-14 w-14', kind.color)}>
        <div className="flex flex-col items-center leading-none">
          <Icon className={cn('mb-0.5', compact ? 'h-4 w-4' : 'h-5 w-5')} />
          <span className="max-w-[44px] truncate text-[9px] font-bold uppercase tracking-normal">{kind.extension}</span>
        </div>
      </div>
      <div className="min-w-0 flex-1">
        <div className={cn('truncate font-medium text-foreground', compact ? 'text-sm' : 'text-base')}>{name}</div>
        <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          <span className="truncate">{kind.label}</span>
          {size && (
            <>
              <span className="h-1 w-1 shrink-0 rounded-full bg-muted-foreground/40" />
              <span className="shrink-0">{size}</span>
            </>
          )}
        </div>
      </div>
      {onRemove && (
        <button
          type="button"
          aria-label={`Remove ${name}`}
          onClick={onRemove}
          className="absolute -right-2 -top-2 flex h-6 w-6 items-center justify-center rounded-full bg-foreground text-background opacity-0 shadow-md transition-opacity group-hover:opacity-100"
        >
          <X className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  )
}
