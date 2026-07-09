import { useCallback, useEffect, useRef, useState } from 'react'
import type { CSSProperties, MouseEvent as ReactMouseEvent } from 'react'
import { Bot, Code2, FileText, PanelRightClose, X } from 'lucide-react'
import { AnimatePresence, motion } from 'motion/react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/utils/cn'
import { pathBasename } from '@/utils/pathDisplay'
import type { SubAgentTranscript } from '@/services/types'
import { FilePreviewContent } from './FilePreviewPanel'
import { SubAgentTranscriptContent } from './SubAgentPanel'
import { Tooltip } from '../ui/tooltip'

export type RightWorkspaceTab =
  | {
    id: string
    kind: 'subagent'
    parentChatId: string
    agentId: string
    title: string
    agentType?: string
    description?: string
    status?: string
  }
  | {
    id: string
    kind: 'file'
    filePath: string
    title: string
  }

interface RightWorkspacePanelProps {
  tabs: RightWorkspaceTab[]
  activeTabId: string | null
  open: boolean
  onSelectTab: (tabId: string) => void
  onCloseTab: (tabId: string) => void
  onClose: () => void
  onSubAgentTranscriptChange?: (transcript: SubAgentTranscript) => void
}

const PANEL_MIN_WIDTH = 340
const PANEL_DEFAULT_MAX_WIDTH = 620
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
  return clampPanelWidth(Math.min(PANEL_DEFAULT_MAX_WIDTH, Math.floor(scopeWidth * 0.44)), scopeWidth)
}

function tabLabel(tab: RightWorkspaceTab) {
  if (tab.kind === 'file') return tab.title || pathBasename(tab.filePath) || 'File'
  return tab.description || tab.title || tab.agentType || tab.agentId.slice(0, 8)
}

function tabTitle(tab: RightWorkspaceTab) {
  if (tab.kind === 'file') return tab.filePath
  return [tab.agentType, tab.description || tab.agentId].filter(Boolean).join(' · ')
}

function subAgentRunning(status?: string) {
  return !status || status === 'running'
}

function RightWorkspaceTabButton({ tab, active, onSelect, onClose }: {
  tab: RightWorkspaceTab
  active: boolean
  onSelect: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('chat')
  const Icon = tab.kind === 'subagent' ? Bot : Code2
  const running = tab.kind === 'subagent' && subAgentRunning(tab.status)

  return (
    <Tooltip content={tabTitle(tab)} position="bottom" containerClassName="min-w-0 shrink-0">
      <div
        className={cn(
          'group/tab no-drag inline-flex h-8 min-w-0 max-w-[190px] shrink-0 items-center rounded-lg border transition-colors',
          active
            ? 'border-border bg-background text-foreground shadow-sm'
            : 'border-transparent bg-transparent text-muted-foreground hover:bg-muted/60 hover:text-foreground'
        )}
      >
        <button
          type="button"
          onClick={onSelect}
          className="inline-flex h-full min-w-0 flex-1 items-center gap-2 rounded-l-lg pl-2.5 pr-1.5 text-left"
        >
          <Icon className={cn('h-3.5 w-3.5 shrink-0', running && 'text-foreground/80')} />
          <span className={cn('min-w-0 truncate text-xs font-medium', running && 'karsa-running-text')}>
            {tabLabel(tab)}
          </span>
        </button>
        <button
          type="button"
          aria-label={t('rightWorkspace.closeTab')}
          onClick={onClose}
          className={cn(
            'mr-1 grid h-5 w-5 shrink-0 place-items-center rounded text-muted-foreground/45 transition-colors hover:bg-muted hover:text-foreground',
            !active && 'opacity-0 group-hover/tab:opacity-100'
          )}
        >
          <X className="h-3 w-3" />
        </button>
      </div>
    </Tooltip>
  )
}

function RightWorkspaceEmptyState() {
  const { t } = useTranslation('chat')

  return (
    <div className="flex h-full min-h-0 items-center px-5 pb-[15vh] pt-12">
      <div className="mx-auto w-full">
        <div className="mb-4 text-center">
          <h2 className="text-sm font-semibold text-foreground">{t('rightWorkspace.empty.title')}</h2>
          <p className="mx-auto mt-2 max-w-[520px] text-xs leading-5 text-muted-foreground">
            {t('rightWorkspace.empty.description')}
          </p>
        </div>
        <div className="mx-auto w-fit max-w-full overflow-hidden rounded-lg border border-border/70 bg-background/80">
          <div className="flex min-h-10 items-center gap-3 border-b border-border/60 px-5 text-xs font-medium text-muted-foreground">
            <FileText className="h-3.5 w-3.5 shrink-0 text-muted-foreground/70" />
            <span className="min-w-0 whitespace-nowrap">{t('rightWorkspace.empty.filePreview')}</span>
          </div>
          <div className="flex min-h-10 items-center gap-3 px-5 text-xs font-medium text-muted-foreground">
            <Bot className="h-3.5 w-3.5 shrink-0 text-muted-foreground/70" />
            <span className="min-w-0 whitespace-nowrap">{t('rightWorkspace.empty.subAgentTrace')}</span>
          </div>
        </div>
      </div>
    </div>
  )
}

export function RightWorkspacePanel({
  tabs,
  activeTabId,
  open,
  onSelectTab,
  onCloseTab,
  onClose,
  onSubAgentTranscriptChange,
}: RightWorkspacePanelProps) {
  const { t } = useTranslation('chat')
  const [panelWidth, setPanelWidth] = useState(getDefaultPanelWidth)
  const [scopeWidth, setScopeWidth] = useState(() => getPanelScopeWidth())
  const [resizing, setResizing] = useState(false)
  const panelRef = useRef<HTMLElement>(null)
  const resizeStartRef = useRef<{ x: number; width: number } | null>(null)
  const activeTab = tabs.find((tab) => tab.id === activeTabId) || tabs[0]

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

  return (
    <motion.aside
      ref={panelRef}
      className="relative shrink-0 overflow-hidden border-l border-border bg-background"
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
          <div className="no-drag flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto">
            {activeTab && (
              tabs.map((tab) => (
                <RightWorkspaceTabButton
                  key={tab.id}
                  tab={tab}
                  active={tab.id === activeTab.id}
                  onSelect={() => onSelectTab(tab.id)}
                  onClose={() => onCloseTab(tab.id)}
                />
              ))
            )}
          </div>
          <Tooltip content={t('rightWorkspace.collapse')} position="bottom" containerClassName="shrink-0">
            <button
              type="button"
              onClick={onClose}
              className="no-drag grid h-8 w-8 shrink-0 place-items-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              aria-label={t('rightWorkspace.collapse')}
            >
              <PanelRightClose className="h-4 w-4" />
            </button>
          </Tooltip>
        </div>

        <div className="relative min-h-0 flex-1 overflow-hidden">
          <AnimatePresence mode="wait" initial={false}>
            {activeTab ? (
              <motion.div
                key={activeTab.id}
                className="absolute inset-0 min-h-0"
                initial={{ opacity: 0, x: 10 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: -8 }}
                transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
              >
                {activeTab.kind === 'subagent' ? (
                  <SubAgentTranscriptContent
                    selection={{ parentChatId: activeTab.parentChatId, agentId: activeTab.agentId }}
                    active={open}
                    onTranscriptChange={onSubAgentTranscriptChange}
                  />
                ) : (
                  <FilePreviewContent filePath={activeTab.filePath} active={open} />
                )}
              </motion.div>
            ) : (
              <motion.div
                key="empty"
                className="absolute inset-0 min-h-0"
                initial={{ opacity: 0, x: 10 }}
                animate={{ opacity: 1, x: 0 }}
                exit={{ opacity: 0, x: -8 }}
                transition={{ duration: 0.16, ease: [0.4, 0, 0.2, 1] }}
              >
                <RightWorkspaceEmptyState />
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </div>
    </motion.aside>
  )
}
