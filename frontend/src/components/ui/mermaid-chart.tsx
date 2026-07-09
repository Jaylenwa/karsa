import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import mermaid from 'mermaid'
import { useTranslation } from 'react-i18next'
import {
  Check,
  Code2,
  Copy,
  Download,
  Eye,
  Maximize2,
  Minimize2,
  Scan,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { cn } from '@/utils/cn'
import { toggleTitlebarMaximise } from '@/utils/windowControls'
import { useIsStreaming } from '../markdown/StreamingContext'

interface MermaidChartProps {
  code: string
}

type MermaidView = 'diagram' | 'code'
type SvgSize = { width: number; height: number }
type DragStart = {
  pointerId: number
  x: number
  y: number
  panX: number
  panY: number
}
type ZoomAnchor = { clientX: number; clientY: number }
type PanPoint = { x: number; y: number }
type TooltipPlacement = 'top' | 'bottom'

const MIN_ZOOM = 0.2
const MAX_ZOOM = 3
const INLINE_FIT_MAX_ZOOM = 1.7
const FULLSCREEN_FIT_MAX_ZOOM = 2.25
const INLINE_VIEWPORT_MAX_HEIGHT = 680
const INLINE_VIEWPORT_MIN_HEIGHT = 360
const INLINE_PADDING_X = 64
const INLINE_PADDING_Y = 96
const FULLSCREEN_PADDING = 96

function clampZoom(value: number): number {
  return Math.min(Math.max(value, MIN_ZOOM), MAX_ZOOM)
}

function normalizeZoom(value: number): number {
  return Math.round(clampZoom(value) * 100) / 100
}

function parseSvgLength(value: string | null): number | null {
  if (!value || value.includes('%')) return null
  const match = value.match(/-?\d+(?:\.\d+)?/)
  if (!match) return null
  const parsed = Number(match[0])
  return Number.isFinite(parsed) && parsed > 0 ? parsed : null
}

function readSvgSize(svg: string): SvgSize {
  const fallback = { width: 960, height: 540 }
  try {
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    const svgElement = doc.querySelector('svg')
    if (!svgElement) return fallback

    const viewBox = svgElement.getAttribute('viewBox')?.trim().split(/\s+/).map(Number)
    if (viewBox && viewBox.length === 4 && viewBox.every(Number.isFinite) && viewBox[2] > 0 && viewBox[3] > 0) {
      return { width: viewBox[2], height: viewBox[3] }
    }

    const width = parseSvgLength(svgElement.getAttribute('width'))
    const height = parseSvgLength(svgElement.getAttribute('height'))
    if (width && height) return { width, height }
  } catch {
    return fallback
  }
  return fallback
}

function getChartBaseSize(svgSize: SvgSize): SvgSize {
  const width = Math.max(280, svgSize.width)
  return {
    width,
    height: svgSize.height * (width / svgSize.width),
  }
}

function ensureSvgNamespace(svg: string): string {
  if (!svg.includes('<svg') || svg.includes('xmlns=')) return svg
  return svg.replace('<svg', '<svg xmlns="http://www.w3.org/2000/svg"')
}

function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 500)
}

function timestampedFileName(extension: string): string {
  const stamp = new Date().toISOString().slice(0, 19).replace(/[T:]/g, '-')
  return `mermaid-${stamp}.${extension}`
}

function ToolbarTooltip({ children, content }: { children: React.ReactNode; content: string }) {
  const [visible, setVisible] = useState(false)
  const [position, setPosition] = useState<{ top: number; left: number; placement: TooltipPlacement; ready: boolean } | null>(null)
  const anchorRef = useRef<HTMLSpanElement>(null)
  const tooltipRef = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    if (!visible || !anchorRef.current || !tooltipRef.current) return

    const anchorRect = anchorRef.current.getBoundingClientRect()
    const tooltipRect = tooltipRef.current.getBoundingClientRect()
    const viewportPadding = 12
    const gap = 10
    const placement: TooltipPlacement = anchorRect.top > tooltipRect.height + gap + viewportPadding ? 'top' : 'bottom'
    const preferredLeft = anchorRect.left + anchorRect.width / 2 - tooltipRect.width / 2
    const left = Math.min(
      Math.max(viewportPadding, preferredLeft),
      window.innerWidth - tooltipRect.width - viewportPadding
    )
    const top = placement === 'top' ? anchorRect.top - tooltipRect.height - gap : anchorRect.bottom + gap

    setPosition({
      top: Math.min(Math.max(viewportPadding, top), window.innerHeight - tooltipRect.height - viewportPadding),
      left,
      placement,
      ready: true,
    })
  }, [content, visible])

  const open = () => {
    setPosition(null)
    setVisible(true)
  }

  const close = () => {
    setVisible(false)
    setPosition(null)
  }

  return (
    <>
      <span
        ref={anchorRef}
        className="inline-flex"
        onMouseEnter={open}
        onMouseLeave={close}
        onFocus={open}
        onBlur={close}
      >
        {children}
      </span>
      {visible && typeof document !== 'undefined'
        ? createPortal(
          <div
            ref={tooltipRef}
            className="pointer-events-none fixed z-[10001] rounded-lg border border-border/60 bg-background/95 px-2.5 py-1.5 text-[12px] font-medium leading-4 text-foreground/80 shadow-lg shadow-black/10 backdrop-blur"
            style={{
              top: position?.top ?? -9999,
              left: position?.left ?? -9999,
              visibility: position?.ready ? 'visible' : 'hidden',
            }}
          >
            {content}
            <span
              className={cn(
                'absolute left-1/2 h-2 w-2 -translate-x-1/2 rotate-45 border-border/60 bg-background',
                position?.placement === 'bottom'
                  ? '-top-1 border-l border-t'
                  : '-bottom-1 border-b border-r'
              )}
            />
          </div>,
          document.body
        )
        : null}
    </>
  )
}

export function MermaidChart({ code }: MermaidChartProps) {
  const { t } = useTranslation('markdown')
  const isStreaming = useIsStreaming()
  const viewportRef = useRef<HTMLDivElement>(null)
  const fullscreenViewportRef = useRef<HTMLDivElement>(null)
  const zoomRef = useRef(1)
  const panRef = useRef<PanPoint>({ x: 0, y: 0 })
  const dragStartRef = useRef<DragStart | null>(null)
  const draggingViewportRef = useRef<HTMLDivElement | null>(null)
  const dragMovedRef = useRef(false)
  const [svg, setSvg] = useState<string | null>(null)
  const [svgSize, setSvgSize] = useState<SvgSize>({ width: 960, height: 540 })
  const [view, setView] = useState<MermaidView>('diagram')
  const [zoom, setZoom] = useState(1)
  const [pan, setPan] = useState<PanPoint>({ x: 0, y: 0 })
  const [autoFit, setAutoFit] = useState(true)
  const [fullscreenOpen, setFullscreenOpen] = useState(false)
  const [toolbarVisible, setToolbarVisible] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [rawError, setRawError] = useState<string | null>(null)
  const [pendingStreamingError, setPendingStreamingError] = useState(false)

  useEffect(() => {
    zoomRef.current = zoom
  }, [zoom])

  useEffect(() => {
    let cancelled = false

    mermaid.initialize({
      startOnLoad: false,
      theme: 'base',
      securityLevel: 'loose',
      suppressErrorRendering: true,
      themeVariables: {
        fontFamily: 'Inter, ui-sans-serif, system-ui, sans-serif',
        primaryColor: '#e5f4ff',
        primaryBorderColor: '#7aa7ff',
        primaryTextColor: '#263241',
        lineColor: '#364152',
        secondaryColor: '#f4f9ff',
        tertiaryColor: '#ffffff',
        actorBkg: '#e5f4ff',
        actorBorder: '#7aa7ff',
        actorTextColor: '#263241',
        signalColor: '#364152',
        signalTextColor: '#364152',
        labelBoxBkgColor: '#ffffff',
        labelBoxBorderColor: '#cbd5e1',
        noteBkgColor: '#fff7d6',
        noteBorderColor: '#f2c94c',
        activationBkgColor: '#f4f9ff',
        activationBorderColor: '#7aa7ff',
        sequenceNumberColor: '#ffffff',
      },
    })

    const render = async () => {
      setError(null)
      setRawError(null)
      const renderOnce = async () => {
        const id = `mermaid-${Date.now()}-${Math.random().toString(36).substring(2, 9)}`
        const { svg } = await mermaid.render(id, code)
        return svg
      }

      try {
        let renderedSvg: string
        try {
          renderedSvg = await renderOnce()
        } catch (firstError) {
          const firstMessage = firstError instanceof Error ? firstError.message : String(firstError)
          if (firstMessage.includes('Failed to fetch dynamically imported module')) {
            // Retry once for transient chunk fetch failures.
            await new Promise((resolve) => setTimeout(resolve, 150))
            renderedSvg = await renderOnce()
          } else {
            throw firstError
          }
        }

        if (cancelled) return
        setSvg(renderedSvg)
        setSvgSize(readSvgSize(renderedSvg))
        setView('diagram')
        setError(null)
        setRawError(null)
        setPendingStreamingError(false)
        panRef.current = { x: 0, y: 0 }
        setPan({ x: 0, y: 0 })
        setAutoFit(true)
      } catch (err) {
        if (cancelled) return
        const message = err instanceof Error ? err.message : t('mermaidRenderError')
        if (isStreaming) {
          setPendingStreamingError(true)
          return
        }
        setRawError(message)
        if (message.includes('Failed to fetch dynamically imported module')) {
          setError(t('mermaidModuleError'))
        } else {
          setError(message)
        }
        console.error('Mermaid render error:', err)
      }
    }

    render()
    return () => {
      cancelled = true
    }
  }, [code, isStreaming, t])

  const fitToView = useCallback(() => {
    const viewport = fullscreenOpen ? fullscreenViewportRef.current : viewportRef.current
    if (!viewport || view !== 'diagram') return

    const baseSize = getChartBaseSize(svgSize)
    const availableWidth = Math.max(
      160,
      viewport.clientWidth - (fullscreenOpen ? FULLSCREEN_PADDING : INLINE_PADDING_X)
    )
    const viewportHeight = fullscreenOpen
      ? viewport.clientHeight
      : INLINE_VIEWPORT_MAX_HEIGHT
    const availableHeight = Math.max(
      160,
      viewportHeight - (fullscreenOpen ? FULLSCREEN_PADDING : INLINE_PADDING_Y)
    )
    const fitMax = fullscreenOpen ? FULLSCREEN_FIT_MAX_ZOOM : INLINE_FIT_MAX_ZOOM
    const nextZoom = Math.min(fitMax, Math.max(MIN_ZOOM, Math.min(
      availableWidth / baseSize.width,
      availableHeight / baseSize.height
    )))
    const normalizedZoom = normalizeZoom(nextZoom)
    zoomRef.current = normalizedZoom
    panRef.current = { x: 0, y: 0 }
    setZoom(normalizedZoom)
    setPan({ x: 0, y: 0 })
  }, [fullscreenOpen, svgSize, view])

  useEffect(() => {
    if (!svg || !autoFit || view !== 'diagram') return
    const viewport = fullscreenOpen ? fullscreenViewportRef.current : viewportRef.current
    if (!viewport) return

    fitToView()

    const resizeObserver = new ResizeObserver(() => fitToView())
    resizeObserver.observe(viewport)
    return () => resizeObserver.disconnect()
  }, [autoFit, fitToView, fullscreenOpen, svg, view])

  useEffect(() => {
    if (!fullscreenOpen) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setFullscreenOpen(false)
      }
    }
    document.addEventListener('keydown', handleKeyDown)
    return () => document.removeEventListener('keydown', handleKeyDown)
  }, [fullscreenOpen])

  const zoomViewport = useCallback((viewport: HTMLDivElement | null, nextZoom: number, anchor?: ZoomAnchor) => {
    const previousZoom = zoomRef.current
    const normalizedZoom = normalizeZoom(nextZoom)
    if (normalizedZoom === previousZoom) return

    setAutoFit(false)

    if (viewport) {
      const rect = viewport.getBoundingClientRect()
      const offsetX = anchor ? anchor.clientX - rect.left - viewport.clientWidth / 2 : 0
      const offsetY = anchor ? anchor.clientY - rect.top - viewport.clientHeight / 2 : 0
      const zoomRatio = normalizedZoom / previousZoom
      const currentPan = panRef.current
      const nextPan = {
        x: offsetX - (offsetX - currentPan.x) * zoomRatio,
        y: offsetY - (offsetY - currentPan.y) * zoomRatio,
      }
      panRef.current = nextPan
      setPan(nextPan)
    }

    zoomRef.current = normalizedZoom
    setZoom(normalizedZoom)
  }, [])

  const adjustZoom = (factor: number) => {
    const viewport = fullscreenOpen ? fullscreenViewportRef.current : viewportRef.current
    zoomViewport(viewport, zoomRef.current * factor)
  }

  const handleFit = () => {
    setAutoFit(true)
    fitToView()
    window.requestAnimationFrame(fitToView)
  }

  const handleCopyCode = async () => {
    await navigator.clipboard.writeText(code)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1600)
  }

  const showToolbar = () => setToolbarVisible(true)
  const hideToolbar = () => setToolbarVisible(false)

  const handleToolbarBlur = (event: React.FocusEvent<HTMLDivElement>) => {
    if (event.currentTarget.contains(event.relatedTarget)) return
    hideToolbar()
  }

  const endDiagramDrag = useCallback((event?: React.PointerEvent<HTMLDivElement>) => {
    const viewport = draggingViewportRef.current
    const dragStart = dragStartRef.current

    if (event && viewport && dragStart?.pointerId === event.pointerId && viewport.hasPointerCapture(event.pointerId)) {
      viewport.releasePointerCapture(event.pointerId)
    }

    dragStartRef.current = null
    draggingViewportRef.current = null
    setDragging(false)
  }, [])

  const handleDiagramPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || view !== 'diagram') return

    const viewport = event.currentTarget
    dragStartRef.current = {
      pointerId: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      panX: panRef.current.x,
      panY: panRef.current.y,
    }
    draggingViewportRef.current = viewport
    dragMovedRef.current = false
    setDragging(true)
    viewport.setPointerCapture(event.pointerId)
  }

  const handleDiagramPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const dragStart = dragStartRef.current
    if (!dragStart || dragStart.pointerId !== event.pointerId) return

    const deltaX = event.clientX - dragStart.x
    const deltaY = event.clientY - dragStart.y
    if (!dragMovedRef.current && Math.hypot(deltaX, deltaY) < 3) return

    dragMovedRef.current = true
    setAutoFit(false)
    const nextPan = {
      x: dragStart.panX + deltaX,
      y: dragStart.panY + deltaY,
    }
    panRef.current = nextPan
    setPan(nextPan)
    event.preventDefault()
  }

  const handleDiagramClickCapture = (event: React.MouseEvent<HTMLDivElement>) => {
    if (!dragMovedRef.current) return

    event.preventDefault()
    event.stopPropagation()
    dragMovedRef.current = false
  }

  const handleDiagramWheel = (event: React.WheelEvent<HTMLDivElement>) => {
    if (view !== 'diagram' || !fullscreenOpen) return

    event.preventDefault()
    event.stopPropagation()

    const viewport = event.currentTarget
    const deltaUnit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? viewport.clientHeight : 1
    const wheelDelta = event.deltaY * deltaUnit
    const zoomFactor = Math.exp(-wheelDelta * 0.0012)
    zoomViewport(viewport, zoomRef.current * zoomFactor, { clientX: event.clientX, clientY: event.clientY })
  }

  const handleDownload = async () => {
    if (!svg) return
    const namespacedSvg = ensureSvgNamespace(svg)
    const svgUrl = URL.createObjectURL(new Blob([namespacedSvg], { type: 'image/svg+xml;charset=utf-8' }))
    const image = new Image()

    try {
      await new Promise<void>((resolve, reject) => {
        image.onload = () => resolve()
        image.onerror = () => reject(new Error('Failed to load SVG for export'))
        image.src = svgUrl
      })

      const scale = 2
      const canvas = document.createElement('canvas')
      canvas.width = Math.ceil(svgSize.width * scale)
      canvas.height = Math.ceil(svgSize.height * scale)
      const context = canvas.getContext('2d')
      if (!context) throw new Error('Canvas is not available')

      context.fillStyle = '#ffffff'
      context.fillRect(0, 0, canvas.width, canvas.height)
      context.setTransform(scale, 0, 0, scale, 0, 0)
      context.drawImage(image, 0, 0, svgSize.width, svgSize.height)

      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/png'))
      if (!blob) throw new Error('PNG export failed')
      downloadBlob(blob, timestampedFileName('png'))
    } catch {
      downloadBlob(new Blob([namespacedSvg], { type: 'image/svg+xml;charset=utf-8' }), timestampedFileName('svg'))
    } finally {
      URL.revokeObjectURL(svgUrl)
    }
  }

  const zoomLabel = `${Math.round(zoom * 100)}%`

  const ToolButton = ({
    children,
    label,
    onClick,
    disabled,
    className,
  }: {
    children: React.ReactNode
    label: string
    onClick: () => void
    disabled?: boolean
    className?: string
  }) => (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={label}
      className={cn(
        'flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors',
        'hover:bg-muted hover:text-foreground disabled:pointer-events-none disabled:opacity-35',
        className
      )}
    >
      {children}
    </button>
  )

  const inlineToolbarVisibility = toolbarVisible
    ? 'opacity-100 translate-y-0 pointer-events-auto'
    : 'opacity-0 translate-y-1 pointer-events-none'
  const inlineToolbarPosition = 'absolute right-0 top-0 z-20 max-w-full transition-all duration-150'
  const toolbarShell = 'flex items-center gap-0.5 overflow-x-auto whitespace-nowrap rounded-lg border border-border/55 bg-background/95 p-0.5 shadow-md shadow-black/5 backdrop-blur'
  const toolbarDivider = 'mx-0.5 h-4 w-px bg-border/70'
  const toolbarIcon = 'h-3.5 w-3.5'
  const toolbarTextButton = 'flex h-7 shrink-0 items-center gap-1 whitespace-nowrap rounded-md px-2 text-[11px] font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground'

  const DiagramToolbar = ({ fullscreen = false }: { fullscreen?: boolean }) => (
    <div className={cn(
      toolbarShell,
      fullscreen
        ? 'static max-w-[calc(100vw-7rem)] flex-shrink-0'
        : cn(inlineToolbarPosition, inlineToolbarVisibility)
    )}>
      <ToolbarTooltip content={t('mermaidDownload')}>
        <ToolButton label={t('mermaidDownload')} onClick={handleDownload} disabled={!svg}>
          <Download className={toolbarIcon} />
        </ToolButton>
      </ToolbarTooltip>
      <div className={toolbarDivider} />
      <ToolbarTooltip content={t('mermaidZoomOut')}>
        <ToolButton label={t('mermaidZoomOut')} onClick={() => adjustZoom(0.82)} disabled={zoom <= MIN_ZOOM}>
          <ZoomOut className={toolbarIcon} />
        </ToolButton>
      </ToolbarTooltip>
      <span className="min-w-9 select-none text-center text-[10px] font-medium tabular-nums text-muted-foreground">
        {zoomLabel}
      </span>
      <ToolbarTooltip content={t('mermaidZoomIn')}>
        <ToolButton label={t('mermaidZoomIn')} onClick={() => adjustZoom(1.22)} disabled={zoom >= MAX_ZOOM}>
          <ZoomIn className={toolbarIcon} />
        </ToolButton>
      </ToolbarTooltip>
      <ToolbarTooltip content={t('mermaidFit')}>
        <ToolButton label={t('mermaidFit')} onClick={handleFit}>
          <Scan className={toolbarIcon} />
        </ToolButton>
      </ToolbarTooltip>
      <ToolbarTooltip content={fullscreen ? t('mermaidExitFullscreen') : t('mermaidFullscreen')}>
        <ToolButton
          label={fullscreen ? t('mermaidExitFullscreen') : t('mermaidFullscreen')}
          onClick={() => setFullscreenOpen(!fullscreen)}
        >
          {fullscreen ? <Minimize2 className={toolbarIcon} /> : <Maximize2 className={toolbarIcon} />}
        </ToolButton>
      </ToolbarTooltip>
      <div className={toolbarDivider} />
      <ToolbarTooltip content={view === 'diagram' ? t('mermaidViewCode') : t('mermaidViewDiagram')}>
        <button
          type="button"
          onClick={() => setView('code')}
          aria-label={view === 'diagram' ? t('mermaidViewCode') : t('mermaidViewDiagram')}
          className={toolbarTextButton}
        >
          {view === 'diagram' ? <Code2 className={toolbarIcon} /> : <Eye className={toolbarIcon} />}
          <span className="hidden sm:inline">{t('mermaidViewCode')}</span>
        </button>
      </ToolbarTooltip>
    </div>
  )

  const CodeToolbar = ({ fullscreen = false }: { fullscreen?: boolean }) => (
    <div className={cn(
      toolbarShell,
      fullscreen ? 'static max-w-[calc(100vw-7rem)] flex-shrink-0' : cn(inlineToolbarPosition, inlineToolbarVisibility)
    )}>
      <ToolbarTooltip content={copied ? t('mermaidCopied') : t('copyCode')}>
        <button
          type="button"
          onClick={handleCopyCode}
          aria-label={copied ? t('mermaidCopied') : t('copyCode')}
          className={toolbarTextButton}
        >
          {copied ? <Check className={cn(toolbarIcon, 'text-emerald-600')} /> : <Copy className={toolbarIcon} />}
          <span className="hidden sm:inline">{copied ? t('mermaidCopied') : t('copyCode')}</span>
        </button>
      </ToolbarTooltip>
      <div className={toolbarDivider} />
      <ToolbarTooltip content={t('mermaidViewDiagram')}>
        <button
          type="button"
          onClick={() => {
            setView('diagram')
            hideToolbar()
          }}
          aria-label={t('mermaidViewDiagram')}
          className={toolbarTextButton}
        >
          <Eye className={toolbarIcon} />
          <span className="hidden sm:inline">{t('mermaidViewDiagram')}</span>
        </button>
      </ToolbarTooltip>
    </div>
  )

  const ChartSurface = ({ fullscreen = false }: { fullscreen?: boolean }) => {
    const baseSize = getChartBaseSize(svgSize)
    const scaledWidth = baseSize.width * zoom
    const scaledHeight = baseSize.height * zoom
    const surfaceMinHeight = fullscreen
      ? `max(100%, ${Math.ceil(scaledHeight + FULLSCREEN_PADDING)}px)`
      : `${Math.max(INLINE_VIEWPORT_MIN_HEIGHT, Math.ceil(scaledHeight + INLINE_PADDING_Y))}px`

    if (view === 'code') {
      return (
        <div className={cn(
          'overflow-auto bg-[#fbfcfe] text-foreground',
          fullscreen ? 'min-h-0 flex-1' : 'max-h-[560px] min-h-[300px]'
        )}>
          <pre className={cn(
            'm-0 whitespace-pre-wrap break-words font-mono text-[12px] leading-5 text-foreground',
            fullscreen ? 'px-8 py-7' : 'px-4 py-5'
          )}>
            <code>{code}</code>
          </pre>
        </div>
      )
    }

    return (
      <div
        ref={fullscreen ? fullscreenViewportRef : viewportRef}
        onPointerDown={handleDiagramPointerDown}
        onPointerMove={handleDiagramPointerMove}
        onPointerUp={endDiagramDrag}
        onPointerCancel={endDiagramDrag}
        onWheel={handleDiagramWheel}
        onClickCapture={handleDiagramClickCapture}
        className={cn(
          'relative overflow-hidden bg-[#fbfcfe] select-none',
          dragging ? 'cursor-grabbing' : 'cursor-grab',
          fullscreen ? 'min-h-0 flex-1' : 'max-h-[680px] min-h-[360px]'
        )}
      >
        <div className={cn(
          'flex w-full items-center justify-center',
          fullscreen ? 'min-h-full p-12' : 'min-h-[360px] px-8 pb-8 pt-16'
        )}
        style={{
          minHeight: surfaceMinHeight,
        }}>
          <div
            className={cn(
              'relative pointer-events-auto will-change-transform',
              !dragging && 'transition-transform duration-75'
            )}
            style={{
              width: `${scaledWidth}px`,
              height: `${scaledHeight}px`,
              transform: `translate3d(${pan.x}px, ${pan.y}px, 0)`,
            }}
          >
            <div
              className={cn(
                'mermaid absolute left-0 top-0 pointer-events-auto origin-top-left will-change-transform',
                !dragging && 'transition-transform duration-75',
                '[&>svg]:block [&>svg]:h-auto [&>svg]:w-full [&>svg]:max-w-none'
              )}
              style={{
                width: `${baseSize.width}px`,
                transform: `scale(${zoom})`,
              }}
              dangerouslySetInnerHTML={{ __html: svg || '' }}
            />
          </div>
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="p-4 border border-destructive/50 rounded-lg bg-destructive/10 text-destructive text-sm">
        <strong>{t('mermaidError')}:</strong> {error}
        {rawError && rawError !== error && (
          <pre className="mt-2 text-xs overflow-x-auto whitespace-pre-wrap">{rawError}</pre>
        )}
        <pre className="mt-2 text-xs overflow-x-auto">{code}</pre>
      </div>
    )
  }

  if (isStreaming && pendingStreamingError && !svg) {
    return (
      <div className="not-prose my-3 overflow-hidden rounded-lg border border-border/45 bg-muted/[0.18]">
        <pre className="m-0 overflow-hidden whitespace-pre-wrap break-words px-3 py-3 text-sm [overflow-wrap:anywhere]">
          <code className="font-mono text-foreground">{code}</code>
        </pre>
      </div>
    )
  }

  return (
    <>
      <div
        className="not-prose relative my-4 pt-9"
        onPointerEnter={showToolbar}
        onPointerMove={showToolbar}
        onMouseEnter={showToolbar}
        onMouseMove={showToolbar}
        onMouseLeave={hideToolbar}
        onPointerLeave={hideToolbar}
        onFocusCapture={showToolbar}
        onBlurCapture={handleToolbarBlur}
      >
        {view === 'diagram' ? <DiagramToolbar /> : <CodeToolbar />}
        <div className="overflow-hidden rounded-lg border border-border/55 bg-background shadow-sm">
          <ChartSurface />
        </div>
      </div>

      {fullscreenOpen && typeof document !== 'undefined'
        ? createPortal(
          <div className="fixed inset-0 z-[10000] flex flex-col bg-background">
            <div
              className="drag-region flex h-14 flex-shrink-0 items-center justify-end border-b border-border/55 bg-background/95 pl-[88px] pr-5 backdrop-blur"
              onDoubleClick={() => void toggleTitlebarMaximise()}
            >
              <div className="no-drag flex shrink-0 items-center">
                {view === 'diagram' ? <DiagramToolbar fullscreen /> : <CodeToolbar fullscreen />}
              </div>
            </div>
            <ChartSurface fullscreen />
          </div>,
          document.body
        )
        : null}
    </>
  )
}
