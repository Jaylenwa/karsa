import { useEffect, useRef, useCallback, useState, type PointerEvent as ReactPointerEvent, type TransitionEvent } from 'react'
import { Plus, Terminal as TerminalIcon, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { StartTerminal, TerminalWrite, TerminalResize, StopTerminal } from '@/wailsjs/go/app/App'
import { EventsOn } from '@/wailsjs/runtime/runtime'
import { cn } from '@/utils/cn'
import { pathBasename } from '@/utils/pathDisplay'
import { Tooltip } from '../ui/tooltip'

interface TerminalPanelProps {
  visible: boolean
  cwd?: string
  projectName?: string | null
  onCollapse: () => void
}

type TerminalStatus = 'idle' | 'starting' | 'running' | 'exited' | 'error'

interface TerminalTab {
  id: string
  title: string
  cwd?: string
  status: TerminalStatus
  error?: string | null
}

interface TerminalRuntime {
  term: Terminal
  fitAddon: FitAddon
  disposables: Array<{ dispose: () => void }>
}

const MIN_TERMINAL_HEIGHT = 180
const FALLBACK_TERMINAL_HEIGHT = 260

function getMaxTerminalHeight(): number {
  if (typeof window === 'undefined') return FALLBACK_TERMINAL_HEIGHT
  return Math.max(MIN_TERMINAL_HEIGHT, Math.floor(window.innerHeight * 0.5))
}

function clampTerminalHeight(height: number): number {
  return Math.min(Math.max(height, MIN_TERMINAL_HEIGHT), getMaxTerminalHeight())
}

function getDefaultTerminalHeight(): number {
  if (typeof window === 'undefined') return FALLBACK_TERMINAL_HEIGHT
  return clampTerminalHeight(Math.min(360, Math.round(window.innerHeight * 0.34)))
}

function createTerminalId(): string {
  return `terminal-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

function createXterm(): Terminal {
  return new Terminal({
    fontSize: 13,
    lineHeight: 1.25,
    fontFamily: 'Menlo, Monaco, "SF Mono", "Cascadia Mono", "Courier New", monospace',
    cursorBlink: true,
    cursorStyle: 'bar',
    allowTransparency: false,
    scrollback: 8000,
    theme: {
      background: '#ffffff',
      foreground: '#2f3337',
      cursor: '#24292f',
      selectionBackground: '#dbeafe',
      black: '#24292f',
      red: '#cf222e',
      green: '#1a7f37',
      yellow: '#9a6700',
      blue: '#0969da',
      magenta: '#8250df',
      cyan: '#1b7c83',
      white: '#f6f8fa',
      brightBlack: '#6e7781',
      brightRed: '#d1242f',
      brightGreen: '#1f883d',
      brightYellow: '#bf8700',
      brightBlue: '#0969da',
      brightMagenta: '#8250df',
      brightCyan: '#3192aa',
      brightWhite: '#ffffff',
    },
  })
}

export function TerminalPanel({ visible, cwd, projectName, onCollapse }: TerminalPanelProps) {
  const { t } = useTranslation('chat')
  const containerRefs = useRef<Record<string, HTMLDivElement | null>>({})
  const runtimesRef = useRef<Map<string, TerminalRuntime>>(new Map())
  const resizeStartRef = useRef<{ y: number; height: number } | null>(null)
  const fitTimeoutRef = useRef<number | null>(null)
  const [panelHeight, setPanelHeight] = useState(getDefaultTerminalHeight)
  const [isResizing, setIsResizing] = useState(false)
  const [heightSettled, setHeightSettled] = useState(false)
  const [terminals, setTerminals] = useState<TerminalTab[]>([])
  const [activeTerminalId, setActiveTerminalId] = useState<string | null>(null)

  const location = projectName || pathBasename(cwd) || t('terminal.local')

  // Refs to avoid stale closures
  const tabCwdRef = useRef<Record<string, string>>({})
  const initializedRef = useRef<Set<string>>(new Set())
  const ptyStartedRef = useRef<Set<string>>(new Set())

  const updateTerminal = useCallback((id: string, patch: Partial<TerminalTab>) => {
    setTerminals((items) => items.map((item) => item.id === id ? { ...item, ...patch } : item))
  }, [])

  const fitTerminal = useCallback((id: string | null, focus = true) => {
    if (!id) return
    requestAnimationFrame(() => {
      const runtime = runtimesRef.current.get(id)
      if (!runtime) return
      runtime.fitAddon.fit()
      if (focus) {
        runtime.term.focus()
      }
    })
  }, [])

  const scheduleStableFit = useCallback((id: string | null, focus = true) => {
    if (!id) return
    if (fitTimeoutRef.current != null) {
      window.clearTimeout(fitTimeoutRef.current)
    }
    fitTimeoutRef.current = window.setTimeout(() => {
      fitTimeoutRef.current = null
      fitTerminal(id, focus)
    }, 320)
  }, [fitTerminal])

  const disposeTerminalRuntime = useCallback((id: string) => {
    const runtime = runtimesRef.current.get(id)
    if (!runtime) return

    for (const disposable of runtime.disposables) {
      disposable.dispose()
    }
    runtime.term.dispose()
    runtimesRef.current.delete(id)
    containerRefs.current[id] = null
  }, [])

  const createTerminal = useCallback(() => {
    const id = createTerminalId()
    const tab: TerminalTab = {
      id,
      title: location,
      cwd,
      status: 'idle',
      error: null,
    }
    tabCwdRef.current[id] = cwd || ''
    setTerminals((items) => [...items, tab])
    setActiveTerminalId(id)
  }, [cwd, location])

  // Start the PTY process for a terminal that already has an xterm instance.
  // Uses refs to avoid stale closure issues.
  const startPtyForTerminal = useCallback(async (id: string) => {
    if (ptyStartedRef.current.has(id)) return

    const runtime = runtimesRef.current.get(id)
    if (!runtime) return

    // Wait for the container to have a real size before fitting
    await new Promise<void>((resolve) => {
      requestAnimationFrame(() => {
        requestAnimationFrame(() => {
          resolve()
        })
      })
    })

    // Re-check after async gap
    if (ptyStartedRef.current.has(id)) return

    runtime.fitAddon.fit()
    const dims = runtime.fitAddon.proposeDimensions()
    const cols = Math.max(dims?.cols ?? 80, 1)
    const rows = Math.max(dims?.rows ?? 24, 1)

    const tabCwd = tabCwdRef.current[id] ?? ''

    let result: Record<string, any>
    try {
      result = await StartTerminal(id, cols, rows, tabCwd)
    } catch (err) {
      result = {
        success: false,
        error: err instanceof Error ? err.message : t('terminal.startError'),
      }
    }

    if (result?.success === false) {
      const message = typeof result.error === 'string' ? result.error : t('terminal.startError')
      updateTerminal(id, { status: 'error', error: message })
      runtime.term.writeln(`\x1b[31m${message}\x1b[0m`)
      return
    }

    ptyStartedRef.current.add(id)
    updateTerminal(id, { status: 'running', error: null })
    fitTerminal(id)
  }, [fitTerminal, t, updateTerminal])

  const closeTerminal = useCallback((id: string) => {
    const index = terminals.findIndex((item) => item.id === id)
    const nextActiveId = activeTerminalId === id
      ? terminals[index + 1]?.id || terminals[index - 1]?.id || null
      : activeTerminalId

    disposeTerminalRuntime(id)
    initializedRef.current.delete(id)
    ptyStartedRef.current.delete(id)
    delete tabCwdRef.current[id]
    setTerminals((items) => items.filter((item) => item.id !== id))
    setActiveTerminalId(nextActiveId)
    if (!nextActiveId) {
      onCollapse()
    }
    void StopTerminal(id)
  }, [activeTerminalId, disposeTerminalRuntime, onCollapse, terminals])

  const startResize = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return

    event.preventDefault()
    resizeStartRef.current = {
      y: event.clientY,
      height: panelHeight,
    }
    setIsResizing(true)

    const previousCursor = document.body.style.cursor
    const previousUserSelect = document.body.style.userSelect
    document.body.style.cursor = 'ns-resize'
    document.body.style.userSelect = 'none'

    const handlePointerMove = (moveEvent: PointerEvent) => {
      const start = resizeStartRef.current
      if (!start) return

      const nextHeight = start.height + start.y - moveEvent.clientY
      setPanelHeight(clampTerminalHeight(nextHeight))
      fitTerminal(activeTerminalId, false)
    }

    const stopResize = () => {
      resizeStartRef.current = null
      setIsResizing(false)
      document.body.style.cursor = previousCursor
      document.body.style.userSelect = previousUserSelect
      window.removeEventListener('pointermove', handlePointerMove)
      window.removeEventListener('pointerup', stopResize)
      window.removeEventListener('pointercancel', stopResize)
      fitTerminal(activeTerminalId)
    }

    window.addEventListener('pointermove', handlePointerMove)
    window.addEventListener('pointerup', stopResize)
    window.addEventListener('pointercancel', stopResize)
  }, [activeTerminalId, fitTerminal, panelHeight])

  const handlePanelTransitionEnd = useCallback((event: TransitionEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget || event.propertyName !== 'height') return

    const settled = visible && !isResizing
    setHeightSettled(settled)
  }, [isResizing, visible])

  useEffect(() => {
    const dataDispose = EventsOn('terminal:data', (payload: { id?: string; data?: string } | string) => {
      if (typeof payload === 'string') return
      if (!payload?.id || typeof payload.data !== 'string') return
      runtimesRef.current.get(payload.id)?.term.write(payload.data)
    })

    const exitDispose = EventsOn('terminal:exit', (payload: { id?: string } | string) => {
      const id = typeof payload === 'string' ? payload : payload?.id
      if (!id) return
      updateTerminal(id, { status: 'exited' })
    })

    return () => {
      dataDispose()
      exitDispose()
    }
  }, [updateTerminal])

  // Auto-create first terminal when panel becomes visible
  useEffect(() => {
    if (!visible) return

    if (terminals.length === 0) {
      createTerminal()
      return
    }

    if (!activeTerminalId) {
      setActiveTerminalId(terminals[0].id)
    }
  }, [activeTerminalId, createTerminal, terminals, visible])

  // Reset heightSettled only when panel visibility changes (not on tab switch)
  useEffect(() => {
    if (visible) {
      setHeightSettled(false)
    } else {
      setHeightSettled(false)
      if (fitTimeoutRef.current != null) {
        window.clearTimeout(fitTimeoutRef.current)
        fitTimeoutRef.current = null
      }
    }
  }, [visible])

  // Initialize xterm + start PTY for the active terminal.
  // This is the core effect — it handles both creating the xterm instance
  // and starting the PTY, with proper timing to ensure DOM is ready.
  useEffect(() => {
    if (!visible || !activeTerminalId) return

    const id = activeTerminalId

    // If already fully initialized and PTY started, just refit
    if (initializedRef.current.has(id) && ptyStartedRef.current.has(id)) {
      if (heightSettled) {
        fitTerminal(id)
      } else {
        scheduleStableFit(id)
      }
      return
    }

    // If xterm is initialized but PTY not started yet, wait for heightSettled
    if (initializedRef.current.has(id) && !ptyStartedRef.current.has(id)) {
      if (heightSettled) {
        void startPtyForTerminal(id)
      }
      return
    }

    // Need to initialize xterm — wait for container DOM to be ready
    const init = async () => {
      // Wait for React to render the container DOM
      await new Promise<void>((resolve) => {
        requestAnimationFrame(() => {
          requestAnimationFrame(() => {
            resolve()
          })
        })
      })

      const container = containerRefs.current[id]
      if (!container) return

      // Double-check: another effect run may have already initialized this
      if (initializedRef.current.has(id)) {
        if (ptyStartedRef.current.has(id)) {
          fitTerminal(id)
        } else if (heightSettled) {
          void startPtyForTerminal(id)
        }
        return
      }

      updateTerminal(id, { status: 'starting', error: null })

      const term = createXterm()
      const fitAddon = new FitAddon()
      term.loadAddon(fitAddon)
      term.open(container)

      const runtime: TerminalRuntime = {
        term,
        fitAddon,
        disposables: [],
      }
      runtimesRef.current.set(id, runtime)

      runtime.disposables = [
        term.onData((data) => {
          void TerminalWrite(id, data)
        }),
        term.onResize(({ cols, rows }) => {
          if (cols > 0 && rows > 0) {
            void TerminalResize(id, cols, rows)
          }
        }),
      ]

      initializedRef.current.add(id)

      // Only start PTY if panel height is settled (container has real size)
      if (heightSettled) {
        void startPtyForTerminal(id)
      }
    }

    void init()
  }, [activeTerminalId, fitTerminal, heightSettled, scheduleStableFit, startPtyForTerminal, updateTerminal, visible])

  // When heightSettled becomes true, start PTY for any terminals that are waiting
  useEffect(() => {
    if (!heightSettled || !visible) return

    for (const id of initializedRef.current) {
      if (!ptyStartedRef.current.has(id)) {
        void startPtyForTerminal(id)
      }
    }
  }, [heightSettled, startPtyForTerminal, visible])

  // Refit when height settles
  useEffect(() => {
    if (!visible || !activeTerminalId || !heightSettled) return
    fitTerminal(activeTerminalId)
  }, [activeTerminalId, fitTerminal, heightSettled, visible])

  // ResizeObserver for container size changes
  useEffect(() => {
    if (!visible || !activeTerminalId) return

    const container = containerRefs.current[activeTerminalId]
    if (!container) return

    const resizeObserver = new ResizeObserver(() => {
      if (heightSettled || isResizing) {
        fitTerminal(activeTerminalId, false)
      }
    })
    resizeObserver.observe(container)

    return () => resizeObserver.disconnect()
  }, [activeTerminalId, fitTerminal, heightSettled, isResizing, visible])

  // Window resize handler
  useEffect(() => {
    const handleWindowResize = () => {
      setPanelHeight((height) => clampTerminalHeight(height))
      if (visible) {
        fitTerminal(activeTerminalId, false)
      }
    }

    window.addEventListener('resize', handleWindowResize)
    return () => window.removeEventListener('resize', handleWindowResize)
  }, [activeTerminalId, fitTerminal, visible])

  // Cleanup on unmount only
  useEffect(() => {
    return () => {
      for (const id of Array.from(runtimesRef.current.keys())) {
        disposeTerminalRuntime(id)
        void StopTerminal(id)
      }
      if (fitTimeoutRef.current != null) {
        window.clearTimeout(fitTimeoutRef.current)
      }
    }
  }, [disposeTerminalRuntime])

  return (
    <div
      className={cn(
        'group relative shrink-0 overflow-hidden border-t border-border bg-background duration-300 ease-out',
        isResizing ? 'transition-none' : 'transition-[height,opacity]',
        visible ? 'opacity-100' : 'opacity-0'
      )}
      style={{ height: visible ? panelHeight : 0 }}
      onTransitionEnd={handlePanelTransitionEnd}
    >
      <Tooltip
        content={t('terminal.resize')}
        position="bottom"
        containerClassName="no-drag absolute left-0 right-0 top-0 z-10 flex h-2 cursor-ns-resize items-start justify-center"
      >
        <div
          className="flex h-full w-full items-start justify-center"
          onPointerDown={startResize}
          role="separator"
          aria-orientation="horizontal"
          aria-label={t('terminal.resize')}
        >
          <div className={cn(
            'mt-1 h-0.5 w-12 rounded-full bg-border opacity-0 transition-opacity',
            isResizing ? 'opacity-100' : 'group-hover:opacity-100 hover:opacity-100'
          )} />
        </div>
      </Tooltip>

      <div className="flex h-full min-h-0 flex-col bg-background">
        <div className="drag-region flex h-9 shrink-0 items-center justify-between bg-background px-3">
          <div className="no-drag flex min-w-0 flex-1 items-center gap-2 overflow-x-auto pr-3">
            {terminals.map((terminal) => {
              const active = terminal.id === activeTerminalId
              return (
                <div key={terminal.id} className="group/tab relative shrink-0">
                  <Tooltip content={terminal.title} position="top" containerClassName="shrink-0">
                    <button
                      type="button"
                      onClick={() => setActiveTerminalId(terminal.id)}
                      className={cn(
                        'inline-flex h-8 max-w-[250px] items-center gap-2 rounded-xl py-0 pl-3 pr-8 text-[13px] transition-colors',
                        active
                          ? 'bg-muted text-foreground'
                          : 'text-muted-foreground hover:bg-muted/70 hover:text-foreground'
                      )}
                      aria-label={terminal.title}
                    >
                      <TerminalIcon className="h-4 w-4 shrink-0" />
                      <span className="truncate font-medium">{terminal.title}</span>
                    </button>
                  </Tooltip>
                  <Tooltip content={t('terminal.closeTab')} position="top" containerClassName="absolute right-1 top-1/2 -translate-y-1/2">
                    <button
                      type="button"
                      onClick={(event) => {
                        event.stopPropagation()
                        closeTerminal(terminal.id)
                      }}
                      className="inline-flex h-6 w-6 items-center justify-center rounded-md text-muted-foreground opacity-0 transition-all hover:bg-background hover:text-foreground group-hover/tab:opacity-100"
                      aria-label={t('terminal.closeTab')}
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </Tooltip>
                </div>
              )
            })}
            <Tooltip content={t('terminal.newTab')} position="top" containerClassName="shrink-0">
              <button
                type="button"
                onClick={createTerminal}
                className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                aria-label={t('terminal.newTab')}
              >
                <Plus className="h-4 w-4" />
              </button>
            </Tooltip>
          </div>

          <Tooltip content={t('terminal.collapse')} position="top" containerClassName="shrink-0">
            <button
              type="button"
              onClick={onCollapse}
              className="no-drag inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
              aria-label={t('terminal.collapse')}
            >
              <X className="h-4 w-4" />
            </button>
          </Tooltip>
        </div>

        <div className="relative min-h-0 flex-1 bg-background">
          {terminals.map((terminal) => (
            <div
              key={terminal.id}
              dir="ltr"
              ref={(node) => {
                containerRefs.current[terminal.id] = node
              }}
              className={cn(
                'absolute bottom-3 left-6 right-6 top-1 min-h-0 overflow-hidden bg-background [&_.xterm]:h-full [&_.xterm-viewport]:!bg-transparent',
                terminal.id === activeTerminalId ? 'block' : 'hidden'
              )}
            />
          ))}
          {terminals.length === 0 && (
            <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
              {t('terminal.noSessions')}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
