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
  type LucideIcon,
} from 'lucide-react'

export interface FileIconMeta {
  icon: LucideIcon
  extension: string
  label: string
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

export function getFileExtension(name: string) {
  const trimmed = name.trim()
  const ext = trimmed.split('.').pop()?.toLowerCase()
  return ext && ext !== trimmed.toLowerCase() ? ext : ''
}

export function getFileIconMeta(name: string): FileIconMeta {
  const lower = name.toLowerCase()
  const ext = getFileExtension(name)
  const upper = (ext || 'file').toUpperCase()

  if (ext === 'pdf') return { label: 'PDF', extension: 'PDF', icon: FileText }
  if (docExtensions.has(ext)) return { label: 'Word document', extension: upper, icon: FileType }
  if (slideExtensions.has(ext)) return { label: 'Presentation', extension: upper, icon: Presentation }
  if (dataExtensions.has(ext)) return { label: 'Spreadsheet', extension: upper, icon: FileSpreadsheet }
  if (ext === 'html' || ext === 'htm') return { label: 'HTML', extension: 'HTML', icon: Code2 }
  if (ext === 'json' || ext === 'jsonc') return { label: 'JSON', extension: ext.toUpperCase(), icon: FileJson }
  if (['xml', 'yaml', 'yml', 'toml', 'ini', 'cfg'].includes(ext)) return { label: 'Config file', extension: upper, icon: Braces }
  if (['sql', 'db', 'sqlite'].includes(ext)) return { label: 'Database file', extension: upper, icon: Database }
  if (codeExtensions.has(ext)) return { label: `${upper} source`, extension: upper, icon: FileCode }
  if (['md', 'markdown'].includes(ext)) return { label: 'Markdown', extension: 'MD', icon: FileText }
  if (['txt', 'log'].includes(ext)) return { label: 'Text file', extension: upper, icon: FileText }
  if (archiveExtensions.has(ext)) return { label: 'Archive', extension: upper, icon: FileArchive }
  if (imageExtensions.has(ext)) return { label: 'Image', extension: upper, icon: FileImage }
  if (audioExtensions.has(ext)) return { label: 'Audio', extension: upper, icon: FileAudio }
  if (videoExtensions.has(ext)) return { label: 'Video', extension: upper, icon: FileVideo }
  if (['csv', 'tsv'].includes(ext)) return { label: 'Table', extension: upper, icon: Table }
  if (['bin', 'exe', 'dmg'].includes(ext)) return { label: 'Binary file', extension: upper, icon: FileDigit }
  if (lower === 'dockerfile') return { label: 'Dockerfile', extension: 'DOCKER', icon: FileCode }
  return { label: 'File', extension: upper.slice(0, 5), icon: File }
}
