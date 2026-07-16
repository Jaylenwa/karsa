import { useEffect, useRef, useState, useCallback, useId } from 'react'
import { createPortal } from 'react-dom'
import { AnimatePresence } from 'motion/react'
import { ArrowUp, Folder, ChevronDown, ListTodo, X, Paperclip, FolderPlus, FolderX, Mic, CornerDownRight, GripVertical, MessageCircle, Activity, Archive, Boxes, CheckCircle2, ClipboardList, Trash2, TextSelect } from 'lucide-react'
import { cn } from '@/utils/cn'
import { displayPathLabel } from '@/utils/pathDisplay'
import { useSkills } from '@/contexts/DataContext'
import type { ProjectInfo, SkillDefinition, TodoItem } from '@/services/types'
import { findActiveSkillToken, formatSkillDisplayName, parseSkillTokens, type ActiveSkillToken, type SkillToken } from '@/utils/skillParser'
import { useTranslation } from 'react-i18next'
import { readLocalFileAttachment } from '@/services/api'
import { useToast } from '@/contexts/ToastContext'
import { getFloatingMenuPosition } from '@/utils/floatingMenuPosition'
import { ModelSelector } from './ModelSelector'
import { PermissionProfileSelector } from './PermissionProfileSelector'
import { SkillMenu, type CommandMenuAction, type CommandMenuItem } from './SkillMenu'
import { AnimatedFloatingMenu } from './AnimatedFloatingMenu'
import { ImagePreview } from '../ui/ImagePreview'
import { ConfirmDialog } from '../ui/confirm-dialog'
import { FileAttachmentCard } from '../ui/FileAttachmentCard'
import { Tooltip } from '../ui/tooltip'
import { CompactChat, ListMCPServers, PlanStart, PlanSubmit } from '@/wailsjs/go/app/App'
import { InputTodoButton } from './InputTodoButton'

export interface Attachment {
  id: string
  file: File
  name: string
  type: string
  size: number
  preview?: string
  pastedText?: string
  pastedTextTitle?: string
}

export interface PendingFileAttachment {
  id: number
  path: string
}

export interface QueuedChatMessage {
  id: string
  content: string
  attachments: Attachment[]
  model?: string
  permissionProfile?: string
  createdAt: string
  source?: 'input' | 'im'
  senderName?: string
  senderId?: string
  channel?: string
  guidanceStatus?: 'pending' | 'applied'
  guidanceMessageId?: string
}

const SKILL_MENU_CONTROL_KEYS = new Set(['ArrowDown', 'ArrowUp', 'Enter', 'Escape'])
const SKILL_TOKEN_SELECTOR = '[data-skill-token="true"]'

function isSameActiveSkillToken(a: ActiveSkillToken | null, b: ActiveSkillToken | null) {
  if (a === b) return true
  if (!a || !b) return false
  return a.start === b.start && a.end === b.end && a.partial === b.partial && a.token === b.token
}

function serializeEditorNode(node: Node): string {
  if (node.nodeType === Node.TEXT_NODE) {
    return node.textContent ?? ''
  }

  if (node.nodeType === Node.ELEMENT_NODE) {
    const element = node as HTMLElement
    if (element.dataset.skillToken === 'true' && element.dataset.skillName) {
      return `/${element.dataset.skillName}`
    }
    if (element.tagName === 'BR') {
      return '\n'
    }
  }

  let text = ''
  node.childNodes.forEach((child) => {
    text += serializeEditorNode(child)
  })
  return text
}

function serializeEditor(editor: HTMLElement) {
  let value = ''
  editor.childNodes.forEach((child) => {
    value += serializeEditorNode(child)
  })
  return value
}

function getNormalizedEditorValue(editor: HTMLElement) {
  const value = serializeEditor(editor)
  if (value.replace(/[\u200B\uFEFF]/g, '').trim().length > 0) {
    return value
  }

  if (editor.childNodes.length > 0) {
    editor.textContent = ''
  }
  return ''
}

function getCanonicalNodeLength(node: Node) {
  return serializeEditorNode(node).length
}

function createSkillTokenElement(skillName: string) {
  const token = document.createElement('span')
  token.dataset.skillToken = 'true'
  token.dataset.skillName = skillName
  token.contentEditable = 'false'
  token.className = 'inline-flex items-center gap-[5px] align-middle text-[#1287ff] font-medium'

  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('aria-hidden', 'true')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('fill', 'none')
  svg.setAttribute('stroke', 'currentColor')
  svg.setAttribute('stroke-width', '1.8')
  svg.setAttribute('stroke-linecap', 'round')
  svg.setAttribute('stroke-linejoin', 'round')
  svg.setAttribute('class', 'h-[16px] w-[16px] shrink-0')

  ;[
    'M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .962 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.582a.5.5 0 0 1 0 .962L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.962 0z',
    'M20 3v4',
    'M22 5h-4',
    'M4 17v2',
    'M5 18H3',
  ].forEach((d) => {
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path')
    path.setAttribute('d', d)
    svg.appendChild(path)
  })

  const label = document.createElement('span')
  label.textContent = formatSkillDisplayName(skillName)
  token.append(svg, label)
  return token
}

function getEditorOffset(editor: HTMLElement, container: Node, offset: number) {
  const range = document.createRange()
  range.selectNodeContents(editor)
  try {
    range.setEnd(container, offset)
  } catch {
    range.detach()
    return serializeEditor(editor).length
  }
  const text = serializeEditorNode(range.cloneContents())
  range.detach()
  return text.length
}

function getEditorSelectionOffsets(editor: HTMLElement) {
  const selection = window.getSelection()
  if (!selection || selection.rangeCount === 0) return null

  const range = selection.getRangeAt(0)
  if (!editor.contains(range.startContainer) || !editor.contains(range.endContainer)) {
    return null
  }

  const start = getEditorOffset(editor, range.startContainer, range.startOffset)
  const end = getEditorOffset(editor, range.endContainer, range.endOffset)
  return {
    start: Math.min(start, end),
    end: Math.max(start, end),
    collapsed: range.collapsed,
  }
}

function findDomPositionForOffset(root: HTMLElement, offset: number) {
  let remaining = Math.max(0, offset)

  function walk(parent: Node): { node: Node; offset: number } | null {
    const children = Array.from(parent.childNodes)
    for (let index = 0; index < children.length; index += 1) {
      const child = children[index]

      if (child.nodeType === Node.TEXT_NODE) {
        const length = child.textContent?.length ?? 0
        if (remaining <= length) {
          return { node: child, offset: remaining }
        }
        remaining -= length
        continue
      }

      if (child.nodeType === Node.ELEMENT_NODE) {
        const element = child as HTMLElement
        if (element.dataset.skillToken === 'true') {
          const length = getCanonicalNodeLength(element)
          if (remaining <= 0) {
            return { node: parent, offset: index }
          }
          if (remaining <= length) {
            return { node: parent, offset: index + 1 }
          }
          remaining -= length
          continue
        }
      }

      const length = getCanonicalNodeLength(child)
      if (remaining <= length) {
        const nested = walk(child)
        if (nested) return nested
      }
      remaining -= length
    }

    return { node: parent, offset: children.length }
  }

  return walk(root) ?? { node: root, offset: root.childNodes.length }
}

function setEditorCaretOffset(editor: HTMLElement, offset: number) {
  const selection = window.getSelection()
  if (!selection) return

  const position = findDomPositionForOffset(editor, offset)
  const range = document.createRange()
  range.setStart(position.node, position.offset)
  range.collapse(true)
  selection.removeAllRanges()
  selection.addRange(range)
  range.detach()
}

function getSelectionRect(editor: HTMLElement) {
  const selection = window.getSelection()
  if (!selection || selection.rangeCount === 0) return null

  const range = selection.getRangeAt(0)
  if (!editor.contains(range.startContainer) || !editor.contains(range.endContainer)) return null

  const rects = Array.from(range.getClientRects())
  const rect = rects[rects.length - 1] ?? range.getBoundingClientRect()
  if (rect && (rect.width > 0 || rect.height > 0)) {
    return rect
  }

  const markerRange = range.cloneRange()
  const marker = document.createElement('span')
  marker.style.display = 'inline-block'
  marker.style.width = '0'
  marker.style.height = '1em'
  marker.style.overflow = 'hidden'
  marker.textContent = '\u200B'
  markerRange.insertNode(marker)
  const markerRect = marker.getBoundingClientRect()
  marker.remove()
  markerRange.detach()
  return markerRect
}

function scrollEditorCaretIntoView(editor: HTMLElement) {
  if (document.activeElement !== editor) return

  const caretRect = getSelectionRect(editor)
  if (!caretRect) return

  const editorRect = editor.getBoundingClientRect()
  const computedStyle = window.getComputedStyle(editor)
  const lineHeight = parseFloat(computedStyle.lineHeight) || 22
  const padding = Math.max(4, lineHeight * 0.25)

  if (caretRect.top < editorRect.top + padding) {
    editor.scrollTop -= editorRect.top + padding - caretRect.top
    return
  }

  if (caretRect.bottom > editorRect.bottom - padding) {
    editor.scrollTop += caretRect.bottom - (editorRect.bottom - padding)
  }
}

function insertPlainTextAtSelection(editor: HTMLElement, text: string) {
  const selection = window.getSelection()
  if (!selection || selection.rangeCount === 0) return

  const range = selection.getRangeAt(0)
  if (!editor.contains(range.startContainer) || !editor.contains(range.endContainer)) return

  range.deleteContents()
  const textNode = document.createTextNode(text)
  range.insertNode(textNode)
  range.setStart(textNode, text.length)
  range.collapse(true)
  selection.removeAllRanges()
  selection.addRange(range)
  editor.normalize()
}

function renderEditorContent(editor: HTMLElement, content: string, skills: SkillDefinition[]) {
  const selection = getEditorSelectionOffsets(editor)
  editor.textContent = ''

  const tokens = parseSkillTokens(content)
    .map((token) => {
      const skill = skills.find((item) => item.name === token.name)
      return skill ? { token, skill } : null
    })
    .filter((item): item is { token: SkillToken; skill: SkillDefinition } => Boolean(item))

  let cursor = 0
  tokens.forEach(({ token, skill }) => {
    if (token.start > cursor) {
      editor.appendChild(document.createTextNode(content.slice(cursor, token.start)))
    }

    editor.appendChild(createSkillTokenElement(skill.name))
    cursor = token.end
  })

  if (cursor < content.length) {
    editor.appendChild(document.createTextNode(content.slice(cursor)))
  }

  if (selection) {
    setEditorCaretOffset(editor, Math.min(selection.start, content.length))
  }
}

function inferMimeType(file: File) {
  if (file.type) return file.type
  const ext = file.name.split('.').pop()?.toLowerCase()
  switch (ext) {
    case 'png':
      return 'image/png'
    case 'jpg':
    case 'jpeg':
      return 'image/jpeg'
    case 'gif':
      return 'image/gif'
    case 'webp':
      return 'image/webp'
    case 'pdf':
      return 'application/pdf'
    case 'doc':
      return 'application/msword'
    case 'docx':
      return 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'
    case 'ppt':
      return 'application/vnd.ms-powerpoint'
    case 'pptx':
      return 'application/vnd.openxmlformats-officedocument.presentationml.presentation'
    case 'xls':
      return 'application/vnd.ms-excel'
    case 'xlsx':
      return 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'
    case 'txt':
    case 'md':
    case 'log':
      return 'text/plain'
    case 'csv':
      return 'text/csv'
    case 'html':
    case 'htm':
      return 'text/html'
    case 'css':
      return 'text/css'
    case 'xml':
      return 'text/xml'
    case 'json':
      return 'application/json'
    case 'yaml':
    case 'yml':
      return 'application/x-yaml'
    case 'toml':
      return 'application/toml'
    case 'sql':
      return 'application/sql'
    case 'js':
    case 'jsx':
      return 'application/x-javascript'
    case 'ts':
    case 'tsx':
      return 'application/x-typescript'
    case 'py':
      return 'application/x-python'
    case 'go':
      return 'application/x-go'
    case 'java':
      return 'application/x-java-source'
    case 'rs':
      return 'application/x-rust'
    case 'rb':
      return 'application/x-ruby'
    case 'php':
      return 'application/x-httpd-php'
    case 'sh':
    case 'bash':
    case 'zsh':
      return 'application/x-sh'
    case 'c':
    case 'h':
    case 'cpp':
    case 'hpp':
    case 'cs':
    case 'swift':
    case 'kt':
    case 'scala':
    case 'lua':
      return 'text/plain'
    case 'zip':
      return 'application/zip'
    case 'rar':
      return 'application/vnd.rar'
    case '7z':
      return 'application/x-7z-compressed'
    default:
      return 'application/octet-stream'
  }
}

interface ChatInputProps {
  onSend: (message: string, attachments: Attachment[], model?: string, permissionProfile?: string) => void
  onStop?: () => void
  disabled?: boolean
  isLoading?: boolean
  chatId?: string
  pendingModel?: string | null
  onPendingModelChange?: (model: string | null) => void
  onNavigateToSettings?: () => void
  onPermissionProfileChange?: (profile: string) => void
  planModeActive?: boolean
  onPlanStart?: (planFilePath: string) => void
  onPlanSubmit?: () => void
  onClearChat?: (chatId: string) => Promise<boolean>
  projectName?: string | null
  projects?: ProjectInfo[]
  pendingProjectId?: string | null
  onSwitchPendingProject?: (projectId: string, projectPath: string) => void
  onClearPendingProject?: () => void
  onCreatePendingProject?: () => Promise<ProjectInfo | null>
  showProjectSelector?: boolean
  pendingFileAttachment?: PendingFileAttachment | null
  onPendingFileAttachmentConsumed?: () => void
  defaultInput?: string
  onDefaultInputConsumed?: () => void
  queuedMessages?: QueuedChatMessage[]
  todos?: TodoItem[]
  onRemoveQueuedMessage?: (id: string) => void
  onReorderQueuedMessage?: (draggedId: string, targetId: string, placement: 'before' | 'after') => void
  onGuideQueuedMessage?: (id: string) => void
  imMode?: boolean
  welcomeLayout?: boolean
}

// IM/phone-control chats run unattended, so they must never use the popup-prone
// "default" profile. The selector stays usable but is restricted to these two.
const IM_ALLOWED_PROFILES = ['autoReview', 'fullAccess']
const PASTE_TEXT_SOFT_LIMIT = 12_000
const PASTE_TEXT_HARD_LIMIT = 80_000
const PASTE_TEXT_MAX_CARDS = 5

function utf8Size(text: string) {
  return new Blob([text]).size
}

function formatCount(value: number) {
  return new Intl.NumberFormat().format(value)
}

function formatBytes(bytes: number) {
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value >= 10 || unit === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[unit]}`
}

function summarizePastedText(text: string) {
  const firstLine = text.split(/\r?\n/).map((line) => line.trim()).find(Boolean) || 'Pasted text'
  return firstLine.length > 52 ? `${firstLine.slice(0, 52)}...` : firstLine
}

function pastedTextExtension(text: string) {
  const trimmed = text.trim()
  if ((trimmed.startsWith('{') && trimmed.endsWith('}')) || (trimmed.startsWith('[') && trimmed.endsWith(']'))) {
    try {
      JSON.parse(trimmed)
      return { ext: 'json', type: 'application/json' }
    } catch {
      // fall through
    }
  }
  if (/^#{1,6}\s/m.test(text) || /```/.test(text)) return { ext: 'md', type: 'text/markdown' }
  if (/\b(ERROR|WARN|INFO|DEBUG|TRACE)\b/.test(text) || /^\d{4}-\d{2}-\d{2}[T\s]/m.test(text)) {
    return { ext: 'log', type: 'text/plain' }
  }
  return { ext: 'txt', type: 'text/plain' }
}

function PastedTextAttachmentCard({
  attachment,
  onRestore,
  onRemove,
  restoreLabel,
  metaLabel,
}: {
  attachment: Attachment
  onRestore: () => void
  onRemove: () => void
  restoreLabel: string
  metaLabel: string
}) {
  return (
    <div className="group relative flex h-[72px] w-[min(320px,calc(100vw-64px))] items-center gap-2.5 rounded-xl border border-border/70 bg-background/95 px-3 shadow-sm transition-colors hover:border-border">
      <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-[#e4e4e4] bg-[#f6f6f6] text-[#626262] shadow-[inset_0_-1px_0_rgba(0,0,0,0.025)]">
        <TextSelect className="h-4 w-4" strokeWidth={1.8} />
      </div>
      <div className="min-w-0 flex-1">
        <div className="truncate text-[13px] font-semibold leading-5 text-foreground">
          {attachment.pastedTextTitle || attachment.name}
        </div>
        <button
          type="button"
          onClick={onRestore}
          className="inline-flex max-w-full items-center gap-1 text-left text-[12px] font-medium leading-[18px] text-muted-foreground transition-colors hover:text-foreground"
        >
          <span className="truncate">{restoreLabel}</span>
          <ChevronDown className="h-3.5 w-3.5 shrink-0 -rotate-90" />
        </button>
        <div className="truncate text-[10.5px] leading-4 text-muted-foreground/70">
          {metaLabel}
        </div>
      </div>
      <button
        type="button"
        aria-label={`Remove ${attachment.name}`}
        onClick={onRemove}
        className="absolute -right-1.5 -top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-foreground text-background opacity-0 shadow-md transition-opacity group-hover:opacity-100"
      >
        <X className="h-3 w-3" />
      </button>
    </div>
  )
}

export function ChatInput({ onSend, onStop, disabled, isLoading, chatId, pendingModel, onPendingModelChange, onNavigateToSettings, onPermissionProfileChange, planModeActive, onPlanStart, onPlanSubmit, onClearChat, projectName, projects = [], pendingProjectId, onSwitchPendingProject, onClearPendingProject, onCreatePendingProject, showProjectSelector = false, pendingFileAttachment, onPendingFileAttachmentConsumed, defaultInput, onDefaultInputConsumed, queuedMessages = [], todos = [], onRemoveQueuedMessage, onReorderQueuedMessage, onGuideQueuedMessage, imMode = false, welcomeLayout = false }: ChatInputProps) {
  const { t, i18n } = useTranslation('chat')
  const toast = useToast()
  const { skills } = useSkills()
  const MAX_VISIBLE_LINES = 8
  const [message, setMessage] = useState('')
  const [activeSkillToken, setActiveSkillToken] = useState<ActiveSkillToken | null>(null)
  const activeSkillTokenRef = useRef<ActiveSkillToken | null>(null)
  const [isComposing, setIsComposing] = useState(false)
  const [isMenuOpen, setIsMenuOpen] = useState(false)
  const [selectedIndex, setSelectedIndex] = useState(0)
  const [modelValid, setModelValid] = useState(true)
  const [selectedModel, setSelectedModel] = useState<string | null>(null)
  const [permissionProfile, setPermissionProfile] = useState<string>('default')
  const [permissionProfileReady, setPermissionProfileReady] = useState(false)
  const [plusMenuOpen, setPlusMenuOpen] = useState(false)
  const [attachments, setAttachments] = useState<Attachment[]>([])
  const [previewImage, setPreviewImage] = useState<{ src: string; name: string } | null>(null)
  const [projectMenuOpen, setProjectMenuOpen] = useState(false)
  const [projectMenuPosition, setProjectMenuPosition] = useState<{ left: number; top: number; width: number } | null>(null)
  const [isCreatingProject, setIsCreatingProject] = useState(false)
  const [planModeSwitching, setPlanModeSwitching] = useState(false)
  const [clearConfirmOpen, setClearConfirmOpen] = useState(false)

  const [isListening, setIsListening] = useState(false)
  const [draggingQueuedId, setDraggingQueuedId] = useState<string | null>(null)
  const [queuedDropTarget, setQueuedDropTarget] = useState<{ targetId: string; placement: 'before' | 'after' } | null>(null)
  const [speechSupported] = useState(() => (
    typeof window !== 'undefined' && Boolean(window.SpeechRecognition || window.webkitSpeechRecognition)
  ))
  const [speechError, setSpeechError] = useState<string | null>(null)
  const attachmentsRef = useRef<Attachment[]>([])
  const recognitionRef = useRef<SpeechRecognition | null>(null)
  const keepListeningRef = useRef(false)
  const restartSpeechTimerRef = useRef<number | null>(null)
  const carriedSpeechTextRef = useRef('')
  const latestSpeechTextRef = useRef('')
  const plusMenuRef = useRef<HTMLDivElement>(null)
  const plusButtonRef = useRef<HTMLButtonElement>(null)
  const projectMenuRef = useRef<HTMLDivElement>(null)
  const projectButtonRef = useRef<HTMLButtonElement>(null)
  const inputShellRef = useRef<HTMLDivElement>(null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const processedPendingFileAttachmentIdRef = useRef<number | null>(null)
  const draggedQueuedIdRef = useRef<string | null>(null)
  const queuedDropTargetRef = useRef<{ targetId: string; placement: 'before' | 'after' } | null>(null)
  const fileInputId = useId()

  const updateProjectMenuPosition = useCallback(() => {
    const rect = projectButtonRef.current?.getBoundingClientRect()
    if (!rect) return
    const width = Math.min(224, window.innerWidth - 40)
    const height = 176
    const margin = 12
    const left = Math.min(
      Math.max(rect.left - 9, margin),
      Math.max(margin, window.innerWidth - width - margin)
    )
    const top = rect.bottom + height + margin <= window.innerHeight
      ? rect.bottom + 8
      : Math.max(margin, rect.top - height - 10)
    setProjectMenuPosition({ left, top, width })
  }, [])

  const toggleProjectMenu = useCallback(() => {
    if (projectMenuOpen) {
      setProjectMenuOpen(false)
      return
    }
    updateProjectMenuPosition()
    setProjectMenuOpen(true)
  }, [projectMenuOpen, updateProjectMenuPosition])

  const handleSelectProject = useCallback((project: ProjectInfo) => {
    onSwitchPendingProject?.(project.id, project.path)
    setProjectMenuOpen(false)
  }, [onSwitchPendingProject])

  const handleClearProject = useCallback(() => {
    onClearPendingProject?.()
    setProjectMenuOpen(false)
  }, [onClearPendingProject])

  const handleCreatePendingProject = useCallback(async () => {
    if (!onCreatePendingProject || isCreatingProject) return
    setProjectMenuOpen(false)
    setIsCreatingProject(true)
    try {
      const project = await onCreatePendingProject()
      if (project) {
        onSwitchPendingProject?.(project.id, project.path)
      }
    } finally {
      setIsCreatingProject(false)
    }
  }, [isCreatingProject, onCreatePendingProject, onSwitchPendingProject])

  const addFiles = useCallback((files: FileList | File[]) => {
    const newAttachments: Attachment[] = []
    for (const file of Array.from(files)) {
      const mimeType = inferMimeType(file)
      const att: Attachment = {
        id: crypto.randomUUID(),
        file,
        name: file.name || 'Pasted image',
        type: mimeType,
        size: file.size,
      }
      if (mimeType.startsWith('image/')) {
        att.preview = URL.createObjectURL(file)
      }
      newAttachments.push(att)
    }
    if (newAttachments.length > 0) {
      setAttachments((prev) => [...prev, ...newAttachments])
    }
  }, [])

  const addFileAttachment = useCallback((file: File) => {
    const mimeType = inferMimeType(file)
    const attachment: Attachment = {
      id: crypto.randomUUID(),
      file,
      name: file.name,
      type: mimeType,
      size: file.size,
    }
    if (mimeType.startsWith('image/')) {
      attachment.preview = URL.createObjectURL(file)
    }
    setAttachments((prev) => [...prev, attachment])
  }, [])

  const addPastedTextAttachment = useCallback((text: string) => {
    const normalized = text.replace(/\r\n/g, '\n')
    if (normalized.length < PASTE_TEXT_SOFT_LIMIT) return false

    const existingPasteCards = attachments.filter((att) => Boolean(att.pastedText)).length
    if (existingPasteCards >= PASTE_TEXT_MAX_CARDS) {
      toast.info(t('pasteText.limitReached', { defaultValue: 'Too many pasted text cards. Remove one before adding another.' }))
      return true
    }

    const { ext, type } = pastedTextExtension(normalized)
    const title = summarizePastedText(normalized)
    const now = new Date()
    const stamp = [
      now.getFullYear(),
      String(now.getMonth() + 1).padStart(2, '0'),
      String(now.getDate()).padStart(2, '0'),
      '-',
      String(now.getHours()).padStart(2, '0'),
      String(now.getMinutes()).padStart(2, '0'),
      String(now.getSeconds()).padStart(2, '0'),
    ].join('')
    const file = new File([normalized], `pasted-text-${stamp}.${ext}`, {
      type,
      lastModified: Date.now(),
    })

    setAttachments((prev) => [
      ...prev,
      {
        id: crypto.randomUUID(),
        file,
        name: file.name,
        type,
        size: file.size,
        pastedText: normalized,
        pastedTextTitle: title,
      },
    ])

    const bytes = utf8Size(normalized)
    const largePaste = normalized.length >= PASTE_TEXT_HARD_LIMIT || bytes >= 1_000_000
    toast.info(largePaste
      ? t('pasteText.largeConverted', { defaultValue: 'Large pasted text was attached as a file.' })
      : t('pasteText.converted', { defaultValue: 'Pasted text was attached as a file.' }))
    return true
  }, [attachments, t, toast])

  useEffect(() => {
    if (!pendingFileAttachment) return
    if (processedPendingFileAttachmentIdRef.current === pendingFileAttachment.id) return
    processedPendingFileAttachmentIdRef.current = pendingFileAttachment.id

    readLocalFileAttachment(pendingFileAttachment.path)
      .then((result) => {
        if (!result.success || !result.dataBase64 || !result.name) {
          console.warn('Failed to add file attachment:', result.error || 'missing file data')
          return
        }
        const binary = atob(result.dataBase64)
        const bytes = new Uint8Array(binary.length)
        for (let i = 0; i < binary.length; i += 1) {
          bytes[i] = binary.charCodeAt(i)
        }
        addFileAttachment(new File([bytes], result.name, {
          type: result.mimeType || 'application/octet-stream',
          lastModified: Date.now(),
        }))
      })
      .catch((err) => {
        console.warn('Failed to add file attachment:', err)
      })
      .finally(() => {
        onPendingFileAttachmentConsumed?.()
      })
  }, [addFileAttachment, onPendingFileAttachmentConsumed, pendingFileAttachment])

  const removeAttachment = useCallback((id: string) => {
    setAttachments((prev) => {
      const removed = prev.find((a) => a.id === id)
      if (removed?.preview?.startsWith('blob:')) {
        URL.revokeObjectURL(removed.preview)
      }
      return prev.filter((a) => a.id !== id)
    })
  }, [])

  const handleFileChange = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
    if (e.target.files && e.target.files.length > 0) {
      addFiles(e.target.files)
    }
    setPlusMenuOpen(false)
    e.target.value = ''
  }, [addFiles])

  const handlePaste = useCallback((e: React.ClipboardEvent) => {
    if (e.isDefaultPrevented()) return
    const clipboardFiles = e.clipboardData?.files
    if (clipboardFiles && clipboardFiles.length > 0) {
      e.preventDefault()
      addFiles(clipboardFiles)
      return
    }

    const items = e.clipboardData?.items
    if (!items) return
    const files: File[] = []
    for (const item of Array.from(items)) {
      if (item.kind === 'file') {
        const file = item.getAsFile()
        if (file) files.push(file)
      }
    }
    if (files.length > 0) {
      e.preventDefault()
      addFiles(files)
      return
    }

    const text = e.clipboardData?.getData('text/plain')
    if (text && addPastedTextAttachment(text)) {
      e.preventDefault()
    }
  }, [addFiles, addPastedTextAttachment])

  useEffect(() => {
    const handleNativePaste = (e: ClipboardEvent) => {
      const target = e.target
      if (!(target instanceof Node) || !containerRef.current?.contains(target)) return

      const clipboardFiles = e.clipboardData?.files
      if (clipboardFiles && clipboardFiles.length > 0) {
        e.preventDefault()
        addFiles(clipboardFiles)
        return
      }

      const items = e.clipboardData?.items
      if (!items) return
      const files: File[] = []
      for (const item of Array.from(items)) {
        if (item.kind === 'file') {
          const file = item.getAsFile()
          if (file) files.push(file)
        }
      }
      if (files.length > 0) {
        e.preventDefault()
        addFiles(files)
      }
    }

    document.addEventListener('paste', handleNativePaste, true)
    return () => document.removeEventListener('paste', handleNativePaste, true)
  }, [addFiles])

  useEffect(() => {
    attachmentsRef.current = attachments
  }, [attachments])

  useEffect(() => {
    return () => {
      attachmentsRef.current.forEach((att) => {
        if (att.preview?.startsWith('blob:')) {
          URL.revokeObjectURL(att.preview)
        }
      })
    }
  }, [])

  // Close plus menu on outside click
  useEffect(() => {
    if (!plusMenuOpen) return
    const handler = (e: MouseEvent) => {
      if (
        plusMenuRef.current && !plusMenuRef.current.contains(e.target as Node) &&
        plusButtonRef.current && !plusButtonRef.current.contains(e.target as Node)
      ) {
        setPlusMenuOpen(false)
      }
    }
    document.addEventListener('mousedown', handler)
    return () => document.removeEventListener('mousedown', handler)
  }, [plusMenuOpen])

  useEffect(() => {
    if (!projectMenuOpen) return
    updateProjectMenuPosition()
    const handlePointerDown = (e: MouseEvent) => {
      const target = e.target as Node
      if (
        projectMenuRef.current && !projectMenuRef.current.contains(target) &&
        projectButtonRef.current && !projectButtonRef.current.contains(target)
      ) {
        setProjectMenuOpen(false)
      }
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setProjectMenuOpen(false)
      }
    }
    window.addEventListener('resize', updateProjectMenuPosition)
    window.addEventListener('scroll', updateProjectMenuPosition, true)
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      window.removeEventListener('resize', updateProjectMenuPosition)
      window.removeEventListener('scroll', updateProjectMenuPosition, true)
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [projectMenuOpen, updateProjectMenuPosition])

  useEffect(() => {
    if (!projectName) {
      setProjectMenuOpen(false)
    }
  }, [projectName])

  const runPlanStart = useCallback(async () => {
    if (!chatId) {
      onPlanStart?.('')
      return
    }
    try {
      const result = await PlanStart(chatId) as Record<string, unknown>
      if (result?.success && result?.plan_file_path) {
        onPlanStart?.(result.plan_file_path as string)
      }
    } catch (e) {
      console.error('Failed to start plan mode:', e)
    }
  }, [chatId, onPlanStart])

  const runPlanSubmit = useCallback(async () => {
    if (!chatId) {
      onPlanSubmit?.()
      return
    }
    try {
      await PlanSubmit(chatId)
      onPlanSubmit?.()
    } catch (e) {
      console.error('Failed to submit plan mode:', e)
    }
  }, [chatId, onPlanSubmit])

  const handleTogglePlanMode = useCallback(async () => {
    if (planModeSwitching) return
    setPlanModeSwitching(true)
    try {
      if (planModeActive) {
        await runPlanSubmit()
      } else {
        await runPlanStart()
      }
    } finally {
      setPlanModeSwitching(false)
    }
  }, [runPlanStart, runPlanSubmit, planModeActive, planModeSwitching])

  const handlePlanSubmit = useCallback(async () => {
    if (planModeSwitching) return
    setPlanModeSwitching(true)
    try {
      await runPlanSubmit()
    } finally {
      setPlanModeSwitching(false)
      setPlusMenuOpen(false)
    }
  }, [runPlanSubmit, planModeSwitching])

  const inputRef = useRef<HTMLDivElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const containerRef = useRef<HTMLDivElement>(null)

  const setEditorMessage = useCallback((nextMessage: string, caretOffset = nextMessage.length) => {
    setMessage(nextMessage)
    const editor = inputRef.current
    if (!editor) return

    renderEditorContent(editor, nextMessage, skills)
    requestAnimationFrame(() => {
      if (!inputRef.current || document.activeElement !== inputRef.current) return
      setEditorCaretOffset(inputRef.current, Math.min(caretOffset, nextMessage.length))
      scrollEditorCaretIntoView(inputRef.current)
    })
  }, [skills])

  const restorePastedTextAttachment = useCallback((attachment: Attachment) => {
    if (!attachment.pastedText) return
    const editorValue = inputRef.current ? serializeEditor(inputRef.current) : message
    const prefix = editorValue.trim().length > 0 ? `${editorValue.replace(/\s+$/, '')}\n\n` : ''
    const nextMessage = `${prefix}${attachment.pastedText}`
    removeAttachment(attachment.id)
    setEditorMessage(nextMessage)
    requestAnimationFrame(() => {
      inputRef.current?.focus()
      if (inputRef.current) {
        scrollEditorCaretIntoView(inputRef.current)
      }
    })
  }, [message, removeAttachment, setEditorMessage])

  // Prefill input from rewind — sets message text and focuses the editor
  const prevDefaultInputRef = useRef<string | undefined>(undefined)
  useEffect(() => {
    if (defaultInput && defaultInput !== prevDefaultInputRef.current) {
      setEditorMessage(defaultInput)
      requestAnimationFrame(() => {
        if (!inputRef.current) return
        inputRef.current.focus()
        setEditorCaretOffset(inputRef.current, defaultInput.length)
        scrollEditorCaretIntoView(inputRef.current)
      })
      onDefaultInputConsumed?.()
    }
    prevDefaultInputRef.current = defaultInput
  }, [defaultInput, onDefaultInputConsumed, setEditorMessage])

  const hasMessage = message.trim().length > 0 || attachments.length > 0
  const shouldShowSend = hasMessage && !isListening && !isLoading

  const stopSpeechRecognition = useCallback(() => {
    keepListeningRef.current = false
    if (restartSpeechTimerRef.current !== null) {
      window.clearTimeout(restartSpeechTimerRef.current)
      restartSpeechTimerRef.current = null
    }

    const recognition = recognitionRef.current
    if (!recognition) {
      setIsListening(false)
      return
    }

    recognition.onend = null
    recognition.onerror = null
    recognition.onresult = null
    try {
      recognition.stop()
    } catch (error) {
      console.error('Failed to stop speech recognition:', error)
    }
    recognitionRef.current = null
    setIsListening(false)
  }, [])

  const startSpeechRecognition = useCallback(async () => {
    const Recognition = window.SpeechRecognition || window.webkitSpeechRecognition
    if (!Recognition || disabled || isLoading) {
      setSpeechError(Recognition ? null : t('speech.unsupported'))
      return
    }

    setSpeechError(null)
    setIsListening(true)
    keepListeningRef.current = true
    carriedSpeechTextRef.current = message.trimStart()
    latestSpeechTextRef.current = carriedSpeechTextRef.current

    try {
      const stream = await navigator.mediaDevices?.getUserMedia?.({ audio: true })
      stream?.getTracks().forEach((track) => track.stop())
    } catch (error) {
      console.error('Microphone permission failed:', error)
      setSpeechError(t('speech.error'))
      keepListeningRef.current = false
      setIsListening(false)
      return
    }

    if (!keepListeningRef.current) return

    const startRecognitionSession = () => {
      if (!keepListeningRef.current) return

      const recognition = new Recognition()
      recognition.continuous = true
      recognition.interimResults = true
      recognition.lang = i18n.resolvedLanguage || i18n.language || 'en-US'
      recognitionRef.current = recognition

      recognition.onresult = (event) => {
        let sessionTranscript = ''
        for (let i = 0; i < event.results.length; i += 1) {
          sessionTranscript += event.results[i][0]?.transcript ?? ''
        }
        const base = carriedSpeechTextRef.current
        const nextText = `${base}${base && sessionTranscript ? ' ' : ''}${sessionTranscript}`.trimStart()
        latestSpeechTextRef.current = nextText
        setEditorMessage(nextText)
      }

      recognition.onerror = (event) => {
        console.error('Speech recognition failed:', event.error)
        recognitionRef.current = null
        if (event.error === 'not-allowed' || event.error === 'service-not-allowed') {
          setSpeechError(t('speech.error'))
          keepListeningRef.current = false
          setIsListening(false)
        }
      }

      recognition.onend = () => {
        recognitionRef.current = null
        if (!keepListeningRef.current) {
          setIsListening(false)
          return
        }

        carriedSpeechTextRef.current = latestSpeechTextRef.current
        restartSpeechTimerRef.current = window.setTimeout(() => {
          restartSpeechTimerRef.current = null
          startRecognitionSession()
        }, 150)
      }

      try {
        recognition.start()
      } catch (error) {
        console.error('Failed to start speech recognition:', error)
        setSpeechError(t('speech.error'))
        recognitionRef.current = null
        keepListeningRef.current = false
        setIsListening(false)
      }
    }

    startRecognitionSession()
  }, [disabled, i18n.language, i18n.resolvedLanguage, isLoading, message, setEditorMessage, t])

  const handleSpeechToggle = useCallback(() => {
    if (isListening) {
      stopSpeechRecognition()
      return
    }
    startSpeechRecognition()
  }, [isListening, startSpeechRecognition, stopSpeechRecognition])

  useEffect(() => {
    return () => {
      stopSpeechRecognition()
    }
  }, [stopSpeechRecognition])

  useEffect(() => {
    activeSkillTokenRef.current = activeSkillToken
  }, [activeSkillToken])

  const updateActiveSkillToken = useCallback((value: string, cursorOffset: number) => {
    const token = findActiveSkillToken(value, cursorOffset)
    if (!isSameActiveSkillToken(activeSkillTokenRef.current, token)) {
      setSelectedIndex(0)
    }
    activeSkillTokenRef.current = token
    setActiveSkillToken(token)
    setIsMenuOpen(Boolean(token))
    return token
  }, [])

  const replaceActiveTokenWithText = useCallback((text: string) => {
    const editor = inputRef.current
    const token = activeSkillTokenRef.current
    if (!editor || !token) return

    const selection = window.getSelection()
    const tokenStart = findDomPositionForOffset(editor, token.start)
    const tokenEnd = findDomPositionForOffset(editor, token.end)
    const range = document.createRange()
    range.setStart(tokenStart.node, tokenStart.offset)
    range.setEnd(tokenEnd.node, tokenEnd.offset)
    range.deleteContents()

    if (text) {
      const textNode = document.createTextNode(text)
      range.insertNode(textNode)
      range.setStartAfter(textNode)
    }
    range.collapse(true)
    selection?.removeAllRanges()
    selection?.addRange(range)
    editor.normalize()

    const nextValue = serializeEditor(editor)
    setMessage(nextValue)
    setActiveSkillToken(null)
    activeSkillTokenRef.current = null
    setIsMenuOpen(false)
    requestAnimationFrame(() => {
      editor.focus()
      setEditorCaretOffset(editor, token.start + text.length)
      scrollEditorCaretIntoView(editor)
    })
  }, [])

  const clearActiveCommandToken = useCallback(() => {
    replaceActiveTokenWithText('')
  }, [replaceActiveTokenWithText])

  const showStatusToast = useCallback(() => {
    const modelLabel = selectedModel || pendingModel || t('commandMenu.statusDefaultModel', { defaultValue: 'default model' })
    const profileLabel = t(`permissionProfile.${permissionProfile}`)
    const taskCount = todos.filter((todo) => todo.status !== 'completed' && todo.status !== 'cancelled').length
    const projectLabel = projectName || t('noProjectNeeded')
    toast.info(t('commandMenu.statusToast', {
      defaultValue: 'Model: {{model}} · Permissions: {{profile}} · Tasks: {{tasks}} · Project: {{project}}',
      model: modelLabel,
      profile: profileLabel,
      tasks: taskCount,
      project: projectLabel,
    }))
  }, [pendingModel, permissionProfile, projectName, selectedModel, t, todos, toast])

  const runCompactCommand = useCallback(async () => {
    if (!chatId) {
      toast.warning(t('commandMenu.compactNoChat', { defaultValue: 'Start a chat before compacting context.' }))
      return
    }
    try {
      const result = await CompactChat(chatId) as Record<string, unknown>
      if (result?.success) {
        const saved = typeof result.tokensSaved === 'number' ? result.tokensSaved : 0
        toast.success(t('commandMenu.compactSuccess', {
          defaultValue: 'Context compacted. Saved about {{count}} tokens.',
          count: saved,
        }))
      } else {
        toast.error(String(result?.error || t('commandMenu.compactFailed', { defaultValue: 'Context compaction failed.' })))
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('commandMenu.compactFailed', { defaultValue: 'Context compaction failed.' }))
    }
  }, [chatId, t, toast])

  const showMCPStatus = useCallback(async () => {
    try {
      const servers = await ListMCPServers(chatId || '', '') as Array<{ state?: string; enabled?: boolean; toolCount?: number; resourceCount?: number; promptCount?: number }>
      const connected = servers.filter((server) => server.state === 'connected').length
      const enabled = servers.filter((server) => server.enabled).length
      const tools = servers.reduce((sum, server) => sum + (server.toolCount || 0), 0)
      const resources = servers.reduce((sum, server) => sum + (server.resourceCount || 0), 0)
      const prompts = servers.reduce((sum, server) => sum + (server.promptCount || 0), 0)
      toast.info(t('commandMenu.mcpToast', {
        defaultValue: '{{connected}}/{{enabled}} servers connected · {{tools}} tools · {{resources}} resources · {{prompts}} prompts',
        connected,
        enabled,
        tools,
        resources,
        prompts,
      }))
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('commandMenu.mcpFailed', { defaultValue: 'Failed to load MCP status.' }))
    }
  }, [chatId, t, toast])

  const showTasksToast = useCallback(() => {
    const remaining = todos.filter((todo) => todo.status !== 'completed' && todo.status !== 'cancelled')
    if (remaining.length === 0) {
      toast.info(t('todoProgress.empty'))
      return
    }
    const first = remaining[0]
    toast.info(t('commandMenu.tasksToast', {
      defaultValue: '{{count}} active tasks · Next: {{next}}',
      count: remaining.length,
      next: first.content,
    }))
  }, [t, todos, toast])

  const runClearCommand = useCallback(async () => {
    if (!chatId) {
      toast.warning(t('commandMenu.clearNoChat', { defaultValue: 'Start a chat before clearing.' }))
      return
    }
    try {
      const result = await onClearChat?.(chatId)
      if (result) {
        toast.success(t('commandMenu.clearSuccess', { defaultValue: 'Chat context cleared.' }))
      } else {
        toast.error(t('commandMenu.clearFailed', { defaultValue: 'Failed to clear chat.' }))
      }
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('commandMenu.clearFailed', { defaultValue: 'Failed to clear chat.' }))
    }
  }, [chatId, onClearChat, t, toast])

  const commandActions: CommandMenuAction[] = [
    {
      type: 'action',
      id: 'status',
      title: t('commandMenu.status', { defaultValue: 'Status' }),
      description: t('commandMenu.statusDesc', { defaultValue: 'Show chat, model, permission, and task status' }),
      icon: Activity,
      keywords: ['status', '状态', 'chat', 'session'],
      onSelect: showStatusToast,
    },
    {
      type: 'action',
      id: 'compact',
      title: t('commandMenu.compact', { defaultValue: 'Compact' }),
      description: t('commandMenu.compactDesc', { defaultValue: 'Compress this chat context' }),
      icon: Archive,
      rightLabel: chatId ? undefined : t('commandMenu.needsChat', { defaultValue: 'needs chat' }),
      keywords: ['compact', 'compress', '压缩', '上下文'],
      onSelect: runCompactCommand,
    },
    {
      type: 'action',
      id: 'clear',
      title: t('commandMenu.clear', { defaultValue: 'Clear' }),
      description: t('commandMenu.clearDesc', { defaultValue: 'Clear this chat context and start fresh' }),
      icon: Trash2,
      rightLabel: chatId ? undefined : t('commandMenu.needsChat', { defaultValue: 'needs chat' }),
      keywords: ['clear', 'reset', '清除', '重置', '清空'],
      onSelect: () => {
        if (!chatId) {
          toast.warning(t('commandMenu.clearNoChat', { defaultValue: 'Start a chat before clearing.' }))
          return
        }
        setClearConfirmOpen(true)
      },
    },
    ...(!imMode ? [{
      type: 'action',
      id: 'plan-mode',
      title: t('commandMenu.planMode', { defaultValue: 'Plan Mode' }),
      description: planModeActive
        ? t('commandMenu.planModeStopDesc', { defaultValue: 'Submit and leave planning mode' })
        : t('commandMenu.planModeStartDesc', { defaultValue: 'Start read-only planning before editing' }),
      icon: ClipboardList,
      rightLabel: planModeActive ? t('commandMenu.on', { defaultValue: 'on' }) : t('commandMenu.off', { defaultValue: 'off' }),
      keywords: ['plan', '计划', 'planning'],
      onSelect: handleTogglePlanMode,
    } as CommandMenuAction] : []),
    {
      type: 'action',
      id: 'mcp',
      title: t('commandMenu.mcp', { defaultValue: 'MCP' }),
      description: t('commandMenu.mcpDesc', { defaultValue: 'Show MCP server and capability status' }),
      icon: Boxes,
      keywords: ['mcp', 'server', 'tool', 'resource'],
      onSelect: showMCPStatus,
    },
    {
      type: 'action',
      id: 'tasks',
      title: t('commandMenu.tasks', { defaultValue: 'Tasks' }),
      description: t('commandMenu.tasksDesc', { defaultValue: 'Show current session task progress' }),
      icon: CheckCircle2,
      rightLabel: String(todos.filter((todo) => todo.status !== 'completed' && todo.status !== 'cancelled').length),
      keywords: ['tasks', 'todo', '待办', '任务'],
      onSelect: showTasksToast,
    },
  ]

  const commandMenuItems: CommandMenuItem[] = activeSkillToken
    ? (() => {
      const query = activeSkillToken.partial.toLowerCase()
      const matches = (value: string | undefined) => (value || '').toLowerCase().includes(query)
      const actionItems = commandActions
        .filter((action) => (
          matches(action.title) ||
          matches(action.description) ||
          action.keywords?.some(matches)
        ))
      const skillItems = skills
        .filter((skill) => (
          matches(skill.name) ||
          matches(skill.description)
        ))
        .map((skill): CommandMenuItem => ({ type: 'skill', skill }))
      return [
        ...actionItems,
        ...skillItems,
      ]
    })()
    : []

  useEffect(() => {
    setSelectedIndex((index) => {
      if (commandMenuItems.length === 0) return 0
      return Math.min(index, commandMenuItems.length - 1)
    })
  }, [commandMenuItems.length])

  const handleMessageChange = useCallback((newMessage: string, cursorOffset?: number) => {
    const editor = inputRef.current
    const nextCursor = cursorOffset ?? (editor ? getEditorSelectionOffsets(editor)?.start : undefined) ?? newMessage.length
    setMessage(newMessage)
    updateActiveSkillToken(newMessage, nextCursor)
  }, [updateActiveSkillToken])

  const syncEditorMessage = useCallback((editor: HTMLDivElement) => {
    const nextValue = getNormalizedEditorValue(editor)
    handleMessageChange(nextValue, nextValue.length === 0 ? 0 : getEditorSelectionOffsets(editor)?.start ?? nextValue.length)

    if (nextValue.length === 0 && document.activeElement === editor) {
      requestAnimationFrame(() => {
        if (document.activeElement === editor) {
          setEditorCaretOffset(editor, 0)
          scrollEditorCaretIntoView(editor)
        }
      })
    }

    if (nextValue.length > 0 && document.activeElement === editor) {
      requestAnimationFrame(() => {
        scrollEditorCaretIntoView(editor)
      })
    }
  }, [handleMessageChange])

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) {
        setIsMenuOpen(false)
      }
    }

    if (isMenuOpen) {
      document.addEventListener('mousedown', handleClickOutside)
    }

    return () => {
      document.removeEventListener('mousedown', handleClickOutside)
    }
  }, [isMenuOpen])

  useEffect(() => {
    const input = inputRef.current
    if (!input) return

    input.style.height = 'auto'

    const computedStyle = window.getComputedStyle(input)
    const lineHeight = parseFloat(computedStyle.lineHeight) || 20

    const maxHeight = lineHeight * MAX_VISIBLE_LINES
    const nextHeight = Math.min(input.scrollHeight, maxHeight)
    input.style.height = `${Math.max(lineHeight, nextHeight)}px`
    input.style.overflowY = input.scrollHeight > maxHeight ? 'auto' : 'hidden'
    scrollEditorCaretIntoView(input)
  }, [message])

  useEffect(() => {
    const editor = inputRef.current
    if (!editor || document.activeElement === editor) return
    if (serializeEditor(editor) === message) return
    renderEditorContent(editor, message, skills)
  }, [message, skills])

  const handleSelectSkill = useCallback((skill: SkillDefinition) => {
    const editor = inputRef.current
    if (!activeSkillToken || !editor) return

    const selection = window.getSelection()
    const tokenStart = findDomPositionForOffset(editor, activeSkillToken.start)
    const tokenEnd = findDomPositionForOffset(editor, activeSkillToken.end)
    const range = document.createRange()
    range.setStart(tokenStart.node, tokenStart.offset)
    range.setEnd(tokenEnd.node, tokenEnd.offset)
    range.deleteContents()

    const tokenNode = createSkillTokenElement(skill.name)
    const trailingSpace = document.createTextNode(' ')
    range.insertNode(trailingSpace)
    range.insertNode(tokenNode)
    range.setStartAfter(trailingSpace)
    range.collapse(true)
    selection?.removeAllRanges()
    selection?.addRange(range)
    editor.normalize()

    const nextValue = serializeEditor(editor)
    setMessage(nextValue)
    setActiveSkillToken(null)
    activeSkillTokenRef.current = null
    setIsMenuOpen(false)
    requestAnimationFrame(() => {
      editor.focus()
      setEditorCaretOffset(editor, activeSkillToken.start + skill.name.length + 2)
      scrollEditorCaretIntoView(editor)
    })
  }, [activeSkillToken, message])

  const handleSelectCommandMenuItem = useCallback((item: CommandMenuItem) => {
    if (item.type === 'skill') {
      handleSelectSkill(item.skill)
      return
    }

    clearActiveCommandToken()
    void item.onSelect()
  }, [clearActiveCommandToken, handleSelectSkill])

  function deleteSelectedSkillToken(e: React.KeyboardEvent<HTMLDivElement>) {
    if (e.key !== 'Backspace' && e.key !== 'Delete') {
      return false
    }

    const editor = e.currentTarget
    const selection = window.getSelection()
    if (!selection || selection.rangeCount === 0) return false

    const range = selection.getRangeAt(0)
    if (!range.collapsed || !editor.contains(range.startContainer)) return false

    const container = range.startContainer
    const offset = range.startOffset
    let token: HTMLElement | null = null

    if (container.nodeType === Node.ELEMENT_NODE) {
      const parent = container as HTMLElement
      const candidateIndex = e.key === 'Backspace' ? offset - 1 : offset
      const candidate = parent.childNodes[candidateIndex]
      if (candidate instanceof HTMLElement && candidate.matches(SKILL_TOKEN_SELECTOR)) {
        token = candidate
      }
    }

    if (!token && container.nodeType === Node.TEXT_NODE && container.parentElement) {
      const text = container.textContent ?? ''
      if (e.key === 'Backspace' && (offset === 0 || (offset > 0 && /^\s+$/.test(text.slice(0, offset))))) {
        const previous = container.previousSibling
        if (previous instanceof HTMLElement && previous.matches(SKILL_TOKEN_SELECTOR)) token = previous
      }
      if (e.key === 'Delete' && offset === text.length) {
        const next = container.nextSibling
        if (next instanceof HTMLElement && next.matches(SKILL_TOKEN_SELECTOR)) token = next
      }
    }

    if (!token) {
      return false
    }

    e.preventDefault()
    const caretOffset = getEditorOffset(editor, token.parentNode ?? editor, Array.prototype.indexOf.call((token.parentNode ?? editor).childNodes, token))
    const adjacentSpace = token.nextSibling
    if (adjacentSpace?.nodeType === Node.TEXT_NODE && adjacentSpace.textContent?.startsWith(' ')) {
      adjacentSpace.textContent = adjacentSpace.textContent.slice(1)
    }
    token.remove()
    editor.normalize()
    const nextValue = serializeEditor(editor)
    handleMessageChange(nextValue, caretOffset)
    requestAnimationFrame(() => {
      editor.focus()
      setEditorCaretOffset(editor, caretOffset)
      scrollEditorCaretIntoView(editor)
    })
    return true
  }

  function handleKeyDown(e: React.KeyboardEvent<HTMLDivElement>) {
    const native = e.nativeEvent as KeyboardEvent
    if (isComposing || native.isComposing || e.key === 'Process' || native.keyCode === 229) {
      return
    }

    if (deleteSelectedSkillToken(e)) {
      return
    }

    if (isMenuOpen && commandMenuItems.length > 0) {
      switch (e.key) {
        case 'ArrowDown':
          e.preventDefault()
          setSelectedIndex((prev) => Math.min(prev + 1, commandMenuItems.length - 1))
          return
        case 'ArrowUp':
          e.preventDefault()
          setSelectedIndex((prev) => Math.max(prev - 1, 0))
          return
        case 'Enter':
          e.preventDefault()
          handleSelectCommandMenuItem(commandMenuItems[selectedIndex])
          return
        case 'Escape':
          e.preventDefault()
          setActiveSkillToken(null)
          setIsMenuOpen(false)
          return
      }
    }

    if (e.key === 'Enter' && e.shiftKey) {
      e.preventDefault()
      insertPlainTextAtSelection(e.currentTarget, '\n')
      syncEditorMessage(e.currentTarget)
      return
    }

    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      if (!disabled && modelValid) {
        handleSubmit()
      }
    }
  }

  function handleKeyUp(e: React.KeyboardEvent<HTMLDivElement>) {
    const native = e.nativeEvent as KeyboardEvent
    if (isComposing || native.isComposing || e.key === 'Process' || native.keyCode === 229) {
      return
    }
    if (SKILL_MENU_CONTROL_KEYS.has(e.key)) {
      return
    }
    syncEditorMessage(e.currentTarget)
  }

  async function handleSubmit() {
    if (disabled || !modelValid) return

    stopSpeechRecognition()

    const editorValue = inputRef.current ? serializeEditor(inputRef.current) : message
    const fullMessage = editorValue.trim()

    if (!fullMessage && attachments.length === 0) return

    onSend(fullMessage, attachments, selectedModel || pendingModel || undefined, permissionProfileReady ? permissionProfile : imMode ? 'autoReview' : undefined)
    setMessage('')
    if (inputRef.current) {
      inputRef.current.textContent = ''
    }
    setActiveSkillToken(null)
    setIsMenuOpen(false)
    attachments.forEach((att) => {
      if (att.preview?.startsWith('blob:')) {
        URL.revokeObjectURL(att.preview)
      }
    })
    setAttachments([])
  }

  const handleModelChange = useCallback((modelName: string) => {
    setSelectedModel(modelName)
    onPendingModelChange?.(chatId ? null : modelName)
  }, [chatId, onPendingModelChange])

  const handlePermissionProfileChange = useCallback((profile: string) => {
    setPermissionProfile(profile)
    setPermissionProfileReady(true)
    onPermissionProfileChange?.(profile)
  }, [onPermissionProfileChange])

  const handleValidityChange = useCallback((valid: boolean) => {
    setModelValid(valid)
  }, [])

  const resetQueuedDrag = useCallback(() => {
    draggedQueuedIdRef.current = null
    queuedDropTargetRef.current = null
    setDraggingQueuedId(null)
    setQueuedDropTarget(null)
  }, [])

  const handleQueuedDragStart = useCallback((event: React.DragEvent, id: string) => {
    draggedQueuedIdRef.current = id
    queuedDropTargetRef.current = null
    setDraggingQueuedId(id)
    setQueuedDropTarget(null)
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', id)
  }, [])

  const handleQueuedDragOver = useCallback((event: React.DragEvent<HTMLDivElement>, targetId: string) => {
    const draggedId = draggedQueuedIdRef.current
    if (!draggedId || !onReorderQueuedMessage) return

    event.preventDefault()
    event.dataTransfer.dropEffect = 'move'

    const rect = event.currentTarget.getBoundingClientRect()
    const placement: 'before' | 'after' = event.clientY > rect.top + rect.height / 2 ? 'after' : 'before'
    const draggedIndex = queuedMessages.findIndex((message) => message.id === draggedId)
    const targetIndex = queuedMessages.findIndex((message) => message.id === targetId)
    const draggedMessage = draggedIndex >= 0 ? queuedMessages[draggedIndex] : undefined
    const targetMessage = targetIndex >= 0 ? queuedMessages[targetIndex] : undefined
    const insertionIndex = placement === 'after' ? targetIndex + 1 : targetIndex

    if (
      draggedIndex < 0 ||
      targetIndex < 0 ||
      draggedMessage?.source === 'im' ||
      targetMessage?.source === 'im' ||
      insertionIndex === draggedIndex ||
      insertionIndex === draggedIndex + 1
    ) {
      queuedDropTargetRef.current = null
      setQueuedDropTarget(null)
      return
    }

    const nextTarget = { targetId, placement }
    queuedDropTargetRef.current = nextTarget
    setQueuedDropTarget((current) => (
      current?.targetId === targetId && current.placement === placement
        ? current
        : nextTarget
    ))
  }, [onReorderQueuedMessage, queuedMessages])

  const handleQueuedDrop = useCallback((event: React.DragEvent) => {
    event.preventDefault()
    event.stopPropagation()

    const draggedId = draggedQueuedIdRef.current
    const target = queuedDropTargetRef.current
    if (draggedId && target && onReorderQueuedMessage) {
      onReorderQueuedMessage(draggedId, target.targetId, target.placement)
    }
    resetQueuedDrag()
  }, [onReorderQueuedMessage, resetQueuedDrag])

  useEffect(() => {
    setSelectedModel(null)
    setPermissionProfileReady(false)
  }, [chatId])

  const canSend = hasMessage && !disabled && !isLoading && modelValid
  const canUseSpeech = isListening || (!disabled && modelValid && speechSupported)
  const hasIMQueuedMessages = queuedMessages.some((queued) => queued.source === 'im')
  const reorderableQueuedCount = queuedMessages.filter((queued) => queued.source !== 'im').length
  const recentProjects = projects.slice(0, 2)
  const submitWillQueue = Boolean(isLoading && shouldShowSend)
  const primaryButtonLabel = submitWillQueue
    ? t('queueMessage', { defaultValue: 'Queue message' })
    : isLoading
      ? t('stop')
      : shouldShowSend
        ? t('send')
        : isListening
          ? t('speech.stop')
          : speechSupported
            ? t('speech.start')
            : t('speech.unsupported')
  const primaryButtonTitle = speechError && !shouldShowSend && !isLoading ? speechError : primaryButtonLabel
  const queuedDropInsertionIndex = queuedDropTarget
    ? (() => {
      const targetIndex = queuedMessages.findIndex((message) => message.id === queuedDropTarget.targetId)
      if (targetIndex < 0) return null
      return queuedDropTarget.placement === 'after' ? targetIndex + 1 : targetIndex
    })()
    : null
  const skillMenuAnchor = inputShellRef.current ?? containerRef.current
  const skillMenuStyle = (() => {
    if (!skillMenuAnchor || typeof window === 'undefined') {
      return { width: 'min(100%, calc(100vw - 24px))' }
    }

    const rect = skillMenuAnchor.getBoundingClientRect()
    return {
      left: rect.left,
      bottom: window.innerHeight - rect.top + 6,
      width: rect.width,
    }
  })()

  return (
    <div onPaste={handlePaste}>
      {previewImage && (
        <ImagePreview
          src={previewImage.src}
          alt={previewImage.name}
          onClose={() => setPreviewImage(null)}
        />
      )}
      <ConfirmDialog
        open={clearConfirmOpen}
        title={t('commandMenu.clearConfirmTitle', { defaultValue: 'Clear chat context?' })}
        description={t('commandMenu.clearConfirmDesc', { defaultValue: 'This permanently deletes this chat\'s messages and context and cannot be undone.' })}
        confirmLabel={t('commandMenu.clear', { defaultValue: 'Clear' })}
        onConfirm={() => { setClearConfirmOpen(false); void runClearCommand() }}
        onCancel={() => setClearConfirmOpen(false)}
      />
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {projectMenuOpen && projectMenuPosition && (
            <AnimatedFloatingMenu
              ref={projectMenuRef}
              className='fixed z-[9999] rounded-[11px] border border-[#ececec] bg-white px-[14px] pb-[9px] pt-[12px] shadow-[0_3px_11px_rgba(0,0,0,0.12)]'
              style={{ left: projectMenuPosition.left, top: projectMenuPosition.top, width: projectMenuPosition.width }}
            >
              <div className='mb-[7px] text-[10.5px] font-normal leading-[14px] text-[#b2b2b2]'>
                {t('recentProjects')}
              </div>
              <div className='max-h-[67px] overflow-y-auto'>
                {recentProjects.length === 0 ? (
                  <div className='flex h-[22px] items-center text-[10.5px] font-normal text-[#8b8b8b]'>{t('noProjects')}</div>
                ) : (
                  recentProjects.map((project) => (
                    <button
                      key={project.id}
                      type='button'
                      onClick={() => handleSelectProject(project)}
                      aria-pressed={project.id === pendingProjectId}
                      className='flex h-[32px] w-full items-center gap-[10px] overflow-visible rounded-md text-left text-[13.5px] font-normal leading-[18px] text-[#202020] transition-colors hover:bg-[#f7f7f7]'
                    >
                      <Folder className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />
                      <span className='min-w-0 flex-1 truncate leading-[18px]'>{displayPathLabel(project.name, project.path)}</span>
                    </button>
                  ))
                )}
              </div>
              <div className='mt-[1.5px] border-t border-[#e5e5e5] pt-[3px]'>
                <button
                  type='button'
                  onClick={handleCreatePendingProject}
                  disabled={isCreatingProject || !onCreatePendingProject}
                  className='flex h-[32px] w-full items-center gap-[10px] overflow-visible rounded-md text-left text-[13px] font-normal leading-[18px] text-[#202020] transition-colors hover:bg-[#f7f7f7] disabled:cursor-not-allowed disabled:opacity-60'
                >
                  <FolderPlus className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />
                  <span className='min-w-0 flex-1 truncate leading-[18px]'>{t('addProject')}</span>
                </button>
                <button
                  type='button'
                  onClick={handleClearProject}
                  aria-pressed={!pendingProjectId}
                  className='flex h-[32px] w-full items-center gap-[10px] overflow-visible rounded-md text-left text-[13px] font-normal leading-[18px] text-[#202020] transition-colors hover:bg-[#f7f7f7]'
                >
                  <FolderX className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />
                  <span className='min-w-0 flex-1 truncate leading-[18px]'>{t('noProjectNeeded')}</span>
                </button>
              </div>
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body,
      )}
      {typeof document !== 'undefined' && createPortal(
        <AnimatePresence>
          {isMenuOpen && commandMenuItems.length > 0 && (
            <AnimatedFloatingMenu
              ref={menuRef}
              className='fixed z-[9999]'
              style={skillMenuStyle}
            >
              <SkillMenu
                items={commandMenuItems}
                selectedIndex={selectedIndex}
                onSelect={handleSelectCommandMenuItem}
              />
            </AnimatedFloatingMenu>
          )}
        </AnimatePresence>,
        document.body,
      )}
      <div>
        <div className='relative'>
          {/* 外层容器 - 大圆角背景 */}
          <div
            ref={inputShellRef}
            className={cn(
              'rounded-3xl transition-colors duration-200',
              queuedMessages.length > 0 ? 'bg-transparent' : 'bg-muted/100',
            )}
          >
            {queuedMessages.length > 0 && (
              <div className='mx-[12px] -mb-3 rounded-[18px] border border-[#e8edf3] bg-[#fbfcfd] px-3 pb-5 pt-3 shadow-[0_10px_30px_rgba(15,23,42,0.08)]'>
                <div className='mb-2 flex min-w-0 items-center gap-2 px-1'>
                  <span className='grid h-6 w-6 shrink-0 place-items-center rounded-lg bg-[#eef5ff] text-[#2878d8]'>
                    {hasIMQueuedMessages ? (
                      <MessageCircle className='h-3.5 w-3.5' strokeWidth={1.9} />
                    ) : (
                      <ListTodo className='h-3.5 w-3.5' strokeWidth={1.9} />
                    )}
                  </span>
                  <div className='flex min-w-0 flex-1 items-center gap-2'>
                    <span className='shrink-0 text-[13px] font-semibold leading-5 text-[#202020]'>
                      {hasIMQueuedMessages ? t('queuedIMTitle', { defaultValue: 'Phone queue' }) : t('queuedTitle', { defaultValue: 'Queued' })}
                    </span>
                    <span className='shrink-0 rounded-full bg-[#eef1f4] px-1.5 py-0.5 text-[10px] font-medium leading-none text-[#68717d]'>
                      {t('queuedCount', { count: queuedMessages.length, defaultValue: `${queuedMessages.length}` })}
                    </span>
                    <span className='min-w-0 truncate text-[12px] leading-5 text-[#8a929c]'>
                      {isLoading
                        ? (hasIMQueuedMessages
                            ? t('queuedIMSubtitleRunning', { defaultValue: 'Phone messages waiting for the current reply' })
                            : t('queuedSubtitleRunning', { defaultValue: 'Sends after current reply' }))
                        : t('queuedSubtitleIdle', { defaultValue: 'Ready to send' })}
                    </span>
                  </div>
                </div>
                <div
                  className='chat-input-scroll relative flex max-h-[172px] flex-col gap-1 overflow-y-auto overscroll-contain pr-1'
                  onDragOver={(event) => {
                    if (draggedQueuedIdRef.current) event.preventDefault()
                  }}
                  onDragLeave={(event) => {
                    if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                      queuedDropTargetRef.current = null
                      setQueuedDropTarget(null)
                    }
                  }}
                  onDrop={handleQueuedDrop}
                >
                    {queuedDropInsertionIndex !== null && (
                      <div
                        className='pointer-events-none absolute left-2 right-2 z-10 h-[2px] rounded-full bg-[#2f7dff]'
                        style={{ top: `${queuedDropInsertionIndex * 36 - 4}px` }}
                      />
                    )}
                    {queuedMessages.map((queued, index) => {
                      const label = queued.content.trim() || queued.attachments[0]?.name || t('queuedAttachment', { defaultValue: 'Attachment' })
                      const isDragging = draggingQueuedId === queued.id
                      const canGuide = isLoading && queued.attachments.length === 0 && queued.content.trim().length > 0 && Boolean(onGuideQueuedMessage)
                      const guidancePending = queued.guidanceStatus === 'pending'
                      const guidanceApplied = queued.guidanceStatus === 'applied'
                      const isIMQueued = queued.source === 'im'
                      const showGuidanceControl = !isIMQueued && (canGuide || guidancePending || guidanceApplied)
                      const sourceLabel = isIMQueued
                        ? (queued.senderName || queued.channel || t('queuedIMSource', { defaultValue: 'Phone' }))
                        : ''
                      const guidanceLabel = guidanceApplied
                        ? t('queuedGuidanceApplied', { defaultValue: 'Guidance applied' })
                        : guidancePending
                          ? t('queuedGuidancePending', { defaultValue: 'Guiding...' })
                          : t('guideQueuedMessageShort', { defaultValue: 'Guide' })
                      const guidanceTooltip = guidanceApplied
                        ? t('queuedGuidanceApplied', { defaultValue: 'Guidance applied' })
                        : guidancePending
                          ? t('queuedGuidancePending', { defaultValue: 'Guiding...' })
                          : t('guideQueuedMessage', { defaultValue: 'Guide current run' })
                      return (
                        <div key={queued.id} className='relative'>
                          <div
                            onDragOver={(event) => handleQueuedDragOver(event, queued.id)}
                            onDragEnd={resetQueuedDrag}
                            className={cn(
                              'flex min-h-8 items-center gap-2 rounded-xl border border-[#eef1f4] bg-white px-2 py-1 text-sm text-[#606060] shadow-[0_1px_2px_rgba(15,23,42,0.035)] transition-[background-color,opacity,box-shadow,border-color]',
                              'hover:border-[#e0e6ee] hover:bg-[#f8fafc]',
                              isDragging && 'opacity-50 shadow-[0_6px_18px_rgba(15,23,42,0.08)]',
                              guidanceApplied && 'bg-[#f3f8ff] text-[#2f7dff]',
                            )}
                          >
                            <span className='grid h-5 min-w-5 shrink-0 place-items-center rounded-md bg-[#f0f3f6] px-1 text-[10px] font-semibold leading-none text-[#737d88]'>
                              {index + 1}
                            </span>
                            <CornerDownRight className='h-3.5 w-3.5 shrink-0 text-[#a1a8b0]' />
                            <span className='min-w-0 flex-1 truncate text-[13px] font-medium leading-[18px] text-[#555555]'>{label}</span>
                            {index === 0 && (
                              <span className='hidden shrink-0 rounded-md bg-[#eef5ff] px-1.5 py-0.5 text-[10px] font-medium leading-none text-[#2878d8] sm:inline-flex'>
                                {t('queuedNext', { defaultValue: 'Next' })}
                              </span>
                            )}
                            {isIMQueued && sourceLabel && (
                              <span className='hidden max-w-[112px] shrink-0 truncate rounded-md bg-[#f0f3f6] px-1.5 py-0.5 text-[10px] font-medium leading-none text-[#68717d] sm:inline-block'>
                                {sourceLabel}
                              </span>
                            )}
                            {queued.attachments.length > 0 && (
                              <span className='shrink-0 rounded-md bg-[#f6f6f6] px-1.5 py-0.5 text-[11px] text-[#888888]'>
                                +{queued.attachments.length}
                              </span>
                            )}
                            {showGuidanceControl && (
                              <Tooltip
                                content={guidanceTooltip}
                                position='top'
                                containerClassName='shrink-0'
                              >
                                <button
                                  type='button'
                                  aria-label={guidanceTooltip}
                                  disabled={!canGuide || guidancePending || guidanceApplied}
                                  onClick={() => onGuideQueuedMessage?.(queued.id)}
                                  className={cn(
                                    'inline-flex h-5 shrink-0 items-center gap-1 rounded-md px-1.5 text-[11px] font-medium leading-5 transition-colors',
                                    guidanceApplied
                                      ? 'cursor-default bg-[#eaf5ef] text-[#1f7a4d]'
                                      : guidancePending
                                        ? 'cursor-default bg-[#f3f3f3] text-[#8a8a8a] opacity-80'
                                        : 'text-[#666666] hover:bg-[#eeeeee]',
                                  )}
                                >
                                  {guidanceApplied && <CheckCircle2 className='h-3 w-3 shrink-0' strokeWidth={2} />}
                                  <span className='whitespace-nowrap'>{guidanceLabel}</span>
                                </button>
                              </Tooltip>
                            )}
                            {!isIMQueued && (
                              <>
                                <Tooltip content={t('reorderQueuedMessage', { defaultValue: 'Drag to reorder queued message' })} position='top' containerClassName='shrink-0'>
                                  <button
                                    type='button'
                                    draggable={reorderableQueuedCount > 1 && Boolean(onReorderQueuedMessage) && !guidancePending && !guidanceApplied}
                                    aria-label={t('reorderQueuedMessage', { defaultValue: 'Drag to reorder queued message' })}
                                    onDragStart={(event) => handleQueuedDragStart(event, queued.id)}
                                    onDragEnd={resetQueuedDrag}
                                    className={cn(
                                      'no-drag grid h-5 w-5 shrink-0 place-items-center rounded-md text-[#9a9a9a] transition-colors hover:bg-[#eeeeee] hover:text-[#666666]',
                                      guidancePending || guidanceApplied ? 'cursor-default opacity-45' : 'cursor-grab active:cursor-grabbing',
                                    )}
                                  >
                                    <GripVertical className='h-3.5 w-3.5' />
                                  </button>
                                </Tooltip>
                                <Tooltip content={t('removeQueuedMessage', { defaultValue: 'Remove queued message' })} position='top' containerClassName='shrink-0'>
                                  <button
                                    type='button'
                                    aria-label={t('removeQueuedMessage', { defaultValue: 'Remove queued message' })}
                                    disabled={guidancePending || guidanceApplied}
                                    onClick={() => onRemoveQueuedMessage?.(queued.id)}
                                    className={cn(
                                      'grid h-5 w-5 shrink-0 place-items-center rounded-md text-[#9a9a9a] transition-colors hover:bg-[#eeeeee] hover:text-[#666666]',
                                      (guidancePending || guidanceApplied) && 'cursor-default opacity-45 hover:bg-transparent',
                                    )}
                                  >
                                    <X className='h-3.5 w-3.5' />
                                  </button>
                                </Tooltip>
                              </>
                            )}
                          </div>
                        </div>
                      )
                    })}
                  </div>
              </div>
            )}
            <div className={cn(
              'relative rounded-3xl border border-[#e5e5e5] bg-background transition-colors duration-200',
              queuedMessages.length > 0
                ? 'z-[1] shadow-[0_14px_20px_-20px_rgba(15,23,42,0.38)]'
                : 'shadow-[0_1px_2px_rgba(15,23,42,0.055),0_8px_22px_rgba(15,23,42,0.08)]',
            )}>
              {attachments.length > 0 && (
                <div className='flex max-w-full gap-2 overflow-x-auto px-4 pb-0 pt-2.5'>
                  {attachments.map((att) => (
                    <div key={att.id} className='group relative flex-shrink-0'>
                      {att.pastedText ? (
                        <PastedTextAttachmentCard
                          attachment={att}
                          onRestore={() => restorePastedTextAttachment(att)}
                          onRemove={() => removeAttachment(att.id)}
                          restoreLabel={t('pasteText.showInTextbox', { defaultValue: 'Show in text box' })}
                          metaLabel={t('pasteText.meta', {
                            defaultValue: '{{chars}} chars · {{size}}',
                            chars: formatCount(att.pastedText.length),
                            size: formatBytes(att.size),
                          })}
                        />
                      ) : att.type.startsWith('image/') && att.preview ? (
                        <button
                          type='button'
                          onClick={() => setPreviewImage({ src: att.preview!, name: att.name })}
                          className='h-14 w-14 overflow-hidden rounded-xl border border-border bg-muted/30 transition-opacity hover:opacity-90'
                        >
                          <img src={att.preview} alt={att.name} className='h-full w-full object-cover' />
                        </button>
                      ) : (
                        <FileAttachmentCard
                          name={att.name}
                          mimeType={att.type}
                          sizeBytes={att.size}
                          onRemove={() => removeAttachment(att.id)}
                          compact
                          variant='input'
                        />
                      )}
                      {att.type.startsWith('image/') && (
                        <button
                          type='button'
                          onClick={() => removeAttachment(att.id)}
                          className='absolute -right-1.5 -top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-foreground/85 text-background opacity-0 shadow-sm transition-opacity group-hover:opacity-100'
                        >
                          <X className='h-3 w-3' />
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
              <div
                ref={containerRef}
                className={cn(
                  'min-w-0 px-4 py-[14px] flex items-center gap-2 flex-wrap',
                  welcomeLayout && 'min-h-[76px] items-start',
                )}
              >
                <div className='relative min-h-[22px] w-full'>
                  <div
                    ref={inputRef}
                    role='textbox'
                    aria-label={t('placeholder')}
                    aria-multiline='true'
                    contentEditable={!disabled}
                    data-placeholder={t('placeholder')}
                    spellCheck={false}
                    suppressContentEditableWarning
                    onInput={(e) => {
                      if (isComposing || (e.nativeEvent as InputEvent).isComposing) return
                      syncEditorMessage(e.currentTarget)
                    }}
                    onClick={(e) => {
                      const value = serializeEditor(e.currentTarget)
                      updateActiveSkillToken(value, getEditorSelectionOffsets(e.currentTarget)?.start ?? value.length)
                    }}
                    onPaste={(e) => {
                      const text = e.clipboardData.getData('text/plain')
                      if (!text) return
                      if (addPastedTextAttachment(text)) {
                        e.preventDefault()
                        return
                      }
                      e.preventDefault()
                      insertPlainTextAtSelection(e.currentTarget, text)
                      syncEditorMessage(e.currentTarget)
                    }}
                    onFocus={(e) => {
                      const value = serializeEditor(e.currentTarget)
                      updateActiveSkillToken(value, getEditorSelectionOffsets(e.currentTarget)?.start ?? value.length)
                    }}
                    onKeyUp={handleKeyUp}
                    onKeyDown={handleKeyDown}
                    onCompositionStart={() => setIsComposing(true)}
                    onCompositionEnd={(e) => {
                      setIsComposing(false)
                      syncEditorMessage(e.currentTarget)
                    }}
                    className={cn(
                      'chat-input-scroll block min-h-[22px] w-full bg-transparent p-0 text-sm leading-[22px] text-foreground focus-visible:outline-none',
                      'whitespace-pre-wrap break-words empty:before:pointer-events-none empty:before:text-muted-foreground/60 empty:before:content-[attr(data-placeholder)]',
                      disabled && 'cursor-not-allowed opacity-50',
                      'chat-input-visible-scroll',
                    )}
                  />
                </div>
              </div>
              <div className='h-12 px-4 flex items-center justify-between gap-2'>
                <div className='flex items-center gap-1'>
                  <button
                    ref={plusButtonRef}
                    type='button'
                    aria-label='More actions'
                    onClick={() => setPlusMenuOpen(!plusMenuOpen)}
                    className='grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-transparent text-[#6c6c6c] transition-colors hover:bg-[#f5f5f5] hover:text-[#6c6c6c] focus-visible:outline-none active:bg-[#f1f1f1]'
                  >
                    <span className='relative block h-[17px] w-[17px]' aria-hidden='true'>
                      <span className='absolute left-[2px] top-[8px] h-px w-[13px] rounded-full bg-current' />
                      <span className='absolute left-[8px] top-[2px] h-[13px] w-px rounded-full bg-current' />
                    </span>
                  </button>
                  {typeof document !== 'undefined' && createPortal(
                    <AnimatePresence>
                      {plusMenuOpen && (
                        <AnimatedFloatingMenu
                          ref={plusMenuRef}
                          className='fixed z-50 w-fit min-w-[138px] rounded-[11px] border border-[#ececec] bg-white px-[8px] py-[8px] shadow-[0_3px_11px_rgba(0,0,0,0.12)]'
                          style={getFloatingMenuPosition(plusButtonRef.current, {
                            estimatedHeight: 84,
                            estimatedWidth: 148,
                          })}
                        >
                          <label
                            htmlFor={fileInputId}
                            className='flex h-[32px] min-w-full cursor-pointer items-center gap-[8px] rounded-md px-[6px] text-left text-[13px] font-normal leading-[18px] text-[#202020] transition-colors hover:bg-[#f7f7f7]'
                          >
                            <Paperclip className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />
                            <span className='whitespace-nowrap leading-[18px]'>{t('addPhotoOrFile')}</span>
                          </label>
                          {!imMode && (
                            <>
                              <div className='my-[5px] h-px bg-[#e5e5e5]' />
                              <button
                                type='button'
                                onClick={handleTogglePlanMode}
                                disabled={planModeSwitching}
                                aria-pressed={Boolean(planModeActive)}
                                className='flex h-[32px] min-w-full items-center gap-[8px] rounded-md px-[6px] text-left text-[13px] font-normal leading-[18px] text-[#202020] transition-colors hover:bg-[#f7f7f7] disabled:cursor-default disabled:opacity-70'
                              >
                                <ListTodo className='h-[16px] w-[16px] shrink-0 text-[#6c6c6c]' strokeWidth={1.9} />
                                <span className='whitespace-nowrap leading-[18px]'>{t('enterPlan')}</span>
                                <span
                                  className={cn(
                                    'ml-auto',
                                    'relative h-[20px] w-[36px] shrink-0 rounded-full transition-colors',
                                    planModeActive ? 'bg-[#3395ff]' : 'bg-[#e2e2e2]',
                                  )}
                                  aria-hidden='true'
                                >
                                  <span
                                    className={cn(
                                      'absolute top-[2px] h-[16px] w-[16px] rounded-full bg-white shadow-[0_1px_4px_rgba(0,0,0,0.18)] transition-transform',
                                      planModeActive ? 'translate-x-[18px]' : 'translate-x-[2px]',
                                    )}
                                  />
                                </span>
                              </button>
                            </>
                          )}
                        </AnimatedFloatingMenu>
                      )}
                    </AnimatePresence>,
                    document.body,
                  )}
                  <input
                    ref={fileInputRef}
                    id={fileInputId}
                    type='file'
                    className='pointer-events-none absolute h-px w-px opacity-0'
                    tabIndex={-1}
                    multiple
                    onChange={handleFileChange}
                  />
                  <PermissionProfileSelector
                    chatId={chatId}
                    disabled={disabled}
                    onProfileChange={handlePermissionProfileChange}
                    pendingProfile={imMode ? 'autoReview' : !chatId ? permissionProfile : undefined}
                    allowedProfiles={imMode ? IM_ALLOWED_PROFILES : undefined}
                  />
                  {planModeActive && !imMode && (
                    <>
                      <div className='mx-[3px] h-[20px] w-px bg-[#e5e5e5]' />
                      <button
                        type='button'
                        onClick={handlePlanSubmit}
                        disabled={planModeSwitching}
                        className='group inline-flex h-8 items-center gap-[6px] rounded-md px-[6px] text-[13px] font-normal leading-[18px] text-[#8c8c8c] transition-colors hover:bg-[#f5f5f5] hover:text-[#6c6c6c] disabled:cursor-default disabled:opacity-70'
                      >
                        <ListTodo className='h-[16px] w-[16px] shrink-0 group-hover:hidden' strokeWidth={1.9} />
                        <X className='hidden h-[16px] w-[16px] shrink-0 group-hover:block' strokeWidth={1.9} />
                        <span className='whitespace-nowrap'>{t('planTag')}</span>
                      </button>
                    </>
                  )}
                  <InputTodoButton todos={todos} />
                </div>
                <div className='flex items-center gap-2'>
                  <ModelSelector chatId={chatId} disabled={disabled || isLoading} pendingModel={pendingModel || undefined} onModelChange={handleModelChange} onValidityChange={handleValidityChange} onNavigateToSettings={onNavigateToSettings} />
                  {isLoading && shouldShowSend && onStop && (
                    <Tooltip content={t('stop')} position='top' containerClassName='shrink-0'>
                      <button
                        type='button'
                        aria-label={t('stop')}
                        onClick={onStop}
                        className='inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-[#f1f3f5] text-[#4b5563] transition-colors hover:bg-[#e7eaee] hover:text-[#111827]'
                      >
                        <span className='h-2.5 w-2.5 rounded-[2px] bg-current' />
                      </button>
                    </Tooltip>
                  )}
                  <Tooltip content={primaryButtonTitle} position='top' containerClassName='shrink-0'>
                    <button
                      type='button'
                      aria-label={primaryButtonLabel}
                      onClick={isLoading && !shouldShowSend ? onStop : shouldShowSend ? handleSubmit : handleSpeechToggle}
                      disabled={isLoading && !shouldShowSend ? !onStop : shouldShowSend ? !canSend : !canUseSpeech}
                      className={cn(
                        'w-7 h-7 rounded-full transition-all duration-200 inline-flex items-center justify-center shadow-md hover:shadow-lg',
                        isLoading && !shouldShowSend
                          ? 'bg-black text-white hover:bg-black'
                          : shouldShowSend && canSend
                            ? 'bg-black text-white hover:bg-black hover:-translate-y-0.5'
                            : isListening
                              ? 'bg-black text-white hover:bg-black'
                              : canUseSpeech
                                ? 'bg-muted text-foreground hover:bg-muted/80'
                                : 'bg-muted text-muted-foreground cursor-not-allowed'
                      )}
                    >
                      {isLoading && !shouldShowSend ? (
                        <span className='w-2.5 h-2.5 rounded-[2px] bg-white animate-pulse' />
                      ) : shouldShowSend ? (
                        <ArrowUp className='w-5 h-5' strokeWidth={1} />
                      ) : (
                        <Mic className={cn('w-3.5 h-3.5', isListening && 'animate-pulse')} />
                      )}
                    </button>
                  </Tooltip>
                </div>
              </div>
            </div>
            
            {/* 文件夹部分 */}
            {showProjectSelector && (
              <div className='px-[19px] py-[12px]'>
                <button
                  ref={projectButtonRef}
                  type='button'
                  onClick={toggleProjectMenu}
                  className='flex max-w-full items-center gap-[9px] rounded-md text-[#6c6c6c] transition-colors hover:text-foreground'
                  aria-expanded={projectMenuOpen}
                >
                  <Folder className='h-[16px] w-[16px] shrink-0' strokeWidth={1.9} />
                  <span className='truncate text-[13.5px] font-normal leading-[18px]'>{projectName || t('selectFolder')}</span>
                  <ChevronDown
                    className={cn('h-[12px] w-[12px] shrink-0 text-[#a8a8a8] transition-transform', projectMenuOpen && 'rotate-180')}
                    strokeWidth={1.9}
                  />
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
