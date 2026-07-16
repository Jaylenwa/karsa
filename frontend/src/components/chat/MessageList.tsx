import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ArrowDown, Copy, Check, Undo2, FileText, ChevronDown, X, Sparkles, KeyRound, Smartphone, Pencil } from 'lucide-react'
import { motion, AnimatePresence } from 'motion/react'
import type {
  Message,
  CompactMarker,
  StreamBlock,
  SkillDefinition,
  MessageAttachment,
  ProjectInfo,
  TodoItem,
} from '@/services/types'
import type { Attachment, PendingFileAttachment, QueuedChatMessage } from './ChatInput'
import { ChatRendererEngine } from '../markdown'
import { ErrorBoundary } from '../ErrorBoundary'
import { formatSkillDisplayName, parseSkillTokens } from '@/utils/skillParser'
import { ChatInput } from './ChatInput'
import { OverlayScrollbar } from '../ui/OverlayScrollbar'
import { ImagePreview } from '../ui/ImagePreview'
import { FileAttachmentCard } from '../ui/FileAttachmentCard'
import { Tooltip } from '../ui/tooltip'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { getCachedRewindDiffStats, getRewindDiffStats, type IMReadiness, type RewindDiffLine, type RewindDiffStats, type RewindFileDiffStat, type RewindMode } from '@/services/api'

const BOTTOM_STICKINESS_THRESHOLD = 48
const USER_SCROLL_DELTA_THRESHOLD = 2
const USER_MESSAGE_COLLAPSE_LINE_THRESHOLD = 8
const USER_MESSAGE_COLLAPSE_CHAR_THRESHOLD = 700
const USER_MESSAGE_COLLAPSED_MAX_HEIGHT = USER_MESSAGE_COLLAPSE_LINE_THRESHOLD * 22

function renderUserSkillInlineParts(content: string, skills: SkillDefinition[]) {
  const tokens = parseSkillTokens(content)
  if (tokens.length === 0) return content

  const parts: ReactNode[] = []
  let cursor = 0

  tokens.forEach((token) => {
    const skill = skills.find((item) => item.name === token.name)
    if (!skill) {
      return
    }

    if (token.start > cursor) {
      parts.push(content.slice(cursor, token.start))
    }

    const hasFollowingSpace = content[token.end] === ' '
    parts.push(
      <span
        key={`skill-${token.start}-${skill.name}`}
        className="mr-[4px] inline-flex items-center gap-[6px] align-middle text-[#1f7fe5]"
      >
        <Sparkles className="h-[16px] w-[16px] shrink-0" strokeWidth={1.8} />
        <span className="font-medium">{formatSkillDisplayName(skill.name)}</span>
      </span>
    )
    cursor = token.end + (hasFollowingSpace ? 1 : 0)
  })

  if (cursor < content.length) {
    parts.push(content.slice(cursor))
  }

  return parts.length > 0 ? parts : content
}

interface MessageListProps {
  messages: Message[]
  compactMarker?: CompactMarker
  isLoading: boolean
  copiedId: string | null
  onCopy: (text: string, id: string) => void
  skills?: SkillDefinition[]
  onResolveApproval?: (toolUseId: string, decision: 'allow' | 'allow_session' | 'deny') => void
  onApprovePlan?: (id: string) => void
  onRejectPlan?: (id: string) => void
  onResolveAskUser?: (id: string, answers: Record<string, string>) => void
  onSend: (message: string, attachments: Attachment[], model?: string, permissionProfile?: string) => void
  onStop?: () => void
  onEditAndResend?: (messageId: string, newText: string) => void
  disabled?: boolean
  chatId?: string
  onNavigateToSettings?: () => void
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
  onOpenFile?: (path: string) => void
  onOpenSubAgent?: (agentId: string, info?: { agentType?: string; description?: string; status?: string }) => void
  subAgentStatuses?: Record<string, string | undefined>
  pendingFileAttachment?: PendingFileAttachment | null
  onPendingFileAttachmentConsumed?: () => void
  onRewind?: (messageId: string, mode: RewindMode) => Promise<boolean>
  rewindStatuses?: Record<string, RewindMode>
  rewindDiffVersion?: number
  defaultInput?: string
  onDefaultInputConsumed?: () => void
  queuedMessages?: QueuedChatMessage[]
  todos?: TodoItem[]
  onRemoveQueuedMessage?: (id: string) => void
  onReorderQueuedMessage?: (draggedId: string, targetId: string, placement: 'before' | 'after') => void
  onGuideQueuedMessage?: (id: string) => void
  // The IM chat is a fixed sandbox session: it should always render the
  // normal conversation layout (input docked at the bottom, no project/folder
  // selector) even when empty, instead of the centered "new chat" welcome screen.
  dockedInputOnly?: boolean
  imReadiness?: IMReadiness
  onOpenPhonePairing?: () => void
}

function TypewriterText({ text }: { text: string }) {
  return (
    <span
      className="inline-block animate-[reveal_0.3s_ease-out_forwards]"
      style={{ clipPath: 'inset(0 100% 0 0)' }}
    >
      {text}
    </span>
  )
}

function getOrderedStreamBlocks(message: Message): StreamBlock[] {
  if (message.streamBlocks && message.streamBlocks.length > 0) {
    const hasTextBlock = message.streamBlocks.some((block) => block.type === 'text')
    if (hasTextBlock || !message.content) {
      return message.streamBlocks
    }

    return [
      ...message.streamBlocks,
      {
        id: `${message.id}-fallback-text`,
        type: 'text',
        textKind: 'response',
        content: message.content,
      },
    ]
  }

  const legacyThinking = (message.thinkingBlocks || []).map((block) => ({
    ...block,
    type: 'text' as const,
  }))
  const legacyTools = (message.toolCallBlocks || []).map((block) => ({
    ...block,
    type: 'tool_call' as const,
  }))

  const legacyText = message.content
    ? [{
      id: `${message.id}-legacy-text`,
      type: 'text' as const,
      textKind: 'response' as const,
      content: message.content,
    }]
    : []

  return [...legacyThinking, ...legacyTools, ...legacyText]
}

function CompactionBoundary() {
  return (
    <ChatRendererEngine
      blocks={[{
        id: 'compact-boundary',
        type: 'context_compaction',
        status: 'completed',
      }]}
      isStreaming={false}
    />
  )
}

function AssistantMessage({ message, copiedId, onCopy, isStreaming, permissionProfile, onResolveApproval, onApprovePlan, onRejectPlan, onResolveAskUser, onOpenFile, onOpenSubAgent, subAgentStatuses, changeSummary, processedOpen, onProcessedOpenChange }: {
  message: Message
  copiedId: string | null
  onCopy: (text: string, id: string) => void
  isStreaming: boolean
  permissionProfile: string
  onResolveApproval?: (toolUseId: string, decision: 'allow' | 'allow_session' | 'deny') => void
  onApprovePlan?: (id: string) => void
  onRejectPlan?: (id: string) => void
  onResolveAskUser?: (id: string, answers: Record<string, string>) => void
  onOpenFile?: (path: string) => void
  onOpenSubAgent?: (agentId: string, info?: { agentType?: string; description?: string; status?: string }) => void
  subAgentStatuses?: Record<string, string | undefined>
  changeSummary?: ReactNode
  processedOpen?: boolean
  onProcessedOpenChange?: (open: boolean) => void
}) {
  const orderedBlocks = getOrderedStreamBlocks(message)
  const hasContent = !!message.content || (message.streamBlocks?.some(b => b.type === 'text') ?? false)
  const showMeta = !isStreaming && hasContent

  const copyContent = message.content || orderedBlocks.filter(b => b.type === 'text').map(b => b.content).join('\n') || ''

  return (
    <div className="group w-full min-w-0 overflow-x-hidden">
      <ErrorBoundary
        fallback={
          <div className="text-sm text-muted-foreground italic">
            Failed to render message
          </div>
        }
      >
        <ChatRendererEngine blocks={orderedBlocks} isStreaming={isStreaming} processingDurationMs={message.processingDurationMs} permissionProfile={permissionProfile} onResolveApproval={onResolveApproval} onApprovePlan={onApprovePlan} onRejectPlan={onRejectPlan} onResolveAskUser={onResolveAskUser} onOpenFile={onOpenFile} onOpenSubAgent={onOpenSubAgent} subAgentStatuses={subAgentStatuses} processedOpen={processedOpen} onProcessedOpenChange={onProcessedOpenChange} />
      </ErrorBoundary>

      {changeSummary}

      {showMeta && (
        <div className="mt-2 flex h-6 items-center gap-2 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
          <span className="text-[10px] text-muted-foreground">
            {new Date(message.timestamp).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
          </span>
          <button
            type="button"
            onClick={() => onCopy(copyContent, message.id)}
            className="grid h-6 w-6 shrink-0 place-items-center rounded-lg text-muted-foreground"
          >
            {copiedId === message.id ? (
              <Check className="block h-3 w-3 transform-none text-green-500 transition-none" />
            ) : (
              <Copy className="block h-3 w-3 transform-none transition-none" />
            )}
          </button>
        </div>
      )}
    </div>
  )
}

interface UserMessageProps {
  message: Message
  copiedId: string | null
  onCopy: (text: string, id: string) => void
  skills?: SkillDefinition[]
  canEdit?: boolean
  onEditSend?: (newText: string) => void
  onRewindTurn?: () => Promise<boolean>
}

function UserMessage({ message, copiedId, onCopy, skills = [], canEdit = false, onEditSend, onRewindTurn }: UserMessageProps) {
  const { t } = useTranslation('chat')
  const displayContent = message.originalInput || message.content
  const [previewImage, setPreviewImage] = useState<{ src: string; name: string } | null>(null)
  const [expanded, setExpanded] = useState(false)
  const [isEditing, setIsEditing] = useState(false)
  const [editText, setEditText] = useState(displayContent)
  const [confirmRewind, setConfirmRewind] = useState(false)
  const [rewindBusy, setRewindBusy] = useState(false)
  const editTextareaRef = useRef<HTMLTextAreaElement>(null)

  const attachments = message.attachments || []
  const imageAttachments = attachments.filter((att) => att.kind === 'image')
  const fileAttachments = attachments.filter((att) => att.kind === 'file')
  const previewImageAttachments = imageAttachments.filter((att) => Boolean(att.dataUrl))
  const pendingImageAttachments = imageAttachments.filter((att) => !att.dataUrl)
  const hasAttachments = attachments.length > 0
  const lineCount = displayContent ? displayContent.split('\n').length : 0
  const shouldCollapse = Boolean(displayContent) && (
    lineCount > USER_MESSAGE_COLLAPSE_LINE_THRESHOLD ||
    displayContent.length > USER_MESSAGE_COLLAPSE_CHAR_THRESHOLD
  )
  const contentExpanded = !shouldCollapse || expanded
  const hasTextContent = Boolean(displayContent)

  const startEditing = useCallback(() => {
    setEditText(displayContent)
    setIsEditing(true)
  }, [displayContent])

  const cancelEditing = useCallback(() => {
    setIsEditing(false)
  }, [])

  const submitEdit = useCallback(() => {
    const trimmed = editText.trim()
    if (!trimmed) return
    setIsEditing(false)
    onEditSend?.(trimmed)
  }, [editText, onEditSend])

  useEffect(() => {
    if (!isEditing) return
    const el = editTextareaRef.current
    if (!el) return
    el.focus()
    el.setSelectionRange(0, el.value.length)
  }, [isEditing])

  useEffect(() => {
    if (!isEditing) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        cancelEditing()
      } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault()
        submitEdit()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [isEditing, cancelEditing, submitEdit])

  return (
    <div className="group flex flex-col items-end">
      {previewImage && (
        <ImagePreview
          src={previewImage.src}
          alt={previewImage.name}
          onClose={() => setPreviewImage(null)}
        />
      )}
      {!isEditing && (
        <div className="flex w-full max-w-[min(78%,40rem)] min-w-0 flex-col items-end gap-2">
          {hasAttachments && (
            <div className="flex max-w-full flex-wrap justify-end gap-2">
              {previewImageAttachments.map((img: MessageAttachment) => (
                <button
                  key={img.id}
                  type="button"
                  onClick={() => setPreviewImage({ src: img.dataUrl!, name: img.name })}
                  className="h-28 w-28 shrink-0 overflow-hidden rounded-2xl border border-border bg-muted/30 shadow-sm transition-opacity hover:opacity-90"
                >
                  <img src={img.dataUrl} alt={img.name} className="h-full w-full object-cover" />
                </button>
              ))}
              {[...pendingImageAttachments, ...fileAttachments].map((file: MessageAttachment) => (
                <FileAttachmentCard
                  key={file.id}
                  name={file.name}
                  mimeType={file.mimeType}
                  sizeBytes={file.sizeBytes}
                  compact
                />
              ))}
            </div>
          )}
          {displayContent && (
            <div className="max-w-full overflow-hidden rounded-2xl rounded-br-md bg-muted text-sm leading-[22px] text-foreground">
              <div
                className={cn(
                  'relative px-4 pt-3',
                  contentExpanded ? (shouldCollapse ? 'pb-9' : 'pb-3') : 'overflow-hidden pb-9'
                )}
                style={!contentExpanded ? { maxHeight: USER_MESSAGE_COLLAPSED_MAX_HEIGHT + 44 } : undefined}
              >
                <span className="block min-w-0 whitespace-pre-wrap break-words">
                  {renderUserSkillInlineParts(displayContent, skills)}
                </span>
                {shouldCollapse && !expanded && (
                  <div className="pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t from-muted via-muted/95 to-muted/0" />
                )}
                {shouldCollapse && (
                  <button
                    type="button"
                    onClick={() => setExpanded((open) => !open)}
                    className="absolute bottom-2 left-4 inline-flex h-6 items-center gap-1 rounded-md text-xs font-semibold text-muted-foreground transition-colors hover:text-foreground"
                    aria-expanded={expanded}
                  >
                    {expanded ? t('collapseUserMessage') : t('expandUserMessage')}
                    <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', expanded && 'rotate-180')} />
                  </button>
                )}
              </div>
            </div>
          )}
          <div className="relative flex h-6 items-center gap-2 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
          <span className="text-[10px] text-muted-foreground">
            {new Date(message.timestamp).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}
          </span>
          {hasTextContent && !isEditing && (
            <>
              <button
                type="button"
                onClick={() => onCopy(displayContent, message.id)}
                className="grid h-6 w-6 shrink-0 place-items-center rounded-lg text-muted-foreground"
              >
                {copiedId === message.id ? (
                  <Check className="block h-3 w-3 transform-none text-green-500 transition-none" />
                ) : (
                  <Copy className="block h-3 w-3 transform-none transition-none" />
                )}
              </button>
              {canEdit && onEditSend && (
                <Tooltip content={t('editUserMessage')} position="bottom">
                  <button
                    type="button"
                    onClick={startEditing}
                    className="grid h-6 w-6 shrink-0 place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground"
                  >
                    <Pencil className="block h-3 w-3 transform-none transition-none" />
                  </button>
                </Tooltip>
              )}
              {onRewindTurn && (
                confirmRewind ? (
                  <span className="inline-flex h-6 items-center gap-1 rounded-lg bg-muted/50 px-1">
                    <button
                      type="button"
                      onClick={async () => {
                        setRewindBusy(true)
                        try {
                          const ok = await onRewindTurn()
                          if (ok) setConfirmRewind(false)
                        } finally {
                          setRewindBusy(false)
                        }
                      }}
                      disabled={rewindBusy}
                      className="h-5 inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 text-[10px] font-semibold leading-none text-orange-600 transition-colors duration-150 hover:bg-orange-500/10 disabled:opacity-50"
                    >
                      <Undo2 className="block h-3 w-3 shrink-0" />
                      {t('userTurnRewindConfirm')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmRewind(false)}
                      disabled={rewindBusy}
                      className="h-5 shrink-0 rounded-md px-1.5 text-[10px] font-semibold text-muted-foreground transition-colors duration-150 hover:bg-background hover:text-foreground disabled:opacity-50"
                    >
                      {t('rewindCancel')}
                    </button>
                  </span>
                ) : (
                  <button
                    type="button"
                    onClick={() => setConfirmRewind(true)}
                    className="h-6 inline-flex shrink-0 items-center gap-1 rounded-lg px-2 text-[10px] font-medium leading-none text-muted-foreground transition-colors duration-150 hover:bg-muted/50 hover:text-foreground"
                  >
                    <Undo2 className="block h-3 w-3 shrink-0" />
                    {t('userTurnRewind')}
                  </button>
                )
              )}
            </>
          )}
        </div>
        </div>
      )}
      {isEditing && displayContent && (
        <div className="w-full overflow-hidden rounded-2xl rounded-br-md bg-muted text-sm leading-[22px] text-foreground">
          <div className="relative px-4 pt-3 pb-3">
            <textarea
              ref={editTextareaRef}
              value={editText}
              onChange={(e) => setEditText(e.target.value)}
              className="block w-full resize-none border-0 bg-transparent px-0 py-0 text-sm leading-[22px] text-foreground outline-none whitespace-pre-wrap break-words placeholder:text-muted-foreground overflow-y-auto"
              style={{ height: 120 }}
            />
            <div className="mt-2 flex items-center justify-end gap-2">
              <button
                type="button"
                onClick={cancelEditing}
                className="inline-flex h-7 items-center rounded-lg px-2.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
              >
                {t('editCancel')}
              </button>
              <button
                type="button"
                onClick={submitEdit}
                disabled={!editText.trim()}
                className="inline-flex h-7 items-center rounded-lg bg-foreground px-2.5 text-xs font-semibold text-background transition-opacity disabled:cursor-not-allowed disabled:opacity-40"
              >
                {t('editSend')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

function ToolMessage({ message }: { message: Message }) {
  const { t } = useTranslation('markdown')
  const [isOpen, setIsOpen] = useState(false)
  const name = message.toolName || 'Unknown Tool'
  let parsedArgs: Record<string, unknown>
  try {
    parsedArgs = JSON.parse(message.content)
  } catch {
    parsedArgs = {}
  }
  const skillName = parsedArgs.skill as string | undefined
  const label = name === 'Skill' && skillName ? skillName : null

  return (
    <div className="my-1.5">
      <button
        onClick={() => setIsOpen(!isOpen)}
        className="flex items-center gap-2 w-full text-left py-1"
      >
        <span className="text-[13px] font-mono tracking-tight text-muted-foreground/70">
          {name}
        </span>
        {label && (
          <span className="text-[12px] font-mono text-muted-foreground/45 truncate">
            {label}
          </span>
        )}
        <motion.span
          animate={{ rotate: isOpen ? 90 : 0 }}
          transition={{ duration: 0.15 }}
          className="text-muted-foreground/40 text-[10px] ml-0.5"
        >
          ▸
        </motion.span>
      </button>

      <AnimatePresence>
        {isOpen && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.4, 0, 0.2, 1] }}
            className="overflow-hidden relative pl-3.5"
          >
            <div className="absolute left-0 top-0 bottom-0 w-[2px] rounded-full bg-emerald-500/30" />
            <div className="py-2">
              <div className="text-[11px] font-mono text-muted-foreground/40 uppercase tracking-widest mb-1.5">
                {t('input')}
              </div>
              <pre className="text-[12px] font-mono text-muted-foreground/75 leading-relaxed overflow-x-auto whitespace-pre-wrap break-all bg-muted/30 rounded-md px-3 py-2.5 border border-border/30">
                {JSON.stringify(parsedArgs, null, 2)}
              </pre>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}

function filePathOf(change: RewindFileDiffStat | string) {
  return typeof change === 'string' ? change : change.path
}

function fileOpenPathOf(change: RewindFileDiffStat | string) {
  return typeof change === 'string' ? change : change.fullPath || change.path
}

function fileInsertions(change: RewindFileDiffStat | string) {
  return typeof change === 'string' ? 0 : change.insertions || 0
}

function fileDeletions(change: RewindFileDiffStat | string) {
  return typeof change === 'string' ? 0 : change.deletions || 0
}

function fileChangeType(change: RewindFileDiffStat | string) {
  return typeof change === 'string' ? 'modify' : change.changeType || 'modify'
}

function diffLineClass(type: RewindDiffLine['type']) {
  if (type === 'add') return 'bg-green-500/10 text-green-700 dark:text-green-300'
  if (type === 'delete') return 'bg-red-500/10 text-red-700 dark:text-red-300'
  return 'bg-background text-foreground/75'
}

function diffGutterClass(type: RewindDiffLine['type']) {
  if (type === 'add') return 'bg-green-600'
  if (type === 'delete') return 'bg-red-600'
  return 'bg-transparent'
}

function diffLineNumber(line: RewindDiffLine) {
  return line.type === 'add' ? line.newLine : line.oldLine || line.newLine
}

type VisibleDiffRow =
  | { kind: 'line'; line: RewindDiffLine; sourceIndex: number }
  | { kind: 'gap'; key: string }

function visibleDiffRows(lines: RewindDiffLine[]) {
  const changed = lines
    .map((line, index) => line.type === 'add' || line.type === 'delete' ? index : -1)
    .filter((index) => index >= 0)
  if (changed.length === 0) return [] as VisibleDiffRow[]

  const ranges: Array<[number, number]> = []
  for (const index of changed) {
    const start = Math.max(0, index - 1)
    const end = Math.min(lines.length - 1, index + 1)
    const last = ranges[ranges.length - 1]
    if (last && start <= last[1] + 1) {
      last[1] = Math.max(last[1], end)
    } else {
      ranges.push([start, end])
    }
  }

  const rows: VisibleDiffRow[] = []
  ranges.forEach(([start, end], rangeIndex) => {
    if (rangeIndex > 0) rows.push({ kind: 'gap', key: `gap-${rangeIndex}-${start}` })
    for (let i = start; i <= end; i++) {
      rows.push({ kind: 'line', line: lines[i], sourceIndex: i })
    }
  })
  return rows
}

function WorkspaceChangeSummary({ chatId, userMessageId, rewindStatus, rewindDiffVersion = 0, onRewind, onOpenFile }: { chatId?: string; userMessageId?: string; rewindStatus?: RewindMode; rewindDiffVersion?: number; onRewind?: (messageId: string, mode: RewindMode) => Promise<boolean>; onOpenFile?: (path: string) => void }) {
  const { t } = useTranslation('chat')
  const [stats, setStats] = useState<RewindDiffStats | null | undefined>(() => (
    getCachedRewindDiffStats(chatId, userMessageId)
  ))
  const [expanded, setExpanded] = useState(false)
  const [expandedFile, setExpandedFile] = useState<string | null>(null)
  const [confirmRewind, setConfirmRewind] = useState(false)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let cancelled = false
    if (!chatId || !userMessageId) {
      setStats(null)
      return
    }
    const cachedStats = getCachedRewindDiffStats(chatId, userMessageId)
    if (cachedStats) {
      setStats(cachedStats)
      return
    }

    setStats(undefined)
    getRewindDiffStats(chatId, userMessageId)
      .then((next) => {
        if (!cancelled) setStats(next)
      })
      .catch(() => {
        if (!cancelled) setStats({ error: 'failed' })
      })
    return () => { cancelled = true }
  }, [chatId, userMessageId, rewindDiffVersion])

  const files = stats?.filesChanged || []
  const skipped = stats?.skipped || []
  const hasCodeContext = !stats?.error && (files.length > 0 || skipped.length > 0)
  const codeWasRewound = rewindStatus === 'code'
  const isVisible = stats !== undefined && !!(stats || onRewind) && hasCodeContext && !codeWasRewound

  if (stats === undefined) {
    return <div aria-hidden="true" className="mt-4 h-[7.75rem]" />
  }

  if (!isVisible) return null

  const visibleFiles = expanded ? files : files.slice(0, 4)
  const canCollapse = files.length > 4
  const canRewindCode = !!stats && !stats.error && files.length > 0
  const runRewind = async () => {
    if (!onRewind || !userMessageId) return
    setBusy(true)
    try {
      const ok = await onRewind(userMessageId, 'code')
      if (ok) {
        setConfirmRewind(false)
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-4 rounded-md border border-border bg-background shadow-sm overflow-hidden">
      <div className="flex items-center justify-between gap-3 px-4 py-3 border-b border-border/60">
        <div className="flex items-center gap-3 min-w-0">
          <div className="h-10 w-10 rounded-xl bg-muted flex items-center justify-center shrink-0">
            <FileText className="h-5 w-5 text-muted-foreground" />
          </div>
          <div className="min-w-0">
            <div className="text-sm font-semibold text-foreground">
              {t('changeSummaryTitle', { count: files.length })}
            </div>
            <div className="text-sm flex flex-wrap items-center gap-x-2 gap-y-0.5">
              <span className="text-green-600">+{stats?.insertions || 0}</span>
              <span className="text-red-600">-{stats?.deletions || 0}</span>
              {skipped.length > 0 && (
                <span className="text-xs text-muted-foreground">{t('changeSummarySkipped', { count: skipped.length })}</span>
              )}
            </div>
          </div>
        </div>
        <div className="shrink-0 flex items-center gap-3">
          <>
            {hasCodeContext && (canCollapse || skipped.length > 0) && (
              <button
                onClick={() => {
                  setConfirmRewind(false)
                  setExpanded(!expanded)
                }}
                className="h-8 px-2 inline-flex items-center gap-1 rounded-lg text-sm font-medium text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                aria-label={expanded ? t('changeSummaryShowLess') : t('changeSummaryDetails')}
              >
                <ChevronDown className={cn('h-4 w-4 transition-transform', expanded && 'rotate-180')} />
              </button>
            )}
            {onRewind && userMessageId && (
              <div className="inline-flex items-center gap-1">
                <button
                  type="button"
                  onClick={() => {
                    if (confirmRewind) {
                      runRewind()
                      return
                    }
                    setConfirmRewind(true)
                  }}
                  disabled={busy || !canRewindCode}
                  className={cn(
                    'h-8 px-2.5 inline-flex items-center gap-1.5 rounded-lg text-sm font-semibold transition-colors disabled:cursor-not-allowed disabled:opacity-40',
                    confirmRewind
                      ? 'bg-orange-500/10 text-orange-600 hover:bg-orange-500/15'
                      : 'text-foreground hover:bg-muted/60'
                  )}
                >
                  <Undo2 className="h-3.5 w-3.5" />
                  {confirmRewind ? t('changeSummaryConfirmUndo') : t('changeSummaryUndo')}
                </button>
                {confirmRewind && (
                  <button
                    type="button"
                    onClick={() => setConfirmRewind(false)}
                    disabled={busy}
                    className="h-8 w-8 inline-flex items-center justify-center rounded-lg text-muted-foreground hover:bg-muted/60 hover:text-foreground disabled:opacity-40"
                    aria-label={t('rewindCancel')}
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
            )}
          </>
        </div>
      </div>
      {hasCodeContext && (
      <div className="py-1">
        {visibleFiles.map((change) => {
          const path = filePathOf(change)
          const lines = typeof change === 'string' ? [] : change.lines || []
          const rows = visibleDiffRows(lines)
          const canShowDiff = lines.length > 0
          const fileExpanded = expandedFile === path
          const toggleFileDiff = () => {
            if (!canShowDiff) return
            setExpandedFile(fileExpanded ? null : path)
          }
          return (
            <div key={`${fileChangeType(change)}-${path}`} className="text-sm">
              <div
                role={canShowDiff ? 'button' : undefined}
                tabIndex={canShowDiff ? 0 : undefined}
                onClick={toggleFileDiff}
                onKeyDown={(event) => {
                  if (!canShowDiff) return
                  if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault()
                    toggleFileDiff()
                  }
                }}
                className={cn(
                  'flex items-start justify-between gap-4 px-4 py-2.5 transition-colors',
                  canShowDiff && 'cursor-pointer hover:bg-muted/35'
                )}
                aria-expanded={canShowDiff ? fileExpanded : undefined}
              >
                <div className="min-w-0 flex flex-1 text-left text-[15px]">
                  <Tooltip content={fileOpenPathOf(change)} position="bottom" containerClassName="min-w-0 max-w-full">
                    <button
                      type="button"
                      onClick={(event) => {
                        event.stopPropagation()
                        onOpenFile?.(fileOpenPathOf(change))
                      }}
                      disabled={!onOpenFile || fileChangeType(change) === 'delete'}
                      className={cn(
                        'min-w-0 max-w-full break-all rounded-sm leading-relaxed underline-offset-4 decoration-dashed decoration-1',
                        onOpenFile && fileChangeType(change) !== 'delete'
                          ? 'text-[rgb(51,156,255)] hover:underline'
                          : 'cursor-default text-foreground'
                      )}
                    >
                      {path}
                    </button>
                  </Tooltip>
                </div>
                <div className="shrink-0 flex items-center gap-2 pt-0.5">
                  <div className="tabular-nums text-[15px]">
                    <span className="text-green-600">+{fileInsertions(change)}</span>
                    <span className="mx-1 text-muted-foreground"> </span>
                    <span className="text-red-600">-{fileDeletions(change)}</span>
                  </div>
                  {canShowDiff && (
                    <button
                      type="button"
                      onClick={(event) => {
                        event.stopPropagation()
                        toggleFileDiff()
                      }}
                      className="h-6 w-6 inline-flex items-center justify-center rounded-md text-muted-foreground hover:bg-muted/60 hover:text-foreground"
                      aria-label={fileExpanded ? t('changeSummaryHideDiff') : t('changeSummaryShowDiff')}
                    >
                      <ChevronDown className={cn('h-4 w-4 transition-transform', fileExpanded && 'rotate-180')} />
                    </button>
                  )}
                </div>
              </div>
              {canShowDiff && (
                <div
                  aria-hidden={!fileExpanded}
                  className={cn(
                    'grid overflow-hidden transition-[grid-template-rows,opacity] duration-200 ease-out',
                    fileExpanded ? 'grid-rows-[1fr] opacity-100' : 'pointer-events-none grid-rows-[0fr] opacity-0'
                  )}
                >
                  <div className="min-h-0 overflow-hidden">
                    <div className="max-h-80 overflow-auto overscroll-contain font-mono text-[13px]">
                      <div className="min-w-max">
                        {rows.map((row) => {
                          if (row.kind === 'gap') {
                            return <div key={`${path}-${row.key}`} className="h-3 bg-muted/30" />
                          }
                          return (
                            <div key={`${path}-${row.sourceIndex}`} className={cn('grid grid-cols-[4px_2.5rem_1fr] leading-6', diffLineClass(row.line.type))}>
                              <span className={cn('w-1', diffGutterClass(row.line.type))} />
                              <span className="select-none border-r border-background pr-2 text-right text-muted-foreground/80">{diffLineNumber(row.line) || ''}</span>
                              <span className="whitespace-pre pl-2 pr-2.5">{row.line.content || ' '}</span>
                            </div>
                          )
                        })}
                      </div>
                      {typeof change !== 'string' && change.truncated && (
                        <div className="border-t border-border/50 px-4 py-2 text-xs text-muted-foreground">
                          {t('changeSummaryDiffTruncated')}
                        </div>
                      )}
                    </div>
                  </div>
                </div>
              )}
            </div>
          )
        })}
        {canCollapse && (
          <button
            onClick={() => setExpanded(!expanded)}
            className="mx-4 my-2 inline-flex items-center gap-1 text-sm font-medium text-foreground hover:text-[rgb(51,156,255)]"
          >
            {expanded ? t('changeSummaryShowLess') : t('changeSummaryShowMore', { count: files.length - 4 })}
          </button>
        )}
        {skipped.length > 0 && expanded && (
          <div className="mt-2 border-t border-border/50 px-4 pt-2 pb-3 space-y-1">
            <div className="text-[11px] font-semibold uppercase text-muted-foreground">{t('rewindSkipped')}</div>
            {skipped.slice(0, 8).map((item) => (
              <div key={`${item.type}-${item.path}-${item.reason}`} className="text-xs text-muted-foreground">
                <span className="text-foreground/80">{item.path}</span>
                <span className="ml-2">{item.message || item.reason}</span>
              </div>
            ))}
          </div>
        )}
      </div>
      )}
    </div>
  )
}

export function MessageList({ messages, compactMarker, isLoading, copiedId, onCopy, skills, onResolveApproval, onApprovePlan, onRejectPlan, onResolveAskUser, onSend, onStop, onEditAndResend, disabled, chatId, onNavigateToSettings, planModeActive, onPlanStart, onPlanSubmit, onClearChat, projectName, projects = [], pendingProjectId, onSwitchPendingProject, onClearPendingProject, onCreatePendingProject, onOpenFile, onOpenSubAgent, subAgentStatuses, pendingFileAttachment, onPendingFileAttachmentConsumed, onRewind, rewindStatuses = {}, rewindDiffVersion = 0, defaultInput, onDefaultInputConsumed, queuedMessages = [], todos = [], onRemoveQueuedMessage, onReorderQueuedMessage, onGuideQueuedMessage, dockedInputOnly, imReadiness, onOpenPhonePairing }: MessageListProps) {
  const { t } = useTranslation('chat')
  const containerRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const lastMessageIdRef = useRef<string | null>(null)
  const lastChatIdRef = useRef<string | undefined>(undefined)
  const shouldStickToBottomRef = useRef(true)
  const lastScrollTopRef = useRef(0)
  const lastScrollHeightRef = useRef(0)
  const prevMessagesLenRef = useRef(messages.length)
  const repaintSecondFrameRef = useRef(0)
  const smoothScrollToBottomRef = useRef(false)
  const smoothScrollFrameRef = useRef(0)
  const [permissionProfile, setPermissionProfile] = useState('default')
  const [pendingModel, setPendingModel] = useState<string | null>(null)
  const [processedOpenByMessageId, setProcessedOpenByMessageId] = useState<Record<string, boolean>>({})
  const [showScrollToBottom, setShowScrollToBottom] = useState(false)
  const [keepDockedEmptyInput, setKeepDockedEmptyInput] = useState(false)
  const hasMessages = messages.length > 0
  const shouldKeepDockedEmptyInput = keepDockedEmptyInput || !!defaultInput
  const shouldShowEmptyWelcome = !hasMessages && !isLoading && !dockedInputOnly && !shouldKeepDockedEmptyInput
  const messageTurnMeta = useMemo(() => {
    const meta: Record<string, { previousUserMessageId?: string; isTurnClosingAssistant: boolean }> = {}
    let previousUserMessageId: string | undefined

    for (const message of messages) {
      if (message.type === 'assistant') {
        meta[message.id] = {
          previousUserMessageId,
          isTurnClosingAssistant: false,
        }
      } else if (message.type === 'user') {
        previousUserMessageId = message.id
      }
    }

    let hasLaterAssistantBeforeUser = false
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      const message = messages[index]
      if (message.type === 'user') {
        hasLaterAssistantBeforeUser = false
        continue
      }
      if (message.type === 'assistant') {
        meta[message.id] = {
          ...(meta[message.id] || {}),
          isTurnClosingAssistant: !hasLaterAssistantBeforeUser,
        }
        hasLaterAssistantBeforeUser = true
      }
    }

    return meta
  }, [messages])

  const isNearBottom = useCallback((container: HTMLDivElement) => {
    const distanceToBottom = container.scrollHeight - container.scrollTop - container.clientHeight
    return distanceToBottom < BOTTOM_STICKINESS_THRESHOLD
  }, [])

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'auto') => {
    const container = containerRef.current
    if (!container) return

    if (smoothScrollFrameRef.current) {
      cancelAnimationFrame(smoothScrollFrameRef.current)
      smoothScrollFrameRef.current = 0
    }

    if (behavior === 'smooth') {
      smoothScrollToBottomRef.current = true
      setShowScrollToBottom(false)

      const startedAt = performance.now()
      const step = () => {
        const current = containerRef.current
        if (!current) {
          smoothScrollToBottomRef.current = false
          smoothScrollFrameRef.current = 0
          return
        }

        // Re-evaluate the target each frame so the animation also follows content
        // that streams in mid-scroll (e.g. the reply starting to arrive).
        const target = current.scrollHeight - current.clientHeight
        const distance = target - current.scrollTop
        const elapsed = performance.now() - startedAt

        if (Math.abs(distance) <= 1 || elapsed > 1200) {
          current.scrollTop = target
          lastScrollTopRef.current = current.scrollTop
          lastScrollHeightRef.current = current.scrollHeight
          smoothScrollToBottomRef.current = false
          smoothScrollFrameRef.current = 0
          setShowScrollToBottom(false)
          return
        }

        // Ease-out: cover a fraction of the remaining distance each frame.
        current.scrollTop += distance * 0.22
        lastScrollTopRef.current = current.scrollTop
        lastScrollHeightRef.current = current.scrollHeight
        smoothScrollFrameRef.current = requestAnimationFrame(step)
      }

      smoothScrollFrameRef.current = requestAnimationFrame(step)
      return
    }

    smoothScrollToBottomRef.current = false
    container.scrollTop = container.scrollHeight
    lastScrollTopRef.current = container.scrollTop
    setShowScrollToBottom(false)
  }, [isNearBottom])

  const updateScrollToBottomVisibility = useCallback(() => {
    const container = containerRef.current
    if (!container || smoothScrollToBottomRef.current) {
      setShowScrollToBottom(false)
      return
    }

    const canScroll = container.scrollHeight - container.clientHeight > BOTTOM_STICKINESS_THRESHOLD
    setShowScrollToBottom(canScroll && !isNearBottom(container))
  }, [isNearBottom])

  const handleScrollToBottom = useCallback(() => {
    shouldStickToBottomRef.current = true
    scrollToBottom('smooth')
  }, [scrollToBottom])

  // Sending should re-arm bottom following. For a normal send, let the new
  // message insertion effect pin the bottom after the DOM updates; starting a
  // smooth scroll before the user/assistant placeholders mount makes the whole
  // transcript appear to lift. Queued sends during streaming still need an
  // explicit scroll because no new visible block may be appended immediately.
  const handleSend = useCallback((message: string, attachments: Attachment[], model?: string, permissionProfile?: string) => {
    shouldStickToBottomRef.current = true
    onSend(message, attachments, model, permissionProfile)
    if (isLoading) {
      scrollToBottom('smooth')
    }
  }, [isLoading, onSend, scrollToBottom])

  useLayoutEffect(() => {
    const container = containerRef.current
    if (!container || !chatId || messages.length === 0) return
    if (lastChatIdRef.current === chatId) return

    lastChatIdRef.current = chatId
    shouldStickToBottomRef.current = true
    scrollToBottom()

    let secondFrame = 0
    const firstFrame = requestAnimationFrame(() => {
      scrollToBottom()
      secondFrame = requestAnimationFrame(() => scrollToBottom())
    })
    const settleTimer = window.setTimeout(() => {
      if (shouldStickToBottomRef.current) {
        scrollToBottom()
      }
    }, 120)

    return () => {
      cancelAnimationFrame(firstFrame)
      if (secondFrame) {
        cancelAnimationFrame(secondFrame)
      }
      window.clearTimeout(settleTimer)
    }
  }, [chatId, messages.length, scrollToBottom])

  useEffect(() => {
    const assistantMessageIds = new Set(messages.filter((message) => message.type === 'assistant').map((message) => message.id))
    setProcessedOpenByMessageId((prev) => {
      let changed = false
      const next: Record<string, boolean> = {}
      for (const [messageId, open] of Object.entries(prev)) {
        if (assistantMessageIds.has(messageId)) {
          next[messageId] = open
        } else {
          changed = true
        }
      }
      return changed ? next : prev
    })
  }, [messages])

  // Rewinding truncates the conversation, removing a large chunk of DOM. WKWebView
  // (the Wails webview) can leave the scroll viewport unpainted until a real
  // scroll invalidates the layer — which is why the screen goes blank and a mouse
  // scroll brings it back. After a shrink, do an imperceptible 1px scroll nudge in
  // a post-paint frame to force a repaint while preserving the scroll position.
  useEffect(() => {
    const prevLen = prevMessagesLenRef.current
    prevMessagesLenRef.current = messages.length
    if (messages.length >= prevLen) return

    const frame = requestAnimationFrame(() => {
      const container = containerRef.current
      if (!container) return
      const maxTop = Math.max(0, container.scrollHeight - container.clientHeight)
      const target = Math.min(container.scrollTop, maxTop)
      container.scrollTop = maxTop > 0 && target === maxTop ? target - 1 : target + 1
      const secondFrame = requestAnimationFrame(() => {
        const c = containerRef.current
        if (!c) return
        c.scrollTop = target
        lastScrollTopRef.current = c.scrollTop
        lastScrollHeightRef.current = c.scrollHeight
      })
      repaintSecondFrameRef.current = secondFrame
    })

    return () => {
      cancelAnimationFrame(frame)
      if (repaintSecondFrameRef.current) cancelAnimationFrame(repaintSecondFrameRef.current)
    }
  }, [messages.length])

  useEffect(() => {
    setKeepDockedEmptyInput(false)
    if (!chatId) {
      setPendingModel(null)
    }
  }, [chatId])

  useEffect(() => {
    if (defaultInput) {
      setKeepDockedEmptyInput(true)
    } else if (hasMessages) {
      setKeepDockedEmptyInput(false)
    }
  }, [defaultInput, hasMessages])

  useEffect(() => {
    if (!chatId || !pendingModel || isLoading) return
    setPendingModel(null)
  }, [chatId, isLoading, pendingModel])

  useEffect(() => {
    return () => {
      if (smoothScrollFrameRef.current) {
        cancelAnimationFrame(smoothScrollFrameRef.current)
      }
    }
  }, [])

  useEffect(() => {
    if (!hasMessages) return
    const container = containerRef.current
    if (!container) return

    lastScrollTopRef.current = container.scrollTop
    lastScrollHeightRef.current = container.scrollHeight

    const updateStickiness = () => {
      const previousScrollTop = lastScrollTopRef.current
      const previousScrollHeight = lastScrollHeightRef.current
      const nextScrollTop = container.scrollTop
      const nextScrollHeight = container.scrollHeight

      // A streaming code block / table can reflow shorter (e.g. an unclosed ```
      // fence flipping between paragraph and code-block rendering). When
      // scrollHeight shrinks, the browser clamps scrollTop downward — that
      // browser-driven decrease is NOT the user scrolling up, so don't unstick.
      const contentShrank = nextScrollHeight < previousScrollHeight
      const userScrolledUp = !contentShrank && nextScrollTop < previousScrollTop - USER_SCROLL_DELTA_THRESHOLD

      if (userScrolledUp) {
        shouldStickToBottomRef.current = false
      } else if (isNearBottom(container)) {
        shouldStickToBottomRef.current = true
      }

      lastScrollTopRef.current = nextScrollTop
      lastScrollHeightRef.current = nextScrollHeight
      updateScrollToBottomVisibility()
    }

    const handleWheel = (event: WheelEvent) => {
      if (event.deltaY < -USER_SCROLL_DELTA_THRESHOLD) {
        shouldStickToBottomRef.current = false
        requestAnimationFrame(updateScrollToBottomVisibility)
      }
    }

    updateStickiness()
    container.addEventListener('scroll', updateStickiness, { passive: true })
    container.addEventListener('wheel', handleWheel, { passive: true })
    return () => {
      container.removeEventListener('scroll', updateStickiness)
      container.removeEventListener('wheel', handleWheel)
    }
  }, [hasMessages, isNearBottom, updateScrollToBottomVisibility])

  useLayoutEffect(() => {
    if (!hasMessages) return
    const container = containerRef.current
    const content = contentRef.current
    if (!container || !content) return

    const followContentGrowth = () => {
      // Re-pin the bottom SYNCHRONOUSLY in the ResizeObserver callback. RO fires
      // after layout but before paint, so the freshly-grown content is corrected
      // in the same frame. Deferring this to a rAF leaves the new last line
      // painted below the fold for one frame and scrolled into view the next —
      // across continuous streaming that one-frame lag reads as the last line and
      // the typing dots violently jittering. RO only fires on real size changes
      // (not every typewriter char) and layout is already flushed here, so this
      // does not reintroduce per-render forced-reflow jank.
      if (smoothScrollToBottomRef.current) return
      if (shouldStickToBottomRef.current) {
        scrollToBottom()
      } else {
        updateScrollToBottomVisibility()
      }
    }

    const resizeObserver = new ResizeObserver(followContentGrowth)
    resizeObserver.observe(content)
    resizeObserver.observe(container)

    return () => {
      resizeObserver.disconnect()
    }
  }, [hasMessages, scrollToBottom, updateScrollToBottomVisibility])

  useLayoutEffect(() => {
    const container = containerRef.current
    if (!container) return

    const lastMessage = messages[messages.length - 1]
    if (!lastMessage) return

    if (lastMessage.id !== lastMessageIdRef.current) {
      lastMessageIdRef.current = lastMessage.id
      const shouldFollowNewMessage = lastMessage.type === 'user' || shouldStickToBottomRef.current || isNearBottom(container)
      if (shouldFollowNewMessage) {
        shouldStickToBottomRef.current = true
        // If a smooth scroll-to-bottom (e.g. triggered on send) is running, let it
        // animate instead of snapping instantly.
        if (!smoothScrollToBottomRef.current) scrollToBottom()
      } else {
        shouldStickToBottomRef.current = false
        updateScrollToBottomVisibility()
      }
    } else {
      // Same message growing (streaming). Height-follow is handled by the
      // ResizeObserver effect via rAF (post-paint); doing a synchronous
      // scrollTop = scrollHeight here forces a layout flush every frame and is
      // the main cause of streaming scroll jank, so we skip it.
      updateScrollToBottomVisibility()
    }
  }, [messages, isLoading, isNearBottom, scrollToBottom, updateScrollToBottomVisibility])

  if (shouldShowEmptyWelcome) {
    return (
      <div className='flex min-h-0 flex-1 flex-col overflow-hidden'>
        <div className='chat-input-scroll min-h-0 flex-1 overflow-y-auto px-3 py-6 md:px-6'>
          <div className='mx-auto flex w-full max-w-[800px] flex-col items-center pb-10 pt-[clamp(148px,24vh,264px)]'>
            <h2 className='mb-8 text-center text-[30px] font-medium leading-[1.35] tracking-normal text-[#111111] [font-family:-apple-system,BlinkMacSystemFont,SF_Pro_Display,PingFang_SC,Helvetica_Neue,Arial,sans-serif]'>
              <TypewriterText text={t('emptyTitle')} />
            </h2>
            <div className='w-full'>
              <ChatInput
                onSend={onSend}
                onStop={onStop}
                isLoading={isLoading}
                disabled={disabled}
                chatId={chatId}
                pendingModel={pendingModel}
                onPendingModelChange={setPendingModel}
                onNavigateToSettings={onNavigateToSettings}
                onPermissionProfileChange={setPermissionProfile}
                planModeActive={planModeActive}
                onPlanStart={onPlanStart}
                onPlanSubmit={onPlanSubmit}
                onClearChat={onClearChat}
                projectName={projectName}
                projects={projects}
                pendingProjectId={pendingProjectId}
                onSwitchPendingProject={onSwitchPendingProject}
                onClearPendingProject={onClearPendingProject}
                onCreatePendingProject={onCreatePendingProject}
                showProjectSelector
                pendingFileAttachment={pendingFileAttachment}
                onPendingFileAttachmentConsumed={onPendingFileAttachmentConsumed}
                defaultInput={defaultInput}
                onDefaultInputConsumed={onDefaultInputConsumed}
                queuedMessages={queuedMessages}
                todos={todos}
                onRemoveQueuedMessage={onRemoveQueuedMessage}
                onReorderQueuedMessage={onReorderQueuedMessage}
                onGuideQueuedMessage={onGuideQueuedMessage}
                imMode={dockedInputOnly}
                welcomeLayout
              />
            </div>
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className='flex min-h-0 flex-1 flex-col overflow-hidden'>
      <div className='relative min-h-0 flex-1 overflow-hidden'>
        <div
          ref={containerRef}
          className='chat-input-scroll absolute inset-0 overflow-y-auto overflow-x-hidden'
        >
          <div ref={contentRef} className='mx-auto w-full max-w-[768px] min-w-0 px-3 md:px-6 space-y-6 pb-6'>
            {!hasMessages && !isLoading && dockedInputOnly && (
              <div className="flex min-h-[42vh] items-center justify-center pt-8">
                <div className="w-full max-w-[520px] rounded-lg border border-border/50 bg-muted/20 px-6 py-7 text-center">
                  <div className="mx-auto flex h-10 w-10 items-center justify-center rounded-lg bg-background text-sky-500 shadow-sm">
                    <Smartphone className="h-5 w-5" />
                  </div>
                  <h2 className="mt-4 text-base font-semibold text-foreground">
                    {imReadiness?.state === 'unpaired' ? t('mobile.unpairedTitle') : t('mobile.readyTitle')}
                  </h2>
                  <p className="mt-2 text-sm leading-6 text-muted-foreground">
                    {imReadiness?.state === 'unpaired' ? t('mobile.unpairedDescription') : t('mobile.readyDescription')}
                  </p>
                  {imReadiness?.state === 'unpaired' && (
                    <button
                      type="button"
                      onClick={onOpenPhonePairing}
                      className="mt-5 inline-flex h-9 items-center gap-2 rounded-lg bg-sky-500 px-4 text-sm font-semibold text-white transition-colors hover:bg-sky-500/90"
                    >
                      <KeyRound className="h-4 w-4" />
                      {t('mobile.openPairing')}
                    </button>
                  )}
                </div>
              </div>
            )}
            {hasMessages && dockedInputOnly && imReadiness?.state === 'unpaired' && (
              <div className="pt-4">
                <div className="flex items-center justify-between gap-3 rounded-lg border border-amber-500/25 bg-amber-500/8 px-4 py-3">
                  <div className="flex min-w-0 items-center gap-3">
                    <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-amber-500/10 text-amber-600">
                      <KeyRound className="h-4 w-4" />
                    </span>
                    <div className="min-w-0">
                      <div className="text-sm font-semibold text-foreground">{t('mobile.unpairedTitle')}</div>
                      <div className="truncate text-xs text-muted-foreground">{t('mobile.unpairedDescription')}</div>
                    </div>
                  </div>
                  <button
                    type="button"
                    onClick={onOpenPhonePairing}
                    className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-semibold text-amber-700 transition-colors hover:bg-amber-500/10"
                  >
                    <KeyRound className="h-3.5 w-3.5" />
                    {t('mobile.openPairing')}
                  </button>
                </div>
              </div>
            )}
            {messages.map((message, index) => {
              const turnMeta = messageTurnMeta[message.id]
              const previousUserMessageId = turnMeta?.previousUserMessageId
              const isTurnClosingAssistant = turnMeta?.isTurnClosingAssistant ?? false
              const assistantStreaming = isLoading && index === messages.length - 1
              const showCompactBoundary = compactMarker?.retainedFromMessageId === message.id
              const isLastUserMessage =
                !isLoading && !disabled && message.type === 'user' && index === messages.length - 1
              return (
                <div
                  key={message.id}
                  // Anchored id used by the QuestionRail in App.tsx to
                  // scroll the matching question into view when the user
                  // clicks its bar. Only user messages are reachable via
                  // the rail, but giving every message a stable id keeps
                  // the addressing simple and future-proofs other anchors.
                  id={`msg-${message.id}`}
                  className={cn('min-w-0 max-w-full overflow-x-hidden', index === 0 ? 'pt-4' : '')}
                >
                  {showCompactBoundary && <CompactionBoundary />}
                  {message.type === 'user' && (
                    <UserMessage
                      message={message}
                      copiedId={copiedId}
                      onCopy={onCopy}
                      skills={skills}
                      canEdit={isLastUserMessage && !!onEditAndResend}
                      onEditSend={isLastUserMessage && onEditAndResend
                        ? (newText: string) => onEditAndResend(message.id, newText)
                        : undefined}
                      onRewindTurn={
                        !assistantStreaming && !isLoading && !disabled && onRewind
                          ? () => onRewind(message.id, 'both')
                          : undefined
                      }
                    />
                  )}
                  {message.type === 'assistant' && (
                    <AssistantMessage
                      message={message}
                      copiedId={copiedId}
                      onCopy={onCopy}
                      isStreaming={assistantStreaming}
                      permissionProfile={permissionProfile}
                      onResolveApproval={onResolveApproval}
                      onApprovePlan={onApprovePlan}
                      onRejectPlan={onRejectPlan}
                      onResolveAskUser={onResolveAskUser}
                      onOpenFile={onOpenFile}
                      onOpenSubAgent={onOpenSubAgent}
                      subAgentStatuses={subAgentStatuses}
                      processedOpen={processedOpenByMessageId[message.id] ?? false}
                      onProcessedOpenChange={(open) => {
                        setProcessedOpenByMessageId((prev) => ({ ...prev, [message.id]: open }))
                      }}
                      changeSummary={
                        !assistantStreaming && isTurnClosingAssistant && previousUserMessageId ? (
                          <WorkspaceChangeSummary
                            chatId={chatId}
                            userMessageId={previousUserMessageId}
                            rewindStatus={rewindStatuses[previousUserMessageId]}
                            rewindDiffVersion={rewindDiffVersion}
                            onRewind={onRewind}
                            onOpenFile={onOpenFile}
                          />
                        ) : undefined
                      }
                    />
                  )}
                  {message.type === 'tool' && (
                    <ToolMessage message={message} />
                  )}
                </div>
              )
            })}
            {isLoading && messages.length > 0 && messages[messages.length - 1]?.type === 'assistant' && (
              <div className="flex items-center gap-[5px] py-2 pl-1">
                <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_infinite]" />
                <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_0.2s_infinite]" />
                <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_0.4s_infinite]" />
              </div>
            )}
          </div>
        </div>
        <OverlayScrollbar targetRef={containerRef} />
        <AnimatePresence>
          {showScrollToBottom && (
            <motion.div
              className="pointer-events-none absolute bottom-4 left-0 right-0 z-20 flex justify-center"
              initial={{ opacity: 0, y: 8, scale: 0.96 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: 8, scale: 0.96 }}
              transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
            >
              <div className="pointer-events-none relative h-11 w-11">
                {isLoading && (
                  <span
                    className="pointer-events-none absolute -inset-[3px] animate-spin rounded-full"
                    style={{
                      animationDuration: '1.4s',
                      background:
                        'conic-gradient(from 0deg, rgba(59,130,246,0) 0deg, rgba(59,130,246,0) 200deg, rgba(59,130,246,0.85) 360deg)',
                      WebkitMask:
                        'radial-gradient(farthest-side, transparent calc(100% - 2.5px), #000 calc(100% - 2.5px))',
                      mask: 'radial-gradient(farthest-side, transparent calc(100% - 2.5px), #000 calc(100% - 2.5px))',
                    }}
                    aria-hidden="true"
                  />
                )}
                <button
                  type="button"
                  onClick={handleScrollToBottom}
                  className="pointer-events-auto grid h-11 w-11 place-items-center rounded-full border border-border/80 bg-background/95 text-foreground shadow-[0_8px_24px_rgba(15,23,42,0.14)] backdrop-blur transition-colors hover:bg-muted/70"
                  style={{ '--wails-draggable': 'no-drag' } as React.CSSProperties}
                  aria-label={t('scrollToBottom')}
                >
                  <ArrowDown className="h-5 w-5" />
                </button>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>
      <div className='flex-shrink-0 max-w-[800px] mx-auto w-full px-3 md:px-6 pb-1 md:pb-4 pt-0'>
        <ChatInput
          onSend={handleSend}
          onStop={onStop}
          isLoading={isLoading}
          disabled={disabled}
          chatId={chatId}
          pendingModel={pendingModel}
          onPendingModelChange={setPendingModel}
          onNavigateToSettings={onNavigateToSettings}
          onPermissionProfileChange={setPermissionProfile}
          planModeActive={planModeActive}
          onPlanStart={onPlanStart}
          onPlanSubmit={onPlanSubmit}
          onClearChat={onClearChat}
          projectName={projectName}
          projects={projects}
          pendingProjectId={pendingProjectId}
          onSwitchPendingProject={onSwitchPendingProject}
          onClearPendingProject={onClearPendingProject}
          onCreatePendingProject={onCreatePendingProject}
          pendingFileAttachment={pendingFileAttachment}
          onPendingFileAttachmentConsumed={onPendingFileAttachmentConsumed}
          defaultInput={defaultInput}
          onDefaultInputConsumed={onDefaultInputConsumed}
          queuedMessages={queuedMessages}
          todos={todos}
          onRemoveQueuedMessage={onRemoveQueuedMessage}
          onReorderQueuedMessage={onReorderQueuedMessage}
          onGuideQueuedMessage={onGuideQueuedMessage}
          imMode={dockedInputOnly}
        />
      </div>
    </div>
  )
}
