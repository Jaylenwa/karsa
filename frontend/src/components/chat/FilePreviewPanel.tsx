import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, MouseEvent as ReactMouseEvent } from 'react'
import { ChevronRight, Code2, Eye, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { onFilePreviewChanged, readLocalFile, startFilePreviewWatch, stopFilePreviewWatch } from '@/services/api'
import type { FilePreviewChangeEvent } from '@/services/types'
import { cn } from '@/utils/cn'
import { highlightCode, type HighlightResult } from '@/utils/shiki'
import { pathBasename, pathBreadcrumbs, pathExtname } from '@/utils/pathDisplay'
import { MarkdownRenderer } from '@/components/markdown'
import { OverlayScrollbar } from '@/components/ui/OverlayScrollbar'
import { Tooltip } from '@/components/ui/tooltip'

interface FilePreviewPanelProps {
  filePath: string | null
  open: boolean
}

const PANEL_ANIMATION_MS = 300
const PANEL_MIN_WIDTH = 320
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

function getFileName(filePath: string | null): string {
  return pathBasename(filePath) || 'File preview'
}

function getFileBreadcrumbs(filePath: string | null): string[] {
  return pathBreadcrumbs(filePath)
}

function looksBinary(content: string): boolean {
  if (!content) return false
  return content.includes('\u0000')
}

function getPreviewLanguage(filePath: string | null): string {
  if (!filePath) return 'text'
  const name = pathBasename(filePath).toLowerCase() || filePath.toLowerCase()
  const ext = pathExtname(filePath)

  if (['bashrc', 'zshrc', 'profile'].includes(name)) return 'bash'
  if (['dockerfile'].includes(name)) return 'docker'

  const byExtension: Record<string, string> = {
    js: 'javascript',
    jsx: 'jsx',
    ts: 'typescript',
    tsx: 'tsx',
    py: 'python',
    go: 'go',
    rs: 'rust',
    java: 'java',
    c: 'c',
    h: 'c',
    cpp: 'cpp',
    cc: 'cpp',
    cxx: 'cpp',
    hpp: 'cpp',
    cs: 'csharp',
    php: 'php',
    rb: 'ruby',
    swift: 'swift',
    kt: 'kotlin',
    kts: 'kotlin',
    sql: 'sql',
    html: 'html',
    htm: 'html',
    css: 'css',
    scss: 'css',
    json: 'json',
    jsonc: 'json',
    yaml: 'yaml',
    yml: 'yaml',
    md: 'markdown',
    markdown: 'markdown',
    sh: 'bash',
    bash: 'bash',
    zsh: 'bash',
    fish: 'shell',
    dockerfile: 'docker',
    graphql: 'graphql',
    gql: 'graphql',
    vue: 'vue',
    xml: 'xml',
    diff: 'diff',
    patch: 'diff',
  }

  return byExtension[ext] || byExtension[name] || 'text'
}

function isMarkdownFile(filePath: string | null): boolean {
  if (!filePath) return false
  const name = pathBasename(filePath).toLowerCase() || filePath.toLowerCase()
  return name.endsWith('.md') || name.endsWith('.markdown')
}

function SourcePreview({ lines, highlighted }: { lines: string[]; highlighted: HighlightResult | null }) {
  return (
    <div dir="ltr" className="flex min-w-max py-3 font-mono text-[12px] leading-5 text-foreground">
      <div className="sticky left-0 z-10 w-10 shrink-0 select-none bg-[#ffffff] px-2 text-right text-muted-foreground/55 dark:bg-[#0d1117]">
        {lines.map((_, index) => (
          <div key={index} className="h-5">
            {index + 1}
          </div>
        ))}
      </div>
      {highlighted ? (
        <div
          className="file-preview-shiki min-w-0 px-2 [&_code]:font-mono [&_pre]:!m-0 [&_pre]:!min-w-0 [&_pre]:!bg-transparent [&_pre]:!p-0 [&_pre]:text-[12px] [&_pre]:leading-5"
          dangerouslySetInnerHTML={{ __html: highlighted.html }}
        />
      ) : (
        <pre className="m-0 min-w-0 px-2 p-0 font-mono text-[12px] leading-5 text-foreground">
          {lines.map((line, index) => (
            <div key={index} className="h-5 whitespace-pre">
              {line || ' '}
            </div>
          ))}
        </pre>
      )}
    </div>
  )
}

export function FilePreviewContent({ filePath, active = true }: { filePath: string | null; active?: boolean }) {
  const { t } = useTranslation('markdown')
  const [content, setContent] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [highlighted, setHighlighted] = useState<HighlightResult | null>(null)
  const [markdownMode, setMarkdownMode] = useState<'preview' | 'source'>('preview')
  const scrollRef = useRef<HTMLDivElement>(null)
  const loadSeqRef = useRef(0)

  const loadFile = useCallback((path: string, clearBeforeLoad: boolean) => {
    const seq = ++loadSeqRef.current
    if (clearBeforeLoad) {
      setLoading(true)
      setError(null)
      setHighlighted(null)
      setContent('')
    }

    readLocalFile(path)
      .then((result) => {
        if (seq !== loadSeqRef.current) return
        if (!result.success) {
          setError(result.error || 'Unable to read file')
          setContent('')
          return
        }
        setContent(result.content || '')
        setError(null)
      })
      .catch((err) => {
        if (seq !== loadSeqRef.current) return
        if (clearBeforeLoad) {
          setError(err instanceof Error ? err.message : 'Unable to read file')
          setContent('')
        }
      })
      .finally(() => {
        if (seq === loadSeqRef.current && clearBeforeLoad) {
          setLoading(false)
        }
      })
  }, [])

  useEffect(() => {
    if (!filePath) {
      loadSeqRef.current += 1
      setContent('')
      setError(null)
      setLoading(false)
      setHighlighted(null)
      return
    }
    if (!active) return

    loadFile(filePath, true)
  }, [active, filePath, loadFile])

  useEffect(() => {
    if (!active || !filePath) return

    let disposed = false
    let refreshTimer: number | null = null

    const queueReload = () => {
      if (refreshTimer !== null) {
        window.clearTimeout(refreshTimer)
      }
      refreshTimer = window.setTimeout(() => {
        refreshTimer = null
        if (!disposed) {
          loadFile(filePath, false)
        }
      }, 120)
    }

    startFilePreviewWatch(filePath).catch((err) => {
      console.warn('Failed to start file preview watch:', err)
    })

    const dispose = onFilePreviewChanged((_event: FilePreviewChangeEvent) => {
      queueReload()
    })

    return () => {
      disposed = true
      dispose()
      if (refreshTimer !== null) {
        window.clearTimeout(refreshTimer)
      }
      stopFilePreviewWatch().catch((err) => {
        console.warn('Failed to stop file preview watch:', err)
      })
    }
  }, [active, filePath, loadFile])

  const lines = useMemo(() => content.split('\n'), [content])
  const breadcrumbs = useMemo(() => getFileBreadcrumbs(filePath), [filePath])
  const binary = looksBinary(content)
  const language = useMemo(() => getPreviewLanguage(filePath), [filePath])
  const markdownFile = useMemo(() => isMarkdownFile(filePath), [filePath])

  useEffect(() => {
    setMarkdownMode(markdownFile ? 'preview' : 'source')
  }, [filePath, markdownFile])

  useEffect(() => {
    let cancelled = false

    if (!filePath || error || binary || content.length === 0 || (markdownFile && markdownMode === 'preview')) {
      setHighlighted(null)
      return
    }
    if (!active) return

    highlightCode(content, language).then((result) => {
      if (!cancelled) setHighlighted(result)
    })

    return () => {
      cancelled = true
    }
  }, [active, binary, content, error, filePath, language, markdownFile, markdownMode])

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-h-11 shrink-0 items-center justify-between gap-3 border-b border-border px-4 py-2">
        <div className="flex min-w-0 items-center gap-1 text-sm">
          {breadcrumbs.length > 0 ? (
            breadcrumbs.map((crumb, index) => (
              <div key={`${crumb}-${index}`} className="flex min-w-0 items-center gap-1">
                <Tooltip content={filePath || crumb} position="bottom" containerClassName="min-w-0">
                  <span
                    className={cn(
                      'truncate',
                      index === breadcrumbs.length - 1
                        ? 'font-medium text-foreground'
                        : 'text-muted-foreground'
                    )}
                  >
                    {crumb}
                  </span>
                </Tooltip>
                {index < breadcrumbs.length - 1 && (
                  <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/70" />
                )}
              </div>
            ))
          ) : (
            <span className="text-muted-foreground">No file selected</span>
          )}
        </div>
        {markdownFile && (
          <div className="no-drag inline-flex h-8 shrink-0 items-center rounded-lg border border-border bg-muted/35 p-0.5">
            <Tooltip content={t('filePreviewSourceMode')} position="bottom" containerClassName="shrink-0">
              <button
                type="button"
                aria-label={t('filePreviewSourceMode')}
                onClick={() => setMarkdownMode('source')}
                className={cn(
                  'grid h-7 w-8 place-items-center rounded-md text-muted-foreground transition-colors hover:text-foreground',
                  markdownMode === 'source' && 'bg-background text-foreground shadow-sm'
                )}
              >
                <Code2 className="h-4 w-4" />
              </button>
            </Tooltip>
            <Tooltip content={t('filePreviewMarkdownMode')} position="bottom" containerClassName="shrink-0">
              <button
                type="button"
                aria-label={t('filePreviewMarkdownMode')}
                onClick={() => setMarkdownMode('preview')}
                className={cn(
                  'grid h-7 w-8 place-items-center rounded-md text-muted-foreground transition-colors hover:text-foreground',
                  markdownMode === 'preview' && 'bg-background text-foreground shadow-sm'
                )}
              >
                <Eye className="h-4 w-4" />
              </button>
            </Tooltip>
          </div>
        )}
      </div>

      <div className="relative min-h-0 flex-1 overflow-hidden bg-[#ffffff] dark:bg-[#0d1117]">
        <div ref={scrollRef} className="chat-input-scroll absolute inset-0 overflow-auto">
          {loading ? (
            <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Loading file
            </div>
          ) : error ? (
            <div className="p-4 text-sm text-destructive">
              {error}
            </div>
          ) : !filePath ? (
            <div className="p-4 text-sm text-muted-foreground">
              Select a file from the conversation.
            </div>
          ) : binary ? (
            <div className="p-4 text-sm text-muted-foreground">
              Binary files cannot be previewed as text.
            </div>
          ) : content.length === 0 ? (
            <div className="p-4 text-sm text-muted-foreground">
              This file is empty.
            </div>
          ) : markdownFile && markdownMode === 'preview' ? (
            <MarkdownRenderer
              content={content}
              className="file-preview-markdown min-w-0 px-6 py-5 text-[13px] leading-6 text-foreground [&_*:first-child]:mt-0 [&_*:last-child]:mb-0 [&_a]:text-[#2f7dd3] [&_code]:text-[12px] [&_h1]:mb-3 [&_h1]:mt-5 [&_h2]:mb-2.5 [&_h2]:mt-5 [&_h3]:mb-2 [&_h3]:mt-4 [&_li]:my-1 [&_p]:my-3 [&_pre]:my-4"
            />
          ) : (
            <SourcePreview lines={lines} highlighted={highlighted} />
          )}
        </div>
        <OverlayScrollbar targetRef={scrollRef} />
      </div>
    </div>
  )
}

export function FilePreviewPanel({ filePath, open }: FilePreviewPanelProps) {
  const { t } = useTranslation('markdown')
  const [content, setContent] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [highlighted, setHighlighted] = useState<HighlightResult | null>(null)
  const [markdownMode, setMarkdownMode] = useState<'preview' | 'source'>('preview')
  const [panelWidth, setPanelWidth] = useState(getDefaultPanelWidth)
  const [scopeWidth, setScopeWidth] = useState(() => getPanelScopeWidth())
  const [resizing, setResizing] = useState(false)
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

  const loadFile = useCallback((path: string, clearBeforeLoad: boolean) => {
    const seq = ++loadSeqRef.current
    if (clearBeforeLoad) {
      setLoading(true)
      setError(null)
      setHighlighted(null)
      setContent('')
    }

    readLocalFile(path)
      .then((result) => {
        if (seq !== loadSeqRef.current) return
        if (!result.success) {
          setError(result.error || 'Unable to read file')
          setContent('')
          return
        }
        setContent(result.content || '')
        setError(null)
      })
      .catch((err) => {
        if (seq !== loadSeqRef.current) return
        if (clearBeforeLoad) {
          setError(err instanceof Error ? err.message : 'Unable to read file')
          setContent('')
        }
      })
      .finally(() => {
        if (seq === loadSeqRef.current && clearBeforeLoad) {
          setLoading(false)
        }
      })
  }, [])

  useEffect(() => {
    const openingFromClosed = !previousOpenRef.current && open
    previousOpenRef.current = open

    if (!open || !filePath) {
      loadSeqRef.current += 1
      setContent('')
      setError(null)
      setLoading(false)
      setHighlighted(null)
      return
    }

    const loadTimer = window.setTimeout(() => {
      loadFile(filePath, true)
    }, openingFromClosed ? PANEL_ANIMATION_MS : 0)

    return () => {
      window.clearTimeout(loadTimer)
    }
  }, [filePath, loadFile, open])

  useEffect(() => {
    if (!open || !filePath) return

    let disposed = false
    let refreshTimer: number | null = null

    const queueReload = () => {
      if (refreshTimer !== null) {
        window.clearTimeout(refreshTimer)
      }
      refreshTimer = window.setTimeout(() => {
        refreshTimer = null
        if (!disposed) {
          loadFile(filePath, false)
        }
      }, 120)
    }

    startFilePreviewWatch(filePath).catch((err) => {
      console.warn('Failed to start file preview watch:', err)
    })

    const dispose = onFilePreviewChanged((_event: FilePreviewChangeEvent) => {
      queueReload()
    })

    return () => {
      disposed = true
      dispose()
      if (refreshTimer !== null) {
        window.clearTimeout(refreshTimer)
      }
      stopFilePreviewWatch().catch((err) => {
        console.warn('Failed to stop file preview watch:', err)
      })
    }
  }, [filePath, loadFile, open])

  const lines = useMemo(() => content.split('\n'), [content])
  const fileName = getFileName(filePath)
  const breadcrumbs = useMemo(() => getFileBreadcrumbs(filePath), [filePath])
  const binary = looksBinary(content)
  const language = useMemo(() => getPreviewLanguage(filePath), [filePath])
  const markdownFile = useMemo(() => isMarkdownFile(filePath), [filePath])

  useEffect(() => {
    setMarkdownMode(markdownFile ? 'preview' : 'source')
  }, [filePath, markdownFile])

  useEffect(() => {
    let cancelled = false

    if (!open || !filePath || error || binary || content.length === 0 || (markdownFile && markdownMode === 'preview')) {
      setHighlighted(null)
      return
    }

    highlightCode(content, language).then((result) => {
      if (!cancelled) setHighlighted(result)
    })

    return () => {
      cancelled = true
    }
  }, [binary, content, error, filePath, language, markdownFile, markdownMode, open])

  return (
    <aside
      ref={panelRef}
      className={cn(
        'relative shrink-0 overflow-hidden border-l border-border bg-background',
        !resizing && 'transition-[width,opacity] duration-300 ease-out',
        open ? 'opacity-100' : 'opacity-0'
      )}
      style={{
        width: open ? panelWidth : 0,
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
          className="drag-region flex h-[44px] shrink-0 items-center px-4 pr-12"
          onDoubleClick={(event) => event.stopPropagation()}
        >
          <div className="flex min-w-0 items-center gap-2">
            <div className="inline-flex h-9 min-w-0 max-w-full items-center gap-2 rounded-xl bg-muted/65 px-3 text-foreground shadow-[inset_0_0_0_1px_rgba(15,23,42,0.03)]">
              <Code2 className="h-4 w-4 shrink-0 text-foreground/75" />
              <span className="truncate text-sm font-medium">
                {fileName}
              </span>
            </div>
            {markdownFile && (
              <div className="no-drag inline-flex h-8 shrink-0 items-center rounded-lg border border-border bg-muted/35 p-0.5">
                <Tooltip content={t('filePreviewSourceMode')} position="bottom" containerClassName="shrink-0">
                  <button
                    type="button"
                    aria-label={t('filePreviewSourceMode')}
                    onClick={() => setMarkdownMode('source')}
                    className={cn(
                      'grid h-7 w-8 place-items-center rounded-md text-muted-foreground transition-colors hover:text-foreground',
                      markdownMode === 'source' && 'bg-background text-foreground shadow-sm'
                    )}
                  >
                    <Code2 className="h-4 w-4" />
                  </button>
                </Tooltip>
                <Tooltip content={t('filePreviewMarkdownMode')} position="bottom" containerClassName="shrink-0">
                  <button
                    type="button"
                    aria-label={t('filePreviewMarkdownMode')}
                    onClick={() => setMarkdownMode('preview')}
                    className={cn(
                      'grid h-7 w-8 place-items-center rounded-md text-muted-foreground transition-colors hover:text-foreground',
                      markdownMode === 'preview' && 'bg-background text-foreground shadow-sm'
                    )}
                  >
                    <Eye className="h-4 w-4" />
                  </button>
                </Tooltip>
              </div>
            )}
          </div>
        </div>

        <div className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-4 text-sm">
          {breadcrumbs.length > 0 ? (
            breadcrumbs.map((crumb, index) => (
              <div key={`${crumb}-${index}`} className="flex min-w-0 items-center gap-1">
                <Tooltip content={filePath || crumb} position="bottom" containerClassName="min-w-0">
                  <span
                    className={cn(
                      'truncate',
                      index === breadcrumbs.length - 1
                        ? 'font-medium text-foreground'
                        : 'text-muted-foreground'
                    )}
                  >
                    {crumb}
                  </span>
                </Tooltip>
                {index < breadcrumbs.length - 1 && (
                  <ChevronRight className="h-4 w-4 shrink-0 text-muted-foreground/70" />
                )}
              </div>
            ))
          ) : (
            <span className="text-muted-foreground">No file selected</span>
          )}
        </div>

        <div className="relative min-h-0 flex-1 overflow-hidden bg-[#ffffff] dark:bg-[#0d1117]">
          <div ref={scrollRef} className="chat-input-scroll absolute inset-0 overflow-auto">
            {loading ? (
              <div className="flex h-full items-center justify-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                Loading file
              </div>
            ) : error ? (
              <div className="p-4 text-sm text-destructive">
                {error}
              </div>
            ) : !filePath ? (
              <div className="p-4 text-sm text-muted-foreground">
                Select a file from the conversation.
              </div>
            ) : binary ? (
              <div className="p-4 text-sm text-muted-foreground">
                Binary files cannot be previewed as text.
              </div>
            ) : content.length === 0 ? (
              <div className="p-4 text-sm text-muted-foreground">
                This file is empty.
              </div>
            ) : markdownFile && markdownMode === 'preview' ? (
              <MarkdownRenderer
                content={content}
                className="file-preview-markdown min-w-0 px-6 py-5 text-[13px] leading-6 text-foreground [&_*:first-child]:mt-0 [&_*:last-child]:mb-0 [&_a]:text-[#2f7dd3] [&_code]:text-[12px] [&_h1]:mb-3 [&_h1]:mt-5 [&_h2]:mb-2.5 [&_h2]:mt-5 [&_h3]:mb-2 [&_h3]:mt-4 [&_li]:my-1 [&_p]:my-3 [&_pre]:my-4"
              />
            ) : (
              <SourcePreview lines={lines} highlighted={highlighted} />
            )}
          </div>
          <OverlayScrollbar targetRef={scrollRef} />
        </div>
      </div>
    </aside>
  )
}
