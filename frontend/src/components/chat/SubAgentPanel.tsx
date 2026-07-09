import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, MouseEvent as ReactMouseEvent } from 'react'
import { Bot, ChevronRight, Loader2, X } from 'lucide-react'
import { motion } from 'motion/react'
import { useTranslation } from 'react-i18next'
import { ChatRendererEngine } from '@/components/markdown'
import { ProcessedGroupBlock } from '@/components/markdown/blocks'
import { OverlayScrollbar } from '@/components/ui/OverlayScrollbar'
import { Tooltip } from '@/components/ui/tooltip'
import { getSubAgentTranscript } from '@/services/api'
import type { Message, StreamBlock, SubAgentTranscript } from '@/services/types'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { cn } from '@/utils/cn'

export interface SelectedSubAgent {
  parentChatId: string
  agentId: string
}

interface SubAgentPanelProps {
  selection: SelectedSubAgent | null
  open: boolean
  onClose: () => void
}

interface SubAgentTranscriptContentProps {
  selection: SelectedSubAgent | null
  active?: boolean
  onTranscriptChange?: (transcript: SubAgentTranscript) => void
}

const PANEL_ANIMATION_MS = 300
const PANEL_MIN_WIDTH = 340
const PANEL_DEFAULT_MAX_WIDTH = 560
const PANEL_MAX_RATIO = 0.72
const MAIN_MIN_WIDTH = 420

function getPanelScopeWidth(scopeWidth?: number): number {
  if (scopeWidth) return scopeWidth
  return Math.max(
    PANEL_MIN_WIDTH + MAIN_MIN_WIDTH,
    typeof window === 'undefined' ? PANEL_DEFAULT_MAX_WIDTH + MAIN_MIN_WIDTH : window.innerWidth
  )
}

function getPanelMaxWidth(scopeWidth?: number): number {
  const width = getPanelScopeWidth(scopeWidth)
  return Math.max(
    PANEL_MIN_WIDTH,
    Math.min(Math.floor(width * PANEL_MAX_RATIO), width - MAIN_MIN_WIDTH)
  )
}

function clampPanelWidth(width: number, scopeWidth?: number): number {
  return Math.min(Math.max(width, PANEL_MIN_WIDTH), getPanelMaxWidth(scopeWidth))
}

function getDefaultPanelWidth(): number {
  const scopeWidth = getPanelScopeWidth()
  return clampPanelWidth(Math.min(PANEL_DEFAULT_MAX_WIDTH, Math.floor(scopeWidth * 0.42)), scopeWidth)
}

function getOrderedStreamBlocks(message: Message): StreamBlock[] {
  if (message.streamBlocks && message.streamBlocks.length > 0) {
    const hasTextBlock = message.streamBlocks.some((block) => block.type === 'text')
    if (hasTextBlock || !message.content) return message.streamBlocks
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
  return message.content
    ? [{
      id: `${message.id}-legacy-text`,
      type: 'text' as const,
      textKind: 'response' as const,
      content: message.content,
    }]
    : []
}

type ChatTranslator = ReturnType<typeof useTranslation<'chat'>>['t']

function statusLabel(t: ChatTranslator, status?: string) {
  switch (status) {
    case 'running':
      return t('subAgent.status.running')
    case 'completed':
      return t('subAgent.status.completed')
    case 'failed':
      return t('subAgent.status.failed')
    case 'aborted':
      return t('subAgent.status.aborted')
    default:
      return status || t('subAgent.agent')
  }
}

function statusClassName(status?: string) {
  switch (status) {
    case 'running':
      return 'bg-blue-500/10 text-blue-600 dark:text-blue-300'
    case 'failed':
      return 'bg-red-500/10 text-red-600 dark:text-red-300'
    case 'aborted':
      return 'bg-orange-500/10 text-orange-600 dark:text-orange-300'
    default:
      return 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-300'
  }
}

function messageText(message: Message) {
  return message.originalInput || message.content || ''
}

function isTerminalStatus(status?: string) {
  return status === 'completed' || status === 'failed' || status === 'aborted'
}

function messageHasText(message: Message) {
  return getOrderedStreamBlocks(message).some((block) => block.type === 'text' && block.content.trim())
}

function findFinalResponseBlockIndex(blocks: StreamBlock[]) {
  for (let index = blocks.length - 1; index >= 0; index--) {
    const block = blocks[index]
    if (block.type === 'text' && block.content.trim() && (block.textKind === 'response' || !block.textKind)) {
      return index
    }
  }
  return -1
}

function transcriptDurationMs(transcript: SubAgentTranscript | null) {
  if (!transcript?.startedAt || !transcript.completedAt) return undefined
  const started = new Date(transcript.startedAt).getTime()
  const completed = new Date(transcript.completedAt).getTime()
  if (!Number.isFinite(started) || !Number.isFinite(completed) || completed <= started) return undefined
  return completed - started
}

function SubAgentMessage({ message }: { message: Message }) {
  if (message.type === 'tool') return null

  if (message.type === 'user') {
    const text = messageText(message)
    if (!text) return null
    return (
      <div className="flex justify-end">
        <div className="max-w-[88%] rounded-2xl rounded-br-md bg-muted px-3 py-1.5 text-sm leading-6 text-foreground">
          <span className="whitespace-pre-wrap break-words">{text}</span>
        </div>
      </div>
    )
  }

  if (message.type === 'assistant') {
    const blocks = getOrderedStreamBlocks(message)
    if (blocks.length === 0) return null
    return (
      <div className="min-w-0">
        <ChatRendererEngine
          blocks={blocks}
          isStreaming={false}
          processingDurationMs={message.processingDurationMs}
          processedOpen={false}
          disableProcessedGrouping
          className="[&>div:first-child]:space-y-1.5"
        />
      </div>
    )
  }

  if (message.content) {
    return (
      <div className="rounded-lg bg-muted/35 px-3 py-2 text-xs leading-5 text-muted-foreground">
        {message.content}
      </div>
    )
  }

  return null
}

function splitTranscriptMessages(messages: Message[], terminal: boolean) {
  if (!terminal) {
    return {
      leadingMessages: [] as Message[],
      processMessages: messages,
      finalMessages: [] as Message[],
    }
  }

  let finalAssistantIndex = -1
  for (let index = messages.length - 1; index >= 0; index--) {
    const message = messages[index]
    if (message.type === 'assistant' && messageHasText(message)) {
      finalAssistantIndex = index
      break
    }
  }

  if (finalAssistantIndex <= 0) {
    const finalMessage = finalAssistantIndex === 0 ? messages[0] : null
    if (finalMessage) {
      const finalBlocks = getOrderedStreamBlocks(finalMessage)
      const finalResponseBlockIndex = findFinalResponseBlockIndex(finalBlocks)
      if (finalResponseBlockIndex > 0) {
        return {
          leadingMessages: [] as Message[],
          processMessages: [{
            ...finalMessage,
            id: `${finalMessage.id}-process`,
            content: '',
            streamBlocks: finalBlocks.slice(0, finalResponseBlockIndex),
          }],
          finalMessages: [{
            ...finalMessage,
            id: `${finalMessage.id}-final`,
            streamBlocks: finalBlocks.slice(finalResponseBlockIndex),
          }],
        }
      }
      return {
        leadingMessages: [] as Message[],
        processMessages: [] as Message[],
        finalMessages: [finalMessage],
      }
    }

    return {
      leadingMessages: [] as Message[],
      processMessages: messages,
      finalMessages: [] as Message[],
    }
  }

  const beforeFinal = messages.slice(0, finalAssistantIndex)
  const finalMessage = messages[finalAssistantIndex]
  const finalBlocks = getOrderedStreamBlocks(finalMessage)
  const finalResponseBlockIndex = findFinalResponseBlockIndex(finalBlocks)
  const finalProcessMessage = finalResponseBlockIndex > 0
    ? [{
      ...finalMessage,
      id: `${finalMessage.id}-process`,
      content: '',
      streamBlocks: finalBlocks.slice(0, finalResponseBlockIndex),
    }]
    : []
  const finalResponseMessage = finalResponseBlockIndex >= 0
    ? {
      ...finalMessage,
      id: `${finalMessage.id}-final`,
      streamBlocks: finalBlocks.slice(finalResponseBlockIndex),
    }
    : finalMessage

  return {
    leadingMessages: beforeFinal.filter((message) => message.type === 'user'),
    processMessages: [
      ...beforeFinal.filter((message) => message.type === 'assistant'),
      ...finalProcessMessage,
    ],
    finalMessages: [
      finalResponseMessage,
      ...messages.slice(finalAssistantIndex + 1),
    ],
  }
}

export function SubAgentTranscriptContent({ selection, active = true, onTranscriptChange }: SubAgentTranscriptContentProps) {
  const { t } = useTranslation('chat')
  const [transcript, setTranscript] = useState<SubAgentTranscript | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const loadSeqRef = useRef(0)
  const parentChatId = selection?.parentChatId
  const agentId = selection?.agentId

  const loadTranscript = useCallback((clearBeforeLoad: boolean) => {
    if (!parentChatId || !agentId) return
    const seq = ++loadSeqRef.current
    if (clearBeforeLoad) {
      setLoading(true)
      setError(null)
      setTranscript(null)
    }

    getSubAgentTranscript(parentChatId, agentId)
      .then((next) => {
        if (seq !== loadSeqRef.current) return
        setTranscript(next)
        onTranscriptChange?.(next)
        setError(null)
      })
      .catch((err) => {
        if (seq !== loadSeqRef.current) return
        setError(err instanceof Error ? err.message : t('subAgent.loadError'))
        if (clearBeforeLoad) setTranscript(null)
      })
      .finally(() => {
        if (seq === loadSeqRef.current && clearBeforeLoad) setLoading(false)
      })
  }, [agentId, onTranscriptChange, parentChatId, t])

  useEffect(() => {
    if (!parentChatId || !agentId) {
      loadSeqRef.current += 1
      setTranscript(null)
      setError(null)
      setLoading(false)
      return
    }
    if (!active) return

    loadTranscript(true)
  }, [active, agentId, loadTranscript, parentChatId])

  useEffect(() => {
    if (!active || !parentChatId || !agentId) return

    let disposed = false
    let refreshTimer: number | null = null
    const queueReload = () => {
      if (refreshTimer !== null) window.clearTimeout(refreshTimer)
      refreshTimer = window.setTimeout(() => {
        refreshTimer = null
        if (!disposed) loadTranscript(false)
      }, 180)
    }

    const dispose = EventsOn(`stream:${parentChatId}`, (raw: Record<string, unknown>) => {
      const eventType = typeof raw?.type === 'string' ? raw.type : ''
      const eventAgentId = typeof raw?.agentId === 'string'
        ? raw.agentId
        : typeof raw?.agent_id === 'string'
          ? raw.agent_id
          : ''
      if (eventAgentId === agentId && eventType === 'subagent_transcript_update') {
        queueReload()
      }
    })

    return () => {
      disposed = true
      dispose()
      if (refreshTimer !== null) window.clearTimeout(refreshTimer)
    }
  }, [active, agentId, loadTranscript, parentChatId])

  const visibleMessages = useMemo(() => (
    (transcript?.messages || []).filter((message) => message.type === 'user' || message.type === 'assistant')
  ), [transcript])
  const terminal = isTerminalStatus(transcript?.status)
  const transcriptView = useMemo(() => splitTranscriptMessages(visibleMessages, terminal), [terminal, visibleMessages])
  const durationMs = useMemo(() => transcriptDurationMs(transcript), [transcript])

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-h-11 shrink-0 items-center gap-2 border-b border-border px-4 py-2 text-sm">
        <span className={cn('shrink-0 rounded-md px-2 py-0.5 text-xs font-medium', statusClassName(transcript?.status))}>
          {statusLabel(t, transcript?.status)}
        </span>
        <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/45" />
        <Tooltip content={transcript?.description || selection?.agentId || t('subAgent.transcript')} position="bottom" containerClassName="min-w-0">
          <span className="min-w-0 truncate text-muted-foreground">
            {transcript?.description || selection?.agentId?.slice(0, 8) || t('subAgent.transcript')}
          </span>
        </Tooltip>
      </div>

      <div className="relative min-h-0 flex-1 overflow-hidden">
        <div ref={scrollRef} className="chat-input-scroll absolute inset-0 overflow-auto">
          {loading ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              {t('subAgent.loading')}
            </div>
          ) : error ? (
            <div className="p-4 text-sm text-destructive">{error}</div>
          ) : !selection ? (
            <div className="p-4 text-sm text-muted-foreground">{t('subAgent.notSelected')}</div>
          ) : visibleMessages.length === 0 ? (
            <div className="p-4 text-sm text-muted-foreground">{t('subAgent.empty')}</div>
          ) : (
            <div className="mx-auto flex w-full max-w-[680px] flex-col gap-3 px-4 py-4">
              {transcriptView.leadingMessages.map((message) => (
                <SubAgentMessage key={message.id} message={message} />
              ))}
              {terminal && transcriptView.processMessages.length > 0 ? (
                <ProcessedGroupBlock durationMs={durationMs} compact>
                  <div className="space-y-2">
                    {transcriptView.processMessages.map((message) => (
                      <SubAgentMessage key={message.id} message={message} />
                    ))}
                  </div>
                </ProcessedGroupBlock>
              ) : (
                transcriptView.processMessages.map((message) => (
                  <SubAgentMessage key={message.id} message={message} />
                ))
              )}
              {transcriptView.finalMessages.map((message) => (
                <SubAgentMessage key={message.id} message={message} />
              ))}
              {!terminal && <SubAgentRunningDots />}
            </div>
          )}
        </div>
        <OverlayScrollbar targetRef={scrollRef} />
      </div>
    </div>
  )
}

function SubAgentRunningDots() {
  return (
    <div className="flex items-center gap-[5px] py-1 pl-1">
      <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_infinite]" />
      <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_0.2s_infinite]" />
      <span className="w-1.5 h-1.5 rounded-full bg-slate-500 animate-[pulse_1.4s_ease-in-out_0.4s_infinite]" />
    </div>
  )
}

export function SubAgentPanel({ selection, open, onClose }: SubAgentPanelProps) {
  const { t } = useTranslation('chat')
  const [panelWidth, setPanelWidth] = useState(getDefaultPanelWidth)
  const [scopeWidth, setScopeWidth] = useState(() => getPanelScopeWidth())
  const [resizing, setResizing] = useState(false)
  const [transcript, setTranscript] = useState<SubAgentTranscript | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const previousOpenRef = useRef(open)
  const panelRef = useRef<HTMLElement>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const resizeStartRef = useRef<{ x: number; width: number } | null>(null)
  const loadSeqRef = useRef(0)

  const handleResizeStart = useCallback((event: ReactMouseEvent<HTMLDivElement>) => {
    if (!open) return
    event.preventDefault()
    resizeStartRef.current = { x: event.clientX, width: panelWidth }
    setResizing(true)
  }, [open, panelWidth])

  useEffect(() => {
    if (!resizing) return

    const handleMouseMove = (event: MouseEvent) => {
      const start = resizeStartRef.current
      if (!start) return
      setPanelWidth(clampPanelWidth(start.width + start.x - event.clientX, scopeWidth))
    }

    const handleMouseUp = () => {
      resizeStartRef.current = null
      setResizing(false)
    }

    const previousCursor = document.body.style.cursor
    const previousUserSelect = document.body.style.userSelect
    document.body.style.cursor = 'col-resize'
    document.body.style.userSelect = 'none'
    window.addEventListener('mousemove', handleMouseMove)
    window.addEventListener('mouseup', handleMouseUp)

    return () => {
      document.body.style.cursor = previousCursor
      document.body.style.userSelect = previousUserSelect
      window.removeEventListener('mousemove', handleMouseMove)
      window.removeEventListener('mouseup', handleMouseUp)
    }
  }, [resizing, scopeWidth])

  useEffect(() => {
    const parent = panelRef.current?.parentElement
    if (!parent) return

    const updateScopeWidth = () => {
      const nextScopeWidth = getPanelScopeWidth(parent.clientWidth)
      setScopeWidth(nextScopeWidth)
      setPanelWidth((width) => clampPanelWidth(width, nextScopeWidth))
    }

    updateScopeWidth()
    const observer = new ResizeObserver(updateScopeWidth)
    observer.observe(parent)
    return () => observer.disconnect()
  }, [])

  const loadTranscript = useCallback((clearBeforeLoad: boolean) => {
    if (!selection) return
    const seq = ++loadSeqRef.current
    if (clearBeforeLoad) {
      setLoading(true)
      setError(null)
      setTranscript(null)
    }

    getSubAgentTranscript(selection.parentChatId, selection.agentId)
      .then((next) => {
        if (seq !== loadSeqRef.current) return
        setTranscript(next)
        setError(null)
      })
      .catch((err) => {
        if (seq !== loadSeqRef.current) return
        setError(err instanceof Error ? err.message : t('subAgent.loadError'))
        if (clearBeforeLoad) setTranscript(null)
      })
      .finally(() => {
        if (seq === loadSeqRef.current && clearBeforeLoad) setLoading(false)
      })
  }, [selection, t])

  useEffect(() => {
    const openingFromClosed = !previousOpenRef.current && open
    previousOpenRef.current = open

    if (!open || !selection) {
      loadSeqRef.current += 1
      setTranscript(null)
      setError(null)
      setLoading(false)
      return
    }

    const loadTimer = window.setTimeout(() => {
      loadTranscript(true)
    }, openingFromClosed ? PANEL_ANIMATION_MS : 0)
    return () => window.clearTimeout(loadTimer)
  }, [loadTranscript, open, selection])

  useEffect(() => {
    if (!open || !selection) return

    let disposed = false
    let refreshTimer: number | null = null
    const queueReload = () => {
      if (refreshTimer !== null) window.clearTimeout(refreshTimer)
      refreshTimer = window.setTimeout(() => {
        refreshTimer = null
        if (!disposed) loadTranscript(false)
      }, 180)
    }

    const dispose = EventsOn(`stream:${selection.parentChatId}`, (raw: Record<string, unknown>) => {
      const eventType = typeof raw?.type === 'string' ? raw.type : ''
      const agentId = typeof raw?.agentId === 'string'
        ? raw.agentId
        : typeof raw?.agent_id === 'string'
          ? raw.agent_id
          : ''
      if (agentId === selection.agentId && (eventType === 'subagent_transcript_update' || eventType !== '')) {
        queueReload()
      }
    })

    return () => {
      disposed = true
      dispose()
      if (refreshTimer !== null) window.clearTimeout(refreshTimer)
    }
  }, [loadTranscript, open, selection])

  const visibleMessages = useMemo(() => (
    (transcript?.messages || []).filter((message) => message.type === 'user' || message.type === 'assistant')
  ), [transcript])
  const terminal = isTerminalStatus(transcript?.status)
  const transcriptView = useMemo(() => splitTranscriptMessages(visibleMessages, terminal), [terminal, visibleMessages])
  const durationMs = useMemo(() => transcriptDurationMs(transcript), [transcript])

  const headerTitle = transcript?.agentType || t('subAgent.agent')
  const headerDescription = transcript?.description || (selection ? selection.agentId.slice(0, 8) : '')

  return (
    <motion.aside
      ref={panelRef}
      className={cn(
        'relative shrink-0 overflow-hidden border-l border-border bg-background'
      )}
      initial={{ width: 0, opacity: 0, x: 24 }}
      animate={{ width: open ? panelWidth : 0, opacity: open ? 1 : 0, x: open ? 0 : 24 }}
      exit={{ width: 0, opacity: 0, x: 24 }}
      transition={resizing ? { duration: 0 } : { duration: 0.26, ease: [0.4, 0, 0.2, 1] }}
      style={{
        boxShadow: open ? '-18px 0 30px -28px rgba(15, 23, 42, 0.55)' : 'none',
      }}
    >
      <div
        className="no-drag absolute left-0 top-0 z-30 h-full w-2 cursor-col-resize"
        onMouseDown={handleResizeStart}
        style={{ '--wails-draggable': 'no-drag' } as CSSProperties}
        aria-hidden="true"
      />
      <div className="flex h-full min-h-0 flex-col" style={{ width: panelWidth }}>
        <div
          className="drag-region flex h-[44px] shrink-0 items-center justify-between gap-3 px-4"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <div className="flex min-w-0 items-center gap-2">
            <div className="inline-flex h-9 min-w-0 max-w-full items-center gap-2 rounded-xl bg-muted/65 px-3 text-foreground shadow-[inset_0_0_0_1px_rgba(15,23,42,0.03)]">
              <Bot className="h-4 w-4 shrink-0 text-foreground/75" />
              <span className="truncate text-sm font-medium">{headerTitle}</span>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="no-drag grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
            aria-label={t('subAgent.closePanel')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex min-h-11 shrink-0 items-center gap-2 border-b border-border px-4 py-2 text-sm">
          <span className={cn('shrink-0 rounded-md px-2 py-0.5 text-xs font-medium', statusClassName(transcript?.status))}>
            {statusLabel(t, transcript?.status)}
          </span>
          <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/45" />
          <Tooltip content={headerDescription || t('subAgent.transcript')} position="bottom" containerClassName="min-w-0">
            <span className="min-w-0 truncate text-muted-foreground">
              {headerDescription || t('subAgent.transcript')}
            </span>
          </Tooltip>
        </div>

        <div className="relative min-h-0 flex-1 overflow-hidden">
          <div ref={scrollRef} className="chat-input-scroll absolute inset-0 overflow-auto">
            {loading ? (
              <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                {t('subAgent.loading')}
              </div>
            ) : error ? (
              <div className="p-4 text-sm text-destructive">{error}</div>
            ) : !selection ? (
              <div className="p-4 text-sm text-muted-foreground">{t('subAgent.notSelected')}</div>
            ) : visibleMessages.length === 0 ? (
              <div className="p-4 text-sm text-muted-foreground">{t('subAgent.empty')}</div>
            ) : (
              <div className="mx-auto flex w-full max-w-[680px] flex-col gap-3 px-4 py-4">
                {transcriptView.leadingMessages.map((message) => (
                  <SubAgentMessage key={message.id} message={message} />
                ))}
                {terminal && transcriptView.processMessages.length > 0 ? (
                  <ProcessedGroupBlock durationMs={durationMs} compact>
                    <div className="space-y-2">
                      {transcriptView.processMessages.map((message) => (
                        <SubAgentMessage key={message.id} message={message} />
                      ))}
                    </div>
                  </ProcessedGroupBlock>
                ) : (
                  transcriptView.processMessages.map((message) => (
                    <SubAgentMessage key={message.id} message={message} />
                  ))
                )}
                {transcriptView.finalMessages.map((message) => (
                  <SubAgentMessage key={message.id} message={message} />
                ))}
                {!terminal && <SubAgentRunningDots />}
              </div>
            )}
          </div>
          <OverlayScrollbar targetRef={scrollRef} />
        </div>
      </div>
    </motion.aside>
  )
}
