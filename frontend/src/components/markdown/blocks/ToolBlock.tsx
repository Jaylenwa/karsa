import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Check, ChevronRight, Circle, CircleDot, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { getToolFileReferences } from '@/utils/toolFileReferences'
import type { AutoReviewStreamBlock, TodoItem } from '@/services/types'
import { readBackgroundCommandOutput } from '@/services/api'
import { FileReferenceList } from './FileReferenceList'
import { getToolDisplayLabel } from './toolDisplay'
import { AnimatedCollapse } from './AnimatedCollapse'
import { AutoReviewStatusRow } from './AutoReviewStatusRow'
import { Tooltip } from '@/components/ui/tooltip'

interface ToolBlockProps {
  name: string
  args: Record<string, unknown>
  result?: string
  status?: 'pending' | 'completed' | 'cancelled'
  isError?: boolean
  metadata?: Record<string, unknown>
  autoReview?: AutoReviewStreamBlock
  subAgentStatus?: string
  className?: string
  id?: string
  onOpenFile?: (path: string) => void
  onOpenSubAgent?: (agentId: string, info?: { agentType?: string; description?: string; status?: string }) => void
  onDetailsOpenChange?: (open: boolean) => void
}

function isDirectFileTool(name: string) {
  return name === 'Read' || name === 'Write' || name === 'Edit'
}

function getDirectFileActionLabel(t: ReturnType<typeof useTranslation<'markdown'>>['t'], name: string) {
  if (name === 'Read') return t('toolActionRead')
  if (name === 'Write' || name === 'Edit') return t('toolActionEdit')
  return ''
}

function formatLineRange(startLine?: number, endLine?: number) {
  if (!startLine || !endLine) return null
  if (endLine < startLine) return null
  return endLine === startLine ? ` (${startLine})` : ` (${startLine}-${endLine})`
}

function formatToolInput(args: Record<string, unknown>) {
  const command = args.command
  if (typeof command === 'string' && command.trim()) {
    return `$ ${command}`
  }
  return JSON.stringify(args || {}, null, 2)
}

function formatToolOutput(output?: string) {
  if (!output) return ''
  const trimmed = output.trim()
  const looksJsonEncodedString =
    trimmed.length >= 2 &&
    trimmed.startsWith('"') &&
    trimmed.endsWith('"') &&
    /\\(?:n|r|t|"|\\|u[0-9a-fA-F]{4})/.test(trimmed)

  if (!looksJsonEncodedString) return output

  try {
    const parsed = JSON.parse(trimmed)
    return typeof parsed === 'string' ? parsed : output
  } catch {
    return output
  }
}

function formatReadOutput(output?: string) {
  const formatted = formatToolOutput(output)
  const trimmed = formatted.trim()
  if (!trimmed) return formatted

  try {
    const parsed = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const payload = parsed as Record<string, unknown>
      const hasReadMetadata = [
        'file_path',
        'start_line',
        'end_line',
        'total_lines',
        'lines_read',
        'has_more',
        'next_offset',
        'truncated',
        'bytes_output',
        'file_hash',
      ].some((key) => Object.prototype.hasOwnProperty.call(payload, key))
      if (hasReadMetadata && typeof payload.content === 'string') return payload.content
    }
    return typeof parsed === 'string' ? parsed : formatted
  } catch {
    return formatted
  }
}

function formatSearchOutput(output?: string) {
  const formatted = formatToolOutput(output)
  const trimmed = formatted.trim()
  if (!trimmed) return formatted

  try {
    const parsed = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const payload = parsed as Record<string, unknown>
      const filenames = Array.isArray(payload.filenames) ? payload.filenames : null
      if (filenames) {
        const fileList = filenames
          .filter((file): file is string => typeof file === 'string' && file.trim().length > 0)
          .join('\n')
        if (fileList) return fileList
      }
    }
    if (Array.isArray(parsed)) {
      const items = parsed
        .filter((item): item is string => typeof item === 'string' && item.trim().length > 0)
        .join('\n')
      if (items) return items
    }
    return typeof parsed === 'string' ? parsed : formatted
  } catch {
    return formatted
  }
}

function formatAgentResultOutput(output?: string) {
  const formatted = formatToolOutput(output)
  const trimmed = formatted.trim()
  if (!trimmed) return formatted

  try {
    const parsed = JSON.parse(trimmed)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const payload = parsed as Record<string, unknown>
      // Terminal result: show the sub-agent's actual output.
      if (typeof payload.output === 'string' && payload.output.trim()) return payload.output
      // Error or still-running: surface the explanatory message instead.
      if (typeof payload.error === 'string' && payload.error.trim()) return payload.error
      if (typeof payload.message === 'string' && payload.message.trim()) return payload.message
    }
    return typeof parsed === 'string' ? parsed : formatted
  } catch {
    return formatted
  }
}

function parseAgentID(result?: string, metadata?: Record<string, unknown>) {
  const metadataID = stringValue(metadata?.agent_id) || stringValue(metadata?.agentId)
  if (metadataID) return metadataID

  if (!result) return undefined
  try {
    const parsed = JSON.parse(formatToolOutput(result).trim())
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const payload = parsed as Record<string, unknown>
      return stringValue(payload.id) || stringValue(payload.agent_id) || stringValue(payload.agentId)
    }
  } catch {
    return undefined
  }
  return undefined
}

function stringValue(value: unknown) {
  return typeof value === 'string' && value.trim() ? value : undefined
}

export interface ViewImageThumb {
  name: string
  dataUrl: string
}

// parseViewImageImages extracts the renderable thumbnails attached by the
// ViewImage tool to its result metadata. Returns [] for any other tool, an
// errored/pending call, or missing metadata — so callers can use a non-empty
// result as the signal that a tool call is a successful ViewImage with images.
export function parseViewImageImages(metadata?: Record<string, unknown>): ViewImageThumb[] {
  const raw = metadata?.viewImageImages
  if (!Array.isArray(raw)) return []
  const images: ViewImageThumb[] = []
  for (const entry of raw) {
    if (!entry || typeof entry !== 'object') continue
    const obj = entry as Record<string, unknown>
    const dataUrl = typeof obj.dataUrl === 'string' ? obj.dataUrl : ''
    if (!dataUrl) continue
    const name = typeof obj.name === 'string' ? obj.name : 'image'
    images.push({ name, dataUrl })
  }
  return images
}

function agentInfoValue(args: Record<string, unknown>, metadata: Record<string, unknown> | undefined, key: string) {
  return stringValue(metadata?.[key]) || stringValue(args[key])
}

function isShellTool(name: string) {
  return name === 'Bash' || name === 'PowerShell'
}

function isForegroundUICommand(metadata?: Record<string, unknown>) {
  if (metadata?.requires_follow_up === true) return false
  return metadata?.ui_only === true || metadata?.foreground === true
}

function parseTodoItems(args: Record<string, unknown>): TodoItem[] {
  const raw = (args || {}).todos
  if (!Array.isArray(raw)) return []
  const items: TodoItem[] = []
  for (const entry of raw) {
    if (!entry || typeof entry !== 'object') continue
    const obj = entry as Record<string, unknown>
    const content = typeof obj.content === 'string' ? obj.content.trim() : ''
    if (!content) continue
    items.push({
      content,
      status: (obj.status as TodoItem['status']) || 'pending',
      priority: (obj.priority as TodoItem['priority']) || 'medium',
    })
  }
  return items
}

function TodoStatusIcon({ status }: { status: TodoItem['status'] }) {
  switch (status) {
    case 'completed':
      return <Check className="h-3.5 w-3.5 text-emerald-500" />
    case 'in_progress':
      return <CircleDot className="h-3.5 w-3.5 text-emerald-500" />
    case 'cancelled':
      return <X className="h-3.5 w-3.5 text-muted-foreground/45" />
    case 'pending':
    default:
      return <Circle className="h-3 w-3 text-muted-foreground/55" />
  }
}

function TodoInlineList({ todos }: { todos: TodoItem[] }) {
  return (
    <div className="space-y-1 text-[13px] leading-5">
      {todos.map((todo, index) => (
        <div
          key={`${todo.content.slice(0, 64)}:${index}`}
          className={cn(
            'flex items-start gap-2',
            todo.status === 'completed' && 'text-muted-foreground/60',
            todo.status === 'cancelled' && 'text-muted-foreground/45',
            todo.status === 'in_progress' && 'text-foreground',
            todo.status === 'pending' && 'text-foreground/80'
          )}
        >
          <span className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center">
            <TodoStatusIcon status={todo.status} />
          </span>
          <span className={cn('break-words', todo.status === 'cancelled' && 'line-through')}>
            {todo.content}
          </span>
        </div>
      ))}
    </div>
  )
}

export function ToolBlock({
  name,
  args,
  result,
  status = 'completed',
  isError = false,
  metadata,
  autoReview,
  subAgentStatus,
  className,
  id,
  onOpenFile,
  onOpenSubAgent,
  onDetailsOpenChange,
}: ToolBlockProps) {
  const { t } = useTranslation('markdown')
  const [isOpen, setIsOpen] = useState(false)
  const [liveOutput, setLiveOutput] = useState('')
  const [liveStatus, setLiveStatus] = useState<string | undefined>(undefined)
  const [liveLost, setLiveLost] = useState(false)
  const lastForegroundBashIdRef = useRef<string | undefined>(undefined)
  const isPending = status === 'pending'
  const isCancelled = status === 'cancelled'

  const safeArgs = args || {}
  const foregroundBashId = isShellTool(name) && isForegroundUICommand(metadata)
    ? stringValue(metadata?.bash_id)
    : undefined
  const canLivePollForeground = Boolean(foregroundBashId)
  const shouldPollForeground = Boolean(canLivePollForeground && isPending && isOpen && !liveLost && liveStatus !== 'completed' && liveStatus !== 'failed')

  useEffect(() => {
    if (lastForegroundBashIdRef.current === foregroundBashId) return
    lastForegroundBashIdRef.current = foregroundBashId
    setLiveOutput('')
    setLiveStatus(undefined)
    setLiveLost(false)
  }, [foregroundBashId])

  useEffect(() => {
    if (!shouldPollForeground || !foregroundBashId) return
    let cancelled = false
    let timer: number | undefined

    const refresh = async () => {
      let keepPolling = true
      try {
        const update = await readBackgroundCommandOutput(foregroundBashId, 1000)
        if (cancelled) return
        if (!update.found) {
          setLiveLost(true)
          keepPolling = false
          return
        }
        setLiveOutput(update.output || '')
        setLiveStatus(update.status)
        if (update.exited || update.status === 'completed' || update.status === 'failed') {
          keepPolling = false
        }
      } catch {
        if (!cancelled) keepPolling = true
      } finally {
        if (!cancelled && keepPolling) {
          timer = window.setTimeout(refresh, 1500)
        }
      }
    }

    refresh()
    return () => {
      cancelled = true
      if (timer !== undefined) window.clearTimeout(timer)
    }
  }, [foregroundBashId, shouldPollForeground])

  const filePath = (safeArgs.file_path || safeArgs.filePath) as string | undefined
  const toolIdentity =
    filePath ||
    (safeArgs.command as string | undefined) ||
    (safeArgs.pattern as string | undefined) ||
    (safeArgs.query as string | undefined) ||
    (safeArgs.url as string | undefined) ||
    'tool'
  const fileReferences = getToolFileReferences({
    id: id || `${name}-${toolIdentity}`,
    type: 'tool_call',
    name,
    args,
    result,
    status,
    isError,
  })
  const label = getToolDisplayLabel(t, name, safeArgs)
  const isTodoWrite = name === 'TodoWrite'
  const isReadTool = name === 'Read'
  const isSearchTool = name === 'Grep' || name === 'Glob'
  const isBashListTool = name === 'BashList'
  const isKillBashTool = name === 'KillBash'
  const todoItems = isTodoWrite ? parseTodoItems(safeArgs) : []
  const hasTodoList = todoItems.length > 0
  const todoErrorReason = isTodoWrite && isError ? formatToolOutput(result).trim() : ''
  const hasDetails = !isTodoWrite && (name === 'AskUser' || name === 'PlanSubmit' || Boolean(result) || Object.keys(args || {}).length > 0)
  const agentID = name === 'Agent' ? parseAgentID(result, metadata) : undefined
  const canOpenAgent = Boolean(agentID)
  const agentType = name === 'Agent'
    ? agentInfoValue(safeArgs, metadata, 'agent_type') || agentInfoValue(safeArgs, metadata, 'subagent_type')
    : undefined
  const agentDescription = name === 'Agent' ? agentInfoValue(safeArgs, metadata, 'description') : undefined
  const agentRunning = name === 'Agent' && subAgentStatus === 'running'
  const hasFiles = fileReferences.length > 0
  const directFile = isDirectFileTool(name) && fileReferences.length === 1 ? fileReferences[0] : null
  const hasExpandableFiles = hasFiles && !directFile
  const hasLiveForegroundDetails = canLivePollForeground && (isPending || Boolean(liveOutput))
  const hasInlineDetails = (isShellTool(name) && (hasDetails || hasLiveForegroundDetails)) || (name === 'AgentResult' && Boolean(result)) || (isReadTool && Boolean(result)) || (isSearchTool && hasDetails) || ((isBashListTool || isKillBashTool) && Boolean(result))
  const actionLabel = directFile ? getDirectFileActionLabel(t, name) : ''
  const outputText = isReadTool ? formatReadOutput(result) : isSearchTool ? formatSearchOutput(result) : name === 'AgentResult' ? formatAgentResultOutput(result) : formatToolOutput(result)
  const liveForegroundOutputText = liveOutput || outputText
  const lineRangeLabel = directFile?.action === 'read'
    ? formatLineRange(directFile.startLine, directFile.endLine)
    : null
  const canToggleInlineDetails = Boolean(hasInlineDetails)
  const canToggleExpandableFiles = Boolean(hasExpandableFiles)
  const canToggleTodoList = hasTodoList && !isPending
  const showDetailsButton = name !== 'Agent' && name !== 'WebSearch' && name !== 'Edit' && name !== 'Write' && hasDetails && !hasInlineDetails && !isReadTool && !isSearchTool && !isPending

  return (
    <div className={cn("my-1.5", className)}>
      <div className="flex h-7 items-center gap-2">
        {directFile ? (
          <span className="flex min-w-0 items-center gap-2">
            <span className={cn(
              "shrink-0 text-[13px] font-medium leading-7",
              isPending && "karsa-running-text",
              isError ? "text-destructive/70" : "text-muted-foreground/85"
            )}>
              {actionLabel}
            </span>
            <button
              type="button"
              onClick={() => onOpenFile?.(directFile.path)}
              disabled={isPending || !onOpenFile}
              className={cn(
                "min-w-0 truncate text-left text-[14px] font-medium leading-7 disabled:pointer-events-none",
                onOpenFile
                  ? "text-[rgb(51,156,255)] hover:underline hover:brightness-90 disabled:opacity-60 dark:hover:brightness-110"
                  : "cursor-default text-muted-foreground/80",
                isPending && "karsa-running-text"
              )}
            >
              {directFile.name}{lineRangeLabel}
            </button>
            {isReadTool && canToggleInlineDetails && !isPending && (
              <button
                type="button"
                onClick={() => setIsOpen((open) => !open)}
                aria-expanded={isOpen}
                aria-label={isOpen ? t('collapseReadContent') : t('expandReadContent')}
                className="grid h-5 w-5 shrink-0 place-items-center rounded-md text-muted-foreground/45 transition-colors hover:bg-muted hover:text-muted-foreground"
              >
                <ChevronRight className={cn(
                  "h-3.5 w-3.5 transition-transform duration-200",
                  isOpen && "rotate-90"
                )} />
              </button>
            )}
          </span>
        ) : (
          <button
            type="button"
            onClick={() => {
              if (canOpenAgent && agentID) {
                onOpenSubAgent?.(agentID, {
                  agentType,
                  description: agentDescription,
                  status: subAgentStatus,
                })
                return
              }
              if (canToggleExpandableFiles || canToggleInlineDetails || canToggleTodoList) setIsOpen((open) => !open)
            }}
            disabled={!canOpenAgent && (((!canToggleExpandableFiles && !canToggleInlineDetails && !canToggleTodoList) || isPending) && !hasLiveForegroundDetails)}
            aria-expanded={canToggleExpandableFiles || canToggleInlineDetails || canToggleTodoList ? isOpen : undefined}
            className={cn(
              "flex h-7 min-w-0 items-center gap-2 rounded-md text-left transition-colors",
              canOpenAgent && "px-1 -ml-1 hover:bg-muted/50 hover:text-foreground"
            )}
          >
            {isCancelled && (
              <Tooltip content={t('toolInterrupted')} position="top" containerClassName="shrink-0">
                <span className="grid h-4 w-4 place-items-center">
                  <X className="h-3.5 w-3.5 text-muted-foreground/45" />
                </span>
              </Tooltip>
            )}
            {label && (
              <span className={cn(
                "truncate text-[13px] font-medium leading-7",
                (isPending || agentRunning) && "karsa-running-text",
                isError ? "text-destructive/70" : "text-muted-foreground/70"
              )}>
                {label}
              </span>
            )}
            {(canToggleExpandableFiles || canToggleInlineDetails || canToggleTodoList) && !isShellTool(name) && !isPending && (
              <span className="grid h-4 w-4 shrink-0 place-items-center text-muted-foreground/45">
                <ChevronRight className={cn(
                  "h-3.5 w-3.5 transition-transform duration-200",
                  isOpen && "rotate-90"
                )} />
              </span>
            )}
          </button>
        )}
        {showDetailsButton && (
          <button
            type="button"
            onClick={() => onDetailsOpenChange?.(true)}
            className="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 text-[11px] text-muted-foreground/45 transition-colors hover:bg-muted hover:text-muted-foreground"
          >
            {t('toolDetails')}
          </button>
        )}
      </div>

      <AutoReviewStatusRow review={autoReview} />

      {isTodoWrite && isError && (
        <div className="mt-1 flex items-start gap-2 rounded-lg border border-destructive/20 bg-destructive/[0.04] px-3 py-2">
          <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-destructive/70" />
          <div className="min-w-0 text-[12.5px] leading-5">
            <span className="font-medium text-destructive/80">{t('toolTodoFailed')}</span>
            {todoErrorReason && (
              <span className="break-words text-destructive/65"> · {todoErrorReason}</span>
            )}
          </div>
        </div>
      )}

      {hasExpandableFiles && (
        <AnimatedCollapse open={isOpen} innerClassName="pl-6">
          <FileReferenceList files={fileReferences} onOpenFile={onOpenFile} />
        </AnimatedCollapse>
      )}

      {hasTodoList && (
        <AnimatedCollapse open={isOpen} innerClassName="pt-1">
          <TodoInlineList todos={todoItems} />
        </AnimatedCollapse>
      )}

      {hasInlineDetails && (
        <AnimatedCollapse open={isOpen} innerClassName="pt-1.5">
          <div dir="ltr" className={cn(
            "overflow-hidden rounded-lg border px-4 pb-3 pt-3",
            isError
              ? "border-destructive/20 bg-destructive/[0.035]"
              : "border-border/40 bg-muted/35"
          )}>
            {isShellTool(name) && (
              <div className="mb-3 text-[13px] font-medium leading-none text-muted-foreground/75">
                Shell
              </div>
            )}
            <div className={cn(
              "overflow-auto pr-1 font-mono text-[13px] leading-6",
              isReadTool ? "max-h-[520px]" : "max-h-[360px]",
              isReadTool ? "text-muted-foreground/90" : "text-foreground/85"
            )}>
              {isShellTool(name) ? (
                <>
                  <pre className="whitespace-pre-wrap break-words">{formatToolInput(safeArgs)}</pre>
                  {(liveForegroundOutputText || liveLost) && (
                    <pre className={cn(
                      "mt-3 whitespace-pre-wrap break-words",
                      isError ? "text-destructive/80" : "text-muted-foreground/90"
                    )}>{liveForegroundOutputText || t('backgroundCommandNoOutput')}</pre>
                  )}
                </>
              ) : (
                <pre className={cn(
                  "whitespace-pre-wrap break-words",
                  isError && "text-destructive/80"
                )}>{outputText}</pre>
              )}
            </div>
          </div>
        </AnimatedCollapse>
      )}
    </div>
  )
}
